// Data loading and pure helpers for SC-12 (domains). The state of a route is
// not one field: ownership, certificate and the external check come from its
// conditions, timestamps and DNS observations. Keeping that reading out of the
// components makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Application, Condition, Route, Schemas, Tunnel } from "../../api/types";
import { isUuid } from "../../lib/cli";
import { connectorState } from "./tunnels";

type Challenge = NonNullable<Route["status"]["ownershipChallenge"]>;
export type DnsRecord = NonNullable<Route["status"]["dnsRecords"]>[number];

export interface EnvParams {
  org: string;
  project: string;
  env: string;
}

// ---------------------------------------------------------------------------
// Loading

export interface RouteNames {
  /** Apps of the environment by UID, to name and link the route's app. Empty when the list could not be read. */
  apps: ReadonlyMap<string, Application>;
  /** Tunnels of the organization by UID, to name the route's tunnel. Empty when the list could not be read. */
  tunnels: ReadonlyMap<string, Tunnel>;
  incomplete: boolean;
}

/** The best-effort reads (apps, tunnels) only name things; a failure there must not hide the routes. */
async function bestEffort<T>(load: Promise<T>, signal: AbortSignal): Promise<T | undefined> {
  try {
    return await load;
  } catch (error) {
    if (signal.aborted) throw error;
    return undefined;
  }
}

/** A linked route can be outside the bounded list. Only read it directly in that case. */
export async function loadDomains(
  client: ApiClient, params: EnvParams, signal: AbortSignal, wanted?: string,
): Promise<Collected<Route>> {
  const path = { orgId: params.org, projectId: params.project, environmentId: params.env };
  const routes = await collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
      path, query: { pageSize: 100, pageToken }, signal,
    }),
  );
  if (!routes.complete && isUuid(wanted) && !routes.items.some((r) => r.metadata.uid === wanted)) {
    const linked = await bestEffort(
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}", {
        path: { ...path, routeId: wanted }, signal,
      }), signal,
    );
    if (linked && linked.metadata.uid === wanted && linked.metadata.org === params.org
      && linked.metadata.project === params.project && linked.metadata.environment === params.env) routes.items.push(linked);
  }
  return routes;
}

/** Names are supplementary. Never hold up route diagnostics for them. */
export async function loadRouteNames(
  client: ApiClient, params: EnvParams, routes: readonly Route[], signal: AbortSignal,
): Promise<RouteNames> {
  const path = { orgId: params.org, projectId: params.project, environmentId: params.env };
  const needsTunnels = routes.some((r) => r.spec.exposure.tunnelRef || r.status.pendingExposure?.tunnelRef);
  const [apps, tunnels] = await Promise.all([
    bestEffort(
      collectPages((pageToken) =>
        client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", {
          path,
          query: { pageSize: 100, pageToken },
          signal,
        }),
      ),
      signal,
    ),
    needsTunnels ? bestEffort(
      collectPages((pageToken) =>
        client.get("/api/v1/organizations/{orgId}/tunnels", {
          path: { orgId: params.org },
          query: { pageSize: 100, pageToken },
          signal,
        }),
      ),
      signal,
    ) : undefined,
  ]);
  return {
    incomplete: !apps?.complete || (needsTunnels && !tunnels?.complete),
    apps: new Map((apps?.items ?? []).map((a) => [a.metadata.uid, a])),
    tunnels: new Map((tunnels?.items ?? []).map((t) => [t.metadata.uid, t])),
  };
}

// ---------------------------------------------------------------------------
// TLS termination (05 §6.4)

/** The rows of the TLS termination table that a route can be in. */
export type TlsRowKey = "edge" | "edgeCloudflare" | "tunnel";

/**
 * Which row of the §6.4 table applies: the exposure path, and for `edge` whether
 * the browser's TLS ends at Cloudflare (the route reports tlsTermination
 * "cloudflare") instead of at our edge.
 */
export function tlsRowOf(route: Route): TlsRowKey {
  if (route.spec.exposure.mode === "tunnel") return "tunnel";
  return route.status.tlsTermination === "cloudflare" ? "edgeCloudflare" : "edge";
}

// ---------------------------------------------------------------------------
// Ownership, certificate, external check

function conditionOf(route: Route, type: string): Condition | undefined {
  return route.status.conditions.find((c) => c.type === type);
}

export type OwnershipState = "verified" | "pending" | "failed" | "unknown";

export interface Ownership {
  state: OwnershipState;
  /** The DNSVerified reason (ReservationBound, ZoneVerified, TXTVerified, OwnershipUnverified). */
  reason: string | undefined;
  /** The TXT record to publish while a manual host waits for its first binding. */
  challenge: Challenge | undefined;
}

/**
 * Host ownership: a pending TXT challenge means the first manual binding is
 * still awaited; otherwise the DNSVerified condition decides. A route that
 * reports neither is "unknown": nothing is inferred (05 §6.3).
 */
export function ownershipOf(route: Route): Ownership {
  const challenge = route.status.ownershipChallenge;
  const condition = conditionOf(route, "DNSVerified");
  if (challenge) return { state: "pending", reason: condition?.reason, challenge };
  if (!condition) return { state: "unknown", reason: undefined, challenge: undefined };
  const state: OwnershipState = condition.status === "True" ? "verified" : condition.status === "False" ? "failed" : "unknown";
  return { state, reason: condition.reason, challenge: undefined };
}

export type CertificateKind = "ready" | "expiring" | "expired" | "failed" | "managed" | "unknown";

export interface Certificate {
  kind: CertificateKind;
  /** Whole days, rounded towards zero on either side. Use the timestamp to decide expiry. */
  days: number | undefined;
  expiresAt: string | undefined;
  reason: string | undefined;
}

/** A certificate that expires sooner than this is flagged. Renewal normally happens well before. */
export const EXPIRING_DAYS = 14;
const DAY_MS = 86_400_000;

/**
 * Certificate state: a CertificateReady=False condition is a failure; an expiry
 * decides ready, expiring or expired; a Cloudflare tunnel route has no expiry
 * of ours (Cloudflare Universal SSL); anything else is unknown.
 */
export function certificateOf(route: Route, now: number): Certificate {
  const condition = conditionOf(route, "CertificateReady");
  const expiresAt = route.status.certificateExpiresAt;
  const time = expiresAt === undefined ? NaN : Date.parse(expiresAt);
  const days = Number.isNaN(time) ? undefined : Math.trunc((time - now) / DAY_MS) || 0;
  const reason = condition?.reason;
  if (condition?.status === "False") return { kind: "failed", days, expiresAt, reason };
  if (days !== undefined) {
    const kind: CertificateKind = time <= now ? "expired" : days < EXPIRING_DAYS ? "expiring" : "ready";
    return { kind, days, expiresAt, reason };
  }
  if (condition?.status === "True") return { kind: "ready", days, expiresAt, reason };
  if (route.spec.exposure.mode === "tunnel") return { kind: "managed", days, expiresAt, reason };
  return { kind: "unknown", days, expiresAt, reason };
}

export type DnsSummary = "verified" | "pending" | "failed" | "unknown";

/** Worst DNS record observation. A verified record alone cannot confirm an HTTPS response. */
export function dnsSummaryOf(route: Route): DnsSummary {
  const records = route.status.dnsRecords ?? [];
  if (records.length === 0) return "unknown";
  if (records.some((r) => r.phase === "Failed" || r.phase === "Orphaned")) return "failed";
  if (records.every((r) => r.phase === "Verified")) return "verified";
  return "pending";
}

/** A managed DNS record whose observed value differs from the managed one. */
export function recordDiffers(record: DnsRecord): boolean {
  return record.managedValue !== undefined && record.observedValue !== undefined && record.managedValue !== record.observedValue;
}

// ---------------------------------------------------------------------------
// Ordering

const PHASE_RANK: Readonly<Record<string, number>> = {
  Failed: 0,
  Lost: 0,
  Degraded: 1,
  Diverged: 1,
  Unknown: 2,
  Pending: 3,
  Progressing: 3,
  Ready: 5,
  Reconciled: 5,
};

/** Derive each observation once, outside sort comparators. */
export function routeFacts(route: Route, now: number) {
  const ownership = ownershipOf(route);
  const certificate = certificateOf(route, now);
  const dns = dnsSummaryOf(route);
  const mismatch = route.status.dnsRecords?.some(recordDiffers) ?? false;
  const challengeExpired = !!ownership.challenge && !(Date.parse(ownership.challenge.expiresAt) > now);
  const phase = PHASE_RANK[route.status.phase] ?? 4;
  const failed = ownership.state === "failed" || challengeExpired || certificate.kind === "failed"
    || certificate.kind === "expired" || dns === "failed";
  const pending = ownership.state === "pending" || certificate.kind === "expiring" || dns === "pending"
    || !!route.status.pendingChange || phase <= 3;
  const unknown = ownership.state === "unknown" || certificate.kind === "unknown" || dns === "unknown";
  const priority = failed ? 0 : phase <= 1 || mismatch ? 1 : pending ? 2 : unknown ? 3 : 4;
  return { ownership, certificate, dns, mismatch, challengeExpired, priority };
}

export function attentionRank(route: Route, now: number): number {
  return routeFacts(route, now).priority;
}

const ROUTE_SORT = ["priority", "host", "expiry", "probe"] as const;
const ROUTE_FILTER = [
  "all", "attention", "certificate", "expired", "expiring", "failed", "unknown", "ownership",
  "dns", "mismatch", "pending", "unprobed", "tunnelIssue",
] as const;
const ROUTE_MODE = ["all", "edge", "tunnel", "manual", "managed"] as const;

export function routeFilters(query: Readonly<Record<string, string>>) {
  return {
    search: query.q ?? "",
    status: ROUTE_FILTER.find((value) => value === query.status) ?? "all",
    mode: ROUTE_MODE.find((value) => value === query.mode) ?? "all",
    sort: ROUTE_SORT.find((value) => value === query.sort) ?? "priority",
  };
}

export type RouteFilters = ReturnType<typeof routeFilters>;

export function routeQuery(uid: string, filters: RouteFilters) {
  return {
    route: uid,
    q: filters.search.trim(),
    status: filters.status === "all" ? "" : filters.status,
    mode: filters.mode === "all" ? "" : filters.mode,
    sort: filters.sort === "priority" ? "" : filters.sort,
  };
}

function timestamp(value?: string): number {
  const time = Date.parse(value ?? "");
  return Number.isFinite(time) ? time : Infinity;
}

export function indexRoutes(routes: readonly Route[], now: number, names?: RouteNames) {
  return routes.map((route) => {
    const { spec, status, metadata } = route;
    const facts = routeFacts(route, now);
    const tunnelRef = spec.exposure.tunnelRef;
    const tunnel = tunnelRef ? names?.tunnels.get(tunnelRef) : undefined;
    const tunnelIssue = !!tunnel && (["Disconnected", "Failed", "Deleted", "Deleting"].includes(tunnel.status.phase)
      || connectorState(tunnel) === "none");
    const pendingRef = status.pendingExposure?.tunnelRef;
    const search = [
      spec.host, spec.service, spec.port, metadata.name, metadata.uid, spec.applicationRef, spec.exposure.mode,
      spec.dns.mode, spec.dns.providerAccountRef, ...spec.routing.groupRefs, tunnelRef, status.phase, status.pendingChange,
      names?.apps.get(spec.applicationRef)?.metadata.name, tunnel?.metadata.name, tunnel?.status.phase,
      pendingRef, pendingRef && names?.tunnels.get(pendingRef)?.metadata.name,
      ...status.conditions.flatMap((c) => [c.type, c.reason]),
      ...(status.dnsRecords ?? []).flatMap((r) => [r.managedValue, r.observedValue, r.approvedOriginAddress]),
    ].join(" ").toLowerCase();
    return {
      route, ...facts, search, tunnelIssue, priority: tunnelIssue ? 0 : facts.priority,
      expiry: timestamp(facts.certificate.expiresAt), probe: timestamp(status.lastProbeAt),
    };
  });
}

export type RouteRow = ReturnType<typeof indexRoutes>[number];

export function visibleRoutes(index: readonly RouteRow[], filters: RouteFilters) {
  const terms = filters.search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const rows = index.filter((row) => {
    const { spec, status } = row.route;
    if (filters.mode !== "all" && filters.mode !== spec.exposure.mode && filters.mode !== spec.dns.mode) return false;
    if (!terms.every((term) => row.search.includes(term))) return false;
    switch (filters.status) {
      case "attention": return row.priority <= 2;
      case "certificate": return ["failed", "expired", "expiring"].includes(row.certificate.kind);
      case "expired": case "expiring": case "unknown": case "failed": return row.certificate.kind === filters.status;
      case "ownership": return row.ownership.state !== "verified";
      case "dns": return row.dns !== "verified" || row.mismatch;
      case "mismatch": return row.mismatch;
      case "tunnelIssue": return row.tunnelIssue;
      case "unprobed": return !Number.isFinite(row.probe);
      case "pending": return !!status.pendingChange;
      case "all": return true;
    }
  });
  const { sort } = filters;
  return rows.sort((a, b) => (sort === "host" ? 0 : a[sort] - b[sort])
    || a.route.spec.host.localeCompare(b.route.spec.host) || a.route.metadata.uid.localeCompare(b.route.metadata.uid));
}

export function sortRoutes(routes: readonly Route[], now: number): Route[] {
  return visibleRoutes(indexRoutes(routes, now), routeFilters({})).map((row) => row.route);
}

/** A stale or hidden deep link must never offer a verification command for a different host. */
export function selectRoute<T extends Route | RouteRow>(sorted: readonly T[], wanted: string | undefined): T | undefined {
  if (wanted === undefined) return sorted[0];
  return sorted.find((item: Route | RouteRow) => {
    const route = "route" in item ? item.route : item;
    return route.metadata.uid === wanted;
  });
}

/** Static examples only. No remote names or request data become copyable CLI input. */
export const routeExample = {
  file: "route.json",
  body: JSON.stringify({
    name: "<name>",
    spec: {
      host: "app.example.com", applicationRef: "<app-id>", service: "<service>", port: "<port-name>",
      exposure: { mode: "edge" }, dns: { mode: "manual" }, routing: { mode: "single", groupRefs: ["<group-id>"] },
    },
    baseGeneration: 0,
  } satisfies Schemas["RoutePlan"], null, 2),
};
