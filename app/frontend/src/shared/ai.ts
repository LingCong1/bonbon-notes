/*
 * AI 模型配置的桥接类型与响应形状校验；不扩写 shared/types.ts。
 * 后端数据形状以 internal/ai 的 State / Config / Preset 为准。
 */

export type ModelProtocol = "openai" | "anthropic";

export interface ModelPreset {
  id: string;
  name: string;
  protocol: ModelProtocol;
  baseUrl: string;
}

export interface ModelConfig {
  id: string;
  preset: string;
  protocol: ModelProtocol;
  baseUrl: string;
  model: string;
  thinking: string;
  thinkingOptions: string[];
  thinkingField: string;
  headers: Record<string, string>;
  body: Record<string, unknown>;
  hasKey: boolean;
}

export interface ModelState {
  presets: ModelPreset[];
  configs: ModelConfig[];
  rev: string;
}

export interface KeyValuePair {
  key: string;
  value: string;
}

/** 对应 internal/ai.SaveInput：入参由生成器产出，这里给出 store 使用的同一形状。 */
export interface SaveModelInput {
  rev: string;
  id: string;
  preset: string;
  baseUrl: string;
  model: string;
  thinking: string;
  thinkingOptions: string[];
  thinkingField: string;
  headers: KeyValuePair[];
  body: KeyValuePair[];
  key: string;
}

/** 对应 internal/ai.ListInput：拉模型列表的草稿。 */
export interface RefreshModelListInput {
  id: string;
  protocol: string;
  baseUrl: string;
  key: string;
}

export const DEFAULT_THINKING = "medium";

export const THINKING_SUGGESTIONS = [
  "none",
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
] as const;

/** 连接测试失败后的提醒：外网连不上可能是地区限制。 */
export const CONNECTION_FAILURE_HINT = "请检查网络，以及所在地区是否可以使用这家厂商。";

export function defaultThinkingField(protocol: string): string {
  return protocol === "anthropic" ? "output_config.effort" : "reasoning_effort";
}

/** 与后端 normalizeBaseURL 同一口径：去首尾空白和末尾斜杠。 */
export function normalizeBaseUrl(raw: string): string {
  const trimmed = raw.trim();
  try {
    return new URL(trimmed).toString().replace(/\/+$/, "");
  } catch {
    return trimmed.replace(/\/+$/, "");
  }
}

/** 与后端 loopback 同一口径：localhost、::1 或 127.0.0.0/8。 */
export function isLoopbackBaseUrl(raw: string): boolean {
  let url: URL;
  try {
    url = new URL(raw.trim());
  } catch {
    return false;
  }
  let host = url.hostname.toLowerCase();
  if (host.startsWith("[") && host.endsWith("]")) {
    host = host.slice(1, -1);
  }
  if (host === "localhost" || host === "::1") {
    return true;
  }
  const parts = host.split(".");
  return (
    parts.length === 4 &&
    parts[0] === "127" &&
    parts.every((part) => /^\d{1,3}$/.test(part) && Number(part) <= 255)
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isProtocol(value: unknown): value is ModelProtocol {
  return value === "openai" || value === "anthropic";
}

function presetOf(raw: unknown): ModelPreset | null {
  if (!isRecord(raw)) {
    return null;
  }
  const { id, name, protocol, baseUrl } = raw;
  if (
    typeof id !== "string" ||
    id === "" ||
    typeof name !== "string" ||
    !isProtocol(protocol) ||
    typeof baseUrl !== "string"
  ) {
    return null;
  }
  return { id, name, protocol, baseUrl };
}

function configOf(raw: unknown): ModelConfig | null {
  if (!isRecord(raw)) {
    return null;
  }
  const {
    id,
    preset,
    protocol,
    baseUrl,
    model,
    thinking,
    thinkingOptions,
    thinkingField,
    headers,
    body,
    hasKey,
  } = raw;
  if (
    typeof id !== "string" ||
    id === "" ||
    typeof preset !== "string" ||
    preset === "" ||
    !isProtocol(protocol) ||
    typeof baseUrl !== "string" ||
    baseUrl === "" ||
    typeof model !== "string" ||
    model === "" ||
    typeof thinking !== "string" ||
    !Array.isArray(thinkingOptions) ||
    thinkingOptions.some((option) => typeof option !== "string") ||
    typeof thinkingField !== "string" ||
    !isRecord(headers) ||
    !isRecord(body) ||
    typeof hasKey !== "boolean"
  ) {
    return null;
  }
  const headerValues: Record<string, string> = {};
  for (const [key, value] of Object.entries(headers)) {
    if (typeof value !== "string") {
      return null;
    }
    headerValues[key] = value;
  }
  return {
    id,
    preset,
    protocol,
    baseUrl,
    model,
    thinking,
    thinkingOptions: [...thinkingOptions],
    thinkingField,
    headers: headerValues,
    body: { ...body },
    hasKey,
  };
}

/** 校验 GetModelConfigs / SaveModelConfig / RemoveModelConfig 返回的整份状态。 */
export function modelStateOf(data: unknown): ModelState | null {
  if (
    !isRecord(data) ||
    !Array.isArray(data.presets) ||
    !Array.isArray(data.configs) ||
    typeof data.rev !== "string"
  ) {
    return null;
  }
  const presets: ModelPreset[] = [];
  for (const raw of data.presets) {
    const preset = presetOf(raw);
    if (preset === null) {
      return null;
    }
    presets.push(preset);
  }
  const configs: ModelConfig[] = [];
  for (const raw of data.configs) {
    const config = configOf(raw);
    if (config === null) {
      return null;
    }
    configs.push(config);
  }
  return { presets, configs, rev: data.rev };
}

/** 校验 RefreshModelList 返回的模型 id 列表。 */
export function modelListOf(data: unknown): string[] | null {
  if (!isRecord(data) || !Array.isArray(data.models)) {
    return null;
  }
  const models: string[] = [];
  for (const raw of data.models) {
    if (typeof raw !== "string") {
      return null;
    }
    models.push(raw);
  }
  return models;
}

/** 校验 TestModelConnection 返回的耗时毫秒数。 */
export function connectionMsOf(data: unknown): number | null {
  if (!isRecord(data)) {
    return null;
  }
  const ms = data.ms;
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms < 0) {
    return null;
  }
  return ms;
}
