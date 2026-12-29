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
});
