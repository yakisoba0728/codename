import { ApiError } from "../api/errors";
import type { Loadable } from "./useApi";

/**
 * One loader per route and retry attempt. Collapse events received while a
 * request is in flight into one trailing read, so a busy operation can't keep
 * aborting the first response indefinitely. A route change aborts both reads.
 */
export function createResourceLoader<T>(
  load: (signal: AbortSignal) => Promise<T>,
  publish: (state: Loadable<T>) => void,
) {
  const controller = new AbortController();
  const { signal } = controller;
  let running = false;
  let queued = false;
  let hasData = false;

  async function refresh(): Promise<void> {
    if (signal.aborted) return;
    if (running) {
      queued = true;
      return;
    }
    running = true;
    try {
      do {
        queued = false;
        try {
          const data = await load(signal);
          if (signal.aborted) return;
          hasData = true;
          publish({ status: "ready", data });
        } catch (error) {
          if (signal.aborted) return;
          // Keep a useful snapshot across a transient failure. Drop it if the
          // resource disappeared or the viewer can no longer access it.
          const invalid = error instanceof ApiError && [401, 403, 404, 410].includes(error.status);
          if (invalid) queued = false;
          if (!hasData || invalid) {
            hasData = false;
            publish({ status: "error", error });
          }
        }
      } while (queued && !signal.aborted);
    } finally {
      running = false;
    }
  }

  return { refresh, dispose: () => controller.abort() };
}
