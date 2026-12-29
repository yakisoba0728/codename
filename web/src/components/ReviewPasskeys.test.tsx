// @vitest-environment-options {"url":"https://manage.codename.example/"}
import { describe, expect, it, vi } from "vitest";
import { applyDigest, proveAction } from "@/api/changes";
import { passkeyFactor, requestPasskey } from "@/api/passkeys";
import { json } from "../../test/fake-fetch";
import {
  approval, APPROVAL_APP_ID, APPROVAL_ID, APPROVAL_PLAN_ID, changePlan, operation, ORG_ID, PLAN_DIGEST,
} from "../../test/fixtures";
import { assertionOptions, challengeId, cookieClient, expiresAt, proof, softwareDevice } from "../../test/passkey";
import { enter, select } from "../../test/plan";
import { click, renderPage, submit } from "../../test/render";
import { ApplyReviewedPlan, DecideApproval } from "./ReviewActions";

const start = "POST /api/v1/auth/step-up/challenge";
const verify = "POST /api/v1/auth/step-up/verify";
const apply = "/api/v1/change-plans/" + APPROVAL_PLAN_ID + "/apply";
const approve = "/api/v1/organizations/" + ORG_ID + "/approvals/" + APPROVAL_ID + "/approve";
const intent = { operation: "approveApproval", orgRef: ORG_ID, targetRef: APPROVAL_ID, requestDigest: PLAN_DIGEST } as const;

function setup() {
  return cookieClient({
    [start]: (request) => json({ challengeId, expiresAt,
      ...((request.body as { method?: string }).method === "passkey" ? { passkey: assertionOptions } : {}) }),
    [verify]: json({ proof, expiresAt }),
    ["POST " + apply]: json(operation({ planRef: APPROVAL_PLAN_ID }), 202),
    ["POST " + approve]: json(approval({ phase: "Approved" })),
  });
}

describe("passkeys for one reviewed action", () => {
  it("requires independent target confirmation before obtaining a UV assertion for a destructive apply", async () => {
    const device = softwareDevice();
    const { context, calls } = setup();
    const plan = changePlan({ phase: "Ready", expiresAt, risk: "destructive", subjectName: "docs", irreversible: true });
    const page = await renderPage(<ApplyReviewedPlan plan={plan} approval={approval({ phase: "Approved", expiresAt })} />,
      { context, routes: {} });
    const form = page.container.querySelector("form")!;
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "totp", "012345");
    await select(form, "verificationMethod", "passkey");
    expect(form.elements.namedItem("totp")).toBeNull();
    await enter(form, "confirmation", "Docs");
    await submit(form);
    expect(device.get).not.toHaveBeenCalled();
    expect(calls).toHaveLength(0);
    await enter(form, "confirmation", "docs");
    await submit(form);
    await vi.waitFor(() => expect(calls).toHaveLength(3));
    expect(device.get).toHaveBeenCalledOnce();
    const options = device.get.mock.calls[0]?.[0];
    expect(options?.publicKey).toMatchObject({ rpId: assertionOptions.rpId, userVerification: "required", timeout: 120000 });
    expect(options?.publicKey?.allowCredentials?.[0]?.id).toEqual(Uint8Array.from([1, 2, 3]).buffer);
    expect(options?.signal).toBeInstanceOf(AbortSignal);
    expect(calls[0]?.body).toMatchObject({ method: "passkey", operation: "applyChangePlan", orgRef: ORG_ID,
      targetRef: APPROVAL_APP_ID, requestDigest: await applyDigest(PLAN_DIGEST, APPROVAL_ID) });
    expect(calls[1]?.body).toEqual({ challengeId, passkey: {
      credentialId: "AQID", clientDataJSON: "BwgJ", authenticatorData: "CgsM", signature: "DQ4P",
    } });
    expect(calls[2]?.path).toBe(apply);
    expect(calls[2]?.body).toEqual({ approvalRef: APPROVAL_ID });
    expect(calls[2]?.headers).toMatchObject({ "codename-step-up": proof, "if-match": '"' + PLAN_DIGEST + '"' });
    for (const call of calls) {
      expect(call.headers["x-csrf-token"]).toBe(context.session.csrfToken);
      expect(call.init.mode).toBe("same-origin");
      expect(call.headers["codename-step-up"]).toBe(call.path === apply ? proof : undefined);
    }
  });

  it("records only the decision on the exact digest and target after a fresh passkey check", async () => {
    softwareDevice();
    const { context, calls } = setup();
    const reload = vi.fn();
    const page = await renderPage(<DecideApproval approval={approval({ expiresAt })} reload={reload} />, { context, routes: {} });
    await click(page.container.querySelector("button")!);
    const form = page.container.querySelector("form")!;
    await select(form, "verificationMethod", "passkey");
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "reviewedDigest", "sha256:" + "0".repeat(64));
    await submit(form);
    expect(calls).toHaveLength(0);
    await enter(form, "reviewedDigest", PLAN_DIGEST);
    await submit(form);
    expect(reload).toHaveBeenCalledOnce();
    expect(calls).toHaveLength(3);
    expect(calls[0]?.body).toMatchObject({ ...intent, method: "passkey" });
    expect(calls[2]?.path).toBe(approve);
    expect(calls[2]?.headers["codename-step-up"]).toBe(proof);
  });

  it("never downgrades a cancelled assertion, and switching back requires a new code", async () => {
    const device = softwareDevice();
    device.get.mockRejectedValueOnce(new DOMException("private detail", "NotAllowedError"));
    const { context, calls } = setup();
    const page = await renderPage(<DecideApproval approval={approval({ expiresAt })} reload={vi.fn()} />,
      { context, routes: {} });
    await click(page.container.querySelector("button")!);
    const form = page.container.querySelector("form")!;
    await enter(form, "reviewedDigest", PLAN_DIGEST);
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "totp", "000001");
    await select(form, "verificationMethod", "passkey");
    await submit(form);
    expect(page.text()).toContain("인증 앱 코드로 직접 전환");
    expect(page.text()).not.toContain("private detail");
    expect(calls).toHaveLength(1);
    await select(form, "verificationMethod", "totp");
    expect(form.querySelector<HTMLInputElement>("[name=totp]")?.value).toBe("");
    await submit(form);
    expect(calls).toHaveLength(1);
    await enter(form, "totp", "123456");
    await submit(form);
    expect(calls[1]?.body).not.toHaveProperty("method");
    expect(calls[2]?.body).toEqual({ challengeId, totp: "123456" });
    expect(calls[3]?.path).toBe(approve);
  });

  it("rejects an altered RP, malformed options, missing UV or an empty credential list before invoking a device", async () => {
    const device = softwareDevice();
    for (const change of [
      { rpId: "codename.example" }, { challenge: "not/a/challenge" }, { challenge: "AA" },
      { userVerification: "preferred" }, { timeoutMs: 120001 }, { allowCredentialIds: [] },
      { allowCredentialIds: ["AQID", "AQID"] }, { allowCredentialIds: ["AQID="] },
    ]) {
      const options = { ...assertionOptions, ...change } as typeof assertionOptions;
      await expect(requestPasskey(options, expiresAt, new AbortController().signal)).rejects.toMatchObject({ reason: "invalid" });
    }
    expect(device.get).not.toHaveBeenCalled();
  });

  it("rejects mixed methods and drops device results after abort", async () => {
    const device = softwareDevice();
    const controller = new AbortController();
    const { context, calls } = setup();
    const prove = (factor: string | typeof passkeyFactor) => proveAction(context.client, intent, factor, controller.signal);
    const invalid = { ...intent, operation: "revokePasskey" } as const;
    await expect(proveAction(context.client, invalid, passkeyFactor, controller.signal)).rejects.toThrow();
    expect(calls).toHaveLength(0);
    const credential = await device.get({});
    device.get.mockImplementationOnce(async () => { controller.abort(); return credential; });
    await expect(prove(passkeyFactor)).rejects.toMatchObject({ name: "AbortError" });
    expect(calls).toHaveLength(1);
    const mixed = cookieClient({ [start]: json({ challengeId, expiresAt, passkey: assertionOptions }) });
    await expect(proveAction(mixed.context.client, intent, "123456", new AbortController().signal)).rejects.toThrow();
    expect(mixed.calls).toHaveLength(1);
    const missing = cookieClient({ [start]: json({ challengeId, expiresAt }) });
    await expect(proveAction(missing.context.client, intent, passkeyFactor, new AbortController().signal)).rejects.toThrow();
    expect(missing.calls).toHaveLength(1);
  });
});
