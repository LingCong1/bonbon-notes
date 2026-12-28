import assert from "node:assert/strict";
import { test } from "node:test";
import type { DocumentEditorHandle, EditorEvent } from "md-blockkit";
import { createInline, newMetrics } from "./inline.ts";

function setup(response: { text: string; ticket: string; show: boolean; baseline: boolean; source: string }) {
  let next = 1;
  const timers = new Map<number, () => void>();
  const original = (globalThis as { window?: unknown }).window;
  const fakeWindow = {
    setTimeout: (fn: () => void) => { const id = next++; timers.set(id, fn); return id; },
    clearTimeout: (id: number) => { timers.delete(id); },
  };
  (globalThis as { window?: unknown }).window = fakeWindow;
  const feedbacks: Array<[string, string]> = [];
  const decorations: string[] = [];
  const inserts: string[] = [];
  let predictions = 0;
  let token = "t1";
  let before = "线程是";
  const handle = {
    getSelectionSnapshot: () => ({
      token, editable: true, focused: true, composing: false,
      block: { type: "paragraph", path: [0] },
      selection: { start: before.length, end: before.length, collapsed: true, atBlockEnd: true, textBefore: before, selectedText: "", textAfter: "" },
      formats: { strong: false, em: false, u: false, del: false, code: false, link: false },
    }),
    getDocumentSnapshot: () => ({ revision: 1, blocks: [{ type: "paragraph", text: before }] }),
    setCaretDecoration: (request: { text: string }) => { decorations.push(request.text); return "shown" as const; },
    clearCaretDecoration: () => {},
    insertText: (text: string) => { inserts.push(text); before += text; token = "t2"; return true; },
  } as unknown as DocumentEditorHandle;
  const api = {
    predict: async () => { predictions++; return { ok: true as const, data: response }; },
    feedback: async (ticket: string, action: string) => { feedbacks.push([ticket, action]); return { ok: true as const, data: null }; },
  };
  const inline = createInline(api as never, "a.md", newMetrics(), () => {});
  const flush = () => { for (const [id, fn] of [...timers]) { timers.delete(id); fn(); } };
  const restore = () => {
    if (original === undefined) delete (globalThis as { window?: unknown }).window;
    else (globalThis as { window?: unknown }).window = original;
  };
  return { inline, handle, feedbacks, decorations, inserts, flush, restore,
    predictions: () => predictions, setToken: (next: string) => { token = next; },
    event: (e: Partial<EditorEvent>) => inline.event(handle, { type: "input", source: "type", revision: 1, composing: false, focused: true, blockType: "paragraph", blockPath: [0], selection: null, ...e } as EditorEvent) };
}

test("展示灰字后接受会插入文本并记录一次接受", async () => {
  const h = setup({ text: "调度的单位", ticket: "a".repeat(32), show: true, baseline: true, source: "b".repeat(64) });
  try {
    h.event({});
    h.flush();
    await Promise.resolve();
    assert.deepEqual(h.decorations, ["调度的单位"]);
    const accept = h.inline.shortcuts[0]!.run!;
    assert.equal(accept({ key: "Tab", ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, repeat: false }), true);
    h.flush();
    assert.deepEqual(h.inserts, ["调度的单位"]);
    await Promise.resolve();
    assert.deepEqual(h.feedbacks, [["a".repeat(32), "accepted"]]);
  } finally { h.inline.dispose(); h.restore(); }
});

test("输入法组合提交后只请求一次候选", async () => {
  const h = setup({ text: "调度的单位", ticket: "d".repeat(32), show: true, baseline: true, source: "e".repeat(64) });
  try {
    h.event({ type: "composition", composing: true });
    h.event({ type: "composition", composing: false });
    h.event({ type: "input", source: "type" });
    h.flush();
    await Promise.resolve();
    assert.equal(h.predictions(), 1);
    assert.deepEqual(h.decorations, ["调度的单位"]);
  } finally { h.inline.dispose(); h.restore(); }
});

test("组合输入提交后按计时结束时的快照取候选", async () => {
  const h = setup({ text: "调度的单位", ticket: "f".repeat(32), show: true, baseline: true, source: "a".repeat(64) });
  try {
    h.event({ type: "composition", composing: false });
    h.setToken("t2");
    h.flush();
    await Promise.resolve();
    assert.equal(h.predictions(), 1);
    assert.deepEqual(h.decorations, ["调度的单位"]);
  } finally { h.inline.dispose(); h.restore(); }
});

test("接受后继续输入会重新请求候选", async () => {
  const h = setup({ text: "调度的单位", ticket: "a".repeat(32), show: true, baseline: true, source: "b".repeat(64) });
  try {
    h.event({});
    h.flush();
    await Promise.resolve();
    const accept = h.inline.shortcuts[0]!.run!;
    assert.equal(accept({ key: "Tab", ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, repeat: false }), true);
    h.event({});
    h.flush();
    await Promise.resolve();
    assert.equal(h.predictions(), 2);
    assert.equal(h.decorations.length, 2);
    assert.deepEqual(h.feedbacks, [["a".repeat(32), "accepted"]]);
  } finally { h.inline.dispose(); h.restore(); }
});

test("拒绝只记录负反馈，不插入文本", async () => {
  const h = setup({ text: "调度的单位", ticket: "b".repeat(32), show: true, baseline: true, source: "c".repeat(64) });
  try {
    h.event({});
    h.flush();
    await Promise.resolve();
    const reject = h.inline.shortcuts[1]!.run!;
    assert.equal(reject({ key: "Escape", ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, repeat: false }), true);
    await Promise.resolve();
    assert.deepEqual(h.inserts, []);
    assert.deepEqual(h.feedbacks, [["b".repeat(32), "rejected"]]);
  } finally { h.inline.dispose(); h.restore(); }
});
