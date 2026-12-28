import { describe, expect, it } from "vitest";
import { json, pageNumber, problem } from "../../../test/fake-fetch";
import { ORG_ID } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { ApprovalsPage } from "./ApprovalsPage";
import { approval, changePlan as plan, PLAN_DIGEST as DIGEST } from "../../../test/fixtures";

const LIST = `GET /api/v1/organizations/${ORG_ID}/approvals`;
const planRoute = (id: string) => `GET /api/v1/change-plans/${id}`;
const FUTURE = "2999-01-01T00:00:00Z";
const PAST = "2000-01-01T00:00:00Z";
const PLAN_A = "00000000-0000-4000-8000-000000000911";
const PLAN_B = "00000000-0000-4000-8000-000000000912";
const PLAN_C = "00000000-0000-4000-8000-000000000913";
const ID_A = "00000000-0000-4000-8000-0000000000f1";
const ID_B = "00000000-0000-4000-8000-0000000000f2";
const ID_C = "00000000-0000-4000-8000-0000000000f3";

const render = (routes: Parameters<typeof renderPage>[1]["routes"], query: Record<string, string> = {}) =>
  renderPage(<ApprovalsPage params={{ org: ORG_ID }} query={query} />, { routes });

const rows = (page: { container: HTMLElement }) => [...page.container.querySelectorAll("tbody tr")];

const routes = () => ({
  [LIST]: json({
    items: [
      approval({ phase: "Consumed", expiresAt: FUTURE }, { id: ID_C, planRef: PLAN_C, name: "approval-c" }),
      approval({ expiresAt: FUTURE }, { id: ID_A, planRef: PLAN_A, name: "approval-a" }),
      approval({ expiresAt: FUTURE }, { id: ID_B, planRef: PLAN_B, name: "approval-b" }),
    ],
  }),
  [planRoute(PLAN_A)]: json(plan({ expiresAt: FUTURE }, "wiki-first-deploy", PLAN_A)),
  [planRoute(PLAN_B)]: json(plan({ phase: "Superseded", risk: "destructive", subjectName: "web", requiredApprovals: [] }, "web-r13", PLAN_B)),
  [planRoute(PLAN_C)]: json(plan({ phase: "Applied", operationRef: "00000000-0000-4000-8000-000000000801" }, "api-r15", PLAN_C)),
});

describe("SC-14 approval inbox", () => {
  it("lists requests with plan name, state, target, difference, risk, required approvals and a link", async () => {
    const page = await render(routes());
    const table = page.container.querySelector("table");
    expect(table?.querySelector("caption")?.textContent).toBe("승인 요청");
    const body = rows(page);
    expect(body).toHaveLength(3);
    // pending first, then the rest
    expect(body.map((r) => r.querySelector("a")?.textContent)).toEqual(["wiki-first-deploy", "api-r15", "web-r13"]);
    expect(body[0]?.textContent).toContain("Pending");
    expect(body[0]?.textContent).toContain("Application");
    expect(body[0]?.textContent).toContain("추가 1 · 변경 1 · 삭제 0");
    expect(body[0]?.textContent).toContain("변경");
    expect(body[0]?.textContent).toContain("사람 승인");
    expect(body[0]?.textContent).toContain("새 MFA");
    expect(body[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/approvals/${ID_A}`);
    // a superseded plan is marked as such
    expect(body[2]?.textContent).toContain("Superseded");
    expect(body[2]?.textContent).toContain("파괴적");
    expect(body[1]?.textContent).toContain("Consumed");
    expect(page.text()).not.toMatch(/executed|실행됨/);
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
    expect(page.text()).toContain(`codename approval list --org-id ${ORG_ID}`);
  });

  it("derives Expired for a pending request whose time has passed", async () => {
    const page = await render({
      [LIST]: json({ items: [approval({ expiresAt: PAST }, { id: ID_A, planRef: PLAN_A })] }),
      [planRoute(PLAN_A)]: json(plan({ expiresAt: FUTURE }, "late", PLAN_A)),
    });
    expect(rows(page)[0]?.textContent).toContain("Expired");
  });

  it("filters by state from the query string and counts each state", async () => {
    const page = await render(routes(), { status: "pending" });
    expect(rows(page)).toHaveLength(1);
    expect(rows(page)[0]?.textContent).toContain("wiki-first-deploy");
    const nav = page.container.querySelector("nav");
    expect(nav?.textContent).toContain("전체3");
    expect(nav?.textContent).toContain("대기 중1");
    expect(nav?.textContent).toContain("대체됨1");
    const links = [...(nav?.querySelectorAll("a") ?? [])];
    expect(links.find((a) => a.textContent?.startsWith("대체됨"))?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/approvals?status=superseded`);
    expect(links.find((a) => a.getAttribute("aria-current") === "true")?.textContent).toContain("대기 중");
  });

  it("keeps a request of a stale plan out of pending and shows it as outdated", async () => {
    const stale = () => ({
      ...routes(),
      [planRoute(PLAN_A)]: json(plan({ phase: "Stale", expiresAt: FUTURE }, "wiki-first-deploy", PLAN_A)),
    });
    const pending = await render(stale(), { status: "pending" });
    expect(rows(pending)).toHaveLength(0);
    expect(pending.container.querySelector("nav")?.textContent).toContain("계획 만료1");
    const outdated = await render(stale(), { status: "outdated" });
    expect(rows(outdated)).toHaveLength(1);
    expect(rows(outdated)[0]?.textContent).toContain("wiki-first-deploy");
    expect(rows(outdated)[0]?.textContent).toContain("Outdated");
  });

  it("says so when no request has the chosen state", async () => {
    const page = await render(routes(), { status: "denied" });
    expect(page.container.querySelector("table")).toBeNull();
    expect(page.text()).toContain("이 상태의 승인 요청이 없습니다");
  });

  it("still lists a request whose plan could not be read", async () => {
    const page = await render({
      [LIST]: json({ items: [approval({ expiresAt: FUTURE }, { id: ID_A, planRef: PLAN_A, name: "approval-orphan" })] }),
      [planRoute(PLAN_A)]: problem(404, "E-RES-001", "not found"),
    });
    expect(rows(page)).toHaveLength(1);
    expect(rows(page)[0]?.textContent).toContain("approval-orphan");
    expect(rows(page)[0]?.textContent).toContain("계획을 읽지 못했습니다");
    expect(rows(page)[0]?.textContent).toContain("Pending");
  });

  it("renders text from the API as text", async () => {
    const hostile = `<img src=x onerror="alert(1)">`;
    const page = await render({
      [LIST]: json({ items: [approval({ expiresAt: FUTURE }, { id: ID_A, planRef: PLAN_A })] }),
      [planRoute(PLAN_A)]: json(plan({}, hostile, PLAN_A)),
    });
    expect(page.container.querySelector("img")).toBeNull();
    expect(page.text()).toContain(hostile);
  });

  it("says so when the list was cut off at the page cap", async () => {
    const page = await render({
      [LIST]: (request) =>
        json({ items: [approval({ expiresAt: FUTURE }, { id: `00000000-0000-4000-8000-${String(pageNumber(request)).padStart(12, "0")}`, planRef: PLAN_A })], nextPageToken: `t${pageNumber(request)}` }),
      [planRoute(PLAN_A)]: json(plan({}, "p", PLAN_A)),
    });
    expect(page.text()).toContain("항목이 많아 앞쪽");
  });

  it("explains an empty inbox and points at the CLI", async () => {
    const page = await render({ [LIST]: json({ items: [] }) });
    expect(page.text()).toContain("승인 요청이 없습니다");
    expect(page.text()).toContain("codename approval list");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({ [LIST]: () => (fail ? problem(503, "E-PLATFORM-002", "unavailable", { retryable: true }) : json({ items: [] })) });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-PLATFORM-002");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("승인 요청이 없습니다");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [LIST]: () => new Promise<Response>(() => undefined) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });

  it("keeps the digest out of the list (it belongs to the request's own screen)", async () => {
    const page = await render(routes());
    expect(page.text()).not.toContain(DIGEST);
  });
});
