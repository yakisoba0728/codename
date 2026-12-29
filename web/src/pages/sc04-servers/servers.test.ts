import { describe, expect, it } from "vitest";
import {
  clusterExclusionReasons,
  clusterNextSteps,
  clusterRuntime,
  enrollmentOrder,
  exclusionReasons,
  filterInventory,
  formatBytes,
  formatMillicores,
  initialInventoryFilters,
  inventoryIndex,
  latestCondition,
  serverNextSteps,
  serverRuntime,
  sortByPhase,
} from "./servers";
import { clusterWith, condition, ORG_ID, serverWith, T0, T1 } from "../../../test/fixtures";

describe("inventory controls", () => {
  const nodes = [
    serverWith("missing", "alpha", "Ready", { lastSeenAt: T1 }),
    serverWith("zero", "beta", "Ready", {
      lastSeenAt: T0, metrics: { observedAt: T0, cpuMillicores: 0, memoryBytes: 0, diskBytes: 0 },
    }),
    serverWith("high", "gamma", "Ready", {
      metrics: { observedAt: T1, cpuMillicores: 900, memoryBytes: 1234 }, dataReachable: false,
    }, ["edge", "workload"]),
    serverWith("old", "old", "Decommissioned", { metrics: { observedAt: T0, cpuMillicores: 5000 } }),
  ];
  const index = inventoryIndex(nodes);
  const ids = (filters: Partial<typeof initialInventoryFilters>) =>
    filterInventory(index, { ...initialInventoryFilters, ...filters }).map(({ resource }) => resource.metadata.uid);

  it("combines case-insensitive field searches, server roles and actionable states", () => {
    expect(ids({ search: " GAMMa   100.64 docker ", role: "edge", phase: "attention" })).toEqual(["high"]);
    expect(ids({ search: "gamma", role: "builder" })).toEqual([]);
    expect(ids({ phase: "missing" })).toEqual(["missing", "high"]);
    expect(ids({ phase: "Decommissioned" })).toEqual(["old"]);
  });

  it("keeps missing observations after zero and always keeps history last", () => {
    expect(ids({ sort: "cpuMillicores" })).toEqual(["high", "zero", "missing", "old"]);
    expect(ids({ sort: "oldest" })).toEqual(["zero", "missing", "high", "old"]);
    expect(nodes.map((node) => node.metadata.uid)).toEqual(["missing", "zero", "high", "old"]);
  });

  it("matches cluster nodes and condition reasons without assigning server roles to a cluster", () => {
    const clusters = inventoryIndex([clusterWith("k", "prod", "Ready", {
      nodes: ["node-12"], conditions: [condition("Schedulable", "False", "Maintenance")],
    })]);
    expect(filterInventory(clusters, { ...initialInventoryFilters, phase: "attention", search: "k3s maintenance NODE-12" })).toHaveLength(1);
    expect(filterInventory(clusters, { ...initialInventoryFilters, role: "workload" })).toHaveLength(0);
  });
});

describe("enrollment deadlines", () => {
  it("prioritizes live requests and preserves the API phase after the deadline", () => {
    const base = { targetRef: { kind: "Server", uid: "s" }, generation: 1, fingerprint: "sha256:abc", phase: "Pending" } as const;
    const result = enrollmentOrder([
      { ...base, uid: "overdue", expiresAt: T0 },
      { ...base, uid: "live", expiresAt: T1 },
      { ...base, uid: "approved", phase: "Approved", expiresAt: T0 },
    ], Date.parse(T0));
    expect(result[0]?.request.uid).toBe("live");
    expect(result.filter(({ overdue }) => overdue).map(({ request }) => request)).toMatchObject([{ uid: "overdue", phase: "Pending" }]);
  });
});

describe("sortByPhase", () => {
  it("puts attention phases first, history last, and breaks ties by name", () => {
    const sorted = sortByPhase([
      serverWith("a", "b-ready", "Ready"),
      serverWith("b", "old", "Decommissioned"),
      serverWith("c", "a-ready", "Ready"),
      serverWith("d", "lost", "Lost"),
      serverWith("e", "slow", "Degraded"),
    ]);
    expect(sorted.map((s) => s.metadata.name)).toEqual(["lost", "slow", "a-ready", "b-ready", "old"]);
  });
});

describe("latestCondition", () => {
  it("returns the most recently changed condition", () => {
    const older = { ...condition("A", "True", "x"), lastTransitionTime: "2026-12-01T00:00:00Z" };
    const newer = { ...condition("B", "False", "y"), lastTransitionTime: "2026-12-02T00:00:00Z" };
    expect(latestCondition([older, newer])?.type).toBe("B");
    expect(latestCondition([])).toBeUndefined();
  });
});

describe("serverRuntime", () => {
  it("is docker for a workload server and nothing for the others, whatever the capabilities say", () => {
    expect(serverRuntime(serverWith("s", "s", "Ready"))).toBe("docker");
    // `runtime.*` is not a capability key of the contract: it is neither read nor needed.
    expect(serverRuntime(serverWith("s", "s", "Ready", { capabilities: { "runtime.podman": { supported: true } } }))).toBe("docker");
    expect(serverRuntime(serverWith("s", "s", "Ready", {}, ["edge"]))).toBeUndefined();
    expect(serverRuntime(serverWith("s", "s", "Ready", { capabilities: { "runtime.docker": { supported: true } } }, ["builder"]))).toBeUndefined();
  });
});

describe("clusterRuntime", () => {
  it("joins runtime and distribution", () => {
    expect(clusterRuntime(clusterWith("c", "c", "Ready"))).toBe("kubernetes · k3s");
  });
});

describe("exclusionReasons", () => {
  it("collects Schedulable=False, unsupported capabilities and an unreachable data path", () => {
    const reasons = exclusionReasons({
      conditions: [condition("Schedulable", "False", "DiskPressure", "no space"), condition("DiskPressure", "True", "High")],
      capabilities: { "isolation.standard": { supported: false, reason: "not rootless" }, "runtime.docker": { supported: true } },
      dataReachable: false,
    });
    expect(reasons.map((r) => r.kind)).toEqual(["condition", "capability", "data-path"]);
    expect(reasons[1]).toMatchObject({ key: "isolation.standard", reason: "not rootless" });
  });

  it("gives no capability or data-path reason for a server that reports neither", () => {
    expect(exclusionReasons({ conditions: [] })).toEqual([]);
    expect(exclusionReasons({ conditions: [condition("Schedulable", "False", "Drain", "draining")] }).map((r) => r.kind)).toEqual(["condition"]);
  });

  it("is empty for a healthy resource", () => {
    expect(exclusionReasons({ conditions: [], capabilities: { a: { supported: true } }, dataReachable: true })).toEqual([]);
  });

  it("adds False conditions of a cluster that is not Ready", () => {
    const degraded = clusterWith("c", "c", "Degraded", { conditions: [condition("PolicyEnforced", "False", "VAPNotEnforced", "x")] });
    expect(clusterExclusionReasons(degraded)).toHaveLength(1);
    const ready = clusterWith("c", "c", "Ready", { conditions: [condition("PolicyEnforced", "False", "VAPNotEnforced", "x")] });
    expect(clusterExclusionReasons(ready)).toHaveLength(0);
  });
});

describe("next steps", () => {
  it("gives CLI commands for Degraded, Unknown and Lost servers only", () => {
    const uid = "00000000-0000-4000-8000-000000000104";
    const degraded = serverNextSteps(serverWith(uid, "s", "Degraded"));
    expect(degraded.map((s) => s.purpose)).toEqual(["inspect", "doctor"]);
    expect(degraded[0]?.command).toBe(`codename server show ${uid} --org-id ${ORG_ID} -o json`);
    expect(serverNextSteps(serverWith(uid, "s", "Unknown")).map((s) => s.purpose)).toEqual(["inspect", "doctor"]);
    const lost = serverNextSteps(serverWith(uid, "s", "Lost"));
    expect(lost.map((s) => s.purpose)).toEqual(["inspect", "enrollment"]);
    expect(lost[1]?.command).toBe(`codename enrollment list --org ${ORG_ID}`);
    for (const phase of ["Ready", "Pending", "Decommissioned"] as const) {
      expect(serverNextSteps(serverWith(uid, "s", phase))).toEqual([]);
    }
  });

  it("points an attention cluster at cluster verify", () => {
    const uid = "00000000-0000-4000-8000-000000000201";
    expect(clusterNextSteps(clusterWith(uid, "c", "Degraded"))[0]?.command).toBe(
      `echo '{}' | codename cluster verify ${uid} --org-id ${ORG_ID} --from-stdin`,
    );
    // A UID that is not a UUID never reaches the copied command.
    expect(clusterNextSteps(clusterWith("c; rm -rf ~", "c", "Degraded"))[0]?.command).toContain("verify <cluster-id> ");
    expect(clusterNextSteps(clusterWith("c", "c", "Ready"))).toEqual([]);
  });
});

describe("formatting", () => {
  it("formats bytes in binary units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(1536)).toBe("1.5 KiB");
    expect(formatBytes(Math.round(6.2 * 1024 ** 3))).toBe("6.2 GiB");
    expect(formatBytes(2 * 1024 ** 3)).toBe("2 GiB");
    expect(formatBytes(182 * 1024 ** 3)).toBe("182 GiB");
  });

  it("keeps millicores as the API reports them", () => {
    expect(formatMillicores(1850)).toBe("1850m");
  });
});
