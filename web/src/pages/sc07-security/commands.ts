// The CLI commands SC-07 shows (token management, audit, access status).
// Shapes follow internal/client/cli (token list/create/revoke, audit list,
// status, ai disable). Values that do not have the expected shape become a
// <placeholder>, so text from the URL or an API response never reaches the
// operator's shell through a copied command. The same approach as src/lib/cli.ts.
import { isUuid } from "@/lib/cli";

/** An audit action filter value: an operation ID (the API's pattern), safe to paste unquoted into a shell. */
const ACTION = /^[a-z][A-Za-z0-9]{1,63}$/;
/** An RFC 3339 timestamp: the CLI rejects a plain date for --from and --until. */
const WHEN = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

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
