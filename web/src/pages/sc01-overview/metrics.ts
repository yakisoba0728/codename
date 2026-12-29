import type { Server } from "@/api/types";

export const METRICS = ["cpuMillicores", "memoryBytes", "diskBytes"] as const;
export type Metric = (typeof METRICS)[number];
export const HISTORY_LIMIT = 12;
const HISTORY_MS = 10 * 60_000;
// Match the fleet read window in db/queries/fleet.sql. The tab's clock can
// only age a snapshot. It cannot turn a disconnected server into a live one.
const FRESH_MS = 30_000;
const CLOCK_SKEW_MS = 5_000;

type Sample = Partial<Record<Metric, number>> & { observedAt: string; at: number };

export interface Observation {
  server: Server;
  samples: readonly Sample[];
  latest?: Sample;
  /** Time to stop including this observation in the live comparison. */
  expiresAt?: string;
  incomplete: boolean;
  skewed: boolean;
}

export type Freshness = "fresh" | "stale" | "missing" | "clock";
export type StatusFilter = "all" | "issues" | "fresh";
export type Ranking = "usage" | "increase";

function readSample(metrics: Server["status"]["metrics"]): Sample | undefined {
  if (!metrics || typeof metrics.observedAt !== "string") return;
  const at = Date.parse(metrics.observedAt);
  if (!Number.isFinite(at)) return;
  const sample: Sample = { observedAt: metrics.observedAt, at };
  for (const key of METRICS) {
    const value = metrics[key];
    if (value !== undefined && Number.isSafeInteger(value) && value >= 0) sample[key] = value;
  }
  return METRICS.some((key) => sample[key] !== undefined) ? sample : undefined;
}

/**
 * One recorder for the mounted overview, scoped to the session and inventory.
 * Store numbers and timestamps only, pruning removed servers on every read.
 * No carry-forward: a missing report or an interrupted session breaks a series.
 */
export function createMetricHistory() {
  const groups = new Map<string, Map<string, readonly Sample[]>>();
  return (orgId: string, servers: readonly Server[], now = Date.now()): Observation[] => {
    const previous = groups.get(orgId);
    const current = new Map<string, readonly Sample[]>();
    const rows: Observation[] = [];
    for (const server of servers) {
      const { metadata, status } = server;
      if (metadata.org !== orgId || status.phase === "Decommissioned") continue;
      const latest = readSample(status.metrics);
      const skewed = !!latest && latest.at > now + CLOCK_SKEW_MS;
      const connected = !["Pending", "Unknown", "Lost"].includes(status.phase);
      const expiresAt = latest && connected && !skewed && now - latest.at < FRESH_MS
        ? new Date(latest.at + FRESH_MS).toISOString() : undefined;
      const samples: Sample[] = [];
      if (latest && expiresAt) {
        const prior = previous?.get(metadata.uid) ?? [];
        // A repeat (including differently formatted equal instants) replaces
        // the last point. A clock regression starts a separate series.
        if ((prior.at(-1)?.at ?? -Infinity) <= latest.at) {
          for (const sample of prior) {
            if (sample.at < latest.at && latest.at - sample.at <= HISTORY_MS) samples.push(sample);
          }
        }
        samples.push(latest);
        if (samples.length > HISTORY_LIMIT) samples.shift();
        current.set(metadata.uid, samples);
      }
      rows.push({
        server, latest, samples, skewed, expiresAt,
        incomplete: !!latest && METRICS.some((key) => latest[key] === undefined),
      });
    }
    groups.set(orgId, current);
    return rows;
  };
}

export function freshness(row: Observation, now: number): Freshness {
  if (!row.latest) return "missing";
  if (row.skewed) return "clock";
  if (!row.expiresAt || now - row.latest.at >= FRESH_MS) return "stale";
  return "fresh";
}

/** Never bridge a missing field with an older sample. */
export function difference(row: Observation, key: Metric): number | undefined {
  const value = row.latest?.[key];
  const previous = row.samples.at(-2)?.[key];
  return value !== undefined && previous !== undefined ? value - previous : undefined;
}

export interface MetricQuery {
  search: string;
  filter: StatusFilter;
  metric: Metric;
  ranking: Ranking;
}

export function compareMetrics(rows: readonly Observation[], now: number, query: MetricQuery) {
  const terms = query.search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  let total = 0;
  let fresh = 0;
  let issues = 0;
  const leaders = new Map<Metric, { row: Observation; value: number }>();
  const comparable = new Set<Metric>();
  const results: { row: Observation; state: Freshness; score?: number }[] = [];
  for (const row of rows) {
    const { metadata, spec, status } = row.server;
    if (terms.length) {
      const text = [metadata.name, metadata.uid, ...spec.roles, status.phase].join(" ").toLowerCase();
      if (!terms.every((term) => text.includes(term))) continue;
    }
    const state = freshness(row, now);
    const issue = state !== "fresh" || row.incomplete;
    total++;
    if (state === "fresh") fresh++;
    if (issue) issues++;
    if ((query.filter === "issues" && !issue) || (query.filter === "fresh" && state !== "fresh")) continue;
    let score: number | undefined;
    if (state === "fresh") {
      for (const key of METRICS) {
        const value = query.ranking === "usage" ? row.latest?.[key] : difference(row, key);
        if (value === undefined) continue;
        comparable.add(key);
        if (key === query.metric) score = value;
        if (query.ranking === "increase" && value <= 0) continue;
        if (value > (leaders.get(key)?.value ?? -Infinity)) leaders.set(key, { row, value });
      }
    }
    results.push({ row, state, score });
  }
  results.sort((a, b) =>
    Number(a.score === undefined) - Number(b.score === undefined) ||
    (b.score ?? 0) - (a.score ?? 0) ||
    a.row.server.metadata.name.localeCompare(b.row.server.metadata.name),
  );
  return { leaders, comparable, results, total, fresh, issues };
}
