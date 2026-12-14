// Mock handlers for the v0.3 read-only screens: approvals (SC-14). Register
// routes with the route() function api.ts passes in (same contract as the
// routes in api.ts) and keep this module's demo data here, not in
// fixtures.ts, so screens can be built in parallel.
//
// An Approval only names its plan. The plans live in fixtures.ts (901 Applied,
// 902 AwaitingApproval, 903 Expired, 904 Planned, and 905 Superseded, 906
// Denied, 907 Ready for the approvals), so they survive the world rebuilding.
import type { Schemas } from "../../../src/api/types";
import { KINDS, ID, SUBJECT, uid, type World } from "../fixtures";
import type { RouteFn } from "../api";
import { notFound } from "../contract";

type Approval = Schemas["Approval"];

/** Demo approval IDs: kind "f" (other), numbers 0x71 and up (0x30s are the tunnels). */
export const APPROVAL_ID = {
  wikiPending: uid(KINDS.other, 0x71),
  webSuperseded: uid(KINDS.other, 0x72),
  adminApproved: uid(KINDS.other, 0x73),
  edgeDenied: uid(KINDS.other, 0x74),
  apiConsumed: uid(KINDS.other, 0x75),
  serverRemoveExpired: uid(KINDS.other, 0x76),
  routeLapsed: uid(KINDS.other, 0x77),
} as const;

/** The demo plans only the approvals use (fixtures.ts: 905 Superseded, 906 Denied, 907 Ready). */
export const EXTRA_PLAN_ID = {
  webSuperseded: ID.plan.webSuperseded,
  edgeDenied: ID.plan.edgeDenied,
  adminReady: ID.plan.adminReady,
} as const;

const API_VERSION = "codename.example/v1alpha1" as const;

interface ApprovalSeed {
  id: string;
  planRef: string;
  phase: Approval["status"]["phase"];
  /** Seconds ago the request was made. */
  createdAgo: number;
  /** Seconds from now the approval expires (negative: it has). */
  expiresIn: number;
  /** Seconds ago it was decided. */
  decidedAgo?: number;
  conditions?: Approval["status"]["conditions"];
}

const SEEDS: readonly ApprovalSeed[] = [
  { id: APPROVAL_ID.wikiPending, planRef: ID.plan.wikiFirstDeploy, phase: "Pending", createdAgo: 40 * 60, expiresIn: 20 * 60 },
  { id: APPROVAL_ID.webSuperseded, planRef: EXTRA_PLAN_ID.webSuperseded, phase: "Pending", createdAgo: 50 * 60, expiresIn: 30 * 60 },
  { id: APPROVAL_ID.adminApproved, planRef: EXTRA_PLAN_ID.adminReady, phase: "Approved", createdAgo: 25 * 60, expiresIn: 50 * 60, decidedAgo: 10 * 60 },
  { id: APPROVAL_ID.edgeDenied, planRef: EXTRA_PLAN_ID.edgeDenied, phase: "Denied", createdAgo: 3 * 3600, expiresIn: -1 * 3600, decidedAgo: 2 * 3600 },
  { id: APPROVAL_ID.apiConsumed, planRef: ID.plan.apiDeploy, phase: "Consumed", createdAgo: 20 * 60, expiresIn: 40 * 60, decidedAgo: 7 * 60 },
  { id: APPROVAL_ID.serverRemoveExpired, planRef: ID.plan.serverRemove, phase: "Expired", createdAgo: 5 * 3600, expiresIn: -4 * 3600 },
  // Still "Pending" in the record, but its time has passed: the screen shows it as Expired.
  { id: APPROVAL_ID.routeLapsed, planRef: ID.plan.routeSet, phase: "Pending", createdAgo: 15 * 60, expiresIn: -5 * 60 },
];

/** The approvals of the world's time. */
function approvals(world: World): Approval[] {
  const at = (secondsAgo: number) => new Date(world.now - secondsAgo * 1000).toISOString();
  return SEEDS.map((seed) => {
    const plan = world.changePlans.find((p) => p.metadata.uid === seed.planRef);
    if (!plan) throw new Error(`approval mock: plan ${seed.planRef} is missing`);
    return {
      apiVersion: API_VERSION,
      kind: "Approval",
      metadata: {
        uid: seed.id,
        name: `approval-${plan.metadata.name}`,
        generation: seed.decidedAgo === undefined ? 1 : 2,
        resourceVersion: seed.decidedAgo === undefined ? "11" : "21",
        createdAt: at(seed.createdAgo),
        updatedAt: at(seed.decidedAgo ?? seed.createdAgo),
        org: ID.org.main,
        ...(plan.metadata.project ? { project: plan.metadata.project } : {}),
        ...(plan.metadata.environment ? { environment: plan.metadata.environment } : {}),
      },
      spec: { planRef: seed.planRef, planDigest: plan.status.digest },
      status: {
        phase: seed.phase,
        observedGeneration: seed.decidedAgo === undefined ? 1 : 2,
        conditions: seed.conditions ?? [],
        expiresAt: at(-seed.expiresIn),
        ...(seed.decidedAgo === undefined ? {} : { decidedAt: at(seed.decidedAgo), actorRef: SUBJECT }),
      },
    };
  });
}

/** The demo approvals belong to the main organization; other organizations have none. */
function inOrg(world: World, orgId: string): Approval[] {
  if (!world.orgs.some((o) => o.metadata.uid === orgId)) throw notFound("조직");
  return orgId === ID.org.main ? approvals(world) : [];
}

export function register(route: RouteFn): void {
  route("get", "/api/v1/organizations/{orgId}/approvals", "listApproval", (ctx) => ctx.page(inOrg(ctx.world, ctx.path.orgId)));
  route("get", "/api/v1/organizations/{orgId}/approvals/{approvalId}", "getApproval", (ctx) => {
    const found = inOrg(ctx.world, ctx.path.orgId).find((a) => a.metadata.uid === ctx.path.approvalId);
    if (!found) throw notFound("승인 요청");
    return found;
  });
}

