import type { ApiClient } from "@/api/client";
import { isAbortError } from "@/api/errors";
import { collectPages, type Collected } from "@/api/paging";
import type { Schemas, Server } from "@/api/types";
import { isRepository, isUuid } from "@/lib/cli";

type Group = Schemas["PlacementGroup"];
type Registry = Schemas["RegistrySummary"];

export interface LaunchOptions {
  groups: Group[];
  registries: Registry[];
  servers: Server[];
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
  return registry.origin.startsWith("https://") ? `${registry.origin.slice(8)}/${registry.repository}` : "";
}

export async function loadLaunchOptions(client: ApiClient, orgId: string, signal: AbortSignal): Promise<LaunchOptions> {
  const page = (pageToken: string | undefined) => ({ path: { orgId }, query: { pageSize: 100, pageToken }, signal });
  const [groups, registries, servers] = await Promise.all([
    optional(collectPages((token) => client.get("/api/v1/organizations/{orgId}/placement-groups", page(token)), 3), signal),
    optional(collectPages((token) => client.get("/api/v1/organizations/{orgId}/registries", page(token)), 3), signal),
    optional(collectPages((token) => client.get("/api/v1/organizations/{orgId}/servers", page(token)), 3), signal),
  ]);
  const usable = ({ metadata, status }: Group | Server) =>
    metadata.org === orgId && isUuid(metadata.uid) && status.phase === "Ready";
  return {
    groups: groups.items.filter((g) => g.kind === "PlacementGroup" && usable(g)),
    registries: registries.items.filter((r) => isUuid(r.uid) && isRepository(registryPath(r))),
    servers: servers.items.filter((s) => s.kind === "Server" && usable(s)),
    partial: !groups.complete || !registries.complete || !servers.complete,
  };
}
