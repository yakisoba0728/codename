// Data loading and pure helpers for the secrets screen (org settings, SC-03
// secrets tab of docs/design/05-ux.md §9). A SecretRef carries metadata only:
// name, key, version, state and what uses it. The API never returns a value,
// and this screen renders none of the free-form fields beyond these.
import type { ApiClient } from "../../api/client";
import { ApiError } from "../../api/errors";
import { collectPages, mapLimit, type Collected } from "../../api/paging";
import type { SecretRef, SubjectRef } from "../../api/types";
import { isUuid, secretCli } from "../../lib/cli";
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

// Keep only the fields the metadata view and CLI guidance need. In particular
// don't retain unknown response properties, nested payloads or free-form
// condition messages in the component's state.
function metadataOnly(secret: SecretRef, orgId: string): SecretRef {
  const { apiVersion, kind, metadata, spec, status } = secret;
  const { uid, name, generation, resourceVersion, createdAt, updatedAt, org, project, environment } = metadata;
  if (kind !== "SecretRef" || (org !== undefined && org !== orgId)) {
    throw new ApiError("protocol", 200, "Unexpected secret reference or organization");
  }
  return {
    apiVersion,
    kind,
    metadata: { uid, name, generation, resourceVersion, createdAt, updatedAt, org, project, environment },
    spec: { key: spec.key, version: spec.version },
    status: {
      phase: status.phase,
      observedGeneration: status.observedGeneration,
      version: status.version,
      needsReview: status.needsReview,
      platformGenerated: status.platformGenerated,
      purpose: status.purpose,
      versionRef: status.versionRef,
      usedBy: status.usedBy?.map(({ kind, uid }) => ({ kind, uid })),
      conditions: [],
    },
  };
}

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
  const secrets = await collectPages(async (pageToken) => {
    const page = await client.get("/api/v1/organizations/{orgId}/secret-refs", {
      path: { orgId },
      query: { pageSize: 100, pageToken },
      signal,
    });
    return { items: page.items.map((secret) => metadataOnly(secret, orgId)), nextPageToken: page.nextPageToken };
  });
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
  const referencedProjects = new Set(secrets.items.map((s) => s.metadata.project));
  const referencedEnvs = new Set(secrets.items.map((s) => s.metadata.environment));
  const envProjects = new Set(secrets.items.filter((s) => s.metadata.environment).map((s) => s.metadata.project));
  const candidates = [...(projectList?.items ?? [])].sort(
    (a, b) => Number(referencedProjects.has(b.metadata.uid)) - Number(referencedProjects.has(a.metadata.uid)),
  );
  const byProject = await mapLimit(
    candidates.slice(0, MAX_PROJECTS),
    LOOKUP_CONCURRENCY,
    async (project) => {
      projects.set(project.metadata.uid, project.metadata.name);
      if (!needsApps && !envProjects.has(project.metadata.uid)) return [];
      const envs = await optional(signal, () =>
        collectPages((pageToken) =>
          client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
            path: { orgId, projectId: project.metadata.uid },
            query: { pageSize: 100, pageToken },
            signal,
          }),
        ),
      );
      return (envs?.items ?? []).map((env) => {
        environments.set(env.metadata.uid, env.metadata.name);
        return { project: project.metadata.uid, env: env.metadata.uid };
      });
    },
    signal,
  );
  if (needsApps) {
    // Preserve request order, not network completion order, at the lookup cap.
    const envPairs = byProject.flat().sort((a, b) => Number(referencedEnvs.has(b.env)) - Number(referencedEnvs.has(a.env)));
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

/** The CLI's runtime example must stay bound to exactly this key, generation and scope. */
export function runtimeSetExample(secret: SecretRef, orgId: string): string | undefined {
  const { uid, org, project, environment, generation } = secret.metadata;
  const validId = (id: string | undefined) => isUuid(id) && id !== "00000000-0000-0000-0000-000000000000";
  if (secret.kind !== "SecretRef" || !validId(uid) || !validId(org) || org !== orgId) return;
  if (secret.status.needsReview || secret.status.phase === "Decommissioned") return;
  if (project !== undefined && !validId(project)) return;
  if (environment !== undefined && (!validId(project) || !validId(environment))) return;
  if (!Number.isSafeInteger(generation) || generation < 1) return;
  const command = secretCli.set({ org, project, environment }, secret.spec.key, generation);
  return command.includes("<KEY>") ? undefined : command;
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
