// Mock handlers for the v0.3 read-only screens: approvals (SC-14). Register
// routes with the route() function api.ts passes in (same contract as the
// routes in api.ts) and keep this module's demo data here, not in
// fixtures.ts, so screens can be built in parallel.
//
// An Approval only names its plan, so the demo plans an approval needs that
// fixtures.ts does not have (a superseded, a denied and a ready one) are added
// to the world the first time an approval route runs. The existing demo plans
// (fixtures: 901 Applied, 902 AwaitingApproval, 903 Expired, 904 Planned) get
// one approval each where it fits.
import type { Schemas } from "../../../src/api/types";
import { KINDS, hex, ID, SUBJECT, uid, untrusted, type ChangePlan, type World } from "../fixtures";
import type { RouteFn } from "../api";
import { notFound } from "../contract";

type Approval = Schemas["Approval"];

/** Demo approval IDs: kind "f" (other), numbers 0x31 and up. */
export const APPROVAL_ID = {
  wikiPending: uid(KINDS.other, 0x31),
  webSuperseded: uid(KINDS.other, 0x32),
  adminApproved: uid(KINDS.other, 0x33),
  edgeDenied: uid(KINDS.other, 0x34),
  apiConsumed: uid(KINDS.other, 0x35),
  serverRemoveExpired: uid(KINDS.other, 0x36),
  routeLapsed: uid(KINDS.other, 0x37),
} as const;

/** Demo plans added to the world; numbers continue the change-plan IDs of fixtures.ts (0x01–0x04). */
export const EXTRA_PLAN_ID = {
  webSuperseded: uid(KINDS.changePlan, 0x05),
  edgeDenied: uid(KINDS.changePlan, 0x06),
  adminReady: uid(KINDS.changePlan, 0x07),
} as const;

const API_VERSION = "codename.example/v1alpha1" as const;
const STOREFRONT = { org: ID.org.main, project: ID.project.storefront, environment: ID.env.storefrontProd };

function extraPlans(now: number): ChangePlan[] {
  const at = (secondsAgo: number) => new Date(now - secondsAgo * 1000).toISOString();
  const plan = (
    id: string,
    name: string,
    subjectRef: ChangePlan["spec"]["subjectRef"],
    scope: Partial<ChangePlan["metadata"]>,
    createdAgo: number,
    status: Omit<ChangePlan["status"], "observedGeneration" | "conditions" | "digest">,
  ): ChangePlan => ({
    apiVersion: API_VERSION,
    kind: "ChangePlan",
    metadata: { uid: id, name, generation: 1, resourceVersion: "1", createdAt: at(createdAgo), updatedAt: at(Math.min(createdAgo, 300)), ...scope },
    spec: { subjectRef },
    status: { observedGeneration: 1, conditions: [], digest: `sha256:${hex(`plan:${name}`, 64)}`, ...status },
  });
  return [
    plan(EXTRA_PLAN_ID.webSuperseded, "deploy-web-r13", { kind: "Application", uid: ID.app.shopWeb }, STOREFRONT, 50 * 60, {
      phase: "Superseded",
      diff: [
        {
          path: "/spec/services/web/image",
          change: "replace",
          before: untrusted("plan", `registry.hanbit.example/storefront/web@sha256:${hex("web-r12", 64)}`),
          after: untrusted("plan", `registry.hanbit.example/storefront/web@sha256:${hex("web-r13", 64)}`),
        },
      ],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(-30 * 60),
      baseGeneration: 12,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
    }),
    plan(EXTRA_PLAN_ID.edgeDenied, "rotate-edge-certificate", { kind: "Server", uid: ID.server.seoulEdge01 }, { org: ID.org.main }, 3 * 3600, {
      phase: "Denied",
      diff: [
        { path: "/spec/tls/certificate", change: "replace", before: untrusted("plan", "serial 0A:4F"), after: untrusted("plan", "serial 0B:12") },
        { path: "/spec/tls/chain", change: "replace", before: untrusted("plan", "2 certificates"), after: untrusted("plan", "3 certificates") },
      ],
      impact: "instant",
      risk: "sensitive",
      irreversible: false,
      expiresAt: at(-1 * 3600),
      baseGeneration: 3,
      requiredApprovals: [{ kind: "fresh-mfa", count: 1 }],
    }),
    plan(EXTRA_PLAN_ID.adminReady, "restart-admin-r7", { kind: "Application", uid: ID.app.shopAdmin }, STOREFRONT, 25 * 60, {
      phase: "Ready",
      diff: [{ path: "/spec/services/admin/replicas", change: "replace", before: untrusted("plan", "1"), after: untrusted("plan", "2") }],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(-50 * 60),
      baseGeneration: 7,
      requiredApprovals: [{ kind: "person", count: 1 }],
    }),
  ];
}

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

/** Adds the demo plans (once per world) and returns the approvals of the world's time. */
function approvals(world: World): Approval[] {
  const have = new Set(world.changePlans.map((p) => p.metadata.uid));
  for (const plan of extraPlans(world.now)) if (!have.has(plan.metadata.uid)) world.changePlans.push(plan);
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

