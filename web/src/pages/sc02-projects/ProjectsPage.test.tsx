import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ProjectsPage } from "./ProjectsPage";
import { environment, ORG_ID, project } from "../../../test/fixtures";

const PROJECTS = `GET /api/v1/organizations/${ORG_ID}/projects`;
const ENVS = (projectId: string) => `GET /api/v1/organizations/${ORG_ID}/projects/${projectId}/environments`;
const page = () => <ProjectsPage params={{ org: ORG_ID }} query={{}} />;

describe("SC-02 projects", () => {
  it("lists projects with their environments, production marked and linked", async () => {
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECTS]: json({ items: [project("p2", "tools"), project("p1", "storefront")] }),
        [ENVS("p1")]: json({
          items: [
            environment("e2", "staging", "p1", "Pending"),
            environment("e1", "production", "p1", "Degraded", { protected: true }),
          ],
        }),
        [ENVS("p2")]: json({ items: [] }),
      },
    });

    const text = rendered.text();
    expect(text).toContain("acme의 프로젝트");
    expect(text).toContain("프로젝트 2개 · 환경 2개");
    const headings = [...rendered.container.querySelectorAll("h2")].map((h) => h.textContent);
    expect(headings).toEqual(["storefront", "tools"]);

    const rows = rendered.container.querySelectorAll("tbody tr");
    expect(rows).toHaveLength(2);
    // production first, marked with text, and protected by its AI policy
    expect(rows[0]?.textContent).toContain("production");
    // the badge says it is inferred from the name, not read from the API
    expect(rows[0]?.querySelector("[title*='추정']")?.getAttribute("title")).toContain("이름이 production");
    expect(rows[0]?.textContent).toContain("운영");
    expect(rows[0]?.textContent).toContain("AI 보호");
    expect(rows[0]?.textContent).toContain("Degraded");
    expect(rows[1]?.textContent).toContain("staging");
    expect(rows[1]?.textContent).not.toContain("운영");
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/projects/p1/envs/e1`);
    // a project without environments points at the CLI
    expect(text).toContain("codename env create");
    expect(Array.from(rendered.container.querySelectorAll("summary"), (s) => s.textContent)).toContain("env.json 예시");
    expect(rendered.container.querySelectorAll("table")).toHaveLength(1);
  });

  it("asks for pages until the list ends and notes a capped list", async () => {
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECTS]: (request) =>
          request.url.includes("pageToken=p2")
            ? json({ items: [project("p2", "tools")] })
            : json({ items: [project("p1", "storefront")], nextPageToken: "p2" }),
        [ENVS("p1")]: json({ items: [] }),
        [ENVS("p2")]: json({ items: [] }),
      },
    });
    expect(rendered.text()).toContain("프로젝트 2개");
    expect(rendered.calls.filter((c) => c.path.endsWith("/projects"))).toHaveLength(2);
  });

  it("points an empty organization at creating a project", async () => {
    const rendered = await renderPage(page(), { routes: { [PROJECTS]: json({ items: [] }) } });
    expect(rendered.text()).toContain("프로젝트가 없습니다");
    expect(rendered.text()).toContain("codename project create");
    expect(Array.from(rendered.container.querySelectorAll("summary"), (s) => s.textContent)).toContain("project.json 예시");
    expect(rendered.container.querySelector("pre")?.textContent).toContain('"baseGeneration": 0');
    expect(rendered.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const rendered = await renderPage(page(), {
      routes: {
        [PROJECTS]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })),
      },
    });
    const alert = rendered.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("E-SYS-002");

    fail = false;
    const retry = [...rendered.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(rendered.container.querySelector('[role="alert"]')).toBeNull();
    expect(rendered.text()).toContain("codename project create");
  });

  it("renders a loading state first", async () => {
    const rendered = await renderPage(page(), {
      routes: { [PROJECTS]: () => new Promise<Response>(() => undefined) },
    });
    expect(rendered.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
