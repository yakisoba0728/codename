import { act } from "react";
import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import {
  access, application, APP_ID, environment, ENV_ID, ENV_PATH, GROUP_ID, org, ORG_ID,
  project, PROJECT_ID, SERVER_ID, server, TARGET_ID,
} from "../../../test/fixtures";
import { click, renderPage, settle, typeInto } from "../../../test/render";
import { postgresPlan, type Claim } from "../sc02-projects/dataService";
import { BackupsPage } from "./BackupsPage";
import { nodeCommands, sourceForClaim, validJobName, validUTC, writerClaims, type JobSettings } from "./nodeBackups";
import { WorkloadBackupGuide } from "./WorkloadBackupGuide";

const claim: Claim = {
  apiVersion: "codename.example/v1alpha1", kind: "VolumeClaim",
  metadata: { ...server(TARGET_ID, "data", "Ready").metadata, project: PROJECT_ID, environment: ENV_ID },
  spec: { size: "10Gi", accessMode: "ReadWriteOnce", serverRef: SERVER_ID },
  status: { phase: "Unknown", observedGeneration: 0, conditions: [] },
};
const password = "00000000-0000-4000-8000-000000000f91";
const settings: JobSettings = { kind: "postgresql", name: "daily", at: "02:30", remote: true };
const ids = { environment: ENV_ID, application: APP_ID, claim: TARGET_ID };

function database() {
  const app = application();
  app.spec = postgresPlan(app.metadata.name, claim, GROUP_ID, password).documents[0]!.spec as typeof app.spec;
  return app;
}

function files() {
  return application({}, {
    services: { files: { type: "worker", availability: "stateful", volumes: [{ claimRef: TARGET_ID, mountPath: "/data" }] } },
    placements: [{ name: "files", service: "files", replicas: 1, groupRef: GROUP_ID, scheduling: { serverRef: SERVER_ID } }],
  });
}

async function choose(container: HTMLElement, name: string, value: string) {
  const field = container.querySelector<HTMLSelectElement>(`select[name=${name}]`)!;
  await act(async () => {
    field.value = value;
    expect(field.value).toBe(value);
    field.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await settle();
}

describe("node workload backup commands", () => {
  it("builds a fixed-path, approved schedule and a separate new-target restore", () => {
    const commands = nodeCommands(settings, ids)!;
    expect(commands.review).toContain("--job-dir /var/lib/codename-workload-backups/job-daily/schedule --at 02:30");
    expect(commands.review).toContain(`--kind postgresql --environment-id ${ENV_ID} --application-id ${APP_ID} --claim-id ${TARGET_ID} --database postgres`);
    expect(commands.review).toContain("--credential-file /var/lib/codename-workload-backups/job-daily/s3/credentials.json --dry-run");
    expect(commands.approve).toBe(commands.review.replace("--dry-run", '--confirm-plan "$SCHEDULE_PLAN"'));
    expect(commands.run).toBe("codename-agent backup run --job-dir /var/lib/codename-workload-backups/job-daily/schedule");
    expect(commands.download).toContain('download --directory "$FRESH_STORE"');
    expect(commands.download).toContain('--id "$ARCHIVE_ID" --destination-digest "$DESTINATION_DIGEST"');
    expect(commands.restoreReview).toContain('--new-database "$NEW_DATABASE" --dry-run');
    expect(commands.restore).toContain('--confirm-plan "$RESTORE_PLAN"');
    expect(commands.restore).not.toContain("--database postgres");
    expect(commands.review + commands.run + commands.approve).not.toContain("--recovery-file");
    expect(commands.enable).toBe("sudo systemctl enable --now codename-workload-backup@daily.timer");
  });

  it("rejects malformed instance names, times and non-ID command arguments", () => {
    for (const name of ["", "../pg", "X", "d\n", "d;", "d%u", "db one", "1", "a".repeat(33)]) {
      expect(validJobName(name)).toBe(false);
      expect(nodeCommands({ ...settings, name })).toBeUndefined();
    }
    for (const at of ["24:00", "00:60", "7:00", "12:00:00", "01:00 "]) {
      expect(validUTC(at)).toBe(false);
      expect(nodeCommands({ ...settings, at })).toBeUndefined();
    }
    for (const key of ["environment", "application", "claim"]) {
      expect(nodeCommands(settings, { ...ids, [key]: "app name" })).toBeUndefined();
    }
    expect(validUTC("23:59")).toBe(true);
    expect(validJobName("pg-east-2")).toBe(true);
  });

  it("matches the writer host and scope and never falls back to file capture for PostgreSQL", () => {
    const pg = database();
    expect(sourceForClaim(pg, claim, "postgresql")).toEqual(ids);
    expect(writerClaims(pg, "volume")).toEqual([]);
    pg.spec.services.postgresql!.ports = [];
    expect(writerClaims(pg, "postgresql")).toEqual([]);
    expect(writerClaims(pg, "volume")).toEqual([]);
    const app = files();
    expect(sourceForClaim(app, claim, "volume")).toEqual(ids);
    expect(sourceForClaim(app, { ...claim, spec: { ...claim.spec, serverRef: APP_ID } }, "volume")).toBeUndefined();
    for (const key of ["org", "project", "environment"]) {
      const other = { ...claim, metadata: { ...claim.metadata, [key]: APP_ID } };
      expect(sourceForClaim(app, other, "volume")).toBeUndefined();
    }
    const service = app.spec.services.files!;
    service.ports = [{ name: "db", protocol: "tcp", port: 5432 }];
    expect(writerClaims(app, "volume")).toEqual([]);
    service.ports = [];
    service.volumes![0]!.readOnly = true;
    expect(writerClaims(app, "volume")).toEqual([]);
    service.volumes![0]!.readOnly = false;
    service.volumes!.push({ claimRef: TARGET_ID, mountPath: "/also" });
    expect(writerClaims(app, "volume")).toEqual([]);
  });
});

describe("node backup guidance in SC-13", () => {
  it("works with no control plane policies and never schedules or transfers from the page", async () => {
    const page = await renderPage(<BackupsPage params={{}} query={{}} />, { routes: {
      "GET /api/v1/backup-policies": json({ items: [] }),
      "GET /api/v1/backups": json({ items: [] }),
      "GET /api/v1/backup-destinations": json({ items: [] }),
    } });
    expect(page.text()).toContain("컨트롤 플레인 정책은 앱의 PostgreSQL과 볼륨을 백업하지 않습니다");
    expect(page.text()).not.toContain("codename-agent backup");
    const guide = page.container.querySelector<HTMLElement>("aside")!;
    await click(guide.querySelector("button")!);
    expect(page.text()).toContain('codename-agent backup --help');
    expect(page.text()).toContain('--claim-id "$CLAIM_ID" --database postgres --local-only --dry-run');
    expect(page.text()).not.toContain("--credential-file");
    await choose(guide, "nodeStorage", "s3");
    await choose(guide, "nodeKind", "volume");
    await typeInto(guide.querySelector("input[name=nodeJob]")!, "data-4");
    expect(page.text()).toContain("codename-server workload-archive inspect");
    expect(page.text()).toContain("job-data-4/schedule");
    expect(page.text()).toContain("운영 DB 파일에는 사용하지 마세요");
    expect(page.text()).not.toContain("--database postgres");
    await choose(guide, "nodeStep", "restore");
    expect(page.text()).toContain('download --directory "$FRESH_STORE"');
    expect(page.text()).toContain('--new-claim-id "$NEW_CLAIM_ID"');
    expect(page.text()).not.toContain("--new-database");
    await choose(guide, "nodeStep", "run");
    expect(page.text()).toContain("lastSuccess");
    expect(page.text()).toContain("pendingCount");
    expect(page.text()).toContain("backup status --job-dir /var/lib/codename-workload-backups/job-data-4/schedule --pending");
    expect(page.text()).toContain("backup run --job-dir /var/lib/codename-workload-backups/job-data-4/schedule");
    expect(page.text()).not.toContain("--credential-file");
    await typeInto(guide.querySelector("input[name=nodeJob]")!, "../bad");
    expect(page.text()).not.toContain("backup run --job-dir");
    expect(page.calls).toHaveLength(3);
    expect(page.calls.every((call) => call.method === "GET")).toBe(true);
  });

  it("loads only the chosen organization on demand and never copies app config or secrets", async () => {
    const projects = "/api/v1/organizations/" + ORG_ID + "/projects";
    const page = await renderPage(<WorkloadBackupGuide />, { routes: {
      ["GET " + projects]: json({ items: [project(PROJECT_ID, "project")] }),
      [`GET ${projects}/${PROJECT_ID}/environments`]: json({ items: [environment(ENV_ID, "production", PROJECT_ID)] }),
      ["GET " + ENV_PATH + "/applications"]: json({ items: [database()] }),
      ["GET " + ENV_PATH + "/volume-claims"]: json({ items: [claim] }),
    } });
    const { container } = page;
    await click(container.querySelector("button")!);
    expect(page.calls).toHaveLength(0);
    await click(container.querySelector("input[name=nodeLookup]")!);
    expect(page.text()).not.toContain("--application-id");
    await choose(container, "project", PROJECT_ID);
    await choose(container, "environment", ENV_ID);
    await choose(container, "application", APP_ID);
    expect(page.text()).toContain(`--environment-id ${ENV_ID} --application-id ${APP_ID} --claim-id ${TARGET_ID}`);
    expect(page.text()).toContain(SERVER_ID);
    expect(page.text()).not.toContain(password);
    expect(page.text()).not.toContain("POSTGRES_PASSWORD");
    expect(page.calls).toHaveLength(4);
    expect(page.calls.every((call) => call.method === "GET")).toBe(true);
    await choose(container, "project", "");
    expect(page.text()).not.toContain(APP_ID);
    expect(page.text()).not.toContain("--application-id");
  });

  it("withholds actions during recovery and from project readers", async () => {
    const locked = await renderPage(<WorkloadBackupGuide />, { routes: {}, context: { access: access({ restoreLocked: true }) } });
    expect(locked.container.querySelector("button")).toBeNull();
    const reader = org(ORG_ID, "shared");
    reader.status.membershipRole = "member";
    const page = await renderPage(<WorkloadBackupGuide />, { routes: {}, context: { currentOrg: reader } });
    expect(page.text()).toBe("");
    expect(page.calls).toHaveLength(0);
  });
});
