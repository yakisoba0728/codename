import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { AppPage } from "./AppPage";
import {
  APP_ID,
  APP_PATH,
  application,
  ASSIGNMENTS,
  ENV_ID,
  ENV_PATH,
  newRelease,
  oldRelease,
  ORG_ID,
  PROJECT_ID,
  RELEASE_NEW,
  REV_NEW,
  REV_OLD,
  revision,
  SERVER_ID,
} from "../../../test/fixtures";

const PARAMS = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
const routes = (over: Record<string, Response | (() => Response | Promise<Response>)> = {}) => ({
  [`GET ${APP_PATH}`]: json(application()),
  [`GET ${APP_PATH}/releases`]: json({ items: [newRelease(), oldRelease()] }),
  [`GET ${APP_PATH}/revisions`]: json({ items: [revision(REV_NEW, "api-v2"), revision(REV_OLD, "api-v1")] }),
  [`GET ${ENV_PATH}/assignments`]: json({ items: ASSIGNMENTS }),
  ...over,
});

const page = (over?: Parameters<typeof routes>[0]) => renderPage(<AppPage params={PARAMS} query={{}} />, { routes: routes(over) });

describe("SC-03 app", () => {
  it("shows revision, release, replicas, health, declarations and the placement review", async () => {
    const p = await page();
    const text = p.text();
    expect(p.container.querySelector("h1")?.textContent).toContain("api");
    expect(text).toContain("Degraded");
    expect(text).toContain("api-v2");
    expect(text).toContain("api-r2");
    expect(text).toContain("2 / 3");
    expect(text).toContain("OOMKilled");
    expect(text).toContain("명시 readiness 없음");
    expect(text).toContain("값 1개 · 시크릿 참조 1개");
    expect(text).toContain("api-seoul");
    expect(text).toContain("worker-seoul");
    // Last healthy differs from active for api-seoul.
    expect(text).toContain("api-v1");
    // Condition message is text, never markup.
    expect(p.container.querySelector("b")).toBeNull();
    expect(text).toContain("<b>1/2</b> ready");
  });

  it("links to the release, logs, operations (org and app query), environment and servers", async () => {
    const p = await page();
    const hrefs = [...p.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}/releases/${RELEASE_NEW}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}/logs`);
    expect(hrefs).toContain(`#/operations?org=${ORG_ID}&app=${APP_ID}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/servers/${SERVER_ID}`);
  });

  it("is read-only: no control other than refresh, copy and navigation", async () => {
    const p = await page();
    const buttons = [...p.container.querySelectorAll("button")].map((b) => b.textContent);
    expect(buttons.filter((b) => b && !/새로 고침|복사/.test(b))).toEqual([]);
    expect(p.container.querySelector("form")).toBeNull();
  });

  it("explains an app that was never deployed and keeps the declared placements", async () => {
    const p = await page({
      [`GET ${APP_PATH}`]: json(application({ phase: "Pending", conditions: [], services: [] })),
      [`GET ${APP_PATH}/releases`]: json({ items: [] }),
      [`GET ${APP_PATH}/revisions`]: json({ items: [] }),
      [`GET ${ENV_PATH}/assignments`]: json({ items: [] }),
    });
    const text = p.text();
    expect(text).toContain("Pending");
    expect(text).toContain("codename app deploy");
    expect(text).toContain("릴리스가 없습니다");
    expect(text).toContain("첫 배포 전이라 아직 서버에 놓이지 않았습니다");
    expect(text).toContain("worker-seoul");
  });

  it("still renders when the secondary lists fail", async () => {
    const p = await page({
      [`GET ${APP_PATH}/revisions`]: () => problem(503, "E-SYS-002", "down"),
      [`GET ${ENV_PATH}/assignments`]: () => problem(503, "E-SYS-002", "down"),
    });
    expect(p.container.querySelector('[role="alert"]')).toBeNull();
    expect(p.text()).toContain("리비전 목록을 불러오지 못해");
    expect(p.text()).toContain("배치 할당을 불러오지 못해");
  });

  it("notes a partial release list", async () => {
    const p = await page({
      [`GET ${APP_PATH}/releases`]: () => json({ items: [newRelease()], nextPageToken: "more" }),
    });
    expect(p.text()).toContain("릴리스가 많아 앞쪽");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const p = await page({ [`GET ${APP_PATH}`]: () => (fail ? problem(404, "E-RES-001", "앱을 찾을 수 없습니다") : json(application())) });
    const alert = p.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("E-RES-001");
    fail = false;
    const retry = [...p.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(p.container.querySelector('[role="alert"]')).toBeNull();
    expect(p.text()).toContain("api-r2");
  });

  it("renders a loading state first", async () => {
    const p = await page({ [`GET ${APP_PATH}`]: () => new Promise<Response>(() => undefined) });
    expect(p.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
