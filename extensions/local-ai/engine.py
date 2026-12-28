"""单库、单进程、按序处理；失去宿主管道后自动退出。"""

import json
import sys

from corpus import Corpus
from decision import Decision


class Engine:
    def dispatch(self, method, params):
        if method == "initialize" and params["version"] == 1:
            self.model = Decision(params["counts"])
            self.corpus = Corpus()
            return {"version": 1}
        if method == "corpus.replace":
            self.corpus.replace(params["doc"], params["body"])
            return {}
        if method == "completion.predict":
            doc = params["doc"]
            match = self.corpus.recall(params["before"], doc, params["local"] or [])
            return self.model.predict(match, doc)
        if method == "completion.feedback":
            return {"counts": self.model.feedback(params["ticket"], params["action"])}
        raise ValueError("unsupported request")


def main():
    engine = Engine()
    for line in sys.stdin.buffer:
        try:
            request = json.loads(line)
            result = engine.dispatch(request["method"], request["params"])
            response = {"id": request["id"], "result": result}
        except Exception:
            # 协议异常按整会话失败处理；不输出可能含用户正文的异常。
            return 1
        print(json.dumps(response, ensure_ascii=True), flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
