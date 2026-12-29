// @vitest-environment-options {"url":"https://manage.codename.example/"}
import { describe, expect, it, vi } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { access, sessionStatus, TARGET_ID } from "../../../test/fixtures";
import { challengeId, cookieClient, expiresAt, proof } from "../../../test/passkey";
import { enter, openPlan } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { OIDCSection } from "./OIDCSection";
import { settingsDigest, validIssuer, validMappings, type Settings } from "./oidcSettings";

const read = "GET /api/v1/auth/oidc/settings";
const save = "POST /api/v1/auth/oidc/settings";
const step = "POST /api/v1/auth/step-up/challenge";
const verify = "POST /api/v1/auth/step-up/verify";
const issuer = "https://id.example.test/tenant";
const initial: Settings = {
  generation: 1, currentAccount: "owner", issuer: "", clientId: "", confidential: false,
  passwordDisabled: false, configurable: true, available: false, mappings: [],
};

async function panel(settings: Settings = initial) {
  const sessionInvalidated = vi.fn();
  const { context, calls } = cookieClient({
    [read]: json(settings), [step]: json({ challengeId, expiresAt }), [verify]: json({ proof, expiresAt }),
    [save]: new Response(null, { status: 204 }),
  });
  const page = await renderPage(<OIDCSection access={access()} />, {
    context: { ...context, sessionInvalidated }, routes: {},
  });
  return { ...page, calls, sessionInvalidated };
}

describe("OIDC settings", () => {
  it("binds the exact mapping and secret replacement to the administrator and signs out", async () => {
    const page = await panel();
    const form = await openPlan(page.container, "OIDC 설정");
    expect(form.textContent).toContain("https://manage.codename.example/");
    await enter(form, "issuer", issuer);
    await enter(form, "clientId", "console");
    await click(form.querySelector("input[type=checkbox]")!);
    await enter(form, "clientSecret", "synthetic-secret");
    await enter(form, "subject-0", "exact-ABC");
    await enter(form, "password", "current-local-password");
    await enter(form, "totp", "123456");
    const checks = Array.from(form.querySelectorAll<HTMLInputElement>("input[type=checkbox]"));
    expect(checks[1]?.disabled).toBe(true);
    expect(form.querySelector<HTMLButtonElement>("button[type=submit]")?.disabled).toBe(true);
    await click(checks.at(-1)!);
    await submit(form);
    expect(page.calls.map((call) => call.method + " " + call.path)).toEqual([read, step, verify, save]);
    expect(page.calls[1]?.body).toEqual({
      operation: "configureOIDC", targetRef: sessionStatus().subjectRef,
      requestDigest: "sha256:211272dda478dcdaa611ee7048a821f1e489c028ba66bab03bd6f7ca9df04fce",
    });
    expect(page.calls[2]?.body).toEqual({ challengeId, totp: "123456" });
    expect(page.calls[3]?.body).toEqual({
      password: "current-local-password", clientSecret: "synthetic-secret",
      settings: {
        generation: 1, issuer, clientId: "console", confidential: true, passwordDisabled: false,
        clientSecretSHA256: "dfe7ed3dca6c04829b439d6eef708640eb84e7618700f5663f089926b1fb99fe",
        mappings: [{ account: "owner", subject: "exact-ABC" }],
      },
    });
    for (const [index, call] of page.calls.entries()) {
      expect(call.headers["codename-step-up"]).toBe(index === 3 ? proof : undefined);
      if (index > 0) expect(call.headers["x-csrf-token"]).toBe("c".repeat(43));
    }
    expect(page.sessionInvalidated).toHaveBeenCalledOnce();
    for (const name of ["password", "clientSecret", "totp", "subject-0"]) {
      expect((form.elements.namedItem(name) as HTMLInputElement).value).toBe("");
    }
  });

  it("only offers password shutdown after the operator has signed in through the retained provider", async () => {
    const page = await panel({
      ...initial, issuer, clientId: "console", available: true, emergencyAccount: "owner",
      latestEmergencyAt: "2026-12-01T00:00:00Z", mappings: [{ account: "owner", linkId: TARGET_ID, linked: true, active: true }],
    });
    expect(page.text()).toContain("최근 비상 로그인");
    const form = await openPlan(page.container, "OIDC 설정");
    const lock = form.querySelectorAll<HTMLInputElement>("input[type=checkbox]")[1]!;
    expect(lock.disabled).toBe(false);
    await click(lock);
    expect(lock.checked).toBe(true);
    const confirm = form.querySelector<HTMLInputElement>("input[type=checkbox][required]")!;
    await click(confirm);
    expect(confirm.checked).toBe(true);
    await enter(form, "clientId", "another-client");
    expect(confirm.checked).toBe(false);
    expect(lock.disabled).toBe(true);
    expect(lock.checked).toBe(false);
    await click(confirm);
    const add = Array.from(form.querySelectorAll("button")).find((button) => button.textContent?.includes("계정 추가"))!;
    await click(add);
    expect(confirm.checked).toBe(false);
    expect(page.calls).toHaveLength(1);
  });

  it("shows an administrator-only hint for a member without exposing an editor", async () => {
    const { context } = cookieClient({ [read]: problem(403, "E-AUTH-002") });
    const page = await renderPage(<OIDCSection access={access()} />, { context, routes: {} });
    expect(page.text()).toContain("관리자만");
    expect(page.container.querySelector("form")).toBeNull();
  });

  it("handles canonical key order, exact subjects and duplicate accounts", async () => {
    expect(validIssuer(issuer)).toBe(true);
    expect(validIssuer("https://id.example.test/path?token=private")).toBe(false);
    expect(validIssuer("http://id.example.test")).toBe(false);
    const a = { account: "a", subject: "Exact" };
    const b = { account: "b", subject: "exact" };
    expect(validMappings([a, b])).toBe(true);
    expect(validMappings([a, { ...b, account: "a" }])).toBe(false);
    expect(validMappings([a, { ...b, subject: "Exact" }])).toBe(false);
    expect(validMappings([{ ...a, linkId: TARGET_ID }])).toBe(false);
    const value = { generation: 1, issuer, clientId: "app", confidential: false, passwordDisabled: false, mappings: [a, b] };
    expect(await settingsDigest(value)).toBe(await settingsDigest({ ...value, mappings: [{ subject: "Exact", account: "a" }, b] }));
    expect(await settingsDigest(value)).not.toBe(await settingsDigest({ ...value, mappings: [b, a] }));
  });
});
