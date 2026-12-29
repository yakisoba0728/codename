import { ApiError, isAbortError } from "@/api/errors";
import { collectPages, type Collected } from "@/api/paging";
import type { Page } from "@/api/types";

/** A failed page is different from reaching the normal paging limit. */
export interface ScopedList<T> extends Collected<T> {
  failure?: { error: unknown };
}

/**
 * Keep earlier pages usable if a later page fails. Never use a foreign or
 * duplicate item in a count, a link or a follow-up request. The usual page
 * limit still applies, and an aborted navigation must stop the worker.
 */
export async function scopedList<T extends { metadata: { uid: string } }>(
  load: (token: string | undefined) => Promise<Page<T>>,
  belongs: (item: T) => boolean,
  signal: AbortSignal,
  maxPages?: number,
): Promise<ScopedList<T>> {
  const seen = new Map<string, T>();
  let failure: ScopedList<T>["failure"];
  let complete = false;
  try {
    const list = await collectPages<T>(async (token) => {
      signal.throwIfAborted();
      const page = await load(token);
      for (const item of page.items) {
        const id = item.metadata.uid;
        if (!id || seen.has(id) || !belongs(item)) {
          failure ??= { error: new ApiError("protocol", 200, "unexpected item in scoped list") };
          continue;
        }
        seen.set(id, item);
      }
      return page;
    }, maxPages);
    complete = list.complete;
  } catch (error) {
    if (signal.aborted || isAbortError(error)) throw error;
    failure = { error };
  }
  signal.throwIfAborted();
  const items = [...seen.values()];
  return failure ? { items, complete: false, failure } : { items, complete };
}
