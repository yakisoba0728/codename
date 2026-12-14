// Mock handlers for the v0.3 read-only screens: backups (SC-13). Registered
// with the route() function api.ts passes in. The demo data lives here, not
// in fixtures.ts, so screens can be built in parallel.
//
// Control-plane (CP) and app-data backups are told apart the way the screen
// does it: a policy with a recoveryCheckpoint is a CP policy (05 §5.5).
//
//   destinations  cp-backups, cp-checkpoints (verified), app-dumps (never verified), archive-old (verified 41 days ago)
//   policies      cp-daily (CP, with a checkpoint), shop-db-daily, uploads-volume-daily (Degraded)
//   backups       CP: Verified, Succeeded (not verified yet), Running, Verified (older)
//                 app: Verified, Failed, VerifyFailed
import type { Schemas } from "../../../src/api/types";
import type { RouteFn } from "../api";
import { notFound } from "../contract";
import { KINDS, uid } from "../fixtures";

type S = Schemas;
type Backup = S["Backup"];
type BackupPolicy = S["BackupPolicy"];
type Destination = S["BackupDestinationSummary"];

const API_VERSION = "codename.example/v1alpha1" as const;
const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

const dest = (n: number) => uid(KINDS.target, 0xc0 + n);
const policy = (n: number) => uid(KINDS.other, 0x40 + n);
const backup = (n: number) => uid(KINDS.other, 0x50 + n);
/** The installation itself (a CP backup's target) and the app data targets. */
const INSTALLATION = uid(KINDS.other, 0x30);

export const BACKUP_IDS = {
  cpVerified: backup(1),
  cpUnverified: backup(2),
  cpRunning: backup(3),
  cpOlder: backup(4),
  appVerified: backup(5),
  appFailed: backup(6),
  appVerifyFailed: backup(7),
} as const;

export const POLICY_IDS = { cp: policy(1), appDb: policy(2), appVolume: policy(3) } as const;
export const DESTINATION_IDS = { cp: dest(1), checkpoint: dest(2), appDumps: dest(3), archive: dest(4) } as const;

function meta(id: string, name: string, now: number, createdAgo: number, updatedAgo: number) {
  return {
    uid: id,
    name,
    generation: 2,
    resourceVersion: "7",
    createdAt: new Date(now - createdAgo).toISOString(),
    updatedAt: new Date(now - updatedAgo).toISOString(),
  };
}

function buildData(now: number): { destinations: Destination[]; policies: BackupPolicy[]; backups: Backup[] } {
  const at = (msAgo: number) => new Date(now - msAgo).toISOString();

  const destinations: Destination[] = [
    { uid: DESTINATION_IDS.cp, name: "cp-backups", bucket: "hanbit-cp-backups", prefix: "seoul/cp/", checkedAt: at(3 * HOUR) },
    { uid: DESTINATION_IDS.checkpoint, name: "cp-checkpoints", bucket: "hanbit-cp-checkpoints", prefix: "seoul/", checkedAt: at(25 * MIN) },
    { uid: DESTINATION_IDS.appDumps, name: "app-dumps", bucket: "hanbit-app-dumps" },
    { uid: DESTINATION_IDS.archive, name: "archive-old", bucket: "hanbit-archive", prefix: "2025/", checkedAt: at(41 * DAY) },
  ];

  const policies: BackupPolicy[] = [
    {
      apiVersion: API_VERSION,
      kind: "BackupPolicy",
      metadata: meta(POLICY_IDS.cp, "cp-daily", now, 90 * DAY, 4 * DAY),
      spec: {
        targetRef: INSTALLATION,
        schedule: "daily",
        destinationRef: DESTINATION_IDS.cp,
        retentionDays: 30,
        recoveryCheckpoint: { destinationRef: DESTINATION_IDS.checkpoint, credentialRef: uid(KINDS.other, 0x60) },
      },
      status: { phase: "Ready", observedGeneration: 2, conditions: [] },
    },
    {
      apiVersion: API_VERSION,
      kind: "BackupPolicy",
      metadata: meta(POLICY_IDS.appDb, "shop-db-daily", now, 40 * DAY, 2 * DAY),
      spec: { targetRef: uid(KINDS.target, 0xb1), schedule: "daily", destinationRef: DESTINATION_IDS.archive, retentionDays: 14 },
      status: { phase: "Ready", observedGeneration: 2, conditions: [] },
    },
    {
      apiVersion: API_VERSION,
      kind: "BackupPolicy",
      metadata: meta(POLICY_IDS.appVolume, "uploads-volume-daily", now, 20 * DAY, 3 * HOUR),
      spec: { targetRef: uid(KINDS.target, 0xb2), schedule: "daily", destinationRef: DESTINATION_IDS.appDumps, retentionDays: 7 },
      status: {
        phase: "Degraded",
        observedGeneration: 2,
        conditions: [
          {
            type: "DestinationVerified",
            status: "False",
            reason: "NeverVerified",
            message: "The backup destination has no successful verification.",
            lastTransitionTime: at(3 * HOUR),
          },
        ],
      },
    },
  ];

  const backups: Backup[] = [
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.cpVerified, "cp-2026-12-15", now, 6 * HOUR, 3 * HOUR),
      spec: { policyRef: POLICY_IDS.cp, targetRef: INSTALLATION },
      status: {
        phase: "Verified",
        observedGeneration: 2,
        conditions: [],
        completedAt: at(6 * HOUR),
        verifiedAt: at(3 * HOUR),
        artifactDigest: `sha256:${"a1".repeat(32)}`,
      },
    },
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.cpUnverified, "cp-2026-12-15-extra", now, 90 * MIN, 90 * MIN),
      spec: { policyRef: POLICY_IDS.cp, targetRef: INSTALLATION },
      status: {
        phase: "Succeeded",
        observedGeneration: 1,
        conditions: [],
        completedAt: at(90 * MIN),
        artifactDigest: `sha256:${"b2".repeat(32)}`,
      },
    },
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.cpRunning, "cp-2026-12-15-now", now, 4 * MIN, 1 * MIN),
      spec: { policyRef: POLICY_IDS.cp, targetRef: INSTALLATION },
      status: { phase: "Running", observedGeneration: 1, conditions: [] },
    },
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.cpOlder, "cp-2026-12-14", now, 30 * HOUR, 27 * HOUR),
      spec: { policyRef: POLICY_IDS.cp, targetRef: INSTALLATION },
      status: {
        phase: "Verified",
        observedGeneration: 2,
        conditions: [],
        completedAt: at(30 * HOUR),
        verifiedAt: at(27 * HOUR),
        artifactDigest: `sha256:${"c3".repeat(32)}`,
      },
    },
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.appVerified, "shop-db-2026-12-15", now, 8 * HOUR, 7 * HOUR),
      spec: { policyRef: POLICY_IDS.appDb, targetRef: uid(KINDS.target, 0xb1) },
      status: {
        phase: "Verified",
        observedGeneration: 2,
        conditions: [],
        completedAt: at(8 * HOUR),
        verifiedAt: at(7 * HOUR),
        artifactDigest: `sha256:${"d4".repeat(32)}`,
      },
    },
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.appFailed, "uploads-volume-2026-12-15", now, 5 * HOUR, 5 * HOUR),
      spec: { policyRef: POLICY_IDS.appVolume, targetRef: uid(KINDS.target, 0xb2) },
      status: {
        phase: "Failed",
        observedGeneration: 1,
        conditions: [
          {
            type: "Uploaded",
            status: "False",
            reason: "DestinationUnreachable",
            message: "The backup destination did not accept the upload.",
            lastTransitionTime: at(5 * HOUR),
          },
        ],
        completedAt: at(5 * HOUR),
      },
    },
    {
      apiVersion: API_VERSION,
      kind: "Backup",
      metadata: meta(BACKUP_IDS.appVerifyFailed, "shop-db-2026-12-13", now, 2 * DAY, 2 * DAY),
      spec: { policyRef: POLICY_IDS.appDb, targetRef: uid(KINDS.target, 0xb1) },
      status: {
        phase: "VerifyFailed",
        observedGeneration: 1,
        conditions: [
          {
            type: "Verified",
            status: "False",
            reason: "DigestMismatch",
            message: "The stored artifact does not match its recorded digest.",
            lastTransitionTime: at(2 * DAY - 10 * MIN),
          },
        ],
        completedAt: at(2 * DAY),
        artifactDigest: `sha256:${"e5".repeat(32)}`,
      },
    },
  ];

  return { destinations, policies, backups };
}

export function register(route: RouteFn): void {
  route("get", "/api/v1/backup-policies", "listBackupPolicy", (ctx) => ctx.page(buildData(ctx.now()).policies));
  route("get", "/api/v1/backup-policies/{backupPolicyId}", "getBackupPolicy", (ctx) => {
    const found = buildData(ctx.now()).policies.find((p) => p.metadata.uid === ctx.path.backupPolicyId);
    if (!found) throw notFound("백업 정책");
    return found;
  });
  route("get", "/api/v1/backups", "listBackup", (ctx) => ctx.page(buildData(ctx.now()).backups));
  route("get", "/api/v1/backups/{backupId}", "getBackup", (ctx) => {
    const found = buildData(ctx.now()).backups.find((b) => b.metadata.uid === ctx.path.backupId);
    if (!found) throw notFound("백업");
    return found;
  });
  route("get", "/api/v1/backup-destinations", "listBackupDestination", (ctx) => ctx.page(buildData(ctx.now()).destinations));
  route("get", "/api/v1/backup-destinations/{targetId}", "getBackupDestination", (ctx) => {
    const found = buildData(ctx.now()).destinations.find((d) => d.uid === ctx.path.targetId);
    if (!found) throw notFound("백업 대상");
    return found;
  });
}
