// Names of the objects a screen refers to by UID: the breadcrumb trail and the
// subject and scope of a change plan. A name is read once per ID and kept for
// the session (names rarely change, and every link carries the UID, so a stale
// name never points anywhere wrong). A failed read is not kept, so the next
// screen that needs the name tries again; until then the caller shows the UID.
import { useEffect, useState } from "react";
import type { ApiClient } from "@/api/client";
import { useAppContext } from "./AppContext";

/**
 * Names already read, per API client (one client per session, so signing in
 * again starts empty). A name is read once per ID; a failed read is not
 * kept, so the next screen that needs it tries again.
 */
const NAMES = new WeakMap<ApiClient, Map<string, Promise<string | undefined>>>();
const RESOLVED = new WeakMap<ApiClient, Map<string, string>>();

function readName(client: ApiClient, key: string, load: () => Promise<{ metadata: { name: string } }>): Promise<string | undefined> {
  let pending = NAMES.get(client);
  if (!pending) NAMES.set(client, (pending = new Map()));
  let resolved = RESOLVED.get(client);
  if (!resolved) RESOLVED.set(client, (resolved = new Map()));
  const known = pending.get(key);
  if (known) return known;
  const done = resolved;
  const all = pending;
  const promise = load().then(
    (object) => {
      done.set(key, object.metadata.name);
      return object.metadata.name;
    },
    () => {
      all.delete(key);
      return undefined;
    },
  );
  all.set(key, promise);
  return promise;
}

/** The object's name once known; undefined while loading or when it cannot be read (the trail then shows the ID). */
export function useName(key: string | undefined, load: (client: ApiClient) => Promise<{ metadata: { name: string } }>): string | undefined {
  const { client } = useAppContext();
  const cached = key === undefined ? undefined : RESOLVED.get(client)?.get(key);
  const [loaded, setLoaded] = useState<{ key: string; name: string | undefined } | undefined>(undefined);
  useEffect(() => {
    if (key === undefined || cached !== undefined) return;
    let live = true;
    readName(client, key, () => load(client)).then((name) => {
      if (live) setLoaded({ key, name });
    });
    return () => {
      live = false;
    };
    // `load` is built from the same IDs as `key`, so `key` stands for it here.
  }, [client, key, cached]);
  return cached ?? (loaded !== undefined && loaded.key === key ? loaded.name : undefined);
}


export function useProjectName(org: string | undefined, project: string | undefined): string | undefined {
  return useName(org && project ? `project:${project}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path: { orgId: org ?? "", projectId: project ?? "" } }),
  );
}

export function useEnvName(org: string | undefined, project: string | undefined, env: string | undefined): string | undefined {
  return useName(org && project && env ? `env:${env}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}", {
      path: { orgId: org ?? "", projectId: project ?? "", environmentId: env ?? "" },
    }),
  );
}

export function useAppName(
  org: string | undefined,
  project: string | undefined,
  env: string | undefined,
  app: string | undefined,
): string | undefined {
  return useName(org && project && env && app ? `app:${app}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
      path: { orgId: org ?? "", projectId: project ?? "", environmentId: env ?? "", appId: app ?? "" },
    }),
  );
}

export function useServerName(org: string | undefined, server: string | undefined): string | undefined {
  return useName(org && server ? `server:${server}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/servers/{serverId}", { path: { orgId: org ?? "", serverId: server ?? "" } }),
  );
}

export function useClusterName(org: string | undefined, cluster: string | undefined): string | undefined {
  return useName(org && cluster ? `cluster:${cluster}` : undefined, (client) =>
    client.get("/api/v1/organizations/{orgId}/clusters/{clusterId}", { path: { orgId: org ?? "", clusterId: cluster ?? "" } }),
  );
}
