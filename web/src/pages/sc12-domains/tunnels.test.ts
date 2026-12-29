import { describe, expect, it } from "vitest";
import {
  canRotate, connectorState, defaultTunnelFilters, isRotating, loadCarriedRoutes, MAX_ENVIRONMENTS, MAX_PROJECTS,
  sortTunnels, tunnelIndex, visibleTunnels,
} from "./tunnels";
import { createClient } from "../../api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json, problem } from "../../../test/fake-fetch";
import {
  accountWith, environment, ENV_ID, GROUP_ID, ORG_ID, project, PROJECT_ID, ROUTES_PATH, routeWith, tunnelWith, TUNNEL_ID,
} from "../../../test/fixtures";

describe("tunnel helpers", () => {
  it("orders failed and disconnected tunnels first, deleted last", () => {
    const rows = sortTunnels([
      tunnelWith("1", "b-ok", "Connected"),
      tunnelWith("2", "z-gone", "Deleted"),
      tunnelWith("3", "c-down", "Disconnected"),
      tunnelWith("4", "a-ok", "Connected"),
      tunnelWith("5", "d-rot", "Rotating"),
      tunnelWith("6", "e-fail", "Failed"),
    ]);
    expect(rows.map((t) => t.metadata.name)).toEqual(["e-fail", "c-down", "d-rot", "a-ok", "b-ok", "z-gone"]);
  });

  it("reads the connector count against the phase", () => {
    expect(connectorState(tunnelWith("1", "t", "Connected", { connectorCount: 2 }))).toBe("connected");
    expect(connectorState(tunnelWith("1", "t", "Connected", { connectorCount: 0 }))).toBe("none");
    expect(connectorState(tunnelWith("1", "t", "Connected"))).toBe("unknown");
    expect(connectorState(tunnelWith("1", "t", "Rotating", { connectorCount: 3 }))).toBe("partial");
    expect(connectorState(tunnelWith("1", "t", "Provisioning"))).toBe("waiting");
    expect(connectorState(tunnelWith("1", "t", "Deleted", { connectorCount: 1 }))).toBe("stopped");
  });

  it("knows rotation and what can be rotated", () => {
    expect(isRotating(tunnelWith("1", "t", "Rotating"))).toBe(true);
    expect(isRotating(tunnelWith("1", "t", "Connected"))).toBe(false);
    expect(canRotate(tunnelWith("1", "t", "Connected"))).toBe(true);
    expect(canRotate(tunnelWith("1", "t", "Rotating"))).toBe(false);
    expect(canRotate(tunnelWith("1", "t", "Provisioning"))).toBe(false);
    expect(canRotate(tunnelWith("1", "t", "Connected", { deleteOperationRef: "op" }))).toBe(false);
    expect(canRotate(tunnelWith("1", "t", "Deleted"))).toBe(false);
  });

  it("separates missing observations from zero and searches account IDs alongside names", () => {
    const account = accountWith();
    const index = tunnelIndex([
      tunnelWith("good", "east", "Connected", { connectorCount: 4 }),
      tunnelWith("zero", "west", "Connected", { connectorCount: 0 }),
      tunnelWith("unknown", "north", "Connected"),
      tunnelWith("gone", "south", "Deleted", { connectorCount: 0 }),
    ], new Map([[account.metadata.uid, account]]));
    const ids = (filters: Partial<typeof defaultTunnelFilters>) => visibleTunnels(index, { ...defaultTunnelFilters, ...filters })
      .map(({ tunnel }) => tunnel.metadata.uid);
    expect(ids({ sort: "connectors" })).toEqual(["zero", "good", "unknown", "gone"]);
    expect(ids({ status: "attention" })).toEqual(["zero", "unknown"]);
    expect(ids({ status: "none" })).toEqual(["zero"]);
    expect(ids({ status: "unknown" })).toEqual(["unknown"]);
    expect(ids({ search: "WESt acct-1234 cloudflare" })).toEqual(["zero"]);
  });
});

describe("loadCarriedRoutes", () => {
  const orgPath = `/api/v1/organizations/${ORG_ID}`;
  const projectsPath = `GET ${orgPath}/projects`;
  const envsPath = `${projectsPath}/${PROJECT_ID}/environments`;

  it("retains successful pages when another project and the next route page fail", async () => {
    const route = routeWith({ spec: { exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID } } });
    const faked = fakeFetch({
      [projectsPath]: json({ items: [project(PROJECT_ID, "store"), project("other", "other")] }),
      [envsPath]: json({ items: [environment(ENV_ID, "prod", PROJECT_ID)] }),
      [`${projectsPath}/other/environments`]: () => problem(403, "E-AUTH-002"),
      [ROUTES_PATH]: (request) => request.url.includes("pageToken=next")
        ? problem(503, "E-SYS-002") : json({ items: [route], nextPageToken: "next" }),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: faked.fetch });
    const result = await loadCarriedRoutes(client, ORG_ID, TUNNEL_ID, new AbortController().signal, GROUP_ID);
    expect(result).toMatchObject({ complete: false, failed: true, environmentLimit: false, items: [{ route }] });
    const routeCalls = faked.calls.filter((call) => call.path.endsWith("/routes"));
    expect(routeCalls).toHaveLength(2);
    expect(routeCalls.every(({ url }) => url.includes(`groupRef=${GROUP_ID}`))).toBe(true);
  });

  it("stops following cursors and skips later batches once the environment cap is full", async () => {
    const items = Array.from({ length: MAX_ENVIRONMENTS }, (_, i) => environment(`e${i}`, "prod", PROJECT_ID));
    const replies: Parameters<typeof fakeFetch>[0] = {
      [projectsPath]: json({ items: [project(PROJECT_ID, "store"), ...Array.from({ length: 10 }, (_, i) => project(`p${i}`, "team"))] }),
      [envsPath]: json({ items, nextPageToken: "unused" }),
    };
    for (let i = 0; i < 10; i++) replies[`${projectsPath}/p${i}/environments`] = json({ items: [] });
    for (const env of items) replies[`${envsPath}/${env.metadata.uid}/routes`] = json({ items: [] });
    const faked = fakeFetch(replies);
    const client = createClient({ session: createDevBearerSession(), fetch: faked.fetch });
    const result = await loadCarriedRoutes(client, ORG_ID, TUNNEL_ID, new AbortController().signal);
    expect(result).toMatchObject({ complete: false, environmentLimit: true, failed: false });
    expect(faked.calls.filter((call) => call.path.endsWith("/environments"))).toHaveLength(6);
    expect(faked.calls.some((call) => call.url.includes("pageToken=unused"))).toBe(false);
    expect(faked.calls.filter((call) => call.path.endsWith("/routes"))).toHaveLength(MAX_ENVIRONMENTS);
  });

  it("propagates cancellation instead of reporting an incomplete inventory", async () => {
    const faked = fakeFetch({});
    const client = createClient({ session: createDevBearerSession(), fetch: faked.fetch });
    const controller = new AbortController();
    controller.abort();
    await expect(loadCarriedRoutes(client, ORG_ID, TUNNEL_ID, controller.signal)).rejects.toMatchObject({ name: "AbortError" });
    expect(faked.calls).toHaveLength(0);
  });

  it("bounds the requests in flight and the projects scanned", async () => {
    const uid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
    const projects = Array.from({ length: 120 }, (_, i) => project(uid(i + 1), `p${i}`));
    let inFlight = 0;
    let peak = 0;
    const slow = (body: (path: string) => unknown) => async (request: { path: string }) => {
      inFlight++;
      peak = Math.max(peak, inFlight);
      await new Promise((resolve) => setTimeout(resolve, 1));
      inFlight--;
      return json(body(request.path));
    };
    const environmentLists = new Set<string>();
    const routes: Parameters<typeof fakeFetch>[0] = {
      [`GET ${orgPath}/projects`]: slow(() => ({ items: projects })),
    };
    for (const p of projects) {
      const projectId = p.metadata.uid;
      const envId = uid(1000 + Number(projectId.slice(-12)));
      routes[`GET ${orgPath}/projects/${projectId}/environments`] = slow((path) => {
        environmentLists.add(path);
        return { items: [environment(envId, "prod", projectId)] };
      });
      routes[`GET ${orgPath}/projects/${projectId}/environments/${envId}/routes`] = slow(() => ({
        items: [routeWith({ spec: { exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID } } })],
      }));
    }
    const faked = fakeFetch(routes);
    const client = createClient({ session: createDevBearerSession(), fetch: faked.fetch });
    const carried = await loadCarriedRoutes(client, ORG_ID, TUNNEL_ID, new AbortController().signal);
    expect(peak).toBeLessThanOrEqual(6);
    expect(environmentLists.size).toBe(MAX_PROJECTS);
    expect(carried.complete).toBe(false);
    expect(carried.items.length).toBeGreaterThan(0);
  });
});
