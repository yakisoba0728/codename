import { describe, expect, it } from "vitest";
import type { Application, Schemas } from "@/api/types";
import { APP_ID, ENV_ID, ORG_ID, PROJECT_ID, GROUP_ID, OP_ID, REV_NEW, REV_OLD, SERVER_ID, application } from "../../../test/fixtures";
import { renderPage } from "../../../test/render";
import { previewPlan, supportsPreviews } from "./previews";
import { PullRequestPreviews } from "./PullRequestPreviews";

const scope = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
const limits = { placementGroupRef: REV_NEW, variablesEnvironmentRef: REV_OLD, maxActive: 5, ttlSeconds: 3600 };
const spec = { ...limits, sourceRef: OP_ID, applicationRef: APP_ID, enabled: true };
const group: Schemas["PreviewGroupStatus"] = { uid: SERVER_ID, generation: 6, spec, candidates: [
  { number: 9, phase: "active", generation: 2, headSha: "d".repeat(40), expiresAt: "2027-01-03T12:01:00Z" },
  { number: 4, phase: "retired", generation: 1, reason: "expired" },
] };

function template(previewGroup?: Schemas["PreviewGroupStatus"]): Application {
  const app = application({ previewGroup });
  app.spec.source!.git!.sourceRef = OP_ID;
  app.spec.build!.registryRef = SERVER_ID;
  delete app.spec.services.worker;
  app.spec.placements.splice(1);
  return app;
}

describe("GitHub PR preview controls", () => {
  it("submits a generation-bound declaration with references only", () => {
    const body = previewPlan(template(), scope, limits);
    expect(body).toEqual({
      documents: [{ apiVersion: "codename.example/v1alpha1", kind: "PreviewGroup", metadata: { name: "api" }, spec }],
      baseGenerations: { "PreviewGroup/api": 0 },
    });
    expect(previewPlan(template(), scope, { ...limits, autoDeploy: true })?.documents[0]?.spec).toEqual({ ...spec, autoDeploy: true });
    expect(previewPlan(template(group), scope, { ...limits, autoDeploy: true, maxActive: 2 })).toBeUndefined();
    expect(JSON.stringify(body)).not.toMatch(/prod|secretRef|MODE/);
  });
  it("excludes mismatched scopes, existing bindings, build secrets and invalid limits", () => {
    const app = template();
    expect(previewPlan(app, { ...scope, app: OP_ID }, limits)).toBeUndefined();
    for (const change of [{ placementGroupRef: GROUP_ID }, { variablesEnvironmentRef: ENV_ID },
      { maxActive: 0 }, { maxActive: 101 }, { maxActive: 1.1 }, { ttlSeconds: 0 }, { ttlSeconds: 2592001 }]) {
      expect(previewPlan(app, scope, { ...limits, ...change })).toBeUndefined();
    }
    app.spec.build!.secrets = [REV_OLD];
    expect(supportsPreviews(app)).toBe(false);
    expect(supportsPreviews(application())).toBe(false);
    expect(previewPlan(template({ ...group, spec: { ...spec, applicationRef: OP_ID } }), scope, "pause")).toBeUndefined();
  });
  it("only selects explicit runtime keys and will not rebind them on an enabled group", () => {
    const chosen = { ...limits, autoDeploy: true, runtimeKeys: ["PR_API_KEY", "TEST_TOKEN"] };
    const bound = { ...spec, autoDeploy: true, runtimeKeys: chosen.runtimeKeys };
    expect(previewPlan(template(), scope, chosen)?.documents[0]?.spec).toEqual(bound);
    const app = template({ ...group, spec: bound });
    expect(previewPlan(app, scope, { ...chosen, maxActive: 3 })?.documents[0]?.spec).toEqual({ ...bound, maxActive: 3 });
    expect(previewPlan(app, scope, { ...chosen, maxActive: 3, runtimeKeys: ["OTHER"] })).toBeUndefined();
    expect(previewPlan(app, scope, "pause")?.documents[0]?.spec).toEqual({ ...bound, enabled: false, autoDeploy: false });
    expect(previewPlan(template(), scope, { ...chosen, autoDeploy: false })).toBeUndefined();
    for (const runtimeKeys of [["bad"], ["1KEY"], ["KEY=value"], ["PR", "PR"], ["KEY_FILE", "KEY"],
      ["A".repeat(65)], Array.from({ length: 65 }, (_, i) => `PR_${i}`)]) {
      expect(previewPlan(template(), scope, { ...chosen, runtimeKeys })).toBeUndefined();
    }
  });
  it("can pause after losing access, and prevents silent rebinding while live", () => {
    const app = template(group);
    expect(previewPlan(app, scope, limits)).toBeUndefined();
    expect(previewPlan(app, scope, { ...limits, maxActive: 2 })?.baseGenerations).toEqual({ "PreviewGroup/api": 6 });
    expect(previewPlan(app, scope, { ...limits, variablesEnvironmentRef: OP_ID })).toBeUndefined();
    delete app.spec.source;
    expect(previewPlan(app, scope, "pause")?.documents[0]?.spec).toEqual({ ...spec, enabled: false, autoDeploy: false });
    expect(previewPlan(app, scope, limits)).toBeUndefined();
    const paused = template({ ...group, spec: { ...spec, enabled: false } });
    expect(previewPlan(paused, scope, "pause")).toBeUndefined();
    expect(previewPlan(paused, scope, limits)?.baseGenerations).toEqual({ "PreviewGroup/api": 6 });
  });
  it("distinguishes candidates and retirements without fetching the inventory up front", async () => {
    const page = await renderPage(<PullRequestPreviews app={template(group)} scope={scope} />, { routes: {} });
    expect(page.calls).toHaveLength(0);
    const rows = page.container.querySelectorAll("li");
    expect(rows).toHaveLength(2);
    expect(rows[0]?.textContent).toContain("#9");
    expect(rows[0]?.textContent).toContain("활성 후보");
    expect(rows[1]?.textContent).toContain("기한 만료");
  });
  it("offers access only for deployed generations and loads nothing before the user opens them", async () => {
    const ready: Schemas["PreviewCandidate"] = {
      number: 31, phase: "active", generation: 4, headSha: "e".repeat(40), expiresAt: "2099-01-01T00:00:00Z",
      applicationRef: REV_NEW, environmentRef: REV_OLD, operationRef: OP_ID, operationPhase: "Succeeded",
    };
    const app = template({ ...group, spec: { ...spec, autoDeploy: true }, candidates: [
      ready, { ...ready, number: 32, operationPhase: "Held" },
      { ...ready, number: 33, phase: "retired", reason: "expired" },
      { ...ready, number: 34, retirementGeneration: 3, retirementBlockerRef: OP_ID },
    ] });
    const { container, calls } = await renderPage(<PullRequestPreviews app={app} scope={scope} />, { routes: {} });
    const access = container.querySelectorAll('button[aria-label$="미리보기 접속"]');
    expect(access).toHaveLength(1);
    expect(access[0]?.getAttribute("aria-label")).toBe("PR #31 미리보기 접속");
    expect(calls).toHaveLength(0);
  });
  it("keeps blocked cleanup distinct from an active replacement and a running stop", async () => {
    const app = template({ ...group, candidates: [
      { number: 9, phase: "active", generation: 4, retirementGeneration: 3, retirementBlockerRef: OP_ID, retirementBlockerPhase: "Held" },
      { number: 8, phase: "retired", generation: 2, retirementGeneration: 2, retirementOperationRef: OP_ID, retirementOperationPhase: "Held" },
      { number: 7, phase: "retired", generation: 1, retirementGeneration: 1,
        operationRef: OP_ID, operationPhase: "Cancelled", retirementBlockerRef: OP_ID, retirementBlockerPhase: "Cancelled" },
    ] });
    const { container } = await renderPage(<PullRequestPreviews app={app} scope={scope} />, { routes: {} });
    const rows = container.querySelectorAll("li");
    expect(rows[0]?.textContent).toContain("3세대 정리 보류");
    expect(rows[0]?.textContent).toContain("이전 배포 작업");
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toContain(OP_ID);
    expect(rows[1]?.textContent).toContain("보류된 작업");
    expect(rows[1]?.textContent).not.toContain("정리 중");
    expect(rows[2]?.textContent).toContain("할당이 남아 있습니다");
    expect(rows[2]?.querySelectorAll("a")).toHaveLength(1);
  });
  it("shows which generation blocks a replacement and links cleanup separately", async () => {
    const app = template({ ...group, candidates: [
      { number: 9, phase: "active", generation: 4, retirementGeneration: 3, retirementFailure: "blocked" },
      { number: 8, phase: "retired", generation: 2, retirementGeneration: 2,
        retirementOperationRef: OP_ID, retirementOperationPhase: "Drain" },
      { number: 7, phase: "retired", generation: 1, retirementGeneration: 1, retiredAt: "2026-01-03T12:01:00Z" },
    ] });
    const { container } = await renderPage(<PullRequestPreviews app={app} scope={scope} />, { routes: {} });
    const rows = container.querySelectorAll("li");
    expect(rows[0]?.textContent).toContain("3세대 정리 후 배포");
    expect(rows[0]?.textContent).toContain("정리 권한");
    expect(rows[1]?.querySelector("a")?.getAttribute("href")).toContain(OP_ID);
    expect(rows[1]?.textContent).toContain("정리 작업");
    expect(rows[2]?.textContent).toContain("정리 완료");
    expect(rows[2]?.textContent).not.toContain("정리 중");
  });
});
