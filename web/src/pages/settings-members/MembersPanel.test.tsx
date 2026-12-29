import { act } from "react";
import { describe, expect, it, vi } from "vitest";
import { actionDigest } from "@/api/changes";
import { json, problem, type RecordedRequest } from "../../../test/fake-fetch";
import {
  APP_ID, APP_PATH, ENV_ID, ENV_PATH, GROUP_ID, OP_ID, ORG_ID, PLAN_ID, PROJECT_ID, REV_NEW, REV_OLD, SERVER_ID, TARGET_ID,
  access, application, environment, org, project, sessionStatus,
} from "../../../test/fixtures";
import { click, renderPage, settle, submit, typeInto } from "../../../test/render";
import { AcceptInvitationPanel, MembersPanel, ReaderPanel } from "./index";

const base = "/api/v1/organizations/" + ORG_ID;
const projectPath = base + "/projects/" + PROJECT_ID;
const invitations = base + "/member-invitations";
const invitePath = invitations + "/" + PLAN_ID;
const challenge = "/api/v1/auth/step-up/challenge";
const verify = "/api/v1/auth/step-up/verify";
const token = "cdn_invite_" + "A".repeat(43);
const proof = "b".repeat(43);
const me = sessionStatus().subjectRef;
const empty = { orgs: [], orgsComplete: false, currentOrg: undefined };
const item = project(PROJECT_ID, "sample");
item.metadata.generation = 7;

function organization(role: "admin" | "member") {
  const record = org(ORG_ID, "my-org");
  record.status.membershipRole = role;
  if (role === "member") record.status.readProjectRef = PROJECT_ID;
  return record;
}

function invitation() {
  const now = Date.now();
  return {
    id: PLAN_ID, role: "member", access: "read", userRef: TARGET_ID, projectRef: PROJECT_ID,
    phase: "Pending", generation: 1, createdAt: new Date(now).toISOString(), expiresAt: new Date(now + 600_000).toISOString(),
  };
}

const reader = {
  userRef: TARGET_ID, role: "member", access: "read", projectRef: PROJECT_ID, generation: 1,
  createdAt: new Date().toISOString(),
};

function stepUp() {
  const expiresAt = new Date(Date.now() + 120_000).toISOString();
  return {
    ["POST " + challenge]: json({ challengeId: PLAN_ID, expiresAt }),
    ["POST " + verify]: json({ proof, expiresAt }),
  };
}

function directory() {
  return {
    ["GET " + base]: json(organization("admin")),
    ["GET " + base + "/projects"]: json({ items: [item] }),
    ["GET " + base + "/members"]: json({ items: [
      { userRef: me, role: "admin", generation: 1, createdAt: reader.createdAt }, reader,
    ] }),
    ["GET " + invitations]: json({ items: [] }),
    ...stepUp(),
  };
}

function button(container: HTMLElement, label: string) {
  const found = Array.from(container.querySelectorAll("button")).find((b) => b.textContent === label);
  if (!found) throw new Error("Missing button " + label);
  return found;
}

async function confirm(form: HTMLFormElement) {
  const submitButton = form.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  expect(submitButton.disabled).toBe(true);
  await click(form.querySelector('input[type="checkbox"]')!);
  await typeInto(form.querySelector<HTMLInputElement>('input[name="totp"]')!, "123456");
  expect(submitButton.disabled).toBe(false);
  await submit(form);
}

async function checkAction(
  calls: RecordedRequest[], operation: string, targetRef: string, path: string, body: Record<string, string | number>,
) {
  const writes = calls.filter((r) => r.method === "POST");
  expect(writes.map((r) => r.path)).toEqual([challenge, verify, path]);
  expect(writes[0]!.body).toEqual({ operation, orgRef: ORG_ID, targetRef, requestDigest: await actionDigest(body) });
  expect(writes[1]!.body).toEqual({ challengeId: PLAN_ID, totp: "123456" });
  expect(writes[2]!.body).toEqual(body);
  expect(writes[2]!.headers["codename-step-up"]).toBe(proof);
  expect(writes[2]!.headers["idempotency-key"]).toBeTruthy();
  expect(writes.slice(0, 2).every((r) => !r.headers["codename-step-up"])).toBe(true);
  for (const request of calls) {
    expect(request.url).not.toContain(token);
    expect(request.url).not.toContain("123456");
  }
}

async function focus() {
  await act(async () => { window.dispatchEvent(new Event("focus")); });
  await settle();
}

describe("current organization access", () => {
  it("browses only the granted project, environments and apps even if the shell list is incomplete", async () => {
    let revoked = false;
    const { calls, container, text } = await renderPage(<ReaderPanel orgId={ORG_ID} />, {
      context: empty,
      routes: {
        ["GET " + base]: () => revoked ? problem(404, "E-RES-001") : json(organization("member")),
        ["GET " + projectPath]: json(item),
        ["GET " + projectPath + "/environments"]: json({ items: [environment(ENV_ID, "prod", PROJECT_ID)] }),
        ["GET " + ENV_PATH + "/applications"]: json({ items: [application()] }),
        ["GET " + APP_PATH]: json(application({ previewGroup: {
          uid: GROUP_ID, generation: 2,
          spec: { applicationRef: APP_ID, sourceRef: TARGET_ID, placementGroupRef: SERVER_ID, variablesEnvironmentRef: PLAN_ID, enabled: true,
            autoDeploy: true, maxActive: 2, ttlSeconds: 3600 },
          candidates: [{ number: 18, generation: 3, headSha: "d".repeat(40), phase: "active",
            expiresAt: "2099-01-01T00:00:00Z", applicationRef: REV_NEW, environmentRef: REV_OLD,
            operationRef: OP_ID, operationPhase: "Succeeded" }],
        } })),
      },
    });
    expect(text()).toContain("sample");
    expect(text()).toContain("prod");
    expect(calls).toHaveLength(3);
    await click(container.querySelector('button[aria-label^="환경 열기"]')!);
    await click(container.querySelector('button[aria-label^="앱 열기"]')!);
    expect(text()).toContain("관측된 세대");
    expect(text()).toContain("PR #18 미리보기 접속");
    expect(text()).not.toContain("공유");
    expect(container.querySelector("form")).toBeNull();
    expect(calls.map((r) => r.method + " " + r.path)).toEqual([
      base, projectPath, projectPath + "/environments", ENV_PATH + "/applications", APP_PATH,
    ].map((p) => "GET " + p));
    revoked = true;
    await focus();
    expect(calls.at(-1)?.path).toEqual(base);
    expect(text()).not.toContain("sample");
    expect(text()).not.toContain("관측된 세대");
    expect(text()).not.toContain("PR #18 미리보기 접속");
  });

  it("never loads administration data from an old administrator listing", async () => {
    const saved = organization("admin");
    const { calls, container } = await renderPage(<MembersPanel orgId={ORG_ID} />, {
      context: { currentOrg: saved, orgs: [saved] },
      routes: { ["GET " + base]: json(organization("member")) },
    });
    expect(calls.map((r) => r.path)).toEqual([base]);
    expect(container.querySelector("form")).toBeNull();
  });

  it("does not accept a project outside the server grant", async () => {
    const { text, calls } = await renderPage(<ReaderPanel orgId={ORG_ID} />, {
      routes: {
        ["GET " + base]: json(organization("member")),
        ["GET " + projectPath]: json(project(PLAN_ID, "unexpected-project")),
      },
    });
    expect(text()).not.toContain("unexpected-project");
    expect(calls.map((r) => r.path)).toEqual([base, projectPath]);
  });
});

describe("invitation handoff and access changes", () => {
  it("blocks issuance, acceptance and removal during a write lock or without MFA", async () => {
    for (const context of [{ access: access({ restoreLocked: true }) }, { session: { ...sessionStatus(), mfaVerified: false } }]) {
      const { container, text, calls } = await renderPage(<>
        <MembersPanel orgId={ORG_ID} />
        <AcceptInvitationPanel />
      </>, { context, routes: directory() });
      expect(text()).not.toContain("권한 회수");
      expect(container.querySelectorAll("form fieldset[disabled]")).toHaveLength(2);
      expect(calls.every((r) => r.method === "GET")).toBe(true);
    }
  });

  it("does not challenge for a partial or non-canonical invitation code", async () => {
    const { container, calls, text } = await renderPage(<AcceptInvitationPanel />, { routes: {} });
    const inputs = container.querySelectorAll("input");
    for (const [i, value] of [ORG_ID, PROJECT_ID, PLAN_ID].entries()) await typeInto(inputs[i]!, value);
    for (const code of [token.slice(0, -1), token.slice(0, -1) + "B"]) {
      await typeInto(inputs[3]!, code);
      await typeInto(inputs[4]!, "123456");
      await click(inputs[5]!);
      expect(text()).toContain("초대 코드 전체");
      expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(true);
      await submit(container.querySelector("form")!);
    }
    expect(calls).toHaveLength(0);
  });

  it("binds issuance to the reviewed project generation and forgets the receipt on role loss", async () => {
    let administrator = true;
    const { calls, container, text } = await renderPage(<MembersPanel orgId={ORG_ID} />, {
      routes: {
        ...directory(),
        ["GET " + base]: () => json(administrator ? organization("admin") : org(ORG_ID, "my-org")),
        ["POST " + invitations]: json({ invitation: invitation(), token }, 201),
      },
    });
    const form = container.querySelector("form")!;
    await typeInto(form.querySelector("input")!, TARGET_ID);
    const select = form.querySelector("select")!;
    await act(async () => {
      select.value = PROJECT_ID;
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await confirm(form);
    await checkAction(calls, "createMemberInvitation", TARGET_ID, invitations, {
      access: "read", baseGeneration: 7, projectRef: PROJECT_ID, role: "member", userRef: TARGET_ID,
    });
    const receipt = container.querySelector<HTMLInputElement>("input[data-private]")!;
    expect(receipt.type).toBe("password");
    expect(receipt.value).toBe(token);
    expect(receipt.readOnly).toBe(true);
    expect(text()).not.toContain(token);
    await click(button(container, "코드 보기"));
    expect(receipt.type).toBe("text");
    administrator = false;
    await focus();
    expect(container.querySelector("input[data-private]")).toBeNull();
    expect(container.querySelector("form")).toBeNull();
  });

  it.each([true, false])("accepts with no prior organization reads and clears credentials (success %s)", async (ok) => {
    const signOut = vi.fn();
    const { container, calls, text } = await renderPage(<AcceptInvitationPanel />, {
      context: { ...empty, signOut },
      routes: {
        ...stepUp(),
        ["POST " + invitePath + "/accept"]: ok ? json({ ...reader, userRef: me }) :
          problem(404, "E-RES-001", token, { detail: token + " 123456" }),
      },
    });
    expect(calls).toHaveLength(0);
    const form = container.querySelector("form")!;
    const inputs = form.querySelectorAll("input");
    for (const [i, value] of [ORG_ID, PROJECT_ID, PLAN_ID, token].entries()) await typeInto(inputs[i]!, value);
    await confirm(form);
    await checkAction(calls, "acceptMemberInvitation", PLAN_ID, invitePath + "/accept", {
      baseGeneration: 1, projectRef: PROJECT_ID, token,
    });
    expect(signOut).toHaveBeenCalledTimes(ok ? 1 : 0);
    expect(text()).not.toContain(token);
    expect(text()).not.toContain("123456");
    if (ok) {
      expect(container.querySelector("form")).toBeNull();
    } else {
      expect(text()).toContain("E-RES-001");
      expect(container.querySelector<HTMLInputElement>("input[data-private]")?.value).toBe("");
      expect(container.querySelector<HTMLInputElement>('[name="totp"]')?.value).toBe("");
    }
  });

  it.each([true, false])("requires separate consent and proof for withdrawing a grant or a pending invitation (grant %s)", async (grant) => {
    const row = invitation();
    const label = grant ? "권한 회수" : "초대 취소";
    const path = (grant ? base + "/members/" + TARGET_ID : invitePath) + "/revoke";
    const { calls, container } = await renderPage(<MembersPanel orgId={ORG_ID} />, {
      routes: {
        ...directory(),
        ["GET " + invitations]: json({ items: [row] }),
        ["POST " + path]: json(grant ? { ...reader, revokedAt: new Date().toISOString(), generation: 2 } :
          { ...row, generation: 2, phase: "Revoked" }),
      },
    });
    expect(Array.from(container.querySelectorAll("button")).filter((b) => b.textContent === "권한 회수")).toHaveLength(1);
    await click(button(container, label));
    await confirm(container.querySelector<HTMLFormElement>('form[aria-label="' + label + '"]')!);
    await checkAction(calls, grant ? "revokeMember" : "revokeMemberInvitation", grant ? TARGET_ID : PLAN_ID, path, {
      baseGeneration: 1,
    });
    expect(calls.filter((r) => r.path === invitations)).toHaveLength(2);
  });
});
