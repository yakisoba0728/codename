// Data loading and pure summarizing for SC-01. Keeping the arithmetic out of
// the component makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { isAbortError } from "../../api/errors";
import { mapLimit } from "../../api/paging";
import type { Cluster, Condition, Operation, Organization, Server } from "../../api/types";
import { ATTENTION_PHASES } from "../../lib/phase";
import type { RouteRef } from "../../router/routes";
import { ATTENTION_PHASES as ATTENTION_OPERATION_PHASES, PHASE_GROUPS } from "../sc05-operations/operations";
import { scopedList, type ScopedList } from "./scopedList";

export interface OrgInventory {
  org: Organization;
  servers: ScopedList<Server>;
  clusters: ScopedList<Cluster>;
}

export const SERVER_PAGE_SIZE = 100;

export function loadOverviewServers(client: ApiClient, orgId: string, signal: AbortSignal, maxPages?: number) {
  return scopedList<Server>(
    (pageToken) => client.get("/api/v1/organizations/{orgId}/servers", {
      path: { orgId },
      query: { pageSize: SERVER_PAGE_SIZE, pageToken },
      signal,
    }),
    (s) => s.kind === "Server" && s.metadata.org === orgId,
    signal,
    maxPages,
  );
}

/** listServer and listCluster for every organization, all pages up to collectPages' cap. */
export function loadInventory(
  client: ApiClient,
  orgs: readonly Organization[],
  signal: AbortSignal,
): Promise<OrgInventory[]> {
  // Two independent lists per organization, at most six concurrent reads.
  return mapLimit(
    orgs,
    3,
    async (org) => {
      const orgId = org.metadata.uid;
      const [servers, clusters] = await Promise.all([
        loadOverviewServers(client, orgId, signal),
        scopedList<Cluster>(
          (pageToken) => client.get("/api/v1/organizations/{orgId}/clusters", {
            path: { orgId },
            query: { pageSize: 100, pageToken },
            signal,
          }),
          (c) => c.kind === "Cluster" && c.metadata.org === orgId,
          signal,
        ),
      ]);
      return { org, servers, clusters };
    },
    signal,
  );
}

export interface AttentionItem {
  kind: "server" | "cluster";
  uid: string;
  name: string;
  phase: string;
  condition: Condition | undefined;
  lastSeenAt: string | undefined;
}

export interface InventorySummary {
  servers: { total: number; ready: number; attention: number; workloadReady: number };
  clusters: { total: number; ready: number; attention: number };
  /** Latest Server.status.lastSeenAt across the organization. */
  lastSeenAt: string | undefined;
  /** Servers and clusters in an attention phase, worst first. */
  attention: AttentionItem[];
  /** False when a list hit the page cap or a request failed. */
  complete: boolean;
}

const SEVERITY: Readonly<Record<string, number>> = { Lost: 0, Degraded: 1, Diverged: 2, Unknown: 3 };

/** Show the most severe inventory issues first, then incomplete inventories, preserving ties. */
export function inventorySections(items: readonly OrgInventory[]) {
  return items.map((inventory) => {
    const summary = summarize(inventory);
    const first = summary.attention[0];
    const priority = first ? SEVERITY[first.phase] ?? 4 : summary.complete ? 6 : 5;
    return { inventory, summary, priority };
  }).sort((a, b) => a.priority - b.priority);
}

export function filterAttention(items: readonly AttentionItem[], query: string): readonly AttentionItem[] {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!terms.length) return items;
  return items.filter(({ name, uid, phase, condition }) => {
    const text = [name, uid, phase, condition?.type, condition?.reason, condition?.message].join(" ").toLowerCase();
    return terms.every((term) => text.includes(term));
  });
}

function latest<T>(items: readonly T[], at: (item: T) => string | undefined): T | undefined {
  let best: T | undefined;
  let bestTime = -Infinity;
  for (const item of items) {
    const value = at(item);
    const time = value === undefined ? Number.NaN : Date.parse(value);
    if (!Number.isNaN(time) && time > bestTime) {
      best = item;
      bestTime = time;
    }
  }
  return best;
}

export function summarize(inventory: OrgInventory): InventorySummary {
  // Decommissioned resources are history, not inventory.
  const servers = inventory.servers.items.filter((s) => s.status.phase !== "Decommissioned");
  const clusters = inventory.clusters.items.filter((c) => c.status.phase !== "Decommissioned");

  const attention: AttentionItem[] = [
    ...servers
      .filter((s) => ATTENTION_PHASES.has(s.status.phase))
      .map((s): AttentionItem => ({
        kind: "server",
        uid: s.metadata.uid,
        name: s.metadata.name,
        phase: s.status.phase,
        condition: latest(s.status.conditions, (c) => c.lastTransitionTime),
        lastSeenAt: s.status.lastSeenAt,
      })),
    ...clusters
      .filter((c) => ATTENTION_PHASES.has(c.status.phase))
      .map((c): AttentionItem => ({
        kind: "cluster",
        uid: c.metadata.uid,
        name: c.metadata.name,
        phase: c.status.phase,
        condition: latest(c.status.conditions, (x) => x.lastTransitionTime),
        lastSeenAt: undefined,
      })),
  ].sort((a, b) => (SEVERITY[a.phase] ?? 9) - (SEVERITY[b.phase] ?? 9) || a.name.localeCompare(b.name));

  return {
    servers: {
      total: servers.length,
      ready: servers.filter((s) => s.status.phase === "Ready").length,
      attention: servers.filter((s) => ATTENTION_PHASES.has(s.status.phase)).length,
      // A count of candidates, not a placement decision: placement itself is
      // explained per app by explainPlacement (SC-03).
      workloadReady: servers.filter((s) => s.status.phase === "Ready" && s.spec.roles.includes("workload")).length,
    },
    clusters: {
      total: clusters.length,
      ready: clusters.filter((c) => c.status.phase === "Ready").length,
      attention: clusters.filter((c) => ATTENTION_PHASES.has(c.status.phase)).length,
    },
    lastSeenAt: latest(servers, (s) => s.status.lastSeenAt)?.status.lastSeenAt,
    attention,
    complete: inventory.servers.complete && inventory.clusters.complete,
  };
}

// ---------------------------------------------------------------------------
// Recent and failing operations

export const RECENT_OPERATIONS = 5;
const RECENT_PAGE_SIZE = 20;
const FAILING_PAGE_SIZE = 100;

export interface OperationActivity {
  /** Newest within the single page read. The API does not guarantee order. */
  recent: Operation[];
  recentSample: boolean;
  recentRead: number;
  recentFailure?: { error: unknown };
  /** Operations in the attention group (Failed, PartiallyApplied, Held). */
  failing: number;
  /** True when more exist than one page returned; `failing` is then a lower bound. */
  failingMore: boolean;
  failingFailure?: { error: unknown };
  /** One example per phase so frequent failures cannot crowd out a hold. */
  focus: { op: Operation; count: number }[];
}

/** The newest `n` operations by creation time. The list order is not part of the contract. */
export function recentOperations(items: readonly Operation[], n: number): Operation[] {
  const time = (op: Operation) => {
    const value = Date.parse(op.metadata.createdAt);
    return Number.isNaN(value) ? -Infinity : value;
  };
  return [...items].sort((a, b) => time(b) - time(a)).slice(0, n);
}

/** Operations in the attention group; a server that ignored the phase filter cannot inflate the count. */
export function failingCount(items: readonly Operation[]): number {
  return items.filter((op) => ATTENTION_OPERATION_PHASES.has(op.status.phase)).length;
}

function attentionExamples(items: readonly Operation[]): OperationActivity["focus"] {
  return ["Held", "PartiallyApplied", "Failed"].flatMap((phase) => {
    const matching = items.filter((op) => op.status.phase === phase);
    const [op] = recentOperations(matching, 1);
    return op ? [{ op, count: matching.length }] : [];
  });
}

/** Only link subjects for which the operation supplies the entire parent path. */
export function operationTarget(op: Operation, org: string): RouteRef | undefined {
  const { project, environment: env } = op.metadata;
  const { kind, uid } = op.spec.subjectRef;
  if (!org || op.metadata.org !== org || !uid) return undefined;
  if (kind === "Server") return { name: "server", params: { org, server: uid } };
  if (kind === "Cluster") return { name: "cluster", params: { org, cluster: uid } };
  if (!project) return undefined;
  if (kind === "Environment" && (!env || env === uid)) {
    return { name: "environment", params: { org, project, env: uid } };
  }
  if (kind === "Application" && env) return { name: "app", params: { org, project, env, app: uid } };
  return undefined;
}

function scopedOperations(items: readonly Operation[], orgId: string): Operation[] {
  const seen = new Set<string>();
  return items.filter(({ kind, metadata }) => {
    if (kind !== "Operation" || metadata.org !== orgId || !metadata.uid || seen.has(metadata.uid)) return false;
    seen.add(metadata.uid);
    return true;
  });
}

/** One request for the recent operations and one for the attention-group count of an organization. */
export async function loadActivity(client: ApiClient, orgId: string, signal: AbortSignal): Promise<OperationActivity> {
  const [recent, failing] = await Promise.allSettled([
    client.get("/api/v1/operations", { query: { organizationRef: orgId, pageSize: RECENT_PAGE_SIZE }, signal }),
    client.get("/api/v1/operations", {
      query: { organizationRef: orgId, phase: [...(PHASE_GROUPS.attention ?? [])], pageSize: FAILING_PAGE_SIZE },
      signal,
    }),
  ]);
  signal.throwIfAborted();
  for (const result of [recent, failing]) {
    if (result.status === "rejected" && isAbortError(result.reason)) throw result.reason;
  }
  if (recent.status === "rejected" && failing.status === "rejected") throw recent.reason;
  const recentPage = recent.status === "fulfilled" ? recent.value : undefined;
  const failingPage = failing.status === "fulfilled" ? failing.value : undefined;
  const sampled = scopedOperations(recentPage?.items ?? [], orgId);
  const scoped = scopedOperations(failingPage?.items ?? [], orgId);
  const alerts = scoped.filter((op) => ATTENTION_OPERATION_PHASES.has(op.status.phase));
  return {
    recent: recentOperations(sampled, RECENT_OPERATIONS),
    recentRead: sampled.length,
    recentSample: !!recentPage && (!!recentPage.nextPageToken || sampled.length !== recentPage.items.length),
    ...(recent.status === "rejected" ? { recentFailure: { error: recent.reason } } : {}),
    failing: alerts.length,
    failingMore: !!failingPage && (!!failingPage.nextPageToken || failingPage.items.length !== scoped.length),
    ...(failing.status === "rejected" ? { failingFailure: { error: failing.reason } } : {}),
    focus: attentionExamples(alerts),
  };
}

/** Bound the request pairs across independently mounted and retried organization sections. */
export function createActivityReader(client: ApiClient) {
  let active = 0;
  const waiting: (() => void)[] = [];
  return async (orgId: string, signal: AbortSignal) => {
    signal.throwIfAborted();
    if (active < 3) active++;
    else await new Promise<void>((resume) => waiting.push(resume));
    try {
      signal.throwIfAborted();
      return await loadActivity(client, orgId, signal);
    } finally {
      const next = waiting.shift();
      if (next) next();
      else active--;
    }
  };
}

export type ActivityReader = ReturnType<typeof createActivityReader>;
