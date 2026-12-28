import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { CONNECTION_FAILURE_HINT, isLoopbackBaseUrl } from "../../shared/ai.ts";
import type { ModelConfig } from "../../shared/ai.ts";
import {
  Button,
  ConfirmDialog,
  EmptyState,
  animateRowsEnter,
  animateRowsToPositions,
  cancelMotion,
  captureRowPositions,
  staggerRows,
} from "../../ui-kit/index.ts";
import type { RowPositions } from "../../ui-kit/index.ts";
import { FeedbackNotice } from "./FeedbackNotice.tsx";
import { ModelConfigForm, presetLabel } from "./ModelConfigForm.tsx";
import { VendorLogo } from "./VendorLogo.tsx";
import type { ConnectionTestState, ModelSettingsStore } from "./types.ts";
import "./ai-settings.css";

const CONFIG_ROW = "[data-ai-config]";
const HEADER = ".ai-pane__header";
const LIST = ".ai-configs";

export interface ModelSettingsProps {
  store: ModelSettingsStore;
}

interface TestNotice {
  message: string;
  tone: "ok" | "danger";
}

function keyStateText(config: ModelConfig): string {
  if (config.hasKey) {
    return "已填密钥";
  }
  return isLoopbackBaseUrl(config.baseUrl) ? "无需密钥" : "未配置";
}

function thinkingText(thinking: string): string {
  return thinking === "" ? "不发送" : thinking;
}

function testNotice(test: ConnectionTestState | undefined): TestNotice | null {
  if (test === undefined || test.status === "testing") {
    return null;
  }
  if (test.status === "ok") {
    return { message: `连接正常 · ${test.ms} ms`, tone: "ok" };
  }
  const message =
    test.code === 6010 ? `${test.message} ${CONNECTION_FAILURE_HINT}` : test.message;
  return { message, tone: "danger" };
}

/** 设置 › 模型：已配置厂商列表与添加/编辑草稿；状态只在 store，组件只渲染和转发操作。 */
export function ModelSettings({ store }: ModelSettingsProps) {
  const state = useSyncExternalStore(store.subscribe, store.get, store.get);
  const [removeTarget, setRemoveTarget] = useState<string | null>(null);
  const [paneNode, setPaneNode] = useState<HTMLDivElement | null>(null);
  const paneRef = useRef<HTMLDivElement | null>(null);
  const entered = useRef(false);
  const knownIds = useRef<Set<string>>(new Set());
  const pendingRemoval = useRef<{ positions: RowPositions; id: string } | null>(null);
  const initialLoaded = useRef(state.loaded !== null);
  const wasDraft = useRef(state.draft !== null);
  const lastDraftId = useRef("");
  if (state.draft !== null) {
    lastDraftId.current = state.draft.id;
  }

  const attachPane = useCallback((node: HTMLDivElement | null) => {
    paneRef.current = node;
    setPaneNode(node);
  }, []);

  useEffect(() => {
    void store.load();
    return () => store.close();
  }, [store]);

  useEffect(() => {
    if (paneNode === null) {
      return;
    }
    return () => {
      for (const element of paneNode.querySelectorAll<HTMLElement>(`${CONFIG_ROW}, ${HEADER}`)) {
        cancelMotion(element);
      }
    };
  }, [paneNode]);

  const loaded = state.loaded;

  // 首次加载完成后让标题与列表依次入场；后续列表变化用 FLIP 让剩余行滑到新位置，新行轻量入场。
  useLayoutEffect(() => {
    if (loaded === null) {
      return;
    }
    const ids = loaded.configs.map((config) => config.id);
    const pane = paneRef.current;
    const list = pane?.querySelector<HTMLUListElement>(LIST) ?? null;
    const header = pane?.querySelector<HTMLElement>(HEADER) ?? null;
    if (!entered.current) {
      entered.current = true;
      knownIds.current = new Set(ids);
      if (!initialLoaded.current) {
        if (header !== null) {
          animateRowsEnter([header]);
        }
        if (list !== null) {
          staggerRows(list, CONFIG_ROW);
        }
      }
      return;
    }
    const pending = pendingRemoval.current;
    pendingRemoval.current = null;
    if (list === null) {
      knownIds.current = new Set(ids);
      return;
    }
    if (pending !== null && !ids.includes(pending.id)) {
      animateRowsToPositions(list, pending.positions, CONFIG_ROW);
    }
    const fresh = new Set(ids.filter((id) => !knownIds.current.has(id)));
    if (fresh.size > 0) {
      const entering: HTMLElement[] = [];
      for (const row of list.querySelectorAll<HTMLElement>(CONFIG_ROW)) {
        if (row.dataset.aiConfig !== undefined && fresh.has(row.dataset.aiConfig)) {
          entering.push(row);
        }
      }
      animateRowsEnter(entering);
    }
    knownIds.current = new Set(ids);
  }, [loaded]);

  // 取消或保存后回到列表：编辑的行轻轻刷新一次；新增行由上面的列表入场负责。
  useLayoutEffect(() => {
    const closed = wasDraft.current && state.draft === null;
    wasDraft.current = state.draft !== null;
    if (!closed || loaded === null) {
      return;
    }
    const id = lastDraftId.current;
    if (id === "") {
      return;
    }
    const list = paneRef.current?.querySelector<HTMLUListElement>(LIST) ?? null;
    for (const row of list?.querySelectorAll<HTMLElement>(CONFIG_ROW) ?? []) {
      if (row.dataset.aiConfig === id) {
        animateRowsEnter([row]);
        break;
      }
    }
  }, [state.draft, loaded]);

  const reloadNotice = (
    <FeedbackNotice
      className="ai-pane__error"
      message={state.loadError}
      action={
        <Button variant="secondary" onClick={() => void store.load()}>
          重新读取
        </Button>
      }
    />
  );

  if (loaded === null) {
    return (
      <div
        className="ai-pane"
        ref={attachPane}
        aria-busy={state.loadError === null ? true : undefined}
      >
        {reloadNotice}
      </div>
    );
  }

  const presets = loaded.presets;
  const configs = loaded.configs;
  const draft = state.draft;
  const removing = state.removingId;
  const vendorName = (id: string): string => {
    const preset = presets.find((item) => item.id === id);
    return preset === undefined ? id : presetLabel(preset, presets);
  };

  function confirmRemove(): void {
    const id = removeTarget;
    setRemoveTarget(null);
    if (id === null) {
      return;
    }
    const list = paneRef.current?.querySelector<HTMLUListElement>(LIST) ?? null;
    if (list !== null) {
      for (const row of list.querySelectorAll<HTMLElement>(CONFIG_ROW)) {
        cancelMotion(row);
      }
      pendingRemoval.current = { positions: captureRowPositions(list, CONFIG_ROW), id };
    }
    void store.remove(id);
  }

  return (
    <div className="ai-pane" ref={attachPane}>
      <div className="ai-pane__header">
        <h3 className="ai-pane__title">已配置的厂商</h3>
        <Button
          variant="primary"
          className="ai-pane__add"
          disabled={draft !== null}
          onClick={() => store.openAdd()}
        >
          添加
        </Button>
      </div>
      {reloadNotice}
      <FeedbackNotice message={state.listError} />
      {configs.length === 0 && draft === null ? (
        <EmptyState title="还没有配置模型厂商" />
      ) : null}
      {configs.length === 0 ? null : (
        <ul className="ai-configs">
          {configs.map((config) => {
            const test = state.tests[config.id];
            const testing = test?.status === "testing";
            const isRemoving = removing === config.id;
            const name = vendorName(config.preset);
            const result = testNotice(test);
            return (
              <li className="ai-config" key={config.id} data-ai-config={config.id}>
                <div className="ai-config__line">
                  <VendorLogo presetId={config.preset} name={name} />
                  <div className="ai-config__names">
                    <span className="ai-config__name">{name}</span>
                    <span className="ai-config__model">{config.model}</span>
                  </div>
                </div>
                <div className="ai-config__meta">
                  <span>思考：{thinkingText(config.thinking)}</span>
                  <span className="ai-config__dot" aria-hidden="true">
                    ·
                  </span>
                  <span>{keyStateText(config)}</span>
                </div>
                <div className="ai-config__actions">
                  <Button
                    variant="secondary"
                    className="ai-config__action"
                    disabled={testing || isRemoving}
                    aria-busy={testing || undefined}
                    onClick={() => void store.test(config.id)}
                  >
                    {testing ? "测试中…" : "测试连接"}
                  </Button>
                  <Button
                    variant="ghost"
                    className="ai-config__action"
                    disabled={draft !== null || isRemoving}
                    onClick={() => store.edit(config.id)}
                  >
                    编辑
                  </Button>
                  <Button
                    variant="ghost"
                    className="ai-config__action ai-config__action--danger"
                    disabled={removing !== null}
                    onClick={() => setRemoveTarget(config.id)}
                  >
                    移除
                  </Button>
                </div>
                <FeedbackNotice
                  message={result?.message ?? null}
                  tone={result?.tone ?? "danger"}
                />
              </li>
            );
          })}
        </ul>
      )}
      {draft === null ? null : (
        <ModelConfigForm store={store} draft={draft} presets={presets} />
      )}
      <ConfirmDialog
        open={removeTarget !== null}
        title="移除这个模型配置？"
        description="密钥会一并从系统凭据库删除。"
        confirmLabel="移除"
        cancelLabel="取消"
        danger
        onConfirm={confirmRemove}
        onCancel={() => setRemoveTarget(null)}
      />
    </div>
  );
}
