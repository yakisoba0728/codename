import { describe, expect, it } from "vitest";
import { countApps, latestRelease, serviceLines } from "./environment";
import { envApp, release } from "../../../test/fixtures";

describe("latestRelease", () => {
  it("picks the newest release by creation time whatever the list order", () => {
    const releases = [
      release("r2", "web-r2", "rev2", "2026-12-12T00:00:00Z", { phase: "Ready" }),
      release("r3", "web-r3", "rev3", "2026-12-13T00:00:00Z", { phase: "Progressing" }),
      release("r1", "web-r1", "rev1", "2026-12-01T00:00:00Z", { phase: "Reconciled" }),
    ];
    expect(latestRelease(releases)?.metadata.name).toBe("web-r3");
  });

  it("is undefined for no releases", () => {
    expect(latestRelease([])).toBeUndefined();
  });
});

describe("serviceLines", () => {
  it("sums placement replicas per service and reads observed ready replicas", () => {
    const app = envApp("a1", "api", "Progressing", {
      api: { replicas: 2, ready: 1 },
      worker: { type: "worker", replicas: 1 },
    });
    app.spec.placements.push({ name: "api-2", service: "api", groupRef: "g", replicas: 1 });
    expect(serviceLines(app)).toEqual([
      { name: "api", type: "web", desired: 3, ready: 1 },
      { name: "worker", type: "worker", desired: 1, ready: undefined },
    ]);
  });
});

describe("countApps", () => {
  it("counts Ready apps and apps that need a look", () => {
    const apps = [
      envApp("a1", "a", "Ready"),
      envApp("a2", "b", "Degraded"),
      envApp("a3", "c", "Mixed"),
      envApp("a4", "d", "Pending"),
    ];
    expect(countApps(apps)).toEqual({ total: 4, ready: 1, attention: 2 });
  });
});
