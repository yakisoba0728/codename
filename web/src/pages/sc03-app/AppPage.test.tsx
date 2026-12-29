import { act } from "react";
import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage, typeInto } from "../../../test/render";
import { AppPage } from "./AppPage";
import {
  APP_ID,
  APP_PATH,
  application,
  ASSIGNMENTS,
  ENV_ID,
  ENV_PATH,
  GROUP_ID,
  newRelease,
  oldRelease,
  ORG_ID,
  PLACEMENT_API,
  placementGroup,
  PROJECT_ID,
  RELEASE_NEW,
  release,
  REV_NEW,
  REV_OLD,
  revision,
  server,
  SERVER_ID,
  T0,
} from "../../../test/fixtures";

const PARAMS = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
const routes = (over: Record<string, Response | (() => Response | Promise<Response>)> = {}) => ({
  [`GET ${APP_PATH}`]: json(application()),
  [`GET ${APP_PATH}/releases`]: json({ items: [newRelease(), oldRelease()] }),
  [`GET ${APP_PATH}/revisions`]: json({ items: [revision(REV_NEW, "api-v2"), revision(REV_OLD, "api-v1")] }),
  [`GET ${ENV_PATH}/assignments`]: json({ items: ASSIGNMENTS }),
  [`GET /api/v1/organizations/${ORG_ID}/servers`]: json({ items: [server(SERVER_ID, "seoul-app-01", "Ready")] }),
  [`GET /api/v1/organizations/${ORG_ID}/placement-groups`]: json({ items: [placementGroup(GROUP_ID, "seoul-docker")] }),
  ...over,
});

const page = (over?: Parameters<typeof routes>[0]) => renderPage(<AppPage params={PARAMS} query={{}} />, { routes: routes(over) });

async function choose(select: HTMLSelectElement, value: string) {
  await act(async () => {
    select.value = value;
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
}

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
    // The review is per placement UID, with a neutral label (the API has no placement name).
    expect(text).toContain("배치");
    expect(p.container.querySelector(`[title="${PLACEMENT_API}"]`)).not.toBeNull();
    // The declared placements are listed on their own, with the group named.
    expect(text).toContain("api-seoul");
    expect(text).toContain("worker-seoul");
    expect(text).toContain("seoul-docker");
    // Last healthy differs from active for the api placement.
    expect(text).toContain("api-v1");
    // Condition message is text, never markup.
    expect(p.container.querySelector("b")).toBeNull();
    expect(text).toContain("<b>1/2</b> ready");
  });

  it("names servers and groups from one list request each, with the UID kept", async () => {
    const p = await page();
    // Assignments name the server through listServer; the UID stays in the DOM and the tooltip.
    expect(p.text()).toContain("seoul-app-01");
    expect(p.container.querySelector(`[title="${SERVER_ID}"]`)).not.toBeNull();
    expect(p.container.querySelector(`[title="${GROUP_ID}"]`)).not.toBeNull();
    const lists = (suffix: string) => p.calls.filter((c) => c.path.endsWith(suffix)).length;
    expect(lists("/servers")).toBe(1);
    expect(lists("/placement-groups")).toBe(1);
    expect(p.calls.some((c) => /\/servers\/[^/]+$/.test(c.path))).toBe(false);
    // Assignments are listed for this app only, not for the whole environment.
    const assignments = p.calls.find((c) => c.path.endsWith("/assignments"));
    expect(new URL(assignments?.url ?? "", "http://x").searchParams.get("applicationRef")).toBe(PARAMS.app);
    // The review names its placements from ApplicationStatus.placements.
    expect(p.text()).toContain("api-seoul");
    // Assignment names are UIDs and slots start at 1.
    expect(p.text()).toContain("슬롯 1");
    expect(p.text()).not.toContain("슬롯 0");
  });

  it("shows UIDs when the server and group lists cannot be read", async () => {
    const down = () => problem(503, "E-SYS-002", "down");
    const p = await page({
      [`GET /api/v1/organizations/${ORG_ID}/servers`]: down,
      [`GET /api/v1/organizations/${ORG_ID}/placement-groups`]: down,
    });
    expect(p.container.querySelector('[role="alert"]')).toBeNull();
    expect(p.text()).not.toContain("seoul-app-01");
    expect(p.container.querySelector(`[title="${SERVER_ID}"]`)).not.toBeNull();
    expect(p.container.querySelector(`[title="${GROUP_ID}"]`)).not.toBeNull();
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

  it("links each service row to its logs with the service preselected", async () => {
    const p = await page();
    const hrefs = [...p.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    const logs = `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}/logs`;
    expect(hrefs).toContain(`${logs}?service=api`);
    expect(hrefs).toContain(`${logs}?service=worker`);
  });

  it("counts the placements that can roll back, links to the release and keeps the command", async () => {
    const p = await page();
    const note = p.container.querySelector('[role="note"]') as HTMLElement;
    expect(note.textContent).toContain("1개 배치를 이전 정상 리비전으로 되돌릴 수 있습니다");
    expect(note.textContent).toContain("codename release rollback");
    expect(note.querySelector("a")?.getAttribute("href")).toBe(
      `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}/releases/${RELEASE_NEW}`,
    );
  });

  it("offers no rollback command when no placement has an earlier healthy revision", async () => {
    const p = await page({
      [`GET ${APP_PATH}/releases`]: json({
        items: [newRelease({ placements: [{ placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_NEW }] }), oldRelease()],
      }),
    });
    const note = p.container.querySelector('[role="note"]') as HTMLElement;
    expect(note.textContent).toContain("되돌릴 이전 정상 리비전이 기록된 배치가 없습니다");
    expect(note.textContent).toContain("codename app deploy");
    expect(p.text()).not.toContain("codename release rollback");
  });

  it("does not submit when switching actions or when the deployment source is incomplete", async () => {
    const p = await page();
    const actions = [...p.container.querySelectorAll("button[aria-pressed]")];
    expect(actions.map((b) => b.textContent)).toEqual(["배포", "복제 수 조절", "재시작", "이전 버전 복귀", "이미지 등록", "선언 수정", "앱 삭제·보관"]);
    expect(actions.every((b) => b.getAttribute("type") === "button")).toBe(true);
    expect(p.container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(true);
    await click(actions[1]!);
    expect(p.container.querySelector("form")?.getAttribute("aria-label")).toBe("복제 수 조절");
    expect(p.calls.every((c) => c.method === "GET")).toBe(true);
  });

  it("compares the chosen revision, rejects image pin mismatches and clears a filtered-out choice", async () => {
    const pin = `sha256:${"a".repeat(64)}`;
    const other = `sha256:${"b".repeat(64)}`;
    const latest = revision(REV_NEW, "v2");
    const older = revision(REV_OLD, "v1");
    older.spec.artifactRefs = ["00000000-0000-4000-8000-0000000000e2"];
    const p = await page({
      [`GET ${APP_PATH}`]: json(application({}, { source: { image: `registry.example/api@${pin}` } })),
      [`GET ${APP_PATH}/revisions`]: json({ items: [latest, older] }),
      [`GET ${ENV_PATH}/artifacts`]: json({ items: [latest, older].map((r, i) => ({
        ...r, kind: "Artifact", metadata: { ...r.metadata, uid: r.spec.artifactRefs[0] },
        spec: { digest: i ? other : pin, platforms: ["linux/amd64"] },
      })) }),
    });
    const requests = p.calls.filter((c) => c.path.endsWith("/artifacts"));
    expect(requests).toHaveLength(1);
    expect(new URL(requests[0]!.url, "http://test").searchParams.get("applicationRef")).toBe(APP_ID);
    const initialRequests = p.calls.length;
    const plan = p.container.querySelector("button[aria-pressed]")!.closest("section")!;
    expect(plan.textContent).toContain(`--digest ${pin}`);
    await choose(plan.querySelector("select")!, "revision");
    const choices = plan.querySelectorAll("select")[1]!;
    await choose(choices, REV_OLD);
    expect(plan.textContent).toContain("이미지 변경");
    expect(plan.textContent).toContain("앱에 고정된 다이제스트와 다릅니다");
    expect(plan.textContent).not.toContain("codename app deploy");
    await choose(choices, REV_NEW);
    expect(plan.textContent).toContain(`--revision-id ${REV_NEW} --base-generation 3 --dry-run`);
    expect(plan.textContent).toContain("모든 배치가 이미");
    await typeInto(plan.querySelector("input")!, other.toUpperCase());
    expect(choices.options.length).toBe(2);
    expect(choices.value).toBe("");
    expect(plan.textContent).not.toContain("codename app deploy");
    expect(p.calls).toHaveLength(initialRequests);
    expect(p.calls.every((c) => c.method === "GET")).toBe(true);
  });

  it("pages the entire loaded release history and searches beyond the first ten without more requests", async () => {
    const items = Array.from({ length: 21 }, (_, i) => release(
      `00000000-0000-4000-8000-${String(i + 1).padStart(12, "0")}`,
      `history-${i}`, i === 20 ? REV_OLD : REV_NEW, T0, { phase: i === 20 ? "Degraded" : "Ready" },
    ));
    const p = await page({ [`GET ${APP_PATH}/releases`]: json({ items }) });
    const initialRequests = p.calls.length;
    const search = p.container.querySelector<HTMLInputElement>('input[aria-label^="릴리스"]')!;
    const history = search.closest("section")!;
    expect(history.querySelectorAll("tbody tr")).toHaveLength(10);
    await click([...history.querySelectorAll("button")].find((b) => b.textContent === "다음 페이지")!);
    expect(history.textContent).toContain("history-19");
    await typeInto(search, "API-V1");
    expect(history.querySelectorAll("tbody tr")).toHaveLength(1);
    expect(history.textContent).toContain("history-20");
    await choose(history.querySelector("select")!, "Ready");
    expect(history.textContent).toContain("조건에 맞는 항목을 찾지 못했습니다");
    expect(history.textContent).not.toContain("첫 배포");
    await click([...history.querySelectorAll("button")].find((b) => b.textContent === "검색 조건 지우기")!);
    expect(history.textContent).toContain("history-0");
    expect(p.calls).toHaveLength(initialRequests);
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
    expect(text).toContain("릴리스가 아직 배치 UID를 알려 주지 않았습니다");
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
    let pageNumber = 0;
    const p = await page({
      [`GET ${APP_PATH}/releases`]: () => json({
        items: [pageNumber === 0 ? newRelease() : oldRelease()],
        nextPageToken: `page-${++pageNumber}`,
      }),
    });
    expect(pageNumber).toBe(2);
    expect(p.text()).toContain("릴리스가 많아 앞쪽");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const p = await page({ [`GET ${APP_PATH}`]: () => (fail ? problem(404, "E-RES-001", "앱을 찾을 수 없습니다") : json(application())) });
    const alert = p.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("E-RES-001");
    fail = false;
    const retry = [...p.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(p.container.querySelector('[role="alert"]')).toBeNull();
    expect(p.text()).toContain("api-r2");
  });

  it("renders a loading state first", async () => {
    const p = await page({ [`GET ${APP_PATH}`]: () => new Promise<Response>(() => undefined) });
    expect(p.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
