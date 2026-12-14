// The CLI commands SC-12 shows as next steps. Shapes follow internal/client/cli
// (route set/verify/show, tunnel connect/rotate/show; checked against the built
// `codename`): IDs are UUIDs, the last path ID is the positional argument, and
// the scope is --org/--project/--environment (plans) or --org-id/--project-id/
// --environment-id (reads, verify). Plan commands read their JSON from stdin
// and --dry-run makes the plan only; apply it with `codename plan apply`.
// An ID that is not a UUID becomes its <placeholder>, so text from the URL or an
// API response never reaches a copied command.
import { isUuid, type CliScope } from "@/lib/cli";

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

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
