import { describe, expect, it, vi } from "vitest";
import { json } from "../../../test/fake-fetch";
import { access, org, ORG_ID, TARGET_ID, token } from "../../../test/fixtures";
import { closePlan, enter, openPlan } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { OrganizationAI, RevokeToken } from "./SecurityActions";

const path = "/api/v1/organizations/" + ORG_ID;
const expiresAt = "2999-01-01T00:00:00Z";
const proof = "f".repeat(43);
const challengeId = "00000000-0000-4000-8000-000000000999";
const routes = () => ({
  "POST /api/v1/auth/step-up/challenge": json({ challengeId, expiresAt }),
  "POST /api/v1/auth/step-up/verify": json({ proof, expiresAt }),
});

function organization(disabled: boolean) {
  const item = org(ORG_ID, "acme");
  return { ...item, status: { ...item.status, aiWrites: { disabled, policyGeneration: 8 } } };
}

describe("organization security actions", () => {
  it("requires confirmation and stops writes with the policy generation, not the organization generation", async () => {
    const reload = vi.fn();
    const page = await renderPage(<OrganizationAI org={ORG_ID} organization={organization(false)} reload={reload} />, {
      routes: { ["POST " + path + "/ai/disable"]: json({ disabled: true, policyGeneration: 8 }) },
    });
    const form = await openPlan(page.container);
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await click(form.querySelector("[type=checkbox]")!);
    await submit(form);
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]?.body).toEqual({ baseGeneration: 8 });
    expect(page.calls[0]?.headers["idempotency-key"]).toBeTruthy();
    expect(reload).toHaveBeenCalledOnce();
  });

  it.each([true, false])("verifies the exact hold before lifting it with MFA, stale=%s", async (stale) => {
    const reload = vi.fn();
    const shown = organization(true);
    const current = organization(true);
    if (stale) current.metadata.resourceVersion = "different";
    const page = await renderPage(<OrganizationAI org={ORG_ID} organization={shown} reload={reload} />, { routes: {
      ...routes(), ["GET " + path]: json(current), ["POST " + path + "/ai/enable"]: json({ disabled: false, policyGeneration: 8 }),
    } });
    const form = await openPlan(page.container);
    await click(form.querySelector("[type=checkbox]")!);
    await enter(form, "totp", "123456");
    await submit(form);
    if (stale) {
      expect(page.calls).toHaveLength(1);
      expect(page.calls[0]?.method).toBe("GET");
      expect(reload).not.toHaveBeenCalled();
      await closePlan(form);
    } else {
      await vi.waitFor(() => expect(reload).toHaveBeenCalledOnce());
      expect(page.calls).toHaveLength(4);
      expect(page.calls[1]?.body).toMatchObject({ operation: "enableAI", orgRef: ORG_ID, targetRef: ORG_ID });
      expect(page.calls[3]?.body).toEqual({ baseGeneration: 8 });
      expect(page.calls[3]?.headers["codename-step-up"]).toBe(proof);
    }
  });

  it("revokes only the selected credential and binds the proof to its ID during an upgrade hold", async () => {
    const reload = vi.fn();
    const active = token(TARGET_ID, { expiresAt });
    const page = await renderPage(<RevokeToken org={ORG_ID} token={active} reload={reload} />, {
      context: { access: access({ writeLockReason: "upgrade-in-progress" }) }, routes: {
        ...routes(), ["POST " + path + "/tokens/" + TARGET_ID + "/revoke"]: json({ ...active, revokedAt: "2026-12-29T07:00:00Z" }),
      },
    });
    const form = await openPlan(page.container);
    await click(form.querySelector("[type=checkbox]")!);
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await enter(form, "totp", "012345");
    await submit(form);
    await vi.waitFor(() => expect(reload).toHaveBeenCalledOnce());
    expect(page.calls).toHaveLength(3);
    expect(page.calls[0]?.body).toEqual({ operation: "revokeToken", orgRef: ORG_ID, targetRef: TARGET_ID,
      requestDigest: "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a" });
    expect(page.calls[2]?.headers["codename-step-up"]).toBe(proof);
    expect(page.calls[2]?.body).toEqual({});
  });

  it("does not offer inactive credentials or a switch from another organization", async () => {
    const page = await renderPage(<>
      <RevokeToken org={ORG_ID} token={token(TARGET_ID, { expiresAt, revokedAt: "2026-12-01T00:00:00Z" })} reload={vi.fn()} />
      <OrganizationAI org={TARGET_ID} organization={organization(false)} reload={vi.fn()} />
    </>, { routes: {} });
    expect(page.container.querySelector("button")).toBeNull();
  });
});
