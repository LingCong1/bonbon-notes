import { useState } from "react";
import { Button, ConfirmDialog, InlineNotice, Tooltip } from "../../ui-kit/index.ts";
import "./completion.css";

interface Props {
  enabled: boolean;
  busy: boolean;
  error: string;
  toggle: () => void;
  reset: () => void;
}

/** 设置页独立入口，和厂商模型配置无关。 */
export function CompletionSettings({ enabled, busy, error, toggle, reset }: Props) {
  const [confirm, setConfirm] = useState(false);
  return (
    <div className="settings-pane">
      <div className="settings-row">
        <span className="completion-label">
          <span id="completion-label">AI 补全</span>
          <Tooltip content="该功能为测试功能">
            <span className="completion-help" tabIndex={0} aria-label="该功能为测试功能">?</span>
          </Tooltip>
        </span>
        <Button className="completion-switch" role="switch" aria-checked={enabled}
          aria-labelledby="completion-label" disabled={busy} onClick={toggle} />
      </div>
      {error && <InlineNotice tone="danger">{error}</InlineNotice>}
      <div className="settings-row">
        <Button disabled={busy} onClick={() => setConfirm(true)}>重置学习数据</Button>
      </div>
      <ConfirmDialog open={confirm} title="重置当前笔记库的补全学习数据？" confirmLabel="重置"
        onCancel={() => setConfirm(false)} onConfirm={() => { setConfirm(false); reset(); }} />
    </div>
  );
}
