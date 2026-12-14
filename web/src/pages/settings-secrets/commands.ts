// CLI commands the secrets screen shows (write-only flows, docs/design/05-ux.md §9).
// The shapes follow internal/client/cli: `secret set KEY` reads the value from
// stdin (it never appears on a command line or in the web UI), and bind and
// revoke are plan-apply commands with a JSON body. Values that are not an
// ID or a secret key become a <placeholder>, as in src/lib/cli.ts.
import { isUuid, type CliScope } from "@/lib/cli";

/** A secret key as the CLI and API accept it: an environment variable name. */
const SECRET_KEY = /^[A-Z_][A-Z0-9_]{0,63}$/;

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

function org(scope: CliScope): string {
  return `--org ${id(scope.org, "org-id")}`;
}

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
