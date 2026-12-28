"""24 个场景的 Beta-Bernoulli 决策；不保存正文或词项。"""

from uuid import uuid4


class Decision:
    def __init__(self, counts):
        if len(counts) != 24 or not all(
            len(pair) == 2 and all(type(n) is int and 0 <= n < 2**32 for n in pair)
            for pair in counts
        ):
            raise ValueError("invalid model")
        self.counts = counts
        self.pending = {}

    def predict(self, match, current):
        if not match:
            return {}
        text, source, size, strong, frequency = match
        length = 0 if size < 5 else 1 if size < 10 else 2
        bucket = length * 8 + (source == current) * 4 + (len(text) > 8) * 2 + strong
        yes, no = self.counts[bucket]
        # 内容证据作为四次先验观测；个人反馈越多，先验占比越低。
        prior = 0.48 + 0.09 * length + 0.10 * strong + 0.06 * (source == current)
        prior += 0.05 * (frequency > 1) - 0.06 * (len(text) > 8)
        posterior = (4 * prior + yes) / (4 + yes + no)
        # 初始门槛偏低，让有明确后文的候选先展示；过长或过短只保留轻微代价。
        threshold = 0.48 + 0.02 * (len(text) > 8) + 0.02 * (len(text) == 2)
        show = posterior >= threshold
        ticket = uuid4().hex
        if show:
            if len(self.pending) >= 32:
                self.pending.pop(next(iter(self.pending)))
            self.pending[ticket] = bucket
        return dict(text=text, source=source, ticket=ticket, show=show, baseline=prior >= threshold)

    def feedback(self, ticket, action):
        if action not in ("accepted", "rejected", "undone"):
            raise ValueError("invalid action")
        bucket = self.pending.pop(ticket, None)
        if bucket is not None:
            self.counts[bucket][int(action != "accepted")] += 1
        return self.counts
