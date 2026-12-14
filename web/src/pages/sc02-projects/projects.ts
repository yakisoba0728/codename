// Data loading and pure helpers for SC-02: projects with their environments.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { Environment, Project } from "../../api/types";

export interface ProjectEntry {
  project: Project;
  environments: Collected<Environment>;
}

export interface ProjectsView {
  projects: Collected<Project>;
  entries: ProjectEntry[];
}

/**
 * The contract has no "production" flag on Environment. The environment named
 * `production` is the operating one (final/05 §9 SC-02 "운영 환경 표시"); that
 * name is the only evidence, so nothing else is guessed.
 */
export function isProduction(environment: Environment): boolean {
  return environment.metadata.name === "production";
}

/** production first, then by name; the list order of the API is not part of the contract. */
export function sortEnvironments(environments: readonly Environment[]): Environment[] {
  return [...environments].sort(
    (a, b) =>
      Number(isProduction(b)) - Number(isProduction(a)) || a.metadata.name.localeCompare(b.metadata.name),
  );
}

/** listProject and, per project, listEnv (all pages up to collectPages' cap). */
export async function loadProjects(client: ApiClient, orgId: string, signal: AbortSignal): Promise<ProjectsView> {
  const projects = await collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/projects", {
      path: { orgId },
      query: { pageSize: 100, pageToken },
      signal,
    }),
  );
  const entries = await Promise.all(
    projects.items.map(async (project): Promise<ProjectEntry> => {
      const projectId = project.metadata.uid;
      const environments = await collectPages((pageToken) =>
        client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
          path: { orgId, projectId },
          query: { pageSize: 100, pageToken },
          signal,
        }),
      );
      return { project, environments: { ...environments, items: sortEnvironments(environments.items) } };
    }),
  );
  return {
    projects,
    entries: [...entries].sort((a, b) => a.project.metadata.name.localeCompare(b.project.metadata.name)),
  };
}

/** False when any list hit the page cap; the screen then says it shows only the front. */
export function isComplete(view: ProjectsView): boolean {
  return view.projects.complete && view.entries.every((entry) => entry.environments.complete);
}

export function countEnvironments(view: ProjectsView): number {
  return view.entries.reduce((sum, entry) => sum + entry.environments.items.length, 0);
}
