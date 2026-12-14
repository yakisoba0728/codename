import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { access, cluster, operation, ORG_ID, server } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { OverviewPage } from "./OverviewPage";

const SERVERS = `GET /api/v1/organizations/${ORG_ID}/servers`;
const CLUSTERS = `GET /api/v1/organizations/${ORG_ID}/clusters`;
const OPERATIONS = "GET /api/v1/operations";
const NO_OPERATIONS = { [OPERATIONS]: json({ items: [] }) };
const opId = (n: number) => `00000000-0000-4000-8000-00000000080${n}`;

describe("SC-01 overview", () => {
  it("shows inventory counts, the next step and what needs attention", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: {
        ...NO_OPERATIONS,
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
    expect(page.calls.map((c) => c.path).sort()).toEqual([OPERATIONS.slice(4), OPERATIONS.slice(4), CLUSTERS.slice(4), SERVERS.slice(4)]);
  });

  it("asks for pages until the list ends", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: {
        ...NO_OPERATIONS,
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
      routes: { ...NO_OPERATIONS, [SERVERS]: json({ items: [] }), [CLUSTERS]: json({ items: [] }) },
      context: { access: access({ publicExposure: true, accessProfile: "public" }) },
    });
    expect(page.text()).toContain("연결된 서버나 클러스터가 없습니다");
    expect(page.text()).toContain("codename server add");
    expect(page.container.querySelector("summary")?.textContent).toBe("server.json 예시");
    expect(page.text()).toContain('"provider": "byo"');
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: {
        ...NO_OPERATIONS,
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

  describe("recent operations", () => {
    const inventory = { [SERVERS]: json({ items: [server("s1", "web-1", "Ready")] }), [CLUSTERS]: json({ items: [] }) };

    it("lists the five newest operations of the organization, newest first, linked to their detail", async () => {
      const items = [1, 2, 3, 4, 5, 6].map((n) =>
        operation({ uid: opId(n), name: `deploy-r${n}`, phase: "Succeeded", createdAt: `2026-12-1${n}T00:00:00Z` }),
      );
      const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
        // Deliberately not in newest-first order: the contract does not promise one.
        routes: { ...inventory, [OPERATIONS]: json({ items: [items[2], items[5], items[0], items[4], items[1], items[3]] }) },
      });
      const table = [...page.container.querySelectorAll("table")].find((t) => t.querySelector("caption")?.textContent === "최근 작업");
      const rows = [...(table?.querySelectorAll("tbody tr") ?? [])];
      expect(rows.map((r) => r.querySelector("a")?.textContent)).toEqual(["deploy-r6", "deploy-r5", "deploy-r4", "deploy-r3", "deploy-r2"]);
      expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/operations/${opId(6)}`);
      expect(rows[0]?.textContent).toContain("Succeeded");
      expect(rows[0]?.textContent).toContain("deploy");
      const all = [...page.container.querySelectorAll("a")].find((a) => a.textContent === "모든 작업 보기");
      expect(all?.getAttribute("href")).toBe(`#/operations?org=${ORG_ID}`);
      const recent = new URL(page.calls.find((c) => !new URL(c.url, "http://ui.test").searchParams.has("phase") && c.path === "/api/v1/operations")?.url ?? "", "http://ui.test");
      expect(recent.searchParams.get("organizationRef")).toBe(ORG_ID);
      expect(recent.searchParams.get("pageSize")).toBe("20");
      expect(page.text()).not.toContain("실패·보류");
    });

    it("counts failed and held operations with a badge that opens the filtered list", async () => {
      const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
        routes: {
          ...inventory,
          [OPERATIONS]: (request) =>
            new URL(request.url, "http://ui.test").searchParams.has("phase")
              ? json({ items: [operation({ uid: opId(1), phase: "Failed" }), operation({ uid: opId(2), phase: "Held" })] })
              : json({ items: [operation({ uid: opId(1), phase: "Failed" })] }),
        },
      });
      const failing = new URL(page.calls.find((c) => new URL(c.url, "http://ui.test").searchParams.has("phase"))?.url ?? "", "http://ui.test");
      expect(failing.searchParams.getAll("phase")).toEqual(["Failed", "PartiallyApplied", "Held"]);
      expect(failing.searchParams.get("organizationRef")).toBe(ORG_ID);
      expect(failing.searchParams.get("pageSize")).toBe("100");
      const badge = [...page.container.querySelectorAll("a")].find((a) => a.textContent?.includes("실패·보류 2"));
      expect(badge?.getAttribute("href")).toBe(`#/operations?org=${ORG_ID}&phase=attention`);
    });

    it("shows 100+ when more failing operations exist than one page holds", async () => {
      const failed = Array.from({ length: 100 }, (_, n) => operation({ uid: `00000000-0000-4000-8000-0000000009${String(n).padStart(2, "0")}`, phase: "Failed" }));
      const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
        routes: {
          ...inventory,
          [OPERATIONS]: (request) =>
            new URL(request.url, "http://ui.test").searchParams.has("phase")
              ? json({ items: failed, nextPageToken: "more" })
              : json({ items: failed.slice(0, 5) }),
        },
      });
      expect(page.text()).toContain("실패·보류 100+");
    });

    it("keeps the inventory when the operations request fails, and retries it", async () => {
      let fail = true;
      const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
        routes: {
          ...inventory,
          [OPERATIONS]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [operation()] })),
        },
      });
      expect(page.text()).toContain("1 / 1 Ready");
      const alert = page.container.querySelector('[role="alert"]');
      expect(alert?.textContent).toContain("E-SYS-002");
      fail = false;
      const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
      await click(retry as HTMLButtonElement);
      expect(page.container.querySelector('[role="alert"]')).toBeNull();
      expect(page.text()).toContain("deploy-api-r15");
      expect(page.text()).toContain("1 / 1 Ready");
    });

    it("says so in one muted line when there are no operations, without a table or a badge", async () => {
      const page = await renderPage(<OverviewPage params={{}} query={{}} />, { routes: { ...inventory, ...NO_OPERATIONS } });
      expect(page.text()).toContain("접수한 작업이 없습니다.");
      expect(page.text()).not.toContain("최근 작업");
      expect(page.text()).not.toContain("실패·보류");
      expect(page.container.querySelector("table")).toBeNull();
    });

    it("does not ask for operations of an organization with an empty inventory", async () => {
      const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
        routes: { [SERVERS]: json({ items: [] }), [CLUSTERS]: json({ items: [] }) },
      });
      expect(page.calls.some((c) => c.path === "/api/v1/operations")).toBe(false);
      expect(page.text()).not.toContain("작업");
    });
  });

  it("renders a loading state first", async () => {
    const page = await renderPage(<OverviewPage params={{}} query={{}} />, {
      routes: { ...NO_OPERATIONS, [SERVERS]: () => new Promise<Response>(() => undefined), [CLUSTERS]: json({ items: [] }) },
    });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
