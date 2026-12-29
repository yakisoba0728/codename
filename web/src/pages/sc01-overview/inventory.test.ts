import { describe, expect, it } from "vitest";
import { createClient } from "../../api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import { cluster, operation, org, ORG_ID, SCOPE, server } from "../../../test/fixtures";
import {
  createActivityReader, failingCount, filterAttention, inventorySections, loadActivity, loadInventory,
  operationTarget, recentOperations, summarize,
} from "./inventory";
import { scopedList } from "./scopedList";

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

  it("surfaces severe organizations and matches names, phases and condition details without changing scope", () => {
    const inventory = (name: string, phase: "Ready" | "Lost" | "Unknown", complete = true) => ({
      org: org(ORG_ID, name),
      servers: {
        items: [server(name, name, phase, {
          conditions: [{ type: "Ready", status: "False", reason: "NoHeartbeat", lastTransitionTime: "2026-12-12T00:00:00Z" }],
        })],
        complete,
      },
      clusters: { items: [], complete: true },
    });
    const input = [inventory("ok", "Ready"), inventory("partial", "Ready", false), inventory("unknown", "Unknown"), inventory("web", "Lost")];
    const ordered = inventorySections(input);
    expect(ordered.map(({ inventory }) => inventory.org.metadata.name)).toEqual(["web", "unknown", "partial", "ok"]);
    const rows = ordered[0]?.summary.attention ?? [];
    expect(filterAttention(rows, "WEB lost heartbeat")).toHaveLength(1);
    expect(filterAttention(rows, "unknown")).toHaveLength(0);
    expect(input[0]?.org.metadata.name).toBe("ok");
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

describe("SC-01 partial lists and scope", () => {
  it("preserves a successful page and the other resource kind if a later page fails", async () => {
    const fake = fakeFetch({
      [`GET /api/v1/organizations/${ORG_ID}/servers`]: ({ url }) => url.includes("pageToken=next")
        ? problem(503, "E-SYS-002")
        : json({ items: [server("s", "lost", "Lost")], nextPageToken: "next" }),
      [`GET /api/v1/organizations/${ORG_ID}/clusters`]: json({ items: [cluster("c", "edge", "Ready")] }),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    const [result] = await loadInventory(client, [org(ORG_ID, "acme")], new AbortController().signal);
    expect(result?.servers.failure?.error).toMatchObject({ code: "E-SYS-002" });
    expect(result?.clusters.complete).toBe(true);
    expect(result && summarize(result)).toMatchObject({
      complete: false, servers: { total: 1, attention: 1 }, clusters: { ready: 1 },
    });
    expect(fake.calls).toHaveLength(3);
  });

  it("keeps the existing ten-page limit, marks duplicates and foreign rows, and propagates abort", async () => {
    const signal = new AbortController().signal;
    let pages = 0;
    const capped = await scopedList(
      async () => ({ items: [server(String(++pages), "web", "Ready")], nextPageToken: `page-${pages}` }),
      () => true, signal,
    );
    expect(capped.items).toHaveLength(10);
    expect(capped.complete).toBe(false);
    expect(capped.failure).toBeUndefined();
    const row = server("a", "only", "Lost");
    const other = server("b", "other", "Ready");
    other.metadata.org = "other";
    const result = await scopedList(async () => ({ items: [row, row, other] }), (s) => s.metadata.org === ORG_ID, signal);
    expect(result.items).toEqual([row]);
    expect(result.complete).toBe(false);
    expect(result.failure?.error).toMatchObject({ kind: "protocol" });
    const controller = new AbortController();
    controller.abort();
    await expect(scopedList(async () => ({ items: [row] }), () => true, controller.signal)).rejects.toMatchObject({ name: "AbortError" });
  });
});

describe("SC-01 actionable operations", () => {
  const activity = (reply: Reply) => {
    const fake = fakeFetch({ "GET /api/v1/operations": reply });
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    return loadActivity(client, ORG_ID, new AbortController().signal);
  };

  it("shows a scoped first-page sample and separate attention examples without following either token", async () => {
    const other = operation({ uid: "other", phase: "Failed" });
    other.metadata.org = "another";
    const alerts = ["Held", "Failed", "PartiallyApplied", "Failed"].map((phase, index) =>
      operation({ phase: phase as "Held" | "Failed" | "PartiallyApplied", uid: `op${index}`, createdAt: `2026-12-0${index + 1}T00:00:00Z` }));
    let reads = 0;
    const result = await activity(({ url }) => {
      reads++;
      return url.includes("phase=")
        ? json({ items: [...alerts, other, alerts[0], operation()], nextPageToken: "more" })
        : json({ items: [other, operation()], nextPageToken: "next" });
    });
    expect(reads).toBe(2);
    expect(result).toMatchObject({ recentSample: true, recentRead: 1, failing: 4, failingMore: true });
    expect(result.focus.map(({ op, count }) => [op.metadata.uid, count])).toEqual([["op0", 1], ["op2", 1], ["op3", 2]]);
    expect(result.recent[0]?.metadata.org).toBe(ORG_ID);
  });

  it("preserves a successful operation list when its sibling fails", async () => {
    const first = await activity(({ url }) => url.includes("phase=")
      ? json({ items: [operation({ phase: "Held" })] }) : problem(503, "E-SYS-002"));
    expect(first.recentFailure?.error).toMatchObject({ code: "E-SYS-002" });
    expect(first.focus[0]?.op.status.phase).toBe("Held");
    const second = await activity(({ url }) => url.includes("phase=")
      ? problem(503, "E-SYS-002") : json({ items: [operation()], nextPageToken: "" }));
    expect(second.failingFailure?.error).toMatchObject({ code: "E-SYS-002" });
    expect(second.recent).toHaveLength(1);
    expect(second.recentSample).toBe(false);
  });

  it("limits concurrent organization reads and skips a queued request cancelled before its turn", async () => {
    let active = 0;
    let peak = 0;
    const fake = fakeFetch({
      "GET /api/v1/operations": async () => {
        active++;
        peak = Math.max(peak, active);
        await Promise.resolve();
        active--;
        return json({ items: [] });
      },
    });
    const read = createActivityReader(createClient({ session: createDevBearerSession(), fetch: fake.fetch }));
    const signals = Array.from({ length: 8 }, () => new AbortController());
    const requests = signals.map(({ signal }, index) => read(String(index), signal));
    signals[4]?.abort();
    const results = await Promise.allSettled(requests);
    expect(results[4]?.status).toBe("rejected");
    expect(results.filter((result) => result.status === "fulfilled")).toHaveLength(7);
    expect(peak).toBe(6);
    expect(fake.calls).toHaveLength(14);
  });

  it("never reconstructs missing parent IDs from the selected organization or another operation", () => {
    const op = operation();
    expect(operationTarget(op, ORG_ID)).toEqual({ name: "app", params: SCOPE });
    expect(operationTarget(op, "other")).toBeUndefined();
    delete op.metadata.environment;
    expect(operationTarget(op, ORG_ID)).toBeUndefined();
    expect(operationTarget(operation({ subject: { kind: "Server", uid: "s" } }), ORG_ID))
      .toEqual({ name: "server", params: { org: ORG_ID, server: "s" } });
    expect(operationTarget(operation({ subject: { kind: "Environment", uid: "foreign" } }), ORG_ID)).toBeUndefined();
    expect(operationTarget(operation({ subject: { kind: "Release", uid: "r" } }), ORG_ID)).toBeUndefined();
  });
});
