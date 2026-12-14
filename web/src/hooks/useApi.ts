import { useCallback, useEffect, useRef, useState, type DependencyList } from "react";
import { isAbortError } from "../api/errors";

/** The three states every screen renders (see <AsyncContent>). */
export type Loadable<T> =
  | { status: "loading" }
  | { status: "error"; error: unknown }
  | { status: "ready"; data: T };

export type ApiState<T> = Loadable<T> & {
  /** Loads again with the same inputs (retry button, refresh). */
  reload: () => void;
};

/**
 * Runs `load` when the component mounts and whenever `deps` change. The
 * previous request is aborted, and a late answer for old inputs is dropped,
 * so a screen never shows data for a route the user already left.
 *
 *   const servers = useApi(
 *     (signal) => client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId }, signal }),
 *     [client, orgId],
 *   );
 */
export function useApi<T>(load: (signal: AbortSignal) => Promise<T>, deps: DependencyList): ApiState<T> {
  const [state, setState] = useState<Loadable<T>>({ status: "loading" });
  const [attempt, setAttempt] = useState(0);
  const loadRef = useRef(load);
  // Runs before the loading effect below in the same commit, so it always
  // sees the latest closure without listing `load` as a dependency.
  useEffect(() => {
    loadRef.current = load;
  });

  useEffect(() => {
    const controller = new AbortController();
    setState({ status: "loading" });
    loadRef.current(controller.signal).then(
      (data) => {
        if (!controller.signal.aborted) setState({ status: "ready", data });
      },
      (error: unknown) => {
        if (!controller.signal.aborted && !isAbortError(error)) setState({ status: "error", error });
      },
    );
    return () => controller.abort();
    // `deps` are the caller's inputs; `load` is read through the ref on purpose.
  }, [...deps, attempt]);

  const reload = useCallback(() => setAttempt((n) => n + 1), []);
  return { ...state, reload };
}
