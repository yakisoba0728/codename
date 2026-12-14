// The CLI commands SC-14 shows (internal/client/cli: `approval show|approve|deny`,
// `plan apply --approval-ref`). Same rule as src/lib/cli.ts: an ID or digest
// that does not have the expected shape becomes its <placeholder>, so text
// from the URL or an API response never reaches the operator's shell.
import { cli, isUuid } from "@/lib/cli";

const DIGEST = /^sha256:[0-9a-f]{64}$/;

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

/** `--if-match` takes the reviewed plan digest as a strong ETag: the digest in double quotes. */
function ifMatch(digest: string | undefined): string {
  return `--if-match '"${digest !== undefined && DIGEST.test(digest) ? digest : "<digest>"}"'`;
}

export const approvalCli = {
  list: cli.approvalList,
  show: (approval: string | undefined, orgId: string | undefined) =>
    `codename approval show ${id(approval, "approval-id")} --org-id ${id(orgId, "org-id")} -o json`,
  /** The CLI asks for a fresh MFA code bound to this approval and plan digest. */
  approve: (approval: string | undefined, orgId: string | undefined, digest: string | undefined) =>
    `codename approval approve ${id(approval, "approval-id")} --org-id ${id(orgId, "org-id")} ${ifMatch(digest)}`,
  deny: (approval: string | undefined, orgId: string | undefined, digest: string | undefined) =>
    `codename approval deny ${id(approval, "approval-id")} --org-id ${id(orgId, "org-id")} ${ifMatch(digest)}`,
  /** Applies the reviewed plan with the approved request. The apply, not the approval, starts the operation. */
  applyWithApproval: (plan: string | undefined, approval: string | undefined, digest: string | undefined) =>
    `codename plan apply ${id(plan, "plan-id")} ${ifMatch(digest)} --approval-ref ${id(approval, "approval-id")}`,
};
