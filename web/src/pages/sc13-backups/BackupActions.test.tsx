import { describe, expect, it, vi } from "vitest";
import { json } from "../../../test/fake-fetch";
import { access, APP_ID, backup, backupDestination, backupPolicy, changePlan, ORG_ID, PROJECT_ID, secretRef, TARGET_ID } from "../../../test/fixtures";
import { enter, openPlan, select } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { CheckDestination, DestinationPlan, PolicyPlan, RunBackup, VerifyBackup } from "./BackupActions";

const storage = backupDestination(TARGET_ID, "daily", {
  bucket: "backups", generation: 8, installationRef: APP_ID, organizationRef: ORG_ID,
});
const policy = backupPolicy(PROJECT_ID, "primary", { targetRef: APP_ID, destinationRef: TARGET_ID });
policy.metadata.generation = 4;
policy.status.conditions.push({
  type: "ControlPlaneBackup", status: "True", reason: "InstallationTarget", lastTransitionTime: policy.metadata.updatedAt,
});

describe("control plane backup management", () => {
  it("edits S3 coordinates with the current generation and a backup credential version", async () => {
    const ref = secretRef(PROJECT_ID, "archive", "STORAGE", { purpose: "backup", version: 4, versionRef: APP_ID });
    const page = await renderPage(<DestinationPlan destination={storage} />, { routes: {
      ["GET /api/v1/organizations/" + ORG_ID + "/secret-refs"]: json({ items: [ref] }),
      "POST /api/v1/backup-destinations/plan": json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "endpoint", "https://s3.example.org");
    await select(form, "credential-choice", APP_ID);
    await enter(form, "prefix", "archive//old");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    await enter(form, "prefix", "archive/cp");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({
      name: "daily", endpoint: "https://s3.example.org", bucket: "backups", prefix: "archive/cp", baseGeneration: 8, credentialRef: APP_ID,
    });
  });

  it("targets the installation of the chosen destination with a bounded retention period", async () => {
    const page = await renderPage(<PolicyPlan destinations={[storage]} />, { routes: {
      "POST /api/v1/backup-policies/plan": json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "primary");
    await select(form, "destination", TARGET_ID);
    await enter(form, "retention", "366");
    expect(form.checkValidity()).toBe(false);
    await enter(form, "retention", "30");
    await submit(form);
    expect(page.calls[0]?.body).toEqual({
      name: "primary", spec: { schedule: "daily", targetRef: APP_ID, destinationRef: TARGET_ID, retentionDays: 30 }, baseGeneration: 0,
    });
  });

  it("requires the positive storage condition rather than a successful HTTP response alone", async () => {
    const reload = vi.fn();
    const page = await renderPage(<CheckDestination destination={storage} reload={reload} />, { routes: {
      ["POST /api/v1/backup-destinations/" + TARGET_ID + "/verify"]: json({
        checkedAt: "2026-12-29T00:00:00Z", conditions: [{ type: "StorageAccess", status: "False", reason: "ReadWriteProbeFailed" }],
      }),
    } });
    await click(page.container.querySelector("button")!);
    expect(reload).not.toHaveBeenCalled();
    expect(page.text()).toContain("ReadWriteProbeFailed");
    expect(page.text()).not.toContain("검증 완료");
  });

  it("uses the policy generation when starting a backup and the archive generation when verifying", async () => {
    const page = await renderPage(<RunBackup policy={policy} />, { routes: {
      "POST /api/v1/backups/plan": json(changePlan(), 201),
    } });
    await submit(await openPlan(page.container));
    expect(page.calls[0]?.body).toEqual({ policyRef: PROJECT_ID, baseGeneration: 4 });
    const row = backup(TARGET_ID, "daily", PROJECT_ID, { artifactDigest: "sha256:" + "b".repeat(64) });
    const panel = await renderPage(<VerifyBackup backup={row} />, { routes: {
      ["POST /api/v1/backups/" + TARGET_ID + "/verify/plan"]: json(changePlan(), 201),
    } });
    await submit(await openPlan(panel.container));
    expect(panel.calls[0]?.body).toEqual({ baseGeneration: 1 });
  });

  it("does not offer CP execution on a data policy, during restore or for an unfinished artifact", async () => {
    const data = backupPolicy(APP_ID, "app-data");
    const page = await renderPage(<><RunBackup policy={data} /><VerifyBackup backup={backup(TARGET_ID, "unfinished", APP_ID)} /></>,
      { routes: {} });
    expect(page.text()).toBe("");
    const locked = await renderPage(<><RunBackup policy={policy} /><DestinationPlan /></>,
      { routes: {}, context: { access: access({ restoreLocked: true }) } });
    expect(locked.text()).toBe("");
  });
});
