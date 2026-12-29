import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import { GROUP_ID, ORG_ID, SERVER_ID, TARGET_ID, placementGroup, server } from "../../../test/fixtures";
import { enter, select } from "../../../test/plan";
import { click, renderPage } from "../../../test/render";
import { ComposeImport, composeRenderCommand } from "./ComposeImport";

describe("offline Compose import", () => {
  it("uses only the validated stack name and IDs in the copyable command", () => {
    expect(composeRenderCommand("shop", GROUP_ID, SERVER_ID)).toBe(
      `codename compose render shop --group-id ${GROUP_ID} --server-id ${SERVER_ID} --spec-file codename-shop.json`,
    );
    for (const invalid of ["", "bad name", "shop\n", "-f", "Test", "x".repeat(62)]) {
      expect(composeRenderCommand(invalid, GROUP_ID, SERVER_ID)).toBeUndefined();
    }
    expect(composeRenderCommand("shop", "wrong", SERVER_ID)).toBeUndefined();
    expect(composeRenderCommand("shop", GROUP_ID, "wrong")).toBeUndefined();
  });
  it("loads only eligible hosts in the selected group and makes no writes", async () => {
    const org = "/api/v1/organizations/" + ORG_ID;
    const page = await renderPage(<ComposeImport orgId={ORG_ID} />, { routes: {
      ["GET " + org + "/placement-groups"]: json({ items: [placementGroup(GROUP_ID, "docker")] }),
      ["GET " + org + "/servers"]: json({ items: [server(SERVER_ID, "app", "Ready"), server(TARGET_ID, "other", "Ready")] }),
    } });
    expect(page.calls).toHaveLength(0);
    await click(page.container.querySelector("button")!);
    const form = page.container.querySelector("form")!;
    await select(form, "group", GROUP_ID);
    expect(form.querySelector(`option[value="${TARGET_ID}"]`)).toBeNull();
    await select(form, "server", SERVER_ID);
    await enter(form, "stack", "shop");
    expect(form.querySelector("code")?.textContent).toBe(composeRenderCommand("shop", GROUP_ID, SERVER_ID));
    await enter(form, "stack", "shop x");
    expect(form.querySelector("code")).toBeNull();
    expect(page.calls).toHaveLength(2);
  });
});
