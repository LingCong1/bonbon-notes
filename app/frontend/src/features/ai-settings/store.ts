import type { Outcome } from "../../shared/call.ts";
import { messageOf, secretCleanupMessageOf } from "../../shared/errors.ts";
import { defaultThinkingField, normalizeBaseUrl } from "../../shared/ai.ts";
import {
  deriveDraft,
  freshDraft,
  listInputOf,
  saveInputOf,
  stableJson,
  withThinkingOptionAdded,
  withThinkingOptionRemoved,
  without,
  type OriginalTarget,
} from "./draft.ts";
import type {
  ModelDraft,
  ModelSettingsDeps,
  ModelSettingsState,
  ModelSettingsStore,
} from "./types.ts";

interface TestRun {
  abort: AbortController;
  fingerprint: string;
}

function failure<T>(): Outcome<T> {
  return { ok: false, code: 0, message: messageOf(undefined) };
}

async function invoke<T>(request: () => Promise<Outcome<T>>): Promise<Outcome<T>> {
  try {
    return await request();
  } catch {
    return failure<T>();
  }
}

/** 模型配置的状态机：列表读取、表单草稿、拉模型列表、保存、测试连接与移除。 */
export function createModelSettingsStore(deps: ModelSettingsDeps): ModelSettingsStore {
  let state: ModelSettingsState = {
    status: "idle",
    loaded: null,
    loadError: null,
    listError: null,
    removingId: null,
    tests: {},
    draft: null,
  };
  let loadToken = 0;
  let loadInFlight: Promise<void> | null = null;
  let lifecycle = 0;
  let fetchToken = 0;
  let fetchAbort: AbortController | null = null;
  let original: OriginalTarget | null = null;
  let thinkingTouched = false;
  const testRuns = new Map<string, TestRun>();
  const listeners = new Set<() => void>();

  function emit(): void {
    for (const listener of listeners) listener();
  }

  function cancelFetch(): void {
    fetchToken += 1;
    const controller = fetchAbort;
    fetchAbort = null;
    controller?.abort();
  }

  function abortTest(id: string): void {
    const run = testRuns.get(id);
    if (run !== undefined) {
      testRuns.delete(id);
      run.abort.abort();
    }
  }

  function abortAllTests(): void {
    for (const id of [...testRuns.keys()]) abortTest(id);
  }

  function commitDraft(next: ModelDraft): void {
    const loaded = state.loaded;
    if (loaded === null) {
      return;
    }
    state = { ...state, draft: deriveDraft(loaded, next, original) };
    emit();
  }

  function updateDraft(change: Partial<ModelDraft>): void {
    const draft = state.draft;
    if (draft === null || draft.saving) {
      return;
    }
    commitDraft({ ...draft, ...change });
  }

  async function runLoad(token: number): Promise<void> {
    const outcome = await invoke(() => deps.getModelConfigs());
    if (token !== loadToken) {
      return;
    }
    if (!outcome.ok) {
      state = { ...state, status: "error", loadError: outcome.message };
      emit();
      return;
    }
    abortAllTests();
    state = { ...state, status: "ready", loaded: outcome.data, loadError: null, tests: {} };
    emit();
  }

  function load(): Promise<void> {
    if (loadInFlight !== null) {
      return loadInFlight;
    }
    const token = ++loadToken;
    state = { ...state, status: "loading", loadError: null };
    emit();
    const promise = runLoad(token);
    loadInFlight = promise;
    void promise.finally(() => {
      if (loadInFlight === promise) {
        loadInFlight = null;
      }
    });
    return promise;
  }

  function openDraft(id: string): void {
    const loaded = state.loaded;
    if (loaded === null) {
      return;
    }
    const config = id === "" ? null : (loaded.configs.find((item) => item.id === id) ?? null);
    if (id !== "" && config === null) {
      return;
    }
    const preset =
      config === null ? loaded.presets[0] : loaded.presets.find((item) => item.id === config.preset);
    if (preset === undefined) {
      return;
    }
    cancelFetch();
    original =
      config === null ? null : { preset: config.preset, baseUrl: config.baseUrl, hasKey: config.hasKey };
    const defaultField = defaultThinkingField(config?.protocol ?? preset.protocol);
    thinkingTouched =
      config !== null && config.thinkingField !== "" && config.thinkingField !== defaultField;
    state = {
      ...state,
      listError: null,
      draft: deriveDraft(loaded, freshDraft(preset, config), original),
    };
    emit();
  }

  function clearDraft(): void {
    cancelFetch();
    original = null;
    thinkingTouched = false;
    state = { ...state, draft: null };
    emit();
  }

  return {
    get: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    load,
    openAdd: () => openDraft(""),
    edit: (id) => openDraft(id),
    cancelForm() {
      if (state.draft !== null) clearDraft();
    },
    cancelPending() {
      lifecycle += 1;
      abortAllTests();
      cancelFetch();
      const tests = { ...state.tests };
      for (const [id, test] of Object.entries(tests)) {
        if (test.status === "testing") delete tests[id];
      }
      state = { ...state, tests };
      emit();
    },
    close() {
      lifecycle += 1;
      loadToken += 1;
      loadInFlight = null;
      abortAllTests();
      cancelFetch();
      original = null;
      thinkingTouched = false;
      state = {
        ...state,
        status: state.loaded === null ? "idle" : "ready",
        loadError: null,
        draft: null,
        removingId: null,
        tests: {},
        listError: null,
      };
      emit();
    },
    setPreset(presetId) {
      const draft = state.draft;
      const loaded = state.loaded;
      if (draft === null || draft.saving || loaded === null || presetId === draft.preset) {
        return;
      }
      const preset = loaded.presets.find((item) => item.id === presetId);
      if (preset === undefined) {
        return;
      }
      const previous = loaded.presets.find((item) => item.id === draft.preset);
      const baseUrl =
        preset.baseUrl !== ""
          ? preset.baseUrl
          : previous !== undefined && previous.baseUrl === ""
            ? draft.baseUrl
            : "";
      cancelFetch();
      commitDraft({
        ...draft,
        preset: preset.id,
        protocol: preset.protocol,
        baseUrl,
        key: "",
        thinkingField: thinkingTouched
          ? draft.thinkingField
          : defaultThinkingField(preset.protocol),
        models: [],
        fetchingModels: false,
        fetchError: null,
        error: null,
      });
    },
    setBaseUrl(value) {
      const draft = state.draft;
      if (draft === null || draft.saving || !draft.isCustom) {
        return;
      }
      const addressChanged = normalizeBaseUrl(value) !== normalizeBaseUrl(draft.baseUrl);
      if (value !== draft.baseUrl) {
        cancelFetch();
      }
      updateDraft({
        baseUrl: value,
        key: addressChanged ? "" : draft.key,
        models: value === draft.baseUrl ? draft.models : [],
        fetchingModels: false,
        fetchError: null,
        error: null,
      });
    },
    setModel: (value) => updateDraft({ model: value, error: null }),
    setThinking: (value) => updateDraft({ thinking: value, error: null }),
    addThinkingOption(value) {
      const draft = state.draft;
      if (draft === null || draft.saving) return;
      const next = withThinkingOptionAdded(draft, value);
      if (next !== draft) commitDraft(next);
    },
    removeThinkingOption(value) {
      const draft = state.draft;
      if (draft === null || draft.saving) return;
      const next = withThinkingOptionRemoved(draft, value);
      if (next !== draft) commitDraft(next);
    },
    setThinkingField(value) {
      const draft = state.draft;
      if (draft === null || draft.saving) {
        return;
      }
      thinkingTouched = true;
      commitDraft({ ...draft, thinkingField: value, error: null });
    },
    setKey: (value) => updateDraft({ key: value, error: null }),
    addRow(group) {
      const draft = state.draft;
      if (draft === null || draft.saving) {
        return;
      }
      commitDraft({ ...draft, [group]: [...draft[group], { key: "", value: "" }], error: null });
    },
    setRow(group, index, part, value) {
      const draft = state.draft;
      if (draft === null || draft.saving || draft[group][index] === undefined) {
        return;
      }
      const rows = draft[group].map((row, position) =>
        position === index ? { ...row, [part]: value } : row,
      );
      commitDraft({ ...draft, [group]: rows, error: null });
    },
    removeRow(group, index) {
      const draft = state.draft;
      if (draft === null || draft.saving || draft[group][index] === undefined) {
        return;
      }
      commitDraft({
        ...draft,
        [group]: draft[group].filter((_, position) => position !== index),
        error: null,
      });
    },
    async fetchModels() {
      const draft = state.draft;
      if (draft === null || draft.saving || draft.fetchingModels) {
        return;
      }
      cancelFetch();
      fetchToken += 1;
      const token = fetchToken;
      const requestLifecycle = lifecycle;
      const controller = new AbortController();
      fetchAbort = controller;
      const request = listInputOf(draft);
      commitDraft({ ...draft, fetchingModels: true, fetchError: null });
      const outcome = await invoke(() => deps.refreshModelList(request, controller.signal));
      if (token !== fetchToken || lifecycle !== requestLifecycle) {
        return;
      }
      fetchAbort = null;
      const current = state.draft;
      const loaded = state.loaded;
      if (current === null || loaded === null) {
        return;
      }
      const next = outcome.ok
        ? {
            ...current,
            fetchingModels: false,
            fetchError: null,
            models: outcome.data === null ? current.models : outcome.data,
          }
        : { ...current, fetchingModels: false, fetchError: outcome.message };
      state = { ...state, draft: deriveDraft(loaded, next, original) };
      emit();
    },
    async save() {
      const loaded = state.loaded;
      const draft = state.draft;
      if (loaded === null || draft === null || draft.saving) {
        return;
      }
      if (draft.keyRequired && draft.key.trim() === "") {
        commitDraft({ ...draft, error: messageOf(6011) });
        return;
      }
      const input = saveInputOf(loaded.rev, draft);
      commitDraft({ ...draft, saving: true, error: null });
      const requestLifecycle = lifecycle;
      const outcome = await invoke(() => deps.saveModelConfig(input));
      if (lifecycle !== requestLifecycle) {
        return;
      }
      if (outcome.ok) {
        loadToken += 1;
        loadInFlight = null;
        abortTest(input.id);
        cancelFetch();
        original = null;
        thinkingTouched = false;
        state = {
          ...state,
          loaded: outcome.data,
          draft: null,
          listError: null,
          tests: without(state.tests, input.id),
        };
        emit();
        return;
      }
      const current = state.draft;
      if (current === null) {
        return;
      }
      if (outcome.code === 6003) {
        cancelFetch();
        original = null;
        thinkingTouched = false;
        loadToken += 1;
        loadInFlight = null;
        state = { ...state, draft: null };
        emit();
        await load();
        state = { ...state, listError: outcome.message };
        emit();
        return;
      }
      commitDraft({ ...current, saving: false, error: outcome.message });
    },
    async test(id) {
      const config = state.loaded?.configs.find((item) => item.id === id);
      if (config === undefined || testRuns.has(id)) {
        return;
      }
      const run: TestRun = { abort: new AbortController(), fingerprint: stableJson(config) };
      testRuns.set(id, run);
      state = { ...state, tests: { ...state.tests, [id]: { status: "testing" } } };
      emit();
      const outcome = await invoke(() => deps.testModelConnection(id, run.abort.signal));
      if (testRuns.get(id) !== run) {
        return;
      }
      testRuns.delete(id);
      const current = state.loaded?.configs.find((item) => item.id === id);
      const tests = { ...state.tests };
      if (current === undefined || stableJson(current) !== run.fingerprint) {
        delete tests[id];
      } else if (!outcome.ok) {
        tests[id] = { status: "failed", code: outcome.code, message: outcome.message };
      } else if (outcome.data === null) {
        delete tests[id];
      } else {
        tests[id] = { status: "ok", ms: outcome.data };
      }
      state = { ...state, tests };
      emit();
    },
    async remove(id) {
      if (state.removingId !== null) {
        return;
      }
      if (state.loaded?.configs.every((item) => item.id !== id)) {
        return;
      }
      abortTest(id);
      state = { ...state, removingId: id, listError: null, tests: without(state.tests, id) };
      emit();
      const requestLifecycle = lifecycle;
      const outcome = await invoke(() => deps.removeModelConfig(id));
      if (lifecycle !== requestLifecycle || state.removingId !== id) {
        return;
      }
      if (outcome.ok) {
        loadToken += 1;
        loadInFlight = null;
        if (state.draft?.id === id) {
          cancelFetch();
          original = null;
          thinkingTouched = false;
        }
        state = {
          ...state,
          removingId: null,
          loaded: outcome.data,
          draft: state.draft?.id === id ? null : state.draft,
          tests: without(state.tests, id),
        };
        emit();
        return;
      }
      if (outcome.code === 6003 || outcome.code === 6005) {
        const message =
          outcome.code === 6005 ? secretCleanupMessageOf(outcome.message) : outcome.message;
        if (state.draft?.id === id) {
          cancelFetch();
          original = null;
          thinkingTouched = false;
        }
        loadToken += 1;
        loadInFlight = null;
        const loaded =
          outcome.code === 6005 && state.loaded !== null
            ? { ...state.loaded, configs: state.loaded.configs.filter((item) => item.id !== id) }
            : state.loaded;
        state = {
          ...state,
          removingId: null,
          loaded,
          draft: state.draft?.id === id ? null : state.draft,
          tests: without(state.tests, id),
        };
        emit();
        await load();
        state = { ...state, listError: message };
        emit();
        return;
      }
      state = { ...state, removingId: null, listError: outcome.message };
      emit();
    },
  };
}
