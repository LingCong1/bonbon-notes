import assert from "node:assert/strict";
import { test } from "node:test";
import type { Outcome } from "../../shared/call.ts";
import type {
  ModelConfig,
  ModelState,
  RefreshModelListInput,
  SaveModelInput,
} from "../../shared/ai.ts";
import { createModelSettingsStore } from "./store.ts";
import type { ModelSettingsDeps } from "./types.ts";

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

const PRESETS: ModelState["presets"] = [
  { id: "deepseek", name: "DeepSeek", protocol: "openai", baseUrl: "https://api.deepseek.com/v1" },
  { id: "ollama", name: "Ollama", protocol: "openai", baseUrl: "http://127.0.0.1:11434/v1" },
  { id: "anthropic", name: "Claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com" },
  { id: "custom-openai", name: "自定义", protocol: "openai", baseUrl: "" },
];

function config(overrides: Partial<ModelConfig> = {}): ModelConfig {
  return {
    id: "c1",
    preset: "deepseek",
    protocol: "openai",
    baseUrl: "https://api.deepseek.com/v1",
    model: "deepseek-chat",
    thinking: "medium",
    thinkingOptions: ["medium"],
    thinkingField: "reasoning_effort",
    headers: {},
    body: {},
    hasKey: true,
    ...overrides,
  };
}

function state(configs: ModelConfig[] = [], rev = "rev-1"): ModelState {
  return { presets: PRESETS, configs, rev };
}

interface FakeDeps {
  deps: ModelSettingsDeps;
  calls: {
    load: number;
    save: SaveModelInput[];
    remove: string[];
    list: RefreshModelListInput[];
    test: string[];
  };
  signals: AbortSignal[];
}

function fakeDeps(overrides: Partial<ModelSettingsDeps> = {}): FakeDeps {
  const calls: FakeDeps["calls"] = { load: 0, save: [], remove: [], list: [], test: [] };
  const signals: AbortSignal[] = [];
  const deps: ModelSettingsDeps = {
    getModelConfigs: async () => {
      calls.load += 1;
      return { ok: true, data: state() };
    },
    saveModelConfig: async (input) => {
      calls.save.push(input);
      return { ok: true, data: state([config({ id: input.id || "new-id", model: input.model })]) };
    },
    removeModelConfig: async (id) => {
      calls.remove.push(id);
      return { ok: true, data: state([]) };
    },
    refreshModelList: async (input, signal) => {
      calls.list.push(input);
      if (signal !== undefined) {
        signals.push(signal);
      }
      return { ok: true, data: ["m1", "m2"] };
    },
    testModelConnection: async (id, signal) => {
      calls.test.push(id);
      if (signal !== undefined) {
        signals.push(signal);
      }
      return { ok: true, data: 123 };
    },
    ...overrides,
  };
  return { deps, calls, signals };
}

test("load 读取整份状态；失败显示内联错误，可重新读取", async () => {
  let fail = true;
  const { deps } = fakeDeps({
    getModelConfigs: async () =>
      fail
        ? { ok: false, code: 6002, message: "读不到模型配置，请检查 models.json 后重试" }
        : { ok: true, data: state([config()]) },
  });
  const store = createModelSettingsStore(deps);
  await store.load();
  assert.equal(store.get().status, "error");
  assert.equal(store.get().loadError, "读不到模型配置，请检查 models.json 后重试");
  assert.equal(store.get().loaded, null);

  fail = false;
  await store.load();
  assert.equal(store.get().status, "ready");
  assert.equal(store.get().loadError, null);
  assert.equal(store.get().loaded?.configs.length, 1);
});

test("添加草稿默认值与派生：medium、按协议的字段名、外部必填密钥、回环可空", async () => {
  const { deps } = fakeDeps();
  const store = createModelSettingsStore(deps);
  await store.load();
  store.openAdd();
  let draft = store.get().draft;
  assert.ok(draft !== null);
  assert.equal(draft.preset, "deepseek");
  assert.equal(draft.thinking, "medium");
  assert.deepEqual(draft.thinkingOptions, ["medium"]);
  assert.equal(draft.thinkingField, "reasoning_effort");
  assert.equal(draft.keyRequired, true);
  assert.equal(draft.keepExistingKey, false);

  store.setPreset("ollama");
  draft = store.get().draft!;
  assert.equal(draft.protocol, "openai");
  assert.equal(draft.baseUrl, "http://127.0.0.1:11434/v1");
  assert.equal(draft.keyRequired, false);

  store.setPreset("anthropic");
  draft = store.get().draft!;
  assert.equal(draft.protocol, "anthropic");
  assert.equal(draft.thinkingField, "output_config.effort");
  assert.equal(draft.keyRequired, true);
});

test("思考等级多标签候选：添加去重、选择、移除当前清空；保存带上候选", async () => {
  const { deps, calls } = fakeDeps();
  const store = createModelSettingsStore(deps);
  await store.load();
  store.openAdd();
  assert.deepEqual(store.get().draft?.thinkingOptions, ["medium"]);

  store.addThinkingOption(" high ");
  store.addThinkingOption("medium");
  store.addThinkingOption("  ");
  assert.deepEqual(store.get().draft?.thinkingOptions, ["medium", "high"]);

  store.setThinking("high");
  store.removeThinkingOption("medium");
  assert.equal(store.get().draft?.thinking, "high");
  store.removeThinkingOption("high");
  assert.equal(store.get().draft?.thinking, "");
  assert.deepEqual(store.get().draft?.thinkingOptions, []);

  store.addThinkingOption("low");
  assert.equal(store.get().draft?.thinking, "low");
  store.setPreset("ollama");
  store.setModel("m");
  await store.save();
  assert.deepEqual(calls.save[0]?.thinkingOptions, ["low"]);
  assert.equal(calls.save[0]?.thinking, "low");
});

test("编辑旧配置无候选时把当前等级补成标签；当前不在候选里也补进", async () => {
  const legacy = config({ thinking: "high", thinkingOptions: [] });
  const store = createModelSettingsStore(
    fakeDeps({ getModelConfigs: async () => ({ ok: true, data: state([legacy]) }) }).deps,
  );
  await store.load();
  store.edit("c1");
  assert.deepEqual(store.get().draft?.thinkingOptions, ["high"]);
  assert.equal(store.get().draft?.thinking, "high");

  const partial = config({ id: "c2", thinking: "high", thinkingOptions: ["low", "medium"] });
  const store2 = createModelSettingsStore(
    fakeDeps({ getModelConfigs: async () => ({ ok: true, data: state([partial]) }) }).deps,
  );
  await store2.load();
  store2.edit("c2");
  assert.deepEqual(store2.get().draft?.thinkingOptions, ["high", "low", "medium"]);
});

test("换协议时字段名随默认，改过后保留；换厂商或改地址清掉已拉到的模型列表", async () => {
  const { deps, calls } = fakeDeps();
  const store = createModelSettingsStore(deps);
  await store.load();
  store.openAdd();
  store.setModel("m");
  await store.fetchModels();
  assert.deepEqual(store.get().draft?.models, ["m1", "m2"]);
  assert.deepEqual(calls.list[0], {
    id: "",
    protocol: "openai",
    baseUrl: "https://api.deepseek.com/v1",
    key: "",
  });

  store.setThinkingField("x.effort");
  store.setPreset("anthropic");
  assert.equal(store.get().draft?.thinkingField, "x.effort");
  await store.fetchModels();
  store.setPreset("deepseek");
  assert.equal(store.get().draft?.thinkingField, "x.effort");

  store.setThinkingField("reasoning_effort");
  store.setPreset("custom-openai");
  store.setBaseUrl("https://api.example.com/v1");
  store.setModel("x");
  await store.fetchModels();
  assert.equal(store.get().draft?.models.length, 2);
  assert.equal(store.get().draft?.keyRequired, true);
  store.setBaseUrl("https://api.example.com/v2");
  assert.deepEqual(store.get().draft?.models, []);
});

test("编辑已有配置：字段回填，未换目标时密钥可留空；换目标后密钥必填", async () => {
  const cfg = config({
    headers: { "X-Source": "tangzhi" },
    body: { enable_thinking: false, top_k: 40 },
  });
  const { deps, calls } = fakeDeps({
    getModelConfigs: async () => ({ ok: true, data: state([cfg]) }),
    saveModelConfig: async (input) => {
      calls.save.push(input);
      return { ok: true, data: state([cfg], "rev-2") };
    },
  });
  const store = createModelSettingsStore(deps);
  await store.load();
  store.edit(cfg.id);
  const draft = store.get().draft!;
  assert.equal(draft.model, "deepseek-chat");
  assert.equal(draft.thinking, "medium");
  assert.equal(draft.key, "");
  assert.equal(draft.keyRequired, false);
  assert.equal(draft.keepExistingKey, true);
  assert.deepEqual(draft.headers, [{ key: "X-Source", value: "tangzhi" }]);
  assert.deepEqual(draft.body, [
    { key: "enable_thinking", value: "false" },
    { key: "top_k", value: "40" },
  ]);

  // 同一目标不带密钥保存：沿用旧密钥，key 传空串，id 不变。
  await store.save();
  assert.equal(calls.save.length, 1);
  assert.equal(calls.save[0]?.id, "c1");
  assert.equal(calls.save[0]?.key, "");
  assert.equal(calls.save[0]?.headers.length, 1);
  assert.equal(calls.save[0]?.body.length, 2);
  assert.equal(store.get().draft, null);

  // 换成回环地址：换目标但不需要密钥。
  store.edit(cfg.id);
  store.setPreset("ollama");
  assert.equal(store.get().draft?.keyRequired, false);
  assert.equal(store.get().draft?.keepExistingKey, false);
  await store.save();
  assert.equal(calls.save.length, 2);
  assert.equal(calls.save[1]?.preset, "ollama");

  // 换成外部厂商：密钥必填，未填时不发请求并内联提示。
  store.edit(cfg.id);
  store.setPreset("anthropic");
  assert.equal(store.get().draft?.keyRequired, true);
  await store.save();
  assert.equal(calls.save.length, 2);
  assert.equal(store.get().draft?.error, "请先填写密钥");
});

test("保存成功回到列表并整份替换状态", async () => {
  const savedState = state([config({ id: "new-id", model: "m" })], "rev-2");
  const { deps, calls } = fakeDeps({
    saveModelConfig: async (input) => {
      calls.save.push(input);
      return { ok: true, data: savedState };
    },
  });
  const store = createModelSettingsStore(deps);
  await store.load();
  store.openAdd();
  store.setPreset("ollama");
  store.setModel("m");
  await store.save();
  assert.equal(calls.save.length, 1);
  assert.equal(store.get().draft, null);
  assert.equal(store.get().loaded, savedState);
  assert.equal(store.get().listError, null);
});

test("保存 6004/6005 留在表单并清掉 saving；6003 关闭表单并重新读取", async () => {
  let failCode = 6004;
  let loads = 0;
  const store = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => {
        loads += 1;
        return { ok: true, data: state([config()], `rev-${loads}`) };
      },
      saveModelConfig: async () =>
        failCode === 0
          ? { ok: true, data: state([config()], "rev-ok") }
          : { ok: false, code: failCode, message: "保存失败" },
    }).deps,
  );
  await store.load();
  store.openAdd();
  store.setPreset("ollama");
  store.setModel("m");
  await store.save();
  assert.equal(store.get().draft?.saving, false);
  assert.equal(store.get().draft?.error, "保存失败");
  assert.equal(store.get().loaded?.configs.length, 1);

  failCode = 6005;
  await store.save();
  assert.equal(store.get().draft?.error, "保存失败");

  failCode = 6003;
  await store.save();
  assert.equal(store.get().draft, null);
  assert.equal(store.get().listError, "保存失败");
  assert.equal(loads, 2);
});

test("本地密钥必填：换厂商后没填密钥不调用保存", async () => {
  const { deps, calls } = fakeDeps();
  const store = createModelSettingsStore(deps);
  await store.load();
  store.openAdd();
  store.setModel("m");
  await store.save();
  assert.equal(calls.save.length, 0);
  assert.equal(store.get().draft?.error, "请先填写密钥");

  store.setKey("  ");
  await store.save();
  assert.equal(calls.save.length, 0);

  store.setKey("sk-1");
  await store.save();
  assert.equal(calls.save.length, 1);
  assert.equal(calls.save[0]?.key, "sk-1");
});

test("拉模型列表：失败内联显示；迟到回包不覆盖新草稿或已关闭草稿", async () => {
  let gate = deferred<Outcome<string[] | null>>();
  const signals: AbortSignal[] = [];
  const store = createModelSettingsStore(
    fakeDeps({
      refreshModelList: async (_input, signal) => {
        if (signal !== undefined) {
          signals.push(signal);
        }
        return gate.promise;
      },
    }).deps,
  );
  await store.load();
  store.openAdd();
  store.setPreset("ollama");
  store.setModel("m");
  const first = store.fetchModels();
  assert.equal(store.get().draft?.fetchingModels, true);
  gate.resolve({ ok: false, code: 6010, message: "连不上模型服务，检查网络或代理" });
  await first;
  assert.equal(store.get().draft?.fetchingModels, false);
  assert.equal(store.get().draft?.fetchError, "连不上模型服务，检查网络或代理");

  gate = deferred<Outcome<string[] | null>>();
  store.setPreset("deepseek");
  const pending = store.fetchModels();
  store.setPreset("ollama");
  gate.resolve({ ok: true, data: ["late"] });
  await pending;
  assert.deepEqual(store.get().draft?.models, []);
  assert.equal(store.get().draft?.preset, "ollama");

  gate = deferred<Outcome<string[] | null>>();
  store.setPreset("deepseek");
  const closing = store.fetchModels();
  store.close();
  gate.resolve({ ok: true, data: ["late-again"] });
  await closing;
  assert.equal(store.get().draft, null);
  assert.equal(signals.length > 0, true);
});

test("测试连接：同一配置只发一个；成功显示耗时、失败显示文案；取消为中性", async () => {
  let gate = deferred<Outcome<number | null>>();
  const calls: string[] = [];
  const signals: AbortSignal[] = [];
  const store = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => ({ ok: true, data: state([config()]) }),
      testModelConnection: async (id, signal) => {
        calls.push(id);
        if (signal !== undefined) signals.push(signal);
        return gate.promise;
      },
    }).deps,
  );
  await store.load();
  const first = store.test("c1");
  const second = store.test("c1");
  assert.equal(calls.length, 1);
  assert.equal(store.get().tests.c1?.status, "testing");
  gate.resolve({ ok: true, data: 1234 });
  await Promise.all([first, second]);
  assert.deepEqual(store.get().tests.c1, { status: "ok", ms: 1234 });

  gate = deferred<Outcome<number | null>>();
  const failed = store.test("c1");
  gate.resolve({ ok: false, code: 6006, message: "密钥不对或没有权限，重新填一次" });
  await failed;
  assert.deepEqual(store.get().tests.c1, {
    status: "failed",
    code: 6006,
    message: "密钥不对或没有权限，重新填一次",
  });

  gate = deferred<Outcome<number | null>>();
  const cancelled = store.test("c1");
  store.close();
  assert.equal(signals.at(-1)?.aborted, true);
  gate.resolve({ ok: true, data: null });
  await cancelled;
  assert.deepEqual(store.get().tests, {});
});

test("测试连接回包时配置被移除或编辑过就丢弃；关闭设置页取消在途并清状态", async () => {
  let gate = deferred<Outcome<number | null>>();
  let savedState = state([config({ id: "c1", model: "changed" })], "rev-2");
  const signals: AbortSignal[] = [];
  const store = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => ({ ok: true, data: state([config()]) }),
      saveModelConfig: async () => ({ ok: true, data: savedState }),
      testModelConnection: async (_id, signal) => {
        if (signal !== undefined) signals.push(signal);
        return gate.promise;
      },
    }).deps,
  );
  await store.load();
  const pending = store.test("c1");
  store.edit("c1");
  store.setModel("changed");
  await store.save();
  assert.equal(store.get().loaded?.configs[0]?.model, "changed");
  gate.resolve({ ok: true, data: 99 });
  await pending;
  assert.deepEqual(store.get().tests, {});

  // 回包前配置被移除。
  gate = deferred<Outcome<number | null>>();
  savedState = state([], "rev-3");
  const store2 = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => ({ ok: true, data: state([config()]) }),
      removeModelConfig: async () => ({ ok: true, data: savedState }),
      testModelConnection: async (_id, signal) => {
        if (signal !== undefined) signals.push(signal);
        return gate.promise;
      },
    }).deps,
  );
  await store2.load();
  const pending2 = store2.test("c1");
  await store2.remove("c1");
  assert.equal(store2.get().loaded?.configs.length, 0);
  gate.resolve({ ok: true, data: 7 });
  await pending2;
  assert.deepEqual(store2.get().tests, {});

  // 回包前关闭设置页：取消信号已触发，迟到结果不写回。
  gate = deferred<Outcome<number | null>>();
  const store3 = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => ({ ok: true, data: state([config()]) }),
      testModelConnection: async (_id, signal) => {
        if (signal !== undefined) signals.push(signal);
        return gate.promise;
      },
    }).deps,
  );
  await store3.load();
  const pending3 = store3.test("c1");
  store3.close();
  assert.equal(signals.at(-1)?.aborted, true);
  gate.resolve({ ok: true, data: 50 });
  await pending3;
  assert.deepEqual(store3.get().tests, {});
});

test("移除：成功刷新列表；移除中不重复提交", async () => {
  const gate = deferred<Outcome<ModelState>>();
  let removeCalls = 0;
  const store = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => ({ ok: true, data: state([config()]) }),
      removeModelConfig: async () => {
        removeCalls += 1;
        return gate.promise;
      },
    }).deps,
  );
  await store.load();
  const first = store.remove("c1");
  const second = store.remove("c1");
  assert.equal(removeCalls, 1);
  assert.equal(store.get().removingId, "c1");
  gate.resolve({ ok: true, data: state([], "rev-2") });
  await Promise.all([first, second]);
  assert.equal(store.get().removingId, null);
  assert.equal(store.get().listError, null);
  assert.equal(store.get().loaded?.configs.length, 0);
});

test("移除 6005：照常刷新列表并提示到凭据管理器手动删除", async () => {
  let loads = 0;
  const store = createModelSettingsStore(
    fakeDeps({
      getModelConfigs: async () => {
        loads += 1;
        return { ok: true, data: loads === 1 ? state([config()]) : state([], `rev-${loads}`) };
      },
      removeModelConfig: async () => ({
        ok: false,
        code: 6005,
        message: "系统凭据库没能处理密钥",
      }),
    }).deps,
  );
  await store.load();
  await store.remove("c1");
  assert.equal(loads, 2);
  assert.equal(store.get().removingId, null);
  assert.equal(
    store.get().listError,
    "系统凭据库没能处理密钥，可到 Windows 凭据管理器手动删除",
  );
  assert.equal(store.get().loaded?.configs.length, 0);
});

test("扩展配置行增删改；保存时按字符串对提交并忽略占位内容", async () => {
  const { deps, calls } = fakeDeps();
  const store = createModelSettingsStore(deps);
  await store.load();
  store.openAdd();
  store.setPreset("ollama");
  store.setModel("m");
  store.addRow("headers");
  store.setRow("headers", 0, "key", "X-Source");
  store.setRow("headers", 0, "value", "tangzhi");
  store.addRow("body");
  store.setRow("body", 0, "key", "enable_thinking");
  store.setRow("body", 0, "value", "false");
  store.removeRow("headers", 0);
  await store.save();
  assert.deepEqual(calls.save[0]?.headers, []);
  assert.deepEqual(calls.save[0]?.body, [{ key: "enable_thinking", value: "false" }]);
});
