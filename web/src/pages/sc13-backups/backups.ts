// Data loading and pure helpers for SC-13 (backups and restore). Backups are
// installation-scoped. A policy with a recoveryCheckpoint is a control-plane
// (CP) policy (05 §5.5); a backup belongs to the scope of its policy.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Backup, BackupDestinationSummary, BackupPolicy, Condition } from "../../api/types";

export type Scope = "cp" | "app";

/** A destination whose last successful check is older than this is shown as stale. */
export const STALE_DAYS = 7;

export interface BackupsData {
  policies: Collected<BackupPolicy>;
  backups: Collected<Backup>;
  destinations: Collected<BackupDestinationSummary>;
}

export async function loadBackups(client: ApiClient, signal: AbortSignal): Promise<BackupsData> {
  const [policies, backups, destinations] = await Promise.all([
    collectPages((pageToken) => client.get("/api/v1/backup-policies", { query: { pageSize: 100, pageToken }, signal })),
    collectPages((pageToken) => client.get("/api/v1/backups", { query: { pageSize: 100, pageToken }, signal })),
    collectPages((pageToken) =>
      client.get("/api/v1/backup-destinations", { query: { pageSize: 100, pageToken }, signal }),
    ),
  ]);
  return { policies, backups, destinations };
}

export const policyScope = (policy: BackupPolicy): Scope => (policy.spec.recoveryCheckpoint ? "cp" : "app");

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

const cpPolicyUids = (policies: readonly BackupPolicy[]): Set<string> =>
  new Set(policies.filter((p) => policyScope(p) === "cp").map((p) => p.metadata.uid));

/** Backups of one scope, newest first. A backup whose policy is not in the list is app data (never shown as CP). */
export function backupsOfScope(backups: readonly Backup[], policies: readonly BackupPolicy[], scope: Scope): Backup[] {
  const cp = cpPolicyUids(policies);
  return backups
    .filter((b) => (cp.has(b.spec.policyRef) ? "cp" : "app") === scope)
    .sort((a, b) => newestFirst(epoch(a.metadata.createdAt), epoch(b.metadata.createdAt)));
}

export const policiesOfScope = (policies: readonly BackupPolicy[], scope: Scope): BackupPolicy[] =>
  policies.filter((p) => policyScope(p) === scope).sort((a, b) => a.metadata.name.localeCompare(b.metadata.name));

/**
 * The currently verified backup with the latest verifiedAt. A failed re-verification keeps the old
 * verifiedAt, so only phase Verified counts; undefined when none is verified.
 */
export const lastVerified = (backups: readonly Backup[]): Backup | undefined =>
  latestBy(backups, (b) => b.status.verifiedAt, (b) => b.status.phase === "Verified");

/** The latest finished (completedAt) backup, verified or not. */
export const lastCompleted = (backups: readonly Backup[]): Backup | undefined =>
  latestBy(backups, (b) => b.status.completedAt);

/** The backup a CP restore may start from: a CP backup that is currently Verified and has an archive digest. */
export function restoreSource(data: BackupsData, uid: string | undefined): Backup | undefined {
  const b = data.backups.items.find((x) => x.metadata.uid === uid);
  return b !== undefined &&
    b.status.phase === "Verified" &&
    b.status.artifactDigest !== undefined &&
    cpPolicyUids(data.policies.items).has(b.spec.policyRef)
    ? b
    : undefined;
}

export type DestinationState = "verified" | "stale" | "unverified";

/** `checkedAt` is the only verification fact the API gives: none means never verified. */
export function destinationState(destination: BackupDestinationSummary, now: number): DestinationState {
  if (destination.checkedAt === undefined) return "unverified";
  const age = now - Date.parse(destination.checkedAt);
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
  return value !== undefined && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value)
    ? value
    : undefined;
}

export const policyName = (policies: readonly BackupPolicy[], uid: string): string | undefined =>
  policies.find((p) => p.metadata.uid === uid)?.metadata.name;

export const destinationName = (destinations: readonly BackupDestinationSummary[], uid: string): string | undefined =>
  destinations.find((d) => d.uid === uid)?.name;

/** The first condition that is not True: the reason a backup needs a look. */
export const problemOf = (conditions: readonly Condition[]): Condition | undefined =>
  conditions.find((c) => c.status === "False") ?? conditions.find((c) => c.status === "Unknown");
