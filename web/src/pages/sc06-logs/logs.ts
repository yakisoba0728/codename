// Pure helpers for SC-06: time ranges, merging log pages and stream records
// into one bounded, ordered list, and flags for truncated or redacted lines.
// No React here, so each piece has a unit test.
import type { ApiClient } from "@/api/client";
import { ApiError } from "@/api/errors";
import type { GapRecord, LogPage, LogRecord } from "@/api/types";

export type { GapRecord, LogPage, LogRecord };

/** One row of the log view: a line the app wrote, or a stretch nobody observed. */
export type LogItem = { kind: "log"; record: LogRecord } | { kind: "gap"; record: GapRecord };

/** How many lines one request returns, and how many the screen keeps at most (the DOM stays bounded). */
export const PAGE_LIMIT = 200;
export const MAX_ITEMS = 1000;
/** Stream records are put on screen in groups this far apart, so a fast stream does not redraw per line. */
export const FLUSH_MS = 100;

export const itemKey = (item: LogItem): string => `${item.kind}:${item.record.cursor}`;

// ---------------------------------------------------------------------------
// Time range

export type Preset = "15m" | "1h" | "6h" | "24h";
export const PRESETS: readonly Preset[] = ["15m", "1h", "6h", "24h"];
export const PRESET_MS: Readonly<Record<Preset, number>> = {
  "15m": 15 * 60_000,
  "1h": 3600_000,
  "6h": 6 * 3600_000,
  "24h": 24 * 3600_000,
};

/** The API accepts ranges up to 24 hours. */
export const MAX_RANGE_MS = PRESET_MS["24h"];

export interface Range {
  /** Inclusive, RFC 3339. */
  from: string;
  /** Exclusive, RFC 3339. */
  until: string;
}

/** The last `preset` up to `now`. */
export function presetRange(preset: Preset, now: number): Range {
  return { from: new Date(now - PRESET_MS[preset]).toISOString(), until: new Date(now).toISOString() };
}

export type RangeProblem = "invalid" | "order" | "tooLong";

/**
 * Turns the two values of `<input type="datetime-local">` (local time,
 * "2026-12-15T09:30") into a UTC range, or says what is wrong with them.
 */
export function customRange(from: string, until: string): Range | RangeProblem {
  const start = Date.parse(from);
  const end = Date.parse(until);
  if (Number.isNaN(start) || Number.isNaN(end)) return "invalid";
  if (end <= start) return "order";
  if (end - start > MAX_RANGE_MS) return "tooLong";
  return { from: new Date(start).toISOString(), until: new Date(end).toISOString() };
}

export const isRangeProblem = (value: Range | RangeProblem): value is RangeProblem => typeof value === "string";

/** `datetime-local` text for a Date, in local time. */
export function toLocalInput(ms: number): string {
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// ---------------------------------------------------------------------------
// Items

/**
 * The items of a JSON page in time order. A page lists gaps apart from log
 * lines, so both are put back in one sequence by their time.
 */
export function pageItems(page: LogPage): LogItem[] {
  const items: LogItem[] = [
    ...page.items.map((record): LogItem => ({ kind: "log", record })),
    ...(page.gaps ?? []).map((record): LogItem => ({ kind: "gap", record })),
  ];
  return mergeOlder([], items);
}

/** Runtime timestamps can differ below the millisecond precision of Date.
 * Compare the remainder before considering a gap and a line simultaneous. */
export function compareLogTimes(a: string, b: string): number {
  const ms = Date.parse(a) - Date.parse(b);
  if (ms !== 0 || a === b) return ms;
  const nanos = (value: string) => Number((/\.(\d{1,9})/.exec(value)?.[1] ?? "").padEnd(9, "0").slice(3));
  return nanos(a) - nanos(b);
}

// The spool reports a gap immediately before the first line after it, with
// the same timestamp. Never compare or parse the opaque cursors to sort rows.
function compareItems(a: LogItem, b: LogItem): number {
  const delta = compareLogTimes(a.record.at, b.record.at);
  return delta === 0 && a.kind !== b.kind ? (a.kind === "gap" ? -1 : 1) : delta;
}

/** Merge a history page, including repeats within a single response. */
export function mergeOlder(current: readonly LogItem[], older: readonly LogItem[], following = false): LogItem[] {
  const have = new Set(current.map(itemKey));
  const fresh = older.filter((item) => {
    const key = itemKey(item);
    if (have.has(key)) return false;
    have.add(key);
    return true;
  });
  return (following ? [...current, ...fresh] : [...fresh, ...current]).sort(compareItems);
}

export interface LogWindow {
  items: LogItem[];
  dropped: number;
  /** Unique records received on the live connection, excluding history pages. */
  received: number;
}

/** Bound memory at ingestion, even if the tab's timers are throttled. A
 * published window is immutable, so pausing never holds up the connection. */
export function createLogBuffer(max: number, initial: readonly LogItem[] = []) {
  const rows = new Map<string, LogItem>();
  let dropped = 0;
  let received = 0;
  function append(item: LogItem): boolean {
    const key = itemKey(item);
    if (rows.has(key)) return false;
    rows.set(key, item);
    if (rows.size > max) {
      const first = rows.keys().next();
      if (!first.done) rows.delete(first.value);
      dropped++;
    }
    received++;
    return true;
  }
  for (const item of initial) append(item);
  received = 0;
  return {
    append,
    snapshot: (): LogWindow => ({ items: Array.from(rows.values()), dropped, received }),
    merge(history: readonly LogItem[], direction: "earlier" | "next") {
      const next = mergeOlder(Array.from(rows.values()), history, direction === "next");
      rows.clear();
      dropped += Math.max(0, next.length - max);
      for (const item of next.slice(Math.max(0, next.length - max))) rows.set(itemKey(item), item);
    },
    clear() {
      rows.clear();
      received = 0;
      dropped = 0;
    },
  };
}

/** One-shot equivalent of appending to a live buffer. */
export function appendBatch(
  current: readonly LogItem[],
  batch: readonly LogItem[],
  max: number = MAX_ITEMS,
): { items: LogItem[]; dropped: number } {
  const buffer = createLogBuffer(max, current);
  for (const item of batch) buffer.append(item);
  const { items, dropped } = buffer.snapshot();
  return { items, dropped };
}

/** The time before which "load older" should read: the oldest item's time. */
export function oldestAt(items: readonly LogItem[]): string | undefined {
  return items[0]?.record.at;
}

// ---------------------------------------------------------------------------
// Flags

const REDACTION = /\[(?:REDACTED|MASKED)\]|\*{3,}/i;

/** The server replaces secret values with a marker before the line leaves it. */
export function isRedacted(text: string): boolean {
  return REDACTION.test(text);
}

export function lineCount(text: string): number {
  return text.split("\n").length;
}

/** A line is long when it would take much of the screen; the view folds it. */
export const FOLD_LINES = 6;
export const FOLD_CHARS = 600;
export function isLong(text: string): boolean {
  return text.length > FOLD_CHARS || lineCount(text) > FOLD_LINES;
}

/** Keep the folded DOM small as well as the visible box. */
export function foldedText(text: string): string {
  let end = Math.min(text.length, FOLD_CHARS);
  let lines = 1;
  for (let i = 0; i < end; i++) {
    if (text[i] === "\n" && ++lines > FOLD_LINES) {
      end = i;
      break;
    }
  }
  if (end < text.length && /[\uD800-\uDBFF]/.test(text.charAt(end - 1))) end--;
  return end < text.length ? text.slice(0, end) + " …" : text;
}

export type LogSource = "all" | "build" | "runtime" | "stdout" | "stderr" | "unknown";
export type LogFilter = LogSource | "truncated" | "redacted" | "gaps";

/** Docker workload agents put the output channel at the start of the
 * untrusted runtime text. A stderr marker is not a severity level. */
export function matchesSource(record: LogRecord, source: LogSource): boolean {
  if (source === "all") return true;
  if (source === "unknown") return record.stream === undefined;
  if (source === "stdout" || source === "stderr") {
    return record.stream === "runtime" && record.entry.text.startsWith("[" + source + "] ");
  }
  return record.stream === source;
}

/** Cache the yes/no result per immutable record, never a second copy of the
 * text. A new query replaces this matcher and retired records can be GC'd. */
export function localSearch(search: string, matchCase = false) {
  const needle = matchCase ? search.trim() : search.trim().toLowerCase();
  if (!needle) return undefined;
  const known = new WeakMap<LogRecord, boolean>();
  const includes = (text: string) => (matchCase ? text : text.toLowerCase()).includes(needle);
  return (record: LogRecord) => {
    const previous = known.get(record);
    if (previous !== undefined) return previous;
    const matches = includes(record.entry.text) || includes(record.service ?? "") || includes(record.operationRef ?? "");
    known.set(record, matches);
    return matches;
  };
}

/** Match literal text locally. A gap is not evidence of a non-match, so
 * always retain it, including when every log line is filtered out. */
export function filterLogs(
  items: readonly LogItem[], search: string | ReturnType<typeof localSearch>, filter: LogFilter,
): readonly LogItem[] {
  const matches = typeof search === "string" ? localSearch(search) : search;
  if (!matches && filter === "all") return items;
  return items.filter((item) => {
    if (item.kind === "gap") return true;
    const { entry } = item.record;
    if (filter === "gaps") return false;
    const included = filter === "truncated" ? entry.truncated :
      filter === "redacted" ? isRedacted(entry.text) : matchesSource(item.record, filter);
    return included && (!matches || matches(item.record));
  });
}

/** The client decodes JSON, but a damaged row must fail before the stream
 * advances the resume cursor or the renderer dereferences its entry. */
export function checkLogRecord(record: LogRecord | GapRecord, expected?: LogItem["kind"]): void {
  if (!record || (expected && record.kind !== expected) || !record.cursor || typeof record.cursor !== "string" ||
      typeof record.at !== "string" || !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/i.test(record.at) ||
      Number.isNaN(Date.parse(record.at))) {
    throw new ApiError("protocol", 200, "Invalid log record header");
  }
  if (record.kind === "gap") {
    if (!["retention", "spool-limit", "upstream-gap"].includes(record.reason)) {
      throw new ApiError("protocol", 200, "Invalid observation gap");
    }
    return;
  }
  if (record.kind !== "log" || record.entry?.untrusted !== true || typeof record.entry.text !== "string" ||
      typeof record.entry.source !== "string" || typeof record.entry.truncated !== "boolean" ||
      (record.service !== undefined && typeof record.service !== "string") ||
      (record.operationRef !== undefined && typeof record.operationRef !== "string") ||
      (record.stream !== undefined && record.stream !== "runtime" && record.stream !== "build")) {
    throw new ApiError("protocol", 200, "Invalid log entry");
  }
}

// ---------------------------------------------------------------------------
// Requests

export interface AppScope {
  org: string;
  project: string;
  env: string;
  app: string;
}

const LOGS_PATH =
  "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs" as const;

const pathOf = (scope: AppScope) => ({
  orgId: scope.org,
  projectId: scope.project,
  environmentId: scope.env,
  appId: scope.app,
});

export interface LogQuery {
  /** Empty for all services. */
  service: string;
  range: Range;
}

/** JSON pages are resumable prefixes. A cursor must keep the whole query,
 * including the original time range and the JSON transport. */
export async function loadSnapshot(
  client: ApiClient, scope: AppScope, query: LogQuery, signal: AbortSignal, cursor?: string,
): Promise<LogPage> {
  const page = await client.get(LOGS_PATH, {
    path: pathOf(scope),
    query: {
      ...(query.service ? { service: query.service } : {}),
      from: query.range.from,
      until: query.range.until,
      limit: PAGE_LIMIT,
      ...(cursor ? { cursor } : {}),
    },
    signal,
  });
  if (!page || !Array.isArray(page.items) || page.items.length > MAX_ITEMS ||
      (page.gaps !== undefined && (!Array.isArray(page.gaps) || page.gaps.length > 64)) ||
      typeof page.truncated !== "boolean" || (page.cursor !== undefined && typeof page.cursor !== "string") ||
      (page.truncated && (!page.items.length && !page.gaps?.length || (cursor && page.cursor === cursor)))) {
    throw new ApiError("protocol", 200, "Invalid or stalled log page");
  }
  for (const row of page.items) checkLogRecord(row, "log");
  for (const gap of page.gaps ?? []) checkLogRecord(gap, "gap");
  return page;
}

/** The page of lines just before `before` (exclusive), inside the same range. */
export function loadOlder(
  client: ApiClient,
  scope: AppScope,
  query: LogQuery,
  before: string,
  signal: AbortSignal,
): Promise<LogPage> {
  return loadSnapshot(client, scope, { ...query, range: { ...query.range, until: before } }, signal);
}

/**
 * Follows new records (NDJSON) from the end of the range, so lines already
 * shown are not read twice. The server binds a cursor to the request that
 * issued it (follow, from, until, service; docs/design/05-ux.md §2.6), so a
 * JSON page's cursor is not valid here: `cursor` is only the stream's own,
 * and a resumed connection repeats the same query with it.
 */
export async function* followLogs(
  client: ApiClient,
  scope: AppScope,
  query: LogQuery,
  cursor: string | undefined,
  signal: AbortSignal,
) {
  for await (const record of client.stream(LOGS_PATH, {
    path: pathOf(scope),
    query: {
      ...(query.service ? { service: query.service } : {}),
      follow: true,
      from: query.range.until,
      ...(cursor ? { cursor } : {}),
    },
    signal,
  })) {
    if (record.kind === "progress") throw new ApiError("protocol", 200, "Unexpected progress in app logs");
    if (record.kind === "log" || record.kind === "gap") checkLogRecord(record);
    yield record;
  }
}
