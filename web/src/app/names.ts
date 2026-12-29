// Names of the objects a screen refers to by UID: the breadcrumb trail and the
// subject and scope of a change plan. A name is read once per ID and kept for
// the session (names rarely change, and every link carries the UID, so a stale
// name never points anywhere wrong). A failed read is not kept, so the next
// screen that needs the name tries again; until then the caller shows the UID.
import { useEffect, useReducer } from "react";
import type { ApiClient } from "@/api/client";
import type { SessionStatus } from "@/api/types";
import { useAppContext } from "./AppContext";

/**
 * App keeps its API client across sign-ins, but receives a fresh session
 * status on each sign-in. A new session must start with an empty cache.
 */
type Name = string | Promise<string | undefined>;
const NAMES = new WeakMap<SessionStatus, Map<string, Name>>();

function readName(session: SessionStatus, key: string, load: () => Promise<{ metadata: { name: string } }>): Promise<string | undefined> {
  const names = NAMES.get(session) ?? new Map<string, Name>();
  const known = names.get(key);
  if (known !== undefined) return Promise.resolve(known);
  NAMES.set(session, names);
  const promise = load().then(
    (object) => {
      names.set(key, object.metadata.name);
      return object.metadata.name;
    },
    () => {
      names.delete(key);
      return undefined;
    },
  );
  names.set(key, promise);
  return promise;
}

/** The object's name once known; undefined while loading or when it cannot be read (the trail then shows the ID). */
export function useName(key: string | undefined, load: (client: ApiClient) => Promise<{ metadata: { name: string } }>): string | undefined {
  const { client, session } = useAppContext();
  const cached = key === undefined ? undefined : NAMES.get(session)?.get(key);
  const [, refresh] = useReducer((revision: number) => revision + 1, 0);
  useEffect(() => {
    if (key === undefined || typeof cached === "string") return;
    let live = true;
    readName(session, key, () => load(client)).then((name) => {
      if (live && name !== undefined) refresh();
    });
    return () => {
      live = false;
    };
    // `load` is built from the same IDs as `key`, so `key` stands for it here.
  }, [client, session, key]);
  return typeof cached === "string" ? cached : undefined;
}

/** Include all path segments, even when different scopes use the same UID. */
function nameKey(kind: string, ...ids: (string | undefined)[]): string | undefined {
  return ids.every(Boolean) ? JSON.stringify([kind, ...ids]) : undefined;
}

export function useProjectName(org: string | undefined, project: string | undefined): string | undefined {
  return useName(nameKey("project", org, project), (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path: { orgId: org ?? "", projectId: project ?? "" } }),
  );
}

export function useEnvName(org: string | undefined, project: string | undefined, env: string | undefined): string | undefined {
  return useName(nameKey("env", org, project, env), (client) =>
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
  return useName(nameKey("app", org, project, env, app), (client) =>
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
      path: { orgId: org ?? "", projectId: project ?? "", environmentId: env ?? "", appId: app ?? "" },
    }),
  );
}

export function useServerName(org: string | undefined, server: string | undefined): string | undefined {
  return useName(nameKey("server", org, server), (client) =>
    client.get("/api/v1/organizations/{orgId}/servers/{serverId}", { path: { orgId: org ?? "", serverId: server ?? "" } }),
  );
}

export function useClusterName(org: string | undefined, cluster: string | undefined): string | undefined {
  return useName(nameKey("cluster", org, cluster), (client) =>
    client.get("/api/v1/organizations/{orgId}/clusters/{clusterId}", { path: { orgId: org ?? "", clusterId: cluster ?? "" } }),
  );
}
