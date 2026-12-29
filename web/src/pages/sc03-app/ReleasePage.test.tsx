import { act } from "react";
import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage, submit } from "../../../test/render";
import { ReleasePage } from "./ReleasePage";
import {
  access,
  APP_ID,
  APP_PATH,
  application,
  changePlan,
  ENV_ID,
  newRelease,
  ORG_ID,
  PLACEMENT_API,
  PLACEMENT_WORKER,
  PROJECT_ID,
  RELEASE_NEW,
  REV_NEW,
  REV_OLD,
  revision,
  SERVER_ID,
  target,
  TARGET_ID,
} from "../../../test/fixtures";

const PARAMS = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID, release: RELEASE_NEW };
const RELEASE_PATH = `${APP_PATH}/releases/${RELEASE_NEW}`;
const routes = (over: Record<string, () => Response | Promise<Response>> | Record<string, Response> = {}) => ({
  [`GET ${RELEASE_PATH}`]: json(newRelease()),
  [`GET ${APP_PATH}`]: json(application()),
  [`GET ${APP_PATH}/revisions`]: json({ items: [revision(REV_NEW, "api-v2"), revision(REV_OLD, "api-v1")] }),
  [`GET /api/v1/organizations/${ORG_ID}/targets`]: json({ items: [target()] }),
  ...over,
});
const page = (over?: Parameters<typeof routes>[0]) => renderPage(<ReleasePage params={PARAMS} query={{}} />, { routes: routes(over) });

describe("SC-03 release", () => {
  it("keeps rollback details visible and hides the form during a write lock", async () => {
    const p = await renderPage(<ReleasePage params={PARAMS} query={{}} />, {
      routes: routes(), context: { access: access({ upgradeFailureLocked: true }) },
    });
    expect(p.text()).toContain("쓰기가 잠겨");
    expect(p.text()).toContain("api-v2");
    expect(p.container.querySelector("form")).toBeNull();
    expect(p.calls.every((call) => call.method === "GET")).toBe(true);
  });

  it("shows the revision, per-placement and per-target state, timing and the rollback commands", async () => {
    const p = await page();
    const text = p.text();
    expect(p.container.querySelector("h1")?.textContent).toBe("api-r2");
    expect(text).toContain("api-v2");
    expect(text).toContain("abcdef1234567890abcdef1234567890abcdef12");
    expect(text).toContain("sha256:0123456789abcdef");
    // Placement rows carry the declared name (ApplicationStatus.placements) with the UID kept, and show active vs last healthy.
    expect(text).toContain("배치");
    expect(p.container.querySelector(`[title="${PLACEMENT_API}"]`)).not.toBeNull();
    expect(text).toContain("api-seoul");
    // The target is shown by name (a server target is named after its server), with the UID kept.
    expect(text).toContain("seoul-app-01");
    expect(p.container.querySelector(`[title="${SERVER_ID}"]`)).not.toBeNull();
    expect(text).toContain("활성과 마지막 정상이 다름");
    expect(text).toContain("Shift");
    expect(text).toContain("받는 중");
    expect(text).toContain(`codename release rollback ${APP_ID} --placement-id ${PLACEMENT_API} --revision-id ${REV_OLD} --base-generation 3 --dry-run --org ${ORG_ID} --project ${PROJECT_ID} --environment ${ENV_ID}`);
    expect(text).not.toContain("rollback.json");
    expect(text).toContain(`codename plan apply <plan-id> --plan-digest <digest>`);
    expect(text).toContain("위험 등급과 승인 요건");
    expect(text).toContain("롤백 후보입니다");
    const hrefs = [...p.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/servers/${SERVER_ID}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`);
    expect(hrefs).toContain(`#/operations?org=${ORG_ID}&app=${APP_ID}`);
  });

  it("plans a rollback for the exact prior revision and leaves execution to plan review", async () => {
    const plan = changePlan();
    plan.spec.subjectRef.uid = APP_ID;
    const path = `${APP_PATH}/releases/rollback/plan`;
    const p = await page({ [`POST ${path}`]: json(plan, 201) });
    await submit(p.container.querySelector("form")!);
    expect(p.calls.filter((c) => c.method !== "GET")).toMatchObject([{
      method: "POST", path, body: { baseGeneration: 3, placementRef: PLACEMENT_API, revisionRef: REV_OLD },
    }]);
    expect(window.location.hash).toBe(`#/change-plans/${plan.metadata.uid}`);
  });

  it("requires a single placement when several can roll back, and binds its exact previous revision", async () => {
    const p = await page({
      [`GET ${RELEASE_PATH}`]: json(newRelease({
        placements: [
          { placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_OLD },
          { placementRef: PLACEMENT_WORKER, activeRevision: REV_OLD, lastHealthyRevision: REV_OLD, rollbackRevision: REV_NEW },
        ],
      })),
    });
    const initialRequests = p.calls.length;
    expect(p.text()).not.toContain("codename release rollback");
    expect(p.text()).not.toContain("codename plan apply");
    const choice = p.container.querySelector<HTMLOptionElement>(`option[value="${PLACEMENT_WORKER}"]`)!.closest("select")!;
    await act(async () => {
      choice.value = PLACEMENT_WORKER;
      choice.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(p.text()).toContain(`--placement-id ${PLACEMENT_WORKER} --revision-id ${REV_NEW} --base-generation 3 --dry-run`);
    expect(p.text()).not.toContain(`--placement-id ${PLACEMENT_API}`);
    expect(p.text()).toContain("이미지 비교 불가");
    expect(p.calls).toHaveLength(initialRequests);
    expect(p.calls.every((c) => c.method === "GET")).toBe(true);
  });

  it("discards a rollback selection on cancel and gives focus back to the launcher", async () => {
    const p = await page();
    await click([...p.container.querySelectorAll("button")].find((b) => b.textContent === "취소")!);
    expect(p.container.querySelector("form")).toBeNull();
    expect(document.activeElement?.textContent).toBe("이전 버전 복귀");
    await click(document.activeElement!);
    expect(p.container.querySelector("form")).not.toBeNull();
    expect(p.calls.every((c) => c.method === "GET")).toBe(true);
  });

  it("keeps unknown traffic and unknown placement health separate from explicit negative observations", async () => {
    const p = await page({
      [`GET ${RELEASE_PATH}`]: json(newRelease({
        placements: [{ placementRef: PLACEMENT_API, activeRevision: REV_NEW }],
        targets: [
          { targetRef: TARGET_ID, ready: true },
          { targetRef: TARGET_ID, ready: false, serving: true, phase: "Verify", revisionRef: REV_OLD },
        ],
      })),
    });
    expect(p.text()).toContain("2개 중 1개 준비됨");
    expect(p.text()).toContain("1개 트래픽 관측 없음");
    expect(p.text()).toContain("1개가 목표와 다른 리비전에서 트래픽을 받습니다");
    expect(p.text()).not.toContain("같음");
  });

  it("suppresses rollback commands for a response outside the requested scope", async () => {
    const release = newRelease();
    release.metadata.environment = ORG_ID;
    const p = await page({ [`GET ${RELEASE_PATH}`]: json(release) });
    expect(p.text()).toContain("범위가 일치하지 않아");
    expect(p.text()).not.toContain("codename release rollback");
  });

  it("says when there is nothing to roll back to and no target is observed", async () => {
    const p = await page({
      [`GET ${RELEASE_PATH}`]: json(
        newRelease({
          placements: [{ placementRef: "00000000-0000-4000-8000-0000000000d1", activeRevision: REV_NEW, lastHealthyRevision: REV_NEW }],
          targets: [],
        }),
      ),
    });
    expect(p.text()).toContain("되돌릴 이전 정상 리비전이 없습니다");
    expect(p.text()).toContain("관측된 대상이 없습니다");
    expect(p.text()).not.toContain("codename release rollback");
  });

  it("falls back to UIDs when the secondary lists fail", async () => {
    const down = () => problem(503, "E-SYS-002", "down");
    const p = await page({
      [`GET ${APP_PATH}`]: down,
      [`GET ${APP_PATH}/revisions`]: down,
          [`GET /api/v1/organizations/${ORG_ID}/targets`]: down,
    });
    expect(p.container.querySelector('[role="alert"]')).toBeNull();
    expect(p.container.querySelector(`[title="${PLACEMENT_API}"]`)).not.toBeNull();
    expect(p.text()).toContain("대상 종류 미확인");
    expect(p.text()).toContain("앱 선언을 불러오지 못해");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const p = await page({ [`GET ${RELEASE_PATH}`]: () => (fail ? problem(404, "E-RES-001", "릴리스를 찾을 수 없습니다") : json(newRelease())) });
    expect(p.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    fail = false;
    const retry = [...p.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(p.container.querySelector("h1")?.textContent).toBe("api-r2");
  });

  it("renders a loading state first", async () => {
    const p = await page({ [`GET ${RELEASE_PATH}`]: () => new Promise<Response>(() => undefined) });
    expect(p.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
