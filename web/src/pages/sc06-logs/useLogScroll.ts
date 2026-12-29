import { useLayoutEffect, useRef, useState } from "react";
import type { LogItem, LogWindow } from "./logs";

type Tail = { mode: "auto" } | { mode: "reading" | "manual"; received: number };
interface Anchor {
  item: LogItem;
  /** Top of the first visible row relative to the log viewport. */
  offset: number;
}

const AT_END = 24;

/** Reading above the tail suspends automatic scrolling until the reader
 * returns to the bottom. An explicit opt-out also survives filter changes.
 * All movements are within the log viewport, never the document or focus. */
export function useLogScroll(view: LogWindow, visible: readonly LogItem[], paused: boolean) {
  const region = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLOListElement>(null);
  const [tail, setTail] = useState<Tail>({ mode: "auto" });
  const previous = useRef(view);
  const anchor = useRef<Anchor | undefined>(undefined);

  function remember() {
    const box = region.current;
    const children = list.current?.children;
    anchor.current = undefined;
    if (!box || !children?.length) return;
    const top = box.getBoundingClientRect().top;
    let low = 0;
    let high = children.length - 1;
    while (low < high) {
      const mid = Math.floor((low + high) / 2);
      if (children[mid]!.getBoundingClientRect().bottom <= top) low = mid + 1;
      else high = mid;
    }
    const item = visible[low];
    if (item) anchor.current = { item, offset: children[low]!.getBoundingClientRect().top - top };
  }

  function onScroll() {
    const box = region.current;
    if (!box) return;
    remember();
    const atEnd = box.scrollHeight - box.scrollTop - box.clientHeight < AT_END;
    if (!atEnd && tail.mode === "auto") setTail({ mode: "reading", received: view.received });
    if (atEnd && tail.mode === "reading") setTail({ mode: "auto" });
  }

  function jump() {
    const box = region.current;
    if (box) box.scrollTop = box.scrollHeight;
    setTail({ mode: "auto" });
    remember();
  }

  function hold() {
    setTail({ mode: "manual", received: tail.mode === "auto" ? view.received : tail.received });
  }

  function reveal(index: number) {
    const box = region.current;
    const target = list.current?.children[index];
    if (!box || !target) return;
    hold();
    const rect = target.getBoundingClientRect();
    const offset = Math.max(0, (box.clientHeight - rect.height) / 2);
    box.scrollTop = Math.max(0, box.scrollTop + rect.top - box.getBoundingClientRect().top - offset);
    remember();
  }

  useLayoutEffect(() => {
    const box = region.current;
    if (!box) return;
    const prior = previous.current;
    previous.current = view;
    const first = prior.items[0];
    const prepended = first && first !== view.items[0] && view.items.includes(first);
    if (prepended && tail.mode === "auto") setTail({ mode: "reading", received: view.received });
    if (!prepended && tail.mode === "auto" && !paused) {
      box.scrollTop = box.scrollHeight;
    } else if (anchor.current) {
      // Keep the same row at the same offset on a prepend or FIFO eviction.
      // A height delta alone would also count new lines appended at the end.
      const { item, offset } = anchor.current;
      const row = list.current?.children[visible.indexOf(item)];
      if (row) box.scrollTop += row.getBoundingClientRect().top - box.getBoundingClientRect().top - offset;
      else box.scrollTop = 0;
    }
    remember();
  }, [view, visible, tail, paused]);

  return {
    region, list, onScroll, jump, hold, reveal,
    automatic: tail.mode === "auto",
    unseen: tail.mode === "auto" ? 0 : Math.max(0, view.received - tail.received),
  };
}
