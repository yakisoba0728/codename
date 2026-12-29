import type { ApiClient } from "@/api/client";
import { isAbortError } from "@/api/errors";
import { collectPages, type Collected } from "@/api/paging";
import type { Environment, Schemas, Server } from "@/api/types";
import { isRepository, isResourceName, resourceId } from "@/lib/cli";
import type { EnvironmentPath } from "./environment";
import { sortEnvironments } from "./projects";

type Group = Schemas["PlacementGroup"];
type Registry = Schemas["RegistrySummary"];

export interface LaunchOptions {
  groups: Group[];
  registries: Registry[];
  servers: Server[];
  environments: Environment[];
  partial: boolean;
}

async function optional<T>(read: Promise<Collected<T>>, signal: AbortSignal): Promise<Collected<T>> {
  try {
    return await read;
  } catch (error) {
    if (signal.aborted || isAbortError(error)) throw error;
    return { items: [], complete: false };
  }
}

export function registryPath(registry: Registry): string {
  return /^https:\/\/[^/]+$/.test(registry.origin) ? `${registry.origin.slice(8)}/${registry.repository}` : "";
}

/** A duplicate identifier is ambiguous even if only one row looks ready. */
export function uniqueChoices<T>(list: Collected<T>, id: (item: T) => string, valid: (item: T) => boolean): Collected<T> {
  const rows = new Map<string, T | undefined>();
  for (const row of list.items) {
    const uid = id(row);
    const key = resourceId(uid) ? uid.toLowerCase() : "";
    rows.set(key, key && !rows.has(key) && valid(row) ? row : undefined);
  }
  const items = [...rows.values()].filter((row): row is T => row !== undefined);
  return { items, complete: list.complete && items.length === list.items.length };
}

export async function loadGroups(client: ApiClient, orgId: string, signal: AbortSignal) {
  const list = await collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/placement-groups", {
    path: { orgId }, query: { pageSize: 100, pageToken }, signal,
  }), 3);
  return uniqueChoices(list, (row) => row.metadata.uid, (row) =>
    row.kind === "PlacementGroup" && row.metadata.org === orgId && isResourceName(row.metadata.name) &&
    Number.isSafeInteger(row.metadata.generation) && row.metadata.generation > 0);
}

// fleetGroupView reports Unknown for configured groups. Only the plan can
// verify environment access, scheduling and actual runtime capacity.
export function selectableGroup({ spec, status }: Group) {
  const docker = spec.runtime === "docker";
  const refs = spec.targetRefs;
  return (status.phase === "Ready" || status.phase === "Unknown") && (docker || spec.runtime === "kubernetes") &&
    Array.isArray(refs) && refs.length > 0 && new Set(refs.map((ref) => ref.uid)).size === refs.length &&
    refs.every((ref) => resourceId(ref.uid) && ref.kind === (docker ? "Server" : "Cluster")) &&
    (spec.edgeServerRef === undefined || (docker && refs.some((ref) => ref.uid === spec.edgeServerRef)));
}

export function replicaLimit(group: Group) {
  return group.spec.runtime === "docker" ? Math.min(32, group.spec.targetRefs.length) : 100;
}

export async function loadRegistries(client: ApiClient, orgId: string, signal: AbortSignal) {
  const list = await collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/registries", {
    path: { orgId }, query: { pageSize: 100, pageToken }, signal,
  }), 3);
  // RegistrySummary has no org field. Only trust the organization-bound list.
  return uniqueChoices(list, (row) => row.uid, (row) =>
    isResourceName(row.name) && isRepository(registryPath(row)) &&
    (row.generation === undefined || (Number.isSafeInteger(row.generation) && row.generation > 0)));
}

export async function loadLaunchOptions(client: ApiClient, path: EnvironmentPath, signal: AbortSignal): Promise<LaunchOptions> {
  const { org: orgId, project: projectId } = path;
  const [groups, registries, servers, environments] = await Promise.all([
    optional(loadGroups(client, orgId, signal), signal),
    optional(loadRegistries(client, orgId, signal), signal),
    optional(collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/servers", {
      path: { orgId }, query: { pageSize: 100, pageToken }, signal,
    }), 3), signal),
    optional(collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
      path: { orgId, projectId }, query: { pageSize: 100, pageToken }, signal,
    }), 3), signal),
  ]);
  const hosts = uniqueChoices(servers, (row) => row.metadata.uid, (row) =>
    row.kind === "Server" && row.metadata.org === orgId && isResourceName(row.metadata.name));
  const siblings = uniqueChoices(environments, (row) => row.metadata.uid, (row) =>
    row.kind === "Environment" && row.metadata.org === orgId && row.metadata.project === projectId);
  return {
    groups: groups.items.filter(selectableGroup),
    registries: registries.items,
    servers: hosts.items.filter((row) => row.status.phase === "Ready"),
    environments: sortEnvironments(siblings.items.filter((row) => row.metadata.uid !== path.env)),
    partial: !groups.complete || !registries.complete || !hosts.complete || !siblings.complete,
  };
}
