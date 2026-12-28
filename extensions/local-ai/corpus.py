"""只保留可撤销的内存索引；不访问笔记目录。"""

import os
import re
import sqlite3
from collections import Counter
from tempfile import TemporaryDirectory

import jieba
from markdown_it import MarkdownIt

MARKDOWN = MarkdownIt("commonmark").enable("table")
STOP = re.compile(r"[\r\n。！？；，、…！？，;!?\t\x00-\x1f]")


def paragraphs(body):
    tokens = MARKDOWN.parse(body)
    for i, token in enumerate(tokens):
        if token.type != "inline" or tokens[i - 1].type != "paragraph_open":
            continue
        # 不跨链接、代码、图片等内联对象拼接候选。
        for child in token.children or ():
            if child.type == "text" and 5 <= len(child.content) <= 4096:
                yield child.content


class Corpus:
    def __init__(self):
        self.db = sqlite3.connect(":memory:")
        self.db.execute("PRAGMA temp_store=MEMORY")
        self.db.execute("CREATE VIRTUAL TABLE passages USING fts5(doc UNINDEXED, body, tokenize='trigram case_sensitive 1')")
        self.words = jieba.Tokenizer()
        # 不使用共享临时目录里的可执行缓存。词典仅在启动时加载一次。
        with TemporaryDirectory() as folder:
            self.words.tmp_dir = folder
            self.words.initialize()

    def replace(self, doc, body):
        with self.db:
            self.db.execute("DELETE FROM passages WHERE doc=?", (doc,))
            if body:
                self.db.executemany("INSERT INTO passages VALUES (?, ?)", ((doc, line) for line in paragraphs(body)))

    def sources(self, anchor, current, local):
        for line in local:
            if anchor in line:
                yield current, line
        query = '"' + anchor.replace('"', '""') + '"'
        yield from self.db.execute(
            "SELECT doc, body FROM passages WHERE body MATCH ? AND doc != ? LIMIT 96", (query, current)
        )

    def recall(self, before, current, local):
        anchor = before[-3:]
        if len(anchor) < 3 or not all(c.isalnum() for c in anchor):
            return None
        best = 0
        matches = []
        scanned = 0
        for doc, line in self.sources(anchor, current, local):
            end = len(line)
            while scanned < 128:
                pos = line.rfind(anchor, 0, end)
                if pos < 0:
                    break
                scanned += 1
                end = pos + 2
                tail = STOP.split(line[pos + 3:pos + 35], 1)[0].rstrip()
                if len(tail) < 2:
                    continue
                size = 3
                while size < min(len(before), pos + 3) and before[-size - 1] == line[pos + 2 - size]:
                    size += 1
                if size > best:
                    best = size
                    matches.clear()
                if size == best:
                    matches.append((doc, tail))
            if scanned >= 128:
                break
        if not matches:
            return None
        # 同等匹配时优先当前文档。歧义只保留共同前缀，不拼接不同来源。
        pool = [(d, t) for d, t in matches if d == current] or matches
        counts = Counter(t for _, t in pool)
        first, support = counts.most_common(1)[0]
        strong = support * 4 >= len(pool) * 3
        prefix = first if strong else os.path.commonprefix(list(counts))
        limit = min(16, len(prefix))
        # 用完整后文划词，不在共同前缀或长度上限处硬截断。
        offset = 0
        length = 0
        for word in self.words.cut(first, HMM=False):
            offset += len(word)
            if offset > limit:
                break
            length = offset
        text = first[:length].rstrip()
        if len(text) < 2 or not any(c.isalnum() for c in text):
            return None
        doc = next(d for d, t in pool if t == first)
        return text, doc, best, strong, len(pool)
