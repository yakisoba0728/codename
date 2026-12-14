// Data loading and pure summarizing for SC-01. Keeping the arithmetic out of
// the component makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Cluster, Condition, Operation, Organization, Server } from "../../api/types";
import { ATTENTION_PHASES } from "../../lib/phase";
import { ATTENTION_PHASES as ATTENTION_OPERATION_PHASES, PHASE_GROUPS } from "../sc05-operations/operations";

export interface OrgInventory {
  org: Organization;
  servers: Collected<Server>;
  clusters: Collected<Cluster>;
}

/** listServer and listCluster for every organization, all pages up to collectPages' cap. */
export function loadInventory(
  client: ApiClient,
  orgs: readonly Organization[],
  signal: AbortSignal,
): Promise<OrgInventory[]> {
  return Promise.all(
    orgs.map(async (org) => {
      const orgId = org.metadata.uid;
      const [servers, clusters] = await Promise.all([
        collectPages((pageToken) =>
          client.get("/api/v1/organizations/{orgId}/servers", {
            path: { orgId },
            query: { pageSize: 100, pageToken },
            signal,
          }),
        ),
        collectPages((pageToken) =>
          client.get("/api/v1/organizations/{orgId}/clusters", {
            path: { orgId },
            query: { pageSize: 100, pageToken },
            signal,
          }),
        ),
      ]);
      return { org, servers, clusters };
    }),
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
  /** False when a list hit the page cap; counts are then lower bounds. */
  complete: boolean;
  /** Items counted, for the partial-count note. */
  counted: number;
}

const SEVERITY: Readonly<Record<string, number>> = { Lost: 0, Degraded: 1, Diverged: 2, Unknown: 3 };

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
    counted: inventory.servers.items.length + inventory.clusters.items.length,
  };
}

// ---------------------------------------------------------------------------
// Recent and failing operations

export const RECENT_OPERATIONS = 5;
const RECENT_PAGE_SIZE = 20;
const FAILING_PAGE_SIZE = 100;

export interface OperationActivity {
  /** The newest operations of the organization, newest first. */
  recent: Operation[];
  /** Operations in the attention group (Failed, PartiallyApplied, Held). */
  failing: number;
  /** True when more exist than one page returned; `failing` is then a lower bound. */
  failingMore: boolean;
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

/** One request for the recent operations and one for the attention-group count of an organization. */
export async function loadActivity(client: ApiClient, orgId: string, signal: AbortSignal): Promise<OperationActivity> {
  const [recent, failing] = await Promise.all([
    client.get("/api/v1/operations", { query: { organizationRef: orgId, pageSize: RECENT_PAGE_SIZE }, signal }),
    client.get("/api/v1/operations", {
      query: { organizationRef: orgId, phase: [...(PHASE_GROUPS.attention ?? [])], pageSize: FAILING_PAGE_SIZE },
      signal,
    }),
  ]);
  return {
    recent: recentOperations(recent.items, RECENT_OPERATIONS),
    failing: failingCount(failing.items),
    failingMore: failing.nextPageToken !== undefined,
  };
}
