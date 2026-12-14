import { useEffect, useRef, useState, type DependencyList } from "react";
import { isAbortError } from "../api/errors";
import type { ApiState, Loadable } from "./useApi";

/**
 * Like useApi, but a change of `refreshKey` loads again in the background:
 * the data already on screen stays (no loading state, no remount) until the
 * new answer replaces it. A background load that fails keeps the old data.
 * A change of `deps` or `reload()` starts over with the loading state.
 *
 * Used for a screen that follows a running operation: the stream says
 * something changed, and the related release must be read again without the
 * page flashing.
 */
export function useLiveApi<T>(
  load: (signal: AbortSignal) => Promise<T>,
  deps: DependencyList,
  refreshKey: unknown,
): ApiState<T> {
  const [state, setState] = useState<Loadable<T>>({ status: "loading" });
  const [attempt, setAttempt] = useState(0);
  const loadRef = useRef(load);
  useEffect(() => {
    loadRef.current = load;
  });
  // The inputs of the previous run: same inputs again means a background refresh.
  const previous = useRef<{ deps: DependencyList; attempt: number } | undefined>(undefined);

  useEffect(() => {
    const controller = new AbortController();
    const before = previous.current;
    const background =
      before !== undefined &&
      before.attempt === attempt &&
      before.deps.length === deps.length &&
      before.deps.every((value, i) => Object.is(value, deps[i]));
    previous.current = { deps, attempt };
    if (!background) setState({ status: "loading" });
    loadRef.current(controller.signal).then(
      (data) => {
        if (!controller.signal.aborted) setState({ status: "ready", data });
      },
      (error: unknown) => {
        if (controller.signal.aborted || isAbortError(error)) return;
        setState((current) => (background && current.status === "ready" ? current : { status: "error", error }));
      },
    );
    return () => controller.abort();
    // `deps` and `refreshKey` are the caller's inputs; `load` is read through the ref on purpose.
  }, [...deps, refreshKey, attempt]);

  return { ...state, reload: () => setAttempt((n) => n + 1) };
}
