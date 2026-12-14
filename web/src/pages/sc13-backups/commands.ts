// The commands SC-13 shows. The web is read-only, so every change is a
// command to copy. Shapes follow internal/client/cli (the `codename` client)
// and internal/cp/bootstrap (the `codename-server` host tool).
//
// Backups are installation-scoped: no --org flags. A value that is not the
// expected shape becomes its <placeholder>, so text from an API response never
// reaches the operator's shell (same rule as src/lib/cli.ts).
import { isUuid } from "@/lib/cli";

const DIGEST = /^sha256:[0-9a-f]{64}$/;

function id(value: string | undefined, placeholder: string): string {
  return isUuid(value) ? value : `<${placeholder}>`;
}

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
    `codename-server restore --from ${digest !== undefined && DIGEST.test(digest) ? digest : "<archive-digest>"} --recovery-kit <file> --storage-file <file> --dsn-file <file> --postgres-tool <pg_restore-path> --scratch <dir> --db-logins-file <file>${drill ? " --drill" : ""}`,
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
