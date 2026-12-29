import { describe, expect, it } from "vitest";
import { json, problem } from "../../test/fake-fetch";
import { access, org, ORG_ID, project, PROJECT_ID, sessionStatus } from "../../test/fixtures";
import { click, renderApp } from "../../test/render";
import { createCookieSession } from "../session/cookie";

const base = "/api/v1/organizations";
const shared = org(ORG_ID, "shared");
shared.status.membershipRole = "member";
shared.status.readProjectRef = PROJECT_ID;
const admin = org("00000000-0000-4000-8000-000000000819", "managed");
admin.status.membershipRole = "admin";
const target = base + "/" + ORG_ID;
const grant = target + "/projects/" + PROJECT_ID;

function routes(items: (typeof shared)[]) {
  return {
    "GET /api/v1/auth/session": json(sessionStatus()),
    "GET /api/v1/access": json(access()),
    ["GET " + base]: json({ items }),
    ["GET " + target]: json(shared),
    ["GET " + grant]: json(project(PROJECT_ID, "sample-project")),
    ["GET " + grant + "/environments"]: json({ items: [] }),
    "POST /api/v1/auth/logout": new Response(null, { status: 204 }),
  };
}

describe("session membership boundaries", () => {
  it("lets a user with no organizations accept an invitation and sign out", async () => {
    const app = await renderApp({ routes: routes([]), session: createCookieSession() });
    expect(app.text()).toContain("초대 수락");
    expect(app.container.querySelector("[data-sidebar]")).toBeNull();
    expect(app.calls.map((call) => call.path).sort()).toEqual(["/api/v1/access", "/api/v1/auth/session", base]);
    const logout = Array.from(app.container.querySelectorAll("button")).find((el) => el.textContent === "로그아웃");
    expect(logout).toBeTruthy();
    await click(logout!);
    expect(app.calls.at(-1)?.path).toBe("/api/v1/auth/logout");
    expect(app.text()).not.toContain("초대 수락");
  });

  it.each([[shared], [shared, admin]].map((items) => ({ items })))(
    "limits an administrative deep link in a reader organization to the project",
    async ({ items }) => {
      const app = await renderApp({
        hash: "#/orgs/" + ORG_ID + "/security", routes: routes(items), session: createCookieSession(),
      });
      expect(app.text()).toContain("sample-project");
      expect(app.container.querySelector("[data-sidebar]")).toBeNull();
      expect(app.calls.map((call) => call.path).filter((path) => path.startsWith(base + "/")))
        .toEqual([target, grant, grant + "/environments"]);
    },
  );

  it("keeps project-only organizations out of admin inventory", async () => {
    const other = base + "/" + admin.metadata.uid;
    const app = await renderApp({ hash: "#/", session: createCookieSession(), routes: {
      ...routes([shared, admin]),
      ["GET " + other + "/servers"]: json({ items: [] }),
      ["GET " + other + "/clusters"]: json({ items: [] }),
    } });
    expect(app.calls.some((call) => call.path === other + "/servers")).toBe(true);
    expect(app.calls.some((call) => call.path.startsWith(target))).toBe(false);
    expect(app.container.querySelector('a[href="#/orgs/' + admin.metadata.uid + '/members"]')).not.toBeNull();
  });

  it("clears the reader page before following a revoked grant", async () => {
    const app = await renderApp({ hash: "#/", session: createCookieSession(), routes: {
      ...routes([shared]), ["GET " + target]: problem(401, "E-AUTH-001"),
    } });
    expect(app.text()).not.toContain("sample-project");
    expect(app.calls.some((call) => call.path.startsWith(grant))).toBe(false);
    expect(app.container.querySelector('input[autocomplete="current-password"]')).not.toBeNull();
  });
});
