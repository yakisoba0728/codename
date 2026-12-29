import { describe, expect, it } from "vitest";
import {
  activeRevisions,
  currentRelease,
  currentRevisions,
  endpointSummary,
  envSummary,
  placementReview,
  replicaTotals,
  rollbackCandidates,
  serviceHealth,
} from "./app";
import { application, ASSIGNMENTS, newRelease, oldRelease, PLACEMENT_API, PLACEMENT_WORKER, REV_NEW, REV_OLD, TARGET_ID } from "../../../test/fixtures";

describe("placementReview", () => {
  it("lists the placements of the releases, newest release first, with their names, assignments and revisions", () => {
    const rows = placementReview(application(), [newRelease(), oldRelease()], ASSIGNMENTS);
    // Names come from ApplicationStatus.placements, never from an assignment's name (its own UID).
    expect(rows.map((r) => [r.ref, r.name])).toEqual([
      [PLACEMENT_API, "api-seoul"],
      [PLACEMENT_WORKER, "worker-seoul"],
    ]);
    expect(rows[0]?.assignments.map((a) => a.spec.slot)).toEqual([1, 2]);
    expect(rows[0]?.activeRevision).toBe(REV_NEW);
    expect(rows[0]?.lastHealthyRevision).toBe(REV_OLD);
    expect(rows.every((r) => r.inCurrentRelease)).toBe(true);
  });

  it("never guesses a placement from an assignment name", () => {
    // A name shaped like "<placement>-<slot>" means nothing: only placementRef joins an assignment to a placement.
    const lookalike = { ...ASSIGNMENTS[0]!, metadata: { ...ASSIGNMENTS[0]!.metadata, name: "api-seoul-1" }, spec: { ...ASSIGNMENTS[0]!.spec, placementRef: "other" } };
    const rows = placementReview(application(), [newRelease()], [lookalike]);
    expect(rows.every((r) => r.assignments.length === 0)).toBe(true);
  });

  it("joins an assignment to a placement only by placementRef", () => {
    const foreign = { ...ASSIGNMENTS[0]!, spec: { ...ASSIGNMENTS[0]!.spec, placementRef: "00000000-0000-4000-8000-0000000000d9" } };
    const rows = placementReview(application(), [newRelease()], [...ASSIGNMENTS, foreign]);
    expect(rows.flatMap((r) => r.assignments)).toHaveLength(ASSIGNMENTS.length);
  });

  it("has no rows for an app that was never deployed", () => {
    expect(placementReview(application(), [], [])).toEqual([]);
  });

  it("keeps a placement only an older release carries, marked as not current", () => {
    const older = oldRelease();
    older.spec.placementRefs = [...older.spec.placementRefs, "00000000-0000-4000-8000-0000000000d8"];
    const rows = placementReview(application(), [newRelease(), older], []);
    // The app no longer declares the old placement, so it has no name.
    expect(rows.map((r) => [r.ref, r.name, r.inCurrentRelease])).toEqual([
      [PLACEMENT_API, "api-seoul", true],
      [PLACEMENT_WORKER, "worker-seoul", true],
      ["00000000-0000-4000-8000-0000000000d8", undefined, false],
    ]);
  });

  it("keeps other declared placements visible after a one-placement rollback without filling gaps in its own report", () => {
    const latest = newRelease({ placements: [{ placementRef: PLACEMENT_API, activeRevision: REV_OLD }] });
    latest.spec.placementRefs = [PLACEMENT_API];
    const earlier = newRelease({
      placements: [
        { placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_OLD },
        { placementRef: PLACEMENT_WORKER, activeRevision: REV_NEW, lastHealthyRevision: REV_NEW, rollbackRevision: REV_OLD },
      ],
    });
    earlier.metadata.uid = oldRelease().metadata.uid;
    const rows = placementReview(application(), [latest, earlier], []);
    expect(activeRevisions(rows)).toEqual({ active: [REV_OLD, REV_NEW], mixed: true });
    expect(rows[0]?.lastHealthyRevision).toBeUndefined();
    expect(rows[0]?.rollbackRevision).toBeUndefined();
    expect(rows[1]?.rollbackRevision).toBe(REV_OLD);
    expect(rows[1]?.releaseRef).toBe(earlier.metadata.uid);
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

  it("never labels a zero-replica target as healthy", () => {
    const app = application();
    app.spec.placements[0]!.replicas = 0;
    app.status.services![0]!.readyReplicas = 0;
    expect(serviceHealth(app)[0]?.state).toBe("zero");
  });
});

describe("release helpers", () => {
  it("takes the first release: listRelease returns newest first", () => {
    expect(currentRelease([newRelease(), oldRelease()])?.metadata.name).toBe("api-r2");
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
    expect(rollbackCandidates(newRelease())).toEqual([{ placement: PLACEMENT_API, revision: REV_OLD }]);
    expect(rollbackCandidates(oldRelease())).toEqual([]);
  });

  it("offers the previous healthy revision once the new rollout is healthy", () => {
    const state = { placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_NEW };
    const candidates = (rollbackRevision: string) => rollbackCandidates(newRelease({ placements: [{ ...state, rollbackRevision }] }));
    expect(candidates(REV_OLD)).toEqual([{ placement: PLACEMENT_API, revision: REV_OLD }]);
    expect(candidates(REV_NEW)).toEqual([]);
    expect(candidates("unusable")).toEqual([]);
  });

  it("does not offer an ambiguous, removed, out-of-release or zero rollback target", () => {
    const state = { placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_OLD };
    expect(rollbackCandidates(newRelease({ placements: [state, state] }))).toEqual([]);
    expect(rollbackCandidates(newRelease(), application({ placements: [] }))).toEqual([]);
    const other = newRelease({ placements: [state] });
    other.spec.placementRefs = [PLACEMENT_WORKER];
    expect(rollbackCandidates(other)).toEqual([]);
    const zero = "00000000-0000-0000-0000-000000000000";
    expect(rollbackCandidates(newRelease({ placements: [{ ...state, rollbackRevision: zero }] }))).toEqual([]);
  });

  it("counts observed traffic independently of ready state, including shared targets", () => {
    const release = newRelease({
      targets: [
        { targetRef: TARGET_ID, ready: false, serving: true, revisionRef: REV_OLD, phase: "Prepare" },
        { targetRef: TARGET_ID, ready: true, serving: false, revisionRef: REV_OLD },
        { targetRef: TARGET_ID, ready: true },
        { targetRef: TARGET_ID, ready: true, serving: true, revisionRef: REV_NEW },
      ],
    });
    expect(endpointSummary(release)).toEqual({ ready: 3, serving: 2, unknown: 1, other: 1 });
  });

  it("splits env into plain values and secret references, names only", () => {
    expect(envSummary({ B: "1", A: "2", S: { secretRef: "x" } })).toEqual({ values: ["A", "B"], secrets: ["S"] });
    expect(envSummary(undefined)).toEqual({ values: [], secrets: [] });
  });
});
