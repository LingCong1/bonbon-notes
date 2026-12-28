import unittest

from corpus import Corpus
from decision import Decision


class Prediction(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.corpus = Corpus()

    @classmethod
    def tearDownClass(cls):
        cls.corpus.db.close()

    def test_index_and_remove(self):
        self.corpus.replace("a", "进程是资源分配的基本单位。\n\n```\n私密的是代码片段\n```")
        self.assertIsNone(self.corpus.recall("私密的是", "b", []))
        self.assertEqual(self.corpus.recall("进程是", "b", [])[0], "资源分配的基本单位")
        self.assertIsNone(self.corpus.recall("进程是", "a", []))
        self.corpus.replace("a", "进程是另一个内容。")
        self.assertEqual(self.corpus.recall("进程是", "b", [])[0], "另一个内容")
        self.corpus.replace("a", "")
        self.assertIsNone(self.corpus.recall("进程是", "b", []))

    def test_consensus_and_longest(self):
        lines = ["甲的主要功能包括文件管理", "乙的主要功能包括设备管理"]
        self.assertEqual(self.corpus.recall("的主要", "a", lines)[0], "功能包括")
        self.assertEqual(self.corpus.recall("乙的主要", "a", lines)[0], "功能包括设备管理")

    def test_learning_once_and_reload(self):
        model = Decision([[0, 0] for _ in range(24)])
        match = ("基本单位", "a", 4, True, 1)
        first = model.predict(match, "b")
        self.assertTrue(first["show"])
        model.feedback(first["ticket"], "undone")
        model.feedback(first["ticket"], "accepted")
        self.assertEqual(sum(map(sum, model.counts)), 1)
        after = Decision(model.counts).predict(match, "b")
        self.assertFalse(after["show"])
        self.assertTrue(after["baseline"])

    def test_more_visible_initially(self):
        model = Decision([[0, 0] for _ in range(24)])
        short = model.predict(("单位", "a", 4, True, 1), "b")
        long = model.predict(("超过八个字以后仍然可以提示", "a", 4, True, 1), "b")
        weak = model.predict(("共同前缀", "a", 4, False, 1), "b")
        self.assertTrue(short["show"])
        self.assertTrue(long["show"])
        self.assertTrue(weak["show"])
