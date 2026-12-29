// Data loading and pure helpers for the SC-02 environment screen.
import type { ApiClient } from "../../api/client";
import { ApiError, isAbortError } from "../../api/errors";
import { mapLimit } from "../../api/paging";
import { scopedList, type ScopedList } from "../sc01-overview/scopedList";
import type { Application, Environment, Project, Release } from "../../api/types";

/** One app's most recent release, or why there is none to show. */
export type ReleaseInfo = { status: "found"; release: Release } | { status: "none" } | { status: "unavailable" };

export interface EnvironmentView {
  project: Project;
  environment: Environment;
  apps: ScopedList<Application>;
}

export interface EnvironmentPath {
  org: string;
  project: string;
  env: string;
}

/** Load the app list independently so slow release lookups do not hide services or block navigation. */
export async function loadEnvironment(
  client: ApiClient,
  path: EnvironmentPath,
  signal: AbortSignal,
): Promise<EnvironmentView> {
  const { org: orgId, project: projectId, env: environmentId } = path;
  const [project, environment, apps] = await Promise.all([
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path: { orgId, projectId }, signal }),
    client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}", {
      path: { orgId, projectId, environmentId },
      signal,
    }),
    scopedList<Application>(
      (pageToken) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", {
        path: { orgId, projectId, environmentId },
        query: { pageSize: 100, pageToken },
        signal,
      }),
      (app) => app.kind === "Application" && inEnvironment(app, path),
      signal,
    ),
  ]);
  if (project.kind !== "Project" || project.metadata.org !== orgId || project.metadata.uid !== projectId ||
      environment.kind !== "Environment" || environment.metadata.org !== orgId ||
      environment.metadata.project !== projectId || environment.metadata.uid !== environmentId) {
    throw new ApiError("protocol", 200, "unexpected environment scope");
  }
  if (apps.failure && !apps.items.length) throw apps.failure.error;
  return { project, environment, apps };
}

function inEnvironment({ metadata }: Application | Release, path: EnvironmentPath): boolean {
  return metadata.org === path.org && metadata.project === path.project && metadata.environment === path.env;
}

/** listRelease is newest first. Retain successful results when retrying unavailable rows. */
export async function loadReleases(
  client: ApiClient,
  path: EnvironmentPath,
  apps: readonly Application[],
  signal: AbortSignal,
  retained: ReadonlyMap<string, ReleaseInfo> = new Map(),
): Promise<ReadonlyMap<string, ReleaseInfo>> {
  const { org: orgId, project: projectId, env: environmentId } = path;
  const found = await mapLimit(
    apps,
    6,
    async (app): Promise<[string, ReleaseInfo]> => {
      const appId = app.metadata.uid;
      if (!inEnvironment(app, path)) return [appId, { status: "unavailable" }];
      const previous = retained.get(appId);
      if (previous && previous.status !== "unavailable") return [appId, previous];
      try {
        const page = await client.get(
          "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases",
          { path: { orgId, projectId, environmentId, appId }, query: { pageSize: 1 }, signal },
        );
        const release = page.items[0];
        if (!release) return [appId, { status: page.nextPageToken ? "unavailable" : "none" }];
        if (release.kind !== "Release" || !release.metadata.uid || !inEnvironment(release, path)) {
          return [appId, { status: "unavailable" }];
        }
        return [appId, { status: "found", release }];
      } catch (error) {
        if (signal.aborted || isAbortError(error)) throw error;
        return [appId, { status: "unavailable" }];
      }
    },
    signal,
  );
  return new Map(found);
}

export interface ServiceLine {
  name: string;
  type: "web" | "worker";
  /** Sum of replicas over the placements of this service. */
  desired: number;
  /** ServiceObservation.readyReplicas; undefined when nothing was observed yet. */
  ready: number | undefined;
  /** Only set when the last exit was explicitly reported as an OOM kill. */
  oomKilled?: true;
}

/** The services of an app, with desired and observed replicas, in declaration order. */
export function serviceLines(app: Application): ServiceLine[] {
  const observed = new Map((app.status.services ?? []).map((s) => [s.name, s]));
  const replicas = new Map<string, number>();
  for (const { service, replicas: count } of app.spec.placements) {
    replicas.set(service, (replicas.get(service) ?? 0) + count);
  }
  return Object.entries(app.spec.services).map(([name, service]) => ({
    name,
    type: service.type,
    desired: replicas.get(name) ?? 0,
    ready: observed.get(name)?.readyReplicas,
    ...(observed.get(name)?.oomKilled ? { oomKilled: true as const } : {}),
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

export type AppFilter = "all" | "attention" | "short" | "unobserved" | "oom" | "release" | "unavailable";

export interface AppRowData {
  app: Application;
  lines: ServiceLine[];
  search: string;
  flags: ReadonlySet<AppFilter>;
}

export function belowTarget(line: ServiceLine): boolean {
  return line.ready !== undefined && line.ready < line.desired;
}

/** Each signal counts apps once. Missing observations and failed lookups are separate from observed shortages. */
export function appRows(apps: readonly Application[], releases: ReadonlyMap<string, ReleaseInfo>) {
  const counts: Record<AppFilter, number> = {
    all: apps.length, attention: 0, short: 0, unobserved: 0, oom: 0, release: 0, unavailable: 0,
  };
  const rows = apps.map((app): AppRowData => {
    const lines = serviceLines(app);
    const flags = new Set<AppFilter>();
    if (ATTENTION.has(app.status.phase)) flags.add("attention");
    for (const line of lines) {
      if (belowTarget(line)) flags.add("short");
      if (line.desired > 0 && line.ready === undefined) flags.add("unobserved");
      if (line.oomKilled) flags.add("oom");
    }
    const info = releases.get(app.metadata.uid);
    if (info?.status === "unavailable") flags.add("unavailable");
    if (info?.status === "found" && ATTENTION.has(info.release.status.phase)) flags.add("release");
    for (const flag of flags) counts[flag]++;
    const search = [app.metadata.name, app.metadata.uid, ...lines.map((line) => line.name)].join(" ").toLowerCase();
    return { app, lines, search, flags };
  });
  return { rows, counts };
}

export function filterApps(rows: readonly AppRowData[], query: string, filter: AppFilter): AppRowData[] {
  const terms = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
  return rows.filter((row) => (filter === "all" || row.flags.has(filter)) && terms.every((term) => row.search.includes(term)));
}
