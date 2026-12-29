import { describe, expect, it } from "vitest";
import { endpoint, operation, progress, rolloutRelease, REV_NEW, REV_OLD } from "../../../test/fixtures";
import {
  applyProgress,
  buildTimeline,
  durationParts,
  elapsedMs,
  filterOperations,
  filterQuery,
  formatDuration,
  isTerminal,
  operationWindow,
  parseFilters,
  pushBounded,
  rollbackAdvice,
  summarizeTraffic,
} from "./operations";

const units = { d: "d", h: "h", m: "m", s: "s" };

describe("filters", () => {
  it("combines kind with literal words across names, references, phases and failure evidence", () => {
    const deploy = operation({ name: "한빛-API [1]", phase: "Failed", status: { failureClass: "user_build" } });
    const other = operation({ name: "한빛-worker", type: "rollback", uid: "other" });
    const rows = [deploy, other];
    expect(filterOperations(rows, "한빛  API [1] user_build failed", "")).toEqual([deploy]);
    expect(filterOperations(rows, deploy.spec.subjectRef.uid.toUpperCase(), "rollback")).toEqual([other]);
    expect(filterOperations(rows, "한빛-API", "rollback")).toEqual([]);
    expect(filterOperations(rows, ".*", "")).toEqual([]);
    expect(filterOperations(rows, "   ", "")).toEqual(rows);
  });

  it("reads org, app and the phase group from the query and ignores the rest", () => {
    expect(parseFilters({ org: "o1", app: "a1", phase: "attention", x: "y" })).toEqual({ org: "o1", app: "a1", group: "attention" });
    expect(parseFilters({ phase: "bogus", org: "" })).toEqual({ org: undefined, app: undefined, group: "all" });
  });

  it("builds a link query that keeps filters and leaves defaults out", () => {
    const filters = parseFilters({ org: "o1", app: "a1", phase: "active" });
    expect(filterQuery(filters)).toEqual({ org: "o1", app: "a1", phase: "active" });
    expect(filterQuery(filters, { app: undefined, group: "all" })).toEqual({ org: "o1" });
  });
});

describe("time", () => {
  it("reads historical steps around the operation and bounds a long-running stream", () => {
    const now = Date.parse("2026-12-20T00:00:00Z");
    const times = { createdAt: "2026-12-15T00:00:00Z", updatedAt: "2026-12-15T04:00:00Z" };
    expect(operationWindow(operation({ ...times, phase: "Succeeded" }), now)).toEqual({
      from: "2026-12-15T00:00:00.000Z", until: "2026-12-15T04:00:01.000Z",
    });
    const running = operationWindow(operation({ ...times, phase: "Build" }), now);
    expect(running.until).toBeUndefined();
    expect(now - Date.parse(running.from!)).toBeLessThan(86_400_000);
    expect(operationWindow(operation({ createdAt: "invalid" }), now)).toEqual({});
  });

  it("never rolls back a current snapshot when the stream replays older steps", () => {
    const op = operation({ phase: "Build", status: { step: 2 }, updatedAt: "2026-12-15T00:01:00Z" });
    const replay = progress("old", "Queued", "2026-12-15T00:00:00Z", 0);
    const next = progress("now", "Prepare", "2026-12-15T00:02:00Z");
    expect(applyProgress(op, replay)).toBe(op);
    expect(applyProgress(op, { ...next, operationRef: "other" })).toBe(op);
    const advanced = applyProgress(op, next);
    expect(advanced.status.phase).toBe("Prepare");
    expect(advanced.status.step).toBeUndefined();
    expect(advanced.metadata.updatedAt).toBe(next.at);
    const final = operation({ phase: "Failed", updatedAt: op.metadata.updatedAt });
    expect(applyProgress(final, next)).toBe(final);
  });

  it("measures a final operation to its last update and a running one to now", () => {
    const done = operation({ phase: "Succeeded", createdAt: "2026-12-15T00:00:00Z", updatedAt: "2026-12-15T00:02:30Z" });
    expect(elapsedMs(done, Date.parse("2026-12-16T00:00:00Z"))).toBe(150_000);
    const running = operation({ phase: "Shift", createdAt: "2026-12-15T00:00:00Z" });
    expect(elapsedMs(running, Date.parse("2026-12-15T00:01:00Z"))).toBe(60_000);
  });

  it("formats at most the two largest units", () => {
    expect(durationParts(90_061_000)).toEqual({ days: 1, hours: 1, minutes: 1, seconds: 1 });
    expect(formatDuration(252_000, units)).toBe("4m 12s");
    expect(formatDuration(3_600_000, units)).toBe("1h");
    expect(formatDuration(0, units)).toBe("0s");
    expect(formatDuration(90_061_000, units)).toBe("1d 1h");
  });
});

describe("buildTimeline", () => {
  const records = [
    progress("o0", "Queued", "t0"),
    progress("o1", "Resolve", "t1"),
    progress("o2", "Publish", "t2"),
    progress("o3", "Prepare", "t3"),
  ];

  it("stops on the latest attempt and discards timestamps for abandoned later steps", () => {
    const retried = [...records, progress("o4", "RetryWait", "t4"), progress("o5", "Resolve", "t5")];
    const { steps } = buildTimeline("Failed", retried);
    expect(steps[1]).toEqual({ phase: "Resolve", state: "stopped", at: "t5" });
    expect(steps[4]).toEqual({ phase: "Prepare", state: "pending" });
  });

  it("marks the step in progress and the ones after it as waiting", () => {
    const { steps, aside } = buildTimeline("Prepare", records);
    expect(steps.map((s) => s.state)).toEqual(["done", "done", "skipped", "done", "current", "pending", "pending", "pending"]);
    expect(aside).toBeUndefined();
  });

  it("shows a step the operation passed without a record as not applicable only when records start at the beginning", () => {
    expect(buildTimeline("Prepare", records.slice(1)).steps[2]?.state).toBe("done");
    expect(buildTimeline("Prepare", records).steps[2]?.state).toBe("skipped");
  });

  it("stops at the last step reached when the operation failed", () => {
    const { steps, aside } = buildTimeline("Failed", records);
    expect(steps.map((s) => s.state)).toEqual(["done", "done", "skipped", "done", "stopped", "pending", "pending", "pending"]);
    expect(aside).toBe("Failed");
  });

  it("keeps the stalled step current while retrying and reports the wait as aside", () => {
    const { steps, aside } = buildTimeline("RetryWait", records);
    expect(steps[4]?.state).toBe("current");
    expect(aside).toBe("RetryWait");
  });

  it("completes every step of a succeeded operation, skipping the ones never recorded", () => {
    const all = ["Queued", "Resolve", "Publish", "Prepare", "Verify", "Shift", "Drain"] as const;
    const { steps, aside } = buildTimeline("Succeeded", all.map((p, i) => progress(`o${i}`, p, `t${i}`)));
    expect(steps.filter((s) => s.state === "done")).toHaveLength(7);
    expect(steps.find((s) => s.phase === "Build")?.state).toBe("skipped");
    expect(aside).toBeUndefined();
  });

  it("falls back to the phase alone when no record arrived", () => {
    const { steps } = buildTimeline("Verify", []);
    expect(steps.map((s) => s.state)).toEqual(["done", "done", "done", "done", "done", "current", "pending", "pending"]);
  });
});

describe("traffic and advice", () => {
  it("counts targets by the revision they serve", () => {
    const r = rolloutRelease([
      endpoint("t1", REV_NEW),
      endpoint("t2", REV_OLD),
      endpoint("t3", REV_NEW, { serving: false, ready: false }),
    ]);
    expect(summarizeTraffic(r)).toEqual({ total: 3, ready: 2, servingNew: 1, servingOther: 1 });
  });

  it("points at the CLI path that fits the phase", () => {
    expect(rollbackAdvice(operation({ phase: "Shift" }))).toBe("wait");
    expect(rollbackAdvice(operation({ phase: "Failed" }))).toBe("review");
    expect(rollbackAdvice(operation({ phase: "PartiallyApplied" }))).toBe("review");
    expect(rollbackAdvice(operation({ phase: "Held" }))).toBe("held");
    expect(rollbackAdvice(operation({ phase: "Succeeded", type: "serverAdd" }))).toBe("none");
  });

  it("treats Held and RetryWait as not final", () => {
    expect(isTerminal("Held")).toBe(false);
    expect(isTerminal("RetryWait")).toBe(false);
    expect(isTerminal("PartiallyApplied")).toBe(true);
  });

  it("keeps only the newest entries of a bounded list", () => {
    let list: number[] = [];
    let dropped = 0;
    for (let i = 0; i < 5; i++) {
      const next = pushBounded(list, i, 3);
      list = next.list;
      dropped += next.dropped;
    }
    expect(list).toEqual([2, 3, 4]);
    expect(dropped).toBe(2);
  });
});
