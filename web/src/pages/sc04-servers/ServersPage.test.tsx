import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ServersPage } from "./ServersPage";
import { clusterWith, condition, ORG_ID, serverWith } from "../../../test/fixtures";

const SERVERS = `GET /api/v1/organizations/${ORG_ID}/servers`;
const CLUSTERS = `GET /api/v1/organizations/${ORG_ID}/clusters`;
const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<ServersPage params={{ org: ORG_ID }} query={{}} />, { routes });

describe("SC-04 server and cluster list", () => {
  it("lists servers and clusters, attention first, with links to the detail pages", async () => {
    const page = await render({
      [SERVERS]: json({
        items: [
          serverWith("s1", "web-1", "Ready", { lastSeenAt: "2026-12-14T01:00:00Z" }, ["workload", "builder"]),
          serverWith("s2", "web-2", "Lost"),
          serverWith("s3", "old-1", "Decommissioned"),
        ],
      }),
      [CLUSTERS]: json({
        items: [clusterWith("c1", "prod-k3s", "Degraded", { nodes: ["n1", "n2"], conditions: [condition("PolicyEnforced", "False", "VAPNotEnforced")] })],
      }),
    });

    const tables = page.container.querySelectorAll("table");
    expect(tables).toHaveLength(2);
    const serverRows = [...(tables[0]?.querySelectorAll("tbody tr") ?? [])];
    expect(serverRows.map((r) => r.querySelector("a")?.textContent)).toEqual(["web-2", "web-1", "old-1"]);
    expect(serverRows[0]?.textContent).toContain("Lost");
    expect(serverRows[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/servers/s2`);
    expect(serverRows[1]?.textContent).toContain("workload");
    expect(serverRows[1]?.textContent).toContain("builder");
    expect(serverRows[1]?.textContent).toContain("docker");
    expect(serverRows[1]?.textContent).toContain("100.64.0.9");

    const clusterRow = tables[1]?.querySelector("tbody tr");
    expect(clusterRow?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/clusters/c1`);
    expect(clusterRow?.textContent).toContain("Degraded");
    expect(clusterRow?.textContent).toContain("kubernetes · k3s");
    // the node count is a number in its own right-aligned column
    expect(clusterRow?.querySelectorAll("td")[3]?.textContent).toBe("2");
    expect(clusterRow?.textContent).toContain("PolicyEnforced");

    expect(page.text()).toContain("codename server add");
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
  });

  it("says so when a list was cut off at the page cap", async () => {
    const page = await render({
      // The server never stops offering a next page, so collectPages hits its cap.
      [SERVERS]: (request) => json({ items: [serverWith(`s${request.url.length}`, "web", "Ready")], nextPageToken: `t${request.url.length}` }),
      [CLUSTERS]: json({ items: [] }),
    });
    expect(page.text()).toContain("항목이 많아 앞쪽");
  });

  it("points an empty organization at connecting a server", async () => {
    const page = await render({ [SERVERS]: json({ items: [] }), [CLUSTERS]: json({ items: [] }) });
    expect(page.text()).toContain("연결된 서버나 클러스터가 없습니다");
    expect(page.text()).toContain("codename server add");
    expect(page.container.querySelector("summary")?.textContent).toBe("server.json 예시");
    expect(page.text()).toContain('"provider": "byo"');
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("explains an empty cluster list while servers exist", async () => {
    const page = await render({ [SERVERS]: json({ items: [serverWith("s1", "web-1", "Ready")] }), [CLUSTERS]: json({ items: [] }) });
    expect(page.container.querySelectorAll("table")).toHaveLength(1);
    expect(page.text()).toContain("연결된 클러스터가 없습니다");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({
      [SERVERS]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })),
      [CLUSTERS]: json({ items: [] }),
    });
    const alert = page.container.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain("E-SYS-002");

    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("연결된 서버나 클러스터가 없습니다");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [SERVERS]: () => new Promise<Response>(() => undefined), [CLUSTERS]: json({ items: [] }) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
