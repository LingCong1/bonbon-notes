import { useId, useMemo } from "react";
import { Icon, Menu } from "../../ui-kit/index.ts";
import type { MenuItem } from "../../ui-kit/index.ts";

export interface SuggestionFieldProps {
  label: string;
  value: string;
  suggestions: readonly string[];
  placeholder?: string;
  disabled?: boolean;
  onChange: (value: string) => void;
}

/**
 * 可自由输入、带下拉建议的单行字段：输入框复用 ui-kit Select 的外观与箭头位置，
 * 右侧箭头触发 ui-kit Menu 的建议列表，交互、浮层与动效沿用 ui-kit。
 */
export function SuggestionField({
  label,
  value,
  suggestions,
  placeholder,
  disabled = false,
  onChange,
}: SuggestionFieldProps) {
  const id = useId();
  const items = useMemo<MenuItem[]>(
    () =>
      suggestions.map((suggestion) => ({
        id: suggestion,
        label: suggestion,
        title: suggestion,
        active: suggestion === value,
        onSelect: () => onChange(suggestion),
      })),
    [suggestions, value, onChange],
  );
  return (
    <div className="field">
      <label className="field__label" htmlFor={id}>
        {label}
      </label>
      <span className="ui-select ai-combo">
        <input
          id={id}
          className="ui-select__field ai-combo__input"
          type="text"
          value={value}
          placeholder={placeholder}
          disabled={disabled}
          autoComplete="off"
          spellCheck={false}
          onChange={(event) => onChange(event.currentTarget.value)}
        />
        <Menu
          label={`选择${label}`}
          className="ai-combo__trigger"
          items={items}
          disabled={disabled || items.length === 0}
          align="end"
          contentClassName="ai-combo__menu"
          triggerContent={<Icon name="chevron" size={14} />}
        />
      </span>
    </div>
  );
}
