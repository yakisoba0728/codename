import { describe, expect, it } from "vitest";
import { createCookieSession } from "@/session/cookie";
import { fakeFetch, json } from "../../test/fake-fetch";
import { approval, APPROVAL_APP_ID, APPROVAL_ID, APPROVAL_PLAN_ID, changePlan, operation, ORG_ID, PLAN_DIGEST, sessionStatus } from "../../test/fixtures";
import { createClient } from "./client";
import { applyDigest, applyReviewed, decideReviewed } from "./changes";

const expiresAt = "2999-01-01T00:00:00Z";
const challengeId = "00000000-0000-4000-8000-000000000999";
const options = () => ({ headers: { "Idempotency-Key": crypto.randomUUID() }, signal: new AbortController().signal });
const proof = "b".repeat(43);
function setup() {
  const fake = fakeFetch({
    "POST /api/v1/auth/step-up/challenge": json({ challengeId, expiresAt }),
    "POST /api/v1/auth/step-up/verify": json({ proof, expiresAt }),
    ["POST /api/v1/change-plans/" + APPROVAL_PLAN_ID + "/apply"]: json(operation({ planRef: APPROVAL_PLAN_ID }), 202),
    ["POST /api/v1/organizations/" + ORG_ID + "/approvals/" + APPROVAL_ID + "/deny"]: json(approval({ phase: "Denied" })),
    ["POST /api/v1/organizations/" + ORG_ID + "/approvals/" + APPROVAL_ID + "/approve"]: json(approval({ phase: "Approved" })),
  });
  const session = createCookieSession();
  session.confirm({ ...sessionStatus(), csrfToken: "c".repeat(43) });
  return { client: createClient({ fetch: fake.fetch, session }), calls: fake.calls };
}

describe("human change actions", () => {
  it("binds the exact canonical JSON with and without an approval", async () => {
    expect(await applyDigest(PLAN_DIGEST)).toBe("sha256:b01f0d68045d9a1f863dabc892cd4e66a30ee045f1dc7ae48e692384f4106f40");
    expect(await applyDigest(PLAN_DIGEST, APPROVAL_ID)).toBe("sha256:03b6c9f096dd279b17b440d91891764b1d1c1194a084e93c114570f5b5a4eeab");
  });

  it("uses a single-use, target-bound proof only on the final apply", async () => {
    const { client, calls } = setup();
    const plan = changePlan({ phase: "Ready", expiresAt });
    const granted = approval({ phase: "Approved", expiresAt });
    await applyReviewed(client, plan, { confirmation: "", totp: "012345", approval: granted }, options());
    expect(calls).toHaveLength(3);
    for (const call of calls) {
      expect(call.headers["x-csrf-token"]).toBe("c".repeat(43));
      expect(call.init.mode).toBe("same-origin");
    }
    expect(calls[0]?.body).toMatchObject({ operation: "applyChangePlan", targetRef: APPROVAL_APP_ID, orgRef: ORG_ID,
      requestDigest: await applyDigest(PLAN_DIGEST, APPROVAL_ID) });
    expect(calls[1]?.body).toEqual({ challengeId, totp: "012345" });
    expect(calls[0]?.headers["codename-step-up"]).toBeUndefined();
    expect(calls[1]?.headers["codename-step-up"]).toBeUndefined();
    expect(calls[2]?.headers).toMatchObject({ "codename-step-up": proof, "if-match": '"' + PLAN_DIGEST + '"' });
    expect(calls[2]?.body).toEqual({ approvalRef: APPROVAL_ID });
  });

  it("does not send expired, unreviewed, destructive or mismatched requests", async () => {
    const { client, calls } = setup();
    const plan = changePlan({ phase: "Ready", expiresAt, risk: "destructive", subjectName: "demo" });
    const input = { confirmation: "demo", totp: "123456" };
    await expect(applyReviewed(client, plan, { ...input, confirmation: "another" }, options())).rejects.toThrow();
    await expect(applyReviewed(client, changePlan({ phase: "Stale", expiresAt }), input, options())).rejects.toThrow();
    await expect(applyReviewed(client, changePlan({ phase: "Ready", expiresAt: "2000-01-01T00:00:00Z" }), input, options())).rejects.toThrow();
    await expect(applyReviewed(client, plan, { ...input, approval: approval({ expiresAt, phase: "Approved" }, { planDigest: "other" }) }, options())).rejects.toThrow();
    await expect(decideReviewed(client, approval({ expiresAt }), undefined, "approve", "different", "012345", options())).rejects.toThrow();
    expect(calls).toHaveLength(0);
  });

  it.each(["approve", "deny"] as const)("records only the %s decision", async (decision) => {
    const { client, calls } = setup();
    await decideReviewed(client, approval({ expiresAt }), changePlan({ expiresAt }), decision, PLAN_DIGEST, "012345", options());
    expect(calls).toHaveLength(3);
    expect(calls[0]?.body).toMatchObject({ operation: decision + "Approval", targetRef: APPROVAL_ID, requestDigest: PLAN_DIGEST });
    expect(calls[2]?.path).toContain("/approvals/" + APPROVAL_ID + "/" + decision);
    expect(calls[2]?.headers["if-match"]).toBe('"' + PLAN_DIGEST + '"');
    expect(calls[2]?.body).toEqual({});
  });
});
