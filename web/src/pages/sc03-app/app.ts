// Data loading and pure helpers for SC-03 (app detail and release). Keeping the
// arithmetic here makes it testable without rendering.
import type { ApiClient } from "../../api/client";
import { rollbackTarget, type RollbackTarget } from "../../lib/cli";
import { collectPages, type Collected } from "../../api/paging";
import { isAbortError } from "../../api/errors";
import { loadServerNames, loadTargets, type Names } from "../../api/names";
import type { Application, Assignment, Release, Schemas, ServiceObservation, Target } from "../../api/types";
import { loadGroups } from "../sc02-projects/launch";
import { indexVersions, inEnvironment, validRef, type Versions } from "./versions";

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

async function loadVersions(client: ApiClient, scope: AppScope, signal: AbortSignal) {
  const [revisions, artifacts] = await Promise.all([
    optional(listRevisions(client, scope, signal), signal),
    optional(collectPages(
      (pageToken) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/artifacts", {
        path: envPath(scope),
        query: { applicationRef: scope.app, pageSize: PAGE, pageToken },
        signal,
      }),
      3,
    ), signal),
  ]);
  return indexVersions(scope, revisions, artifacts);
}

/** The app's assignments only (applicationRef), not the whole environment's. */
function listAssignments(client: ApiClient, scope: AppScope, signal: AbortSignal) {
  return collectPages(
    (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments", {
        path: envPath(scope),
        query: { pageSize: PAGE, pageToken, applicationRef: scope.app },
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
  /** Newest first, as listRelease returns them. */
  releases: Collected<Release>;
  /** A scale cancelled or rejected before a release checkpoint was written. */
  interruptedScale?: string;
  versions: Versions;
  assignments: Collected<Assignment> | undefined;
  /** Server UID → name (listServer); empty when the list could not be read: the screen then shows UIDs. */
  serverNames: Names;
  /** Placement group UID → name (listPlacementGroup); same fallback. */
  groupNames: Names;
  /** The same bounded list supplies runtime limits and the declaration editor. */
  groups: ReadonlyMap<string, Schemas["PlacementGroup"]>;
  groupsComplete: boolean;
}

// Scale operations use their operation ID for the release. A cancellation
// before the first step can leave a pending release with a terminal operation.
// Only this app's matching terminal record can unlock a retry in that case.
async function interruptedScale(
  client: ApiClient, scope: AppScope, app: Application, latest: Release | undefined, signal: AbortSignal,
): Promise<string | undefined> {
  if (!latest || !inEnvironment(latest, scope) || !validRef(latest.metadata.uid) || app.metadata.uid !== scope.app ||
      app.spec.placements.length !== 1 || (latest.status.phase !== "Pending" && latest.status.phase !== "Progressing") ||
      (app.spec.placements[0]?.replicas !== 0 && !latest.status.placements?.some((p) => !p.activeRevision && p.lastHealthyRevision))) return;
  const operationId = latest.metadata.uid;
  const op = await optional(client.get("/api/v1/operations/{operationId}", { path: { operationId }, signal }), signal);
  if (op?.kind !== "Operation" || op.metadata.uid !== operationId || op.metadata.org !== scope.org ||
      op.metadata.project !== scope.project || op.metadata.environment !== scope.env ||
      op.spec.type !== "planAppScale" || op.spec.subjectRef.kind !== "Application" ||
      op.spec.subjectRef.uid !== scope.app || op.status.releaseRef !== operationId) return;
  return ["Failed", "Cancelled", "PartiallyApplied"].includes(op.status.phase) ? operationId : undefined;
}

/**
 * getApp and listRelease are required. Additional lists are bounded and
 * optional, including artifact metadata for the image comparison.
 */
export async function loadAppDetail(client: ApiClient, scope: AppScope, signal: AbortSignal): Promise<AppDetail> {
  const [app, releases, versions, assignments, serverNames, groups] = await Promise.all([
    getApplication(client, scope, signal),
    listReleases(client, scope, signal, 2),
    loadVersions(client, scope, signal),
    optional(listAssignments(client, scope, signal), signal),
    loadServerNames(client, scope.org, signal),
    optional(loadGroups(client, scope.org, signal), signal),
  ]);
  const activeAssignments = assignments?.items.filter((row) => row.status.phase !== "Decommissioned");
  const validAssignments = activeAssignments?.filter((row) => row.kind === "Assignment" && inEnvironment(row, scope) &&
    validRef(row.spec.placementRef) && validRef(row.spec.serverRef));
  return {
    app, releases, versions, serverNames,
    interruptedScale: await interruptedScale(client, scope, app, releases.items[0], signal),
    assignments: assignments && validAssignments ? {
      items: validAssignments, complete: assignments.complete && validAssignments.length === activeAssignments?.length,
    } : undefined,
    groupNames: new Map(groups?.items.map(({ metadata }) => [metadata.uid, metadata.name])),
    groups: new Map(groups?.items.map((group) => [group.metadata.uid, group])),
    groupsComplete: groups?.complete ?? false,
  };
}

export interface ReleaseScope extends AppScope {
  release: string;
}

export interface ReleaseDetail {
  release: Release;
  /** The app, for its name in the summary. */
  app: Application | undefined;
  versions: Versions;
  /** Targets by UID, to link an endpoint to its server or cluster. */
  targets: ReadonlyMap<string, Target>;
}

/** The release is required. Missing supporting lists still leave its UIDs and observations readable. */
export async function loadReleaseDetail(client: ApiClient, scope: ReleaseScope, signal: AbortSignal): Promise<ReleaseDetail> {
  const release = await client.get(
    "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/{releaseId}",
    { path: { ...envPath(scope), appId: scope.app, releaseId: scope.release }, signal },
  );
  const [app, versions, targets] = await Promise.all([
    optional(getApplication(client, scope, signal), signal),
    loadVersions(client, scope, signal),
    loadTargets(client, scope.org, signal),
  ]);
  return { release, app, versions, targets };
}

/**
 * The newest release, which is the one the app is converging on. listRelease
 * returns newest first (createdAt, then uid, descending), so it is the first.
 */
export function currentRelease(releases: readonly Release[]): Release | undefined {
  return releases[0];
}

/** Placement UID → declared placement name, from ApplicationStatus.placements. */
export function placementNames(app: Application | undefined): ReadonlyMap<string, string> {
  const refs = new Map<string, string>();
  const names = new Set<string>();
  for (const { placementRef, name } of app?.status.placements ?? []) {
    if (refs.has(placementRef) || names.has(name) || !validRef(placementRef)) return new Map();
    refs.set(placementRef, name);
    names.add(name);
  }
  return refs;
}

export interface PlacementRow {
  /** The placement's UID, from the app's releases (ReleaseSpec.placementRefs). */
  ref: string;
  /** The declared name (ApplicationStatus.placements); undefined for a placement the app no longer declares. */
  name: string | undefined;
  /** False for a placement only older releases carry. */
  inCurrentRelease: boolean;
  /** The assignments (slots) that point at this placement, by slot. */
  assignments: Assignment[];
  activeRevision: string | undefined;
  lastHealthyRevision: string | undefined;
  rollbackRevision: string | undefined;
  releaseRef: string;
}

/**
 * The placement review: one row per placement UID the app's releases carry,
 * with its declared name, where it is placed (assignments) and which revision
 * the most recent release covering that placement reports as active and last
 * healthy. A single-placement rollback need not cover the other placements.
 *
 * Names come from ApplicationStatus.placements, which pairs each declared
 * placement name with its UID. A UID only older releases carry, for a
 * placement the app no longer declares, has no name and is shown as a UID.
 */
export function placementReview(app: Application, releases: readonly Release[], assignments: readonly Assignment[]): PlacementRow[] {
  const names = placementNames(app);
  const current = new Set(currentRelease(releases)?.spec.placementRefs);
  const slots = new Map<string, Assignment[]>();
  for (const assignment of assignments) {
    const ref = assignment.spec.placementRef;
    const group = slots.get(ref);
    if (group) group.push(assignment);
    else slots.set(ref, [assignment]);
  }
  const rows = new Map<string, PlacementRow>();
  const scope = { org: app.metadata.org, project: app.metadata.project, env: app.metadata.environment };
  for (const release of releases) {
    if (!release.spec.placementRefs.some((ref) => !rows.has(ref))) continue;
    const scoped = release.kind === "Release" && inEnvironment(release, scope) && validRef(release.spec.revisionRef);
    const states = releaseStates(release, app);
    const targets = new Map(rollbackCandidates(release, app).map((target) => [target.placement, target.revision]));
    for (const ref of release.spec.placementRefs) {
      if (rows.has(ref)) continue;
      // Never fill in missing state from an older release for the same placement.
      const state = scoped ? states.get(ref) : undefined;
      rows.set(ref, {
        ref,
        name: names.get(ref),
        inCurrentRelease: current.has(ref),
        assignments: (slots.get(ref) ?? []).sort(bySlot),
        activeRevision: state?.activeRevision,
        lastHealthyRevision: state?.lastHealthyRevision,
        rollbackRevision: state ? targets.get(ref) : undefined,
        releaseRef: release.metadata.uid,
      });
    }
  }
  return [...rows.values()];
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
  state: "ok" | "partial" | "none" | "unobserved" | "zero";
}

export function serviceHealth(app: Application): ServiceHealth[] {
  const observed = new Map((app.status.services ?? []).map((s) => [s.name, s]));
  const requested = new Map<string, number>();
  for (const p of app.spec.placements) requested.set(p.service, (requested.get(p.service) ?? 0) + p.replicas);
  return Object.entries(app.spec.services).map(([name, service]) => {
    const desired = requested.get(name) ?? 0;
    const observation = observed.get(name);
    const ready = observation?.readyReplicas;
    const state: ServiceHealth["state"] = desired === 0 ? "zero" :
      ready === undefined ? "unobserved" : ready >= desired ? "ok" : ready === 0 ? "none" : "partial";
    return {
      name,
      type: service.type,
      availability: service.availability,
      desired,
      ready,
      observation,
      explicitReadiness: service.probes?.readiness !== undefined,
      state,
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
  return activeRevisions(release?.status.placements ?? []);
}

export function activeRevisions(placements: readonly { activeRevision?: string }[]): CurrentRevisions {
  const active = [...new Set(placements.flatMap((p) => p.activeRevision ? [p.activeRevision] : []))];
  return { active, mixed: active.length > 1 };
}

/** Env keys (names only, never values) split into plain values and secret references. */
export function envSummary(env: Record<string, string | { secretRef: string }> | undefined): { values: string[]; secrets: string[] } {
  const values: string[] = [];
  const secrets: string[] = [];
  for (const [key, value] of Object.entries(env ?? {})) (typeof value === "string" ? values : secrets).push(key);
  return { values: values.sort(), secrets: secrets.sort() };
}

/** An ambiguous status is not evidence of an active or recoverable revision. */
function releaseStates(release: Release, app?: Application) {
  const included = new Set(release.spec.placementRefs);
  const declared = app && placementNames(app);
  const states = new Map<string, Schemas["ReleasePlacementState"] | undefined>();
  if (included.size !== release.spec.placementRefs.length || !validRef(release.spec.revisionRef)) return states;
  for (const state of release.status.placements ?? []) {
    const ref = state.placementRef;
    if (!validRef(ref) || !included.has(ref) || (declared && !declared.has(ref))) continue;
    // Conflicting rows cannot safely identify one destination.
    const invalid = state.activeRevision !== undefined && !validRef(state.activeRevision);
    states.set(ref, invalid || states.has(ref) ? undefined : state);
  }
  return states;
}

/** Bind a plan to the exact revision shown during review. */
export function rollbackCandidates(release: Release, app?: Application): RollbackTarget[] {
  const candidates: RollbackTarget[] = [];
  for (const state of releaseStates(release, app).values()) {
    if (!state) continue;
    const target = rollbackTarget(state);
    if (target && validRef(target.placement) && validRef(target.revision)) candidates.push(target);
  }
  return candidates;
}

export function servingOther(endpoint: Schemas["ReleaseEndpoint"], desired: string): boolean {
  return endpoint.serving === true && endpoint.revisionRef !== undefined && endpoint.revisionRef !== desired;
}

/** Ready and serving are independent. Older reports may omit traffic state entirely. */
export function endpointSummary(release: Release) {
  const totals = { ready: 0, serving: 0, unknown: 0, other: 0 };
  for (const endpoint of release.status.targets ?? []) {
    if (endpoint.ready) totals.ready++;
    if (endpoint.serving) totals.serving++;
    if (endpoint.serving === undefined) totals.unknown++;
    if (servingOther(endpoint, release.spec.revisionRef)) totals.other++;
  }
  return totals;
}
