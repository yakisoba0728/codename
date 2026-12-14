// Data loading and pure helpers for the secrets screen (org settings, SC-03
// secrets tab of docs/design/05-ux.md §9). A SecretRef carries metadata only:
// name, key, version, state and what uses it. The API never returns a value,
// and this screen renders none of the free-form fields beyond these.
import type { ApiClient } from "../../api/client";
import { collectPages, mapLimit, type Collected } from "../../api/paging";
import type { SecretRef, SubjectRef } from "../../api/types";
import { ATTENTION_PHASES } from "../../lib/phase";

/** An app that is known by name: where it lives and what it is called. */
export interface AppInfo {
  name: string;
  project: string;
  env: string;
}

export interface SecretsData {
  secrets: Collected<SecretRef>;
  projects: ReadonlyMap<string, string>;
  environments: ReadonlyMap<string, string>;
  apps: ReadonlyMap<string, AppInfo>;
}

/** Environments read at most, so a large organization does not start hundreds of requests. */
const MAX_ENVIRONMENTS = 30;

/** Projects read at most (as in the command palette); the rest show shortened IDs. */
export const MAX_PROJECTS = 50;

/** Requests in flight at once, so a large organization does not hit the rate limit. */
const LOOKUP_CONCURRENCY = 6;

/** Runs a best-effort request: a failure leaves the names out; an abort ends the load. */
async function optional<T>(signal: AbortSignal, load: () => Promise<T>): Promise<T | undefined> {
  try {
    return await load();
  } catch (error) {
    if (signal.aborted) throw error;
    return undefined;
  }
}

/**
 * listSecrets, plus best-effort names for the projects, environments and apps
 * the secrets point at. The secrets are what the screen is about; if a name
 * lookup fails the row shows a shortened ID instead.
 */
export async function loadSecrets(client: ApiClient, orgId: string, signal: AbortSignal): Promise<SecretsData> {
  const secrets = await collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/secret-refs", {
      path: { orgId },
      query: { pageSize: 100, pageToken },
      signal,
    }),
  );
  const projects = new Map<string, string>();
  const environments = new Map<string, string>();
  const apps = new Map<string, AppInfo>();
  const needsApps = secrets.items.some((s) => usedByApps(s).length > 0);
  const needsNames = needsApps || secrets.items.some((s) => s.metadata.project !== undefined);
  if (!needsNames) return { secrets, projects, environments, apps };

  const projectList = await optional(signal, () =>
    collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
    ),
  );
  const envPairs: { project: string; env: string }[] = [];
  await mapLimit(
    (projectList?.items ?? []).slice(0, MAX_PROJECTS),
    LOOKUP_CONCURRENCY,
    async (project) => {
      projects.set(project.metadata.uid, project.metadata.name);
      const envs = await optional(signal, () =>
        collectPages((pageToken) =>
          client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
            path: { orgId, projectId: project.metadata.uid },
            query: { pageSize: 100, pageToken },
            signal,
          }),
        ),
      );
      for (const env of envs?.items ?? []) {
        environments.set(env.metadata.uid, env.metadata.name);
        envPairs.push({ project: project.metadata.uid, env: env.metadata.uid });
      }
    },
    signal,
  );
  if (needsApps) {
    await mapLimit(
      envPairs.slice(0, MAX_ENVIRONMENTS),
      LOOKUP_CONCURRENCY,
      async ({ project, env }) => {
        const list = await optional(signal, () =>
          collectPages((pageToken) =>
            client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", {
              path: { orgId, projectId: project, environmentId: env },
              query: { pageSize: 100, pageToken },
              signal,
            }),
          ),
        );
        for (const app of list?.items ?? []) apps.set(app.metadata.uid, { name: app.metadata.name, project, env });
      },
      signal,
    );
  }
  return { secrets, projects, environments, apps };
}

// ---------------------------------------------------------------------------
// Pure helpers

export type SecretScope = "org" | "project" | "environment";

/** The narrowest scope a secret carries: its environment, else its project, else the organization. */
export function scopeOf(secret: SecretRef): SecretScope {
  if (secret.metadata.environment !== undefined) return "environment";
  if (secret.metadata.project !== undefined) return "project";
  return "org";
}

/** The version a secret is at: the observed version, else the declared one. */
export function versionOf(secret: SecretRef): number | undefined {
  return secret.status.version ?? secret.spec.version;
}

/** The subjects that use the secret, with apps first. */
export function usedByOf(secret: SecretRef): readonly SubjectRef[] {
  return [...(secret.status.usedBy ?? [])].sort((a, b) => Number(b.kind === "Application") - Number(a.kind === "Application"));
}

export function usedByApps(secret: SecretRef): readonly SubjectRef[] {
  return (secret.status.usedBy ?? []).filter((s) => s.kind === "Application");
}

/** A secret needs a look when its phase is an attention phase or the platform marked it for review. */
export function needsAttention(secret: SecretRef): boolean {
  return secret.status.needsReview === true || ATTENTION_PHASES.has(secret.status.phase);
}

/** Secrets that need a look first, then by name; revoked ones (Decommissioned) last. */
export function sortSecrets(secrets: readonly SecretRef[]): SecretRef[] {
  const over = (s: SecretRef) => s.status.phase === "Decommissioned";
  return [...secrets].sort(
    (a, b) =>
      Number(over(a)) - Number(over(b)) ||
      Number(needsAttention(b)) - Number(needsAttention(a)) ||
      a.metadata.name.localeCompare(b.metadata.name) ||
      a.spec.key.localeCompare(b.spec.key),
  );
}

export interface SecretSummary {
  total: number;
  needsAttention: number;
  unused: number;
}

export function summarize(secrets: readonly SecretRef[]): SecretSummary {
  return {
    total: secrets.length,
    needsAttention: secrets.filter(needsAttention).length,
    unused: secrets.filter((s) => (s.status.usedBy ?? []).length === 0).length,
  };
}
