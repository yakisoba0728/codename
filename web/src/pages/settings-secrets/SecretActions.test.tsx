import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { APP_ID, application, changePlan, ENV_ID, environment, ORG_ID, PROJECT_ID, project, secretRef, TARGET_ID } from "../../../test/fixtures";
import { closePlan, enter, openPlan, select } from "../../../test/plan";
import { renderPage, submit } from "../../../test/render";
import { SecretActions, SetSecret } from "./SecretActions";

const root = "/api/v1/organizations/" + ORG_ID;
const post = "POST " + root + "/secret-refs/";
const projectPath = root + "/projects/" + PROJECT_ID + "/environments";
const scoped = () => secretRef(TARGET_ID, "db", "DB_PASSWORD", { version: 5, observedGeneration: 7, purpose: "runtime", versionRef: APP_ID }, { project: PROJECT_ID, environment: ENV_ID, generation: 7 });

describe("secret management", () => {
  it("keeps the selected project and environment, and preserves bytes including whitespace", async () => {
    const other = project(TARGET_ID, "elsewhere");
    other.metadata.org = TARGET_ID;
    const page = await renderPage(<SetSecret orgId={ORG_ID} />, { routes: {
      ["GET " + root + "/projects"]: json({ items: [other, project(PROJECT_ID, "store")] }),
      ["GET " + projectPath]: json({ items: [environment(ENV_ID, "production", PROJECT_ID)] }),
      [post + "value/plan"]: json(changePlan(), 201),
    } });
    expect(page.calls).toHaveLength(0);
    const form = await openPlan(page.container);
    expect(form.textContent).not.toContain("elsewhere");
    await select(form, "project", PROJECT_ID);
    await select(form, "environment", ENV_ID);
    await enter(form, "key", "API_KEY");
    await enter(form, "value", "  unit test  ");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({
      key: "API_KEY", purpose: "runtime", value: "  unit test  ", baseGeneration: 0,
      projectRef: PROJECT_ID, environmentRef: ENV_ID,
    });
    expect(document.querySelector("form")).toBeNull();
  });

  it("discards input, problem message and details after a failed rotation", async () => {
    const fixture = "unit-test-secret";
    const page = await renderPage(<SecretActions orgId={ORG_ID} secret={scoped()} />, { routes: {
      [post + "value/plan"]: problem(409, "E-PLAN-003", fixture, { detail: fixture }),
    } });
    const form = await openPlan(page.container, "새 버전");
    await select(form, "purpose", "runtime");
    await enter(form, "value", fixture);
    await submit(form);
    expect(page.calls[0]?.body).toMatchObject({ key: "DB_PASSWORD", baseGeneration: 7, projectRef: PROJECT_ID, environmentRef: ENV_ID });
    expect(form.querySelector<HTMLInputElement>("[data-private]")?.value).toBe("");
    expect(form.textContent).toContain("E-PLAN-003");
    expect(form.textContent).not.toContain(fixture);
    await closePlan(form);
  });

  it("pins the secret version but uses the selected app generation for the binding", async () => {
    const page = await renderPage(<SecretActions orgId={ORG_ID} secret={scoped()} />, { routes: {
      ["GET " + projectPath + "/" + ENV_ID + "/applications"]: json({ items: [application()] }),
      [post + TARGET_ID + "/bind/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container, "서비스 연결");
    await select(form, "application", APP_ID);
    await select(form, "service", "api");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({
      applicationRef: APP_ID, baseGeneration: 3, service: "api", key: "DB_PASSWORD", version: 5, delivery: "file",
    });
  });

  it("allows only revocation while a secret is on hold", async () => {
    const ref = scoped();
    ref.status.needsReview = true;
    const page = await renderPage(<SecretActions orgId={ORG_ID} secret={ref} />, { routes: {
      [post + TARGET_ID + "/revoke/plan"]: json(changePlan(), 201),
    } });
    expect(page.container.querySelectorAll("button")).toHaveLength(1);
    await submit(await openPlan(page.container, "전체 버전 회수"));
    expect(page.calls[0]?.body).toEqual({ baseGeneration: 7 });
  });
});
