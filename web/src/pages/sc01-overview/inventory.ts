// Data loading and pure summarizing for SC-01. Keeping the arithmetic out of
// the component makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Cluster, Condition, Organization, Server } from "../../api/types";
import { ATTENTION_PHASES } from "../../lib/phase";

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
