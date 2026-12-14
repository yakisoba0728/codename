import { describe, expect, it } from "vitest";
import { canRotate, connectorState, isRotating, loadCarriedRoutes, MAX_PROJECTS, sortTunnels } from "./tunnels";
import { createClient } from "../../api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json } from "../../../test/fake-fetch";
import { environment, ORG_ID, project, routeWith, tunnelWith, TUNNEL_ID } from "../../../test/fixtures";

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
    expect(connectorState(tunnelWith("1", "t", "Connected"))).toBe("none");
    expect(connectorState(tunnelWith("1", "t", "Rotating", { connectorCount: 3 }))).toBe("partial");
    expect(connectorState(tunnelWith("1", "t", "Provisioning"))).toBe("waiting");
    expect(connectorState(tunnelWith("1", "t", "Deleted", { connectorCount: 1 }))).toBe("stopped");
  });

  it("knows rotation and what can be rotated", () => {
    expect(isRotating(tunnelWith("1", "t", "Rotating"))).toBe(true);
    expect(isRotating(tunnelWith("1", "t", "Connected"))).toBe(false);
    expect(canRotate(tunnelWith("1", "t", "Connected"))).toBe(true);
    expect(canRotate(tunnelWith("1", "t", "Deleted"))).toBe(false);
  });
});

describe("loadCarriedRoutes", () => {
  it("bounds the requests in flight and the projects scanned", async () => {
    const orgPath = `/api/v1/organizations/${ORG_ID}`;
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
