import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ENV_ID, ORG_ID, PROJECT_ID, environment, project } from "../../../test/fixtures";
import { TunnelPage } from "./TunnelPage";
import { ACCOUNT_ID, TUNNEL_ID, accountWith, condition, routeWith, tunnelWith } from "../../../test/fixtures";

const ORG = `/api/v1/organizations/${ORG_ID}`;
const TUNNEL = `GET ${ORG}/tunnels/${TUNNEL_ID}`;
const ACCOUNT = `GET ${ORG}/provider-accounts/${ACCOUNT_ID}`;
const PROJECTS = `GET ${ORG}/projects`;
const ENVS = `GET ${ORG}/projects/${PROJECT_ID}/environments`;
const ROUTES = `GET ${ORG}/projects/${PROJECT_ID}/environments/${ENV_ID}/routes`;

const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<TunnelPage params={{ org: ORG_ID, tunnel: TUNNEL_ID }} query={{}} />, { routes });

const carried = routeWith({ uid: "r-carried", host: "wiki.example.com", spec: { exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID } } });
const elsewhere = routeWith({ uid: "r-else", host: "else.example.com", spec: { exposure: { mode: "tunnel", tunnelRef: "someone-else" } } });
const edge = routeWith({ uid: "r-edge", host: "edge.example.com" });
const scan = {
  [PROJECTS]: json({ items: [project(PROJECT_ID, "storefront")] }),
  [ENVS]: json({ items: [environment(ENV_ID, "production", PROJECT_ID)] }),
  [ROUTES]: json({ items: [elsewhere, carried, edge] }),
};

describe("SC-12 tunnel detail", () => {
  it("shows the provider, connector state, rotation and the routes it carries", async () => {
    const page = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "k3s-tunnel", "Connected", { connectorCount: 2, providerTunnelId: "ptid-1", lastCheckedAt: "2026-12-14T01:00:00Z", conditions: [condition("ConnectorsHealthy", "True", "Up")] })),
      [ACCOUNT]: json(accountWith("cloudflare")),
      ...scan,
    });
    expect(page.container.querySelector("h1")?.textContent).toContain("k3s-tunnel");
    expect(page.text()).toContain("Connected");
    expect(page.text()).toContain("Cloudflare Tunnel");
    expect(page.text()).toContain("acct-1234");
    expect(page.text()).toContain("커넥터가 연결되어 있습니다");
    expect(page.text()).toContain("교체 중이 아닙니다");
    expect(page.text()).toContain("ConnectorsHealthy");
    // only the route carried by this tunnel, linking to its environment's domains
    const links = [...page.container.querySelectorAll("table a")].map((a) => [a.textContent, a.getAttribute("href")]);
    expect(links[0]).toEqual([
      "wiki.example.com",
      `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/domains?route=r-carried`,
    ]);
    expect(page.text()).not.toContain("else.example.com");
    expect(page.text()).not.toContain("edge.example.com");
    expect(page.text()).toContain("storefront");
    // CLI: rotate with the tunnel's generation, compromised variant, apply
    expect(page.text()).toContain(`echo '{"baseGeneration":3,"compromised":false}' | codename tunnel rotate ${TUNNEL_ID}`);
    expect(page.text()).toContain('"compromised":true');
    expect(page.text()).toContain("codename plan apply");
  });

  it("explains a rotation in progress and a Connected tunnel without connectors", async () => {
    const rotating = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "t", "Rotating", { connectorCount: 3 })),
      [ACCOUNT]: json(accountWith()),
      ...scan,
    });
    expect(rotating.text()).toContain("토큰을 교체하는 중입니다");

    const silent = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "t", "Connected", { connectorCount: 0 })),
      [ACCOUNT]: json(accountWith()),
      ...scan,
    });
    expect(silent.text()).toContain("연결된 커넥터가 없습니다");
    expect(silent.text()).toContain("1016");
  });

  it("shows a deleted tunnel without rotate commands", async () => {
    const page = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "old", "Deleted", { deleteOperationRef: "00000000-0000-4000-8000-000000000801" })),
      [ACCOUNT]: json(accountWith()),
      ...scan,
    });
    expect(page.text()).not.toContain("codename tunnel rotate");
    expect(page.text()).toContain("삭제되었거나 삭제 중인 터널입니다");
    expect([...page.container.querySelectorAll("a")].some((a) => a.getAttribute("href") === "#/operations/00000000-0000-4000-8000-000000000801")).toBe(true);
  });

  it("explains when no route is carried and keeps the tunnel when the scan or the account fails", async () => {
    const none = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "t", "Connected", { connectorCount: 1 })),
      [ACCOUNT]: json(accountWith()),
      ...scan,
      [ROUTES]: json({ items: [edge] }),
    });
    expect(none.text()).toContain("이 터널로 공개하는 도메인이 없습니다");

    const failed = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "t", "Connected", { connectorCount: 1 })),
      [ACCOUNT]: () => problem(500, "E-SYS-001", "x"),
      [PROJECTS]: () => problem(500, "E-SYS-001", "x"),
    });
    expect(failed.container.querySelector('[role="alert"]')).toBeNull();
    expect(failed.text()).toContain("도메인 목록을 읽지 못했습니다");
    expect(failed.text()).toContain("공급자 계정을 읽지 못했습니다");
  });

  it("says when only the first environments were scanned", async () => {
    let cursor = 0;
    const page = await render({
      [TUNNEL]: json(tunnelWith(TUNNEL_ID, "t", "Connected", { connectorCount: 1 })),
      [ACCOUNT]: json(accountWith()),
      ...scan,
      [ROUTES]: () => json({ items: [routeWith({ uid: `edge-${cursor}` })], nextPageToken: `t${++cursor}` }),
    });
    expect(page.text()).toContain("앞쪽");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({
      [TUNNEL]: () => (fail ? problem(404, "E-RES-001", "터널을 찾을 수 없습니다") : json(tunnelWith(TUNNEL_ID, "t", "Connected"))),
      [ACCOUNT]: json(accountWith()),
      ...scan,
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    fail = false;
    await click([...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기") as HTMLButtonElement);
    expect(page.container.querySelector("h1")?.textContent).toContain("t");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [TUNNEL]: () => new Promise<Response>(() => undefined), [ACCOUNT]: json(accountWith()), ...scan });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
