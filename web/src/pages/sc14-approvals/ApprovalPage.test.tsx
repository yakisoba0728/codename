import { afterEach, describe, expect, it, vi } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { ORG_ID } from "../../../test/fixtures";
import { act } from "react";
import { click, renderPage } from "../../../test/render";
import { ApprovalPage } from "./ApprovalPage";
import {
  approval,
  APPROVAL_APP_ID as APP_ID,
  APPROVAL_ID,
  APPROVAL_PLAN_ID as PLAN_ID,
  changePlan as plan,
  OP_ID,
  PLAN_DIGEST as DIGEST,
} from "../../../test/fixtures";

const ONE = `GET /api/v1/organizations/${ORG_ID}/approvals/${APPROVAL_ID}`;
const PLAN = `GET /api/v1/change-plans/${PLAN_ID}`;
const FUTURE = "2999-01-01T00:00:00Z";
const PAST = "2000-01-01T00:00:00Z";

const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<ApprovalPage params={{ org: ORG_ID, approval: APPROVAL_ID }} query={{}} />, { routes });

const notes = (page: { container: HTMLElement }) => [...page.container.querySelectorAll('[role="note"]')].map((n) => n.textContent ?? "");
const hrefs = (page: { container: HTMLElement }) => [...page.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));

afterEach(() => vi.useRealTimers());

describe("SC-14 approval request", () => {
  it("shows a pending request with its plan, target, risk, expiry, digest and the CLI to decide", async () => {
    const page = await render({ [ONE]: json(approval({ expiresAt: FUTURE })), [PLAN]: json(plan({ risk: "sensitive", expiresAt: FUTURE })) });
    const text = page.text();
    expect(page.container.querySelector("h1")?.textContent).toContain("approval-first-deploy-wiki");
    expect(text).toContain("Pending");
    expect(text).toContain("first-deploy-wiki");
    expect(text).toContain("Application");
    expect(text).toContain("민감");
    expect(text).toContain(PLAN_ID);
    expect(text).toContain(DIGEST);
    expect(text).toContain("후 만료");
    expect(text).toContain("사람 승인");
    expect(text).toContain("새 MFA");
    expect(text).toContain(`codename approval approve ${APPROVAL_ID} --org-id ${ORG_ID} --plan-digest ${DIGEST}`);
    expect(text).toContain(`codename approval deny ${APPROVAL_ID} --org-id ${ORG_ID} --plan-digest ${DIGEST}`);
    // links: plan review (SC-08), the target (SC-03), back to the inbox
    expect(hrefs(page)).toContain(`#/change-plans/${PLAN_ID}`);
    expect(hrefs(page)).toContain(`#/orgs/${ORG_ID}/approvals`);
    expect(hrefs(page).some((h) => h?.endsWith(`/apps/${APP_ID}`))).toBe(true);
    // differences: paths only, with a link for the values
    expect(text).toContain("/spec/services/wiki/image");
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
    expect(text).not.toMatch(/executed|실행됨/);
  });

  it("marks an approval of a superseded plan as superseded and offers no approve command", async () => {
    const page = await render({ [ONE]: json(approval({ expiresAt: FUTURE })), [PLAN]: json(plan({ phase: "Superseded" })) });
    expect(page.text()).toContain("Superseded");
    expect(page.text()).toContain("대체된 계획");
    expect(page.text()).toContain("대체됐습니다");
    expect(page.text()).not.toContain("codename approval approve");
  });

  it("offers no approve or apply command when the plan is stale, and says the request is outdated", async () => {
    const page = await render({ [ONE]: json(approval({ phase: "Approved", expiresAt: FUTURE })), [PLAN]: json(plan({ phase: "Stale", expiresAt: FUTURE })) });
    expect(page.text()).toContain("Outdated");
    expect(page.text()).toContain("더 이상 적용될 수 없습니다");
    expect(page.text()).not.toContain("codename plan apply");
    expect(page.text()).not.toContain("codename approval approve");
  });

  it("stops offering the approve command once the request expires while the page is open", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "Date"], shouldAdvanceTime: true });
    const soon = new Date(Date.now() + 5000).toISOString();
    const page = await render({ [ONE]: json(approval({ expiresAt: soon })), [PLAN]: json(plan({ expiresAt: FUTURE })) });
    expect(page.text()).toContain("codename approval approve");
    await act(async () => {
      vi.advanceTimersByTime(6000);
    });
    expect(page.text()).not.toContain("codename approval approve");
    expect(page.text()).toContain("Expired");
  });

  it("links the operation of an approval that was used, and says it is not the execution", async () => {
    const page = await render({
      [ONE]: json(approval({ phase: "Consumed", expiresAt: FUTURE, decidedAt: "2026-12-15T01:00:00Z", actorRef: "00000000-0000-4000-8000-0000000000aa" })),
      [PLAN]: json(plan({ phase: "Applied", operationRef: OP_ID })),
    });
    expect(page.text()).toContain("Consumed");
    expect(page.text()).toContain("실행이 아닙니다");
    expect(hrefs(page).filter((h) => h === `#/operations/${OP_ID}`).length).toBeGreaterThanOrEqual(1);
    expect(page.text()).not.toContain("codename approval approve");
    expect(page.text()).toContain("결정한 사람");
  });

  it("tells an approved request how to apply it", async () => {
    const page = await render({ [ONE]: json(approval({ phase: "Approved", expiresAt: FUTURE })), [PLAN]: json(plan({ phase: "Ready", expiresAt: FUTURE })) });
    expect(page.text()).toContain(`codename plan apply ${PLAN_ID} --plan-digest ${DIGEST} --approval-ref ${APPROVAL_ID}`);
    expect(page.text()).toContain("원래 요청자");
  });

  it("shows denied and expired requests without a decision command", async () => {
    const denied = await render({ [ONE]: json(approval({ phase: "Denied", expiresAt: FUTURE })), [PLAN]: json(plan({ phase: "Denied" })) });
    expect(denied.text()).toContain("거부된 요청");
    expect(denied.text()).not.toContain("codename approval approve");
    denied.root.unmount();

    const expired = await render({ [ONE]: json(approval({ expiresAt: PAST })), [PLAN]: json(plan({ expiresAt: FUTURE })) });
    expect(expired.text()).toContain("Expired");
    expect(expired.text()).toContain("전에 만료");
    expect(expired.text()).not.toContain("codename approval approve");
  });

  it("warns when the plan's digest is not the one the request is bound to", async () => {
    const page = await render({
      [ONE]: json(approval({ expiresAt: FUTURE })),
      [PLAN]: json(plan({ digest: `sha256:${"cd".repeat(32)}`, expiresAt: FUTURE })),
    });
    expect(notes(page).join(" ")).toContain("digest가 이 요청에 결속된 값과 다릅니다");
  });

  it("still shows the request when its plan cannot be read", async () => {
    const page = await render({ [ONE]: json(approval({ expiresAt: FUTURE })), [PLAN]: problem(404, "E-RES-001", "gone") });
    expect(page.text()).toContain("계획을 읽지 못했습니다");
    expect(page.text()).toContain(DIGEST);
    expect(hrefs(page)).toContain(`#/change-plans/${PLAN_ID}`);
  });

  it("renders approval and plan text as text", async () => {
    const hostile = `<img src=x onerror="alert(1)">`;
    const page = await render({ [ONE]: json(approval({ expiresAt: FUTURE }, { name: hostile })), [PLAN]: json(plan({}, hostile)) });
    expect(page.container.querySelector("img")).toBeNull();
    expect(page.text()).toContain(hostile);
  });

  it("shows the error code for a missing request and retries", async () => {
    let fail = true;
    const page = await render({
      [ONE]: () => (fail ? problem(404, "E-RES-001", "not found") : json(approval({ expiresAt: FUTURE }))),
      [PLAN]: json(plan()),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("Pending");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [ONE]: () => new Promise<Response>(() => undefined) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
