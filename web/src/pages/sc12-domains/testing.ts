// Builders for SC-12 tests. test/fixtures.ts is outside this screen's files, so
// the route, tunnel and provider-account builders live here; fold them into it
// when the screens are merged. Imported only by *.test.ts(x) files.
import type { Condition, Route } from "../../api/types";
import { APP_ID, ENV_ID, ENV_PATH, ORG_ID, PROJECT_ID, T0, condition } from "../../../test/fixtures";
import type { ProviderAccount, Tunnel } from "./types";

export const ROUTE_ID = "00000000-0000-4000-8000-0000000000f1";
export const TUNNEL_ID = "00000000-0000-4000-8000-0000000000f3";
export const ACCOUNT_ID = "00000000-0000-4000-8000-0000000000f4";
export const GROUP_ID = "00000000-0000-4000-8000-0000000000c1";
const API_VERSION = "codename.example/v1alpha1" as const;
export const ROUTES_PATH = `GET ${ENV_PATH}/routes`;
export const APPS_PATH = `GET ${ENV_PATH}/applications`;
export const TUNNELS_PATH = `GET /api/v1/organizations/${ORG_ID}/tunnels`;
export const ACCOUNTS_PATH = `GET /api/v1/organizations/${ORG_ID}/provider-accounts`;

export { condition };

interface RouteOptions {
  uid?: string;
  host?: string;
  phase?: Route["status"]["phase"];
  spec?: Partial<Route["spec"]>;
  status?: Partial<Omit<Route["status"], "phase">>;
  conditions?: Condition[];
}

/** A route in the demo environment; every field of spec and status can be replaced. */
export function routeWith(options: RouteOptions = {}): Route {
  return {
    apiVersion: API_VERSION,
    kind: "Route",
    metadata: {
      uid: options.uid ?? ROUTE_ID,
      name: "shop",
      generation: 2,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
    },
    spec: {
      host: options.host ?? "shop.example.com",
      applicationRef: APP_ID,
      service: "web",
      port: "http",
      exposure: { mode: "edge" },
      dns: { mode: "manual" },
      routing: { mode: "single", groupRefs: [GROUP_ID] },
      ...options.spec,
    },
    status: { phase: options.phase ?? "Ready", observedGeneration: 2, conditions: options.conditions ?? [], ...options.status },
  } as Route;
}

export function tunnelWith(
  uid: string,
  name: string,
  phase: Tunnel["status"]["phase"],
  status: Partial<Omit<Tunnel["status"], "phase">> = {},
  spec: Partial<Tunnel["spec"]> = {},
): Tunnel {
  return {
    apiVersion: API_VERSION,
    kind: "Tunnel",
    metadata: { uid, name, generation: 3, resourceVersion: "1", createdAt: T0, updatedAt: T0, org: ORG_ID },
    spec: { groupRef: GROUP_ID, providerAccountRef: ACCOUNT_ID, ...spec },
    status: { phase, observedGeneration: 3, conditions: [], ...status },
  };
}

export function accountWith(type: ProviderAccount["spec"]["type"] = "cloudflare", phase: ProviderAccount["status"]["phase"] = "Ready"): ProviderAccount {
  return {
    apiVersion: API_VERSION,
    kind: "ProviderAccount",
    metadata: { uid: ACCOUNT_ID, name: "acct", generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0, org: ORG_ID },
    spec: { type, accountId: "acct-1234", credentialRef: "00000000-0000-4000-8000-0000000000f5" },
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}
