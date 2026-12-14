import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ClusterPage } from "./ClusterPage";
import { clusterWith, condition, ORG_ID, serverWith } from "../../../test/fixtures";

const CLUSTER_ID = "00000000-0000-4000-8000-000000000203";
const CLUSTER = `GET /api/v1/organizations/${ORG_ID}/clusters/${CLUSTER_ID}`;
const SERVERS = `GET /api/v1/organizations/${ORG_ID}/servers`;
const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<ClusterPage params={{ org: ORG_ID, cluster: CLUSTER_ID }} query={{}} />, { routes });

describe("SC-04 cluster detail", () => {
  it("shows nodes, capabilities, exclusions and conditions, and links member servers", async () => {
    const page = await render({
      [CLUSTER]: json(
        clusterWith(CLUSTER_ID, "analytics-k8s", "Degraded", {
          nodes: ["node-in-inventory", "node-outside"],
          capabilities: {
            "runtime.kubernetes": { supported: true, grade: "beta" },
            "policy.vap": { supported: false, reason: "ValidatingAdmissionPolicy가 집행되지 않습니다" },
          },
          conditions: [condition("PolicyEnforced", "False", "VAPNotEnforced", "ValidatingAdmissionPolicy 미집행")],
        }),
      ),
      [SERVERS]: json({ items: [serverWith("node-in-inventory", "k8s-node-1", "Ready")] }),
    });

    expect(page.container.querySelector("h1")?.textContent).toContain("analytics-k8s");
    const text = page.text();
    expect(text).toContain("kubernetes · k3s");
    expect(text).toContain("policy.vap");
    expect(text).toContain("미지원");
    expect(text).toContain("VAPNotEnforced");
    expect(text).toContain("능력 미지원: policy.vap");
    expect(text).toContain("서버 인벤토리에 없음");
    expect(text).toContain("codename cluster verify");
    const link = [...page.container.querySelectorAll("a")].find((a) => a.textContent?.includes("k8s-node-1"));
    expect(link?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/servers/node-in-inventory`);
  });

  it("handles a cluster with no nodes, capabilities or conditions", async () => {
    const page = await render({ [CLUSTER]: json(clusterWith(CLUSTER_ID, "bare", "Ready")), [SERVERS]: json({ items: [] }) });
    const text = page.text();
    expect(text).toContain("보고된 노드가 없습니다");
    expect(text).toContain("보고된 능력이 없습니다");
    expect(text).toContain("보고된 조건이 없습니다");
    expect(page.container.querySelector('[role="note"]')).toBeNull();
  });

  it("still shows the cluster when the server list cannot be read", async () => {
    const page = await render({
      [CLUSTER]: json(clusterWith(CLUSTER_ID, "c", "Ready", { nodes: ["n1"] })),
      [SERVERS]: problem(503, "E-SYS-002", "down"),
    });
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("서버 인벤토리에 없음");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({
      [CLUSTER]: () => (fail ? problem(404, "E-RES-001", "클러스터를 찾을 수 없습니다") : json(clusterWith(CLUSTER_ID, "c", "Ready"))),
      [SERVERS]: json({ items: [] }),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector("h1")?.textContent).toContain("c");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [CLUSTER]: () => new Promise<Response>(() => undefined), [SERVERS]: json({ items: [] }) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
