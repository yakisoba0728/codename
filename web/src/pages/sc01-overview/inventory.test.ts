import { describe, expect, it } from "vitest";
import { cluster, org, ORG_ID, server } from "../../../test/fixtures";
import { summarize } from "./inventory";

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
