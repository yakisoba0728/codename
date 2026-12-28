// Data loading and pure helpers for SC-14 (approval inbox). An Approval only
// says which plan it is bound to (planRef, planDigest), its phase and its
// expiry; the target, risk, difference and required approvals come from the
// ChangePlan it points at. Both are read-only here: approving and denying are
// CLI actions (human, fresh MFA, D-046).
import type { ApiClient } from "@/api/client";
import { ApiError, isAbortError } from "@/api/errors";
import { collectPages, type Collected } from "@/api/paging";
import type { Approval, ChangePlan } from "@/api/types";
import type { RouteRef } from "@/router/routes";

export type ApprovalPhase = Approval["status"]["phase"];

/**
 * What the screen calls an approval's state. The API has five phases; the
 * plan adds two more: an approval whose plan was superseded by a newer plan,
 * or whose plan can no longer be applied (Outdated), cannot be used whatever
 * its own phase says.
 */
export type ApprovalState = "Pending" | "Approved" | "Denied" | "Superseded" | "Outdated" | "Expired" | "Consumed";

export const STATE_ORDER: readonly ApprovalState[] = ["Pending", "Approved", "Denied", "Superseded", "Outdated", "Expired", "Consumed"];

const DEAD_PLAN_PHASES: ReadonlySet<string> = new Set(["Stale", "Expired", "Denied", "Applied"]);

/** An approval with the plan it is bound to (undefined when the plan could not be read). */
export interface ApprovalEntry {
  approval: Approval;
  plan: ChangePlan | undefined;
}

/**
 * The state to show. Consumed and Denied are final. A superseded plan makes
 * every other approval moot. A plan that is stale, expired, denied, already
 * applied or past its own expiry, or whose digest moved since the request,
 * cannot be applied, so the request is Outdated. Otherwise an approval whose
 * time has passed is Expired, even when the server has not yet recorded the phase.
 */
export function stateOf(approval: Approval, plan: ChangePlan | undefined, now: number): ApprovalState {
  const { phase, expiresAt } = approval.status;
  if (phase === "Consumed") return "Consumed";
  if (phase === "Denied") return "Denied";
  if (plan?.status.phase === "Superseded") return "Superseded";
  if (plan && planOutdated(approval, plan, now)) return "Outdated";
  if (phase === "Expired") return "Expired";
  const at = Date.parse(expiresAt);
  if (!Number.isNaN(at) && at <= now) return "Expired";
  return phase;
}

function planOutdated(approval: Approval, plan: ChangePlan, now: number): boolean {
  if (DEAD_PLAN_PHASES.has(plan.status.phase)) return true;
  const planExpiry = Date.parse(plan.status.expiresAt);
  return (!Number.isNaN(planExpiry) && planExpiry <= now) || !digestMatches(approval, plan);
}

/** States that no longer depend on the clock. */
export function isSettled(state: ApprovalState): boolean {
  return state === "Denied" || state === "Superseded" || state === "Outdated" || state === "Consumed" || state === "Expired";
}

/** The expiry instants (approval and plan) shown on screen; the page re-renders when the next one passes. */
export function expiryInstants(entries: readonly ApprovalEntry[]): string[] {
  return entries.flatMap(({ approval, plan }) => (plan ? [approval.status.expiresAt, plan.status.expiresAt] : [approval.status.expiresAt]));
}

/** Whole seconds until the approval expires (negative after). undefined when the time is unreadable. */
export function secondsToExpiry(approval: Approval, now: number): number | undefined {
  const at = Date.parse(approval.status.expiresAt);
  return Number.isNaN(at) ? undefined : Math.round((at - now) / 1000);
}

// ---------------------------------------------------------------------------
// Filter by state in the URL query (?status=pending)

export type StateFilter = "all" | Lowercase<ApprovalState>;

export const FILTER_ORDER: readonly StateFilter[] = ["all", "pending", "approved", "denied", "superseded", "outdated", "expired", "consumed"];

/** Reads ?status=; anything not understood means all. */
export function parseFilter(query: Readonly<Record<string, string>>): StateFilter {
  return FILTER_ORDER.find((f) => f === query.status) ?? "all";
}

export function filterQuery(filter: StateFilter): Record<string, string> {
  return filter === "all" ? {} : { status: filter };
}

export function matchesFilter(state: ApprovalState, filter: StateFilter): boolean {
  return filter === "all" || state.toLowerCase() === filter;
}

export function countByState(entries: readonly ApprovalEntry[], now: number): Record<ApprovalState, number> {
  const counts: Record<ApprovalState, number> = { Pending: 0, Approved: 0, Denied: 0, Superseded: 0, Outdated: 0, Expired: 0, Consumed: 0 };
  for (const { approval, plan } of entries) counts[stateOf(approval, plan, now)] += 1;
  return counts;
}

/** Pending first (soonest expiry first), then the rest newest first. */
export function sortEntries(entries: readonly ApprovalEntry[], now: number): ApprovalEntry[] {
  const rank = (e: ApprovalEntry) => (stateOf(e.approval, e.plan, now) === "Pending" ? 0 : 1);
  const time = (value: string) => Date.parse(value) || 0;
  return [...entries].sort((a, b) => {
    const byRank = rank(a) - rank(b);
    if (byRank !== 0) return byRank;
    if (rank(a) === 0) return time(a.approval.status.expiresAt) - time(b.approval.status.expiresAt);
    return time(b.approval.metadata.createdAt) - time(a.approval.metadata.createdAt);
  });
}

// ---------------------------------------------------------------------------
// Plan details

export type PlanDifference = ChangePlan["status"]["diff"][number];

/** The plan's target as a link to the screen that shows it, when the plan carries the IDs that screen needs. */
export function subjectLink(plan: ChangePlan): { to: RouteRef; label: "app" | "server" | "cluster" | "operation" } | undefined {
  const { kind, uid } = plan.spec.subjectRef;
  const { org, project, environment } = plan.metadata;
  if (kind === "Application" && org && project && environment) {
    return { to: { name: "app", params: { org, project, env: environment, app: uid } }, label: "app" };
  }
  if (kind === "Server" && org) return { to: { name: "server", params: { org, server: uid } }, label: "server" };
  if (kind === "Cluster" && org) return { to: { name: "cluster", params: { org, cluster: uid } }, label: "cluster" };
  if (kind === "Operation") return { to: { name: "operation", params: { operation: uid } }, label: "operation" };
  return undefined;
}

/** Whether the digest the approval is bound to is still the plan's digest. */
export function digestMatches(approval: Approval, plan: ChangePlan | undefined): boolean {
  return plan === undefined || plan.status.digest === approval.spec.planDigest;
}

/** How many paths the detail page lists before pointing at the plan screen for the rest. */
export const DIFF_PREVIEW = 8;

// ---------------------------------------------------------------------------
// Loading

export const PAGE_SIZE = 50;
export const MAX_PAGES = 4;
const PLAN_CONCURRENCY = 6;

/** Reads a plan; a plan that cannot be read (gone, not visible) is undefined. An abort still ends the load. */
export async function readPlan(client: ApiClient, planId: string, signal: AbortSignal): Promise<ChangePlan | undefined> {
  try {
    return await client.get("/api/v1/change-plans/{planId}", { path: { planId }, signal });
  } catch (error) {
    if (signal.aborted || isAbortError(error)) throw error;
    return undefined;
  }
}

/** listApproval (up to MAX_PAGES pages), then the plan of each approval, a few at a time. */
export async function loadApprovals(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Collected<ApprovalEntry>> {
  const list = await collectPages(
    (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/approvals", {
        path: { orgId },
        query: { pageSize: PAGE_SIZE, pageToken },
        signal,
      }),
    MAX_PAGES,
  );
  const planIds = [...new Set(list.items.map((a) => a.spec.planRef))];
  const plans = new Map<string, ChangePlan | undefined>();
  let next = 0;
  const worker = async () => {
    while (next < planIds.length) {
      const planId = planIds[next++] as string;
      plans.set(planId, await readPlan(client, planId, signal));
    }
  };
  await Promise.all(Array.from({ length: Math.min(PLAN_CONCURRENCY, planIds.length) }, worker));
  return { items: list.items.map((approval) => ({ approval, plan: plans.get(approval.spec.planRef) })), complete: list.complete };
}

export interface ApprovalDetail {
  approval: Approval;
  /** The plan the approval is bound to; undefined when it could not be read. */
  plan: ChangePlan | undefined;
}

export async function loadApproval(client: ApiClient, orgId: string, approvalId: string, signal: AbortSignal): Promise<ApprovalDetail> {
  const approval = await client.get("/api/v1/organizations/{orgId}/approvals/{approvalId}", {
    path: { orgId, approvalId },
    signal,
  });
  if (approval.metadata.uid !== approvalId || approval.metadata.org !== orgId) {
    throw new ApiError("protocol", 200, "Unexpected approval ID or organization");
  }
  const plan = await readPlan(client, approval.spec.planRef, signal);
  if (plan && (plan.metadata.uid !== approval.spec.planRef || plan.metadata.org !== orgId)) {
    throw new ApiError("protocol", 200, "Unexpected approval plan ID or organization");
  }
  return { approval, plan };
}
