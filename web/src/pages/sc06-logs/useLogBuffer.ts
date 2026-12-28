import { useCallback, useEffect, useRef, useState } from "react";
import { createLogBuffer, FLUSH_MS, type GapRecord, type LogItem, type LogRecord, type LogWindow } from "./logs";

/** The stream keeps its own resume cursor. Pausing only holds a bounded copy
 * of the visible rows, so operation progress and connection errors stay live. */
export function useLogBuffer(max: number, initial?: () => LogItem[]) {
  const [buffer] = useState(() => createLogBuffer(max, initial?.()));
  const [live, setLive] = useState(buffer.snapshot);
  const [paused, setPaused] = useState<LogWindow>();
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const publish = useCallback(() => {
    clearTimeout(timer.current);
    timer.current = undefined;
    setLive(buffer.snapshot());
  }, [buffer]);
  const flush = useCallback(() => {
    if (timer.current !== undefined) publish();
  }, [publish]);
  const append = useCallback((record: LogRecord | GapRecord) => {
    const added = buffer.append(record.kind === "log" ? { kind: "log", record } : { kind: "gap", record });
    if (added) timer.current ??= setTimeout(publish, FLUSH_MS);
  }, [buffer, publish]);
  const merge = useCallback((history: readonly LogItem[], direction: "earlier" | "next") => {
    buffer.merge(history, direction);
    publish();
  }, [buffer, publish]);
  const reset = useCallback(() => {
    buffer.clear();
    setPaused(undefined);
    publish();
  }, [buffer, publish]);
  const togglePause = useCallback(() => setPaused((hold) => hold ? undefined : live), [live]);
  useEffect(() => () => clearTimeout(timer.current), []);
  return {
    view: paused ?? live,
    paused: !!paused,
    pending: paused ? live.received - paused.received : 0,
    dropped: live.dropped,
    togglePause,
    append,
    merge,
    flush,
    reset,
  };
}
