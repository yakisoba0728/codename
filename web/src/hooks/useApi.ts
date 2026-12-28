import { useCallback, useEffect, useMemo, useRef, useState, type DependencyList } from "react";
import { createResourceLoader } from "./resourceLoader";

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
  return useResource(load, deps, undefined);
}

/** Shared by single reads and live detail panels. The identity includes an
 * explicit reload, but a background refresh keeps the current result visible. */
export function useResource<T>(
  load: (signal: AbortSignal) => Promise<T>,
  deps: DependencyList,
  refreshKey: unknown,
): ApiState<T> {
  const [attempt, setAttempt] = useState(0);
  const identity = useMemo(() => ({}), [...deps, attempt]);
  const [snapshot, setSnapshot] = useState<{ identity: object; state: Loadable<T> }>();
  const latest = useRef(load);
  const trigger = useRef<(() => Promise<void>) | undefined>(undefined);

  useEffect(() => {
    latest.current = load;
  });

  useEffect(() => {
    const loader = createResourceLoader(
      (signal) => latest.current(signal),
      (state) => setSnapshot({ identity, state }),
    );
    trigger.current = loader.refresh;
    return () => {
      trigger.current = undefined;
      loader.dispose();
    };
  }, [identity]);

  useEffect(() => {
    void trigger.current?.();
  }, [identity, refreshKey]);

  const reload = useCallback(() => setAttempt((n) => n + 1), []);
  // During the render before effect cleanup, never expose the last route's
  // data (or a command derived from its IDs) under the new route's heading.
  if (snapshot?.identity !== identity) return { status: "loading", reload };
  return { ...snapshot.state, reload };
}
