import { useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import { completionApi } from "../api/completion.ts";
import { createInline, newMetrics } from "../features/completion/inline.ts";

interface Source { path: string; mtime: number }

/** 仅依赖目录元数据；正文由 Go 经现有读取契约核验。删除优先，一次只提交一篇。 */
function synchronize(api: ReturnType<typeof completionApi>, fail: (message: string) => void) {
  const known = new Map<string, number>();
  const pending = new Map<string, number>();
  let busy = false;
  let stopped = false;
  let timer: number | undefined;
  async function next() {
    if (busy || stopped || !pending.size) return;
    busy = true;
    const [path, mtime] = pending.entries().next().value!;
    pending.delete(path);
    const result = await api.sync(path, mtime);
    busy = false;
    if (stopped) return;
    if (!result.ok) return fail(result.message);
    if (mtime && result.data) known.set(path, mtime);
    else known.delete(path);
    timer = window.setTimeout(() => void next(), 15);
  }
  return {
    change(rows: readonly Source[]) {
      // StrictMode 挂载后会先执行一次清理；目录变化时重新激活。
      stopped = false;
      const latest = [...rows].sort((a, b) => b.mtime - a.mtime).slice(0, 256);
      const wanted = new Set(latest.map((row) => row.path));
      pending.clear();
      for (const path of known.keys()) if (!wanted.has(path)) pending.set(path, 0);
      for (const { path, mtime } of latest) if (known.get(path) !== mtime) pending.set(path, mtime);
      void next();
    },
    stop() { stopped = true; window.clearTimeout(timer); },
  };
}

/** 按库装配，关闭时不订阅编辑事件，不构建语料。 */
export function useCompletion(gen: number, rows: readonly Source[] | null, path?: string) {
  const api = useMemo(() => completionApi(gen), [gen]);
  const [metrics] = useState(newMetrics);
  const request = useRef(0);
  const [state, set] = useState({ enabled: false, busy: true, error: "", gen: 0 });
  const active = state.gen === gen && state.enabled && !state.busy && !state.error;
  const fail = useMemo(() => (error: string) => {
    set((old) => old.gen === gen && !old.busy ? { ...old, enabled: false, error } : old);
  }, [gen]);
  const configure = useCallback(async (action: Parameters<typeof api.configure>[0]) => {
    const id = ++request.current;
    set((old) => ({ ...old, gen, busy: true, error: "" }));
    const result = await api.configure(action);
    if (id !== request.current) return;
    set((old) => {
      if (old.gen !== gen) return old;
      if (!result.ok) return { ...old, busy: false, error: result.message };
      return { enabled: result.data === true, gen, busy: false, error: "" };
    });
  }, [api, gen]);
  useLayoutEffect(() => {
    Object.assign(metrics, newMetrics());
    void configure("load");
  }, [configure, metrics]);
  const inline = useMemo(() => active && path ? createInline(api, path, metrics, fail) : undefined,
    [active, api, path, metrics, fail]);
  useLayoutEffect(() => () => inline?.dispose(), [inline]);
  const sync = useMemo(() => active ? synchronize(api, fail) : null, [active, api, fail]);
  useLayoutEffect(() => () => sync?.stop(), [sync]);
  useLayoutEffect(() => {
    if (rows && sync) sync.change(rows);
  }, [rows, sync, inline]);
  return {
    inline, enabled: state.enabled, busy: state.busy || !gen, error: state.error,
    toggle: () => void configure(state.enabled && !state.error ? "disable" : "enable"),
    reset: () => void configure("reset").then(() => Object.assign(metrics, newMetrics())),
  };
}
