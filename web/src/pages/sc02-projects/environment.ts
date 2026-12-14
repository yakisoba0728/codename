// Data loading and pure helpers for the SC-02 environment screen.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Application, Environment, Project, Release } from "../../api/types";

/** One app's most recent release, or why there is none to show. */
export type ReleaseInfo = { status: "found"; release: Release } | { status: "none" } | { status: "unavailable" };

export interface EnvironmentView {
  project: Project;
  environment: Environment;
  apps: Collected<Application>;
  /** Keyed by Application metadata.uid. */
  releases: ReadonlyMap<string, ReleaseInfo>;
}

export interface EnvironmentPath {
  org: string;
  project: string;
  env: string;
}

/**
 * getProject, getEnv and listApp decide the screen; a failure there is the
 * screen's error. The current release of each app is a detail: listRelease
 * failing for one app shows "unavailable" for that row only.
 */
export async function loadEnvironment(
  client: ApiClient,
  path: EnvironmentPath,
  signal: AbortSignal,
): Promise<EnvironmentView> {
  const orgId = path.org;
  const projectId = path.project;
  const environmentId = path.env;
  const [project, environment, apps] = await Promise.all([
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path: { orgId, projectId }, signal }),
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}", {
      path: { orgId, projectId, environmentId },
      signal,
    }),
    collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", {
        path: { orgId, projectId, environmentId },
        query: { pageSize: 100, pageToken },
        signal,
      }),
    ),
  ]);
  const found = await Promise.all(
    apps.items.map(async (app): Promise<[string, ReleaseInfo]> => {
      const appId = app.metadata.uid;
      try {
        const page = await client.get(
          "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases",
          { path: { orgId, projectId, environmentId, appId }, query: { pageSize: 100 }, signal },
        );
        const release = latestRelease(page.items);
        return [appId, release ? { status: "found", release } : { status: "none" }];
      } catch (error) {
        if (signal.aborted) throw error;
        return [appId, { status: "unavailable" }];
      }
    }),
  );
  return { project, environment, apps, releases: new Map(found) };
}

/** The newest release by creation time; the API does not promise an order. */
export function latestRelease(releases: readonly Release[]): Release | undefined {
  let best: Release | undefined;
  let bestTime = -Infinity;
  for (const release of releases) {
    const time = Date.parse(release.metadata.createdAt);
    if (!Number.isNaN(time) && time > bestTime) {
      best = release;
      bestTime = time;
    }
  }
  return best ?? releases[0];
}

export interface ServiceLine {
  name: string;
  type: "web" | "worker";
  /** Sum of replicas over the placements of this service. */
  desired: number;
  /** ServiceObservation.readyReplicas; undefined when nothing was observed yet. */
  ready: number | undefined;
}

/** The services of an app, with desired and observed replicas, in declaration order. */
export function serviceLines(app: Application): ServiceLine[] {
  const observed = new Map((app.status.services ?? []).map((s) => [s.name, s.readyReplicas]));
  return Object.entries(app.spec.services).map(([name, service]) => ({
    name,
    type: service.type,
    desired: app.spec.placements.filter((p) => p.service === name).reduce((sum, p) => sum + p.replicas, 0),
    ready: observed.get(name),
  }));
}

export interface AppCounts {
  total: number;
  ready: number;
  attention: number;
}

const ATTENTION = new Set(["Unknown", "Degraded", "Diverged", "Mixed"]);

export function countApps(apps: readonly Application[]): AppCounts {
  return {
    total: apps.length,
    ready: apps.filter((a) => a.status.phase === "Ready").length,
    attention: apps.filter((a) => ATTENTION.has(a.status.phase)).length,
  };
}
