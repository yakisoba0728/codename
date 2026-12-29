// Data loading and pure helpers for SC-02: projects with their environments.
import type { ApiClient } from "../../api/client";
import { mapLimit } from "../../api/paging";
import { ATTENTION_PHASES } from "../../lib/phase";
import { scopedList, type ScopedList } from "../sc01-overview/scopedList";
import type { Environment, Project } from "../../api/types";

export interface ProjectEntry {
  project: Project;
  environments: ScopedList<Environment>;
}

export interface ProjectsView {
  projects: ScopedList<Project>;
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
  const projects = await scopedList<Project>(
    (pageToken) => client.get("/api/v1/organizations/{orgId}/projects", {
      path: { orgId },
      query: { pageSize: 100, pageToken },
      signal,
    }),
    (project) => project.kind === "Project" && project.metadata.org === orgId,
    signal,
  );
  if (projects.failure && projects.items.length === 0) throw projects.failure.error;
  const entries = await mapLimit(
    projects.items,
    6,
    async (project): Promise<ProjectEntry> => {
      const projectId = project.metadata.uid;
      const environments = await scopedList<Environment>(
        (pageToken) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
          path: { orgId, projectId },
          query: { pageSize: 100, pageToken },
          signal,
        }),
        (env) => env.kind === "Environment" && env.metadata.org === orgId && env.metadata.project === projectId,
        signal,
      );
      return { project, environments: { ...environments, items: sortEnvironments(environments.items) } };
    },
    signal,
  );
  return { projects, entries: entries.sort((a, b) => a.project.metadata.name.localeCompare(b.project.metadata.name)) };
}

/** False when any list failed or hit the page cap; the screen then says it shows only the front. */
export function isComplete(view: ProjectsView): boolean {
  return view.projects.complete && view.entries.every((entry) => entry.environments.complete);
}

export function countEnvironments(view: ProjectsView): number {
  return view.entries.reduce((sum, entry) => sum + entry.environments.items.length, 0);
}

export type ProjectFilter = "all" | "attention" | "production" | "protected" | "incomplete";

export interface ProjectMatch {
  entry: ProjectEntry;
  /** Only matching environments. Keep the original collection for empty/partial states. */
  visible: Environment[];
}

export function projectCounts(entries: readonly ProjectEntry[]) {
  let projects = 0;
  let environments = 0;
  let production = 0;
  let protectedEnvs = 0;
  let incomplete = 0;
  for (const { project, environments: list } of entries) {
    if (ATTENTION_PHASES.has(project.status.phase)) projects++;
    if (!list.complete) incomplete++;
    for (const env of list.items) {
      if (ATTENTION_PHASES.has(env.status.phase)) environments++;
      if (isProduction(env)) production++;
      if (env.spec.aiPolicy.protected) protectedEnvs++;
    }
  }
  return { projects, environments, production, protectedEnvs, incomplete };
}

/** Allow a project and an environment name together. Siblings never satisfy each other's terms. */
export function filterProjects(entries: readonly ProjectEntry[], query: string, filter: ProjectFilter): ProjectMatch[] {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const matches: ProjectMatch[] = [];
  for (const entry of entries) {
    const { project, environments } = entry;
    if (filter === "incomplete" && environments.complete) continue;
    const key = `${project.metadata.name} ${project.metadata.uid}`.toLowerCase();
    const other = terms.filter((term) => !key.includes(term));
    const visible = environments.items.filter((env) => {
      if (filter === "production" && !isProduction(env)) return false;
      if (filter === "protected" && !env.spec.aiPolicy.protected) return false;
      if (filter === "attention" && !ATTENTION_PHASES.has(env.status.phase)) return false;
      if (!other.length) return true;
      const envKey = `${env.metadata.name} ${env.metadata.uid}`.toLowerCase();
      return other.every((term) => envKey.includes(term));
    });
    const ownMatch = !other.length && (filter === "all" || filter === "incomplete" ||
      (filter === "attention" && ATTENTION_PHASES.has(project.status.phase)));
    if (visible.length || ownMatch) matches.push({ entry, visible });
  }
  return matches;
}
