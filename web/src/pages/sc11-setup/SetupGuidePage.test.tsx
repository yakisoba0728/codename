import { expect, it } from "vitest";
import { click, renderApp } from "../../../test/render";
import { createCookieSession } from "@/session/cookie";

it("keeps first deployment guidance static and separate from administrator registration", async () => {
  const app = await renderApp({ hash: "#/setup", routes: {}, session: createCookieSession() });
  const choose = async (name: string) => {
    const button = Array.from(app.container.querySelectorAll("button[aria-pressed]")).find(
      (item) => item.querySelector("code")?.textContent === name,
    );
    if (!button) throw new Error("Missing setup step");
    await click(button);
    expect(button.getAttribute("aria-pressed")).toBe("true");
    expect(app.container.querySelector("input, textarea, form")).toBeNull();
    expect(app.calls).toEqual([]);
  };
  for (const step of ["begin", "verify", "renew"]) {
    await choose(step);
    expect(app.text()).not.toContain("first-run");
  }
  await choose("done");
  expect(app.text()).toContain("codename first-run --local --context team --account owner");
  expect(app.text()).toContain("codename first-run status --context team");
  expect(app.text()).toContain("CSR");
  expect(app.text()).toContain("codename first-run approve --help");
  expect(app.text()).toContain("/root/install.py trust --help");
  expect(app.text()).toContain("codename first-run hello --help");
  expect(app.text()).toContain("rollbackRevision");
  expect(app.text()).not.toContain("--yes");
  await choose("verify");
  expect(app.text()).not.toContain("first-run");
});
