import { describe, expect, it } from "vitest";
import { cluster, operation, org, ORG_ID, server } from "../../../test/fixtures";
import { failingCount, recentOperations, summarize } from "./inventory";

describe("SC-01 summarize", () => {
  it("counts phases, Ready workload servers and the latest observation", () => {
    const summary = summarize({
      org: org(ORG_ID, "acme"),
      servers: {
        complete: true,
        items: [
          server("s1", "web-1", "Ready", { lastSeenAt: "2026-12-14T01:00:00Z" }),
          server("s2", "edge-1", "Ready", { roles: ["edge"], lastSeenAt: "2026-12-14T03:00:00Z" }),
          server("s3", "web-2", "Degraded", { lastSeenAt: "2026-12-14T02:00:00Z" }),
          server("s4", "old", "Decommissioned"),
          server("s5", "lost-1", "Lost"),
        ],
      },
      clusters: { complete: false, items: [cluster("c1", "k3s", "Ready"), cluster("c2", "k3s-b", "Unknown")] },
    });

    expect(summary.servers).toEqual({ total: 4, ready: 2, attention: 2, workloadReady: 1 });
    expect(summary.clusters).toEqual({ total: 2, ready: 1, attention: 1 });
    expect(summary.lastSeenAt).toBe("2026-12-14T03:00:00Z");
    expect(summary.complete).toBe(false);
    // Worst phase first: Lost, Degraded, Unknown.
    expect(summary.attention.map((a) => `${a.kind}:${a.name}:${a.phase}`)).toEqual([
      "server:lost-1:Lost",
      "server:web-2:Degraded",
      "cluster:k3s-b:Unknown",
    ]);
  });

  it("picks the most recently changed condition as the cause", () => {
    const summary = summarize({
      org: org(ORG_ID, "acme"),
      servers: {
        complete: true,
        items: [
          server("s1", "web-1", "Degraded", {
            conditions: [
              { type: "Ready", status: "False", reason: "Old", lastTransitionTime: "2026-12-13T00:00:00Z" },
              { type: "IsolationDegraded", status: "True", reason: "FirewallMissing", lastTransitionTime: "2026-12-14T00:00:00Z" },
            ],
          }),
        ],
      },
      clusters: { complete: true, items: [] },
    });
    expect(summary.attention[0]?.condition?.reason).toBe("FirewallMissing");
  });
});

describe("SC-01 operations", () => {
  const at = (n: number, createdAt: string | undefined, phase: "Succeeded" | "Failed" | "Held" | "Shift" = "Succeeded") =>
    operation({ uid: `00000000-0000-4000-8000-00000000080${n}`, name: `op-${n}`, phase, ...(createdAt ? { createdAt } : {}) });

  it("takes the newest n by creation time whatever the list order", () => {
    const items = [at(1, "2026-12-10T00:00:00Z"), at(2, "2026-12-14T00:00:00Z"), at(3, "2026-12-12T00:00:00Z"), at(4, "2026-12-13T00:00:00Z")];
    expect(recentOperations(items, 3).map((o) => o.metadata.name)).toEqual(["op-2", "op-4", "op-3"]);
    expect(recentOperations(items, 10)).toHaveLength(4);
    expect(recentOperations([], 5)).toEqual([]);
    // The input is left as it was.
    expect(items.map((o) => o.metadata.name)).toEqual(["op-1", "op-2", "op-3", "op-4"]);
  });

  it("puts an unreadable creation time last", () => {
    const items = [at(1, "not a time"), at(2, "2026-12-10T00:00:00Z")];
    expect(recentOperations(items, 2).map((o) => o.metadata.name)).toEqual(["op-2", "op-1"]);
  });

  it("counts only the attention phases as failing", () => {
    const items = [at(1, undefined, "Failed"), at(2, undefined, "Held"), at(3, undefined, "Succeeded"), at(4, undefined, "Shift")];
    expect(failingCount(items)).toBe(2);
    expect(failingCount([])).toBe(0);
  });
});
