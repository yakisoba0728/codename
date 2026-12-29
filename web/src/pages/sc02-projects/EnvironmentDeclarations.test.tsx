import { act } from "react";
import { describe, expect, it } from "vitest";
import { json, type Reply } from "../../../test/fake-fetch";
import { changePlan, ENV_ID, ENV_PATH, ORG_ID, PROJECT_ID, SERVER_ID, TARGET_ID } from "../../../test/fixtures";
import { closePlan, openPlan } from "../../../test/plan";
import { click, renderPage, settle, submit } from "../../../test/render";
import { EnvironmentDeclarations } from "./EnvironmentDeclarations";
import { bundleForImport, maxSpecBytes, parseDeclarations } from "./declarations";

const path = { orgId: ORG_ID, projectId: PROJECT_ID, environmentId: ENV_ID };
const apiVersion = "codename.example/v1alpha1";
it("compares both bundle sections and keeps the legacy document list stable when reimporting", () => {
  const group = { apiVersion, kind: "PreviewGroup", metadata: { name: "review" }, spec: {
    applicationRef: TARGET_ID, sourceRef: SERVER_ID, placementGroupRef: ORG_ID, variablesEnvironmentRef: ENV_ID,
    ttlSeconds: 3600, maxActive: 2, enabled: true,
  } };
  const exported = { documents: [claim], requiredSecretKeys: [], previewGroups: [group] };
  const parsed = parseDeclarations(JSON.stringify(exported));
  expect(parsed?.documents).toEqual([claim, group]);
  expect(bundleForImport(parsed!.documents, [])).toEqual(exported);
  expect(parseDeclarations(JSON.stringify({ documents: [group] }))?.documents).toEqual([group]);
  for (const invalid of [
    { ...exported, documents: [group] }, { ...exported, previewGroups: [] },
    { ...exported, previewGroups: [group, group] }, { ...exported, previewGroups: [claim] },
    { ...exported, requiredSecretKeys: undefined },
    { ...exported, previewGroups: Array.from({ length: 50 }, (_, n) => ({ ...group, metadata: { name: "pr-" + n } })) },
  ]) expect(parseDeclarations(JSON.stringify(invalid))).toBeUndefined();
});
const claim = { apiVersion, kind: "VolumeClaim", metadata: { name: "data" },
  spec: { serverRef: SERVER_ID, accessMode: "ReadWriteOnce", size: "2Gi" } };
const secret = { apiVersion, kind: "SecretRef", metadata: { name: TARGET_ID }, spec: { key: "POSTGRES_PASSWORD" } };
const file = { documents: [claim] };
const bundle = { documents: [claim, secret], requiredSecretKeys: ["POSTGRES_PASSWORD"] };
const baseGenerations = { "VolumeClaim/data": 2 };
const diff = [{ path: "/VolumeClaim/data", change: "replace" }];
const validate = "POST " + ENV_PATH + "/spec/validate";
const compare = "POST " + ENV_PATH + "/spec/diff";
const valid = () => json({ valid: true, errors: [] });
const getButton = (parent: Element, label: string) => Array.from(parent.querySelectorAll("button")).find((b) => b.textContent === label)!;

async function pageWith(routes: Record<string, Reply>) {
  const page = await renderPage(<EnvironmentDeclarations path={path} />, { routes });
  const details = page.container.querySelector("details")!;
  const toggle = async (open: boolean) => {
    await act(async () => {
      details.open = open;
      details.dispatchEvent(new Event("toggle"));
    });
    await settle();
  };
  await toggle(true);
  const attach = async (value: unknown) => {
    const input = page.container.querySelector("input")!;
    await act(async () => {
      Object.defineProperty(input, "files", { value: [new File([JSON.stringify(value)], "env.json")], configurable: true });
      input.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await settle();
  };
  const preview = async (value: unknown) => {
    await attach(value);
    await click(getButton(page.container, "현재 환경과 비교"));
  };
  return { ...page, attach, preview, toggle };
}

describe("environment declarations", () => {
  it("rejects duplicate documents or properties, overflows, unknown top-level fields and unsafe variable values", () => {
    expect(parseDeclarations(JSON.stringify(bundle))).toMatchObject(bundle);
    const application = (env: object) => ({ apiVersion, kind: "Application", metadata: { name: "web" }, spec: { services: { web: { env } } } });
    for (const value of [
      { documents: [claim, claim] }, { documents: [claim], referenceMap: [] }, { documents: [{ ...secret, spec: { ...secret.spec, value: "x" } }] },
      { ...file, baseGenerations: { "VolumeClaim/data": 1.5 } }, { ...file, baseGenerations: { "VolumeClaim/data": 2 ** 55 } },
      { documents: [application({ AUTH: "example" })] }, { documents: [application({ USER: "https://untrusted.example" })] },
      { documents: [application({ KEY: { secretRef: "not-an-id" } })] },
      { documents: Array.from({ length: 51 }, (_, i) => ({ ...claim, metadata: { name: "disk-" + i } })) },
    ]) expect(parseDeclarations(JSON.stringify(value))).toBeUndefined();
    expect(parseDeclarations(JSON.stringify(file).replace('"name":', '"na\\u006de":"other","name":'))).toBeUndefined();
    expect(parseDeclarations(JSON.stringify(file) + " ".repeat(maxSpecBytes))).toBeUndefined();
  });

  it("makes no requests on open or selection and clears a reviewed change when the file changes", async () => {
    const page = await pageWith({ [validate]: valid, [compare]: json({ diff, baseGenerations }) });
    await page.attach(file);
    expect(page.calls).toHaveLength(0);
    await click(getButton(page.container, "현재 환경과 비교"));
    expect(page.calls.map((r) => r.body)).toEqual([file, file]);
    expect(page.container.textContent).toContain("VolumeClaim/data");
    await page.attach({ documents: [] });
    expect(page.container.textContent).not.toContain("가져오기 계획");
    await click(getButton(page.container, "현재 환경과 비교"));
    expect(page.calls).toHaveLength(2);
    expect(page.container.textContent).toContain("파일 크기");
  });

  it("reports validation errors without displaying private server details or planning", async () => {
    const page = await pageWith({ [validate]: json({ valid: false, errors: [{ path: "/documents/0", code: "E-REQ-006", detail: "dont-print" }] }) });
    await page.preview(file);
    expect(page.calls).toHaveLength(1);
    expect(page.container.textContent).toContain("E-REQ-006");
    expect(page.container.textContent).not.toContain("dont-print");
    expect(page.container.textContent).not.toContain("가져오기 계획");
  });

  it.each([
    [{ ...file, baseGenerations: { "VolumeClaim/data": 1 } }, { diff, baseGenerations }, "기준 세대"],
    [file, { diff: [], baseGenerations }, "일치합니다"],
    [file, { diff, baseGenerations: {} }, ""],
    [file, { diff: [{ path: "/VolumeClaim/other", change: "add" }], baseGenerations }, ""],
  ] as const)("refuses stale, empty or inconsistent comparisons %#", async (input, result, content) => {
    const page = await pageWith({ [validate]: valid, [compare]: json(result) });
    await page.preview(input);
    expect(page.calls).toHaveLength(2);
    expect(page.container.textContent).toContain(content);
    expect(page.container.textContent).not.toContain("가져오기 계획");
  });

  it.each([false, true])("plans only explicitly confirmed declarations with reviewed generations (bundle %s)", async (isBundle) => {
    const endpoint = "POST " + ENV_PATH + (isBundle ? "/imports/bundle/plan" : "/spec/plan");
    const base = isBundle ? { ...baseGenerations, "SecretRef/POSTGRES_PASSWORD": 1 } : baseGenerations;
    const page = await pageWith({ [validate]: valid, [compare]: json({ diff, baseGenerations: base }), [endpoint]: json(changePlan(), 201) });
    await page.preview(isBundle ? bundle : file);
    const form = await openPlan(page.container, "가져오기 계획");
    await submit(form);
    expect(page.calls).toHaveLength(2);
    await click(form.querySelector("input")!);
    await submit(form);
    expect(page.calls).toHaveLength(3);
    expect(page.calls.at(-1)?.body).toEqual({ ...(isBundle ? { bundle } : file), baseGenerations: base });
    expect(page.calls.at(-1)?.headers["idempotency-key"]).toBeTruthy();
    if (form.isConnected) await closePlan(form);
  });

  it("offers a local JSON attachment only after explicit export and removes it on collapse", async () => {
    const page = await pageWith({ ["GET " + ENV_PATH + "/spec/export"]: json(bundle) });
    expect(page.calls).toHaveLength(0);
    await click(getButton(page.container, "현재 설정 내보내기"));
    const attachment = page.container.querySelector("a");
    expect(attachment?.getAttribute("download")).toBe("environment-" + ENV_ID + ".json");
    expect(attachment?.getAttribute("href")).toMatch(/^blob:/);
    await page.toggle(false);
    expect(page.container.querySelector("a")).toBeNull();
  });
});
