import { act } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { json } from "../../../test/fake-fetch";
import {
  APP_ID, ENV_ID, ENV_PATH, GROUP_ID, OP_ID, ORG_ID, PROJECT_ID, SERVER_ID, TARGET_ID,
  placementGroup, secretRef, server,
} from "../../../test/fixtures";
import { enter, select } from "../../../test/plan";
import { click, renderPage, settle } from "../../../test/render";
import { TemplateSetup } from "./TemplateSetup";
import { parseDeclarations } from "./declarations";
import { currentCatalog, templateCatalog, templateCommands } from "./templateCommands";
import type { Claim } from "./dataService";

const path = { orgId: ORG_ID, projectId: PROJECT_ID, environmentId: ENV_ID };
const org = "/api/v1/organizations/" + ORG_ID;
const start = Date.parse(templateCatalog.issuedAt);
const now = start + 7_200_000;
declare const __CODENAME_TEMPLATE_SPECS__: string[];

function claim(uid: string, host: string, size: string): Claim {
  return {
    apiVersion: "codename.example/v1alpha1", kind: "VolumeClaim",
    metadata: { ...server(uid, "data", "Ready").metadata, project: PROJECT_ID, environment: ENV_ID, generation: 3 },
    spec: { size, accessMode: "ReadWriteOnce", serverRef: host },
    status: { phase: "Unknown", observedGeneration: 0, conditions: [] },
  };
}

function readySecret(uid: string, key: string, environment = ENV_ID) {
  return secretRef(uid, "input", key, { purpose: "runtime", version: 1, versionRef: SERVER_ID }, { project: PROJECT_ID, environment });
}

async function openTemplates() {
  vi.spyOn(Date, "now").mockReturnValue(now);
  const page = await renderPage(<TemplateSetup path={path} />, { routes: {
    ["GET " + org + "/placement-groups"]: json({ items: [placementGroup(GROUP_ID, "docker")] }),
    ["GET " + org + "/servers"]: json({ items: [server(SERVER_ID, "app", "Ready")] }),
    ["GET " + ENV_PATH + "/volume-claims"]: json({ items: [
      claim(TARGET_ID, SERVER_ID, "2Gi"), claim(GROUP_ID, SERVER_ID, "1Mi"), claim(ORG_ID, APP_ID, "10Gi"),
    ] }),
    ["GET " + org + "/secret-refs"]: json({ items: [
      readySecret(APP_ID, "DATABASE_URL"), readySecret(OP_ID, "APP_SECRET"), readySecret(GROUP_ID, "OTHER", TARGET_ID),
      secretRef(TARGET_ID, "legacy", "OLD", { purpose: "runtime", version: 1 }, { project: PROJECT_ID, environment: ENV_ID }),
    ] }),
  } });
  const details = page.container.querySelector("details")!;
  await act(async () => {
    details.open = true;
    details.dispatchEvent(new Event("toggle"));
  });
  await settle();
  const form = details.querySelector("form")!;
  const chooseHost = async () => {
    await click(form.querySelector('input[name="development"]')!);
    await select(form, "group", GROUP_ID);
    await select(form, "server", SERVER_ID);
  };
  expect(page.calls).toHaveLength(0);
  return { form, chooseHost, calls: page.calls };
}

afterEach(() => { vi.restoreAllMocks(); });

describe("development template guide", () => {
  it("accepts the create-only declarations checked against CLI output for every example", () => {
    const services = __CODENAME_TEMPLATE_SPECS__.map((text) => {
      const result = parseDeclarations(text);
      expect(result?.baseGenerations).toEqual({ "Application/main": 0 });
      expect(result?.documents).toHaveLength(1);
      const doc = result?.documents[0];
      if (doc?.kind !== "Application") throw new Error("Expected a template application");
      expect(doc.metadata.name).toBe("main");
      return Object.keys(doc.spec.services);
    });
    expect(services).toEqual(templateCatalog.entries.map((entry) => [entry.name]));
  });

  it("keeps the CLI content pins, scoped plan and offline output separate", () => {
    expect(templateCatalog.entries.map((item) => item.name)).toEqual(["postgresql", "uptime-kuma", "umami"]);
    expect(currentCatalog(start - 1)).toBe(false);
    expect(currentCatalog(start)).toBe(true);
    expect(currentCatalog(Date.parse(templateCatalog.expiresAt))).toBe(false);
    const input = { template: "uptime-kuma", volume: TARGET_ID } as const;
    const commands = templateCommands(path, GROUP_ID, SERVER_ID, "status", input, now);
    const entry = templateCatalog.entries.find((item) => item.name === input.template)!;
    expect(commands?.plan).toContain(`--template-digest ${entry.digest} --accept-development`);
    expect(commands?.plan).toContain(`--org-id ${ORG_ID} --project-id ${PROJECT_ID} --environment-id ${ENV_ID}`);
    expect(commands?.plan).toContain("--target-file codename-status-target.json");
    expect(commands?.apply).toEqual(commands?.plan.replace("template plan ", "template apply ") +
      ' --plan-digest "${PLAN_DIGEST:?}" --idempotency-key "${REQUEST_KEY:?}"');
    expect(commands?.apply).not.toContain("--yes");
    expect(commands?.render).toContain("--spec-file codename-status.json");
    expect(commands?.render).not.toContain("--target-file");
    expect(commands?.report).not.toContain(ORG_ID);
    for (const bad of ["--flag", "a\n", "store x", "א", "a;echo"]) {
      expect(templateCommands(path, GROUP_ID, SERVER_ID, bad, input, now)).toBeUndefined();
    }
    expect(templateCommands(path, GROUP_ID, SERVER_ID, "status", input, start - 1)).toBeUndefined();
    expect(templateCommands(path, GROUP_ID, SERVER_ID, "status", { ...input, volume: "wrong" }, now)).toBeUndefined();
    expect(templateCommands(path, GROUP_ID, SERVER_ID, "stats", { template: "umami", database: APP_ID, secret: APP_ID }, now)).toBeUndefined();
  });

  it("only includes matching claims and clears the instructions when inputs change", async () => {
    const { form, chooseHost, calls } = await openTemplates();
    await select(form, "template", "postgresql");
    expect(form.textContent).toContain("codename template show postgresql");
    expect(calls).toHaveLength(0);
    await chooseHost();
    const choices = form.querySelector<HTMLSelectElement>('select[name="volume"]')!;
    expect(Array.from(choices.options).map((item) => item.value)).toEqual(["", TARGET_ID]);
    await select(form, "volume", TARGET_ID);
    await select(form, "password", APP_ID);
    expect(form.textContent).toContain(`--password-secret-id ${APP_ID}`);
    await enter(form, "appName", "wrong name");
    expect(form.textContent).not.toContain("--accept-development");
    await enter(form, "appName", "shop");
    expect(form.textContent).toContain("codename template plan shop");
    expect(form.textContent).toContain("codename template apply shop");
    await select(form, "server", "");
    expect(form.textContent).not.toContain("codename template plan");
    expect(form.textContent).not.toContain("codename template apply");
    await select(form, "server", SERVER_ID);
    expect(form.querySelector<HTMLSelectElement>('select[name="volume"]')?.value).toBe("");
    await select(form, "template", "uptime-kuma");
    expect(form.textContent).toContain("기존 볼륨의 소유권은 변경하지 않습니다.");
    expect(form.querySelector<HTMLInputElement>('input[name="development"]')?.checked).toBe(false);
    expect(form.textContent).not.toContain("--password-secret-id");
    await chooseHost();
    await select(form, "volume", TARGET_ID);
    expect(form.textContent).toContain("codename template plan uptime-kuma");
    expect(form.querySelector('[name="password"]')).toBeNull();
    expect(calls.every((call) => call.method === "GET")).toBe(true);
  });

  it("only allows two distinct ready runtime keys from this environment for analytics", async () => {
    const { form, chooseHost, calls } = await openTemplates();
    await select(form, "template", "umami");
    expect(form.textContent).toContain("앱 내부망");
    expect(form.textContent).toContain("/api/heartbeat");
    await chooseHost();
    expect(form.querySelector('[name="volume"]')).toBeNull();
    await select(form, "database", APP_ID);
    const options = form.querySelector<HTMLSelectElement>('[name="appSecret"]')!.options;
    expect(Array.from(options).map((item) => item.value)).toEqual(["", OP_ID]);
    await select(form, "appSecret", OP_ID);
    expect(form.textContent).toContain(`--database-url-secret-id ${APP_ID} --app-secret-id ${OP_ID}`);
    await select(form, "database", OP_ID);
    expect(form.textContent).not.toContain("codename template plan");
    expect(form.querySelector<HTMLSelectElement>('[name="appSecret"]')?.value).toBe("");
    expect(calls).toHaveLength(3); // One request each for groups, hosts and runtime keys.
  });
});
