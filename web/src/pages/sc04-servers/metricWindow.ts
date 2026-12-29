import type { Schemas } from "@/api/types";

export type MetricWindow = 15 | 30 | 60;
export type History = Schemas["ServerMetricsHistory"];
type Minute = Schemas["ServerMetricsMinute"];
type Sample = Schemas["ResourceMetrics"];
export type MetricKey = "cpuMillicores" | "memoryBytes" | "diskBytes";
export interface Bucket {
  start: number;
  point?: Minute;
}

const minute = 60_000;

export function measurement(value: unknown): number | undefined {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
}

function instant(value: unknown): number {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value)
    ? Date.parse(value) : Number.NaN;
}

function validSample(sample: Sample, at: number): boolean {
  const observed = instant(sample.observedAt);
  // A sub-millisecond observation just inside the lower bound rounds down in JS.
  return observed >= at - 30_000 && observed < at + 65_000 &&
    [sample.cpuMillicores, sample.memoryBytes, sample.diskBytes].some((v) => measurement(v) !== undefined);
}

// Anchor the range to the server's clock. Missing buckets stay empty, including
// the leading/trailing gaps on either side of the last connected session.
export function historyBuckets(history: History, range: MetricWindow): Bucket[] | undefined {
  const end = instant(history.windowEnd);
  if (!Number.isFinite(end) || end % minute !== 0 || !Array.isArray(history.points) || history.points.length > 60) return;
  if (history.lastObservedAt !== undefined && !(instant(history.lastObservedAt) < end + 5_000)) return;
  const start = end - range * minute;
  const buckets: Bucket[] = Array.from({ length: range }, (_, index) => ({ start: start + index * minute }));
  let earliest = end - 60 * minute;
  for (const point of history.points) {
    const at = instant(point?.minute);
    if (!Number.isFinite(at) || at % minute !== 0 || at < earliest || at >= end ||
      [point.hadGap, point.clockAnomaly, point.sessionChanged, point.previousSession].some((v) => typeof v !== "boolean") ||
      (point.sample !== undefined && (!point.sample || !validSample(point.sample, at)))) return;
    earliest = at + minute;
    if (at >= start) buckets[(at - start) / minute] = { start: at, point };
  }
  return buckets;
}

export function series(buckets: Bucket[], key: MetricKey) {
  const values = buckets.map(({ point }) => measurement(point?.sample?.[key]));
  const measured = values.filter((n) => n !== undefined);
  return {
    values,
    count: measured.length,
    last: measured.at(-1),
    max: measured.length ? Math.max(...measured) : undefined,
  };
}
