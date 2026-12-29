import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { EnvironmentPage } from "./EnvironmentPage";
import { envApp, ENV_ID, environment, ORG_ID, PROJECT_ID, project, release } from "../../../test/fixtures";

const BASE = `/api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}`;
const ENV = `GET ${BASE}/environments/${ENV_ID}`;
const APPS = `GET ${BASE}/environments/${ENV_ID}/applications`;
const RELEASES = (app: string) => `GET ${BASE}/environments/${ENV_ID}/applications/${app}/releases`;
const PROJECT = `GET ${BASE}`;
const page = () => <EnvironmentPage params={{ org: ORG_ID, project: PROJECT_ID, env: ENV_ID }} query={{}} />;

describe("SC-02 environment", () => {
  it("shows the environment, its apps with services, and the current release", async () => {
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECT]: json(project(PROJECT_ID, "storefront")),
        [ENV]: json(
          environment(ENV_ID, "production", PROJECT_ID, "Degraded", {
            protected: true,
            conditions: [
              {
                type: "Reconciled",
                status: "False",
                reason: "AppDegraded",
                message: "<b>web</b> is degraded",
                lastTransitionTime: "2026-12-14T00:00:00Z",
              },
            ],
          }),
        ),
        [APPS]: json({
          items: [
            envApp("a1", "web", "Ready", { web: { replicas: 2, ready: 2 } }),
            envApp("a2", "api", "Degraded", { api: { replicas: 3, ready: 1 }, worker: { type: "worker", replicas: 1 } }),
            envApp("a3", "wiki", "Pending", { wiki: { replicas: 1 } }),
          ],
        }),
        // listRelease returns newest first; the screen asks for one item and shows it.
        [RELEASES("a1")]: json({
          items: [release("r2", "web-r12", "rev12", "2026-12-13T00:00:00Z", { phase: "Ready" })],
        }),
        [RELEASES("a2")]: () => problem(503, "E-SYS-002", "later"),
        [RELEASES("a3")]: json({ items: [] }),
      },
    });

    const text = rendered.text();
    expect(text).toContain("storefront");
    expect(text).toContain("운영");
    expect(text).toContain("Degraded");
    // condition messages are text, never markup
    expect(text).toContain("<b>web</b> is degraded");
    expect(rendered.container.querySelector("b")).toBeNull();

    // conditions are a table of their own; the apps table has the caption "앱"
    const tables = [...rendered.container.querySelectorAll("table")];
    const apps = tables.find((table) => table.querySelector("caption")?.textContent === "앱");
    const rows = apps?.querySelectorAll("tbody tr") ?? [];
    expect(rows).toHaveLength(3);
    expect(rows[0]?.textContent).toContain("web");
    expect(rows[0]?.textContent).toContain("2/2 준비");
    expect(rows[0]?.textContent).toContain("web-r12");
    const releaseCall = rendered.calls.find((c) => c.path.endsWith("/applications/a1/releases"));
    expect(new URL(releaseCall?.url ?? "", "http://x").searchParams.get("pageSize")).toBe("1");
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/a1`);
    const releaseLink = rows[0]?.querySelectorAll("a")[1];
    expect(releaseLink?.getAttribute("href")).toBe(
      `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/a1/releases/r2`,
    );
    expect(rows[1]?.textContent).toContain("1/3 준비");
    expect(rows[1]?.textContent).toContain("worker");
    // one app's releases failing does not fail the screen
    expect(rows[1]?.textContent).toContain("릴리스를 읽지 못했습니다");
    expect(rows[2]?.textContent).toContain("릴리스 없음");
    expect(rows[2]?.textContent).toContain("1 목표");
  });

  it("points an empty environment at creating apps and connecting a server", async () => {
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECT]: json(project(PROJECT_ID, "batch-jobs")),
        [ENV]: json(environment(ENV_ID, "production", PROJECT_ID, "Pending")),
        [APPS]: json({ items: [] }),
      },
    });
    const text = rendered.text();
    expect(text).toContain("아직 앱이 없습니다");
    expect(text).toContain(`codename spec apply --dry-run --from-stdin --org ${ORG_ID} --project ${PROJECT_ID} --environment ${ENV_ID} < spec-plan.json`);
    expect(text).toContain(`codename server add --dry-run --from-stdin --org ${ORG_ID} < server.json`);
    expect(Array.from(rendered.container.querySelectorAll("summary"), (s) => s.textContent)).toContain("spec-plan.json 예시");
    expect(text).toContain('"Application/hello": 0');
    expect(rendered.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECT]: json(project(PROJECT_ID, "storefront")),
        [ENV]: () => (fail ? problem(404, "E-RES-001", "환경을 찾을 수 없습니다") : json(environment(ENV_ID, "staging", PROJECT_ID))),
        [APPS]: json({ items: [] }),
      },
    });
    const alert = rendered.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("E-RES-001");

    fail = false;
    const retry = [...rendered.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(rendered.container.querySelector('[role="alert"]')).toBeNull();
    expect(rendered.text()).toContain("staging");
    expect(rendered.text()).not.toContain("운영");
  });

  it("renders a loading state first", async () => {
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECT]: () => new Promise<Response>(() => undefined),
        [ENV]: () => new Promise<Response>(() => undefined),
        [APPS]: () => new Promise<Response>(() => undefined),
      },
    });
    expect(rendered.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
