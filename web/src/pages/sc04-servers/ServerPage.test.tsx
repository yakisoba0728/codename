import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ServerPage } from "./ServerPage";
import { condition, ORG_ID, serverWith } from "../../../test/fixtures";

const SERVER_ID = "00000000-0000-4000-8000-000000000104";
const SERVER = `GET /api/v1/organizations/${ORG_ID}/servers/${SERVER_ID}`;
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
              "network.private": { supported: true, grade: "ga" },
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
    });

    expect(page.container.querySelector("h1")?.textContent).toContain("busan-app-03");
    const text = page.text();
    for (const expected of ["workload", "builder", "amd64", "100.64.0.9", "2400m", "2 GiB", "182 GiB", "docker", "network.private", "ga", "3000", "DiskUsageHigh"]) {
      expect(text).toContain(expected);
    }
    // exclusion reasons: the Schedulable=False condition and the unsupported capability
    expect(text).toContain("조건 Schedulable=False");
    expect(text).toContain("능력 미지원: isolation.standard");
    expect(text).toContain("rootless Docker가 아님");
    // a server is not tied to a cluster: no cluster row and no cluster request
    expect(text).not.toContain("소속 클러스터");
    expect(page.calls.some((call) => call.path.includes("/clusters"))).toBe(false);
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
    const lost = await render({ [SERVER]: json(serverWith(SERVER_ID, "gwangju", "Lost")) });
    expect(lost.text()).toContain(`codename enrollment list --org ${ORG_ID}`);

    const ready = await render({ [SERVER]: json(serverWith(SERVER_ID, "seoul", "Ready")) });
    expect(ready.container.querySelector('[role="note"]')).toBeNull();
    expect(ready.text()).toContain("보고된 제외 사유가 없습니다");
    expect(ready.text()).toContain("관측 없음: 아직 자원 보고가 없습니다");
  });

  it("says \"not observed\" in every section a real server leaves empty (no capabilities, architecture, data path or ports)", async () => {
    // The control plane fills phase, conditions, lastSeenAt, metrics and spec; the rest of Server.status is absent.
    const bare = serverWith(SERVER_ID, "real-server", "Ready");
    expect(bare.status.capabilities).toBeUndefined();
    expect(bare.status.architecture).toBeUndefined();
    expect(bare.status.dataReachable).toBeUndefined();
    expect(bare.status.ports).toBeUndefined();
    const page = await render({ [SERVER]: json(bare) });
    const text = page.text();
    expect(text).toContain("관측 없음: 능력 보고가 없습니다");
    expect(text).toContain("관측 없음: 포트 관측이 없습니다");
    expect(text).toContain("관측 없음: 아직 자원 보고가 없습니다");
    expect(text).toContain("능력·데이터 경로 관측이 없으면");
    // architecture and data path are facts with a "not observed" value, not a dash or a false answer
    const facts = Object.fromEntries([...page.container.querySelectorAll("dt")].map((dt) => [dt.textContent, dt.nextElementSibling?.textContent]));
    expect(facts["아키텍처"]).toBe("관측 없음");
    expect(facts["데이터 경로 도달"]).toBe("관측 없음");
    // no table of capabilities or ports with nothing in it
    expect(page.container.querySelectorAll("table")).toHaveLength(0);
    expect(text).not.toContain("지원 등급0");
    expect(text).not.toContain("포트0");
  });

  it("shows the error code for a missing server and retries", async () => {
    let missing = true;
    const page = await render({
      [SERVER]: () => (missing ? problem(404, "E-RES-001", "서버를 찾을 수 없습니다") : json(serverWith(SERVER_ID, "seoul", "Ready"))),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    missing = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector("h1")?.textContent).toContain("seoul");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [SERVER]: () => new Promise<Response>(() => undefined) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
