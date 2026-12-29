// @vitest-environment-options {"url":"https://manage.codename.example/"}
import { afterEach, describe, expect, it, vi } from "vitest";
import { createClient } from "@/api/client";
import { createCookieSession } from "@/session/cookie";
import { createDevBearerSession } from "@/session/dev-bearer";
import { captureOIDCReturn, takeOIDCReturn } from "@/session/oidc";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import { access, org, ORG_ID, sessionStatus } from "../../../test/fixtures";
import { expiresAt } from "../../../test/passkey";
import { enter } from "../../../test/plan";
import { click, renderApp, renderPage, submit } from "../../../test/render";
import { LoginPage } from "./LoginPage";

const status = "GET /api/v1/auth/oidc";
const exchange = "POST /api/v1/auth/oidc/callback";
const verify = "POST /api/v1/auth/oidc/verify";
const state = "A".repeat(43);
const csrfToken = "c".repeat(43);
const challengeToken = "cdn_login_" + "L".repeat(43);

function callback() {
  captureOIDCReturn({ pathname: "/", search: "?state=" + state + "&code=test-code" }, { replaceState: vi.fn() });
}

afterEach(() => { takeOIDCReturn(); });

async function login(routes: Record<string, Reply>, session = createCookieSession()) {
  const onSignedIn = vi.fn();
  const fake = fakeFetch(routes);
  const onUnauthorized = vi.fn();
  const client = createClient({ session, fetch: fake.fetch, onUnauthorized });
  const page = await renderPage(<LoginPage client={client} session={session} onSignedIn={onSignedIn} />, { routes: {} });
  return { ...page, calls: fake.calls, session, onSignedIn, onUnauthorized };
}

describe("OIDC sign-in", () => {
  it("keeps the setup guide and bearer transport independent of provider discovery", async () => {
    const setup = await renderApp({ hash: "#/setup", session: createCookieSession(), routes: {} });
    expect(setup.calls).toHaveLength(0);
    const legacy = await login({}, createDevBearerSession());
    expect(legacy.calls).toHaveLength(0);
    expect(legacy.text()).not.toContain("OIDC");
  });

  it("shows the private emergency option and requires a real TOTP", async () => {
    const page = await login({
      [status]: json({ available: true, passwordDisabled: true }),
      "POST /api/v1/auth/login": json({ challengeToken, expiresAt, emergencyLogin: true, publicExposure: false }),
    });
    expect(page.text()).toContain("OIDC로 로그인");
    expect(page.text()).toContain("비상 관리자");
    const form = page.container.querySelector("form")!;
    await enter(form, "account", "owner");
    await enter(form, "password", "test-password");
    await submit(form);
    expect(page.container.querySelector("[name=totp]")).not.toBeNull();
    expect(page.container.querySelector("[name=recoveryCode]")).toBeNull();
    expect(page.text()).toContain("감사 기록");
  });

  it("clears the password form when starting OIDC and restores emergency access on failure", async () => {
    const page = await login({
      [status]: json({ available: true, passwordDisabled: true }),
      "POST /api/v1/auth/oidc/start": problem(401, "E-AUTH-001", "private-provider-failure"),
    });
    await enter(page.container.querySelector("form")!, "password", "local-proof");
    await click(page.container.querySelector("button")!);
    expect(page.calls.map((call) => call.method + " " + call.path)).toEqual([status, "POST /api/v1/auth/oidc/start"]);
    expect(page.calls[1]?.body).toEqual({});
    expect(page.text()).toContain("비상 관리자");
    expect(page.text()).not.toContain("private-provider-failure");
    expect(page.container.querySelector<HTMLInputElement>("[name=password]")?.value).toBe("");
  });

  it("drops a callback if the console already has an authenticated session", async () => {
    callback();
    const page = await renderApp({
      hash: "#/login",
      session: createCookieSession(),
      routes: {
        "GET /api/v1/auth/session": json({ ...sessionStatus(), csrfToken }),
        "GET /api/v1/access": json(access()),
        "GET /api/v1/organizations": json({ items: [org(ORG_ID, "acme")] }),
        [`GET /api/v1/organizations/${ORG_ID}/servers`]: json({ items: [] }),
        [`GET /api/v1/organizations/${ORG_ID}/clusters`]: json({ items: [] }),
      },
    });
    expect(page.calls.some((call) => call.path.includes("/oidc"))).toBe(false);
    expect(takeOIDCReturn()).toBeUndefined();
    expect(page.text()).not.toContain("test-code");
  });

  it("keeps a callback across a rejected session probe and asks linked users only for a fresh code", async () => {
    callback();
    const page = await renderApp({
      hash: "#/login",
      session: createCookieSession(),
      routes: {
        "GET /api/v1/auth/session": problem(401, "E-AUTH-001"),
        [exchange]: json({ challengeToken, passwordRequired: false, expiresAt }),
        [verify]: problem(401, "E-AUTH-003", "untrusted-verification-error"),
      },
    });
    expect(page.calls.map((call) => call.path)).toEqual(["/api/v1/auth/session"]);
    expect(page.text()).toContain("직접 시작한 로그인");
    await click(Array.from(page.container.querySelectorAll("button")).find((button) => button.textContent === "계속")!);
    expect(page.calls.at(-1)?.body).toEqual({ state, code: "test-code" });
    const form = page.container.querySelector("form")!;
    expect(form.elements.namedItem("password")).toBeNull();
    expect(form.elements.namedItem("recoveryCode")).toBeNull();
    await enter(form, "totp", "145632");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ challengeToken, totp: "145632" });
    expect(page.text()).not.toContain("untrusted-verification-error");
    expect(page.text()).toContain("새 6자리");
    expect((form.elements.namedItem("totp") as HTMLInputElement).value).toBe("");
  });

  it("requires a deliberate exchange and sends local reauthentication only to verification", async () => {
    callback();
    const page = await login({
      [exchange]: json({ challengeToken, passwordRequired: true, expiresAt }),
      [verify]: json({ session: sessionStatus(), csrfToken, publicExposure: false }),
    });
    expect(page.calls).toHaveLength(0);
    expect(page.text()).not.toContain("test-code");
    await click(page.container.querySelector("button")!);
    expect(page.calls[0]?.body).toEqual({ state, code: "test-code" });
    expect(takeOIDCReturn()).toBeUndefined();
    const form = page.container.querySelector("form")!;
    await enter(form, "password", "local-proof");
    await enter(form, "totp", "012345");
    await submit(form);
    expect(page.calls[1]?.body).toEqual({ challengeToken, password: "local-proof", totp: "012345" });
    expect(page.calls).toHaveLength(2);
    expect(page.session.requestHeaders("POST")).toEqual({ "X-CSRF-Token": csrfToken });
    expect(page.onSignedIn).toHaveBeenCalledOnce();
    expect(page.onUnauthorized).not.toHaveBeenCalled();
    expect((form.elements.namedItem("password") as HTMLInputElement).value).toBe("");
    expect((form.elements.namedItem("totp") as HTMLInputElement).value).toBe("");
  });

  it("never exposes provider errors or retries a spent callback", async () => {
    callback();
    const page = await login({ [exchange]: problem(401, "E-AUTH-001", "untrusted-exchange-error") });
    await click(page.container.querySelector("button")!);
    expect(page.text()).not.toContain("untrusted-exchange-error");
    expect(page.calls).toHaveLength(1);
    expect(page.onUnauthorized).not.toHaveBeenCalled();
    expect(page.onSignedIn).not.toHaveBeenCalled();
    expect(takeOIDCReturn()).toBeUndefined();
  });
});
