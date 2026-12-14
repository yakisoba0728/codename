// Synthetic API objects for every test, shaped by the generated OpenAPI
// types, so a contract change that breaks a fixture fails tsc. One file, one
// set of IDs: a screen's tests take what they need from here instead of
// keeping their own copy. Sections: IDs and paths, shell (access, session,
// organization), inventory (servers, clusters), projects and environments,
// app detail (apps, revisions, releases, assignments, targets), operations
// and streams; v0.3: routes and tunnels (SC-12), approvals (SC-14), tokens and
// audit (SC-07), backups (SC-13), secrets and notifications (settings).
import type {
  AccessStatus,
  Application,
  Approval,
  Assignment,
  AuditEntry,
  Backup,
  BackupDestinationSummary,
  BackupPolicy,
  ChangePlan,
  Cluster,
  Condition,
  Environment,
  NotificationSummary,
  Operation,
  Organization,
  Project,
  ProviderAccount,
  Release,
  Revision,
  Route,
  Schemas,
  SecretRef,
  Server,
  SessionStatus,
  Target,
  TokenMetadata,
  Tunnel,
} from "../src/api/types";

type S = Schemas;

const API_VERSION = "codename.example/v1alpha1";
/** The day the inventory, project and app fixtures were made. */
export const T0 = "2026-12-14T00:00:00Z";
/** The day the operation and log fixtures run. */
export const T1 = "2026-12-15T00:00:00Z";

// ---------------------------------------------------------------------------
// IDs and paths

export const ORG_ID = "00000000-0000-4000-8000-0000000000a1";
export const PROJECT_ID = "00000000-0000-4000-8000-000000000301";
export const ENV_ID = "00000000-0000-4000-8000-000000000401";
export const APP_ID = "00000000-0000-4000-8000-000000000502";
export const SERVER_ID = "00000000-0000-4000-8000-000000000101";
export const TARGET_ID = "00000000-0000-4000-8000-0000000000b1";
export const GROUP_ID = "00000000-0000-4000-8000-0000000000c1";
export const PLACEMENT_API = "00000000-0000-4000-8000-0000000000d1";
export const PLACEMENT_WORKER = "00000000-0000-4000-8000-0000000000d2";
export const REV_OLD = "00000000-0000-4000-8000-000000000601";
export const REV_NEW = "00000000-0000-4000-8000-000000000602";
export const RELEASE_OLD = "00000000-0000-4000-8000-000000000701";
export const RELEASE_NEW = "00000000-0000-4000-8000-000000000702";
export const OP_ID = "00000000-0000-4000-8000-000000000801";
export const PLAN_ID = "00000000-0000-4000-8000-000000000901";

/** The route parameters of the app every app, release, log and operation fixture belongs to. */
export const SCOPE = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
export const ENV_PATH = `/api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/environments/${ENV_ID}`;
export const APP_PATH = `${ENV_PATH}/applications/${APP_ID}`;
export const OP_PATH = `/api/v1/operations/${OP_ID}`;

/** Metadata of an object inside the fixture environment. */
function envMeta(uid: string, name: string, createdAt = T0, generation = 1) {
  return {
    uid,
    name,
    generation,
    resourceVersion: "1",
    createdAt,
    updatedAt: createdAt,
    org: ORG_ID,
    project: PROJECT_ID,
    environment: ENV_ID,
  };
}

// ---------------------------------------------------------------------------
// Shell: access profile, session, organization

export function access(overrides: Partial<AccessStatus> = {}): AccessStatus {
  return {
    accessProfile: "tailscale",
    publicExposure: false,
    listenAddresses: ["100.64.0.1"],
    listenPorts: [443],
    managementTlsTermination: "tailscale",
    adminMfaConfigured: true,
    loginRateLimitEnabled: true,
    isolationProfile: "standard",
    managementOrigin: "https://manage.codename.example",
    ...overrides,
  };
}

export function sessionStatus(): SessionStatus {
  return { subjectRef: "00000000-0000-4000-8000-000000000001", expiresAt: "2026-12-14T12:00:00Z", mfaVerified: true };
}

export function org(uid: string, name: string): Organization {
  return {
    apiVersion: API_VERSION,
    kind: "Organization",
    metadata: { uid, name, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: {},
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

// ---------------------------------------------------------------------------
// Inventory: servers, clusters, conditions

export function condition(type: string, status: Condition["status"], reason: string, message?: string): Condition {
  return {
    type,
    status,
    reason,
    ...(message === undefined ? {} : { message }),
    lastTransitionTime: "2026-12-14T02:00:00Z",
  };
}

export function server(
  uid: string,
  name: string,
  phase: Server["status"]["phase"],
  overrides: { roles?: Server["spec"]["roles"]; lastSeenAt?: string; conditions?: Server["status"]["conditions"] } = {},
): Server {
  return {
    apiVersion: API_VERSION,
    kind: "Server",
    metadata: { uid, name, org: ORG_ID, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: { roles: overrides.roles ?? ["workload"], network: { provider: "tailscale" }, openTailnetAccepted: false },
    status: {
      phase,
      observedGeneration: 1,
      conditions: overrides.conditions ?? [],
      ...(overrides.lastSeenAt ? { lastSeenAt: overrides.lastSeenAt } : {}),
    },
  };
}

/** A server with a private address and any status fields of the detail screen. */
export function serverWith(
  uid: string,
  name: string,
  phase: Server["status"]["phase"],
  status: Partial<Server["status"]> = {},
  roles: Server["spec"]["roles"] = ["workload"],
): Server {
  const base = server(uid, name, phase, { roles });
  return {
    ...base,
    spec: { ...base.spec, network: { provider: "tailscale", privateAddress: "100.64.0.9" } },
    status: { ...base.status, ...status },
  };
}

export function cluster(uid: string, name: string, phase: Cluster["status"]["phase"]): Cluster {
  return {
    apiVersion: API_VERSION,
    kind: "Cluster",
    metadata: { uid, name, org: ORG_ID, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: { runtime: "kubernetes", distribution: "k3s" },
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}

/** A cluster with any status fields of the detail screen (nodes, capabilities, conditions). */
export function clusterWith(
  uid: string,
  name: string,
  phase: Cluster["status"]["phase"],
  status: Partial<Cluster["status"]> = {},
): Cluster {
  const base = cluster(uid, name, phase);
  return { ...base, status: { ...base.status, ...status } };
}

// ---------------------------------------------------------------------------
// Projects and environments

export function project(uid: string, name: string, phase: Project["status"]["phase"] = "Ready"): Project {
  return {
    apiVersion: API_VERSION,
    kind: "Project",
    metadata: { uid, name, org: ORG_ID, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: {},
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}

export function environment(
  uid: string,
  name: string,
  projectUid: string,
  phase: Environment["status"]["phase"] = "Ready",
  extra: { protected?: boolean; conditions?: Environment["status"]["conditions"] } = {},
): Environment {
  return {
    apiVersion: API_VERSION,
    kind: "Environment",
    metadata: { uid, name, org: ORG_ID, project: projectUid, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: { aiPolicy: { protected: extra.protected ?? false, mutableKeys: [], confirmationTokenRisks: [] } },
    status: { phase, observedGeneration: 1, conditions: extra.conditions ?? [] },
  };
}

/** An app as the environment list shows it: services with desired and (when observed) ready replicas. */
export function envApp(
  uid: string,
  name: string,
  phase: Application["status"]["phase"],
  services: Record<string, { type?: "web" | "worker"; replicas: number; ready?: number }> = {},
): Application {
  const entries = Object.entries(services);
  return {
    apiVersion: API_VERSION,
    kind: "Application",
    metadata: { ...envMeta(uid, name), updatedAt: "2026-12-14T01:00:00Z" },
    spec: {
      services: Object.fromEntries(
        entries.map(([n, s]): [string, S["ApplicationService"]] => [n, { type: s.type ?? "web", availability: "replicated" }]),
      ),
      placements: entries.map(([n, s]) => ({
        name: `${n}-group`,
        service: n,
        groupRef: "00000000-0000-4000-8000-000000000a01",
        replicas: s.replicas,
      })),
    },
    status: {
      phase,
      observedGeneration: 1,
      conditions: [],
      services: entries
        .filter(([, s]) => s.ready !== undefined)
        .map(([n, s]) => ({ name: n, readyReplicas: s.ready ?? 0, observedAt: T0 })),
    },
  };
}

// ---------------------------------------------------------------------------
// App detail: the app "api" with two services, its revisions, releases,
// assignments and target

export function application(overrides: Partial<Application["status"]> = {}, spec: Partial<Application["spec"]> = {}): Application {
  return {
    apiVersion: API_VERSION,
    kind: "Application",
    metadata: envMeta(APP_ID, "api", T0, 3),
    spec: {
      source: { git: { url: "https://github.com/acme/api", ref: "main", context: "." } },
      build: { strategy: "dockerfile", dockerfile: "Dockerfile" },
      services: {
        api: {
          type: "web",
          availability: "replicated",
          ports: [{ name: "http", port: 8080, protocol: "http" }],
          probes: { readiness: { httpGet: { path: "/healthz" }, interval: 5, timeout: 2 } },
          env: { MODE: "prod", DB: { secretRef: "00000000-0000-4000-8000-0000000000f4" } },
        },
        worker: { type: "worker", availability: "replicated" },
      },
      placements: [
        { name: "api-seoul", service: "api", groupRef: GROUP_ID, replicas: 2 },
        { name: "worker-seoul", service: "worker", groupRef: GROUP_ID, replicas: 1 },
      ],
      ...spec,
    },
    status: {
      phase: "Degraded",
      observedGeneration: 3,
      conditions: [
        { type: "Available", status: "False", reason: "ReplicaUnhealthy", message: "<b>1/2</b> ready", lastTransitionTime: T0 },
      ],
      services: [
        { name: "api", readyReplicas: 1, observedAt: T0, restarts: 7, lastExitCode: 137, oomKilled: true },
        { name: "worker", readyReplicas: 1, observedAt: T0 },
      ],
      placements: [
        { name: "api-seoul", placementRef: PLACEMENT_API },
        { name: "worker-seoul", placementRef: PLACEMENT_WORKER },
      ],
      ...overrides,
    },
  };
}

/** The same app with only the named services declared and nothing observed (logs, operations). */
export function appWithServices(services: string[] = ["api", "worker"]): Application {
  return {
    apiVersion: API_VERSION,
    kind: "Application",
    metadata: envMeta(APP_ID, "api"),
    spec: {
      services: Object.fromEntries(services.map((name) => [name, { type: "web", availability: "replicated" }])),
      placements: [],
    },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  } as Application;
}

export function revision(uid: string, name: string, createdAt = T0): Revision {
  return {
    apiVersion: API_VERSION,
    kind: "Revision",
    metadata: envMeta(uid, name, createdAt, 3),
    spec: {
      applicationRef: APP_ID,
      sourceSha: "abcdef1234567890abcdef1234567890abcdef12",
      artifactRefs: ["00000000-0000-4000-8000-0000000000e1"],
      specDigest: "sha256:0123456789abcdef",
    },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

export function release(
  uid: string,
  name: string,
  revisionRef: string,
  createdAt: string,
  status: Partial<Release["status"]> = {},
): Release {
  return {
    apiVersion: API_VERSION,
    kind: "Release",
    metadata: envMeta(uid, name, createdAt, 3),
    spec: { revisionRef, placementRefs: [PLACEMENT_API, PLACEMENT_WORKER] },
    status: { phase: "Progressing", observedGeneration: 1, conditions: [], ...status },
  };
}

export const newRelease = (status: Partial<Release["status"]> = {}) =>
  release(RELEASE_NEW, "api-r2", REV_NEW, "2026-12-14T02:00:00Z", {
    placements: [
      { placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_OLD },
      { placementRef: PLACEMENT_WORKER, activeRevision: REV_NEW, lastHealthyRevision: REV_NEW },
    ],
    targets: [{ targetRef: TARGET_ID, ready: true, phase: "Shift", serving: true, revisionRef: REV_NEW, observedAt: T0 }],
    ...status,
  });

export const oldRelease = () => release(RELEASE_OLD, "api-r1", REV_OLD, "2026-12-13T02:00:00Z", { phase: "Reconciled" });

/** The release an operation rolls out, with the targets and placements it reached so far. */
export function rolloutRelease(
  targets: S["ReleaseEndpoint"][],
  placements: S["ReleasePlacementState"][] = [],
): Release {
  return release(RELEASE_NEW, "api-r15", REV_NEW, T1, { targets, placements });
}

/**
 * An assignment as the real API returns it: its name is its own UID (there is
 * no other name to give it) and slots count from 1.
 */
export function assignment(n: number, placementRef: string, slot: number): Assignment {
  const uid = `00000000-0000-4000-8000-000000000a0${n}`;
  return {
    apiVersion: API_VERSION,
    kind: "Assignment",
    metadata: envMeta(uid, uid, T0, 3),
    spec: { placementRef, serverRef: SERVER_ID, slot, reservation: { cpu: "250m", memory: "256Mi" } },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

export const ASSIGNMENTS = [assignment(1, PLACEMENT_API, 1), assignment(2, PLACEMENT_API, 2), assignment(3, PLACEMENT_WORKER, 1)];

export function placementGroup(uid: string, name: string): S["PlacementGroup"] {
  return {
    apiVersion: API_VERSION,
    kind: "PlacementGroup",
    metadata: { uid, name, org: ORG_ID, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: { runtime: "docker", targetRefs: [{ kind: "Server", uid: SERVER_ID }] },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

export function target(uid = TARGET_ID, name = "seoul-app-01"): Target {
  return {
    apiVersion: API_VERSION,
    kind: "Target",
    metadata: { uid, name, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0, org: ORG_ID },
    spec: { runtime: "docker", serverRef: SERVER_ID },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

// ---------------------------------------------------------------------------
// Operations, routes and stream records

export function operation(
  overrides: {
    uid?: string;
    name?: string;
    type?: string;
    phase?: S["OperationPhase"];
    subject?: S["SubjectRef"];
    status?: Partial<S["OperationStatus"]>;
    planRef?: string;
    createdAt?: string;
    updatedAt?: string;
  } = {},
): Operation {
  return {
    apiVersion: API_VERSION,
    kind: "Operation",
    metadata: {
      ...envMeta(overrides.uid ?? OP_ID, overrides.name ?? "deploy-api-r15", overrides.createdAt ?? T1),
      updatedAt: overrides.updatedAt ?? "2026-12-15T00:05:00Z",
    },
    spec: {
      type: overrides.type ?? "deploy",
      subjectRef: overrides.subject ?? { kind: "Application", uid: APP_ID },
      ...(overrides.planRef ? { planRef: overrides.planRef } : {}),
    },
    status: {
      phase: overrides.phase ?? "Succeeded",
      observedGeneration: 1,
      conditions: [],
      ...overrides.status,
    },
  };
}

export function endpoint(
  targetRef: string,
  revisionRef: string,
  overrides: Partial<S["ReleaseEndpoint"]> = {},
): S["ReleaseEndpoint"] {
  return { targetRef, revisionRef, ready: true, serving: true, phase: "Ready", observedAt: T1, ...overrides };
}

export function route(host: string, phase: Route["status"]["phase"], lastProbeAt?: string): Route {
  return {
    apiVersion: API_VERSION,
    kind: "Route",
    metadata: envMeta("00000000-0000-4000-8000-0000000000f1", "api", T1),
    spec: {
      host,
      applicationRef: APP_ID,
      service: "api",
      port: "http",
      exposure: { mode: "edge" },
      dns: { mode: "manual" },
      routing: { mode: "single", groupRefs: [] },
    },
    status: { phase, observedGeneration: 1, conditions: [], ...(lastProbeAt ? { lastProbeAt } : {}) },
  } as Route;
}

export const progress = (cursor: string, phase: S["OperationPhase"], at: string, step?: number): S["ProgressRecord"] => ({
  kind: "progress",
  cursor,
  at,
  phase,
  operationRef: OP_ID,
  ...(step === undefined ? {} : { step }),
});

export const logRecord = (
  cursor: string,
  at: string,
  text: string,
  extra: { service?: string; truncated?: boolean } = {},
): S["LogRecord"] => ({
  kind: "log",
  cursor,
  at,
  entry: { untrusted: true, source: "app", text, truncated: extra.truncated ?? false },
  ...(extra.service ? { service: extra.service } : {}),
  stream: "runtime",
});

export const gapRecord = (cursor: string, at: string, reason: S["GapRecord"]["reason"] = "upstream-gap"): S["GapRecord"] => ({
  kind: "gap",
  cursor,
  at,
  reason,
});

export const endRecord = (reason: S["StreamEnd"]["reason"], extra: Partial<S["StreamEnd"]> = {}): S["StreamEnd"] => ({
  kind: "end",
  at: "2026-12-15T00:10:00Z",
  reason,
  ...extra,
});

/** One NDJSON line. */
export const line = (record: unknown): string => `${JSON.stringify(record)}\n`;

// ---------------------------------------------------------------------------
// v0.3: routes and tunnels (SC-12). The route builder takes every field of the
// spec and status; the provider account is the tunnel's Cloudflare account.

export const ROUTE_ID = "00000000-0000-4000-8000-0000000000f1";
export const TUNNEL_ID = "00000000-0000-4000-8000-0000000000f3";
export const ACCOUNT_ID = "00000000-0000-4000-8000-0000000000f4";
export const ROUTES_PATH = `GET ${ENV_PATH}/routes`;
export const APPS_PATH = `GET ${ENV_PATH}/applications`;
export const TUNNELS_PATH = `GET /api/v1/organizations/${ORG_ID}/tunnels`;
export const ACCOUNTS_PATH = `GET /api/v1/organizations/${ORG_ID}/provider-accounts`;

interface RouteOptions {
  uid?: string;
  host?: string;
  phase?: Route["status"]["phase"];
  spec?: Partial<Route["spec"]>;
  status?: Partial<Omit<Route["status"], "phase">>;
  conditions?: Condition[];
}

/** A route in the demo environment; every field of spec and status can be replaced. */
export function routeWith(options: RouteOptions = {}): Route {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Route",
    metadata: {
      uid: options.uid ?? ROUTE_ID,
      name: "shop",
      generation: 2,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
    },
    spec: {
      host: options.host ?? "shop.example.com",
      applicationRef: APP_ID,
      service: "web",
      port: "http",
      exposure: { mode: "edge" },
      dns: { mode: "manual" },
      routing: { mode: "single", groupRefs: [GROUP_ID] },
      ...options.spec,
    },
    status: { phase: options.phase ?? "Ready", observedGeneration: 2, conditions: options.conditions ?? [], ...options.status },
  } as Route;
}

export function tunnelWith(
  uid: string,
  name: string,
  phase: Tunnel["status"]["phase"],
  status: Partial<Omit<Tunnel["status"], "phase">> = {},
  spec: Partial<Tunnel["spec"]> = {},
): Tunnel {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Tunnel",
    metadata: { uid, name, generation: 3, resourceVersion: "1", createdAt: T0, updatedAt: T0, org: ORG_ID },
    spec: { groupRef: GROUP_ID, providerAccountRef: ACCOUNT_ID, ...spec },
    status: { phase, observedGeneration: 3, conditions: [], ...status },
  };
}

export function accountWith(type: ProviderAccount["spec"]["type"] = "cloudflare", phase: ProviderAccount["status"]["phase"] = "Ready"): ProviderAccount {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "ProviderAccount",
    metadata: { uid: ACCOUNT_ID, name: "acct", generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0, org: ORG_ID },
    spec: { type, accountId: "acct-1234", credentialRef: "00000000-0000-4000-8000-0000000000f5" },
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}

// ---------------------------------------------------------------------------
// v0.3: approvals (SC-14). An approval and the change plan it is bound to; the
// times are relative to APPROVAL_NOW, the clock the approval tests fake.

export const APPROVAL_NOW = Date.parse("2026-12-15T03:00:00Z");
export const APPROVAL_ID = "00000000-0000-4000-8000-0000000000f1";
export const APPROVAL_PLAN_ID = "00000000-0000-4000-8000-000000000902";
export const APPROVAL_APP_ID = "00000000-0000-4000-8000-000000000508";
export const PLAN_DIGEST = `sha256:${"ab".repeat(32)}`;

const fromNow = (seconds: number) => new Date(APPROVAL_NOW + seconds * 1000).toISOString();

export function changePlan(status: Partial<ChangePlan["status"]> = {}, name = "first-deploy-wiki", planId = APPROVAL_PLAN_ID): ChangePlan {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "ChangePlan",
    metadata: {
      uid: planId,
      name,
      generation: 1,
      resourceVersion: "1",
      createdAt: fromNow(-3600),
      updatedAt: fromNow(-3000),
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
    },
    spec: { subjectRef: { kind: "Application", uid: APPROVAL_APP_ID } },
    status: {
      phase: "AwaitingApproval",
      observedGeneration: 1,
      conditions: [],
      digest: PLAN_DIGEST,
      diff: [
        { path: "/spec/services/wiki", change: "add", after: { untrusted: true, source: "plan", text: "type: web", truncated: false } },
        { path: "/spec/services/wiki/image", change: "replace", before: { untrusted: true, source: "plan", text: "a", truncated: false }, after: { untrusted: true, source: "plan", text: "b", truncated: false } },
      ],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: fromNow(1200),
      baseGeneration: 3,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
      ...status,
    } as ChangePlan["status"],
  };
}

export function approval(
  status: Partial<Approval["status"]> = {},
  options: { id?: string; planRef?: string; planDigest?: string; name?: string } = {},
): Approval {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Approval",
    metadata: {
      uid: options.id ?? APPROVAL_ID,
      name: options.name ?? "approval-first-deploy-wiki",
      generation: 1,
      resourceVersion: "11",
      createdAt: fromNow(-2400),
      updatedAt: fromNow(-2400),
      org: ORG_ID,
    },
    spec: { planRef: options.planRef ?? APPROVAL_PLAN_ID, planDigest: options.planDigest ?? PLAN_DIGEST },
    status: { phase: "Pending", observedGeneration: 1, conditions: [], expiresAt: fromNow(1200), ...status },
  };
}

// ---------------------------------------------------------------------------
// v0.3: tokens and audit (SC-07), backups (SC-13), secrets and notifications.

/** Token metadata; the API never returns the token value. */
export function token(uid: string, rest: Partial<TokenMetadata> = {}): TokenMetadata {
  return { uid, kind: "pat", expiresAt: "2026-12-20T00:00:00Z", ...rest };
}

export function auditEntry(uid: string, at: string, rest: Partial<AuditEntry> = {}): AuditEntry {
  return { uid, at, action: "createToken", result: "completed", requestId: uid, ...rest };
}

/** A backup policy; `checkpoint` makes it the control-plane policy (it carries a recovery checkpoint). */
export function backupPolicy(
  uid: string,
  name: string,
  spec: Partial<BackupPolicy["spec"]> & { checkpoint?: { destinationRef: string; credentialRef: string } } = {},
  phase: BackupPolicy["status"]["phase"] = "Ready",
): BackupPolicy {
  const { checkpoint, ...rest } = spec;
  return {
    apiVersion: API_VERSION,
    kind: "BackupPolicy",
    metadata: { uid, name, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: {
      targetRef: "00000000-0000-4000-8000-000000000099",
      schedule: "daily",
      destinationRef: "00000000-0000-4000-8000-000000000001",
      retentionDays: 7,
      ...(checkpoint !== undefined ? { recoveryCheckpoint: checkpoint } : {}),
      ...rest,
    },
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}

export function backup(
  uid: string,
  name: string,
  policyRef: string,
  status: Partial<Backup["status"]> = {},
  createdAt = T0,
  targetRef = "00000000-0000-4000-8000-000000000099",
): Backup {
  return {
    apiVersion: API_VERSION,
    kind: "Backup",
    metadata: { uid, name, generation: 1, resourceVersion: "1", createdAt, updatedAt: createdAt },
    spec: { policyRef, targetRef },
    status: { phase: "Succeeded", observedGeneration: 1, conditions: [], ...status },
  };
}

export function backupDestination(uid: string, name: string, rest: Partial<BackupDestinationSummary> = {}): BackupDestinationSummary {
  return { uid, name, bucket: "b", ...rest };
}

/** A secret reference: metadata only, never a value. */
export function secretRef(
  uid: string,
  name: string,
  key = "DATABASE_URL",
  status: Partial<SecretRef["status"]> = {},
  metadata: Partial<SecretRef["metadata"]> = {},
): SecretRef {
  return {
    apiVersion: API_VERSION,
    kind: "SecretRef",
    metadata: {
      uid,
      name,
      generation: 1,
      resourceVersion: "1",
      createdAt: "2026-12-01T00:00:00Z",
      updatedAt: "2026-12-10T00:00:00Z",
      org: ORG_ID,
      ...metadata,
    },
    spec: { key },
    status: { phase: "Ready", observedGeneration: 1, conditions: [], ...status },
  };
}

/** A notification channel summary; it never carries the endpoint URL or a credential. */
export function notification(uid: string, name: string, rest: Partial<NotificationSummary> = {}): NotificationSummary {
  return { uid, name, eventTypes: [], ...rest };
}
