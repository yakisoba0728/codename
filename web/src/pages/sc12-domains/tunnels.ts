// Data loading and pure helpers for SC-12 tunnels. A tunnel is a Cloudflare
// Tunnel; its provider account says which provider and account it uses. The
// routes a tunnel carries are found by walking the organization's environments:
// the API has no org-wide route list.
import type { ApiClient } from "../../api/client";
import { collectPages, mapLimit, type Collected } from "../../api/paging";
import type { Environment, Project, ProviderAccount, Route, Tunnel } from "../../api/types";

async function bestEffort<T>(load: Promise<T>, signal: AbortSignal): Promise<T | undefined> {
  try {
    return await load;
  } catch (error) {
    if (signal.aborted) throw error;
    return undefined;
  }
}

function listProviderAccounts(client: ApiClient, org: string, signal: AbortSignal): Promise<Collected<ProviderAccount>> {
  return collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/provider-accounts", {
      path: { orgId: org },
      query: { pageSize: 100, pageToken },
      signal,
    }),
  );
}

// ---------------------------------------------------------------------------
// Tunnel list

export interface TunnelsView {
  tunnels: Collected<Tunnel>;
  /** Provider accounts by UID; empty when the list could not be read. */
  accounts: ReadonlyMap<string, ProviderAccount>;
}

export async function loadTunnels(client: ApiClient, org: string, signal: AbortSignal): Promise<TunnelsView> {
  const [tunnels, accounts] = await Promise.all([
    collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/tunnels", {
        path: { orgId: org },
        query: { pageSize: 100, pageToken },
        signal,
      }),
    ),
    bestEffort(listProviderAccounts(client, org, signal), signal),
  ]);
  return { tunnels, accounts: new Map((accounts?.items ?? []).map((a) => [a.metadata.uid, a])) };
}

// ---------------------------------------------------------------------------
// Tunnel detail

/** A route a tunnel carries, with where it lives. */
export interface CarriedRoute {
  route: Route;
  project: Project;
  environment: Environment;
}

export interface CarriedRoutes {
  items: CarriedRoute[];
  /** False when a list hit the page cap or more than MAX_PROJECTS projects or MAX_ENVIRONMENTS environments exist. */
  complete: boolean;
}

/** The most environments scanned for carried routes; beyond it the answer is marked partial. */
export const MAX_ENVIRONMENTS = 60;

/** The most projects scanned (as in the command palette); beyond it the answer is marked partial. */
export const MAX_PROJECTS = 50;

/** Requests in flight at once while scanning, so a large organization does not hit the rate limit. */
const SCAN_CONCURRENCY = 6;

export interface TunnelView {
  tunnel: Tunnel;
  account: ProviderAccount | undefined;
  /** Undefined when the scan failed; the tunnel itself is still shown. */
  carried: CarriedRoutes | undefined;
}

/** Routes of the organization whose exposure is this tunnel. */
export async function loadCarriedRoutes(
  client: ApiClient,
  org: string,
  tunnelId: string,
  signal: AbortSignal,
): Promise<CarriedRoutes> {
  const projects = await collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/projects", { path: { orgId: org }, query: { pageSize: 100, pageToken }, signal }),
  );
  const scannedProjects = projects.items.slice(0, MAX_PROJECTS);
  const perProject = await mapLimit(
    scannedProjects,
    SCAN_CONCURRENCY,
    async (project) => ({
      project,
      environments: await collectPages((pageToken) =>
        client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
          path: { orgId: org, projectId: project.metadata.uid },
          query: { pageSize: 100, pageToken },
          signal,
        }),
      ),
    }),
    signal,
  );
  const targets = perProject.flatMap(({ project, environments }) => environments.items.map((environment) => ({ project, environment })));
  const scanned = targets.slice(0, MAX_ENVIRONMENTS);
  let complete = projects.complete && projects.items.length <= MAX_PROJECTS && perProject.every((p) => p.environments.complete) && targets.length <= MAX_ENVIRONMENTS;
  const lists = await mapLimit(
    scanned,
    SCAN_CONCURRENCY,
    async ({ project, environment }) => {
      const routes = await collectPages((pageToken) =>
        client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
          path: { orgId: org, projectId: project.metadata.uid, environmentId: environment.metadata.uid },
          query: { pageSize: 100, pageToken },
          signal,
        }),
      );
      if (!routes.complete) complete = false;
      return routes.items
        .filter((route) => route.spec.exposure.tunnelRef === tunnelId)
        .map((route) => ({ route, project, environment }));
    },
    signal,
  );
  return { items: lists.flat().sort((a, b) => a.route.spec.host.localeCompare(b.route.spec.host)), complete };
}

/** getTunnel, plus its provider account and the routes it carries (both best-effort). */
export async function loadTunnel(client: ApiClient, org: string, tunnelId: string, signal: AbortSignal): Promise<TunnelView> {
  const tunnel = await client.get("/api/v1/organizations/{orgId}/tunnels/{tunnelId}", {
    path: { orgId: org, tunnelId },
    signal,
  });
  const [account, carried] = await Promise.all([
    bestEffort(
      client.get("/api/v1/organizations/{orgId}/provider-accounts/{providerAccountId}", {
        path: { orgId: org, providerAccountId: tunnel.spec.providerAccountRef },
        signal,
      }),
      signal,
    ),
    bestEffort(loadCarriedRoutes(client, org, tunnelId, signal), signal),
  ]);
  return { tunnel, account, carried };
}

// ---------------------------------------------------------------------------
// Derived facts

const PHASE_RANK: Readonly<Record<string, number>> = {
  Failed: 0,
  Disconnected: 1,
  Rotating: 2,
  Provisioning: 3,
  Pending: 3,
  Deleting: 4,
  Connected: 5,
  Deleted: 9,
};

/** Tunnels that need a look first; deleted history last; names break ties. */
export function sortTunnels(tunnels: readonly Tunnel[]): Tunnel[] {
  return [...tunnels].sort(
    (a, b) =>
      (PHASE_RANK[a.status.phase] ?? 6) - (PHASE_RANK[b.status.phase] ?? 6) ||
      a.metadata.name.localeCompare(b.metadata.name),
  );
}

export type ConnectorState = "connected" | "none" | "partial" | "waiting" | "stopped";

/**
 * What the connector count means for the phase. A Connected tunnel with no
 * connector is a contradiction worth showing ("none"): the CNAME then points at
 * a tunnel nothing answers (Cloudflare error 1016, 05 §6.3).
 */
export function connectorState(tunnel: Tunnel): ConnectorState {
  const { phase, connectorCount } = tunnel.status;
  if (phase === "Deleted" || phase === "Deleting") return "stopped";
  if (phase === "Pending" || phase === "Provisioning") return "waiting";
  if (connectorCount === undefined || connectorCount === 0) return "none";
  if (phase === "Connected") return "connected";
  return "partial";
}

/** Whether the tunnel is being rotated now. */
export const isRotating = (tunnel: Tunnel): boolean => tunnel.status.phase === "Rotating";

/** A tunnel in these phases can still be rotated; a deleted one cannot. */
export const canRotate = (tunnel: Tunnel): boolean => tunnel.status.phase !== "Deleted" && tunnel.status.phase !== "Deleting";
