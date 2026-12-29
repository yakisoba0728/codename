// Data loading and pure helpers for SC-12 tunnels. A tunnel is a Cloudflare
// Tunnel; its provider account says which provider and account it uses. The
// routes a tunnel carries are found by walking the organization's environments:
// the API has no org-wide route list.
import type { ApiClient } from "../../api/client";
import { ApiError } from "../../api/errors";
import { collectPages, mapLimit, type Collected } from "../../api/paging";
import type { Environment, Page, Project, ProviderAccount, Route, Schemas, Tunnel } from "../../api/types";

export function listProviderAccounts(client: ApiClient, org: string, signal: AbortSignal): Promise<Collected<ProviderAccount>> {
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

export function loadTunnels(client: ApiClient, org: string, signal: AbortSignal): Promise<Collected<Tunnel>> {
  return collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/tunnels", {
      path: { orgId: org }, query: { pageSize: 100, pageToken }, signal,
    }),
  );
}

export const tunnelExample = {
  file: "tunnel.json",
  body: JSON.stringify({
    name: "<name>", spec: { groupRef: "<group-id>", providerAccountRef: "<provider-account-id>" }, baseGeneration: 0,
  } satisfies Schemas["TunnelPlan"], null, 2),
};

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
  complete: boolean;
  /** A request failed. Results from earlier pages and other environments remain usable. */
  failed: boolean;
  /** The environment cap, as opposed to the project or pagination cap. */
  environmentLimit: boolean;
}

/** The most environments scanned for carried routes; beyond it the answer is marked partial. */
export const MAX_ENVIRONMENTS = 60;

/** The most projects scanned (as in the command palette); beyond it the answer is marked partial. */
export const MAX_PROJECTS = 50;

/** Requests in flight at once while scanning, so a large organization does not hit the rate limit. */
const SCAN_CONCURRENCY = 6;

/** Read at most the items the caller will use. Absorb a failed page, never a cancellation. */
async function scanPages<T>(
  signal: AbortSignal, load: (pageToken: string | undefined) => Promise<Page<T>>, limit = Infinity,
) {
  let failed = false;
  let limited = false;
  let remaining = limit;
  const pages = await collectPages<T>(async (token) => {
    signal.throwIfAborted();
    try {
      const page = await load(token);
      if (page.items.length >= remaining) {
        limited = page.items.length > remaining || !!page.nextPageToken;
        return { items: page.items.slice(0, remaining) };
      }
      remaining -= page.items.length;
      return page;
    } catch (error) {
      if (signal.aborted) throw error;
      failed = true;
      return { items: [] };
    }
  }).catch((error: unknown) => {
    // Discard a list with a cyclic cursor without losing other environments.
    if (signal.aborted || !(error instanceof ApiError) || error.kind !== "protocol") throw error;
    failed = true;
    return { items: [] as T[], complete: false };
  });
  return { items: pages.items, complete: pages.complete && !failed && !limited, failed, limited };
}

/** A tunnel belongs to one placement group. Narrow each route list at the server
 * and still check the active exposure before reporting traffic through the tunnel. */
export async function loadCarriedRoutes(
  client: ApiClient,
  org: string,
  tunnelId: string,
  signal: AbortSignal,
  groupRef?: string,
): Promise<CarriedRoutes> {
  const projects = await scanPages(signal, (pageToken) =>
    client.get("/api/v1/organizations/{orgId}/projects", {
      path: { orgId: org }, query: { pageSize: MAX_PROJECTS, pageToken }, signal,
    }), MAX_PROJECTS,
  );
  let { complete, failed } = projects;
  let environmentLimit = false;
  const targets: Array<{ project: Project; environment: Environment }> = [];
  // Process small batches in API order, so an early full batch skips later requests.
  for (let start = 0; start < projects.items.length; start += SCAN_CONCURRENCY) {
    if (targets.length === MAX_ENVIRONMENTS) {
      environmentLimit = true;
      break;
    }
    const batch = projects.items.slice(start, start + SCAN_CONCURRENCY);
    const remaining = MAX_ENVIRONMENTS - targets.length;
    const perProject = await mapLimit(batch, SCAN_CONCURRENCY, async (project) => {
      const environments = await scanPages(signal, (pageToken) =>
        client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
          path: { orgId: org, projectId: project.metadata.uid }, query: { pageSize: remaining, pageToken }, signal,
        }), remaining,
      );
      return { project, environments };
    }, signal);
    for (const { project, environments } of perProject) {
      complete &&= environments.complete;
      failed ||= environments.failed;
      const room = MAX_ENVIRONMENTS - targets.length;
      environmentLimit ||= environments.limited || environments.items.length > room;
      for (const environment of environments.items.slice(0, room)) targets.push({ project, environment });
    }
  }
  const lists = await mapLimit(targets, SCAN_CONCURRENCY, async ({ project, environment }) => {
    const routes = await scanPages(signal, (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
        path: { orgId: org, projectId: project.metadata.uid, environmentId: environment.metadata.uid },
        query: { pageSize: 100, pageToken, groupRef }, signal,
      }),
    );
    return {
      ...routes,
      items: routes.items
        .filter((route) => route.spec.exposure.mode === "tunnel" && route.spec.exposure.tunnelRef === tunnelId)
        .map((route) => ({ route, project, environment })),
    };
  }, signal);
  return {
    items: lists.flatMap((list) => list.items).sort((a, b) => a.route.spec.host.localeCompare(b.route.spec.host)),
    complete: complete && !environmentLimit && lists.every((list) => list.complete),
    failed: failed || lists.some((list) => list.failed),
    environmentLimit,
  };
}

export function loadTunnel(client: ApiClient, org: string, tunnelId: string, signal: AbortSignal) {
  return client.get("/api/v1/organizations/{orgId}/tunnels/{tunnelId}", {
    path: { orgId: org, tunnelId }, signal,
  });
}

export function loadAccount(client: ApiClient, org: string, providerAccountId: string, signal: AbortSignal) {
  return client.get("/api/v1/organizations/{orgId}/provider-accounts/{providerAccountId}", {
    path: { orgId: org, providerAccountId }, signal,
  });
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

export type TunnelFilters = {
  search: string;
  status: "all" | "attention" | "active" | "none" | "unknown" | "provider" | Tunnel["status"]["phase"];
  sort: "priority" | "name" | "checked" | "connectors";
};
export const defaultTunnelFilters: TunnelFilters = { search: "", status: "all", sort: "priority" };

export function tunnelIndex(tunnels: readonly Tunnel[], accounts: ReadonlyMap<string, ProviderAccount>) {
  return tunnels.map((tunnel) => {
    const { spec, status, metadata } = tunnel;
    const account = accounts.get(spec.providerAccountRef);
    const connector = connectorState(tunnel);
    const providerIssue = !!account && account.status.phase !== "Ready";
    const active = connector !== "stopped";
    const attention = active && (status.phase === "Failed" || status.phase === "Disconnected"
      || connector === "none" || connector === "unknown" || providerIssue);
    const checked = Date.parse(status.lastCheckedAt ?? "");
    const search = [
      metadata.uid, metadata.name, spec.groupRef, spec.providerAccountRef, status.providerTunnelId, status.phase,
      account?.metadata.name, account?.spec.accountId, account?.spec.type,
      ...status.conditions.flatMap((c) => [c.type, c.reason]),
    ].join(" ").toLowerCase();
    return {
      tunnel, account, search, connector, attention, active, providerIssue,
      checked: Number.isFinite(checked) ? checked : Infinity,
      connectors: status.connectorCount ?? Infinity,
      priority: status.phase === "Connected" && connector === "none" ? 1 : PHASE_RANK[status.phase] ?? 6,
    };
  });
}

export function visibleTunnels(index: ReturnType<typeof tunnelIndex>, { search, status, sort }: TunnelFilters) {
  const terms = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const filtered = index.filter((row) => {
    if (!terms.every((term) => row.search.includes(term))) return false;
    switch (status) {
      case "all": return true;
      case "active": return row.active;
      case "attention": return row.attention;
      case "none": case "unknown": return row.connector === status;
      case "provider": return row.providerIssue;
      default: return row.tunnel.status.phase === status;
    }
  });
  return filtered.sort((a, b) =>
    Number(a.tunnel.status.phase === "Deleted") - Number(b.tunnel.status.phase === "Deleted")
    || (sort === "name" ? 0 : a[sort] - b[sort]) || a.tunnel.metadata.name.localeCompare(b.tunnel.metadata.name),
  );
}

export function sortTunnels(tunnels: readonly Tunnel[]): Tunnel[] {
  return visibleTunnels(tunnelIndex(tunnels, new Map()), defaultTunnelFilters).map((row) => row.tunnel);
}

export type ConnectorState = "unknown" | "connected" | "none" | "partial" | "waiting" | "stopped";

/**
 * What the connector count means for the phase. A Connected tunnel with no
 * connector is a contradiction worth showing ("none"): the CNAME then points at
 * a tunnel nothing answers (Cloudflare error 1016, 05 §6.3).
 */
export function connectorState(tunnel: Tunnel): ConnectorState {
  const { phase, connectorCount } = tunnel.status;
  if (phase === "Deleted" || phase === "Deleting") return "stopped";
  if ((phase === "Pending" || phase === "Provisioning") && !connectorCount) return "waiting";
  if (connectorCount === undefined) return "unknown";
  if (connectorCount === 0) return "none";
  if (phase === "Connected") return "connected";
  return "partial";
}

/** Whether the tunnel is being rotated now. */
export const isRotating = (tunnel: Tunnel): boolean => tunnel.status.phase === "Rotating";

/** No second plan during provisioning, rotation or deletion. */
export const canRotate = (tunnel: Tunnel): boolean =>
  ["Connected", "Disconnected", "Failed"].includes(tunnel.status.phase)
  && !tunnel.status.deleteOperationRef && Number.isSafeInteger(tunnel.metadata.generation) && tunnel.metadata.generation > 0;
