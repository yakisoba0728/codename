import {
  filterLogs, isRedacted, matchesSource,
  type localSearch, type LogItem, type LogRecord, type LogSource,
} from "./logs";

export const SIGNALS = ["errors", "warnings", "truncated", "redacted", "gaps"] as const;
export type Signal = (typeof SIGNALS)[number];
export type Diagnostic = Signal | "all";
type Level = "errors" | "warnings";

interface Signals {
  level?: Level;
  redacted: boolean;
  truncated: boolean;
}

// A deliberately small set of hints, not severity from the API. Inspect a
// bounded first line and require a level prefix or a named level field. Never
// execute a user pattern, parse the payload as markup, or emit a snippet.
const PREFIX = /^(?:\[(?:stdout|stderr)\]\s*)?(?:\[?\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d[\d.,Z:+-]*\]?\s+)?\[?(error|err|critical|crit|fatal|panic|warn(?:ing)?|오류|에러|경고|치명적)(?=$|[\s:,\]])/i;
const FIELD = /(?:^|[\s,{])["']?(?:log\.level|level|severity|lvl)["']?\s*[:=]\s*["']?(error|err|critical|crit|fatal|panic|warn(?:ing)?|오류|에러|경고|치명적)(?=$|[\s"',}\]])/i;
const classified = new WeakMap<LogRecord, Signals>();

export function signals(record: LogRecord): Signals {
  const cached = classified.get(record);
  if (cached) return cached;
  const { entry } = record;
  const header = entry.text.slice(0, 512).split(/\r?\n/, 1)[0]!.trimStart();
  const marker = PREFIX.exec(header)?.[1] ?? FIELD.exec(header)?.[1];
  const flags: Signals = {
    level: !marker ? undefined : /^(?:warn|경고)/i.test(marker) ? "warnings" : "errors",
    redacted: isRedacted(entry.text),
    truncated: entry.truncated,
  };
  classified.set(record, flags);
  return flags;
}

interface Options {
  search?: ReturnType<typeof localSearch>;
  source: LogSource;
  diagnostic: Diagnostic;
  context: boolean;
}

/** Context never crosses a gap, service, operation or selected channel. */
function addContext(items: readonly LogItem[], index: number, source: LogSource, result: Set<LogItem>) {
  const current = items[index];
  if (current?.kind !== "log") return;
  const { service, stream, operationRef } = current.record;
  for (const step of [-1, 1]) {
    for (let distance = 1; distance <= 2; distance++) {
      const item = items[index + distance * step];
      if (item?.kind !== "log" || item.record.service !== service || item.record.stream !== stream ||
          item.record.operationRef !== operationRef || !matchesSource(item.record, source)) break;
      result.add(item);
    }
  }
}

/**
 * Count signals inside the literal search and channel selection before
 * applying the diagnostic. Gap events always survive every local filter.
 * Only the requested matches participate in navigation, never context rows.
 */
export function exploreLogs(items: readonly LogItem[], { search, source, diagnostic, context }: Options) {
  const counts: Record<Signal, number> = { errors: 0, warnings: 0, redacted: 0, truncated: 0, gaps: 0 };
  const hits = new Set<LogItem>();
  for (const item of filterLogs(items, search, source)) {
    if (item.kind === "gap") {
      counts.gaps++;
      if (diagnostic === "gaps") hits.add(item);
      continue;
    }
    const flags = signals(item.record);
    if (flags.level) counts[flags.level]++;
    if (flags.truncated) counts.truncated++;
    if (flags.redacted) counts.redacted++;
    if (diagnostic === "all" || diagnostic === flags.level ||
        (diagnostic === "redacted" && flags.redacted) || (diagnostic === "truncated" && flags.truncated)) hits.add(item);
  }
  const neighbors = new Set<LogItem>();
  if (context && diagnostic !== "gaps" && (search || diagnostic !== "all")) {
    items.forEach((item, index) => { if (hits.has(item)) addContext(items, index, source, neighbors); });
    for (const hit of hits) neighbors.delete(hit);
  }
  const positions: number[] = [];
  const visible: LogItem[] = [];
  let lastLineAt: string | undefined;
  for (const item of items) {
    if (item.kind === "log") lastLineAt = item.record.at;
    if (hits.has(item)) positions.push(visible.length);
    else if (item.kind !== "gap" && !neighbors.has(item)) continue;
    visible.push(item);
  }
  return { visible, counts, positions, neighbors, lastLineAt };
}
