import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ServerPage } from "./ServerPage";
import { clusterWith, condition, ORG_ID, serverWith } from "../../../test/fixtures";

const SERVER_ID = "00000000-0000-4000-8000-000000000104";
const SERVER = `GET /api/v1/organizations/${ORG_ID}/servers/${SERVER_ID}`;
const CLUSTERS = `GET /api/v1/organizations/${ORG_ID}/clusters`;
const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<ServerPage params={{ org: ORG_ID, server: SERVER_ID }} query={{}} />, { routes });

describe("SC-04 server detail", () => {
  it("shows roles, resources, connection, support tier, exclusions and conditions", async () => {
    const page = await render({
      [SERVER]: json(
        serverWith(
          SERVER_ID,
          "busan-app-03",
          "Degraded",
          {
            architecture: "amd64",
            lastSeenAt: "2026-12-14T01:00:00Z",
            dataReachable: true,
            metrics: { observedAt: "2026-12-14T01:00:00Z", cpuMillicores: 2400, memoryBytes: 2 * 1024 ** 3, diskBytes: 182 * 1024 ** 3 },
            capabilities: {
              "runtime.docker": { supported: true, grade: "ga" },
              "isolation.standard": { supported: false, reason: "rootless Docker가 아님" },
            },
            ports: [{ port: 3000, protocol: "tcp", occupied: true, serviceRef: "00000000-0000-4000-8000-000000000501" }],
            conditions: [
              condition("DiskPressure", "True", "DiskUsageHigh", "디스크 사용률 91%"),
              condition("Schedulable", "False", "DiskPressure", "<img src=x onerror=alert(1)>"),
            ],
          },
          ["workload", "builder"],
        ),
      ),
      [CLUSTERS]: json({ items: [clusterWith("c9", "prod-k3s", "Ready", { nodes: [SERVER_ID] })] }),
    });

    expect(page.container.querySelector("h1")?.textContent).toContain("busan-app-03");
    const text = page.text();
    for (const expected of ["workload", "builder", "amd64", "100.64.0.9", "2400m", "2 GiB", "182 GiB", "runtime.docker", "ga", "3000", "DiskUsageHigh"]) {
      expect(text).toContain(expected);
    }
    // exclusion reasons: the Schedulable=False condition and the unsupported capability
    expect(text).toContain("조건 Schedulable=False");
    expect(text).toContain("능력 미지원: isolation.standard");
    expect(text).toContain("rootless Docker가 아님");
    // cluster link
    const clusterLink = [...page.container.querySelectorAll("a")].find((a) => a.textContent === "prod-k3s");
    expect(clusterLink?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/clusters/c9`);
    // next steps are CLI commands
    expect(text).toContain(`codename server show ${SERVER_ID} --org-id ${ORG_ID} -o json`);
    expect(text).toContain("codename doctor");
    // reported text is text, never markup
    expect(page.container.querySelector("img")).toBeNull();
    expect(text).toContain("<img src=x onerror=alert(1)>");
    // read-only: nothing but refresh, retry-free buttons and copy buttons
    expect(page.container.querySelector("form, input")).toBeNull();
  });

  it("points a Lost server at its pending enrollment and gives no steps for a Ready one", async () => {
    const lost = await render({ [SERVER]: json(serverWith(SERVER_ID, "gwangju", "Lost")), [CLUSTERS]: json({ items: [] }) });
    expect(lost.text()).toContain(`codename enrollment list --org ${ORG_ID}`);
    expect(lost.text()).toContain("어느 클러스터에도 속하지 않음");

    const ready = await render({ [SERVER]: json(serverWith(SERVER_ID, "seoul", "Ready")), [CLUSTERS]: json({ items: [] }) });
    expect(ready.container.querySelector('[role="note"]')).toBeNull();
    expect(ready.text()).toContain("제외 사유가 보고되지 않았습니다");
    expect(ready.text()).toContain("아직 자원 관측이 없습니다");
  });

  it("still shows the server when the cluster list cannot be read", async () => {
    const page = await render({
      [SERVER]: json(serverWith(SERVER_ID, "seoul", "Ready")),
      [CLUSTERS]: problem(503, "E-SYS-002", "down"),
    });
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.container.querySelector("h1")?.textContent).toContain("seoul");
  });

  it("shows the error code for a missing server and retries", async () => {
    let missing = true;
    const page = await render({
      [SERVER]: () => (missing ? problem(404, "E-RES-001", "서버를 찾을 수 없습니다") : json(serverWith(SERVER_ID, "seoul", "Ready"))),
      [CLUSTERS]: json({ items: [] }),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    missing = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector("h1")?.textContent).toContain("seoul");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [SERVER]: () => new Promise<Response>(() => undefined), [CLUSTERS]: json({ items: [] }) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
