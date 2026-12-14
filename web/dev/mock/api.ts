// The development mock of the Codename REST API: answers /api/v1/* from the
// demo world in fixtures.ts, following api/openapi/openapi.yaml for paths,
// query parameters, pagination, response bodies, problem details and NDJSON
// streams. Runtime-agnostic: plugin.ts adapts it to the Vite dev server, and
// api.test.ts calls it directly.
//
// Adding an endpoint: add one route() below with the OpenAPI path string and
// operationId (tsc checks that they belong together) and return the
// operation's 200 body type. Put new objects in fixtures.ts.
import type { Problem, Schemas, StreamRecord } from "../../src/api/types";
import {
  badRequest,
  MockProblem,
  NdjsonReply,
  NO_CONTENT,
  notFound,
  type Method,
  type Op,
  type OperationIdOf,
  type PathParams,
  type PathsFor,
  type QueryName,
  type Reply,
} from "./contract";
import { buildWorld, hex, SUBJECT, untrusted, type Operation, type World } from "./fixtures";
import { applyScenario, DEFAULT_SCENARIO, names, SCENARIO_HELP, type Scenario } from "./scenario";
import { register as registerApprovals } from "./v03/approvals";
import { register as registerBackups } from "./v03/backups";
import { register as registerDomains } from "./v03/domains";
import { register as registerSecurity } from "./v03/security";
import { register as registerSettings } from "./v03/settings";

type S = Schemas;

export interface MockRequest {
  method: string;
  /** Path and query, e.g. "/api/v1/organizations?pageSize=10". */
  url: string;
  headers: Record<string, string | undefined>;
  /** Raw request body (JSON text) or undefined. */
  body?: string | undefined;
  /** Aborted when the client goes away; ends NDJSON streams. */
  signal?: AbortSignal;
}

export interface MockResponse {
  status: number;
  headers: Record<string, string>;
  /** null for 204, a string for JSON, lines for NDJSON. */
  body: string | AsyncIterable<string> | null;
}

export interface MockApiOptions {
  scenario?: Scenario;
  /** Clock and timer, injected by tests. */
  now?: () => number;
  sleep?: (ms: number, signal: AbortSignal) => Promise<void>;
}

export interface MockApi {
  handle(request: MockRequest): Promise<MockResponse>;
  scenario(): Scenario;
}

/** Prefix of every session token the mock issues. */
export const SESSION_PREFIX = "mock-session-";
const CHALLENGE_PREFIX = "mock-challenge-";

// ---------------------------------------------------------------------------
// Request context

interface Ctx<O> {
  operationId: string;
  path: PathParams<O>;
  query(name: QueryName<O>): string | undefined;
  queryAll(name: QueryName<O>): string[];
  body: unknown;
  accept: string;
  world: World;
  scenario: Scenario;
  now: () => number;
  sleep: (ms: number) => Promise<void>;
  signal: AbortSignal;
  token: string | undefined;
  /** One page of a list, bound to this operation, path and filters. */
  page<T>(items: readonly T[]): { items: T[]; nextPageToken?: string };
}

interface RouteDef {
  method: "GET" | "POST";
  template: string;
  operationId: string;
  pattern: RegExp;
  params: string[];
  anonymous: boolean;
  handler: (ctx: Ctx<unknown>) => unknown;
}

const ROUTES: RouteDef[] = [];

/** The route() registrar, for the per-screen handler modules in ./v03. */
export type RouteFn = typeof route;

/**
 * Registers a handler for an OpenAPI path and method. `operationId` must be
 * that operation's id and the handler must return its 200 body (or a stream
 * or 204 marker), or tsc fails.
 */
function route<M extends Method, P extends PathsFor<M>>(
  method: M,
  path: P,
  operationId: OperationIdOf<Op<P, M>>,
  handler: (ctx: Ctx<Op<P, M>>) => Reply<Op<P, M>> | Promise<Reply<Op<P, M>>>,
  options: { anonymous?: boolean } = {},
): void {
  const params: string[] = [];
  const source = String(path)
    .replace(/[.*+?^$()|[\]\\]/g, "\\$&")
    .replace(/\{([^}]+)\}/g, (_m, name: string) => {
      params.push(name);
      return "([^/]+)";
    });
  ROUTES.push({
    method: method.toUpperCase() as "GET" | "POST",
    template: path,
    operationId,
    pattern: new RegExp(`^${source}$`),
    params,
    anonymous: options.anonymous ?? false,
    handler: handler as unknown as (ctx: Ctx<unknown>) => unknown,
  });
}

// ---------------------------------------------------------------------------
// Lookups. A missing parent hides the child (404 E-RES-001), as the server does.

function find<T extends { metadata: { uid: string } }>(items: readonly T[], id: string, what: string, where: (item: T) => boolean = () => true): T {
  const item = items.find((i) => i.metadata.uid === id && where(i));
  if (!item) throw notFound(what);
  return item;
}
const org = (w: World, orgId: string) => find(w.orgs, orgId, "조직");
function project(w: World, orgId: string, projectId: string) {
  org(w, orgId);
  return find(w.projects, projectId, "프로젝트", (p) => p.metadata.org === orgId);
}
function environment(w: World, orgId: string, projectId: string, envId: string) {
  project(w, orgId, projectId);
  return find(w.environments, envId, "환경", (e) => e.metadata.project === projectId);
}
function inEnv(orgId: string, projectId: string, envId: string) {
  return (item: { metadata: { org: string; project: string; environment: string } }) =>
    item.metadata.org === orgId && item.metadata.project === projectId && item.metadata.environment === envId;
}
function application(w: World, p: { orgId: string; projectId: string; environmentId: string; appId: string }) {
  environment(w, p.orgId, p.projectId, p.environmentId);
  return find(w.applications, p.appId, "앱", inEnv(p.orgId, p.projectId, p.environmentId));
}
const byName = <T extends { metadata: { name: string } }>(a: T, b: T) => a.metadata.name.localeCompare(b.metadata.name);
// listRelease and listRevision promise newest first: createdAt descending, ties by uid descending.
const newestFirst = <T extends { metadata: { createdAt: string; uid: string } }>(a: T, b: T) =>
  b.metadata.createdAt.localeCompare(a.metadata.createdAt) || b.metadata.uid.localeCompare(a.metadata.uid);

function oneOf<T extends string>(name: string, value: string | undefined, allowed: readonly T[]): T | undefined {
  if (value === undefined) return undefined;
  if (!allowed.includes(value as T)) throw badRequest(`${name}: ${allowed.join(", ")} 중 하나여야 합니다.`);
  return value as T;
}
function timestamp(name: string, value: string | undefined): number | undefined {
  if (value === undefined) return undefined;
  const ms = Date.parse(value);
  if (!/^\d{4}-\d\d-\d\dT/.test(value) || Number.isNaN(ms)) throw badRequest(`${name}: RFC 3339 시각이 아닙니다.`);
  return ms;
}
function integer(name: string, value: string | undefined, min: number, max: number, fallback: number): number {
  if (value === undefined) return fallback;
  const n = Number(value);
  if (!/^\d+$/.test(value) || n < min || n > max) throw badRequest(`${name}: ${min}~${max} 사이의 정수여야 합니다.`);
  return n;
}
function boolean(name: string, value: string | undefined): boolean {
  if (value === undefined) return false;
  if (value !== "true" && value !== "false") throw badRequest(`${name}: true 또는 false여야 합니다.`);
  return value === "true";
}
const CURSOR = /^[A-Za-z0-9_-]{1,1024}$/;

// ---------------------------------------------------------------------------
// Session and access

route("post", "/api/v1/auth/login", "startLogin", (ctx) => {
  const body = (ctx.body ?? {}) as Partial<S["LoginInput"]>;
  if (typeof body.account !== "string" || body.account.trim() === "" || typeof body.password !== "string") {
    throw badRequest("account와 password가 필요합니다.");
  }
  // Any account works; the password "wrong" shows the sign-in error.
  if (body.password === "wrong") throw new MockProblem("E-AUTH-001", "계정 또는 비밀번호가 맞지 않습니다. (목: 비밀번호 wrong)");
  return {
    publicExposure: ctx.scenario.exposure === "public",
    challengeToken: `${CHALLENGE_PREFIX}${hex(`${ctx.now()}`, 12)}`,
    expiresAt: new Date(ctx.now() + 5 * 60_000).toISOString(),
  };
}, { anonymous: true });

route("post", "/api/v1/auth/login/verify", "finishLogin", (ctx) => {
  const body = (ctx.body ?? {}) as { challengeToken?: unknown; totp?: unknown; recoveryCode?: unknown; sessionTransport?: unknown };
  // The development server uses the bearer transport only. The control plane
  // sets the cookie only on a same-origin request from its management origin,
  // which the mock is not, and refuses the cookie transport elsewhere with
  // E-AUTH-002 (ruling web-ui-v02 R-1).
  if (body.sessionTransport === "cookie") {
    throw new MockProblem("E-AUTH-002", "목 API는 개발 Bearer 세션만 발급합니다. 쿠키 세션은 관리 출처의 CP에서만 받습니다.");
  }
  if (body.sessionTransport !== undefined && body.sessionTransport !== "bearer") throw badRequest("sessionTransport는 cookie 또는 bearer입니다.");
  if (typeof body.challengeToken !== "string" || !body.challengeToken.startsWith(CHALLENGE_PREFIX)) {
    throw new MockProblem("E-AUTH-001", "로그인 도전이 없거나 만료되었습니다.");
  }
  if (typeof body.totp !== "string" && typeof body.recoveryCode !== "string") throw badRequest("totp 또는 recoveryCode가 필요합니다.");
  // Any code works; TOTP 000000 shows the MFA error.
  if (body.totp === "000000") throw new MockProblem("E-AUTH-001", "인증 코드가 맞지 않습니다. (목: 000000)");
  return {
    publicExposure: ctx.scenario.exposure === "public",
    session: sessionStatus(ctx.now()),
    sessionToken: `${SESSION_PREFIX}${hex(`${ctx.now()}:${Math.random()}`, 24)}`,
  };
}, { anonymous: true });

route("post", "/api/v1/auth/logout", "logout", (ctx) => {
  if (ctx.token) REVOKED.add(ctx.token);
  return NO_CONTENT;
});

route("get", "/api/v1/auth/session", "getSession", (ctx) => sessionStatus(ctx.now()));

route("get", "/api/v1/access", "getAccess", (ctx) => accessStatus(ctx.scenario));

const REVOKED = new Set<string>();

function sessionStatus(now: number): S["SessionStatus"] {
  // Sessions last 12 hours; the mock reports a fixed window from now.
  return { subjectRef: SUBJECT, expiresAt: new Date(now + 12 * 3600_000).toISOString(), mfaVerified: true };
}

export function accessStatus(scenario: Scenario): S["AccessStatus"] {
  const exposed = scenario.exposure === "public";
  const access: S["AccessStatus"] = {
    accessProfile: exposed ? "public" : "tailscale",
    publicExposure: exposed,
    listenAddresses: exposed ? ["0.0.0.0", "::"] : ["100.64.0.1"],
    listenPorts: [443],
    managementTlsTermination: exposed ? "edge" : "tailscale",
    adminMfaConfigured: true,
    loginRateLimitEnabled: true,
    isolationProfile: scenario.alerts.includes("evaluation") ? "evaluation" : "standard",
    managementOrigin: exposed ? "https://manage.hanbit.example" : "https://codename.tail1234.ts.net",
    openTailnetAccepted: false,
    tailnetJoinAvailable: true,
    drEvidenceConfigured: true,
  };
  const has = (alert: Scenario["alerts"][number]) => scenario.alerts.includes(alert);
  return {
    ...access,
    ...(has("write-lock") ? { writeLockReason: "upgrade-in-progress" as const } : {}),
    ...(has("recovery")
      ? { writeLockReason: "restore" as const, restoreLocked: true, recovery: { cause: "restore" as const, stage: "awaiting-nodes" as const, emergency: false } }
      : {}),
    ...(has("upgrade") ? { availableVersion: "0.2.1", minSafeVersion: "0.2.0" } : {}),
  };
}

// ---------------------------------------------------------------------------
// Organizations, projects, environments

route("get", "/api/v1/organizations", "listOrg", (ctx) => ctx.page([...ctx.world.orgs].sort(byName)));
route("get", "/api/v1/organizations/{orgId}", "getOrg", (ctx) => org(ctx.world, ctx.path.orgId));

route("get", "/api/v1/organizations/{orgId}/projects", "listProject", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return ctx.page(ctx.world.projects.filter((p) => p.metadata.org === ctx.path.orgId).sort(byName));
});
route("get", "/api/v1/organizations/{orgId}/projects/{projectId}", "getProject", (ctx) => project(ctx.world, ctx.path.orgId, ctx.path.projectId));

route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments", "listEnv", (ctx) => {
  project(ctx.world, ctx.path.orgId, ctx.path.projectId);
  // production first, then by name: the order the screens show.
  const rank = (name: string) => (name === "production" ? 0 : 1);
  return ctx.page(
    ctx.world.environments
      .filter((e) => e.metadata.project === ctx.path.projectId)
      .sort((a, b) => rank(a.metadata.name) - rank(b.metadata.name) || byName(a, b)),
  );
});
route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}", "getEnv", (ctx) =>
  environment(ctx.world, ctx.path.orgId, ctx.path.projectId, ctx.path.environmentId),
);

// ---------------------------------------------------------------------------
// Inventory: servers, clusters, targets, placement groups, assignments

route("get", "/api/v1/organizations/{orgId}/servers", "listServer", (ctx) => {
  const w = ctx.world;
  org(w, ctx.path.orgId);
  const role = oneOf("role", ctx.query("role"), ["workload", "edge", "builder", "cluster-connector"] as const);
  const runtime = oneOf("runtime", ctx.query("runtime"), ["docker", "kubernetes"] as const);
  const groupRef = ctx.query("groupRef");
  const group = groupRef === undefined ? undefined : find(w.groups, groupRef, "배치 그룹", (g) => g.metadata.org === ctx.path.orgId);
  return ctx.page(
    w.servers
      .filter((s) => s.metadata.org === ctx.path.orgId)
      .filter((s) => role === undefined || s.spec.roles.includes(role))
      .filter((s) => runtime === undefined || w.targets.some((t) => t.spec.serverRef === s.metadata.uid && t.spec.runtime === runtime))
      .filter((s) => group === undefined || group.spec.targetRefs.some((t) => t.uid === s.metadata.uid) || group.spec.edgeServerRef === s.metadata.uid)
      .sort(byName),
  );
});
route("get", "/api/v1/organizations/{orgId}/servers/{serverId}", "getServer", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return find(ctx.world.servers, ctx.path.serverId, "서버", (s) => s.metadata.org === ctx.path.orgId);
});

route("get", "/api/v1/organizations/{orgId}/clusters", "listCluster", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return ctx.page(ctx.world.clusters.filter((c) => c.metadata.org === ctx.path.orgId).sort(byName));
});
route("get", "/api/v1/organizations/{orgId}/clusters/{clusterId}", "getCluster", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return find(ctx.world.clusters, ctx.path.clusterId, "클러스터", (c) => c.metadata.org === ctx.path.orgId);
});

route("get", "/api/v1/organizations/{orgId}/targets", "listTarget", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  const runtime = oneOf("runtime", ctx.query("runtime"), ["docker", "kubernetes"] as const);
  return ctx.page(
    ctx.world.targets.filter((t) => t.metadata.org === ctx.path.orgId && (runtime === undefined || t.spec.runtime === runtime)).sort(byName),
  );
});
route("get", "/api/v1/organizations/{orgId}/targets/{targetId}", "getTarget", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return find(ctx.world.targets, ctx.path.targetId, "실행 대상", (t) => t.metadata.org === ctx.path.orgId);
});

route("get", "/api/v1/organizations/{orgId}/placement-groups", "listPlacementGroup", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return ctx.page(ctx.world.groups.filter((g) => g.metadata.org === ctx.path.orgId).sort(byName));
});
route("get", "/api/v1/organizations/{orgId}/placement-groups/{placementGroupId}", "getPlacementGroup", (ctx) => {
  org(ctx.world, ctx.path.orgId);
  return find(ctx.world.groups, ctx.path.placementGroupId, "배치 그룹", (g) => g.metadata.org === ctx.path.orgId);
});

route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments", "listAssignment", (ctx) => {
  const { orgId, projectId, environmentId } = ctx.path;
  environment(ctx.world, orgId, projectId, environmentId);
  const applicationRef = ctx.query("applicationRef");
  const groupRef = ctx.query("groupRef");
  const targetRef = ctx.query("targetRef");
  const appOf = new Map(ctx.world.placements.map((p) => [p.uid, p.applicationRef]));
  const groupOf = new Map(ctx.world.placements.map((p) => [p.uid, p.groupRef]));
  const serverOfTarget = targetRef === undefined ? undefined : (ctx.world.targets.find((t) => t.metadata.uid === targetRef)?.spec.serverRef ?? targetRef);
  return ctx.page(
    ctx.world.assignments
      .filter(inEnv(orgId, projectId, environmentId))
      .filter((a) => applicationRef === undefined || appOf.get(a.spec.placementRef) === applicationRef)
      .filter((a) => groupRef === undefined || groupOf.get(a.spec.placementRef) === groupRef)
      .filter((a) => serverOfTarget === undefined || a.spec.serverRef === serverOfTarget)
      .sort(byName),
  );
});
route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments/{assignmentId}", "getAssignment", (ctx) => {
  const { orgId, projectId, environmentId } = ctx.path;
  environment(ctx.world, orgId, projectId, environmentId);
  return find(ctx.world.assignments, ctx.path.assignmentId, "배치 할당", inEnv(orgId, projectId, environmentId));
});

// ---------------------------------------------------------------------------
// Applications, revisions, releases, routes

route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", "listApp", (ctx) => {
  const { orgId, projectId, environmentId } = ctx.path;
  environment(ctx.world, orgId, projectId, environmentId);
  return ctx.page(ctx.world.applications.filter(inEnv(orgId, projectId, environmentId)).sort(byName));
});
route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", "getApp", (ctx) =>
  application(ctx.world, ctx.path),
);

route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/revisions", "listRevision", (ctx) => {
  application(ctx.world, ctx.path);
  return ctx.page(ctx.world.revisions.filter((r) => r.spec.applicationRef === ctx.path.appId).sort(newestFirst));
});
route(
  "get",
  "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/revisions/{revisionId}",
  "getRevision",
  (ctx) => {
    application(ctx.world, ctx.path);
    return find(ctx.world.revisions, ctx.path.revisionId, "리비전", (r) => r.spec.applicationRef === ctx.path.appId);
  },
);

const releasesOf = (w: World, appId: string) => {
  const revisions = new Set(w.revisions.filter((r) => r.spec.applicationRef === appId).map((r) => r.metadata.uid));
  return w.releases.filter((r) => revisions.has(r.spec.revisionRef));
};
route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases", "listRelease", (ctx) => {
  application(ctx.world, ctx.path);
  return ctx.page(releasesOf(ctx.world, ctx.path.appId).sort(newestFirst));
});
route(
  "get",
  "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/{releaseId}",
  "getRelease",
  (ctx) => {
    application(ctx.world, ctx.path);
    return find(releasesOf(ctx.world, ctx.path.appId), ctx.path.releaseId, "릴리스");
  },
);

route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", "listRoute", (ctx) => {
  const { orgId, projectId, environmentId } = ctx.path;
  environment(ctx.world, orgId, projectId, environmentId);
  const applicationRef = ctx.query("applicationRef");
  const service = ctx.query("service");
  const groupRef = ctx.query("groupRef");
  return ctx.page(
    ctx.world.routes
      .filter(inEnv(orgId, projectId, environmentId))
      .filter((r) => applicationRef === undefined || r.spec.applicationRef === applicationRef)
      .filter((r) => service === undefined || r.spec.service === service)
      .filter((r) => groupRef === undefined || r.spec.routing.groupRefs.includes(groupRef))
      .sort(byName),
  );
});
route("get", "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}", "getRoute", (ctx) => {
  const { orgId, projectId, environmentId } = ctx.path;
  environment(ctx.world, orgId, projectId, environmentId);
  return find(ctx.world.routes, ctx.path.routeId, "라우트", inEnv(orgId, projectId, environmentId));
});

// ---------------------------------------------------------------------------
// Application logs (JSON page or NDJSON stream)

interface LogWindow {
  records: Array<S["LogRecord"] | S["GapRecord"]>;
  /** More records existed than `limit`. */
  truncated: boolean;
  /** Reading after a cursor stopped at `limit` with newer records left. */
  more: boolean;
  /** Slot of the last record considered, for the follow tail. */
  lastSlot: number;
}

const logCursor = (slot: number) => `L${slot.toString(36)}`;
function parseLogCursor(cursor: string): number | undefined {
  const m = /^L([0-9a-z]+)$/.exec(cursor);
  return m ? parseInt(m[1] as string, 36) : undefined;
}

/**
 * Log records of slots [first, last], oldest first. A run of lost slots
 * becomes one gap record whose cursor is the run's last slot.
 */
function logSlots(w: World, appId: string, first: number, last: number, service: string | undefined): Array<S["LogRecord"] | S["GapRecord"]> {
  const profile = w.logs[appId];
  if (!profile) return [];
  const out: Array<S["LogRecord"] | S["GapRecord"]> = [];
  const lost = (k: number) => profile.gap !== undefined && ((k % profile.gap.cycle) + profile.gap.cycle) % profile.gap.cycle >= profile.gap.from && k % profile.gap.cycle < profile.gap.to;
  for (let k = first; k <= last; k++) {
    if (lost(k)) {
      let end = k;
      while (end + 1 <= last && lost(end + 1)) end++;
      out.push({ kind: "gap", cursor: logCursor(end), at: new Date(k * profile.periodSec * 1000).toISOString(), reason: "upstream-gap" });
      k = end;
      continue;
    }
    const line = profile.line(k);
    if (service !== undefined && line.service !== service) continue;
    out.push({
      kind: "log",
      cursor: logCursor(k),
      at: new Date(k * profile.periodSec * 1000).toISOString(),
      entry: untrusted("app", line.text, line.truncated ?? false),
      service: line.service,
      stream: "runtime",
    });
  }
  return out;
}

function logWindow(ctx: Ctx<Op<"/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs", "get">>): LogWindow & { limit: number } {
  const app = application(ctx.world, ctx.path);
  const service = ctx.query("service");
  if (service !== undefined && !(service in app.spec.services)) {
    throw new MockProblem("E-REQ-006", `service: 이 앱에 없는 서비스입니다 (${Object.keys(app.spec.services).join(", ")}).`);
  }
  const releaseRef = ctx.query("releaseRef");
  if (releaseRef !== undefined) find(releasesOf(ctx.world, app.metadata.uid), releaseRef, "릴리스");
  const limit = integer("limit", ctx.query("limit"), 1, 1000, 100);
  const now = ctx.now();
  const until = timestamp("until", ctx.query("until")) ?? now;
  const from = timestamp("from", ctx.query("from")) ?? until - 15 * 60_000;
  if (until <= from || until - from > 24 * 3600_000) throw badRequest("from~until은 24시간 이내의 양의 범위여야 합니다.");
  const cursor = ctx.query("cursor");
  let after: number | undefined;
  if (cursor !== undefined) {
    if (!CURSOR.test(cursor)) throw badRequest("cursor 형식이 맞지 않습니다.");
    after = parseLogCursor(cursor);
    if (after === undefined) {
      throw new MockProblem("E-STREAM-001", "커서가 보존 범위 밖입니다.", { firstAvailableCursor: logCursor(Math.floor((now - 7 * 86_400_000) / 1000)) });
    }
  }
  const profile = ctx.world.logs[app.metadata.uid];
  if (!profile || names(ctx.scenario.empty, ctx.operationId)) return { records: [], truncated: false, more: false, lastSlot: Math.floor(until / 1000), limit };
  const period = profile.periodSec * 1000;
  const firstSlot = after !== undefined ? after + 1 : Math.ceil(from / period);
  const lastSlot = Math.ceil(until / period) - 1;
  // releaseRef is validated but not used to filter: the demo logs carry no release.
  const all = logSlots(ctx.world, app.metadata.uid, firstSlot, lastSlot, service);
  const data = all.filter((r) => r.kind === "log").length;
  if (data <= limit) return { records: all, truncated: false, more: false, lastSlot, limit };
  // Without a cursor the newest `limit` records; with one, the next `limit`.
  let kept = 0;
  const pick = after !== undefined ? all : [...all].reverse();
  const out: typeof all = [];
  for (const r of pick) {
    if (r.kind === "log") {
      if (kept === limit) break;
      kept++;
    }
    out.push(r);
  }
  if (after === undefined) out.reverse();
  const last = out.at(-1);
  return {
    records: out,
    truncated: true,
    more: after !== undefined,
    lastSlot: after !== undefined && last ? (parseLogCursor(last.cursor) ?? lastSlot) : lastSlot,
    limit,
  };
}

route(
  "get",
  "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs",
  "getAppLogs",
  (ctx) => {
    const ndjson = /application\/x-ndjson/i.test(ctx.accept);
    const follow = boolean("follow", ctx.query("follow"));
    const window = logWindow(ctx);
    if (!ndjson) {
      // follow only applies to NDJSON (12-impl-blueprint §5.5); the bounded page ignores it.
      const items = window.records.filter((r): r is S["LogRecord"] => r.kind === "log");
      const gaps = window.records.filter((r): r is S["GapRecord"] => r.kind === "gap");
      const last = window.records.at(-1);
      return { items, truncated: window.truncated, ...(last && "cursor" in last ? { cursor: last.cursor } : {}), ...(gaps.length ? { gaps } : {}) };
    }
    return new NdjsonReply(logStream(ctx, window, follow));
  },
);

async function* logStream(
  ctx: Ctx<Op<"/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs", "get">>,
  window: LogWindow & { limit: number },
  follow: boolean,
): AsyncGenerator<StreamRecord> {
  const started = ctx.now();
  let cursor: string | undefined;
  let sent = 0;
  for (const record of window.records) {
    yield record;
    cursor = record.cursor;
    if (record.kind === "log") sent++;
  }
  const end = (reason: S["StreamEnd"]["reason"]): S["StreamEnd"] => ({ kind: "end", at: new Date(ctx.now()).toISOString(), reason, ...(cursor ? { cursor } : {}) });
  if (!follow) {
    yield end(window.more ? "limit" : "complete");
    return;
  }
  const profile = ctx.world.logs[ctx.path.appId];
  const service = ctx.query("service");
  const period = (profile?.periodSec ?? 60) * 1000;
  let slot = window.lastSlot;
  let lastBeat = ctx.now();
  const deadline = started + ctx.scenario.streamSec * 1000;
  const max = 1000;
  for (;;) {
    const next = (slot + 1) * period;
    const wake = Math.min(next, lastBeat + 15_000, deadline);
    const wait = wake - ctx.now();
    if (wait > 0) await ctx.sleep(wait);
    const now = ctx.now();
    if (now >= deadline) {
      yield end("deadline");
      return;
    }
    if (profile && now >= next && !names(ctx.scenario.empty, ctx.operationId)) {
      for (const record of logSlots(ctx.world, ctx.path.appId, slot + 1, Math.floor(now / period), service)) {
        yield record;
        cursor = record.cursor;
        lastBeat = ctx.now();
        if (record.kind === "log" && ++sent >= max) {
          yield end("limit");
          return;
        }
      }
      slot = Math.floor(now / period);
    } else if (now >= next) {
      slot = Math.floor(now / period);
    }
    if (ctx.now() - lastBeat >= 15_000) {
      yield { kind: "heartbeat", at: new Date(ctx.now()).toISOString() };
      lastBeat = ctx.now();
    }
  }
}

// ---------------------------------------------------------------------------
// Operations

const TERMINAL: ReadonlySet<string> = new Set(["Succeeded", "Failed", "Cancelled", "PartiallyApplied"]);
const PHASES = ["Queued", "Resolve", "Build", "Publish", "Prepare", "Verify", "Shift", "Drain", "RetryWait", "Cancelling", "Succeeded", "Failed", "Cancelled", "Held", "PartiallyApplied"] as const;

route("get", "/api/v1/operations", "listOperations", (ctx) => {
  const w = ctx.world;
  oneOf("scope", ctx.query("scope"), ["installation", "organization", "project", "environment"] as const);
  const from = timestamp("from", ctx.query("from"));
  const until = timestamp("until", ctx.query("until"));
  const phases = ctx.queryAll("phase").flatMap((p) => p.split(","));
  for (const phase of phases) oneOf("phase", phase, PHASES);
  const orgRef = ctx.query("organizationRef");
  const projectRef = ctx.query("projectRef");
  const envRef = ctx.query("environmentRef");
  const appRef = ctx.query("applicationRef");
  const targetRef = ctx.query("targetRef");
  return ctx.page(
    w.operations
      .filter((o) => orgRef === undefined || o.metadata.org === orgRef)
      .filter((o) => projectRef === undefined || o.metadata.project === projectRef)
      .filter((o) => envRef === undefined || o.metadata.environment === envRef)
      .filter((o) => appRef === undefined || (o.spec.subjectRef.kind === "Application" && o.spec.subjectRef.uid === appRef))
      .filter((o) => targetRef === undefined || o.spec.subjectRef.uid === targetRef)
      .filter((o) => phases.length === 0 || phases.includes(o.status.phase))
      .filter((o) => from === undefined || Date.parse(o.metadata.createdAt) >= from)
      .filter((o) => until === undefined || Date.parse(o.metadata.createdAt) < until)
      .sort(newestFirst),
  );
});

route("get", "/api/v1/operations/{operationId}", "getOperation", (ctx) => find(ctx.world.operations, ctx.path.operationId, "작업"));

const opCursor = (n: number) => `o${n.toString(36).padStart(4, "0")}`;
const LIVE_BASE = 1000;

/** The recorded part of an operation's stream: progress records and, with includeLogs, its log records. */
function operationHistory(w: World, op: Operation, includeLogs: boolean, now: number): StreamRecord[] {
  const script = w.scripts[op.metadata.uid] ?? { steps: [{ phase: op.status.phase }] };
  const start = Date.parse(op.metadata.createdAt);
  const stop = TERMINAL.has(op.status.phase) ? Date.parse(op.metadata.updatedAt) : now - 5000;
  const total = script.steps.reduce((n, s) => n + 1 + (s.logs?.length ?? 0), 0);
  const at = (i: number) => new Date(start + ((stop - start) * i) / Math.max(1, total - 1)).toISOString();
  const out: StreamRecord[] = [];
  let i = 0;
  script.steps.forEach((step, index) => {
    out.push({ kind: "progress", cursor: opCursor(i), at: at(i), phase: step.phase, operationRef: op.metadata.uid, step: index });
    i++;
    for (const log of step.logs ?? []) {
      if (includeLogs) {
        out.push({
          kind: "log",
          cursor: opCursor(i),
          at: at(i),
          entry: untrusted(log.stream === "build" ? "build" : "operation", log.text),
          operationRef: op.metadata.uid,
          ...(log.service ? { service: log.service } : {}),
          ...(log.stream ? { stream: log.stream } : {}),
        });
      }
      i++;
    }
  });
  return out;
}

route("get", "/api/v1/operations/{operationId}/stream", "streamOperation", (ctx) => {
  const op = find(ctx.world.operations, ctx.path.operationId, "작업");
  if (!/application\/x-ndjson/i.test(ctx.accept)) throw new MockProblem("E-REQ-005", "Accept: application/x-ndjson이 필요합니다.");
  const includeLogs = boolean("includeLogs", ctx.query("includeLogs"));
  const limit = integer("limit", ctx.query("limit"), 1, 1000, 100);
  timestamp("from", ctx.query("from"));
  timestamp("until", ctx.query("until"));
  const history = operationHistory(ctx.world, op, includeLogs, ctx.now());
  const cursor = ctx.query("cursor");
  let skip = 0;
  if (cursor !== undefined) {
    if (!CURSOR.test(cursor)) throw badRequest("cursor 형식이 맞지 않습니다.");
    const index = /^o[0-9a-z]{4,}$/.test(cursor) ? parseInt(cursor.slice(1), 36) : Number.NaN;
    if (Number.isNaN(index) || index > 100_000_000) {
      throw new MockProblem("E-STREAM-001", "커서가 보존 범위 밖입니다.", { firstAvailableCursor: history[0]?.kind === "progress" ? history[0].cursor : opCursor(0) });
    }
    skip = history.findIndex((r) => "cursor" in r && r.cursor !== undefined && parseInt(r.cursor.slice(1), 36) > index);
    if (skip < 0) skip = history.length;
  }
  return new NdjsonReply(operationStream(ctx, op, history.slice(skip), includeLogs, limit));
});

type StreamCtx = Pick<Ctx<unknown>, "now" | "sleep" | "world" | "scenario">;

async function* operationStream(
  ctx: StreamCtx,
  op: Operation,
  records: StreamRecord[],
  includeLogs: boolean,
  limit: number,
): AsyncGenerator<StreamRecord> {
  const started = ctx.now();
  let cursor: string | undefined;
  let logs = 0;
  const end = (reason: S["StreamEnd"]["reason"]): S["StreamEnd"] => ({ kind: "end", at: new Date(ctx.now()).toISOString(), reason, ...(cursor ? { cursor } : {}) });
  for (const record of records) {
    // Replay a little apart, so a screen sees records arrive.
    await ctx.sleep(120);
    yield record;
    if ("cursor" in record && record.cursor) cursor = record.cursor;
    if (record.kind === "log" && ++logs >= limit) {
      yield end("limit");
      return;
    }
  }
  if (TERMINAL.has(op.status.phase)) {
    yield end("complete");
    return;
  }
  // Still running: tail lines (with includeLogs) and heartbeats until the connection deadline.
  const live = ctx.world.scripts[op.metadata.uid]?.live ?? [];
  const deadline = started + ctx.scenario.streamSec * 1000;
  let n = 0;
  let lastBeat = ctx.now();
  // Live cursors count seconds since the operation began, after the recorded ones.
  const liveCursor = () => opCursor(LIVE_BASE + Math.floor((ctx.now() - Date.parse(op.metadata.createdAt)) / 1000));
  for (;;) {
    const wait = Math.min(includeLogs && live.length ? 3000 : 15_000, deadline - ctx.now());
    if (wait > 0) await ctx.sleep(wait);
    if (ctx.now() >= deadline) {
      yield end("deadline");
      return;
    }
    if (includeLogs && live.length) {
      cursor = liveCursor();
      yield { kind: "log", cursor, at: new Date(ctx.now()).toISOString(), entry: untrusted("operation", live[n++ % live.length] as string), operationRef: op.metadata.uid };
      lastBeat = ctx.now();
      if (++logs >= limit) {
        yield end("limit");
        return;
      }
    }
    if (ctx.now() - lastBeat >= 15_000) {
      yield { kind: "heartbeat", at: new Date(ctx.now()).toISOString() };
      lastBeat = ctx.now();
    }
  }
}

// ---------------------------------------------------------------------------
// Change plans

route("get", "/api/v1/change-plans/{planId}", "getChangePlan", (ctx) => find(ctx.world.changePlans, ctx.path.planId, "변경 계획"));

// ---------------------------------------------------------------------------
// Dispatcher

/** Short stable hash for page-token binding. */
function bindHash(text: string): string {
  return hex(text, 8);
}

function problemResponse(problem: MockProblem, requestId: string): MockResponse {
  const body: Problem = problem.body(requestId);
  const headers: Record<string, string> = {
    "content-type": "application/problem+json",
    "cache-control": "no-store",
    "x-request-id": requestId,
  };
  if (body.status === 401) headers["www-authenticate"] = "Bearer";
  if (body.status === 429 || body.status === 503) headers["retry-after"] = "1";
  return { status: body.status, headers, body: JSON.stringify(body) };
}

function defaultSleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) return reject(signal.reason);
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

async function* ndjsonLines(records: AsyncIterable<StreamRecord>, signal: AbortSignal): AsyncGenerator<string> {
  try {
    for await (const record of records) {
      if (signal.aborted) return;
      yield `${JSON.stringify(record)}\n`;
    }
  } catch (error) {
    if (signal.aborted) return; // the client left; nothing to report
    throw error;
  }
}

// v0.3 read-only screens: each module registers its own routes and data.
registerApprovals(route);
registerDomains(route);
registerBackups(route);
registerSecurity(route);
registerSettings(route);

export function createMockApi(options: MockApiOptions = {}): MockApi {
  let scenario = options.scenario ?? DEFAULT_SCENARIO;
  const initial = scenario;
  const now = options.now ?? (() => Date.now());
  const sleep = options.sleep ?? defaultSleep;
  let requestCounter = 0;
  let cached: World | undefined;
  const world = () => {
    const t = now();
    // Rebuild at most once a second: timestamps stay relative to now.
    if (!cached || Math.floor(cached.now / 1000) !== Math.floor(t / 1000)) cached = buildWorld(t);
    return cached;
  };

  async function handle(request: MockRequest): Promise<MockResponse> {
    const url = new URL(request.url, "http://mock.invalid");
    const method = request.method.toUpperCase();
    const signal = request.signal ?? new AbortController().signal;
    const seed = `${now()}:${requestCounter++}`;
    const requestId = `${hex(seed, 8)}-${hex(`a${seed}`, 4)}-4${hex(`b${seed}`, 3)}-8${hex(`c${seed}`, 3)}-${hex(`d${seed}`, 12)}`;

    if (url.pathname === "/__mock/scenario") {
      try {
        const query = url.searchParams;
        if (query.has("reset") && [...query.keys()].length === 1) scenario = { ...initial };
        else scenario = applyScenario(scenario, query);
        return { status: 200, headers: { "content-type": "application/json", "cache-control": "no-store" }, body: JSON.stringify({ scenario, ...SCENARIO_HELP }, null, 2) };
      } catch (error) {
        return { status: 400, headers: { "content-type": "application/json" }, body: JSON.stringify({ error: String((error as Error).message), ...SCENARIO_HELP }, null, 2) };
      }
    }

    const current = scenario;
    const match = ROUTES.map((r) => ({ r, m: r.method === method ? r.pattern.exec(url.pathname) : null })).find((x) => x.m !== null);
    const operationId = match?.r.operationId ?? "";
    try {
      const delay = current.latency + (match && names(current.slow, operationId) ? current.slowMs : 0);
      if (delay > 0) await sleep(delay, signal).catch(() => undefined);
      if (!match?.m) {
        throw new MockProblem("E-RES-001", `목 API에 없는 작업입니다: ${method} ${url.pathname} (web/dev/mock/api.ts에 route를 더하세요)`);
      }
      const { r, m } = match;

      const auth = request.headers.authorization ?? request.headers.Authorization;
      const token = auth?.startsWith("Bearer ") ? auth.slice(7) : undefined;
      const signedIn = token !== undefined && token.startsWith(SESSION_PREFIX) && !REVOKED.has(token);
      if (!r.anonymous && !signedIn) throw new MockProblem("E-AUTH-001", "세션이 없거나 만료되었습니다. 다시 로그인하세요.", { remedies: [{ action: "reauthenticate" }] });
      if (names(current.fail, operationId)) {
        throw new MockProblem(current.failCode, `목 시나리오 fail=${current.fail.join(",")} (${operationId})`, current.failCode === "E-PLATFORM-002" ? { remedies: [{ action: "retry" }] } : {});
      }

      let path: Record<string, string>;
      try {
        path = Object.fromEntries(r.params.map((name, i) => [name, decodeURIComponent(m[i + 1] as string)]));
      } catch {
        throw badRequest("경로 매개변수를 해석할 수 없습니다.");
      }
      let body: unknown;
      if (request.body) {
        try {
          body = JSON.parse(request.body);
        } catch {
          throw badRequest("요청 본문이 JSON이 아닙니다.");
        }
      }
      const filters = [...url.searchParams].filter(([k]) => k !== "pageSize" && k !== "pageToken").sort(([a], [b]) => a.localeCompare(b));
      const binding = bindHash(`${operationId}|${JSON.stringify(path)}|${JSON.stringify(filters)}`);
      const w = world();
      const ctx: Ctx<unknown> = {
        operationId,
        path: path as never,
        query: (name: string) => url.searchParams.get(name) ?? undefined,
        queryAll: (name: string) => url.searchParams.getAll(name),
        body,
        accept: request.headers.accept ?? request.headers.Accept ?? "application/json",
        world: w,
        scenario: current,
        now,
        sleep: (ms) => sleep(ms, signal),
        signal,
        token,
        page<T>(items: readonly T[]) {
          const size = integer("pageSize", url.searchParams.get("pageSize") ?? undefined, 1, 100, 50);
          const pageSize = current.pageCap > 0 ? Math.min(size, current.pageCap) : size;
          const all = names(current.empty, operationId) ? [] : items;
          let offset = 0;
          const token = url.searchParams.get("pageToken");
          if (token !== null && token !== "") {
            const t = /^([0-9a-z]+)_([0-9a-f]{8})$/.exec(token);
            offset = t ? parseInt(t[1] as string, 36) : -1;
            if (!t || t[2] !== binding || offset > all.length) {
              throw new MockProblem("E-REQ-002", "페이지 토큰이 이 목록·필터와 맞지 않습니다.");
            }
          }
          const next = offset + pageSize;
          return { items: all.slice(offset, next), ...(next < all.length ? { nextPageToken: `${next.toString(36)}_${binding}` } : {}) };
        },
      };

      const result = await r.handler(ctx);
      const headers: Record<string, string> = { "cache-control": "no-store", "x-request-id": requestId };
      if (result === NO_CONTENT) return { status: 204, headers, body: null };
      if (result instanceof NdjsonReply) {
        return { status: 200, headers: { ...headers, "content-type": "application/x-ndjson" }, body: ndjsonLines(result.records, signal) };
      }
      return { status: 200, headers: { ...headers, "content-type": "application/json" }, body: JSON.stringify(result) };
    } catch (error) {
      if (error instanceof MockProblem) return problemResponse(error, requestId);
      return problemResponse(new MockProblem("E-PLATFORM-001", `목 처리 중 오류: ${String(error)}`), requestId);
    }
  }

  return { handle, scenario: () => scenario };
}

/** Every operationId the mock answers, for the README and the start-up log. */
export function mockedOperations(): string[] {
  return ROUTES.map((r) => r.operationId);
}

