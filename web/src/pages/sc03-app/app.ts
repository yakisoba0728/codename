// Data loading and pure helpers for SC-03 (app detail and release). Keeping the
// arithmetic here makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import { isAbortError } from "../../api/errors";
import { loadGroupNames, loadServerNames, loadTargets, type Names } from "../../api/names";
import type { Application, Assignment, Release, Revision, ServiceObservation, Target } from "../../api/types";

export interface EnvScope {
  org: string;
  project: string;
  env: string;
}

export interface AppScope extends EnvScope {
  app: string;
}

const PAGE = 100;

/**
 * A secondary list the screen can do without (revision names, assignments):
 * when it fails the screen still renders and says what is missing. Aborts and
 * the rest of the screen's contract still propagate.
 */
export async function optional<T>(load: Promise<T>, signal: AbortSignal): Promise<T | undefined> {
  try {
    return await load;
  } catch (error) {
    if (signal.aborted || isAbortError(error)) throw error;
    return undefined;
  }
}

function envPath(scope: EnvScope) {
  return { orgId: scope.org, projectId: scope.project, environmentId: scope.env };
}

function listReleases(client: ApiClient, scope: AppScope, signal: AbortSignal, maxPages: number) {
  return collectPages(
    (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases", {
        path: { ...envPath(scope), appId: scope.app },
        query: { pageSize: PAGE, pageToken },
        signal,
      }),
    maxPages,
  );
}

function listRevisions(client: ApiClient, scope: AppScope, signal: AbortSignal) {
  return collectPages(
    (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/revisions", {
        path: { ...envPath(scope), appId: scope.app },
        query: { pageSize: PAGE, pageToken },
        signal,
      }),
    3,
  );
}

function listAssignments(client: ApiClient, scope: EnvScope, signal: AbortSignal) {
  return collectPages(
    (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments", {
        path: envPath(scope),
        query: { pageSize: PAGE, pageToken },
        signal,
      }),
    5,
  );
}

function getApplication(client: ApiClient, scope: AppScope, signal: AbortSignal) {
  return client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
    path: { ...envPath(scope), appId: scope.app },
    signal,
  });
}

export interface AppDetail {
  app: Application;
  /** Newest first. */
  releases: Collected<Release>;
  /** Undefined when the list could not be read. */
  revisions: Collected<Revision> | undefined;
  assignments: Collected<Assignment> | undefined;
  /** Server UID → name (listServer); empty when the list could not be read: the screen then shows UIDs. */
  serverNames: Names;
  /** Placement group UID → name (listPlacementGroup); same fallback. */
  groupNames: Names;
}

/**
 * getApp and listRelease are required; listRevision, listAssignment, listServer
 * and listPlacementGroup only add names and placement detail (one request per
 * list, not per UID).
 */
export async function loadAppDetail(client: ApiClient, scope: AppScope, signal: AbortSignal): Promise<AppDetail> {
  const [app, releases, revisions, assignments, serverNames, groupNames] = await Promise.all([
    getApplication(client, scope, signal),
    listReleases(client, scope, signal, 2),
    optional(listRevisions(client, scope, signal), signal),
    optional(listAssignments(client, scope, signal), signal),
    loadServerNames(client, scope.org, signal),
    loadGroupNames(client, scope.org, signal),
  ]);
  return { app, releases: { ...releases, items: newestFirst(releases.items) }, revisions, assignments, serverNames, groupNames };
}

export interface ReleaseScope extends AppScope {
  release: string;
}

export interface ReleaseDetail {
  release: Release;
  /** The app, for its name in the summary. */
  app: Application | undefined;
  revision: Revision | undefined;
  /** Targets by UID, to link an endpoint to its server or cluster. */
  targets: ReadonlyMap<string, Target>;
  /** All revisions' names by UID (active and last healthy revisions can differ from the release's own). */
  revisionNames: ReadonlyMap<string, string>;
}

/** getRelease is required; the app, revisions and targets only add names and links. */
export async function loadReleaseDetail(client: ApiClient, scope: ReleaseScope, signal: AbortSignal): Promise<ReleaseDetail> {
  const release = await client.get(
    "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/{releaseId}",
    { path: { ...envPath(scope), appId: scope.app, releaseId: scope.release }, signal },
  );
  const [app, revisions, targets] = await Promise.all([
    optional(getApplication(client, scope, signal), signal),
    optional(listRevisions(client, scope, signal), signal),
    loadTargets(client, scope.org, signal),
  ]);
  const revisionList = revisions?.items ?? [];
  return {
    release,
    app,
    revision: revisionList.find((r) => r.metadata.uid === release.spec.revisionRef),
    targets,
    revisionNames: new Map(revisionList.map((r) => [r.metadata.uid, r.metadata.name])),
  };
}

export function newestFirst<T extends { metadata: { createdAt: string } }>(items: readonly T[]): T[] {
  return [...items].sort((a, b) => Date.parse(b.metadata.createdAt) - Date.parse(a.metadata.createdAt));
}

/** The newest release, which is the one the app is converging on. */
export function currentRelease(releases: readonly Release[]): Release | undefined {
  return newestFirst(releases)[0];
}

export interface PlacementRow {
  /** The placement's UID, from the app's releases (ReleaseSpec.placementRefs). */
  ref: string;
  /** False for a placement only older releases carry. */
  inCurrentRelease: boolean;
  /** The assignments (slots) that point at this placement, by slot. */
  assignments: Assignment[];
  activeRevision: string | undefined;
  lastHealthyRevision: string | undefined;
}

/**
 * The placement review: one row per placement UID the app's releases carry,
 * with where it is placed (assignments) and which revision the current
 * release says is active and last healthy.
 *
 * The contract names a placement only by UID (Application.spec.placements has
 * a name but no UID; ReleaseSpec.placementRefs and AssignmentSpec.placementRef
 * have a UID but no name), and the real API's assignment names are UUIDs, so
 * a UID cannot be matched to a declared placement. Nothing is guessed: the
 * declared placements are shown on their own (see AppPage). Assignments are
 * listed for the whole environment, so only the ones that point at one of
 * this app's placement UIDs are used.
 */
export function placementReview(releases: readonly Release[], assignments: readonly Assignment[]): PlacementRow[] {
  const latest = currentRelease(releases);
  const current = new Set(latest?.spec.placementRefs ?? []);
  const refs: string[] = [...current];
  for (const release of releases) {
    for (const ref of release.spec.placementRefs) if (!refs.includes(ref)) refs.push(ref);
  }
  return refs.map((ref) => {
    const state = latest?.status.placements?.find((p) => p.placementRef === ref);
    return {
      ref,
      inCurrentRelease: current.has(ref),
      assignments: assignments.filter((a) => a.spec.placementRef === ref).sort(bySlot),
      activeRevision: state?.activeRevision,
      lastHealthyRevision: state?.lastHealthyRevision,
    };
  });
}

function bySlot(a: Assignment, b: Assignment): number {
  return a.spec.slot - b.spec.slot;
}

export interface ServiceHealth {
  name: string;
  type: string;
  availability: string;
  /** Replicas the placements ask for, summed over the service's placements. */
  desired: number;
  /** undefined while the service has not been observed. */
  ready: number | undefined;
  observation: ServiceObservation | undefined;
  /** True when a readiness probe is declared (05 §5.3: otherwise a weak health check). */
  explicitReadiness: boolean;
  state: "ok" | "partial" | "none" | "unobserved";
}

export function serviceHealth(app: Application): ServiceHealth[] {
  const observed = new Map((app.status.services ?? []).map((s) => [s.name, s]));
  return Object.entries(app.spec.services).map(([name, service]) => {
    const desired = app.spec.placements.filter((p) => p.service === name).reduce((sum, p) => sum + p.replicas, 0);
    const observation = observed.get(name);
    const ready = observation?.readyReplicas;
    const state: ServiceHealth["state"] =
      ready === undefined ? "unobserved" : desired > 0 && ready >= desired ? "ok" : ready === 0 ? "none" : "partial";
    return {
      name,
      type: service.type,
      availability: service.availability,
      desired,
      ready,
      observation,
      explicitReadiness: service.probes?.readiness !== undefined,
      state: desired === 0 && ready !== undefined ? "ok" : state,
    };
  });
}

export interface ReplicaTotals {
  desired: number;
  ready: number;
  /** False when some service has no observation yet; `ready` then counts only observed services. */
  observed: boolean;
}

export function replicaTotals(services: readonly ServiceHealth[]): ReplicaTotals {
  return {
    desired: services.reduce((sum, s) => sum + s.desired, 0),
    ready: services.reduce((sum, s) => sum + (s.ready ?? 0), 0),
    observed: services.every((s) => s.ready !== undefined),
  };
}

export interface CurrentRevisions {
  /** Distinct active revision UIDs across the current release's placements. */
  active: string[];
  /** True when placements run different revisions (phase Mixed). */
  mixed: boolean;
}

export function currentRevisions(release: Release | undefined): CurrentRevisions {
  const active: string[] = [];
  for (const placement of release?.status.placements ?? []) {
    if (placement.activeRevision !== undefined && !active.includes(placement.activeRevision)) active.push(placement.activeRevision);
  }
  return { active, mixed: active.length > 1 };
}

/** Env keys (names only, never values) split into plain values and secret references. */
export function envSummary(env: Record<string, string | { secretRef: string }> | undefined): { values: string[]; secrets: string[] } {
  const values: string[] = [];
  const secrets: string[] = [];
  for (const [key, value] of Object.entries(env ?? {})) (typeof value === "string" ? values : secrets).push(key);
  return { values: values.sort(), secrets: secrets.sort() };
}

/** The placements whose last healthy revision differs from the active one: the rollback candidates. */
export function rollbackCandidates(release: Release): string[] {
  return (release.status.placements ?? [])
    .filter((p) => p.lastHealthyRevision !== undefined && p.lastHealthyRevision !== p.activeRevision)
    .map((p) => p.placementRef);
}
