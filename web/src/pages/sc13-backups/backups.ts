// Data loading and pure helpers for SC-13 (backups and restore). Backups are
// installation-scoped. A policy with a recoveryCheckpoint is a control-plane
// (CP) policy (05 §5.5); a backup belongs to the scope of its policy.
import type { ApiClient } from "../../api/client";
import { ApiError, isAbortError } from "../../api/errors";
import { collectPages, type Collected } from "../../api/paging";
import type { AccessStatus, Backup, BackupDestinationSummary, BackupPolicy, Condition } from "../../api/types";
import { isUuid } from "../../lib/cli";

export type Scope = "cp" | "app";

/** A destination whose last successful check is older than this is shown as stale. */
export const STALE_DAYS = 7;

export function recoveryInProgress(access: AccessStatus): boolean {
  return access.restoreLocked === true || access.writeLockReason === "restore" ||
    access.writeLockReason === "cp-history-regressed" ||
    (access.recovery !== undefined && access.recovery.stage !== "unlocked");
}

type Inventory<T> = Collected<T> & { error?: unknown };

export interface BackupsData {
  policies: Inventory<BackupPolicy>;
  backups: Inventory<Backup>;
  destinations: Inventory<BackupDestinationSummary>;
}

/** A failed inventory must not hide the other two, or masquerade as an empty list. */
async function inventory<T>(pending: Promise<Collected<T>>, uid: (item: T) => string): Promise<Inventory<T>> {
  try {
    const page = await pending;
    const rows = new Map(page.items.map((item) => [uid(item), item]));
    return { items: [...rows.values()], complete: page.complete && rows.size === page.items.length };
  } catch (error) {
    if (isAbortError(error)) throw error;
    return { items: [], complete: false, error };
  }
}

export async function loadBackups(client: ApiClient, signal: AbortSignal): Promise<BackupsData> {
  const [policies, backups, destinations] = await Promise.all([
    inventory(collectPages<BackupPolicy>((pageToken) =>
      client.get("/api/v1/backup-policies", { query: { pageSize: 100, pageToken }, signal })), (policy) => policy.metadata.uid),
    inventory(collectPages<Backup>((pageToken) =>
      client.get("/api/v1/backups", { query: { pageSize: 100, pageToken }, signal })), (backup) => backup.metadata.uid),
    inventory(collectPages<BackupDestinationSummary>((pageToken) =>
      client.get("/api/v1/backup-destinations", { query: { pageSize: 100, pageToken }, signal })), (destination) => destination.uid),
  ]);
  return { policies, backups, destinations };
}

export async function loadBackup(client: ApiClient, id: string, signal: AbortSignal): Promise<Backup> {
  const backup = await client.get("/api/v1/backups/{backupId}", { path: { backupId: id }, signal });
  if (backup.metadata.uid.toLowerCase() !== id.toLowerCase()) throw new ApiError("protocol", 200, "Backup ID mismatch");
  return backup;
}

export function policyScope(policy: BackupPolicy): Scope {
  const installation = policy.status.conditions.some((condition) =>
    (condition.type === "ControlPlaneBackup" && condition.status === "True") ||
    (condition.type === "RecoveryEvidence" && condition.reason === "CheckpointUnconfigured"));
  return policy.spec.recoveryCheckpoint || installation ? "cp" : "app";
}

/** Epoch milliseconds of an RFC 3339 time; NaN when absent or unparseable. */
const epoch = (at: string | undefined): number => (at === undefined ? Number.NaN : Date.parse(at));

/** The backup whose `time` is latest among those passing `accept`; NaN times never win. */
function latestBy(backups: readonly Backup[], time: (b: Backup) => string | undefined, accept: (b: Backup) => boolean = () => true) {
  let best: Backup | undefined;
  let bestAt = Number.NaN;
  for (const b of backups) {
    const at = epoch(time(b));
    if (!accept(b) || Number.isNaN(at) || (best !== undefined && at <= bestAt)) continue;
    best = b;
    bestAt = at;
  }
  return best;
}

/** Descending by time, NaN last. */
const newestFirst = (a: number, b: number): number =>
  Number.isNaN(a) ? (Number.isNaN(b) ? 0 : 1) : Number.isNaN(b) ? -1 : b - a;

export function backupScope(backup: Backup, policies: readonly BackupPolicy[]): Scope | undefined {
  const policy = policies.find((p) => p.metadata.uid === backup.spec.policyRef);
  if (!policy || policy.spec.targetRef !== backup.spec.targetRef) return;
  return policyScope(policy);
}

/** An unresolved policy cannot identify an app or a CP backup. Keep those rows separate. */
export function backupsOfScope(backups: readonly Backup[], policies: readonly BackupPolicy[], scope: Scope | undefined): Backup[] {
  const byId = new Map(policies.map((policy) => [policy.metadata.uid, policy]));
  return backups
    .filter((b) => {
      const policy = byId.get(b.spec.policyRef);
      return (policy && policy.spec.targetRef === b.spec.targetRef ? policyScope(policy) : undefined) === scope;
    })
    .sort((a, b) => newestFirst(epoch(a.metadata.createdAt), epoch(b.metadata.createdAt)));
}

export const policiesOfScope = (policies: readonly BackupPolicy[], scope: Scope): BackupPolicy[] =>
  policies.filter((p) => policyScope(p) === scope).sort((a, b) => a.metadata.name.localeCompare(b.metadata.name));

/**
 * The currently verified backup with the latest verifiedAt. A failed re-verification keeps the old
 * verifiedAt, so only phase Verified counts; undefined when none is verified.
 */
export const lastVerified = (backups: readonly Backup[]): Backup | undefined =>
  latestBy(backups, (b) => b.status.verifiedAt, isCurrentlyVerified);

export const isCurrentlyVerified = (backup: Backup): boolean =>
  backup.status.phase === "Verified" && backup.status.observedGeneration === backup.metadata.generation;

/** The latest finished (completedAt) backup, verified or not. */
export const lastCompleted = (backups: readonly Backup[]): Backup | undefined =>
  latestBy(backups, (b) => b.status.completedAt, (b) => b.status.phase !== "Running");

const hasDigest = (backup: Backup): boolean =>
  /^sha256:(?!0{64}$)[a-f0-9]{64}$/.test(backup.status.artifactDigest ?? "");

/** Verification is a plan against a finished immutable artifact. */
export function canVerify(backup: Backup): boolean {
  return backup.status.phase !== "Running" && backup.status.phase !== "Failed" && hasDigest(backup) &&
    Number.isSafeInteger(backup.metadata.generation) && backup.metadata.generation > 0 && isUuid(backup.metadata.uid);
}

/** The backup a CP restore may start from: a CP backup that is currently Verified and has an archive digest. */
export function restoreSource(data: BackupsData, uid: string | undefined): Backup | undefined {
  const b = data.backups.items.find((x) => x.metadata.uid === uid);
  return b !== undefined &&
    isCurrentlyVerified(b) &&
    hasDigest(b) &&
    backupScope(b, data.policies.items) === "cp"
    ? b
    : undefined;
}

export type DestinationState = "verified" | "stale" | "unverified";

/** `checkedAt` is the only verification fact the API gives: none means never verified. */
export function destinationState(destination: BackupDestinationSummary, now: number): DestinationState {
  if (destination.checkedAt === undefined) return "unverified";
  const age = now - Date.parse(destination.checkedAt);
  if (!Number.isFinite(age) || age < 0) return "unverified";
  return age > STALE_DAYS * 86_400_000 ? "stale" : "verified";
}

export interface DestinationUse {
  /** Policies that write backups here. */
  policies: BackupPolicy[];
  /** Policies whose recovery checkpoint goes here. */
  checkpoints: BackupPolicy[];
}

export function destinationUse(destination: BackupDestinationSummary, policies: readonly BackupPolicy[]): DestinationUse {
  return {
    policies: policies.filter((p) => p.spec.destinationRef === destination.uid),
    checkpoints: policies.filter((p) => p.spec.recoveryCheckpoint?.destinationRef === destination.uid),
  };
}

/** Whether a backup's state needs a person's look (failed run or failed verification). */
export const isFailedBackup = (backup: Backup): boolean =>
  backup.status.phase === "Failed" || backup.status.phase === "VerifyFailed";

/** The UUID of `?backup=`, or undefined when absent or not a UUID. */
export function backupFromQuery(query: Readonly<Record<string, string>>): string | undefined {
  const value = query.backup;
  return isUuid(value) ? value.toLowerCase() : undefined;
}

export const policyName = (policies: readonly BackupPolicy[], uid: string): string | undefined =>
  policies.find((p) => p.metadata.uid === uid)?.metadata.name;

export const destinationName = (destinations: readonly BackupDestinationSummary[], uid: string): string | undefined =>
  destinations.find((d) => d.uid === uid)?.name;

/** The first condition that is not True: the reason a backup needs a look. */
export const problemOf = (conditions: readonly Condition[]): Condition | undefined =>
  conditions.find((c) => c.status === "False") ?? conditions.find((c) => c.status === "Unknown");
