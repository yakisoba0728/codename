import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ReleasePage } from "./ReleasePage";
import {
  APP_ID,
  APP_PATH,
  application,
  ENV_ID,
  newRelease,
  ORG_ID,
  PLACEMENT_API,
  PROJECT_ID,
  RELEASE_NEW,
  REV_NEW,
  REV_OLD,
  revision,
  SERVER_ID,
  target,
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
  it("shows the revision, per-placement and per-target state, timing and the rollback commands", async () => {
    const p = await page();
    const text = p.text();
    expect(p.container.querySelector("h1")?.textContent).toBe("api-r2");
    expect(text).toContain("api-v2");
    expect(text).toContain("abcdef1234567890abcdef1234567890abcdef12");
    expect(text).toContain("sha256:0123456789abcdef");
    // Placement rows carry the placement UID under a neutral label (the API has no placement name) and show active vs last healthy.
    expect(text).toContain("배치");
    expect(p.container.querySelector(`[title="${PLACEMENT_API}"]`)).not.toBeNull();
    expect(text).not.toContain("api-seoul");
    // The target is shown by name (a server target is named after its server), with the UID kept.
    expect(text).toContain("seoul-app-01");
    expect(p.container.querySelector(`[title="${SERVER_ID}"]`)).not.toBeNull();
    expect(text).toContain("활성과 마지막 정상이 다름");
    expect(text).toContain("Shift");
    expect(text).toContain("받는 중");
    // The CLI takes the app ID and reads the placement from the body (IDs, not names).
    expect(text).toContain(`codename release rollback ${APP_ID} --dry-run --from-stdin --org ${ORG_ID} --project ${PROJECT_ID} --environment ${ENV_ID} < rollback.json`);
    expect(text).toContain(`{"baseGeneration":<n>,"placementRef":"${PLACEMENT_API}"}`);
    expect(text).toContain(`codename plan apply <plan-id> --if-match '"<digest>"'`);
    expect(text).toContain("rolling");
    expect(text).toContain("safe");
    expect(text).toContain("롤백 후보입니다");
    const hrefs = [...p.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/servers/${SERVER_ID}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`);
    expect(hrefs).toContain(`#/operations?org=${ORG_ID}&app=${APP_ID}`);
  });

  it("is read-only: only refresh and copy buttons", async () => {
    const p = await page();
    const buttons = [...p.container.querySelectorAll("button")].map((b) => b.textContent);
    expect(buttons.filter((b) => b && !/새로 고침|복사/.test(b))).toEqual([]);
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
