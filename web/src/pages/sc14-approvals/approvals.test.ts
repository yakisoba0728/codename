import { describe, expect, it } from "vitest";
import { createClient } from "@/api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json } from "../../../test/fake-fetch";
import {
  countByState,
  digestMatches,
  filterQuery,
  isSettled,
  loadApproval,
  matchesFilter,
  parseFilter,
  reviewStep,
  secondsToExpiry,
  sortEntries,
  stateOf,
  subjectLink,
} from "./approvals";
import { approval, APPROVAL_APP_ID as APP_ID, APPROVAL_ID, APPROVAL_NOW as NOW, APPROVAL_PLAN_ID, changePlan as plan, ORG_ID } from "../../../test/fixtures";

const PAST = "2026-12-15T02:00:00Z";
const FUTURE = "2026-12-15T04:00:00Z";

describe("approval review", () => {
  it("only suggests a decision or apply when both records agree", () => {
    const pending = approval();
    const approved = approval({ phase: "Approved" });
    const ready = plan({ phase: "Ready" });
    expect(reviewStep({ approval: pending, plan: plan() }, NOW)).toBe("decide");
    expect(reviewStep({ approval: pending, plan: undefined }, NOW)).toBe("external");
    expect(reviewStep({ approval: pending, plan: ready }, NOW)).toBe("refresh");
    expect(reviewStep({ approval: approved, plan: plan() }, NOW)).toBe("refresh");
    expect(reviewStep({ approval: approved, plan: undefined }, NOW)).toBe("refresh");
    expect(reviewStep({ approval: approved, plan: ready }, NOW)).toBe("apply");
    expect(reviewStep({ approval: approved, plan: plan({ phase: "Ready", expiresAt: "unknown" }) }, NOW)).toBe("invalid");
    expect(reviewStep({ approval: approved, plan: ready }, Date.parse(ready.status.expiresAt))).toBe("settled");
  });

  it.each(["approval", "organization", "plan", "plan organization", "matching"])("checks %s before offering a command", async (variant) => {
    const request = approval();
    const reviewed = plan();
    if (variant === "approval") request.metadata.uid = APP_ID;
    if (variant === "organization") request.metadata.org = APP_ID;
    if (variant === "plan") reviewed.metadata.uid = APP_ID;
    if (variant === "plan organization") reviewed.metadata.org = APP_ID;
    const fake = fakeFetch({
      [`GET /api/v1/organizations/${ORG_ID}/approvals/${APPROVAL_ID}`]: json(request),
      [`GET /api/v1/change-plans/${APPROVAL_PLAN_ID}`]: json(reviewed),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    const detail = loadApproval(client, ORG_ID, APPROVAL_ID, new AbortController().signal);
    if (variant === "matching") await expect(detail).resolves.toEqual({ approval: request, plan: reviewed });
    else await expect(detail).rejects.toMatchObject({ kind: "protocol" });
    expect(fake.calls.map((call) => call.method)).toEqual(variant === "approval" || variant === "organization" ? ["GET"] : ["GET", "GET"]);
  });
});

describe("stateOf", () => {
  it("shows the API phase while the approval is live", () => {
    expect(stateOf(approval({ expiresAt: FUTURE }), plan(), NOW)).toBe("Pending");
    expect(stateOf(approval({ phase: "Approved", expiresAt: FUTURE }), plan({ phase: "Ready" }), NOW)).toBe("Approved");
  });

  it("keeps Consumed and Denied final, whatever the plan or the clock says", () => {
    expect(stateOf(approval({ phase: "Consumed", expiresAt: PAST }), plan({ phase: "Superseded" }), NOW)).toBe("Consumed");
    expect(stateOf(approval({ phase: "Denied", expiresAt: PAST }), plan({ phase: "Superseded" }), NOW)).toBe("Denied");
  });

  it("marks an approval of a superseded plan as Superseded, pending or approved", () => {
    expect(stateOf(approval({ expiresAt: FUTURE }), plan({ phase: "Superseded" }), NOW)).toBe("Superseded");
    expect(stateOf(approval({ phase: "Approved", expiresAt: FUTURE }), plan({ phase: "Superseded" }), NOW)).toBe("Superseded");
  });

  it("is Expired when the phase says so or the time has passed", () => {
    expect(stateOf(approval({ phase: "Expired", expiresAt: FUTURE }), plan(), NOW)).toBe("Expired");
    expect(stateOf(approval({ phase: "Pending", expiresAt: PAST }), plan(), NOW)).toBe("Expired");
    expect(stateOf(approval({ phase: "Approved", expiresAt: PAST }), plan(), NOW)).toBe("Expired");
  });

  it.each(["Stale", "Expired", "Denied", "Applied"] as const)("marks a pending or approved request of a %s plan as Outdated", (phase) => {
    expect(stateOf(approval({ expiresAt: FUTURE }), plan({ phase }), NOW)).toBe("Outdated");
    expect(stateOf(approval({ phase: "Approved", expiresAt: FUTURE }), plan({ phase }), NOW)).toBe("Outdated");
  });

  it("is Outdated when the plan's own expiry has passed or its digest moved", () => {
    expect(stateOf(approval({ expiresAt: FUTURE }), plan({ expiresAt: PAST }), NOW)).toBe("Outdated");
    expect(stateOf(approval({ phase: "Approved", expiresAt: FUTURE }), plan({ digest: `sha256:${"cd".repeat(32)}` }), NOW)).toBe("Outdated");
    expect(stateOf(approval({ expiresAt: FUTURE }), plan({ expiresAt: FUTURE }), NOW)).toBe("Pending");
  });

  it("keeps Superseded and the final states ahead of Outdated", () => {
    expect(stateOf(approval({ expiresAt: FUTURE }), plan({ phase: "Superseded", expiresAt: PAST }), NOW)).toBe("Superseded");
    expect(stateOf(approval({ phase: "Consumed", expiresAt: FUTURE }), plan({ phase: "Applied" }), NOW)).toBe("Consumed");
    expect(stateOf(approval({ phase: "Denied", expiresAt: FUTURE }), plan({ phase: "Stale" }), NOW)).toBe("Denied");
  });

  it("works without the plan", () => {
    expect(stateOf(approval({ expiresAt: FUTURE }), undefined, NOW)).toBe("Pending");
  });

  it("knows which states no longer act", () => {
    expect(["Denied", "Superseded", "Outdated", "Consumed", "Expired"].every((s) => isSettled(s as never))).toBe(true);
    expect(isSettled("Pending")).toBe(false);
    expect(isSettled("Approved")).toBe(false);
  });
});

describe("expiry", () => {
  it("uses the earlier plan deadline to prioritize pending requests", () => {
    const first = { approval: approval({ expiresAt: FUTURE }), plan: plan({ expiresAt: "2026-12-15T03:01:00Z" }) };
    const later = { approval: approval({ expiresAt: "2026-12-15T03:05:00Z" }), plan: plan({ expiresAt: FUTURE }) };
    expect(sortEntries([later, first], NOW)[0]).toBe(first);
    expect(secondsToExpiry(first.approval, Date.parse(FUTURE) - 1)).toBe(1);
  });

  it("counts seconds to the expiry, negative afterwards", () => {
    expect(secondsToExpiry(approval({ expiresAt: "2026-12-15T03:10:00Z" }), NOW)).toBe(600);
    expect(secondsToExpiry(approval({ expiresAt: "2026-12-15T02:59:00Z" }), NOW)).toBe(-60);
    expect(secondsToExpiry(approval({ expiresAt: "not a time" }), NOW)).toBeUndefined();
  });
});

describe("filters", () => {
  it("reads the state from the query and ignores anything else", () => {
    expect(parseFilter({ status: "pending" })).toBe("pending");
    expect(parseFilter({ status: "superseded" })).toBe("superseded");
    expect(parseFilter({ status: "outdated" })).toBe("outdated");
    expect(parseFilter({ status: "bogus" })).toBe("all");
    expect(parseFilter({})).toBe("all");
    expect(filterQuery("all")).toEqual({});
    expect(filterQuery("denied")).toEqual({ status: "denied" });
    expect(matchesFilter("Pending", "pending")).toBe(true);
    expect(matchesFilter("Pending", "approved")).toBe(false);
    expect(matchesFilter("Consumed", "all")).toBe(true);
  });

  it("counts by state and sorts pending first, soonest expiry first, then newest", () => {
    const entries = [
      { approval: approval({ phase: "Denied" }, { id: "d" }), plan: plan() },
      { approval: approval({ expiresAt: "2026-12-15T05:00:00Z" }, { id: "late" }), plan: plan() },
      { approval: approval({ expiresAt: "2026-12-15T03:30:00Z" }, { id: "soon" }), plan: plan() },
      { approval: approval({ phase: "Consumed" }, { id: "c" }), plan: plan({ phase: "Applied" }) },
    ];
    expect(sortEntries(entries, NOW).map((e) => e.approval.metadata.uid)).toEqual(["soon", "late", "d", "c"]);
    expect(countByState(entries, NOW)).toMatchObject({ Pending: 2, Denied: 1, Consumed: 1, Approved: 0 });
  });
});

describe("plan helpers", () => {
  it("links the target to its screen when the plan has the IDs", () => {
    const link = subjectLink(plan());
    expect(link?.label).toBe("app");
    expect(link?.to).toMatchObject({ name: "app", params: { app: APP_ID } });
    expect(subjectLink(plan())?.to.name).toBe("app");
    const server = { ...plan(), spec: { subjectRef: { kind: "Server" as const, uid: "s1" } } };
    expect(subjectLink(server)?.label).toBe("server");
    const route = { ...plan(), spec: { subjectRef: { kind: "Route" as const, uid: "r1" } } };
    expect(subjectLink(route)).toBeUndefined();
    const noScope = plan();
    delete noScope.metadata.project;
    expect(subjectLink(noScope)).toBeUndefined();
  });

  it("notices a plan whose digest moved", () => {
    expect(digestMatches(approval(), plan())).toBe(true);
    expect(digestMatches(approval(), plan({ digest: `sha256:${"cd".repeat(32)}` }))).toBe(false);
    expect(digestMatches(approval(), undefined)).toBe(true);
  });
});
