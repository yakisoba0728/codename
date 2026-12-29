import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import { changePlan, ORG_ID, PROJECT_ID, access } from "../../../test/fixtures";
import { click, renderPage, submit, typeInto } from "../../../test/render";
import { CreateEnvironment, CreateProject } from "./ProjectActions";

describe("project and environment plans", () => {
  it.each(["project", "environment"])("makes a %s plan only after explicit submit", async (kind) => {
    const project = kind === "project";
    const path = "/api/v1/organizations/" + ORG_ID + "/projects/" + (project ? "" : PROJECT_ID + "/environments/") + "plan";
    const plan = changePlan();
    const page = await renderPage(project ? <CreateProject orgId={ORG_ID} name="demo" /> :
      <CreateEnvironment orgId={ORG_ID} projectId={PROJECT_ID} name="demo" />, {
      routes: { ["POST " + path]: json(plan, 201) },
    });
    await click(page.container.querySelector("button")!);
    const form = document.querySelector("form")!;
    expect(form).not.toBeNull();
    await typeInto(form.querySelector<HTMLInputElement>("input[name=name]")!, "demo-shop");
    expect(page.calls).toHaveLength(0);
    await submit(form);
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]?.path).toBe(path);
    expect(page.calls[0]?.body).toEqual({ name: "demo-shop", baseGeneration: 0, ...(project ? {} : { protected: true }) });
    expect(page.calls[0]?.headers["idempotency-key"]).toBeTruthy();
    expect(window.location.hash).toBe("#/change-plans/" + plan.metadata.uid);
  });

  it("does not offer writes during recovery", async () => {
    const page = await renderPage(<CreateProject orgId={ORG_ID} name="shop" />, {
      routes: {}, context: { access: { ...access(), writeLockReason: "restore" } },
    });
    expect(page.container.querySelector("button")).toBeNull();
  });
});
