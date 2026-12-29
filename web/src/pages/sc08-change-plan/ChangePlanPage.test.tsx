import { describe, expect, it } from "vitest";
import type { ChangePlan } from "@/api/types";
import { json, problem } from "../../../test/fake-fetch";
import { ORG_ID } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { ChangePlanPage } from "./ChangePlanPage";

type Plan = ChangePlan;
const HOSTILE = `<img src=x onerror="alert(1)"><a ${"hr" + "ef"}="https://evil.example">go</a>`;
const PLAN_ID = "00000000-0000-4000-8000-000000000902";
const APP_ID = "00000000-0000-4000-8000-000000000508";
const OP_ID = "00000000-0000-4000-8000-000000000801";
const PROJECT_ID = "00000000-0000-4000-8000-000000000302";
const ENV_ID = "00000000-0000-4000-8000-000000000404";
const ROUTE = `GET /api/v1/change-plans/${PLAN_ID}`;

const block = (text: string, extra: { truncated?: boolean; source?: string } = {}) => ({
  untrusted: true as const,
  source: extra.source ?? "plan",
  text,
  truncated: extra.truncated ?? false,
});

function plan(status: Partial<Plan["status"]> = {}, subject: Plan["spec"]["subjectRef"] | undefined = undefined): Plan {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "ChangePlan",
    metadata: {
      uid: PLAN_ID,
      name: "first-deploy-wiki",
      generation: 1,
      resourceVersion: "1",
      createdAt: "2026-12-14T01:00:00Z",
      updatedAt: "2026-12-14T01:05:00Z",
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
    },
    spec: { subjectRef: subject ?? { kind: "Application", uid: APP_ID } },
    status: {
      phase: "AwaitingApproval",
      observedGeneration: 1,
      conditions: [],
      digest: "sha256:" + "ab".repeat(32),
      diff: [
        { path: "/spec/services/wiki", change: "add", after: block("type: web\nimage: wiki") },
        {
          path: "/spec/services/wiki/image",
          change: "replace",
          before: block("old-image"),
          after: block("new-image", { truncated: true, source: "registry" }),
        },
        { path: "/servers/busan", change: "remove", before: block("roles: [workload]") },
      ],
      impact: "rolling",
      risk: "sensitive",
      irreversible: false,
      expiresAt: "2999-01-01T00:00:00Z",
      baseGeneration: 3,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
      ...status,
    } as Plan["status"],
  } as Plan;
}

const render = (response: Response | (() => Response)) =>
  renderPage(<ChangePlanPage params={{ plan: PLAN_ID }} query={{}} />, { routes: { [ROUTE]: response } });

describe("SC-08 change review", () => {
  it("shows the summary, impact, risk, approvals and the CLI step instead of a button", async () => {
    const page = await render(json(plan()));
    const text = page.text();
    expect(text).toContain("AwaitingApproval");
    expect(text).toContain("first-deploy-wiki");
    expect(text).toContain("sha256:" + "ab".repeat(32));
    expect(text).toContain("롤링·무중단 목표");
    expect(text).toContain("민감");
    expect(text).toContain("rolling");
    expect(text).toContain("sensitive");
    expect(text).toContain("사람 승인");
    expect(text).toContain("새 MFA");
    expect(text).toContain("codename approval list");
    expect(text).toContain(`codename plan show ${PLAN_ID} -o json`);
    expect(text).not.toContain("codename plan apply");
    // Read-only: no control changes state; the only buttons are refresh and copy.
    const labels = [...page.container.querySelectorAll("button")].map((b) => b.textContent);
    expect(labels).not.toContain("승인");
    expect(page.container.querySelector("form")).toBeNull();
    expect(page.container.querySelector('a[href$="/apps/' + APP_ID + '"]')?.getAttribute("href")).toBe(
      `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`,
    );
    // The plan is read once; the only other requests are the name lookups of its target and scope (all GET).
    expect(page.calls.filter((c) => c.path === ROUTE.slice(4))).toHaveLength(1);
    expect(page.calls.every((c) => c.method === "GET")).toBe(true);
  });

  it("names the target and the scope when the names can be read, keeping the IDs", async () => {
    const ORG = `/api/v1/organizations/${ORG_ID}`;
    const meta = (uid: string, name: string) => ({ uid, name, org: ORG_ID, generation: 1, resourceVersion: "1", createdAt: "2026-12-14T00:00:00Z", updatedAt: "2026-12-14T00:00:00Z" });
    const page = await renderPage(<ChangePlanPage params={{ plan: PLAN_ID }} query={{}} />, {
      routes: {
        [ROUTE]: json(plan()),
        [`GET ${ORG}/projects/${PROJECT_ID}`]: json({ metadata: meta(PROJECT_ID, "storefront") }),
        [`GET ${ORG}/projects/${PROJECT_ID}/environments/${ENV_ID}`]: json({ metadata: meta(ENV_ID, "staging") }),
        [`GET ${ORG}/projects/${PROJECT_ID}/environments/${ENV_ID}/applications/${APP_ID}`]: json({ metadata: meta(APP_ID, "wiki") }),
      },
    });
    const text = page.text();
    for (const name of ["wiki", "storefront", "staging", "acme"]) expect(text).toContain(name);
    for (const uid of [APP_ID, PROJECT_ID, ENV_ID, ORG_ID]) expect(page.container.querySelector(`[title="${uid}"]`)).not.toBeNull();
  });

  it("groups the differences by target and marks each change with a word", async () => {
    const page = await render(json(plan()));
    const groups = [...page.container.querySelectorAll("section h3")].map((h) => h.textContent);
    expect(groups).toEqual(["/spec/services/wiki", "/servers/busan"]);
    const badges = [...page.container.querySelectorAll("[data-change]")].map((b) => `${b.getAttribute("data-change")}:${b.textContent}`);
    expect(badges).toEqual(["add:추가", "replace:변경", "remove:삭제"]);
    const text = page.text();
    expect(text).toContain("추가 1 · 변경 1 · 삭제 1");
    expect(text).toContain("/spec/services/wiki/image");
    expect(text).toContain("old-image");
    expect(text).toContain("new-image");
    expect(text).toContain("출처: registry");
    expect(text).toContain("일부 생략");
    expect(text).toContain("이전 값 없음");
    expect(text).toContain("이후 값 없음");
  });

  it("collapses a long value and expands it on request", async () => {
    const long = Array.from({ length: 12 }, (_, i) => `line-${i}`).join("\n");
    const page = await render(
      json(plan({ diff: [{ path: "/spec/services/wiki", change: "add", after: block(long) }] })),
    );
    expect(page.text()).toContain("line-5");
    expect(page.text()).not.toContain("line-6");
    const toggle = [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("12줄 모두 보기"));
    expect(toggle?.getAttribute("aria-expanded")).toBe("false");
    await click(toggle as HTMLButtonElement);
    expect(page.text()).toContain("line-11");
    expect(toggle?.getAttribute("aria-expanded")).toBe("true");
  });

  it("renders plan values as text, never as markup", async () => {
    const page = await render(
      json(plan({ diff: [{ path: "/spec/x", change: "add", after: block(HOSTILE) }] })),
    );
    expect(page.container.querySelector("img")).toBeNull();
    expect(page.container.querySelector("a[target], a[rel]")).toBeNull();
    expect([...page.container.querySelectorAll("a")].some((a) => a.textContent === "go")).toBe(false);
    expect(page.text()).toContain(HOSTILE);
  });

  it("links an applied plan to its operation and has no command to run", async () => {
    const page = await render(json(plan({ phase: "Applied", operationRef: OP_ID, requiredApprovals: [] })));
    const links = [...page.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(links).toContain(`#/operations/${OP_ID}`);
    expect(page.text()).toContain("이미 적용한 계획입니다");
    expect(page.text()).toContain("필요한 승인이 없습니다");
    expect(page.text()).not.toContain("codename plan apply");
  });

  it("shows an expired destructive plan with its warning and no apply command", async () => {
    const page = await render(
      json(
        plan(
          {
            phase: "Expired",
            risk: "destructive",
            impact: "disruptive",
            irreversible: true,
            subjectName: "busan-app-03",
            expiresAt: "2020-01-01T00:00:00Z",
          },
          { kind: "Server", uid: "00000000-0000-4000-8000-000000000108" },
        ),
      ),
    );
    const text = page.text();
    expect(text).toContain("Expired");
    expect(text).toContain("전에 만료");
    expect(text).toContain("되돌릴 수 없음");
    expect(text).toContain("파괴적");
    expect(text).toContain("busan-app-03");
    expect(text).toContain("다시 계획해 새 계획을 만듭니다");
    expect(text).not.toContain("codename plan apply");
    expect(page.container.querySelector(`a[href="#/orgs/${ORG_ID}/servers/00000000-0000-4000-8000-000000000108"]`)).not.toBeNull();
  });

  it("shows the domain ownership TXT challenge", async () => {
    const page = await render(
      json(
        plan({
          phase: "Planned",
          ownershipChallenge: { txtName: "_codename-challenge.www.example", txtValue: "abc123", expiresAt: "2026-12-21T00:00:00Z" },
        }),
      ),
    );
    expect(page.text()).toContain("_codename-challenge.www.example");
    expect(page.text()).toContain("abc123");
    expect(page.text()).toContain(`codename plan apply ${PLAN_ID}`);
  });

  it("says so when the plan has no differences", async () => {
    const page = await render(json(plan({ diff: [] })));
    expect(page.text()).toContain("이 계획에는 변경 차이가 없습니다");
    expect(page.container.querySelector("[data-change]")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render(() => (fail ? problem(404, "E-RES-001", "변경 계획을 찾을 수 없습니다") : json(plan())));
    const alert = page.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("변경 계획을 찾을 수 없습니다");
    expect(alert?.textContent).toContain("E-RES-001");

    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("first-deploy-wiki");
  });

  it("renders a loading state first", async () => {
    const page = await renderPage(<ChangePlanPage params={{ plan: PLAN_ID }} query={{}} />, {
      routes: { [ROUTE]: () => new Promise<Response>(() => undefined) },
    });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
