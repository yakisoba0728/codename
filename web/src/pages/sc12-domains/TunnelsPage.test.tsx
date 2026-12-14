import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ORG_ID } from "../../../test/fixtures";
import { TunnelsPage } from "./TunnelsPage";
import { ACCOUNTS_PATH, TUNNELS_PATH, TUNNEL_ID, accountWith, tunnelWith } from "../../../test/fixtures";

const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<TunnelsPage params={{ org: ORG_ID }} query={{}} />, { routes });

describe("SC-12 tunnel list", () => {
  it("lists tunnels with the provider, phase and connectors, worst first", async () => {
    const page = await render({
      [TUNNELS_PATH]: json({
        items: [
          tunnelWith(TUNNEL_ID, "ok-tunnel", "Connected", { connectorCount: 2, lastCheckedAt: "2026-12-14T01:00:00Z" }),
          tunnelWith("t2", "down-tunnel", "Disconnected", { connectorCount: 0 }),
          tunnelWith("t3", "rot-tunnel", "Rotating", { connectorCount: 3 }),
          tunnelWith("t4", "old-tunnel", "Deleted"),
        ],
      }),
      [ACCOUNTS_PATH]: json({ items: [accountWith("cloudflare")] }),
    });
    const rows = [...page.container.querySelectorAll("tbody tr")];
    expect(rows.map((r) => r.querySelector("a")?.textContent)).toEqual(["down-tunnel", "rot-tunnel", "ok-tunnel", "old-tunnel"]);
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/tunnels/t2`);
    expect(rows[0]?.textContent).toContain("Disconnected");
    expect(rows[0]?.textContent).toContain("Cloudflare Tunnel");
    expect(rows[1]?.textContent).toContain("토큰 교체 중");
    expect(rows[2]?.querySelectorAll("td")[3]?.textContent).toBe("2");
    expect(page.text()).toContain("codename tunnel connect");
    expect(page.text()).toContain("삭제된 터널은 기록으로 남아 있습니다");
  });

  it("names a Tailscale account and survives an unreadable account list", async () => {
    const page = await render({
      [TUNNELS_PATH]: json({ items: [tunnelWith(TUNNEL_ID, "ts", "Connected", { connectorCount: 1 })] }),
      [ACCOUNTS_PATH]: json({ items: [accountWith("tailscale")] }),
    });
    expect(page.text()).toContain("Tailscale");

    const degraded = await render({
      [TUNNELS_PATH]: json({ items: [tunnelWith(TUNNEL_ID, "ts", "Connected", { connectorCount: 1 })] }),
      [ACCOUNTS_PATH]: () => problem(500, "E-SYS-001", "x"),
    });
    expect(degraded.container.querySelector('[role="alert"]')).toBeNull();
    expect(degraded.text()).toContain("공급자 계정을 읽지 못했습니다");
  });

  it("says so when the list was cut off at the page cap", async () => {
    const page = await render({
      [TUNNELS_PATH]: (request) => json({ items: [tunnelWith(`t${request.url.length}`, "t", "Connected")], nextPageToken: `n${request.url.length}` }),
      [ACCOUNTS_PATH]: json({ items: [] }),
    });
    expect(page.text()).toContain("항목이 많아 앞쪽");
  });

  it("points an organization without tunnels at tunnel connect", async () => {
    const page = await render({ [TUNNELS_PATH]: json({ items: [] }), [ACCOUNTS_PATH]: json({ items: [] }) });
    expect(page.text()).toContain("연결된 터널이 없습니다");
    expect(page.text()).toContain("codename tunnel connect");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({
      [TUNNELS_PATH]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })),
      [ACCOUNTS_PATH]: json({ items: [] }),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-SYS-002");
    fail = false;
    await click([...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도") as HTMLButtonElement);
    expect(page.text()).toContain("연결된 터널이 없습니다");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [TUNNELS_PATH]: () => new Promise<Response>(() => undefined), [ACCOUNTS_PATH]: json({ items: [] }) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
