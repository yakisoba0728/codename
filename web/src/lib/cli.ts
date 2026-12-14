// The CLI commands the screens show as next steps (docs/design/05-ux.md §3).
// The web UI is read-only, so every change is a command the operator copies.
//
// The shapes follow the CLI in internal/client/cli, which differs from some
// older examples in the design:
// - IDs are UUIDs, never names. The last path ID is the positional argument;
//   the scope comes from --org, --project and --environment.
// - Every plan-apply command (server add, app deploy, release rollback, ...)
//   reads its JSON body from stdin. --dry-run makes the plan only.
// - `plan apply` needs the plan digest in --if-match.
// - Apps are created with `spec apply`; `app deploy` needs an existing app.
//
// An ID, digest or name that does not have the expected shape becomes its
// <placeholder>, so text from the URL or an API response never reaches the
// operator's shell through a copied command.

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DIGEST = /^sha256:[0-9a-f]{64}$/;
/** A service name: a DNS label (the CLI's --service). */
const NAME = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;

export function isUuid(value: string | undefined): value is string {
  return value !== undefined && UUID.test(value);
}

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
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
  /** On the install host (a separate binary). The other required flags are in the install guide. */
  serverInit: () => "codename-server init --access <local|lan|tailscale>",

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
  /** The placement to roll back goes in the body: {"baseGeneration":<n>,"placementRef":"<placement-id>"}. */
  releaseRollback: (app: string | undefined, scope: CliScope) =>
    `codename release rollback ${id(app, "app-id")} --dry-run --from-stdin ${environment(scope)} < rollback.json`,
  appLogs: (app: string | undefined, scope: CliScope, service?: string) =>
    `codename app logs ${id(app, "app-id")} --follow${service !== undefined && NAME.test(service) ? ` --service ${service}` : ""} ${environment(scope)}`,

  // Plans, approvals and operations
  planApply: (plan?: string, digest?: string) =>
    `codename plan apply ${id(plan, "plan-id")} --if-match '"${digest !== undefined && DIGEST.test(digest) ? digest : "<digest>"}"'`,
  approvalList: (orgId: string | undefined) => `codename approval list --org-id ${id(orgId, "org-id")}`,
  operationWait: (operation: string) => `codename operation wait ${id(operation, "operation-id")}`,
  operationResolveHeld: (operation: string) =>
    `codename operation resolve-held ${id(operation, "operation-id")} --dry-run --from-stdin < resolve.json`,
};

/** The JSON body of `release rollback`, with the placement filled in when it is a UUID. */
export function rollbackBody(placement?: string): string {
  return `{"baseGeneration":<n>,"placementRef":"${id(placement, "placement-id")}"}`;
}
