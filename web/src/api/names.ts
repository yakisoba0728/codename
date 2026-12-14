// UID → name lookups for screens that show a server, placement group or
// target by the UID the API gives them (AssignmentSpec.serverRef, a pod's
// nodeRef, a release endpoint's targetRef, Placement.groupRef). The contract
// references these objects by UID only, but their names are readable in the
// same scope, so a screen reads each list once per page (never one request
// per UID) and shows the name next to the UID (components/NamedRef).
//
// Names are a convenience: a list that cannot be read gives an empty map and
// the screen shows the UID, as it did before. An abort still propagates.
import type { ApiClient } from "./client";
import { isAbortError } from "./errors";
import { collectPages } from "./paging";
import type { Target } from "./types";

export type Names = ReadonlyMap<string, string>;

/** Up to this many pages of 100 are read; objects beyond them keep their UID. */
const MAX_PAGES = 3;
const PAGE_SIZE = 100;

async function lenient<T>(load: Promise<T>, empty: T, signal: AbortSignal): Promise<T> {
  try {
    return await load;
  } catch (error) {
    if (signal.aborted || isAbortError(error)) throw error;
    return empty;
  }
}

function byUid<T extends { metadata: { uid: string; name: string } }>(items: readonly T[]): Map<string, string> {
  return new Map(items.map((item) => [item.metadata.uid, item.metadata.name]));
}

/** listServer: server UID → name. */
export function loadServerNames(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Names> {
  return lenient(
    collectPages(
      (pageToken) =>
        client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId }, query: { pageSize: PAGE_SIZE, pageToken }, signal }),
      MAX_PAGES,
    ).then((all) => byUid(all.items)),
    new Map(),
    signal,
  );
}

/** listPlacementGroup: group UID → name. */
export function loadGroupNames(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Names> {
  return lenient(
    collectPages(
      (pageToken) =>
        client.get("/api/v1/organizations/{orgId}/placement-groups", {
          path: { orgId },
          query: { pageSize: PAGE_SIZE, pageToken },
          signal,
        }),
      MAX_PAGES,
    ).then((all) => byUid(all.items)),
    new Map(),
    signal,
  );
}

/** listTarget: target UID → target. A server target has the server's name, a cluster target the cluster's. */
export function loadTargets(client: ApiClient, orgId: string, signal: AbortSignal): Promise<ReadonlyMap<string, Target>> {
  return lenient(
    collectPages(
      (pageToken) =>
        client.get("/api/v1/organizations/{orgId}/targets", { path: { orgId }, query: { pageSize: PAGE_SIZE, pageToken }, signal }),
      MAX_PAGES,
    ).then((all) => new Map(all.items.map((target) => [target.metadata.uid, target]))),
    new Map(),
    signal,
  );
}
