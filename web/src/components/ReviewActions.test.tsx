import { describe, expect, it, vi } from "vitest";
import { json } from "../../test/fake-fetch";
import {
  access, approval, APPROVAL_ID, APPROVAL_PLAN_ID, changePlan, operation, ORG_ID, PLAN_DIGEST, TARGET_ID,
} from "../../test/fixtures";
import { enter } from "../../test/plan";
import { click, renderPage, submit } from "../../test/render";
import { ApplyReviewedPlan, DecideApproval } from "./ReviewActions";

const expiresAt = "2999-01-01T00:00:00Z";
const challengeId = TARGET_ID;
const proof = "f".repeat(43);
const routes = () => ({
  "POST /api/v1/auth/step-up/challenge": json({ challengeId, expiresAt }),
  "POST /api/v1/auth/step-up/verify": json({ proof, expiresAt }),
  ["POST /api/v1/change-plans/" + APPROVAL_PLAN_ID + "/apply"]: json(operation({ planRef: APPROVAL_PLAN_ID }), 202),
  ["POST /api/v1/organizations/" + ORG_ID + "/approvals/" + APPROVAL_ID + "/approve"]: json(approval({ phase: "Approved" })),
});

describe("reviewed changes", () => {
  it("applies a routine plan only after a deliberate review", async () => {
    const plan = changePlan({ phase: "Ready", expiresAt, requiredApprovals: [] });
    const page = await renderPage(<ApplyReviewedPlan plan={plan} />, { routes: routes() });
    const form = page.container.querySelector("form")!;
    expect(form.querySelector("[name=totp]")).toBeNull();
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await click(form.querySelector("[type=checkbox]")!);
    await submit(form);
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]?.headers["if-match"]).toBe('"' + PLAN_DIGEST + '"');
    expect(page.calls[0]?.body).toEqual({});
  });

  it("requires the exact destructive target, explicit review and fresh proof", async () => {
    const plan = changePlan({ phase: "Ready", expiresAt, risk: "destructive", subjectName: "wiki", irreversible: true });
    const granted = approval({ phase: "Approved", expiresAt });
    const page = await renderPage(<ApplyReviewedPlan plan={plan} approval={granted} />, { routes: routes() });
    const form = page.container.querySelector("form")!;
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "confirmation", "Wiki");
    await enter(form, "totp", "012345");
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await enter(form, "confirmation", "wiki");
    await submit(form);
    await vi.waitFor(() => expect(page.calls).toHaveLength(3));
    expect(page.calls.at(-1)?.body).toEqual({ approvalRef: APPROVAL_ID });
    expect(page.calls.at(-1)?.headers["codename-step-up"]).toBe(proof);
    expect(form.querySelector<HTMLInputElement>("[name=totp]")?.value).toBe("");
  });

  it("matches the independent digest before approving and never auto-applies", async () => {
    const reload = vi.fn();
    const page = await renderPage(<DecideApproval approval={approval({ expiresAt })} reload={reload} />, { routes: routes() });
    await click(page.container.querySelector("button")!);
    const form = page.container.querySelector("form")!;
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "totp", "010101");
    await enter(form, "reviewedDigest", "sha256:" + "0".repeat(64));
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await enter(form, "reviewedDigest", PLAN_DIGEST);
    await submit(form);
    expect(page.calls).toHaveLength(3);
    expect(page.calls[0]?.body).toMatchObject({ operation: "approveApproval", targetRef: APPROVAL_ID });
    expect(reload).toHaveBeenCalledOnce();
  });

  it("hides both actions while the control plane is write-locked", async () => {
    const page = await renderPage(<>
      <DecideApproval approval={approval({ expiresAt })} reload={vi.fn()} />
      <ApplyReviewedPlan plan={changePlan({ phase: "Ready", expiresAt })} />
    </>, { routes: {}, context: { access: access({ restoreLocked: true }) } });
    expect(page.container.querySelector("button")).toBeNull();
    expect(page.calls).toHaveLength(0);
  });
});
