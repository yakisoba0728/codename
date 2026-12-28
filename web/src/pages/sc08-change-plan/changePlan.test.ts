import { describe, expect, it } from "vitest";
import { ORG_ID } from "../../../test/fixtures";
import {
  collapseText,
  countDifferences,
  expiryOf,
  filterDifferences,
  groupDifferences,
  nextAction,
  pointerSegments,
  roughDuration,
  targetOf,
  type PlanDifference,
} from "./changePlan";

const block = (text: string) => ({ untrusted: true as const, source: "plan", text, truncated: false });
const PLAN = "00000000-0000-4000-8000-000000000902";

describe("SC-08 pointers and grouping", () => {
  it("decodes JSON pointer segments", () => {
    expect(pointerSegments("/routes/a~1b/c~0d")).toEqual(["routes", "a/b", "c~d"]);
    expect(pointerSegments("")).toEqual([]);
  });

  it("targets the service under /spec and the first two segments elsewhere", () => {
    expect(targetOf("/spec/services/api/image")).toBe("/spec/services/api");
    expect(targetOf("/spec/services/api/env/FEATURE")).toBe("/spec/services/api");
    expect(targetOf("/spec/host")).toBe("/spec/host");
    expect(targetOf("/servers/busan-app-03")).toBe("/servers/busan-app-03");
    expect(targetOf("/routes/a.example/dns")).toBe("/routes/a.example");
    expect(targetOf("/routes/a~1b/dns")).toBe("/routes/a~1b");
  });

  it("groups differences by target in plan order and counts them by kind", () => {
    const diff: PlanDifference[] = [
      { path: "/spec/services/api/image", change: "replace", before: block("a"), after: block("b") },
      { path: "/routes/x", change: "add", after: block("c") },
      { path: "/spec/services/api/env/K", change: "add", after: block("d") },
      { path: "/servers/s1", change: "remove", before: block("e") },
    ];
    const groups = groupDifferences(diff);
    expect(groups.map((g) => [g.target, g.items.length])).toEqual([
      ["/spec/services/api", 2],
      ["/routes/x", 1],
      ["/servers/s1", 1],
    ]);
    expect(countDifferences(diff)).toEqual({ add: 2, replace: 1, remove: 1, total: 4 });
    expect(groupDifferences([])).toEqual([]);
  });
});

describe("SC-08 filtering", () => {
  const diff: PlanDifference[] = [
    { path: "/routes/a~1b", change: "remove", before: block("service") },
    { path: "/routes/admin", change: "replace", before: { ...block("old"), truncated: true }, after: block("new") },
    { path: "/spec/services/Api", change: "add", after: block("value") },
  ];

  it("combines operation and path without looking inside values", () => {
    expect(filterDifferences(diff, "all", "  service  ")).toEqual([diff[2]]);
    expect(filterDifferences(diff, "remove", "routes/a/b")).toEqual([diff[0]]);
    expect(filterDifferences(diff, "remove", "a~1b")).toEqual([diff[0]]);
    expect(filterDifferences(diff, "add", "API")).toEqual([diff[2]]);
    expect(filterDifferences(diff, "truncated", "routes")).toEqual([diff[1]]);
    expect(filterDifferences(diff, "add", "routes")).toEqual([]);
    expect(filterDifferences(diff, "all", "")).toBe(diff);
  });
});

describe("SC-08 collapsing long values", () => {
  it("keeps Unicode characters intact when a preview ends inside one", () => {
    expect(collapseText("a🌱b", 6, 2).preview).toBe("a");
    expect(collapseText("a🌱b", 6, 3).preview).toBe("a🌱");
  });
  it("keeps short values whole", () => {
    expect(collapseText("one\ntwo")).toEqual({ preview: "one\ntwo", collapsible: false, lines: 2 });
  });

  it("collapses by lines and by characters", () => {
    const manyLines = Array.from({ length: 10 }, (_, i) => `l${i}`).join("\n");
    const byLines = collapseText(manyLines);
    expect(byLines).toMatchObject({ collapsible: true, lines: 10, preview: "l0\nl1\nl2\nl3\nl4\nl5" });
    const byChars = collapseText("x".repeat(1000));
    expect(byChars.collapsible).toBe(true);
    expect(byChars.preview).toHaveLength(320);
  });
});

describe("SC-08 expiry and next step", () => {
  const now = Date.parse("2026-12-14T12:00:00Z");

  it("uses the actual deadline and distinguishes an unreadable deadline", () => {
    expect(expiryOf("Planned", new Date(now + 1).toISOString(), now)).toEqual({ state: "active", seconds: 1 });
    expect(expiryOf("Planned", new Date(now).toISOString(), now).state).toBe("expired");
    expect(expiryOf("Planned", "invalid", now).state).toBe("unknown");
    expect(expiryOf("Expired", new Date(now + 90000).toISOString(), now).seconds).toBe(0);
  });

  it("counts down an active plan and counts up an expired one", () => {
    expect(expiryOf("AwaitingApproval", "2026-12-14T12:20:00Z", now)).toEqual({ state: "active", seconds: 1200 });
    expect(expiryOf("Planned", "2026-12-14T11:00:00Z", now)).toEqual({ state: "expired", seconds: 3600 });
    expect(expiryOf("Expired", "2026-12-15T11:00:00Z", now).state).toBe("expired");
  });

  it("ignores the clock once a plan is applied, denied or superseded", () => {
    for (const phase of ["Applied", "Denied", "Superseded"] as const) {
      expect(expiryOf(phase, "2026-12-14T11:00:00Z", now).state).toBe("moot");
    }
  });

  it("rounds durations to the largest whole unit", () => {
    expect(roughDuration(5)).toEqual({ unit: "minute", count: 1 });
    expect(roughDuration(20 * 60)).toEqual({ unit: "minute", count: 20 });
    expect(roughDuration(5 * 3600)).toEqual({ unit: "hour", count: 5 });
    expect(roughDuration(3 * 86400 + 5)).toEqual({ unit: "day", count: 3 });
  });

  it("chooses the CLI step from the phase", () => {
    const digest = `sha256:${"ab".repeat(32)}`;
    expect(nextAction("AwaitingApproval", PLAN, false, { digest, org: ORG_ID })).toEqual({
      kind: "approve",
      approvalCommand: `codename approval list --org-id ${ORG_ID}`,
      reviewCommand: `codename plan show ${PLAN} -o json`,
    });
    expect(nextAction("Planned", PLAN, false, { digest })).toEqual({
      kind: "apply",
      command: `codename plan apply ${PLAN} --plan-digest ${digest}`,
    });
    // Without a well-formed digest the operator fills it in.
    expect(nextAction("Planned", PLAN, false, { digest: "x' ; y" })).toEqual({
      kind: "apply",
      command: `codename plan apply ${PLAN} --plan-digest <digest>`,
    });
    expect(nextAction("Ready", PLAN, false).kind).toBe("apply");
    expect(nextAction("Applied", PLAN, false).kind).toBe("applied");
    expect(nextAction("Planned", PLAN, true).kind).toBe("replan");
    expect(nextAction("Expired", PLAN, true).kind).toBe("replan");
    expect(nextAction("Stale", PLAN, false).kind).toBe("replan");
  });

  it("never puts a non-UUID plan ID into a command", () => {
    expect(nextAction("Planned", "x; rm -rf /", false)).toEqual({ kind: "apply", command: undefined });
  });
});
