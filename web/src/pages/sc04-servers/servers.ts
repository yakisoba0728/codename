// Data loading and pure helpers for SC-04 (servers and clusters). Keeping the
// ordering, exclusion and next-step logic out of the components makes it
// testable without rendering.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Cluster, Condition, Schemas, Server, UntrustedBlock } from "../../api/types";
import { ATTENTION_PHASES } from "../../lib/phase";

export type Capabilities = Readonly<Record<string, Schemas["Capability"]>>;

// ---------------------------------------------------------------------------
// Loading

export interface Inventory {
  servers: Collected<Server>;
  clusters: Collected<Cluster>;
}

/** listServer and listCluster for one organization, all pages up to collectPages' cap. */
export async function loadInventory(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Inventory> {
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
  return { servers, clusters };
}

export interface ServerDetail {
  server: Server;
  /** The cluster whose node list contains this server, when the cluster list could be read. */
  cluster: Cluster | undefined;
}

/**
 * getServer, plus a best-effort listCluster to find the cluster this server
 * belongs to. The link is a convenience: if the cluster list fails, the
 * server is still shown (an abort still ends the whole load).
 */
export async function loadServer(
  client: ApiClient,
  orgId: string,
  serverId: string,
  signal: AbortSignal,
): Promise<ServerDetail> {
  const [server, clusters] = await Promise.all([
    client.get("/api/v1/organizations/{orgId}/servers/{serverId}", { path: { orgId, serverId }, signal }),
    collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/clusters", {
        path: { orgId },
        query: { pageSize: 100, pageToken },
        signal,
      }),
    ).catch((error: unknown) => {
      if (signal.aborted) throw error;
      return undefined;
    }),
  ]);
  return { server, cluster: clusters ? clusterOfServer(clusters.items, server.metadata.uid) : undefined };
}

export interface ClusterDetail {
  cluster: Cluster;
  /** Servers of the organization by UID, to link cluster nodes that are also in the server inventory. */
  servers: ReadonlyMap<string, Server>;
}

/** getCluster, plus a best-effort listServer so member nodes can link to their server. */
export async function loadCluster(
  client: ApiClient,
  orgId: string,
  clusterId: string,
  signal: AbortSignal,
): Promise<ClusterDetail> {
  const [cluster, servers] = await Promise.all([
    client.get("/api/v1/organizations/{orgId}/clusters/{clusterId}", { path: { orgId, clusterId }, signal }),
    collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/servers", {
        path: { orgId },
        query: { pageSize: 100, pageToken },
        signal,
      }),
    ).catch((error: unknown) => {
      if (signal.aborted) throw error;
      return undefined;
    }),
  ]);
  return { cluster, servers: new Map((servers?.items ?? []).map((s) => [s.metadata.uid, s])) };
}

// ---------------------------------------------------------------------------
// Ordering and derived facts

const PHASE_RANK: Readonly<Record<string, number>> = {
  Lost: 0,
  Degraded: 1,
  Diverged: 2,
  Unknown: 3,
  Pending: 4,
  Progressing: 5,
  Reconciled: 6,
  Ready: 7,
  Decommissioned: 9,
};

/** Resources that need a look first; Decommissioned history last; names break ties. */
export function sortByPhase<T extends { metadata: { name: string }; status: { phase: string } }>(items: readonly T[]): T[] {
  return [...items].sort(
    (a, b) =>
      (PHASE_RANK[a.status.phase] ?? 8) - (PHASE_RANK[b.status.phase] ?? 8) ||
      a.metadata.name.localeCompare(b.metadata.name),
  );
}

/** The most recently changed condition, as SC-01 shows it. */
export function latestCondition(conditions: readonly Condition[]): Condition | undefined {
  let best: Condition | undefined;
  let bestTime = -Infinity;
  for (const condition of conditions) {
    const time = Date.parse(condition.lastTransitionTime);
    if (!Number.isNaN(time) && time > bestTime) {
      best = condition;
      bestTime = time;
    }
  }
  return best;
}

/**
 * Runtimes a server can run, read from its `runtime.*` capabilities. A
 * workload server without a capability report is a Docker server (the only
 * server runtime in v0.2); edge and builder servers run no app runtime.
 */
export function serverRuntimes(server: Server): string[] {
  const reported = Object.entries(server.status.capabilities ?? {})
    .filter(([key, capability]) => key.startsWith("runtime.") && capability.supported)
    .map(([key]) => key.slice("runtime.".length))
    .sort();
  if (reported.length > 0) return reported;
  return server.spec.roles.includes("workload") ? ["docker"] : [];
}

/** The runtime label of a cluster, e.g. `kubernetes · k3s`. Machine values, not translated. */
export function clusterRuntime(cluster: Cluster): string {
  return cluster.spec.runtime === cluster.spec.distribution
    ? cluster.spec.runtime
    : `${cluster.spec.runtime} · ${cluster.spec.distribution}`;
}

/** The cluster whose node list contains `serverUid` (D-044: a host that is a cluster member is one capacity). */
export function clusterOfServer(clusters: readonly Cluster[], serverUid: string): Cluster | undefined {
  return clusters.find((cluster) => (cluster.status.nodes ?? []).includes(serverUid));
}

export function sortedCapabilities(capabilities: Capabilities | undefined): Array<[string, Schemas["Capability"]]> {
  return Object.entries(capabilities ?? {}).sort(([a], [b]) => a.localeCompare(b));
}

// ---------------------------------------------------------------------------
// Why a resource is left out of placement

export type ExclusionReason =
  | { kind: "capability"; key: string; reason: string | undefined }
  | { kind: "condition"; condition: Condition }
  | { kind: "data-path" };

/**
 * Reasons the API gives for keeping a server or cluster out of placement
 * (05 §5.2): a `Schedulable=False` condition, a capability reported as
 * unsupported, and (servers) a data path that is not reachable. The reasons
 * come from the API as-is; nothing is inferred beyond that.
 */
export function exclusionReasons(status: {
  conditions: readonly Condition[];
  capabilities?: Capabilities | undefined;
  dataReachable?: boolean | undefined;
}): ExclusionReason[] {
  const reasons: ExclusionReason[] = [];
  for (const condition of status.conditions) {
    if (condition.type === "Schedulable" && condition.status === "False") reasons.push({ kind: "condition", condition });
  }
  for (const [key, capability] of sortedCapabilities(status.capabilities)) {
    if (!capability.supported) reasons.push({ kind: "capability", key, reason: capability.reason });
  }
  if (status.dataReachable === false) reasons.push({ kind: "data-path" });
  return reasons;
}

/** Cluster conditions that read as a refusal to place work, e.g. a policy that is not enforced. */
export function clusterExclusionReasons(cluster: Cluster): ExclusionReason[] {
  const reasons = exclusionReasons(cluster.status);
  if (cluster.status.phase === "Ready") return reasons;
  for (const condition of cluster.status.conditions) {
    if (condition.status === "False" && condition.type !== "Schedulable") reasons.push({ kind: "condition", condition });
  }
  return reasons;
}

// ---------------------------------------------------------------------------
// Next steps (CLI commands; the web UI is read-only)

export interface NextCommand {
  /** Message key suffix: what the command is for. */
  purpose: "inspect" | "doctor" | "readd" | "verify";
  command: string;
}

/**
 * CLI commands for a server that needs attention. The IDs come from the
 * response (UUIDs), never from the URL, so the command text is always ours.
 */
export function serverNextSteps(server: Server): NextCommand[] {
  if (!ATTENTION_PHASES.has(server.status.phase) || server.status.phase === "Diverged") return [];
  const show = `codename server show ${server.metadata.uid} --org-id ${server.metadata.org} -o json`;
  const steps: NextCommand[] = [{ purpose: "inspect", command: show }];
  if (server.status.phase === "Lost") steps.push({ purpose: "readd", command: "codename server add" });
  else steps.push({ purpose: "doctor", command: "codename doctor" });
  return steps;
}

export function clusterNextSteps(cluster: Cluster): NextCommand[] {
  if (!ATTENTION_PHASES.has(cluster.status.phase)) return [];
  return [{ purpose: "verify", command: "codename cluster verify" }];
}

// ---------------------------------------------------------------------------
// Presentation helpers

/** Wraps API text as an untrusted block so it renders only as text (SEC-REQ-012). */
export function untrusted(text: string, source: string): UntrustedBlock {
  return { untrusted: true, source, text, truncated: false };
}

const UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"] as const;

/** Binary size with at most one decimal, e.g. `6.2 GiB`. */
export function formatBytes(bytes: number): string {
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < UNITS.length - 1) {
    value /= 1024;
    unit++;
  }
  const rounded = unit === 0 ? String(value) : value.toFixed(value >= 100 ? 0 : 1).replace(/\.0$/, "");
  return `${rounded} ${UNITS[unit]}`;
}

/** CPU as the API reports it: millicores, e.g. `1850m`. */
export function formatMillicores(value: number): string {
  return `${value}m`;
}
