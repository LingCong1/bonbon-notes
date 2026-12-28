import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import {
  InlineNotice,
  animateMenuOut,
  animateNotice,
  cancelMotion,
  useMotionPresence,
} from "../../ui-kit/index.ts";
import type { InlineNoticeTone } from "../../ui-kit/index.ts";

export interface FeedbackNoticeProps {
  /** null 表示不显示；从有到无时按 ui-kit 退场时长淡出后卸载。 */
  message: string | null;
  tone?: InlineNoticeTone;
  /** 与提示同显隐的附带动作（如“重新读取”）。 */
  action?: ReactNode;
  className?: string;
}

/** 行内提示的进出场：出现用 animateNotice，离开沿用 ui-kit 的快速退场预设。 */
export function FeedbackNotice({
  message,
  tone = "danger",
  action,
  className,
}: FeedbackNoticeProps) {
  const open = message !== null;
  const { mounted, exiting } = useMotionPresence(open, "menu");
  const [node, setNode] = useState<HTMLDivElement | null>(null);
  const last = useRef<{ message: string; tone: InlineNoticeTone; action: ReactNode } | null>(null);
  if (message !== null) {
    last.current = { message, tone, action };
  }
  useLayoutEffect(() => {
    if (!mounted || node === null) {
      return;
    }
    if (exiting) {
      animateMenuOut(node);
      return;
    }
    animateNotice(node);
  }, [mounted, exiting, node, message, tone]);
  useEffect(() => {
    if (node === null) {
      return;
    }
    return () => cancelMotion(node);
  }, [node]);
  const shown = message === null ? last.current : { message, tone, action };
  if (!mounted || shown === null) {
    return null;
  }
  return (
    <div ref={setNode} className={className} inert={exiting || undefined}>
      <InlineNotice tone={shown.tone}>{shown.message}</InlineNotice>
      {shown.action}
    </div>
  );
}
