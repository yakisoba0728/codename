import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { APP_ID, ENV_ID, ORG_ID, PROJECT_ID, application } from "../../../test/fixtures";
import { DomainsPage } from "./DomainsPage";
import { APPS_PATH, ROUTES_PATH, ROUTE_ID, TUNNELS_PATH, TUNNEL_ID, condition, routeWith, tunnelWith } from "../../../test/fixtures";

const params = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID };
const render = (routes: Parameters<typeof renderPage>[1]["routes"], query: Record<string, string> = {}) =>
  renderPage(<DomainsPage params={params} query={query} />, { routes });

const future = (days: number) => new Date(Date.now() + days * 86_400_000).toISOString();
const base = {
  [APPS_PATH]: json({ items: [application({}, {})] }),
  [TUNNELS_PATH]: json({ items: [tunnelWith(TUNNEL_ID, "k3s-tunnel", "Connected", { connectorCount: 2 })] }),
};

describe("SC-12 domains", () => {
  it("lists routes with failures first and shows the selected route's states", async () => {
    const verified = routeWith({
      uid: "r-ok",
      host: "ok.example.com",
      conditions: [condition("DNSVerified", "True", "ZoneVerified"), condition("CertificateReady", "True", "Issued")],
      status: { certificateExpiresAt: future(60), lastProbeAt: "2026-12-14T01:00:00Z", dnsRecords: [{ phase: "Verified", managedValue: "203.0.113.10", observedValue: "203.0.113.10" }] },
    });
    const failed = routeWith({
      uid: "r-bad",
      host: "bad.example.com",
      phase: "Degraded",
      conditions: [condition("DNSVerified", "False", "OwnershipUnverified"), condition("CertificateReady", "False", "AcmeFailed", "challenge failed")],
      status: { dnsRecords: [{ phase: "Failed", managedValue: "203.0.113.10", observedValue: "198.51.100.7" }] },
    });
    const page = await render({ ...base, [ROUTES_PATH]: json({ items: [verified, failed] }) });

    const rows = [...page.container.querySelectorAll("table")[0]!.querySelectorAll("tbody tr")];
    expect(rows.map((r) => r.querySelector("a")?.textContent)).toEqual(["bad.example.com", "ok.example.com"]);
    expect(rows[0]?.textContent).toContain("확인 실패");
    expect(rows[0]?.textContent).toContain("발급 실패");
    expect(rows[0]?.textContent).toContain("edge · manual");
    expect(rows[1]?.textContent).toContain("확인됨");
    // the worst route is shown in detail by default, with its conditions and the DNS mismatch
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(
      `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/domains?route=r-bad`,
    );
    expect(page.text()).toContain("OwnershipUnverified");
    expect(page.text()).toContain("AcmeFailed");
    expect(page.text()).toContain("challenge failed");
    expect(page.text()).toContain("198.51.100.7");
    expect(page.text()).toContain("관리값과 다릅니다");
    // TLS row for an edge route
    expect(page.text()).toContain("우리 에지(Traefik)");
    expect(page.text()).toContain("Let's Encrypt(HTTP-01)");
    // CLI next steps use the route and scope IDs
    expect(page.text()).toContain("codename route set --dry-run --from-stdin");
    expect(page.text()).toContain("codename route verify");
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
  });

  it("shows the route named in the URL, with its tunnel, TLS row and verified external check", async () => {
    const route = routeWith({
      uid: ROUTE_ID,
      host: "wiki.example.com",
      spec: { exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID }, dns: { mode: "managed", providerAccountRef: "00000000-0000-4000-8000-0000000000f4" } },
      status: { tlsTermination: "cloudflare", lastProbeAt: "2026-12-14T01:00:00Z", dnsRecords: [{ phase: "Verified", managedValue: "t.cfargotunnel.com", observedValue: "t.cfargotunnel.com" }] },
    });
    const other = routeWith({ uid: "r-other", host: "a.example.com" });
    const page = await render({ ...base, [ROUTES_PATH]: json({ items: [other, route] }) }, { route: ROUTE_ID });

    expect(page.text()).toContain("Cloudflare Universal SSL");
    expect(page.text()).toContain("Cloudflare가 평문을 봅니다");
    expect(page.text()).toContain("Cloudflare 관리");
    const tunnelLink = [...page.container.querySelectorAll("a")].find((a) => a.textContent === "k3s-tunnel");
    expect(tunnelLink?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/tunnels/${TUNNEL_ID}`);
    const appLink = [...page.container.querySelectorAll("a")].find((a) => a.getAttribute("href")?.includes(`/apps/${APP_ID}`));
    expect(appLink).toBeDefined();
    // a selected row is marked
    expect(page.container.querySelector('tr[data-state="selected"]')?.textContent).toContain("wiki.example.com");
  });

  it("shows the TXT challenge and the expiring certificate of a pending manual route", async () => {
    const route = routeWith({
      phase: "Pending",
      status: {
        certificateExpiresAt: future(5),
        ownershipChallenge: { txtName: "_codename-verify.shop.example.com", txtValue: "chal-123", expiresAt: "2026-12-21T00:00:00Z" },
      },
    });
    const page = await render({ ...base, [ROUTES_PATH]: json({ items: [route] }) });
    expect(page.text()).toContain("확인 대기");
    expect(page.text()).toContain("_codename-verify.shop.example.com");
    expect(page.text()).toContain("chal-123");
    expect(page.text()).toContain("곧 만료");
  });

  it("renders host and DNS text as text, never as markup", async () => {
    const evil = '<img src=x onerror="alert(1)">.example.com';
    const page = await render({ ...base, [ROUTES_PATH]: json({ items: [routeWith({ host: evil })] }) });
    expect(page.container.querySelector("img")).toBeNull();
    expect(page.text()).toContain(evil);
  });

  it("still lists routes when the app and tunnel lists fail", async () => {
    const page = await render({
      [ROUTES_PATH]: json({ items: [routeWith({ spec: { exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID } } })] }),
      [APPS_PATH]: () => problem(503, "E-SYS-002", "down"),
      [TUNNELS_PATH]: () => problem(503, "E-SYS-002", "down"),
    });
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("shop.example.com");
  });

  it("says so when the list was cut off at the page cap", async () => {
    const page = await render({
      ...base,
      [ROUTES_PATH]: (request) => json({ items: [routeWith({ uid: `r${request.url.length}`, host: `h${request.url.length}.example.com` })], nextPageToken: `t${request.url.length}` }),
    });
    expect(page.text()).toContain("항목이 많아 앞쪽");
  });

  it("points an environment without domains at route set", async () => {
    const page = await render({ ...base, [ROUTES_PATH]: json({ items: [] }) });
    expect(page.text()).toContain("도메인이 없습니다");
    expect(page.text()).toContain("codename route set");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({
      ...base,
      [ROUTES_PATH]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-SYS-002");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("도메인이 없습니다");
  });

  it("renders a loading state first", async () => {
    const page = await render({ ...base, [ROUTES_PATH]: () => new Promise<Response>(() => undefined) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});

