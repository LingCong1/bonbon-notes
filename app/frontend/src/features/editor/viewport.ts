import type { DocumentEditorHandle, EditorDocumentBlock } from "md-blockkit";
import type { Chapter, ChapterSource } from "../../shared/chapters.ts";
import { chapterScroll, markChapter } from "../../ui-kit/index.ts";

const HEADING_OFFSET = 40;

interface Heading extends Chapter {
  node: HTMLElement;
  path: readonly number[];
  top: number;
}

interface LocatedHeading {
  path: readonly number[];
  level: number;
  title: string;
  node: HTMLElement;
}

interface Bookmark {
  top: number;
  anchor?: string;
  offset: number;
}

function anchor(heading: Chapter) {
  return `${heading.level}:${heading.title}`;
}

function headingElement(blockElement: Element, level: number): HTMLElement | null {
  return blockElement.querySelector<HTMLElement>(
    `:scope > .block-editor__block-content > h${level}, :scope > h${level}`,
  );
}

function detailsBody(blockElement: Element): HTMLElement | null {
  const details = blockElement.querySelector<HTMLElement>(
    ":scope > .block-editor__block-content > .block-editor__details, :scope > .block-editor__details",
  );
  return details?.querySelector<HTMLElement>(":scope > .block-editor__details-body") ?? null;
}

/** 用块树路径匹配当前 DOM；收起详情不渲染子块，因此不会出现在列表里。 */
function collectHeadings(root: HTMLElement, blocks: readonly EditorDocumentBlock[]): LocatedHeading[] {
  const documentElement = root.querySelector<HTMLElement>(".block-editor__document");
  if (documentElement === null) return [];
  const found: LocatedHeading[] = [];
  const visit = (entries: readonly EditorDocumentBlock[], elements: readonly Element[]) => {
    entries.forEach((block, index) => {
      const element = elements[index];
      if (element === undefined) return;
      if (block.type === "heading") {
        const level = block.headingLevel;
        const title = block.text.trim();
        if (level === undefined || level > 4 || title === "") return;
        const node = headingElement(element, level);
        if (node === null || node.getClientRects().length === 0) return;
        found.push({ path: block.path, level, title, node });
        return;
      }
      if (block.type !== "details" || block.children === undefined) return;
      const body = detailsBody(element);
      if (body === null) return;
      const children = Array.from(body.children).filter((child) =>
        child.classList.contains("block-editor__details-block"),
      );
      visit(block.children, children);
    });
  };
  const roots = Array.from(documentElement.children).filter((child) =>
    child.classList.contains("block-editor__block"),
  );
  visit(blocks, roots);
  return found;
}

function atLine(headings: Heading[], line: number) {
  let start = 0;
  let end = headings.length;
  while (start < end) {
    const mid = (start + end) >>> 1;
    if (headings[mid]!.top <= line) start = mid + 1;
    else end = mid;
  }
  return headings[start - 1];
}

/** 每个工作区一个视口；只有当前页持有 DOM，关页即释放阅读位置。 */
export function createViewport() {
  const listeners = new Set<() => void>();
  const positions = new Map<string, Bookmark>();
  let state: ReturnType<ChapterSource["get"]> = { note: "", chapters: [], current: null };
  let navigate: ((id: number) => void) | undefined;
  let serial = 0;

  function publish(next: typeof state) {
    state = next;
    listeners.forEach((listener) => listener());
  }

  function attach(view: HTMLElement, note: string, editor: () => DocumentEditorHandle | null) {
    const paper = view.querySelector<HTMLElement>(".paper")!;
    const root = paper.querySelector<HTMLElement>(".paper__block-editor")!;
    const ids = new WeakMap<HTMLElement, number>();
    let headings: Heading[] = [];
    const pending = positions.get(note) ?? { top: 0, offset: 0 };
    let destination: Heading | undefined;
    let highlight: Animation | undefined;
    let arrived = false;
    let composing = false;
    let measured = false;
    let frame = 0;

    function current() {
      if (destination) return destination;
      if (view.scrollTop > 0 && view.scrollTop + view.clientHeight >= view.scrollHeight - 1) {
        return headings.at(-1);
      }
      return atLine(headings, view.scrollTop + Math.min(view.clientHeight * .15, 100));
    }

    function follow() {
      if (!measured) return;
      if (arrived && destination && Math.abs(view.scrollTop - targetTop(destination)) > 1) {
        destination = undefined;
        highlight?.cancel();
      }
      const active = current()?.id ?? null;
      if (state.current !== active) publish({ ...state, current: active });
    }

    function targetTop(item: Heading) {
      return Math.max(0, Math.min(view.scrollHeight - view.clientHeight, item.top - HEADING_OFFSET));
    }

    function arrive() {
      if (!destination || Math.abs(view.scrollTop - targetTop(destination)) > 1) return;
      highlight?.cancel();
      arrived = true;
      highlight = markChapter(destination.node);
    }

    function cancelJump() {
      if (!destination) return;
      destination = undefined;
      highlight?.cancel();
      view.scrollTo({ top: view.scrollTop, behavior: "instant" });
      follow();
    }

    function measure() {
      cancelAnimationFrame(frame);
      frame = 0;
      if (composing) return;
      const snapshot = editor()?.getDocumentSnapshot();
      if (snapshot === undefined) return;
      const origin = view.getBoundingClientRect().top - view.scrollTop;
      const next: Heading[] = collectHeadings(root, snapshot.blocks).map((entry) => {
        const id = ids.get(entry.node) ?? ++serial;
        ids.set(entry.node, id);
        return { ...entry, id, top: entry.node.getBoundingClientRect().top - origin };
      });
      const changed = !measured || next.length !== headings.length || next.some((item, i) => {
        const old = headings[i];
        return old?.id !== item.id || old.title !== item.title || old.level !== item.level;
      });
      headings = next;
      if (!measured) {
        const matches = headings.filter((item) => anchor(item) === pending.anchor);
        const top = matches.length === 1 ? matches[0]!.top + pending.offset : pending.top;
        view.scrollTo({ top, behavior: "instant" });
        measured = true;
      }
      if (destination) {
        const previous = destination;
        destination = headings.find((item) => item.node === previous.node);
        if (!destination) {
          view.scrollTo({ top: view.scrollTop, behavior: "instant" });
          highlight?.cancel();
        } else if (previous.top !== destination.top && !arrived) {
          view.scrollTo({ top: targetTop(destination), behavior: "instant" });
          arrive();
        }
      }
      if (changed) {
        publish({ note, chapters: next.map(({ id, title, level }) => ({ id, title, level })), current: current()?.id ?? null });
      } else follow();
    }

    function schedule() {
      if (!frame && !composing) frame = requestAnimationFrame(measure);
    }

    navigate = (id) => {
      cancelJump();
      if (composing) return;
      measure();
      const item = headings.find((entry) => entry.id === id);
      const handle = editor();
      if (!item || !handle || !root.contains(item.node)) return;
      destination = item;
      arrived = false;
      highlight = undefined;
      follow();
      const behavior = chapterScroll(targetTop(item) - view.scrollTop, view.clientHeight);
      if (!handle.scrollToHeading(item.path, {
        behavior: behavior === "smooth" ? "smooth" : "auto",
        align: "start",
      })) {
        destination = undefined;
        follow();
        return;
      }
      arrive();
    };

    const controller = new AbortController();
    const { signal } = controller;
    view.addEventListener("scroll", follow, { signal });
    view.addEventListener("scrollend", () => { if (!arrived) arrive(); }, { signal });
    for (const type of ["wheel", "pointerdown", "touchstart", "keydown", "beforeinput"]) {
      view.addEventListener(type, cancelJump, { signal, passive: true, capture: true });
    }
    view.addEventListener("compositionstart", () => { composing = true; }, { signal });
    view.addEventListener("compositionend", () => { composing = false; schedule(); }, { signal });
    document.fonts.addEventListener("loadingdone", schedule, { signal });
    const size = new ResizeObserver(schedule);
    size.observe(view);
    size.observe(paper);
    const changes = new MutationObserver((records) => {
      for (const record of records) {
        const target = record.target instanceof Element ? record.target : record.target.parentElement;
        if (record.type === "attributes" || target?.closest("h1,h2,h3,h4,h5,h6")) {
          schedule();
          return;
        }
        if (record.type === "childList" && [...record.addedNodes, ...record.removedNodes].some(
          (node) => node instanceof Element && (
            node.matches(".block-editor__heading, .block-editor__block, .block-editor__details-block") ||
            node.querySelector(".block-editor__heading, .block-editor__block, .block-editor__details-block") !== null
          ),
        )) {
          schedule();
          return;
        }
      }
    });
    changes.observe(root, { childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: ["open", "aria-expanded", "contenteditable"] });
    changes.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-code-block", "data-body-font", "data-code-font"] });
    schedule();
    return () => {
      controller.abort();
      size.disconnect();
      changes.disconnect();
      cancelAnimationFrame(frame);
      highlight?.cancel();
      if (measured) {
        const top = view.scrollTop;
        const item = atLine(headings, top + HEADING_OFFSET);
        positions.set(note, { top, anchor: item && anchor(item), offset: item ? top - item.top : 0 });
        view.scrollTo({ top, behavior: "instant" });
      }
      navigate = undefined;
      publish({ note: "", chapters: [], current: null });
    };
  }

  return {
    attach,
    retain(open: Set<string>) {
      for (const note of positions.keys()) if (!open.has(note)) positions.delete(note);
    },
    get: () => state,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    jump(id: number) { navigate?.(id); },
  };
}
