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
} from "./backups";
import { backupCli, restoreCli } from "./commands";

const U = (n: number) => `00000000-0000-4000-8000-0000000000${n.toString(16).padStart(2, "0")}`;
const T = "2026-12-14T00:00:00Z";

function policyOf(n: number, name: string, checkpoint = false, destination = U(1)): BackupPolicy {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "BackupPolicy",
    metadata: { uid: U(n), name, generation: 1, resourceVersion: "1", createdAt: T, updatedAt: T },
    spec: {
      targetRef: U(99),
      schedule: "daily",
      destinationRef: destination,
      retentionDays: 7,
      ...(checkpoint ? { recoveryCheckpoint: { destinationRef: U(2), credentialRef: U(3) } } : {}),
    },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

function backupOf(n: number, policy: number, status: Partial<Backup["status"]> = {}, createdAt = T): Backup {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Backup",
    metadata: { uid: U(n), name: `b${n}`, generation: 1, resourceVersion: "1", createdAt, updatedAt: createdAt },
    spec: { policyRef: U(policy), targetRef: U(99) },
    status: { phase: "Succeeded", observedGeneration: 1, conditions: [], ...status },
  };
}

const NOW = Date.parse("2026-12-15T00:00:00Z");

describe("SC-13 helpers", () => {
  const cp = policyOf(10, "cp", true);
  const app = policyOf(11, "app");

  it("tells CP and app policies apart by the recovery checkpoint", () => {
    expect(policyScope(cp)).toBe("cp");
    expect(policyScope(app)).toBe("app");
    expect(policiesOfScope([app, cp], "cp").map((p) => p.metadata.name)).toEqual(["cp"]);
  });

  it("keeps a backup in its policy's group, newest first, and never shows an unknown policy as CP", () => {
    const backups = [
      backupOf(1, 10, {}, "2026-12-13T00:00:00Z"),
      backupOf(2, 10, {}, "2026-12-14T00:00:00Z"),
      backupOf(3, 11),
      backupOf(4, 77),
    ];
    expect(backupsOfScope(backups, [cp, app], "cp").map((b) => b.metadata.name)).toEqual(["b2", "b1"]);
    expect(backupsOfScope(backups, [cp, app], "app").map((b) => b.metadata.name).sort()).toEqual(["b3", "b4"]);
  });

  it("finds the last verified and last completed backups", () => {
    const backups = [
      backupOf(1, 10, { completedAt: "2026-12-13T00:00:00Z", verifiedAt: "2026-12-13T01:00:00Z" }),
      backupOf(2, 10, { completedAt: "2026-12-14T00:00:00Z" }),
      backupOf(3, 10, { completedAt: "2026-12-12T00:00:00Z", verifiedAt: "2026-12-12T01:00:00Z" }),
    ];
    expect(lastVerified(backups)?.metadata.name).toBe("b1");
    expect(lastCompleted(backups)?.metadata.name).toBe("b2");
    expect(lastVerified([backupOf(4, 10)])).toBeUndefined();
  });

  it("derives the destination state from checkedAt alone", () => {
    const d = (checkedAt?: string): BackupDestinationSummary => ({ uid: U(1), name: "d", bucket: "b", ...(checkedAt ? { checkedAt } : {}) });
    expect(destinationState(d(), NOW)).toBe("unverified");
    expect(destinationState(d("2026-12-14T00:00:00Z"), NOW)).toBe("verified");
    expect(destinationState(d("2026-12-01T00:00:00Z"), NOW)).toBe("stale");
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

describe("SC-13 commands", () => {
  it("builds client commands with placeholders for malformed IDs", () => {
    expect(backupCli.show(U(5))).toBe(`codename backup show ${U(5)}`);
    expect(backupCli.show("x; rm -rf /")).toBe("codename backup show <backup-id>");
    expect(backupCli.verify(U(5))).toBe(`codename backup verify ${U(5)} --dry-run --from-stdin < verify.json`);
    expect(backupCli.destinationVerify(U(6))).toBe(`echo '{}' | codename backup-destination verify ${U(6)} --from-stdin`);
  });

  it("builds the host restore commands and fills only a well-formed digest", () => {
    const digest = `sha256:${"ab".repeat(32)}`;
    expect(restoreCli.restore(digest, false)).toContain(`--from ${digest} `);
    expect(restoreCli.restore(digest, true)).toMatch(/ --drill$/);
    expect(restoreCli.restore("sha256:zz; id", false)).toContain("--from <archive-digest> ");
    expect(restoreCli.trust()).toContain("--previous-cp-stopped");
    expect(restoreCli.unlock()).toBe("codename-server restore unlock --recovery-key <file>");
  });
});
