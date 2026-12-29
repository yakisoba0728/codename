// @vitest-environment-options {"url":"https://manage.codename.example/"}
import { describe, expect, it, vi } from "vitest";
import { json, problem, type Reply } from "../../../test/fake-fetch";
import { access, GROUP_ID, sessionStatus, TARGET_ID } from "../../../test/fixtures";
import { challengeId, cookieClient, expiresAt, proof, registrationOptions, softwareDevice } from "../../../test/passkey";
import { enter, openPlan } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { PasskeysSection } from "./PasskeysSection";
import { changePasskeys, validLabel } from "./passkeySettings";

const list = "GET /api/v1/auth/passkeys";
const start = "POST /api/v1/auth/passkeys/registration";
const finish = "POST /api/v1/auth/passkeys/registration/verify";
const remove = "POST /api/v1/auth/passkeys/revoke";
const step = "POST /api/v1/auth/step-up/challenge";
const verify = "POST /api/v1/auth/step-up/verify";
const name = "USB 키 <휴대용>";
const input = { registrationId: TARGET_ID, label: name, credentialId: "AQID", clientDataJSON: "BwgJ", attestationObject: "BAUG" };
const saved = { label: "Office", passkeyId: GROUP_ID, createdAt: "2026-12-15T00:00:00Z" };

async function security(routes: Record<string, Reply> = {}) {
  const sessionInvalidated = vi.fn();
  const { context, calls } = cookieClient({
    [list]: json({ items: [saved] }), [start]: json(registrationOptions),
    [step]: json({ challengeId, expiresAt }), [verify]: json({ proof, expiresAt }),
    [finish]: new Response(null, { status: 204 }), [remove]: new Response(null, { status: 204 }), ...routes,
  });
  const page = await renderPage(<PasskeysSection access={access()} />, {
    context: { ...context, sessionInvalidated }, routes: {},
  });
  return { ...page, calls, sessionInvalidated };
}

describe("SC-07 administrator passkeys", () => {
  it("creates only after a device prompt, deliberate confirmation and fresh TOTP for this exact body", async () => {
    const device = softwareDevice();
    const page = await security();
    expect(page.text()).toContain("Office");
    expect(page.text()).toContain("사용 기록 없음");
    expect(device.create).not.toHaveBeenCalled();
    const form = await openPlan(page.container, "패스키 추가");
    await enter(form, "passkeyName", "office");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    await enter(form, "passkeyName", name);
    await submit(form);
    expect(page.calls).toHaveLength(2);
    expect(device.create).toHaveBeenCalledOnce();
    const options = device.create.mock.calls[0]?.[0].publicKey;
    expect(options).toMatchObject({
      rp: { id: registrationOptions.rpId }, user: { name: "admin" },
      authenticatorSelection: { userVerification: "required", residentKey: "preferred" }, attestation: "none",
    });
    expect(options?.excludeCredentials?.[0]?.id).toEqual(Uint8Array.from([9, 10, 11]).buffer);
    const confirmation = document.querySelector("form")!;
    expect(confirmation.textContent).toContain(name);
    expect(confirmation.querySelector("[name=verificationMethod]")).toBeNull();
    await enter(confirmation, "totp", "012345");
    await submit(confirmation);
    expect(page.calls).toHaveLength(2);
    await click(confirmation.querySelector("[type=checkbox]")!);
    await submit(confirmation);
    await vi.waitFor(() => expect(page.sessionInvalidated).toHaveBeenCalledOnce());
    expect(page.calls.map((r) => r.method + " " + r.path)).toEqual([list, start, step, verify, finish]);
    expect(page.calls[2]?.body).toEqual({ operation: "finishPasskeyRegistration", targetRef: TARGET_ID,
      requestDigest: "sha256:ccca876c600763f6e5b50849994db2df0ffce72b19f6d62a39d281394312de20" });
    expect(page.calls[3]?.body).toEqual({ challengeId, totp: "012345" });
    expect(page.calls[4]?.body).toEqual(input);
    for (const call of page.calls.slice(1)) {
      expect(call.headers["x-csrf-token"]).toBe("c".repeat(43));
      expect(call.headers["codename-step-up"]).toBe(call === page.calls.at(-1) ? proof : undefined);
      expect(call.headers.authorization).toBeUndefined();
    }
    expect(document.body.textContent).not.toMatch(/BAUG|BwgJ|012345/);
  });

  it("allows removal without a device and still requires a separate TOTP proof", async () => {
    softwareDevice();
    vi.stubGlobal("PublicKeyCredential", undefined);
    const page = await security();
    expect(page.text()).not.toContain("패스키 추가");
    await click(page.container.querySelector("li button")!);
    const form = document.querySelector("form")!;
    expect(form.textContent).toContain("Office");
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "totp", "012345");
    await submit(form);
    await vi.waitFor(() => expect(page.sessionInvalidated).toHaveBeenCalledOnce());
    expect(page.calls.map((r) => r.method + " " + r.path)).toEqual([list, step, verify, remove]);
    expect(page.calls[1]?.body).toEqual({ operation: "revokePasskey", targetRef: GROUP_ID,
      requestDigest: "sha256:6828a559f267ef6aa4108e22933567f63b4f0de27093de037d87ff9289107971" });
    expect(page.calls.at(-1)?.body).toEqual({ passkeyId: GROUP_ID });
    expect(page.calls.at(-1)?.headers["codename-step-up"]).toBe(proof);
  });

  it("keeps device error details private and leaves registration uncommitted", async () => {
    const device = softwareDevice();
    device.create.mockRejectedValueOnce(new DOMException("sensitive diagnostic", "NotAllowedError"));
    const page = await security();
    const form = await openPlan(page.container, "패스키 추가");
    await enter(form, "passkeyName", "Phone");
    await submit(form);
    expect(form.querySelector("[role=alert]")?.textContent).toContain("취소");
    expect(form.textContent).not.toContain("sensitive diagnostic");
    expect(page.calls).toHaveLength(2);
    expect(page.sessionInvalidated).not.toHaveBeenCalled();
    await click(form.querySelector("button[type=button]")!);
  });

  it("never offers an action for an inaccessible or ambiguous key list", async () => {
    softwareDevice();
    const denied = await security({ [list]: problem(403, "E-AUTH-002") });
    expect(denied.text()).toContain("관리자만");
    expect(denied.container.querySelector("button")).toBeNull();
    const duplicate = await security({ [list]: json({ items: [saved, saved] }) });
    expect(duplicate.text()).not.toContain("Office");
    expect(duplicate.text()).not.toContain("패스키 추가");
  });

  it("does not probe settings on a bearer session, another origin or during a write lock", async () => {
    softwareDevice();
    for (const [session, status] of [
      [sessionStatus(), access()],
      [{ ...sessionStatus(), csrfToken: "c".repeat(43) }, access({ managementOrigin: "https://elsewhere.example" })],
      [{ ...sessionStatus(), csrfToken: "c".repeat(43) }, access({ restoreLocked: true })],
    ] as const) {
      const page = await renderPage(<PasskeysSection access={status} />, { routes: {}, context: { session } });
      expect(page.calls).toHaveLength(0);
      expect(page.container.querySelector("button")).toBeNull();
    }
  });

  it("discards an expired registration before spending another code", async () => {
    const { context, calls } = cookieClient({});
    const registration = { input, expiresAt: "2020-01-01T00:00:00Z" };
    await expect(changePasskeys(context.client, { registration }, "123456", new AbortController().signal))
      .rejects.toMatchObject({ reason: "expired" });
    expect(calls).toHaveLength(0);
    for (const label of ["", " trailing ", "key\u202e", "key\nlabel", "key\u0000", "a".repeat(65)]) {
      expect(validLabel(label)).toBe(false);
    }
    expect(validLabel("🔑".repeat(64))).toBe(true);
  });
});
