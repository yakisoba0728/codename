// Data loading and pure helpers for SC-12 (domains). The state of a route is
// not one field: ownership, certificate and the external check come from its
// conditions, timestamps and DNS observations. Keeping that reading out of the
// components makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Application, Condition, Route } from "../../api/types";
import type { Tunnel } from "./types";

type Challenge = NonNullable<Route["status"]["ownershipChallenge"]>;
export type DnsRecord = NonNullable<Route["status"]["dnsRecords"]>[number];

export interface EnvParams {
  org: string;
  project: string;
  env: string;
}

// ---------------------------------------------------------------------------
// Loading

export interface DomainsView {
  routes: Collected<Route>;
  /** Apps of the environment by UID, to name and link the route's app. Empty when the list could not be read. */
  apps: ReadonlyMap<string, Application>;
  /** Tunnels of the organization by UID, to name the route's tunnel. Empty when the list could not be read. */
  tunnels: ReadonlyMap<string, Tunnel>;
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

export async function loadDomains(client: ApiClient, params: EnvParams, signal: AbortSignal): Promise<DomainsView> {
  const path = { orgId: params.org, projectId: params.project, environmentId: params.env };
  const [routes, apps, tunnels] = await Promise.all([
    collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
        path,
        query: { pageSize: 100, pageToken },
        signal,
      }),
    ),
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
    bestEffort(
      collectPages((pageToken) =>
        client.get("/api/v1/organizations/{orgId}/tunnels", {
          path: { orgId: params.org },
          query: { pageSize: 100, pageToken },
          signal,
        }),
      ),
      signal,
    ),
  ]);
  return {
    routes,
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
  /** Whole days until expiry (negative when expired); undefined without an expiry. */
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
  const days = Number.isNaN(time) ? undefined : Math.floor((time - now) / DAY_MS);
  const reason = condition?.reason;
  if (condition?.status === "False") return { kind: "failed", days, expiresAt, reason };
  if (days !== undefined) {
    const kind: CertificateKind = days < 0 ? "expired" : days < EXPIRING_DAYS ? "expiring" : "ready";
    return { kind, days, expiresAt, reason };
  }
  if (condition?.status === "True") return { kind: "ready", days, expiresAt, reason };
  if (route.spec.exposure.mode === "tunnel") return { kind: "managed", days, expiresAt, reason };
  return { kind: "unknown", days, expiresAt, reason };
}

export type DnsSummary = "verified" | "pending" | "failed" | "unknown";

/** The external check in one word: the worst DNS record observation, or unknown when nothing was observed. */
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

/** How urgent a route is: failures first, then anything unverified, pending or expiring, healthy last. */
export function attentionRank(route: Route, now: number): number {
  const ownership = ownershipOf(route).state;
  const certificate = certificateOf(route, now).kind;
  const dns = dnsSummaryOf(route);
  if (ownership === "failed" || certificate === "failed" || certificate === "expired" || dns === "failed") return 0;
  const phase = PHASE_RANK[route.status.phase] ?? 4;
  if (phase <= 1) return 1;
  if (ownership === "pending" || certificate === "expiring" || dns === "pending" || phase <= 3) return 2;
  if (ownership === "unknown" || certificate === "unknown" || dns === "unknown") return 3;
  return 4;
}

/** Routes that need a look first; hosts break ties. */
export function sortRoutes(routes: readonly Route[], now: number): Route[] {
  return [...routes].sort(
    (a, b) => attentionRank(a, now) - attentionRank(b, now) || a.spec.host.localeCompare(b.spec.host),
  );
}

/** The route the detail panel shows: the one named in the URL, else the first that needs attention. */
export function selectRoute(sorted: readonly Route[], wanted: string | undefined): Route | undefined {
  return sorted.find((r) => r.metadata.uid === wanted) ?? sorted[0];
}
