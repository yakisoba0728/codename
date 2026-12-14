import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { access, cluster, ORG_ID, server } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { OverviewPage } from "./OverviewPage";

const SERVERS = `GET /api/v1/organizations/${ORG_ID}/servers`;
const CLUSTERS = `GET /api/v1/organizations/${ORG_ID}/clusters`;

describe("SC-01 overview", () => {
  it("shows inventory counts, the next step and what needs attention", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: {
        [SERVERS]: json({
          items: [
            server("s1", "web-1", "Ready", { lastSeenAt: "2026-12-14T01:00:00Z" }),
            server("s2", "web-2", "Lost", { lastSeenAt: "2026-12-13T01:00:00Z" }),
          ],
        }),
        [CLUSTERS]: json({ items: [cluster("c1", "k3s", "Ready")] }),
      },
    });

    const text = page.text();
    expect(text).toContain("acme 인벤토리");
    expect(text).toContain("1 / 2 Ready");
    expect(text).toContain("확인 필요 1");
    // No app yet: apps are created from declarations, so the first step is spec apply.
    expect(text).toContain(`codename spec apply --dry-run --from-stdin --org ${ORG_ID} --project <project-id>`);
    const rows = page.container.querySelectorAll("tbody tr");
    expect(rows).toHaveLength(1);
    expect(rows[0]?.textContent).toContain("web-2");
    expect(rows[0]?.textContent).toContain("Lost");
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/servers/s2`);
    // The access summary comes from the shell's getAccess, not a second call.
    expect(text).toContain("https://manage.codename.example");
    expect(page.calls.map((c) => c.path).sort()).toEqual([CLUSTERS.slice(4), SERVERS.slice(4)]);
  });

  it("asks for pages until the list ends", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: {
        [SERVERS]: (request) =>
          request.url.includes("pageToken=p2")
            ? json({ items: [server("s2", "web-2", "Ready")] })
            : json({ items: [server("s1", "web-1", "Ready")], nextPageToken: "p2" }),
        [CLUSTERS]: json({ items: [] }),
      },
    });
    expect(page.text()).toContain("2 / 2 Ready");
    expect(page.calls.filter((c) => c.path.endsWith("/servers"))).toHaveLength(2);
  });

  it("points an empty inventory at connecting a server", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: { [SERVERS]: json({ items: [] }), [CLUSTERS]: json({ items: [] }) },
      context: { access: access({ publicExposure: true, accessProfile: "public" }) },
    });
    expect(page.text()).toContain("연결된 서버나 클러스터가 없습니다");
    expect(page.text()).toContain("codename server add");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: {
        [SERVERS]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })),
        [CLUSTERS]: json({ items: [] }),
      },
    });
    const alert = page.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("제어 평면을 사용할 수 없습니다");
    expect(alert?.textContent).toContain("E-SYS-002");

    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("codename server add");
  });

  it("renders a loading state first", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: { [SERVERS]: () => new Promise<Response>(() => undefined), [CLUSTERS]: json({ items: [] }) },
    });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
