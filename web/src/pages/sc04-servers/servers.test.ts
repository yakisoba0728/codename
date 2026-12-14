import { describe, expect, it } from "vitest";
import {
  clusterExclusionReasons,
  clusterNextSteps,
  clusterRuntime,
  exclusionReasons,
  formatBytes,
  formatMillicores,
  latestCondition,
  serverNextSteps,
  serverRuntime,
  sortByPhase,
} from "./servers";
import { clusterWith, condition, ORG_ID, serverWith } from "../../../test/fixtures";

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
