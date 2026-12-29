import { describe, expect, it } from "vitest";
import type { Backup, BackupDestinationSummary, BackupPolicy } from "../../api/types";
import {
  backupFromQuery,
  backupsOfScope,
  destinationState,
  destinationUse,
  lastCompleted,
  lastVerified,
  policiesOfScope,
  policyScope,
  problemOf,
  restoreSource,
  type BackupsData,
} from "./backups";
import { backup, backupPolicy } from "../../../test/fixtures";

const U = (n: number) => `00000000-0000-4000-8000-0000000000${n.toString(16).padStart(2, "0")}`;
const T = "2026-12-14T00:00:00Z";

const policyOf = (n: number, name: string, checkpoint = false, destination = U(1)): BackupPolicy =>
  backupPolicy(U(n), name, {
    targetRef: U(99),
    destinationRef: destination,
    ...(checkpoint ? { checkpoint: { destinationRef: U(2), credentialRef: U(3) } } : {}),
  });

const backupOf = (n: number, policy: number, status: Partial<Backup["status"]> = {}, createdAt = T): Backup =>
  backup(U(n), `b${n}`, U(policy), status, createdAt, U(99));

const NOW = Date.parse("2026-12-15T00:00:00Z");

describe("SC-13 helpers", () => {
  const cp = policyOf(10, "cp", true);
  const app = policyOf(11, "app");

  it("identifies an installation target even with separately configured checkpoint storage", () => {
    const policy = policyOf(12, "installation");
    policy.status.conditions.push({
      type: "ControlPlaneBackup", status: "True", reason: "InstallationTarget", lastTransitionTime: "2026-12-14T00:00:00Z",
    });
    expect(policyScope(policy)).toBe("cp");
    expect(policiesOfScope([app, policy], "app")).toEqual([app]);
  });

  it("tells CP and app policies apart by the recovery checkpoint", () => {
    expect(policyScope(cp)).toBe("cp");
    expect(policyScope(app)).toBe("app");
    expect(policiesOfScope([app, cp], "cp").map((p) => p.metadata.name)).toEqual(["cp"]);
  });

  it("orders each policy group newest first and keeps missing policies out of both verification summaries", () => {
    const backups = [
      backupOf(1, 10, {}, "2026-12-13T00:00:00Z"),
      backupOf(2, 10, {}, "2026-12-14T00:00:00Z"),
      backupOf(3, 11),
      backupOf(4, 77),
    ];
    expect(backupsOfScope(backups, [cp, app], "cp").map((b) => b.metadata.name)).toEqual(["b2", "b1"]);
    expect(backupsOfScope(backups, [cp, app], "app").map((b) => b.metadata.name)).toEqual(["b3"]);
    expect(backupsOfScope(backups, [cp, app], undefined).map((b) => b.metadata.name)).toEqual(["b4"]);
  });

  it("finds the last verified and last completed backups", () => {
    const backups = [
      backupOf(1, 10, { phase: "Verified", completedAt: "2026-12-13T00:00:00Z", verifiedAt: "2026-12-13T01:00:00Z" }),
      backupOf(2, 10, { completedAt: "2026-12-14T00:00:00Z" }),
      backupOf(3, 10, { phase: "Verified", completedAt: "2026-12-12T00:00:00Z", verifiedAt: "2026-12-12T01:00:00Z" }),
    ];
    expect(lastVerified(backups)?.metadata.name).toBe("b1");
    expect(lastCompleted(backups)?.metadata.name).toBe("b2");
    expect(lastVerified([backupOf(4, 10)])).toBeUndefined();
  });

  it("does not count a failed re-verification as the last verified backup", () => {
    const failedLater = backupOf(1, 10, { phase: "VerifyFailed", verifiedAt: "2026-12-10T00:00:00Z" });
    const verifiedEarlier = backupOf(2, 10, { phase: "Verified", verifiedAt: "2026-12-01T00:00:00Z" });
    expect(lastVerified([failedLater, verifiedEarlier])?.metadata.name).toBe("b2");
    expect(lastVerified([failedLater])).toBeUndefined();
  });

  it("compares times as instants, not strings, when fractions differ in length", () => {
    const whole = backupOf(1, 10, { phase: "Verified", verifiedAt: "2026-12-14T00:00:03Z", completedAt: "2026-12-14T00:00:03Z" });
    const fraction = backupOf(2, 10, { phase: "Verified", verifiedAt: "2026-12-14T00:00:03.5Z", completedAt: "2026-12-14T00:00:03.5Z" });
    expect(lastVerified([fraction, whole])?.metadata.name).toBe("b2");
    expect(lastCompleted([fraction, whole])?.metadata.name).toBe("b2");
    const older = backupOf(3, 10, {}, "2026-12-14T00:00:03Z");
    const newer = backupOf(4, 10, {}, "2026-12-14T00:00:03.5Z");
    expect(backupsOfScope([older, newer], [cp], "cp").map((b) => b.metadata.name)).toEqual(["b4", "b3"]);
  });

  it("allows a CP restore only from a verified CP backup that has a digest", () => {
    const digest = `sha256:${"ab".repeat(32)}`;
    const items = [
      backupOf(1, 11, { phase: "Verified", artifactDigest: digest }),
      backupOf(2, 10, { phase: "Failed", artifactDigest: digest }),
      backupOf(3, 10, { phase: "VerifyFailed", artifactDigest: digest }),
      backupOf(4, 10, { phase: "Running" }),
      backupOf(5, 10, { phase: "Verified" }),
      backupOf(6, 10, { phase: "Verified", artifactDigest: digest }),
      backupOf(7, 10, { phase: "Verified", artifactDigest: "invalid" }),
      backupOf(8, 10, { phase: "Verified", artifactDigest: `sha256:${"0".repeat(64)}` }),
      backupOf(9, 10, { phase: "Verified", artifactDigest: digest, observedGeneration: 0 }),
      backup(U(10), "other-target", U(10), { phase: "Verified", artifactDigest: digest }, T, U(98)),
    ];
    const data: BackupsData = {
      policies: { items: [cp, app], complete: true },
      backups: { items, complete: true },
      destinations: { items: [], complete: true },
    };
    for (const n of [1, 2, 3, 4, 5, 7, 8, 9, 10]) expect(restoreSource(data, U(n))).toBeUndefined();
    expect(restoreSource(data, undefined)).toBeUndefined();
    expect(restoreSource(data, U(6))?.metadata.name).toBe("b6");
  });

  it("derives the destination state from checkedAt alone", () => {
    const d = (checkedAt?: string): BackupDestinationSummary => ({ uid: U(1), name: "d", bucket: "b", ...(checkedAt ? { checkedAt } : {}) });
    expect(destinationState(d(), NOW)).toBe("unverified");
    expect(destinationState(d("2026-12-14T00:00:00Z"), NOW)).toBe("verified");
    expect(destinationState(d("2026-12-01T00:00:00Z"), NOW)).toBe("stale");
    expect(destinationState(d("invalid"), NOW)).toBe("unverified");
    expect(destinationState(d("2026-12-16T00:00:00Z"), NOW)).toBe("unverified");
    expect(destinationState(d("2026-12-08T00:00:00Z"), NOW)).toBe("verified");
  });

  it("lists which policies write to a destination and which use it as checkpoint", () => {
    const use = destinationUse({ uid: U(2), name: "cps", bucket: "b" }, [cp, app]);
    expect(use.checkpoints.map((p) => p.metadata.name)).toEqual(["cp"]);
    expect(use.policies).toEqual([]);
  });

  it("reads only a UUID from ?backup and picks the first failing condition", () => {
    expect(backupFromQuery({ backup: U(5) })).toBe(U(5));
    expect(backupFromQuery({ backup: "x; rm -rf /" })).toBeUndefined();
    expect(backupFromQuery({})).toBeUndefined();
    const cond = (type: string, status: "True" | "False" | "Unknown") => ({ type, status, reason: "r", lastTransitionTime: T });
    expect(problemOf([cond("A", "True"), cond("B", "False")])?.type).toBe("B");
    expect(problemOf([cond("A", "True")])).toBeUndefined();
  });
});
