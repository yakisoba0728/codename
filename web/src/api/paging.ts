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
