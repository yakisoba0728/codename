// Pure helpers for SC-06: time ranges, merging log pages and stream records
// into one bounded, ordered list, and flags for truncated or redacted lines.
// No React here, so each piece has a unit test.
import type { ApiClient } from "@/api/client";
import type { Schemas } from "@/api/types";

export type LogRecord = Schemas["LogRecord"];
export type GapRecord = Schemas["GapRecord"];
export type LogPage = Schemas["LogPage"];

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
  return items.sort((a, b) => Date.parse(a.record.at) - Date.parse(b.record.at));
}

/** Older items first; an item already present (same record) is kept once. */
export function mergeOlder(current: readonly LogItem[], older: readonly LogItem[]): LogItem[] {
  const have = new Set(current.map(itemKey));
  return [...older.filter((item) => !have.has(itemKey(item))), ...current];
}

/**
 * Appends a batch of stream records, skips the ones already present, and keeps
 * at most `max` items (the newest). Returns how many items were dropped.
 */
export function appendBatch(
  current: readonly LogItem[],
  batch: readonly LogItem[],
  max: number = MAX_ITEMS,
): { items: LogItem[]; dropped: number } {
  const have = new Set(current.map(itemKey));
  const fresh = batch.filter((item) => {
    const key = itemKey(item);
    if (have.has(key)) return false;
    have.add(key);
    return true;
  });
  if (fresh.length === 0) return { items: current as LogItem[], dropped: 0 };
  const next = [...current, ...fresh];
  const dropped = Math.max(0, next.length - max);
  return { items: dropped ? next.slice(dropped) : next, dropped };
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
  return lineCount(text) > FOLD_LINES || text.length > FOLD_CHARS;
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

/** The newest page of the range (JSON). */
export function loadSnapshot(client: ApiClient, scope: AppScope, query: LogQuery, signal: AbortSignal): Promise<LogPage> {
  return client.get(LOGS_PATH, {
    path: pathOf(scope),
    query: {
      ...(query.service ? { service: query.service } : {}),
      from: query.range.from,
      until: query.range.until,
      limit: PAGE_LIMIT,
    },
    signal,
  });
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
export function followLogs(
  client: ApiClient,
  scope: AppScope,
  query: LogQuery,
  cursor: string | undefined,
  signal: AbortSignal,
) {
  return client.stream(LOGS_PATH, {
    path: pathOf(scope),
    query: {
      ...(query.service ? { service: query.service } : {}),
      follow: true,
      from: query.range.until,
      ...(cursor ? { cursor } : {}),
    },
    signal,
  });
}
