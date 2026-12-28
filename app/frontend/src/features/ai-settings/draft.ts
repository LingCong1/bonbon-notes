/*
 * 模型配置表单草稿的纯变换：默认值、派生字段、配置快照。
 * 不发请求、不碰外部状态，store 负责编排和写回。
 */
import {
  DEFAULT_THINKING,
  defaultThinkingField,
  isLoopbackBaseUrl,
  normalizeBaseUrl,
  type KeyValuePair,
  type ModelConfig,
  type ModelPreset,
  type ModelState,
  type RefreshModelListInput,
  type SaveModelInput,
} from "../../shared/ai.ts";
import type { ExtraRow, ModelDraft } from "./types.ts";

/** 正在编辑的已保存配置的目标快照，用来判断保存时是否换了地址。 */
export interface OriginalTarget {
  preset: string;
  baseUrl: string;
  hasKey: boolean;
}

/** 对象键排序后的 JSON，用来比较配置是否被改过。 */
export function stableJson(value: unknown): string {
  if (Array.isArray(value)) {
    return `[${value.map(stableJson).join(",")}]`;
  }
  if (value !== null && typeof value === "object") {
    const record = value as Record<string, unknown>;
    return `{${Object.keys(record)
      .sort()
      .map((key) => `${JSON.stringify(key)}:${stableJson(record[key])}`)
      .join(",")}}`;
  }
  return JSON.stringify(value) ?? "null";
}

export function without<T>(record: Record<string, T>, id: string): Record<string, T> {
  if (!Object.hasOwn(record, id)) {
    return record;
  }
  const next = { ...record };
  delete next[id];
  return next;
}

function rowPairs(rows: readonly ExtraRow[]): KeyValuePair[] {
  return rows.map(({ key, value }) => ({ key, value }));
}

function bodyValueText(value: unknown): string {
  return typeof value === "string" ? value : (JSON.stringify(value) ?? "");
}

/** 候选等级：去空白、按首次出现去重并保留顺序。 */
export function normalizeThinkingOptions(values: readonly string[]): string[] {
  const out: string[] = [];
  for (const raw of values) {
    const value = raw.trim();
    if (value !== "" && !out.includes(value)) {
      out.push(value);
    }
  }
  return out;
}

export function withThinkingOptionAdded(draft: ModelDraft, raw: string): ModelDraft {
  const value = raw.trim();
  if (value === "" || draft.thinkingOptions.includes(value)) {
    return draft;
  }
  const first = draft.thinkingOptions.length === 0 && draft.thinking === "";
  return {
    ...draft,
    thinkingOptions: [...draft.thinkingOptions, value],
    thinking: first ? value : draft.thinking,
    error: null,
  };
}

export function withThinkingOptionRemoved(draft: ModelDraft, value: string): ModelDraft {
  if (!draft.thinkingOptions.includes(value)) {
    return draft;
  }
  return {
    ...draft,
    thinkingOptions: draft.thinkingOptions.filter((item) => item !== value),
    thinking: draft.thinking === value ? "" : draft.thinking,
    error: null,
  };
}

/** 新建草稿：默认选第一个预设、思考等级 medium、字段名按协议默认。 */
export function freshDraft(preset: ModelPreset, config: ModelConfig | null): ModelDraft {
  const custom = preset.baseUrl === "";
  const baseUrl = custom ? (config?.baseUrl ?? "") : preset.baseUrl;
  const defaultField = defaultThinkingField(config?.protocol ?? preset.protocol);
  const thinking = config === null ? DEFAULT_THINKING : config.thinking;
  const savedOptions =
    config === null ? [DEFAULT_THINKING] : normalizeThinkingOptions(config.thinkingOptions ?? []);
  const thinkingOptions =
    thinking !== "" && !savedOptions.includes(thinking) ? [thinking, ...savedOptions] : savedOptions;
  return {
    id: config?.id ?? "",
    preset: preset.id,
    protocol: preset.protocol,
    isCustom: custom,
    baseUrl,
    model: config?.model ?? "",
    thinking,
    thinkingOptions,
    thinkingField:
      config === null || config.thinkingField === "" ? defaultField : config.thinkingField,
    headers:
      config === null
        ? []
        : Object.entries(config.headers).map(([key, value]) => ({ key, value })),
    body:
      config === null
        ? []
        : Object.entries(config.body).map(([key, value]) => ({
            key,
            value: bodyValueText(value),
          })),
    key: "",
    models: [],
    fetchingModels: false,
    fetchError: null,
    keyRequired: false,
    keepExistingKey: false,
    saving: false,
    error: null,
  };
}

export function saveInputOf(rev: string, draft: ModelDraft): SaveModelInput {
  return {
    rev,
    id: draft.id,
    preset: draft.preset,
    baseUrl: draft.isCustom ? draft.baseUrl : "",
    model: draft.model,
    thinking: draft.thinking,
    thinkingOptions: [...draft.thinkingOptions],
    thinkingField: draft.thinkingField,
    headers: rowPairs(draft.headers),
    body: rowPairs(draft.body),
    key: draft.key,
  };
}

export function listInputOf(draft: ModelDraft): RefreshModelListInput {
  return {
    id: draft.id,
    protocol: draft.protocol,
    baseUrl: draft.baseUrl,
    key: draft.key,
  };
}

/** 重算随预设、地址和原配置变化的派生字段。 */
export function deriveDraft(
  loaded: ModelState,
  base: ModelDraft,
  original: OriginalTarget | null,
): ModelDraft {
  const preset = loaded.presets.find((item) => item.id === base.preset);
  const protocol = preset?.protocol ?? base.protocol;
  const isCustom = preset !== undefined && preset.baseUrl === "";
  const baseUrl = preset === undefined ? base.baseUrl : isCustom ? base.baseUrl : preset.baseUrl;
  const targetChanged =
    base.id === "" ||
    original === null ||
    original.preset !== base.preset ||
    normalizeBaseUrl(original.baseUrl) !== normalizeBaseUrl(baseUrl);
  return {
    ...base,
    protocol,
    isCustom,
    baseUrl,
    keyRequired: targetChanged && !isLoopbackBaseUrl(baseUrl),
    keepExistingKey: base.id !== "" && !targetChanged && (original?.hasKey ?? false),
  };
}
