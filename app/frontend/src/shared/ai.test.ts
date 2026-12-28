import assert from "node:assert/strict";
import { test } from "node:test";
import {
  DEFAULT_THINKING,
  THINKING_SUGGESTIONS,
  connectionMsOf,
  defaultThinkingField,
  isLoopbackBaseUrl,
  modelListOf,
  modelStateOf,
  normalizeBaseUrl,
} from "./ai.ts";

const state = {
  presets: [
    { id: "deepseek", name: "DeepSeek", protocol: "openai", baseUrl: "https://api.deepseek.com/v1" },
    { id: "custom-anthropic", name: "自定义", protocol: "anthropic", baseUrl: "" },
  ],
  configs: [
    {
      id: "c1",
      preset: "custom-anthropic",
      protocol: "anthropic",
      baseUrl: "https://api.anthropic.com",
      model: "claude",
      thinking: "medium",
      thinkingOptions: ["low", "medium", "high"],
      thinkingField: "output_config.effort",
      headers: { "X-Request-Source": "tangzhi" },
      body: { enable_thinking: false, nested: { a: 1 } },
      hasKey: true,
    },
  ],
  rev: "abc",
};

test("modelStateOf 接受合法整份状态并保留扩展配置", () => {
  const parsed = modelStateOf(state);
  assert.ok(parsed !== null);
  assert.equal(parsed.presets.length, 2);
  assert.equal(parsed.configs[0]?.headers["X-Request-Source"], "tangzhi");
  assert.deepEqual(parsed.configs[0]?.thinkingOptions, ["low", "medium", "high"]);
  assert.deepEqual(parsed.configs[0]?.body, { enable_thinking: false, nested: { a: 1 } });
  assert.equal(parsed.rev, "abc");
  assert.deepEqual(modelStateOf({ presets: [], configs: [], rev: "" }), {
    presets: [],
    configs: [],
    rev: "",
  });
});

test("modelStateOf 拒绝畸形响应", () => {
  assert.equal(modelStateOf(null), null);
  assert.equal(modelStateOf("x"), null);
  assert.equal(modelStateOf({ presets: [], configs: [], rev: 1 }), null);
  assert.equal(modelStateOf({ ...state, presets: [{ ...state.presets[0], protocol: "other" }] }), null);
  assert.equal(
    modelStateOf({ ...state, configs: [{ ...state.configs[0], headers: { a: 1 } }] }),
    null,
  );
  assert.equal(
    modelStateOf({ ...state, configs: [{ ...state.configs[0], model: "" }] }),
    null,
  );
  assert.equal(
    modelStateOf({ ...state, configs: [{ ...state.configs[0], hasKey: "yes" }] }),
    null,
  );
  assert.equal(
    modelStateOf({ ...state, configs: [{ ...state.configs[0], thinkingOptions: ["low", 1] }] }),
    null,
  );
});

test("modelListOf 与 connectionMsOf 校验列表和耗时", () => {
  assert.deepEqual(modelListOf({ models: ["a", "b"] }), ["a", "b"]);
  assert.deepEqual(modelListOf({ models: [] }), []);
  assert.equal(modelListOf({ models: [1] }), null);
  assert.equal(modelListOf({}), null);
  assert.equal(modelListOf(null), null);

  assert.equal(connectionMsOf({ ms: 123 }), 123);
  assert.equal(connectionMsOf({ ms: 0 }), 0);
  assert.equal(connectionMsOf({ ms: -1 }), null);
  assert.equal(connectionMsOf({ ms: "123" }), null);
  assert.equal(connectionMsOf({}), null);
});

test("思考默认值与字段名按协议", () => {
  assert.equal(DEFAULT_THINKING, "medium");
  assert.deepEqual([...THINKING_SUGGESTIONS], ["none", "minimal", "low", "medium", "high", "xhigh", "max"]);
  assert.equal(defaultThinkingField("openai"), "reasoning_effort");
  assert.equal(defaultThinkingField("anthropic"), "output_config.effort");
});

test("回环地址判定与后端一致：localhost、::1、127/8", () => {
  for (const raw of [
    "http://127.0.0.1:11434/v1",
    "http://localhost:1234/v1",
    "http://[::1]:8080/v1",
    "https://127.0.0.2/v1",
  ]) {
    assert.equal(isLoopbackBaseUrl(raw), true, raw);
  }
  for (const raw of ["https://api.deepseek.com/v1", "https://localhost.example.com/v1", "", "不是地址"]) {
    assert.equal(isLoopbackBaseUrl(raw), false, raw);
  }
});

test("normalizeBaseUrl 去空白和末尾斜杠", () => {
  assert.equal(normalizeBaseUrl(" https://api.example.com/v1/ "), "https://api.example.com/v1");
  assert.equal(normalizeBaseUrl("https://api.example.com"), "https://api.example.com");
  assert.equal(normalizeBaseUrl("http://127.0.0.1:11434/v1//"), "http://127.0.0.1:11434/v1");
});
