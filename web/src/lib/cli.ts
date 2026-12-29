// The CLI commands the screens show as next steps (docs/design/05-ux.md §3).
// These previews are also the terminal alternative to web change plans.
//
// The shapes follow the CLI in internal/client/cli, which differs from some
// older examples in the design:
// - IDs are UUIDs, never names. The last path ID is the positional argument;
//   the scope comes from --org, --project and --environment.
// - Direct options and JSON request bodies share the plan and approval flow.
//   --dry-run makes the plan only.
// - Approval decisions and plan apply take the same bare --plan-digest.
// - Apps are created with `app create` or `spec apply` before `app deploy`.
//
// An ID, digest or name that does not have the expected shape becomes its
// <placeholder>, so text from the URL or an API response never reaches the
// operator's shell through a copied command.
//
// Every command the UI shows comes from this file: `cli` for the v0.2 screens,
// and one object per v0.3 area (securityCli, domainCli, backupCli/restoreCli,
// approvalCli, secretCli, notificationCli) whose flags differ per command.

import type { Operation, SecretRef } from "@/api/types";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DIGEST = /^sha256:[0-9a-f]{64}$/;
/** A service name: a DNS label (the CLI's --service). */
const NAME = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;

export function isUuid(value: string | undefined): value is string {
  return typeof value === "string" && UUID.test(value);
}

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

function digestOr(value: string | undefined, placeholder: string): string {
  return typeof value === "string" && DIGEST.test(value) ? value : `<${placeholder}>`;
}

function planDigest(digest: string | undefined): string {
  const value = digestOr(digest, "digest");
  return `--plan-digest ${/^sha256:0+$/.test(value) ? "<digest>" : value}`;
}

/** The scope IDs a screen knows; missing ones become placeholders. */
export interface CliScope {
  org?: string | undefined;
  project?: string | undefined;
  environment?: string | undefined;
}

/** The scope of an environment route (org, project, env params). */
export function routeScope(params: { org: string; project: string; env: string }): CliScope {
  return { org: params.org, project: params.project, environment: params.env };
}

function org(scope: CliScope): string {
  return `--org ${id(scope.org, "org-id")}`;
}

function project(scope: CliScope): string {
  return `${org(scope)} --project ${id(scope.project, "project-id")}`;
}

function environment(scope: CliScope): string {
  return `${project(scope)} --environment ${id(scope.environment, "environment-id")}`;
}

export const cli = {
  /** Local setup uses the standard Linux installation paths. No registration data enters the console. */
  setupStatus: () => "sudo /usr/local/bin/codename setup --status -o json",
  setupBegin: () => "sudo /usr/local/bin/codename setup --account owner",
  setupResume: () => "sudo /usr/local/bin/codename setup --resume",
  setupRenew: () =>
    'sudo /usr/local/bin/codename-server init --resume --installation "$installation_id" ' +
    "--recovery-dsn-file /etc/codename/db/initial/recovery.dsn " +
    "--identity-key-file /etc/codename/identity.key --setup-token-file /etc/codename/setup-token",

  // Servers and clusters
  serverAdd: (scope: CliScope) => `codename server add --dry-run --from-stdin ${org(scope)} < server.json`,
  serverShow: (server: string, orgId: string | undefined) =>
    `codename server show ${id(server, "server-id")} --org-id ${id(orgId, "org-id")} -o json`,
  enrollmentList: (scope: CliScope) => `codename enrollment list ${org(scope)}`,
  /** A local check of the CLI host and its settings; it does not reach the server. */
  doctor: () => "codename doctor",
  clusterVerify: (cluster: string, orgId: string | undefined) =>
    `echo '{}' | codename cluster verify ${id(cluster, "cluster-id")} --org-id ${id(orgId, "org-id")} --from-stdin`,

  // Projects, environments and apps
  projectCreate: (scope: CliScope) => `codename project create --dry-run --from-stdin ${org(scope)} < project.json`,
  envCreate: (scope: CliScope) => `codename env create --dry-run --from-stdin ${project(scope)} < env.json`,
  /** Creates apps, placements and routes from declarations: the first step of an environment without apps. */
  specApply: (scope: CliScope) => `codename spec apply --dry-run --from-stdin ${environment(scope)} < spec-plan.json`,
  appDeploy: (app: string | undefined, scope: CliScope) =>
    `codename app deploy ${id(app, "app-id")} --dry-run --from-stdin ${environment(scope)} < deploy.json`,
  appDeployHelp: () => "codename app deploy --help",
  releaseRollback: (app: string | undefined, scope: CliScope, target: RollbackTarget) =>
    `codename release rollback ${id(app, "app-id")} --placement-id ${id(target.placement, "placement-id")} --revision-id ${id(target.revision, "revision-id")} --dry-run ${environment(scope)}`,
  appLogs: (app: string | undefined, scope: CliScope, service?: string) =>
    `codename app logs ${id(app, "app-id")} --follow${service !== undefined && NAME.test(service) ? ` --service ${service}` : ""} ${environment(scope)}`,

  // Plans, approvals and operations
  planShow: (plan?: string) => `codename plan show ${id(plan, "plan-id")} -o json`,
  planApply: (plan?: string, digest?: string) => `codename plan apply ${id(plan, "plan-id")} ${planDigest(digest)}`,
  approvalList: (orgId: string | undefined) => `codename approval list --org-id ${id(orgId, "org-id")}`,
  operationWait: (operation: string) => `codename operation wait ${id(operation, "operation-id")}`,
};

export function resourceId(value: string | undefined): value is string {
  return isUuid(value) && value !== "00000000-0000-0000-0000-000000000000";
}

const DEPLOYMENT_PLANS = new Set([
  "planAppDeploy", "planAppRestart", "planAppScale", "planReleaseRollback", "planAppDelete", "planSecretBind", "planSpecApply",
]);
const RECOVERABLE_REASONS = new Set(["result-unknown", "risk-escalated", "principal-revoked", "ai-disabled", "policy-changed"]);

export type HeldResolution = "retry" | "skip" | "rollback";

// The API rechecks the actor, receipts, risk and target at plan time. Here we
// only offer choices that the known operation shape could actually support.
export function heldCommands(op: Operation): { resolution: HeldResolution; command: string }[] {
  const { uid, org, generation } = op.metadata;
  const { phase, reason, releaseRef } = op.status;
  const { type, subjectRef } = op.spec;
  const supported = type === "planResolveHeldOperation"
    ? subjectRef.kind === "Operation"
    : subjectRef.kind === "Application" && DEPLOYMENT_PLANS.has(type);
  if (op.kind !== "Operation" || !supported || phase !== "Held" || !reason || !RECOVERABLE_REASONS.has(reason)) return [];
  if (!resourceId(uid) || !resourceId(org) || !Number.isSafeInteger(generation) || generation < 1) return [];
  const choices: HeldResolution[] = reason === "policy-changed" ? ["skip"] : ["retry", "skip"];
  if (resourceId(releaseRef)) choices.push("rollback");
  return choices.map((resolution) => ({
    resolution,
    command: `codename operation resolve-held ${uid} --org ${org} --base-generation ${generation} --resolution ${resolution} --reason "$REASON" --dry-run`,
  }));
}

// The minimal valid JSON bodies of the commands the empty states show, built
// from the request schemas of the API (ServerPlan, NamedPlan, EnvironmentPlan,
// SpecPlan). `<...>` marks a value the operator must choose. A new object has
// baseGeneration 0. Two spaces of indent, so it pastes into a file as it is.

function pretty(body: unknown): string {
  return JSON.stringify(body, null, 2);
}

/** `server.json` for `server add`: a workload node on a network the operator already runs (BYO). */
export function serverAddBody(): string {
  return pretty({
    name: "<name>",
    spec: { roles: ["workload"], network: { provider: "byo", privateAddress: "<private-ip>" } },
    baseGeneration: 0,
  });
}

/** `project.json` for `project create`. */
export function projectCreateBody(): string {
  return pretty({ name: "<name>", baseGeneration: 0 });
}

/** `env.json` for `env create`. */
export function envCreateBody(): string {
  return pretty({ name: "<name>", baseGeneration: 0 });
}

/**
 * `spec-plan.json` for `spec apply`: one OCI web service on port 8080, the
 * first app of docs/first-deployment.md (docs/examples/application.json) with
 * the base generation of the new app.
 */
export function specApplyBody(): string {
  return pretty({
    documents: [
      {
        apiVersion: "codename.example/v1alpha1",
        kind: "Application",
        metadata: { name: "hello" },
        spec: {
          source: { image: "<registry-host>/<repository>:<tag>" },
          services: {
            web: {
              type: "web",
              availability: "replicated",
              ports: [{ name: "http", port: 8080, protocol: "http" }],
            },
          },
          placements: [{ name: "default", service: "web", groupRef: "<placement-group-id>", replicas: 1 }],
        },
      },
    ],
    baseGenerations: { "Application/hello": 0 },
  });
}

// SC-07 security and audit: token list/create/revoke, audit list, status, ai disable.

/** An audit action filter value: an operation ID (the API's pattern), safe to paste unquoted into a shell. */
const ACTION = /^[a-z][A-Za-z0-9]{1,63}$/;
/** An RFC 3339 timestamp: the CLI rejects a plain date for --from and --until. */
const WHEN = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;

/** The kinds of token a person issues with `token create --kind`. */
export type IssuableKind = "pat" | "ci" | "ai";

export interface AuditCommandFilters {
  action?: string | undefined;
  from?: string | undefined;
  until?: string | undefined;
}

export const securityCli = {
  /** The access profile, public exposure, MFA and rate-limit state, from the CLI host. */
  status: () => "codename status",
  tokenList: (org: string | undefined, kind?: string) =>
    `codename token list --org-id ${id(org, "org-id")}${kind !== undefined && /^[a-z]{2,16}$/.test(kind) ? ` --kind ${kind}` : ""}`,
  /** The JSON body (scopes, ttlSeconds, ...) comes from stdin; the token value goes to a new private file, never to the terminal. */
  tokenCreate: (org: string | undefined, kind: IssuableKind) =>
    `codename token create --kind ${kind} --org-id ${id(org, "org-id")} --credential-file token.txt --from-stdin < request.json`,
  /** The token ID is the positional argument; the CLI asks for a fresh MFA and sends no body. */
  tokenRevoke: (token: string | undefined, org: string | undefined) =>
    `codename token revoke ${id(token, "token-id")} --org-id ${id(org, "org-id")}`,
  /** Stops every AI write of the organization; the body names the reason. */
  aiDisable: (org: string | undefined) => `codename ai disable --org-id ${id(org, "org-id")} --from-stdin < request.json`,
  auditList: (org: string | undefined, filters: AuditCommandFilters = {}) => {
    const parts = [`codename audit list --org-id ${id(org, "org-id")}`];
    if (filters.action !== undefined) parts.push(`--action ${ACTION.test(filters.action) ? filters.action : "<action>"}`);
    if (filters.from !== undefined) parts.push(`--from ${WHEN.test(filters.from) ? filters.from : "<from>"}`);
    if (filters.until !== undefined) parts.push(`--until ${WHEN.test(filters.until) ? filters.until : "<until>"}`);
    return parts.join(" ");
  },
};

// SC-12 domains and tunnels: route set/verify/show, tunnel connect/rotate/show.
// Plans use --org/--project/--environment; reads and verify use the -id forms.

function orgFlag(scope: CliScope, flag: "--org" | "--org-id"): string {
  return `${flag} ${id(scope.org, "org-id")}`;
}

function envFlags(scope: CliScope, suffix: "" | "-id"): string {
  return `--org${suffix} ${id(scope.org, "org-id")} --project${suffix} ${id(scope.project, "project-id")} --environment${suffix} ${id(scope.environment, "environment-id")}`;
}

/** The JSON body of `tunnel rotate`: the generation the plan is based on and whether the token may have leaked. */
export function rotateBody(generation: number, compromised: boolean): string {
  const base = Number.isInteger(generation) && generation >= 0 ? String(generation) : "<n>";
  return `{"baseGeneration":${base},"compromised":${compromised ? "true" : "false"}}`;
}

export const domainCli = {
  /** Plan a route (host, exposure, DNS mode); route.json holds {"name","spec","baseGeneration"}. */
  routeSet: (scope: CliScope) => `codename route set --dry-run --from-stdin ${envFlags(scope, "")} < route.json`,
  /** Re-check an existing route's DNS, TLS and public response. */
  routeVerify: (route: string | undefined, scope: CliScope) =>
    `echo '{}' | codename route verify ${id(route, "route-id")} ${envFlags(scope, "-id")} --from-stdin`,
  routeShow: (route: string | undefined, scope: CliScope) =>
    `codename route show ${id(route, "route-id")} ${envFlags(scope, "-id")} -o json`,
  /** Connect a Cloudflare Tunnel to a placement group; tunnel.json holds {"name","spec","baseGeneration"}. */
  tunnelConnect: (org: string | undefined) => `codename tunnel connect --dry-run --from-stdin ${orgFlag({ org }, "--org")} < tunnel.json`,
  tunnelRotate: (tunnel: string | undefined, org: string | undefined, generation: number, compromised = false) =>
    `echo '${rotateBody(generation, compromised)}' | codename tunnel rotate ${id(tunnel, "tunnel-id")} ${orgFlag({ org }, "--org")} --dry-run --from-stdin`,
  tunnelShow: (tunnel: string | undefined, org: string | undefined) =>
    `codename tunnel show ${id(tunnel, "tunnel-id")} ${orgFlag({ org }, "--org-id")} -o json`,
};

// SC-13 backups. Backups are installation-scoped: no --org flags. The restore
// commands are for `codename-server` on the install host (internal/cp/bootstrap).

export const backupCli = {
  list: () => "codename backup list",
  show: (backup: string | undefined) => `codename backup show ${id(backup, "backup-id")}`,
  /** Plans an integrity check (and a rehearsal record); the body is {"baseGeneration":<n>}. */
  verify: (backup: string | undefined) =>
    `codename backup verify ${id(backup, "backup-id")} --dry-run --from-stdin < verify.json`,
  destinationList: () => "codename backup-destination list",
  /** Checks the connection and permissions of a registered destination (empty JSON body). */
  destinationVerify: (destination: string | undefined) =>
    `echo '{}' | codename backup-destination verify ${id(destination, "destination-id")} --from-stdin`,
  policyList: () => "codename backup-policy list",
};

/** The CP restore, run on the install host as root (D-021, D-057, D-070). Rehearse with `drill`. */
export const restoreCli = {
  /** Restores the signed archive into a new database. `--drill` rehearses in the isolated one. */
  restore: (digest: string | undefined, drill: boolean) =>
    `codename-server restore --from ${digestOr(digest, "archive-digest")} --recovery-kit <file> --storage-file <file> --dsn-file <file> --postgres-tool <pg_restore-path> --scratch <dir> --db-logins-file <file>${drill ? " --drill" : ""}`,
  status: () => "codename-server restore status",
  /** Registers the checkpoint destination again on the new host (not a transfer). */
  checkpointSet: () =>
    "codename-server checkpoint destination set --backup-credential-file <file> --endpoint <origin> --bucket <bucket> --organization <org-id> --recovery-kit <file>",
  checkpointVerify: () => "codename-server checkpoint destination verify --backup-credential-file <file>",
  /** The new trust generation: the old CP is stopped, new node CA and work key. */
  trust: () =>
    "codename-server restore continue --previous-cp-stopped --recovery-key <file> --node-ca <file> --work-key <file>",
  unlock: () => "codename-server restore unlock --recovery-key <file>",
};

// SC-14 approvals: approval show|approve|deny and plan apply --approval-ref.

export const approvalCli = {
  list: cli.approvalList,
  show: (approval: string | undefined, orgId: string | undefined) =>
    `codename approval show ${id(approval, "approval-id")} --org-id ${id(orgId, "org-id")} -o json`,
  /** The CLI asks for a fresh MFA code bound to this approval and plan digest. */
  approve: (approval: string | undefined, orgId: string | undefined, digest: string | undefined) =>
    `codename approval approve ${id(approval, "approval-id")} --org-id ${id(orgId, "org-id")} ${planDigest(digest)}`,
  deny: (approval: string | undefined, orgId: string | undefined, digest: string | undefined) =>
    `codename approval deny ${id(approval, "approval-id")} --org-id ${id(orgId, "org-id")} ${planDigest(digest)}`,
  /** Applies the reviewed plan with the approved request. The apply, not the approval, starts the operation. */
  applyWithApproval: (plan: string | undefined, approval: string | undefined, digest: string | undefined) =>
    `${cli.planApply(plan, digest)} --approval-ref ${id(approval, "approval-id")}`,
};

// Org settings: secrets. `secret set KEY` reads the value from stdin (it never
// appears on a command line or in the web UI); bind and revoke are plan-apply.

/** A secret key as the CLI and API accept it: an environment variable name. */
const SECRET_KEY = /^[A-Z_][A-Z0-9_]{0,63}$/;

/** The scope flags of `secret set`: the org, plus a project and an environment when the secret has them. */
function scopeFlags(scope: CliScope): string {
  const parts = [org(scope)];
  if (scope.project !== undefined) parts.push(`--project ${id(scope.project, "project-id")}`);
  if (scope.environment !== undefined) parts.push(`--environment ${id(scope.environment, "environment-id")}`);
  return parts.join(" ");
}

export const secretCli = {
  list: (orgId: string | undefined) => `codename secret list --org ${id(orgId, "org-id")}`,
  show: (secret: string | undefined, orgId: string | undefined) =>
    `codename secret show ${id(secret, "secret-ref-id")} --org-id ${id(orgId, "org-id")} -o json`,
  /** The value goes in on stdin, so it never reaches the shell history. The purpose is one of the API's registered purposes. */
  set: (scope: CliScope, key?: string, generation = 0) =>
    `codename secret set ${key !== undefined && SECRET_KEY.test(key) ? key : "<KEY>"} ${scopeFlags(scope)} --purpose runtime --base-generation ${Number.isInteger(generation) && generation >= 0 ? generation : 0} --from-stdin --dry-run < secret.txt`,
  bind: (secret: string | undefined, scope: CliScope) =>
    `codename secret bind ${id(secret, "secret-ref-id")} --dry-run --from-stdin ${org(scope)} < bind.json`,
  reviewRevoke: (secret: SecretRef, orgId: string) => {
    const { uid, org, generation } = secret.metadata;
    if (secret.kind !== "SecretRef" || secret.status.needsReview !== true || secret.status.phase === "Decommissioned") return;
    if (!resourceId(uid) || !resourceId(org) || org !== orgId || !Number.isSafeInteger(generation) || generation < 1) return;
    return `codename secret revoke ${uid} --org ${org} --base-generation ${generation} --dry-run`;
  },
  revoke: (secret: string | undefined, scope: CliScope) =>
    `codename secret revoke ${id(secret, "secret-ref-id")} --dry-run --from-stdin ${org(scope)} < revoke.json`,
};

/** The JSON body of `secret bind`; `delivery` is `file` or `compat`. */
export function bindBody(): string {
  return '{"baseGeneration":<n>,"applicationRef":"<app-id>","service":"<service>","key":"<KEY>","version":<n>,"delivery":"file"}';
}

/** The JSON body of `secret revoke`. */
export function revokeBody(): string {
  return '{"baseGeneration":<n>}';
}

// Org settings: notifications. `notification set|test` are plan-apply commands.

export const notificationCli = {
  list: (orgId: string | undefined) => `codename notification list --org ${id(orgId, "org-id")}`,
  show: (notification: string | undefined, orgId: string | undefined) =>
    `codename notification show ${id(notification, "notification-id")} --org-id ${id(orgId, "org-id")} -o json`,
  set: (orgId: string | undefined) =>
    `codename notification set --dry-run --from-stdin --org ${id(orgId, "org-id")} < notification.json`,
  test: (notification: string | undefined, orgId: string | undefined, generation?: number) =>
    generation !== undefined && Number.isSafeInteger(generation) && generation > 0
      ? `codename notification test ${id(notification, "notification-id")} --base-generation ${generation} --dry-run --org ${id(orgId, "org-id")}`
      : `codename notification test ${id(notification, "notification-id")} --dry-run --from-stdin --org ${id(orgId, "org-id")} < test.json`,
};

/** The JSON body of `notification set`; event types look like example.codename.<area>.<event>. */
export function setBody(): string {
  return '{"name":"<name>","endpoint":"https://<host>/<path>","eventTypes":["example.codename.<event>"],"baseGeneration":<n>}';
}

/** The JSON body of `notification test`. */
export function testBody(): string {
  return '{"baseGeneration":<n>}';
}

export type NewApp = {
  name: string;
  repository: string;
  registry: { id: string; generation?: number | undefined } | { name: string };
  group: { id: string } | { name: string; server: string; edge?: string };
  digest: string;
  /** Include the digest in the declaration as well as submit and deploy. */
  pinImage?: boolean;
  port: string;
  replicas: string;
  health: string;
  hostname: string;
};

export type FirstStep = "register" | "group" | "create" | "submit" | "deploy" | "route";
type ImageApproval =
  | { action: "lookup"; command: string }
  | { action: "sign"; command: string; trustPreview: string; publish: string };

type FirstAppResult =
  | { error: "scope" | "name" | "image" | "port" | "health" | "replicas" | "digest" | "hostname" | "group" | "registry" }
  | { steps: { kind: FirstStep; command: string }[]; status: string; approval: ImageApproval };

export const portNumber = (raw: string) => /^[1-9][0-9]{0,4}$/.test(raw) && Number(raw) <= 65535;
export const isResourceName = (raw: string) => typeof raw === "string" && NAME.test(raw);
export const isHealthPath = (raw: string) => /^\/[a-zA-Z0-9._\/-]{0,1023}$/.test(raw) &&
  !raw.includes("//") && !raw.split("/").some((part) => part === "." || part === "..");
const dns = (raw: string) => raw.length <= 253 && raw.split(".").every((part) => NAME.test(part));

/** A tag-free registry host and repository. The immutable digest is selected separately. */
export function isRepository(value: string): boolean {
  if (value.length > 255) return false;
  const [authority, ...parts] = value.split("/");
  const [host, port, ...rest] = (authority ?? "").split(":");
  if (!host || !dns(host) || !parts.length || rest.length) return false;
  if (port !== undefined ? !portNumber(port) || port === "443" : !host.includes(".")) return false;
  return parts.every((part) => /^[a-z0-9]+(?:(?:[.]|_{1,2}|-+)[a-z0-9]+)*$/.test(part));
}

/** Each command previews exactly one change. The next one requires the preceding plan to have been applied. */
export function firstAppCommands(scope: CliScope, form: NewApp): FirstAppResult {
  if (!resourceId(scope.org) || !resourceId(scope.project) || !resourceId(scope.environment)) return { error: "scope" };
  if (!NAME.test(form.name)) return { error: "name" };
  if (!isRepository(form.repository)) return { error: "image" };
  if (!portNumber(form.port)) return { error: "port" };
  if (form.health && !isHealthPath(form.health)) return { error: "health" };
  if (!/^(?:[1-9][0-9]?|100)$/.test(form.replicas)) return { error: "replicas" };
  if (!DIGEST.test(form.digest) || /^sha256:0+$/.test(form.digest)) return { error: "digest" };
  const host = form.hostname;
  if (host && (!dns(host) || !host.includes(".") || /\.(?:[0-9]+|0x[0-9a-f]*)$/.test(host))) return { error: "hostname" };
  const steps: { kind: FirstStep; command: string }[] = [];
  const add = (kind: FirstStep, cmd: string, flags: string) => {
    steps.push({ kind, command: `codename ${cmd} --dry-run ${flags}` });
  };
  const { registry, group, name, repository, digest } = form;
  let registryFlag: string;
  if ("id" in registry) {
    if (!resourceId(registry.id)) return { error: "registry" };
    registryFlag = `--registry-id ${registry.id}`;
  } else {
    if (!NAME.test(registry.name)) return { error: "registry" };
    registryFlag = `--registry-name ${registry.name}`;
    add("register", `registry set --name ${registry.name} --image ${repository}`, org(scope));
  }
  let groupFlag: string;
  if ("id" in group) {
    if (!resourceId(group.id)) return { error: "group" };
    groupFlag = `--group-id ${group.id}`;
  } else {
    if (!NAME.test(group.name) || !resourceId(group.server) || (group.edge !== undefined && !resourceId(group.edge))) return { error: "group" };
    if (form.replicas !== "1") return { error: "replicas" };
    if (host && !group.edge) return { error: "group" };
    const edge = group.edge ? ` --edge-server-id ${group.edge}` : "";
    groupFlag = `--group-name ${group.name}`;
    add("group", `placement-group apply --name ${group.name} --server-id ${group.server}${edge}`, environment(scope));
  }
  const flags = environment(scope);
  const health = form.health ? ` --health-path ${form.health}` : "";
  const image = form.pinImage ? `${repository}@${digest}` : repository;
  add("create", `app create ${name} --image ${image} ${groupFlag} --port ${form.port} --replicas ${form.replicas}${health}`, flags);
  add("submit", `artifact submit --app-name ${name} ${registryFlag} --digest ${digest}`, flags);
  add("deploy", `app deploy --app-name ${name} ${registryFlag} --digest ${digest}`, flags);
  if (host) add("route", `route set --name ${name} --host ${host} --app-name ${name} ${groupFlag}`, flags);
  const approval = "id" in registry && Number.isSafeInteger(registry.generation) && (registry.generation ?? 0) > 0
    ? {
      action: "sign" as const,
      command: `codename artifact sign ${org(scope)} --registry-id ${registry.id} --registry-generation ${registry.generation}` +
        ` --image ${repository} --digest ${digest} --platform "$TARGET_PLATFORM" --ci-key-file "$CI_KEY_FILE"` +
        ' --annotation-file "$ANNOTATION_FILE" --trust-file "$TRUST_FILE" -o json',
      trustPreview: 'sudo /usr/local/bin/codename-server install oci-trust --installation "$INSTALLATION_ID"' +
        ' --trust-file "$TRUST_FILE" --sha256 "$TRUST_FILE_SHA256"',
      publish: 'oras attach --artifact-type application/vnd.codename.oci-approval.v1+json' +
        ` --annotation-file "$ANNOTATION_FILE" ${repository}@${digest}`,
    }
    : {
      action: "lookup" as const,
      command: "id" in registry
        ? `codename registry show ${org(scope)} --registry-id ${registry.id} -o json`
        : `codename registry list ${org(scope)} -o json`,
    };
  return { steps, status: `codename app status --app-name ${name} ${flags}`, approval };
}

export type RollbackTarget = { placement: string; revision: string };

/** Older servers only expose lastHealthyRevision, which is also the active revision after a healthy switch. */
export function rollbackTarget(state: {
  placementRef: string;
  activeRevision?: string;
  lastHealthyRevision?: string;
  rollbackRevision?: string;
}): RollbackTarget | undefined {
  const revision = state.rollbackRevision ?? state.lastHealthyRevision;
  if (!isUuid(state.placementRef) || !isUuid(revision) || revision === state.activeRevision) return;
  return { placement: state.placementRef, revision };
}

export type AppChange =
  | { kind: "image"; digest: string; placements?: readonly string[] }
  | { kind: "git"; commit: string; pool?: string; placements?: readonly string[] }
  | { kind: "revision"; revision: string; placements?: readonly string[] }
  | { kind: "artifact"; digest: string; registry: string; commit?: string }
  | { kind: "scale"; placement: string; replicas: string }
  | { kind: "stop"; placement: string }
  | { kind: "restart"; placement: string }
  | { kind: "restartAll" }
  | { kind: "restartService"; service: string }
  | { kind: "archive" }
  | { kind: "rollback"; placement: string; revision: string };

/** Preview only. No command is offered for incomplete, stale or untrusted operands. */
export function appChangeCommand(
  scope: CliScope,
  app: string,
  generation: number,
  change: AppChange,
): string | undefined {
  if (!resourceId(app) || !resourceId(scope.org) || !resourceId(scope.project) || !resourceId(scope.environment)) return;
  if (!Number.isSafeInteger(generation) || generation < 1) return;
  if ("placement" in change && !resourceId(change.placement)) return;
  if ("revision" in change && !resourceId(change.revision)) return;
  if ((change.kind === "git" || (change.kind === "artifact" && change.commit !== undefined)) &&
      (!change.commit || !/^[0-9a-f]{40}(?:[0-9a-f]{24})?$/.test(change.commit) || /^0+$/.test(change.commit))) return;
  const targets = "placements" in change ? change.placements : undefined;
  if (targets && (!targets.length || targets.length > 100 || !targets.every(resourceId) ||
      new Set(targets.map((uid) => uid.toLowerCase())).size !== targets.length)) return;
  const flags = targets?.map((ref) => `--placement-id ${ref} `).join("") ?? "";
  const suffix = `${flags}--base-generation ${generation} --dry-run ${environment(scope)}`;
  switch (change.kind) {
    case "image":
      if (!DIGEST.test(change.digest) || /^sha256:0+$/.test(change.digest)) return;
      return `codename app deploy ${app} --digest ${change.digest} ${suffix}`;
    case "git":
      if (change.pool !== undefined && !resourceId(change.pool)) return;
      return `codename app deploy ${app} --source-sha ${change.commit}${change.pool ? ` --build-pool-id ${change.pool}` : ""} ${suffix}`;
    case "artifact":
      if (!resourceId(change.registry) || !DIGEST.test(change.digest) || /^sha256:0+$/.test(change.digest)) return;
      return `codename artifact submit ${app} --registry-id ${change.registry} --digest ${change.digest}` +
        `${change.commit ? ` --source-sha ${change.commit}` : ""} ${suffix}`;
    case "revision":
      return `codename app deploy ${app} --revision-id ${change.revision} ${suffix}`;
    case "scale":
      if (!/^(?:[1-9][0-9]?|100)$/.test(change.replicas)) return;
      return `codename app scale ${app} --placement-id ${change.placement} --replicas ${change.replicas} ${suffix}`;
    case "stop":
      // The direct --replicas option requires a positive integer. ScalePlan
      // accepts zero via JSON for an undeployed declaration.
      return `codename app scale ${app} --dry-run --from-stdin ${environment(scope)} < scale.json`;
    case "restart":
      return `codename app restart ${app} --placement-id ${change.placement} ${suffix}`;
    case "restartAll":
      return `codename app restart ${app} --all ${suffix}`;
    case "restartService":
      if (!NAME.test(change.service)) return;
      return `codename app restart ${app} --service ${change.service} ${suffix}`;
    case "archive":
      return `codename app delete ${app} ${suffix}`;
    case "rollback":
      return `codename release rollback ${app} --placement-id ${change.placement} --revision-id ${change.revision} ${suffix}`;
  }
}
