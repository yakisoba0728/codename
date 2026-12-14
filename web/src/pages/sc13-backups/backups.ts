// Data loading and pure helpers for SC-13 (backups and restore). Backups are
// installation-scoped. A policy with a recoveryCheckpoint is a control-plane
// (CP) policy (05 §5.5); a backup belongs to the scope of its policy.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Condition, Schemas } from "../../api/types";

export type Backup = Schemas["Backup"];
export type BackupPolicy = Schemas["BackupPolicy"];
export type BackupDestination = Schemas["BackupDestinationSummary"];
export type Scope = "cp" | "app";

/** A destination whose last successful check is older than this is shown as stale. */
export const STALE_DAYS = 7;

export interface BackupsData {
  policies: Collected<BackupPolicy>;
  backups: Collected<Backup>;
  destinations: Collected<BackupDestination>;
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

/** Backups of one scope, newest first. A backup whose policy is not in the list is app data (never shown as CP). */
export function backupsOfScope(backups: readonly Backup[], policies: readonly BackupPolicy[], scope: Scope): Backup[] {
  const cp = new Set(policies.filter((p) => policyScope(p) === "cp").map((p) => p.metadata.uid));
  return backups
    .filter((b) => (cp.has(b.spec.policyRef) ? "cp" : "app") === scope)
    .sort((a, b) => b.metadata.createdAt.localeCompare(a.metadata.createdAt));
}

export const policiesOfScope = (policies: readonly BackupPolicy[], scope: Scope): BackupPolicy[] =>
  policies.filter((p) => policyScope(p) === scope).sort((a, b) => a.metadata.name.localeCompare(b.metadata.name));

/** The backup with the latest verifiedAt; undefined when none was verified. */
export function lastVerified(backups: readonly Backup[]): Backup | undefined {
  let best: Backup | undefined;
  for (const b of backups) {
    const at = b.status.verifiedAt;
    if (at !== undefined && (best?.status.verifiedAt === undefined || at > best.status.verifiedAt)) best = b;
  }
  return best;
}

/** The latest finished (completedAt) backup, verified or not. */
export function lastCompleted(backups: readonly Backup[]): Backup | undefined {
  let best: Backup | undefined;
  for (const b of backups) {
    const at = b.status.completedAt;
    if (at !== undefined && (best?.status.completedAt === undefined || at > best.status.completedAt)) best = b;
  }
  return best;
}

export type DestinationState = "verified" | "stale" | "unverified";

/** `checkedAt` is the only verification fact the API gives: none means never verified. */
export function destinationState(destination: BackupDestination, now: number): DestinationState {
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

export function destinationUse(destination: BackupDestination, policies: readonly BackupPolicy[]): DestinationUse {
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

export const destinationName = (destinations: readonly BackupDestination[], uid: string): string | undefined =>
  destinations.find((d) => d.uid === uid)?.name;

/** The first condition that is not True: the reason a backup needs a look. */
export const problemOf = (conditions: readonly Condition[]): Condition | undefined =>
  conditions.find((c) => c.status === "False") ?? conditions.find((c) => c.status === "Unknown");
