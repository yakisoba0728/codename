import { describe, expect, it } from "vitest";
import type { Server } from "@/api/types";
import { ORG_ID, serverWith } from "../../../test/fixtures";
import { compareMetrics, createMetricHistory, difference, freshness, HISTORY_LIMIT, type MetricQuery } from "./metrics";

const now = Date.parse("2026-12-29T07:00:00Z");
const stamp = (ms: number) => new Date(ms).toISOString();
const base: MetricQuery = { metric: "cpuMillicores", search: "", filter: "all", ranking: "usage" };
const sample = (id: string, cpu: number, at = now, phase: Server["status"]["phase"] = "Ready") =>
  serverWith(id, id, phase, { metrics: { observedAt: stamp(at), cpuMillicores: cpu, memoryBytes: 0, diskBytes: 4 } });

describe("SC-01 server observations", () => {
  it("preserves real zeros and partial fields, excludes invalid or disconnected data and ages by observedAt alone", () => {
    const old = sample("stale", 1100, now - 30_000);
    old.status.lastSeenAt = stamp(now);
    const rows = createMetricHistory()(ORG_ID, [
      sample("live", 0), old, sample("future", 3000, now + 5001), sample("lost", 4000, now, "Lost"),
      sample("unknown", 6000, now, "Unknown"), sample("pending", 4700, now, "Pending"),
      serverWith("broken", "invalid", "Ready", { metrics: { observedAt: "invalid", cpuMillicores: 20_000 } }),
      serverWith("missing", "none", "Ready", { lastSeenAt: stamp(now) }),
      serverWith("partial", "incomplete", "Ready", {
        metrics: { observedAt: stamp(now + 5000), memoryBytes: 8, diskBytes: -1, cpuMillicores: NaN },
      }),
      serverWith("invalid", "invalid", "Ready", {
        metrics: { observedAt: stamp(now), memoryBytes: Infinity, diskBytes: 0.5, cpuMillicores: Number.MAX_SAFE_INTEGER + 1 },
      }),
      sample("old", 50_000, now, "Decommissioned"),
    ], now);
    expect(rows.map((row) => freshness(row, now))).toEqual([
      "fresh", "stale", "clock", "stale", "stale", "stale", "missing", "missing", "fresh", "missing",
    ]);
    expect(rows[8]?.latest).toEqual({ at: now + 5000, observedAt: stamp(now + 5000), memoryBytes: 8 });
    const { results, leaders, issues, fresh } = compareMetrics(rows, now, base);
    expect(results[0]?.score).toBe(0);
    expect(leaders.get("cpuMillicores")?.value).toBe(0);
    expect(leaders.get("memoryBytes")?.value).toBe(8);
    expect([fresh, issues]).toEqual([2, 9]);
    expect(compareMetrics(rows, now + 30_000, base).leaders.has("cpuMillicores")).toBe(false);
    expect(compareMetrics(rows, now + 35_000, base).leaders.size).toBe(0);
  });

  it("bounds history by server and time, replaces equal instants and never interpolates missing measurements", () => {
    const record = createMetricHistory();
    for (let n = HISTORY_LIMIT + 30; n >= 0; n--) {
      const at = now - n * 10_000;
      record(ORG_ID, [sample("a", n, at)], at);
    }
    const duplicate = sample("a", 4);
    duplicate.status.metrics!.observedAt = "2026-12-29T16:00:00+09:00";
    const [row] = record(ORG_ID, [duplicate], now);
    expect(row?.samples).toHaveLength(HISTORY_LIMIT);
    expect(row?.samples.at(-1)?.cpuMillicores).toBe(4);
    expect(difference(row!, "cpuMillicores")).toBe(3);
    const partial = sample("a", 8, now + 10_000);
    delete partial.status.metrics?.cpuMillicores;
    record(ORG_ID, [partial], now + 10_000);
    const [later] = record(ORG_ID, [sample("a", 9, now + 20_000)], now + 20_000);
    expect(difference(later!, "cpuMillicores")).toBeUndefined();
    expect(difference(later!, "memoryBytes")).toBe(0);
    const delayed = now + 630_000;
    expect(record(ORG_ID, [sample("a", 10, delayed)], delayed)[0]?.samples).toHaveLength(1);
    expect(record(ORG_ID, [sample("a", 11, delayed - 5000)], delayed)[0]?.samples).toHaveLength(1);
  });

  it("isolates repeated server IDs, removed servers, missing reports and disconnected sessions", () => {
    const record = createMetricHistory();
    const other = sample("same", 7);
    other.metadata.org = "other";
    record(ORG_ID, [sample("same", 1)], now);
    expect(record("other", [sample("same", 2), other], now).map((r) => r.samples.length)).toEqual([1]);
    for (const transition of [[], [serverWith("same", "same", "Ready")], [sample("same", 3, now, "Lost")]]) {
      record(ORG_ID, transition, now);
      expect(record(ORG_ID, [sample("same", 5, now + 1000)], now + 1000)[0]?.samples).toHaveLength(1);
    }
    expect(createMetricHistory()(ORG_ID, [sample("same", 7, now + 2000)], now + 2000)[0]?.samples).toHaveLength(1);
  });

  it("ranks only observed changes and supports local search by role, ID and phase", () => {
    const record = createMetricHistory();
    record(ORG_ID, [sample("peak", 810, now - 10_000), sample("rising", 0, now - 8000)], now);
    const rows = record(ORG_ID, [sample("peak", 800), sample("newest", 500), sample("rising", 210)], now);
    expect(compareMetrics(rows, now, base).leaders.get("cpuMillicores")?.value).toBe(800);
    const delta = compareMetrics(rows, now, { ...base, ranking: "increase" });
    expect(delta.leaders.get("cpuMillicores")?.value).toBe(210);
    expect(delta.leaders.has("memoryBytes")).toBe(false);
    expect(delta.results.map((result) => result.score)).toEqual([210, -10, undefined]);
    expect(compareMetrics(rows, now, { ...base, search: "workload READY peak" }).total).toBe(1);
    expect(compareMetrics(rows, now, { ...base, filter: "issues" }).results).toHaveLength(0);
    expect(compareMetrics(rows, now + 30_000, { ...base, filter: "fresh" }).results).toHaveLength(0);
  });
});
