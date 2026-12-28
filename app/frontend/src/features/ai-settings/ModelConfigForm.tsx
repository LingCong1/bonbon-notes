import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { THINKING_SUGGESTIONS } from "../../shared/ai.ts";
import type { ModelPreset } from "../../shared/ai.ts";
import { Button, Field, Select, TagInput } from "../../ui-kit/index.ts";
import { FeedbackNotice } from "./FeedbackNotice.tsx";
import { KeyValueEditor } from "./KeyValueEditor.tsx";
import { SuggestionField } from "./SuggestionField.tsx";
import { animateCollapse, animateExpand, stopMotion } from "./motion.ts";
import type { ModelDraft, ModelSettingsStore } from "./types.ts";

const PROTOCOL_LABEL = {
  openai: "OpenAI 兼容",
  anthropic: "Anthropic 兼容",
} as const;

/** 同名预设（两种自定义）补上协议，避免下拉里分不清。 */
export function presetLabel(preset: ModelPreset, presets: readonly ModelPreset[]): string {
  const shared = presets.filter((item) => item.name === preset.name).length > 1;
  return shared ? `${preset.name}（${PROTOCOL_LABEL[preset.protocol]}）` : preset.name;
}

export interface ModelConfigFormProps {
  store: ModelSettingsStore;
  draft: ModelDraft;
  presets: readonly ModelPreset[];
}

/** 添加/编辑模型配置的草稿表单：字段值、必填与错误全部来自 draft，组件只渲染和转发操作。 */
export function ModelConfigForm({ store, draft, presets }: ModelConfigFormProps) {
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const leavingRef = useRef(false);
  const [leaving, setLeaving] = useState(false);
  const [thinkingDraft, setThinkingDraft] = useState("");
  const saving = draft.saving;
  const inactive = saving || leaving;
  const thinkingSuggestions = THINKING_SUGGESTIONS.filter(
    (option) => !draft.thinkingOptions.includes(option),
  );

  useLayoutEffect(() => {
    const element = wrapRef.current;
    if (element !== null) {
      animateExpand(element);
    }
  }, []);

  useEffect(() => {
    const element = wrapRef.current;
    return () => stopMotion(element);
  }, []);

  function addThinkingOption(): void {
    store.addThinkingOption(thinkingDraft);
    setThinkingDraft("");
  }

  function removeThinkingOption(index: number): void {
    const value = draft.thinkingOptions[index];
    if (value !== undefined) {
      store.removeThinkingOption(value);
    }
  }

  function cancelForm(): void {
    if (inactive || leavingRef.current) {
      return;
    }
    const element = wrapRef.current;
    if (element === null) {
      store.cancelForm();
      return;
    }
    leavingRef.current = true;
    setLeaving(true);
    animateCollapse(element, () => store.cancelForm());
  }

  return (
    <div className="ai-form-wrap" ref={wrapRef}>
      <form
        className="ai-form"
        onSubmit={(event) => {
          event.preventDefault();
          if (!inactive) {
            void store.save();
          }
        }}
      >
        <div className="ai-form__head">
          <h3 className="ai-pane__title">{draft.id === "" ? "添加" : "编辑"}</h3>
          <Button
            variant="ghost"
            className="ai-form__cancel"
            disabled={inactive}
            onClick={cancelForm}
          >
            取消
          </Button>
        </div>

        <label className="field">
          <span className="field__label">厂商</span>
          <Select
            value={draft.preset}
            disabled={inactive}
            onChange={(event) => store.setPreset(event.currentTarget.value)}
          >
            {presets.map((preset) => (
              <option key={preset.id} value={preset.id}>
                {presetLabel(preset, presets)}
              </option>
            ))}
          </Select>
        </label>

        <Field
          label="密钥"
          type="password"
          value={draft.key}
          placeholder={draft.keepExistingKey ? "已保存，留空则不修改" : undefined}
          aria-required={draft.keyRequired || undefined}
          disabled={inactive}
          autoComplete="off"
          spellCheck={false}
          onChange={(event) => store.setKey(event.currentTarget.value)}
        />

        {draft.isCustom ? (
          <Field
            label="服务地址"
            value={draft.baseUrl}
            disabled={inactive}
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => store.setBaseUrl(event.currentTarget.value)}
          />
        ) : null}

        <div className="ai-form__fetch">
          <SuggestionField
            label="模型"
            value={draft.model}
            suggestions={draft.models}
            disabled={inactive}
            onChange={store.setModel}
          />
          <Button
            variant="secondary"
            className="ai-form__fetch-btn"
            disabled={draft.fetchingModels || inactive}
            aria-busy={draft.fetchingModels || undefined}
            onClick={() => void store.fetchModels()}
          >
            {draft.fetchingModels ? "获取中…" : "获取模型"}
          </Button>
        </div>
        <FeedbackNotice message={draft.fetchError} />

        <TagInput
          label="思考等级"
          value={draft.thinkingOptions}
          draft={thinkingDraft}
          onDraftChange={setThinkingDraft}
          onAdd={addThinkingOption}
          onRemove={removeThinkingOption}
          suggestions={thinkingSuggestions}
          disabled={inactive}
        />

        <div className="ai-form__pair">
          <label className="field">
            <span className="field__label">当前选择</span>
            <Select
              value={draft.thinking}
              disabled={inactive}
              onChange={(event) => store.setThinking(event.currentTarget.value)}
            >
              <option value="">不发送</option>
              {draft.thinkingOptions.map((option) => (
                <option key={option} value={option}>
                  {option}
                </option>
              ))}
            </Select>
          </label>
          <Field
            label="等级字段"
            value={draft.thinkingField}
            disabled={inactive}
            autoComplete="off"
            spellCheck={false}
            onChange={(event) => store.setThinkingField(event.currentTarget.value)}
          />
        </div>

        <div className="ai-form__extra">
          <span className="field__label">扩展配置</span>
          <KeyValueEditor
            title="请求头"
            rows={draft.headers}
            disabled={inactive}
            onAdd={() => store.addRow("headers")}
            onChange={(index, part, value) => store.setRow("headers", index, part, value)}
            onRemove={(index) => store.removeRow("headers", index)}
          />
          <KeyValueEditor
            title="请求体"
            rows={draft.body}
            disabled={inactive}
            onAdd={() => store.addRow("body")}
            onChange={(index, part, value) => store.setRow("body", index, part, value)}
            onRemove={(index) => store.removeRow("body", index)}
          />
        </div>

        <FeedbackNotice message={draft.error} />
        <div className="ai-form__actions">
          <Button
            variant="primary"
            type="submit"
            disabled={inactive}
            aria-busy={saving || undefined}
          >
            {saving ? "保存中…" : "保存"}
          </Button>
        </div>
      </form>
    </div>
  );
}
