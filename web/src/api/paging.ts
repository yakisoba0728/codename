import type { Page } from "./types";

export interface Collected<T> {
  items: T[];
  /** False when maxPages was reached and the server still had more. */
  complete: boolean;
}

/**
 * Follows nextPageToken until the list ends or maxPages pages were read.
 * Summaries that count items must say so when `complete` is false.
 */
export async function collectPages<T>(
  load: (pageToken: string | undefined) => Promise<Page<T>>,
  maxPages = 10,
): Promise<Collected<T>> {
  const items: T[] = [];
  let token: string | undefined;
  for (let page = 0; page < maxPages; page++) {
    const result = await load(token);
    items.push(...result.items);
    token = result.nextPageToken;
    if (!token) return { items, complete: true };
  }
  return { items, complete: false };
}

/**
 * Maps items with at most `limit` calls in flight, results in input order.
 * Rejects on the first failure; no new call starts after that or after an abort.
 */
export async function mapLimit<T, R>(
  items: readonly T[],
  limit: number,
  fn: (item: T) => Promise<R>,
  signal?: AbortSignal,
): Promise<R[]> {
  const results = new Array<R>(items.length);
  let next = 0;
  let failed = false;
  const worker = async (): Promise<void> => {
    while (!failed && !signal?.aborted && next < items.length) {
      const index = next++;
      try {
        results[index] = await fn(items[index] as T);
      } catch (error) {
        failed = true;
        throw error;
      }
    }
  };
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker));
  signal?.throwIfAborted();
  return results;
}
