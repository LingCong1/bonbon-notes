/*
 * 模型设置页的状态与接口契约：组件、store 和组合根都按这里的形状对接。
 */
import type { Outcome } from "../../shared/call.ts";
import type {
  ModelProtocol,
  ModelState,
  RefreshModelListInput,
  SaveModelInput,
} from "../../shared/ai.ts";

export type ExtraGroup = "headers" | "body";

export interface ExtraRow {
  key: string;
  value: string;
}

export type ConnectionTestState =
  | { status: "testing" }
  | { status: "ok"; ms: number }
  | { status: "failed"; code: number; message: string };

/** 表单草稿：密钥只在内存里，保存或取消后清空。派生字段由 store 计算，组件只渲染。 */
export interface ModelDraft {
  id: string;
  preset: string;
  protocol: ModelProtocol;
  isCustom: boolean;
  baseUrl: string;
  model: string;
  thinking: string;
  thinkingOptions: string[];
  thinkingField: string;
  headers: ExtraRow[];
  body: ExtraRow[];
  key: string;
  models: string[];
  fetchingModels: boolean;
  fetchError: string | null;
  keyRequired: boolean;
  keepExistingKey: boolean;
  saving: boolean;
  error: string | null;
}

export interface ModelSettingsState {
  status: "idle" | "loading" | "ready" | "error";
  loaded: ModelState | null;
  loadError: string | null;
  listError: string | null;
  removingId: string | null;
  tests: Record<string, ConnectionTestState>;
  draft: ModelDraft | null;
}

export interface ModelSettingsDeps {
  getModelConfigs(): Promise<Outcome<ModelState>>;
  saveModelConfig(input: SaveModelInput): Promise<Outcome<ModelState>>;
  removeModelConfig(id: string): Promise<Outcome<ModelState>>;
  refreshModelList(
    input: RefreshModelListInput,
    signal?: AbortSignal,
  ): Promise<Outcome<string[] | null>>;
  testModelConnection(id: string, signal?: AbortSignal): Promise<Outcome<number | null>>;
}

export interface ModelSettingsStore {
  get(): ModelSettingsState;
  subscribe(listener: () => void): () => void;
  /** 读取整份配置；并发调用共用一次请求。 */
  load(): Promise<void>;
  openAdd(): void;
  edit(id: string): void;
  /** 关闭表单草稿并清空密钥，保留已读列表。 */
  cancelForm(): void;
  /** 取消在途拉列表与连接测试，保留表单与已有结果（设置弹窗关闭时立即调用）。 */
  cancelPending(): void;
  /** 关闭设置页：取消在途请求与测试结果，清空草稿和密钥。 */
  close(): void;
  setPreset(presetId: string): void;
  setBaseUrl(value: string): void;
  setModel(value: string): void;
  setThinking(value: string): void;
  addThinkingOption(value: string): void;
  removeThinkingOption(value: string): void;
  setThinkingField(value: string): void;
  setKey(value: string): void;
  addRow(group: ExtraGroup): void;
  setRow(group: ExtraGroup, index: number, part: "key" | "value", value: string): void;
  removeRow(group: ExtraGroup, index: number): void;
  fetchModels(): Promise<void>;
  save(): Promise<void>;
  test(id: string): Promise<void>;
  remove(id: string): Promise<void>;
}
