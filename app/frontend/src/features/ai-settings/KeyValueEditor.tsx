import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Button, Icon, IconButton } from "../../ui-kit/index.ts";
import { animateCollapse, animateExpand, stopMotion } from "./motion.ts";
import type { ExtraRow } from "./types.ts";

const ROW_SELECTOR = "[data-ai-kv-row]";

export interface KeyValueEditorProps {
  title: string;
  rows: readonly ExtraRow[];
  disabled?: boolean;
  onAdd: () => void;
  onChange: (index: number, part: "key" | "value", value: string) => void;
  onRemove: (index: number) => void;
}

/** 扩展配置的一组键值对行：每行键、值、删除，标题旁“添加一行”。页面不做值转换。 */
export function KeyValueEditor({
  title,
  rows,
  disabled = false,
  onAdd,
  onChange,
  onRemove,
}: KeyValueEditorProps) {
  const rowsRef = useRef<HTMLDivElement | null>(null);
  const [rowsNode, setRowsNode] = useState<HTMLDivElement | null>(null);
  const previousCount = useRef(rows.length);
  const firstRender = useRef(true);
  const [removing, setRemoving] = useState<number | null>(null);

  const attachRows = useCallback((node: HTMLDivElement | null) => {
    rowsRef.current = node;
    setRowsNode(node);
  }, []);

  // 卸载或容器消失时停掉行上的展开/收起补间，回调不会再落到已卸载组件。
  useEffect(() => {
    if (rowsNode === null) {
      return;
    }
    return () => {
      for (const row of rowsNode.querySelectorAll<HTMLElement>(ROW_SELECTOR)) {
        stopMotion(row);
      }
    };
  }, [rowsNode]);

  // 新追加的行展开淡入；编辑已有行、删除行不触发。
  useLayoutEffect(() => {
    if (firstRender.current) {
      firstRender.current = false;
      previousCount.current = rows.length;
      return;
    }
    const previous = previousCount.current;
    previousCount.current = rows.length;
    const container = rowsRef.current;
    if (container === null || rows.length <= previous) {
      return;
    }
    const elements = container.querySelectorAll<HTMLElement>(ROW_SELECTOR);
    for (let index = previous; index < rows.length; index += 1) {
      const row = elements[index];
      if (row !== undefined) {
        animateExpand(row);
      }
    }
  }, [rows]);

  function removeRow(index: number): void {
    if (disabled || removing !== null) {
      return;
    }
    const container = rowsRef.current;
    const row = container?.querySelectorAll<HTMLElement>(ROW_SELECTOR)[index];
    if (row === undefined) {
      onRemove(index);
      return;
    }
    setRemoving(index);
    row.inert = true;
    animateCollapse(row, () => {
      setRemoving(null);
      onRemove(index);
    });
  }

  return (
    <div className="ai-kv">
      <div className="ai-kv__head">
        <span className="ai-kv__title">{title}</span>
        <Button variant="ghost" className="ai-kv__add" disabled={disabled} onClick={onAdd}>
          添加一行
        </Button>
      </div>
      {rows.length === 0 ? null : (
        <div className="ai-kv__rows" ref={attachRows}>
          {rows.map((row, index) => (
            <div className="ai-kv__row" key={index} data-ai-kv-row>
              <input
                className="field__input ai-kv__input"
                type="text"
                value={row.key}
                placeholder="键"
                aria-label={`${title}键`}
                disabled={disabled}
                autoComplete="off"
                spellCheck={false}
                onChange={(event) => onChange(index, "key", event.currentTarget.value)}
              />
              <input
                className="field__input ai-kv__input"
                type="text"
                value={row.value}
                placeholder="值"
                aria-label={`${title}值`}
                disabled={disabled}
                autoComplete="off"
                spellCheck={false}
                onChange={(event) => onChange(index, "value", event.currentTarget.value)}
              />
              <IconButton
                className="ai-kv__remove"
                label={`删除${title}第 ${index + 1} 行`}
                disabled={disabled || removing !== null}
                onClick={() => removeRow(index)}
              >
                <Icon name="trash" size={14} />
              </IconButton>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
