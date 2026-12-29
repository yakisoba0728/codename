import type { DependencyList } from "react";
import { useResource, type ApiState } from "./useApi";

/**
 * Like useApi, but a change of `refreshKey` loads again in the background:
 * the data already on screen stays (no loading state, no remount) until the
 * new answer replaces it. Transient failures keep the old data. A lost resource or permission clears it.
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
  return useResource(load, deps, refreshKey);
}
