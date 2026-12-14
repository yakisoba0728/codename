import { act } from "react";
import { describe, expect, it } from "vitest";
import { json, problem, type Reply } from "../../test/fake-fetch";
import { access, org, ORG_ID, sessionStatus } from "../../test/fixtures";
import { click, renderApp, submit, typeInto } from "../../test/render";
import { createCookieSession } from "../session/cookie";
import { createDevBearerSession } from "../session/dev-bearer";
import { ROUTES } from "../router/routes";

const signedInRoutes = (publicExposure = false) => ({
  "GET /api/v1/auth/session": json(sessionStatus()),
  "GET /api/v1/access": json(access({ publicExposure, accessProfile: publicExposure ? "public" : "tailscale" })),
  "GET /api/v1/organizations": json({ items: [org(ORG_ID, "acme")] }),
  [`GET /api/v1/organizations/${ORG_ID}/servers`]: json({ items: [] }),
  [`GET /api/v1/organizations/${ORG_ID}/clusters`]: json({ items: [] }),
  "POST /api/v1/auth/logout": new Response(null, { status: 204 }),
});

function signedInDevSession() {
  const session = createDevBearerSession();
  session.accept({ publicExposure: false, session: sessionStatus(), sessionToken: "tok" });
  return session;
}

describe("app shell", () => {
  it("renders SC-11 as a static guide without calling any API (ruling R-3)", async () => {
    const app = await renderApp({ hash: "#/setup", routes: {}, session: createCookieSession() });
    expect(app.text()).toContain("codename-server init");
    expect(app.calls).toEqual([]);
  });

  it("shows the login form when the cookie session probe is refused", async () => {
    const app = await renderApp({
      hash: "#/",
      routes: { "GET /api/v1/auth/session": problem(401, "E-AUTH-001", "Unauthorized") },
      session: createCookieSession(),
    });
    expect(app.container.querySelector('input[autocomplete="current-password"]')).not.toBeNull();
    expect(app.calls.map((c) => c.path)).toEqual(["/api/v1/auth/session"]);
  });

  it("does not probe when the dev session holds no token", async () => {
    const app = await renderApp({ hash: "#/", routes: {} });
    expect(app.container.querySelector("form")).not.toBeNull();
    expect(app.calls).toEqual([]);
  });

  it("signs in through password and TOTP, then shows the shell", async () => {
    const app = await renderApp({
      hash: "#/",
      routes: {
        ...signedInRoutes(),
        "POST /api/v1/auth/login": json({ challengeToken: "c".repeat(43), expiresAt: "2026-12-14T00:05:00Z", publicExposure: true }),
        "POST /api/v1/auth/login/verify": json({ publicExposure: true, session: sessionStatus(), sessionToken: "t".repeat(43) }),
      },
    });
    const form = () => app.container.querySelector("form") as HTMLFormElement;
    await typeInto(form().querySelector('input[name="account"]') as HTMLInputElement, "admin");
    await typeInto(form().querySelector('input[name="password"]') as HTMLInputElement, "secret");
    await submit(form());

    expect(app.text()).toContain("공개 노출 상태입니다");
    expect(app.calls.find((c) => c.path === "/api/v1/auth/login")?.body).toEqual({ account: "admin", password: "secret" });
    expect((form().querySelector('input[name="password"]') as HTMLInputElement | null)?.value).toBeUndefined();

    await typeInto(form().querySelector('input[name="totp"]') as HTMLInputElement, "123456");
    await submit(form());

    expect(app.calls.find((c) => c.path === "/api/v1/auth/login/verify")?.body).toEqual({
      challengeToken: "c".repeat(43),
      totp: "123456",
    });
    expect(app.container.querySelector("h1")?.textContent).toBe("개요·인벤토리");
    const session = app.calls.find((c) => c.path === "/api/v1/auth/session");
    expect(session?.headers.authorization).toBe(`Bearer ${"t".repeat(43)}`);
  });

  it.each([true, false])("shows getAccess publicExposure=%s in the common frame (SEC-REQ-028)", async (exposed) => {
    const app = await renderApp({ hash: "#/", routes: signedInRoutes(exposed), session: signedInDevSession() });
    const indicator = app.container.querySelector(".exposure");
    expect(indicator?.getAttribute("data-public")).toBe(String(exposed));
    expect(indicator?.textContent).toContain(exposed ? "공개 노출" : "비공개 접속");
  });

  it("signs out with logout and returns to the login form", async () => {
    const session = signedInDevSession();
    const app = await renderApp({ hash: "#/", routes: signedInRoutes(), session });
    const button = [...app.container.querySelectorAll("button")].find((b) => b.textContent === "로그아웃");
    await click(button as HTMLButtonElement);
    expect(app.calls.some((c) => c.method === "POST" && c.path === "/api/v1/auth/logout")).toBe(true);
    expect(session.mayHaveSession()).toBe(false);
    expect(app.container.querySelector('input[name="account"]')).not.toBeNull();
  });

  describe("cookie session sign-out", () => {
    const csrfToken = "c".repeat(43);
    const cookieRoutes = (logout: Reply) => ({
      ...signedInRoutes(),
      "GET /api/v1/auth/session": json({ ...sessionStatus(), csrfToken }),
      "POST /api/v1/auth/logout": logout,
    });
    const signOutButton = (app: Awaited<ReturnType<typeof renderApp>>) =>
      [...app.container.querySelectorAll("button")].find((b) => b.textContent === "로그아웃") as HTMLButtonElement;

    it.each([
      ["503", problem(503, "E-PLATFORM-002", "Unavailable", { retryable: true })],
      ["a network error", () => Promise.reject(new TypeError("Failed to fetch"))],
    ] as const)("stays signed in with a retry when logout fails with %s", async (_, failure) => {
      let reply: Reply = failure;
      const app = await renderApp({
        hash: "#/",
        routes: cookieRoutes((request) => (typeof reply === "function" ? reply(request) : reply.clone())),
        session: createCookieSession(),
      });
      await click(signOutButton(app));

      // The HttpOnly cookie and the server session are still alive.
      expect(app.container.querySelector('input[name="account"]')).toBeNull();
      expect(app.container.querySelector("h1")?.textContent).toBe("개요·인벤토리");
      expect(app.text()).toContain("로그아웃하지 못했습니다");

      reply = new Response(null, { status: 204 });
      const retry = [...app.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
      await click(retry as HTMLButtonElement);
      const logouts = app.calls.filter((c) => c.method === "POST" && c.path === "/api/v1/auth/logout");
      expect(logouts).toHaveLength(2);
      // The retry still carries the CSRF token: a failed sign-out keeps it.
      expect(logouts[1]?.headers["x-csrf-token"]).toBe(csrfToken);
      expect(app.container.querySelector('input[name="account"]')).not.toBeNull();
    });

    it("signs out when logout finds no session left (401)", async () => {
      const app = await renderApp({
        hash: "#/",
        routes: cookieRoutes(problem(401, "E-AUTH-001", "Unauthorized")),
        session: createCookieSession(),
      });
      await click(signOutButton(app));
      expect(app.container.querySelector('input[name="account"]')).not.toBeNull();
      expect(app.text()).not.toContain("로그아웃하지 못했습니다");
    });

    it("forgets a development bearer session even when logout fails", async () => {
      const session = signedInDevSession();
      const app = await renderApp({
        hash: "#/",
        routes: { ...signedInRoutes(), "POST /api/v1/auth/logout": problem(503, "E-PLATFORM-002", "Unavailable") },
        session,
      });
      await click(signOutButton(app));
      expect(session.mayHaveSession()).toBe(false);
      expect(app.container.querySelector('input[name="account"]')).not.toBeNull();
    });
  });

  it("drops the session when a screen's request gets 401", async () => {
    const session = signedInDevSession();
    const app = await renderApp({
      hash: "#/",
      routes: {
        ...signedInRoutes(),
        [`GET /api/v1/organizations/${ORG_ID}/servers`]: problem(401, "E-AUTH-001", "Unauthorized"),
      },
      session,
    });
    expect(session.mayHaveSession()).toBe(false);
    expect(app.container.querySelector('input[name="account"]')).not.toBeNull();
  });

  it("routes every pattern to a titled page inside the shell", async () => {
    for (const [name, pattern] of Object.entries(ROUTES)) {
      if (name === "login") continue;
      const hash = `#${pattern.replace(/:(\w+)/g, (_m, p: string) => (p === "org" ? ORG_ID : `${p}-1`))}`;
      const app = await renderApp({ hash, routes: signedInRoutes(), session: signedInDevSession() });
      expect(app.container.querySelector("h1")?.textContent, hash).toBeTruthy();
      // A fresh load of SC-11 stays static even with a session (R-3); every
      // other screen is inside the signed-in shell.
      if (name === "setup") expect(app.calls, hash).toEqual([]);
      else expect(app.container.querySelector(".exposure"), hash).not.toBeNull();
      // Unmount inside act() so the route's effects and scheduler work drain before the next one mounts.
      await act(async () => app.root.unmount());
    }
    // Renders every screen in one test, so it needs more than the 5 s default on a busy runner.
  }, 30_000);

  it("shows a not-found page for unknown routes", async () => {
    const app = await renderApp({ hash: "#/nope", routes: signedInRoutes(), session: signedInDevSession() });
    expect(app.container.querySelector("h1")?.textContent).toBe("없는 화면");
  });
});
