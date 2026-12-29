import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import { ACCOUNT_ID, ACCOUNTS_PATH, accountWith, APP_ID, application, APPS_PATH, changePlan, ENV_ID, ENV_PATH, GROUP_ID,
  ORG_ID, PROJECT_ID, ROUTE_ID, routeWith, secretRef, SERVER_ID, TARGET_ID, TUNNEL_ID, TUNNELS_PATH, tunnelWith } from "../../../test/fixtures";
import { enter, openPlan, select } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { ConnectProvider } from "./ProviderActions";
import { RouteActions, RoutePlan } from "./RouteActions";
import { ConnectTunnel, TunnelActions } from "./TunnelActions";

const params = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID };
const root = "/api/v1/organizations/" + ORG_ID;
const post = "POST " + ENV_PATH + "/routes/plan";
const app = () => {
  const data = application();
  data.spec.placements[0]!.replicas = 1;
  return data;
};

describe("provider, tunnel and domain management", () => {
  it("binds Cloudflare zones and the selected provider credential version", async () => {
    const key = secretRef(TARGET_ID, "cloudflare", "CLOUDFLARE", { purpose: "provider-cloudflare", version: 2, versionRef: SERVER_ID });
    const page = await renderPage(<ConnectProvider orgId={ORG_ID} />, { routes: {
      ["GET " + root + "/secret-refs"]: json({ items: [key] }),
      ["POST " + root + "/provider-accounts/connect/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "production");
    await enter(form, "external", "c".repeat(32));
    await select(form, "credential-choice", SERVER_ID);
    await enter(form, "zones", "zone1,zone1");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    await enter(form, "zones", "zone1, zone2");
    await submit(form);
    expect(page.calls.at(-1)?.body).toMatchObject({ spec: {
      type: "cloudflare", accountId: "c".repeat(32), credentialRef: SERVER_ID, zoneRefs: ["zone1", "zone2"],
    } });
  });

  it("offers only a Docker group with an edge server when connecting a tunnel", async () => {
    const group = {
      kind: "PlacementGroup", metadata: { org: ORG_ID, uid: GROUP_ID, name: "edge" },
      spec: { runtime: "docker", edgeServerRef: SERVER_ID }, status: { phase: "Ready" },
    };
    const page = await renderPage(<ConnectTunnel orgId={ORG_ID} />, { routes: {
      [ACCOUNTS_PATH]: json({ items: [accountWith()] }),
      ["GET " + root + "/placement-groups"]: json({ items: [group, {
        ...group, metadata: { ...group.metadata, uid: TARGET_ID, name: "private-only" }, spec: { runtime: "docker" },
      }] }),
      ["POST " + root + "/tunnels/connect/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    expect(form.textContent).not.toContain("private-only");
    await enter(form, "name", "edge-route");
    await select(form, "account", ACCOUNT_ID);
    await select(form, "group", GROUP_ID);
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ name: "edge-route", baseGeneration: 0, spec: {
      groupRef: GROUP_ID, providerAccountRef: ACCOUNT_ID,
    } });
  });

  it("rotates normally unless emergency replacement was explicitly selected", async () => {
    const item = tunnelWith(TUNNEL_ID, "edge", "Connected", { providerTunnelId: TARGET_ID });
    const page = await renderPage(<TunnelActions orgId={ORG_ID} tunnel={item} />, { routes: {
      ["POST " + root + "/tunnels/" + TUNNEL_ID + "/rotate/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container, "터널 키 교체");
    expect(form.querySelector<HTMLInputElement>("[name=compromised]")?.checked).toBe(false);
    await click(form.querySelector("[name=compromised]")!);
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ baseGeneration: 3, compromised: true });
  });

  it("uses declared HTTP ports and only their placements, keeping new edge DNS manual", async () => {
    const page = await renderPage(<RoutePlan params={params} />, { routes: {
      [APPS_PATH]: json({ items: [app()] }), [post]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "shop");
    await enter(form, "host", "bad..example.org");
    await select(form, "application", APP_ID);
    expect(form.textContent).not.toContain("worker-seoul");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    await enter(form, "host", "shop.example.org");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ name: "shop", baseGeneration: 0, spec: {
      host: "shop.example.org", applicationRef: APP_ID, service: "api", port: "http",
      exposure: { mode: "edge" }, dns: { mode: "manual" }, routing: { mode: "single", groupRefs: [GROUP_ID] },
    } });
  });

  it("pins managed DNS to the connected tunnel account and excludes other groups", async () => {
    const route = routeWith({ spec: { service: "api" } });
    const page = await renderPage(<RoutePlan params={params} route={route} />, { routes: {
      [APPS_PATH]: json({ items: [app()] }), [post]: json(changePlan(), 201),
      [TUNNELS_PATH]: json({ items: [
        tunnelWith(TUNNEL_ID, "edge", "Connected"), tunnelWith(TARGET_ID, "wrong-group", "Connected", {}, { groupRef: SERVER_ID }),
      ] }),
    } });
    const form = await openPlan(page.container);
    await select(form, "exposure", "tunnel");
    expect(form.textContent).not.toContain("wrong-group");
    await select(form, "tunnel", TUNNEL_ID);
    await select(form, "dns", "managed");
    await submit(form);
    expect(page.calls.at(-1)?.body).toMatchObject({ name: "shop", baseGeneration: 2, spec: {
      exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID }, dns: { mode: "managed", providerAccountRef: ACCOUNT_ID },
      routing: { groupRefs: [GROUP_ID] },
    } });
  });

  it("rejects another environment and pending routes before offering deletion", async () => {
    const route = routeWith({ status: { pendingChange: "delete" } });
    const page = await renderPage(<><RouteActions params={params} route={route} />
      <RouteActions params={{ ...params, env: APP_ID }} route={routeWith()} /></>, { routes: {} });
    expect(page.text()).not.toContain("삭제");
    const other = await renderPage(<RouteActions params={params} route={routeWith()} />, { routes: {
      ["POST " + ENV_PATH + "/routes/" + ROUTE_ID + "/delete/plan"]: json(changePlan(), 201),
    } });
    await submit(await openPlan(other.container, "경로 삭제"));
    expect(other.calls[0]?.body).toEqual({ baseGeneration: 2 });
  });
});
