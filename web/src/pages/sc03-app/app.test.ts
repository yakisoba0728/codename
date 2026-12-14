import { describe, expect, it } from "vitest";
import {
  currentRelease,
  currentRevisions,
  envSummary,
  placementNameOf,
  placementReview,
  replicaTotals,
  rollbackCandidates,
  serviceHealth,
} from "./app";
import { application, ASSIGNMENTS, newRelease, oldRelease, PLACEMENT_API, PLACEMENT_WORKER, REV_NEW, REV_OLD } from "../../../test/fixtures";

describe("placementNameOf", () => {
  it("names a placement after the assignments called placement-slot, preferring the longest match", () => {
    expect(placementNameOf(["api-seoul-0", "api-seoul-1"], ["api", "api-seoul"])).toBe("api-seoul");
    expect(placementNameOf(["x-3"], ["api-seoul"])).toBeUndefined();
    expect(placementNameOf(["a.b-0"], ["a.b", "axb"])).toBe("a.b");
  });
});

describe("placementReview", () => {
  it("joins declared placements, assignments and the newest release's revisions", () => {
    const rows = placementReview(application(), [oldRelease(), newRelease()], ASSIGNMENTS);
    expect(rows.map((r) => r.spec?.name)).toEqual(["api-seoul", "worker-seoul"]);
    expect(rows[0]?.ref).toBe(PLACEMENT_API);
    expect(rows[0]?.assignments.map((a) => a.spec.slot)).toEqual([0, 1]);
    expect(rows[0]?.activeRevision).toBe(REV_NEW);
    expect(rows[0]?.lastHealthyRevision).toBe(REV_OLD);
    expect(rows[1]?.ref).toBe(PLACEMENT_WORKER);
  });

  it("keeps declared placements of an app that was never deployed, without servers", () => {
    const rows = placementReview(application(), [], []);
    expect(rows).toHaveLength(2);
    expect(rows.every((r) => r.ref === undefined && r.assignments.length === 0)).toBe(true);
  });

  it("lists a release placement that no declaration matches", () => {
    const rows = placementReview(application(), [newRelease()], []);
    expect(rows.filter((r) => r.spec === undefined).map((r) => r.ref)).toEqual([PLACEMENT_API, PLACEMENT_WORKER]);
  });
});

describe("serviceHealth and replicaTotals", () => {
  it("compares ready replicas with what the placements ask for", () => {
    const services = serviceHealth(application());
    expect(services.map((s) => [s.name, s.desired, s.ready, s.state])).toEqual([
      ["api", 2, 1, "partial"],
      ["worker", 1, 1, "ok"],
    ]);
    expect(services[0]?.explicitReadiness).toBe(true);
    expect(services[1]?.explicitReadiness).toBe(false);
    expect(replicaTotals(services)).toEqual({ desired: 3, ready: 2, observed: true });
  });

  it("marks a service without observation", () => {
    const services = serviceHealth(application({ services: [] }));
    expect(services.map((s) => s.state)).toEqual(["unobserved", "unobserved"]);
    expect(replicaTotals(services).observed).toBe(false);
  });
});

describe("release helpers", () => {
  it("picks the newest release", () => {
    expect(currentRelease([oldRelease(), newRelease()])?.metadata.name).toBe("api-r2");
    expect(currentRelease([])).toBeUndefined();
  });

  it("reports mixed revisions across placements", () => {
    const mixed = newRelease({
      placements: [
        { placementRef: PLACEMENT_API, activeRevision: REV_NEW },
        { placementRef: PLACEMENT_WORKER, activeRevision: REV_OLD },
      ],
    });
    expect(currentRevisions(mixed)).toEqual({ active: [REV_NEW, REV_OLD], mixed: true });
    expect(currentRevisions(newRelease()).mixed).toBe(false);
    expect(currentRevisions(undefined)).toEqual({ active: [], mixed: false });
  });

  it("finds placements whose last healthy revision differs", () => {
    expect(rollbackCandidates(newRelease())).toEqual([PLACEMENT_API]);
    expect(rollbackCandidates(oldRelease())).toEqual([]);
  });

  it("splits env into plain values and secret references, names only", () => {
    expect(envSummary({ B: "1", A: "2", S: { secretRef: "x" } })).toEqual({ values: ["A", "B"], secrets: ["S"] });
    expect(envSummary(undefined)).toEqual({ values: [], secrets: [] });
  });
});
