// Data loading and pure helpers for SC-04 (servers and clusters). Keeping the
// ordering, exclusion and next-step logic out of the components makes it
// testable without rendering.
import type { ApiClient } from "../../api/client";
import { ApiError } from "../../api/errors";
import { collectPages, type Collected } from "../../api/paging";
import type { Capability, Cluster, Condition, Schemas, Server } from "../../api/types";
import { cli } from "../../lib/cli";
import { ATTENTION_PHASES } from "../../lib/phase";

export type Capabilities = Readonly<Record<string, Capability>>;

// ---------------------------------------------------------------------------
// Loading

/** Independent requests let an operator use and retry either list while the other is unavailable. */
export function loadServers(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Collected<Server>> {
  return collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
  );
}

export function loadClusters(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Collected<Cluster>> {
  return collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/clusters", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
  );
}

/** Only requested when the operator opens the registration panel. Requires a human MFA session. */
export function loadEnrollments(client: ApiClient, orgId: string, signal: AbortSignal) {
  return collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/enrollments", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
  );
}

/** A pending request past its deadline is still shown with its reported phase. */
export function enrollmentOrder(items: readonly Schemas["EnrollmentStatus"][], now: number) {
  return items.map((request) => {
    const expires = Date.parse(request.expiresAt);
    const overdue = request.phase === "Pending" && expires <= now;
    const active = request.phase === "Pending" && !overdue;
    const rank = active ? (request.identityQuarantine ? 0 : 1) : 2;
    return { request, expires, overdue, rank };
  }).sort((a, b) => a.rank - b.rank || (a.rank === 2 ? b.expires - a.expires : a.expires - b.expires));
}

/** getServer. A server's cluster is not looked up: the design keeps Kubernetes nodes apart from inventory servers. */
export async function loadServer(client: ApiClient, orgId: string, serverId: string, signal: AbortSignal): Promise<Server> {
  const route = "/api/v1/organizations/{orgId}/servers/{serverId}";
  const path = { orgId, serverId };
  try {
    return await client.get(route, { path, query: { includeMetricsHistory: true }, signal });
  } catch (error) {
    // A rolling upgrade can leave an older strict API behind a new console.
    // Retry an unsupported query once. Never retry denial, throttling or loss.
    if (signal.aborted || !(error instanceof ApiError) || (error.status !== 400 && error.status !== 422)) throw error;
    return client.get(route, { path, signal });
  }
}

/** getCluster. */
export function loadCluster(client: ApiClient, orgId: string, clusterId: string, signal: AbortSignal): Promise<Cluster> {
  return client.get("/api/v1/organizations/{orgId}/clusters/{clusterId}", { path: { orgId, clusterId }, signal });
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

export type InventorySort = "phase" | "name" | "oldest" | "cpuMillicores" | "memoryBytes" | "diskBytes";
export interface InventoryFilters {
  search: string;
  phase: string;
  role: string;
  sort: InventorySort;
}
export const initialInventoryFilters: InventoryFilters = { search: "", phase: "", role: "", sort: "phase" };

/** Index each response once. Search terms may match different fields on the same item. */
export function inventoryIndex<T extends Server | Cluster>(items: readonly T[]) {
  return items.map((resource) => {
    const { metadata, status } = resource;
    const condition = latestCondition(status.conditions);
    const observed = resource.kind === "Server" ? resource.status.lastSeenAt : condition?.lastTransitionTime;
    const text = [
      metadata.name, metadata.uid, status.phase,
      ...Object.keys(status.capabilities ?? {}),
      ...status.conditions.flatMap((c) => [c.type, c.reason]),
      ...(resource.kind === "Server"
        ? [...resource.spec.roles, resource.spec.network.provider, resource.spec.network.privateAddress,
          resource.status.architecture, serverRuntime(resource)]
        : [clusterRuntime(resource), ...(resource.status.nodes ?? [])]),
    ].join(" ").toLowerCase();
    return { resource, text, observed: Date.parse(observed ?? ""), condition };
  });
}

export function filterInventory<T extends Server | Cluster>(
  indexed: ReturnType<typeof inventoryIndex<T>>, { search, phase, role, sort }: InventoryFilters,
) {
  const terms = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const rows = indexed.filter(({ resource, text }) => {
    if (role && (resource.kind !== "Server" || !resource.spec.roles.some((r) => r === role))) return false;
    const { status } = resource;
    if (phase === "attention") {
      if (!ATTENTION_PHASES.has(status.phase) && !(resource.kind === "Server" && resource.status.dataReachable === false)
        && !status.conditions.some((c) => c.type === "Schedulable" && c.status === "False")) return false;
      if (status.phase === "Decommissioned") return false;
    } else if (phase === "missing") {
      if (resource.kind !== "Server" || status.phase === "Decommissioned") return false;
      const metrics = resource.status.metrics;
      if (metrics?.cpuMillicores !== undefined && metrics.memoryBytes !== undefined && metrics.diskBytes !== undefined) return false;
    } else if (phase && phase !== status.phase) return false;
    return terms.every((term) => text.includes(term));
  });
  const rank = ({ resource, observed }: (typeof rows)[number]) => {
    if (sort === "phase") return PHASE_RANK[resource.status.phase] ?? 8;
    if (sort === "name") return 0;
    if (sort === "oldest") return Number.isFinite(observed) ? observed : Infinity;
    const metric = resource.kind === "Server" ? resource.status.metrics?.[sort] : undefined;
    return metric === undefined ? Infinity : -metric;
  };
  return rows.sort((a, b) =>
    Number(a.resource.status.phase === "Decommissioned") - Number(b.resource.status.phase === "Decommissioned") ||
    rank(a) - rank(b) || a.resource.metadata.name.localeCompare(b.resource.metadata.name),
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
 * The runtime of a server. Servers are Docker hosts (the only server runtime
 * in v0.2; clusters are the Kubernetes side), so this is a constant for a
 * workload server. Edge and builder servers run no app runtime. Nothing is
 * read from capabilities: the contract has no `runtime.*` capability key.
 */
export function serverRuntime(server: Server): "docker" | undefined {
  return server.spec.roles.includes("workload") ? "docker" : undefined;
}

/** The runtime label of a cluster, e.g. `kubernetes · k3s`. Machine values, not translated. */
export function clusterRuntime(cluster: Cluster): string {
  return cluster.spec.runtime === cluster.spec.distribution
    ? cluster.spec.runtime
    : `${cluster.spec.runtime} · ${cluster.spec.distribution}`;
}

export function sortedCapabilities(capabilities: Capabilities | undefined): Array<[string, Capability]> {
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
// Next steps for CLI users

export interface NextCommand {
  /** Message key suffix: what the command is for. */
  purpose: "inspect" | "doctor" | "enrollment" | "verify";
  command: string;
}

/**
 * CLI commands for a server that needs attention. The IDs come from the
 * response (UUIDs), never from the URL, so the command text is always ours.
 */
export function serverNextSteps(server: Server): NextCommand[] {
  if (!ATTENTION_PHASES.has(server.status.phase) || server.status.phase === "Diverged") return [];
  const org = server.metadata.org;
  const steps: NextCommand[] = [{ purpose: "inspect", command: cli.serverShow(server.metadata.uid, org) }];
  // A server back after its certificate expired waits for operator approval
  // as an enrollment (05-ux §5.2); a new registration comes only after that.
  if (server.status.phase === "Lost") steps.push({ purpose: "enrollment", command: cli.enrollmentList({ org }) });
  else steps.push({ purpose: "doctor", command: cli.doctor() });
  return steps;
}

export function clusterNextSteps(cluster: Cluster): NextCommand[] {
  if (!ATTENTION_PHASES.has(cluster.status.phase)) return [];
  return [{ purpose: "verify", command: cli.clusterVerify(cluster.metadata.uid, cluster.metadata.org) }];
}

// ---------------------------------------------------------------------------
// Presentation helpers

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
