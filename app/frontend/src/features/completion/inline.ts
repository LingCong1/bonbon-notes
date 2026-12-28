import type { DocumentEditorHandle, EditorEvent, EditorShortcut } from "md-blockkit";
import type { completionApi } from "../../api/completion.ts";
import type { CompletionSuggestion } from "../../shared/types.ts";

type Api = ReturnType<typeof completionApi>;

/** 只统计当前会话的计数，不把文本写入日志或学习文件。 */
export function newMetrics() {
  return { queries: 0, candidates: 0, shown: 0, accepted: 0, rejected: 0, undone: 0,
    savedChars: 0, baselineDifferences: 0, shadowSamples: 0, shadowHits: 0 };
}

/** 每次切篇或停止时销毁；灰字始终使用编辑器原生令牌。 */
export function createInline(api: Api, path: string, metrics: ReturnType<typeof newMetrics>, fail: (message: string) => void) {
  let editor: DocumentEditorHandle | null = null;
  let generation = 0;
  let timer: number | undefined;
  let visible: (CompletionSuggestion & { token: string }) | null = null;
  let shadow: { before: string; text: string; block: number } | null = null;
  let accepted: CompletionSuggestion | null = null;
  let settleTimer: number | undefined;
  let pendingComposition = false;

  function clear() {
    generation++;
    window.clearTimeout(timer);
    visible = null;
    editor?.clearCaretDecoration();
  }
  function feedback(item: CompletionSuggestion, action: "accepted" | "rejected" | "undone") {
    metrics[action]++;
    const chars = Array.from(item.text).length;
    if (action === "accepted") metrics.savedChars += chars;
    if (action === "undone") metrics.savedChars -= chars;
    void api.feedback(item.ticket, action).then((result) => {
      if (!result.ok) fail(result.message);
    });
  }
  function settle(undo = false) {
    window.clearTimeout(settleTimer);
    if (accepted) feedback(accepted, undo ? "undone" : "accepted");
    accepted = null;
  }
  function observe(before: string, block: number) {
    if (!shadow) return;
    if (shadow.block !== block || !before.startsWith(shadow.before)) {
      shadow = null;
      return;
    }
    const typed = Array.from(before.slice(shadow.before.length));
    const prefix = Array.from(shadow.text).slice(0, 3).join("");
    if (typed.length < Array.from(prefix).length) return;
    metrics.shadowSamples++;
    if (typed.join("").startsWith(prefix)) metrics.shadowHits++;
    shadow = null;
  }
  function schedule(handle: DocumentEditorHandle) {
    const epoch = generation;
    timer = window.setTimeout(() => {
      timer = undefined;
      pendingComposition = false;
      void predict(handle, epoch);
    }, 300);
  }
  async function predict(handle: DocumentEditorHandle, epoch: number) {
    const snapshot = handle.getSelectionSnapshot();
    if (!snapshot?.editable || !snapshot.focused || snapshot.composing ||
      snapshot.block?.type !== "paragraph" || snapshot.block.path.length !== 1 ||
      !snapshot.selection?.collapsed || !snapshot.selection.atBlockEnd || snapshot.formats.code || snapshot.formats.link) return;
    const token = snapshot.token;
    const before = snapshot.selection.textBefore;
    const context = Array.from(before.slice(-128)).slice(-64).join("");
    if (!/[\p{L}\p{N}]{3}$/u.test(context)) return;
    const index = snapshot.block.path[0];
    if (index === undefined) return;
    const local = handle.getDocumentSnapshot().blocks.slice(Math.max(0, index - 32), index)
      .filter((block) => block.type === "paragraph" && block.text.length <= 1024)
      .map((block) => block.text).reverse();
    const result = await api.predict(path, context, local);
    if (!result.ok) return fail(result.message);
    if (epoch !== generation || handle.getSelectionSnapshot()?.token !== token) return;
    metrics.queries++;
    const item = result.data;
    if (!item?.text || !item.ticket) {
      shadow = null;
      return;
    }
    metrics.candidates++;
    if (item.baseline !== item.show) metrics.baselineDifferences++;
    if (!item.show) {
      shadow = { before, block: index, text: item.text };
      return;
    }
    shadow = null;
    if (handle.setCaretDecoration({ token, text: item.text }) === "shown") {
      visible = { ...item, token };
      metrics.shown++;
    }
  }
  function event(handle: DocumentEditorHandle, e: EditorEvent) {
    editor = handle;
    if (e.type === "selection" || e.type === "focus") return;
    if (e.type === "composition" && e.composing) {
      pendingComposition = false;
      clear();
      shadow = null;
      return;
    }
    clear();
    if (e.type === "document" || e.type === "input") settle(e.source === "undo");
    else if (e.type === "blur") settle();
    if (e.type === "document" && e.source === "command" && pendingComposition) {
      // 组合输入提交后编辑器还会补发一次内容命令，等它落稳再计时。
      clear();
      schedule(handle);
      return;
    }
    if (e.type === "composition" && !e.composing) {
      pendingComposition = true;
      schedule(handle);
      return;
    }
    pendingComposition = false;
    if (e.type !== "input" || e.source !== "type") {
      shadow = null;
      return;
    }
    const snapshot = handle.getSelectionSnapshot();
    if (!snapshot?.selection || snapshot.composing) return;
    observe(snapshot.selection.textBefore, snapshot.block?.path[0] ?? -1);
    schedule(handle);
  }
  function choose(accept: boolean) {
    const item = visible;
    if (!item || !editor || editor.getSelectionSnapshot()?.token !== item.token) return false;
    clear();
    if (!accept) {
      feedback(item, "rejected");
      return true;
    }
    if (!editor.insertText(item.text, { expectedToken: item.token })) return false;
    accepted = item;
    settleTimer = window.setTimeout(() => settle(), 1500);
    return true;
  }
  const shortcuts: EditorShortcut[] = [
    { id: "completion:accept", label: "接受补全", keys: "Tab", run: () => choose(true) },
    { id: "completion:reject", label: "拒绝补全", keys: "Escape", run: () => choose(false) },
  ];
  return {
    event, shortcuts,
    hidden() { visible = null; },
    invalidate() { pendingComposition = false; clear(); shadow = null; },
    dispose() { pendingComposition = false; clear(); settle(); editor = null; shadow = null; },
  };
}
