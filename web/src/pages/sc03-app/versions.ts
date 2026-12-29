import type { Collected } from "@/api/paging";
import type { Application, Assignment, Release, Revision, Schemas } from "@/api/types";
import { isRepository, resourceId as validRef } from "@/lib/cli";
import type { AppScope, EnvScope } from "./app";

type Artifact = Schemas["Artifact"];
type Coverage = "complete" | "partial" | "unavailable";

export interface Versions {
  revisions: ReadonlyMap<string, Revision>;
  names: ReadonlyMap<string, string>;
  artifacts: ReadonlyMap<string, Artifact>;
  revisionCoverage: Coverage;
  artifactCoverage: Coverage;
}

export { validRef };

export function inEnvironment(resource: Application | Assignment | Release | Revision | Artifact, scope: EnvScope): boolean {
  const { uid, org, project, environment } = resource.metadata;
  return validRef(uid) && validRef(org) && validRef(project) && validRef(environment) &&
    org === scope.org && project === scope.project && environment === scope.env;
}

export function matchesApplication(app: Application, scope: AppScope): boolean {
  return app.kind === "Application" && inEnvironment(app, scope) && app.metadata.uid === scope.app;
}

function coverage(list: Collected<unknown> | undefined, size: number): Coverage {
  return !list ? "unavailable" : list.complete && list.items.length === size ? "complete" : "partial";
}

/** ArtifactSpec has no applicationRef. The request must filter by app, then join on artifact UID only. */
export function indexVersions(
  scope: AppScope, revisions: Collected<Revision> | undefined, artifacts: Collected<Artifact> | undefined,
): Versions {
  const byId = new Map<string, Revision>();
  const names = new Map<string, string>();
  const seen = new Set<string>();
  for (const row of revisions?.items ?? []) {
    const uid = row.metadata.uid;
    if (seen.has(uid)) {
      byId.delete(uid);
      names.delete(uid);
      continue;
    }
    seen.add(uid);
    if (row.kind !== "Revision" || !inEnvironment(row, scope) || row.spec.applicationRef !== scope.app ||
        !Array.isArray(row.spec.artifactRefs)) continue;
    byId.set(uid, row);
    names.set(uid, row.metadata.name);
  }
  const images = new Map<string, Artifact>();
  seen.clear();
  for (const row of artifacts?.items ?? []) {
    const uid = row.metadata.uid;
    if (seen.has(uid)) {
      images.delete(uid);
      continue;
    }
    seen.add(uid);
    const platforms = row.spec.platforms;
    if (row.kind === "Artifact" && inEnvironment(row, scope) && validDigest(row.spec.digest) &&
        row.status.phase === "Ready" && Array.isArray(platforms) && platforms.length > 0 &&
        platforms.every((platform) => platform === "linux/amd64" || platform === "linux/arm64") &&
        new Set(platforms).size === platforms.length) images.set(uid, row);
  }
  return {
    revisions: byId, names, artifacts: images,
    revisionCoverage: coverage(revisions, byId.size), artifactCoverage: coverage(artifacts, images.size),
  };
}

export function validDigest(value: string): boolean {
  return typeof value === "string" && /^sha256:[a-f0-9]{64}$/.test(value) && !/^sha256:0+$/.test(value);
}

export function validCommit(value: string): boolean {
  return /^[a-f0-9]{40}(?:[a-f0-9]{24})?$/.test(value) && !/^0+$/.test(value);
}

/** A registry selector compares host[:port]/repository, independently of a
 * tag or immutable pin. Never treat a URL or user info as an image choice. */
export function declaredImage(value: string | undefined) {
  if (typeof value !== "string" || !value) return;
  const [name, pin, ...extra] = value.split("@");
  if (!name || extra.length || (pin !== undefined && !validDigest(pin))) return;
  const colon = name.lastIndexOf(":");
  const tagged = colon > name.lastIndexOf("/");
  if (tagged && !/^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$/.test(name.slice(colon + 1))) return;
  const repository = tagged ? name.slice(0, colon) : name;
  return isRepository(repository) ? { name, repository, pin } : undefined;
}

/** Never substitute the app's declared tag or spec digest for a deployed image. */
export function imageDigests(versions: Versions, uid: string | undefined): string[] | undefined {
  const refs = uid && versions.revisions.get(uid)?.spec.artifactRefs;
  if (!refs?.length) return;
  const digests = new Set<string>();
  for (const ref of refs) {
    const digest = versions.artifacts.get(ref)?.spec.digest;
    if (!digest) return;
    digests.add(digest);
  }
  return [...digests].sort();
}

export function imageChange(versions: Versions, before: string | undefined, after: string) {
  const current = imageDigests(versions, before);
  const next = imageDigests(versions, after);
  if (!current || !next) return "unknown";
  return current.length === next.length && current.every((value, i) => value === next[i]) ? "same" : "changed";
}

/** New deployments respect the current image pin. Rollback resolves a historical revision directly. */
export function revisionIssue(versions: Versions, uid: string, pinned: string | undefined) {
  const revision = versions.revisions.get(uid);
  if (!revision) return "missingRevision";
  if (revision.status.phase !== "Ready") return "revisionNotReady";
  // readRevisionVector requires exactly one artifact for the revision.
  if (revision.spec.artifactRefs.length !== 1 || !validRef(revision.spec.artifactRefs[0])) return "invalidArtifacts";
  if (pinned === undefined) return;
  if (!validDigest(pinned)) return "invalidPin";
  const digest = imageDigests(versions, uid)?.[0];
  if (!digest) return "pinUnknown";
  if (digest !== pinned) return "pinMismatch";
  return;
}

/** Public fields only. The revision also carries secret version refs, which stay out of search and display. */
export function revisionFields(versions: Versions, uid: string): (string | undefined)[] {
  const revision = versions.revisions.get(uid);
  if (!revision) return [uid];
  const { sourceSha, specDigest, artifactRefs } = revision.spec;
  return [uid, revision.metadata.name, sourceSha, specDigest,
    ...artifactRefs.flatMap((ref) => [ref, versions.artifacts.get(ref)?.spec.digest])];
}
