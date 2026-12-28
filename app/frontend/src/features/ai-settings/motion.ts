/*
 * 模型设置页的复合动效：沿用 ui-kit 的 GSAP 体系与 motion.css 的时长 token。
 * 单项入场、提示与列表重排继续用 ui-kit；这里只补需要高度、回调与清理的展开/收起。
 */
import { gsap } from "gsap";

const REDUCED_MOTION = "(prefers-reduced-motion: reduce)";
const FOLD_TOKEN = "--motion-duration-collapse";
// 与 ui-kit/motion/rows.ts 的 animateFoldHeight 同一 GSAP 缓动预设。
const FOLD_EASE = "power2.out";

function allowed(): boolean {
  return (
    typeof window === "undefined" ||
    typeof window.matchMedia !== "function" ||
    !window.matchMedia(REDUCED_MOTION).matches
  );
}

/** motion.css 的折叠时长（秒）；减少动态或读取不到时为 0，直接落到终态。 */
function foldSeconds(): number {
  if (!allowed() || typeof getComputedStyle !== "function") {
    return 0;
  }
  const raw = getComputedStyle(document.documentElement).getPropertyValue(FOLD_TOKEN);
  const ms = Number.parseFloat(raw);
  return Number.isFinite(ms) && ms > 0 ? ms / 1000 : 0;
}

/** 元素与前一兄弟之间的 flex 间距；展开/收起时抵消新增或消失的 gap，避免末帧跳动。 */
function gapBefore(element: HTMLElement): number {
  if (element.previousElementSibling === null || element.parentElement === null) {
    return 0;
  }
  const style = getComputedStyle(element.parentElement);
  const gap = Number.parseFloat(style.rowGap || style.gap || "");
  return Number.isFinite(gap) && gap > 0 ? gap : 0;
}

/** 展开表单或键值对行：从 0 高度展开并淡入，结束清掉内联状态。 */
export function animateExpand(element: HTMLElement): void {
  const duration = foldSeconds();
  const height = element.getBoundingClientRect().height;
  gsap.killTweensOf(element);
  if (duration <= 0 || height <= 0) {
    gsap.set(element, { clearProps: "height,margin,overflow,opacity" });
    return;
  }
  gsap.fromTo(
    element,
    { height: 0, marginTop: -gapBefore(element), opacity: 0, overflow: "hidden" },
    {
      height,
      marginTop: 0,
      opacity: 1,
      overflow: "hidden",
      duration,
      ease: FOLD_EASE,
      overwrite: true,
      clearProps: "height,margin,overflow,opacity",
    },
  );
}

/** 收起表单或键值对行；结束后由调用方移除元素，中途卸载时用 stopMotion 清理。 */
export function animateCollapse(element: HTMLElement, onDone: () => void): void {
  const duration = foldSeconds();
  const height = element.getBoundingClientRect().height;
  gsap.killTweensOf(element);
  if (duration <= 0 || height <= 0) {
    gsap.set(element, { clearProps: "height,margin,overflow,opacity" });
    onDone();
    return;
  }
  gsap.fromTo(
    element,
    { height, marginTop: 0, opacity: 1, overflow: "hidden" },
    {
      height: 0,
      marginTop: -gapBefore(element),
      opacity: 0,
      overflow: "hidden",
      duration,
      ease: FOLD_EASE,
      overwrite: true,
      onComplete: onDone,
    },
  );
}

/** 停掉元素上的补间并清掉本模块写入的内联状态；卸载或快速切换时调用。 */
export function stopMotion(element: HTMLElement | null): void {
  if (element === null) {
    return;
  }
  gsap.killTweensOf(element);
  gsap.set(element, { clearProps: "height,margin,overflow,opacity" });
}
