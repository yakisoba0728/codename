import type { ApiClient } from "@/api/client";
import { collectPages } from "@/api/paging";
import type { Application, Schemas } from "@/api/types";
import { isRepository, isResourceName, resourceId } from "@/lib/cli";
import { registryPath, uniqueChoices } from "../sc02-projects/launch";

export type Source = Schemas["GitHubSourceSummary"];
export type Registry = Schemas["RegistrySummary"];
export type GitIssue = "chooseSource" | "chooseRegistry" | "repositoryClaim" | "gitPath" | "gitTarget" | "gitProtected";

export interface GitFields {
  source: string;
  registry: string;
  repository: string;
  context: string;
  dockerfile: string;
  target: string;
}

const github = "https://github.com/";

export function validBranch(ref: string): boolean {
  if (typeof ref !== "string") return false;
  const name = ref.replace(/^refs\/heads\//, "");
  return name.length + "refs/heads/".length <= 255 && name !== "@" && !name.startsWith("-") &&
    !name.includes("..") && !name.endsWith(".") &&
    name.split("/").every((segment) => /^[a-zA-Z0-9_.-]+$/.test(segment) && !segment.startsWith(".") && !segment.endsWith(".lock"));
}

export function validRepositoryClaim(value: string): boolean {
  const parts = value.split("/");
  return parts.length === 2 && !value.toLowerCase().endsWith(".git") &&
    parts.every((part) => part !== "." && part !== ".." && /^[a-zA-Z0-9_.-]{1,100}$/.test(part));
}

export function repositoryClaim(url: string | undefined) {
  const name = typeof url === "string" && url.startsWith(github) ? url.slice(github.length) : "";
  return validRepositoryClaim(name) ? name : "";
}

export function treePath(value: string, context = false) {
  if (context && value === ".") return true;
  return typeof value === "string" && Array.from(value).length <= 512 &&
    new TextEncoder().encode(value).length <= (context ? 1024 : 512) &&
    !/[\\:\p{Cc}\p{Cs}]/u.test(value) &&
    value.split("/").every((part) => !!part && part !== "." && part !== ".." && part.toLowerCase() !== ".git");
}

const validTarget = (target: string) => /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$/.test(target);

export function gitFields(spec?: Application["spec"]): GitFields {
  const git = spec?.source?.git;
  const build = spec?.build;
  return {
    source: resourceId(git?.sourceRef) ? git.sourceRef : "",
    registry: resourceId(build?.registryRef) ? build.registryRef : "",
    repository: repositoryClaim(git?.url),
    context: git?.context && treePath(git.context, true) ? git.context : ".",
    dockerfile: build?.dockerfile && treePath(build.dockerfile) ? build.dockerfile : "Dockerfile",
    target: build?.target && validTarget(build.target) ? build.target : "",
  };
}

function usableSource(source: Source) {
  const { approvedBranch: branch, generation, repositoryId } = source;
  return isResourceName(source.name) && (generation === undefined || Number.isSafeInteger(generation) && generation > 0) &&
    typeof repositoryId === "string" && /^[1-9][0-9]{0,18}$/.test(repositoryId) && BigInt(repositoryId) <= 9223372036854775807n &&
    branch?.untrusted === true && branch.truncated === false && validBranch(branch.text);
}

export async function loadSources(client: ApiClient, orgId: string, signal: AbortSignal) {
  const list = await collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/sources", {
    path: { orgId }, query: { pageSize: 100, pageToken }, signal,
  }), 3);
  // GitHubSourceSummary is bound to the organization by the request path.
  return uniqueChoices(list, (row) => row.uid, usableSource);
}

export async function loadBuildPools(client: ApiClient, orgId: string, signal: AbortSignal) {
  const list = await collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/build-pools", {
    path: { orgId }, query: { pageSize: 100, pageToken }, signal,
  }), 3);
  // Registered pools are Pending until a build is scheduled.
  return uniqueChoices(list, (row) => row.metadata.uid, ({ kind, metadata, spec, status }) =>
    kind === "BuildPool" && metadata.org === orgId && isResourceName(metadata.name) &&
    Number.isSafeInteger(metadata.generation) && metadata.generation > 0 &&
    (status.phase === "Ready" || status.phase === "Pending") &&
    (spec.architecture === "amd64" || spec.architecture === "arm64") &&
    Number.isInteger(spec.maxConcurrent) && spec.maxConcurrent >= 1 && spec.maxConcurrent <= 32 &&
    Array.isArray(spec.serverRefs) && spec.serverRefs.length > 0 && spec.serverRefs.length <= 32 &&
    spec.serverRefs.every(resourceId) && new Set(spec.serverRefs).size === spec.serverRefs.length);
}

export interface GitSelection {
  fields: GitFields;
  sources: readonly Source[];
}

type Build = Schemas["DockerfileBuild"];
type ResolvedGit = {
  source: { git: Schemas["GitSource"] };
  build: Build;
  identity: (string | number | undefined)[];
} | { issue: GitIssue };

/** The server resolves the repository by source UID and verifies this display
 * claim before building. A buildPoolRef belongs exclusively in DeployPlan.git. */
export function resolveGit({ fields, sources }: GitSelection, registries: readonly Registry[], current?: Application["spec"]): ResolvedGit {
  const { source, registry, repository, context, dockerfile, target } = fields;
  const account = sources.find((s) => s.uid === source);
  const output = registries.find((r) => r.uid === registry);
  if (!resourceId(source) || !account || !usableSource(account)) return { issue: "chooseSource" };
  if (!resourceId(registry) || !output || !isRepository(registryPath(output)) ||
      (output.generation !== undefined && (!Number.isSafeInteger(output.generation) || output.generation <= 0))) return { issue: "chooseRegistry" };
  if (!validRepositoryClaim(repository)) return { issue: "repositoryClaim" };
  if (!treePath(context, true) || !treePath(dockerfile)) return { issue: "gitPath" };
  if (target && !validTarget(target)) return { issue: "gitTarget" };
  const previous = current?.source?.git;
  const oldBuild = current?.build;
  const url = github + repository;
  const approved = account.approvedBranch.text;
  const ref = previous && previous.sourceRef === source && validBranch(previous.ref) &&
    previous.ref.replace(/^refs\/heads\//, "") === approved.replace(/^refs\/heads\//, "") ? previous.ref : approved;
  // Never move existing build materials to another source or output account.
  if ((oldBuild?.secrets?.length || Object.keys(oldBuild?.args ?? {}).length) &&
      (previous?.sourceRef !== source || previous.url !== url || oldBuild?.registryRef !== registry)) return { issue: "gitProtected" };
  if (oldBuild?.secrets?.length && (previous?.ref !== ref || (previous.context || ".") !== context ||
      (oldBuild.dockerfile || "Dockerfile") !== dockerfile || (oldBuild.target ?? "") !== target)) return { issue: "gitProtected" };
  if ((current?.source && Object.keys(current.source).some((key) => !["image", "git"].includes(key))) ||
      (previous && (!repositoryClaim(previous.url) || !validBranch(previous.ref))) ||
      (oldBuild && oldBuild.strategy !== "dockerfile") ||
      (oldBuild?.target && !validTarget(oldBuild.target)) || (oldBuild?.dockerfile && !treePath(oldBuild.dockerfile)) ||
      (previous?.context && !treePath(previous.context, true))) return { issue: "gitProtected" };
  const build: Build = { ...oldBuild, strategy: "dockerfile", registryRef: registry };
  const git: Schemas["GitSource"] = { ...previous, sourceRef: source, ref, url };
  // Preserve omitted defaults when editing unrelated fields.
  const original = gitFields(current);
  if (!oldBuild || original.dockerfile !== dockerfile) build.dockerfile = dockerfile;
  if (!previous || original.context !== context) git.context = context;
  if (target !== original.target) {
    if (target) build.target = target;
    else delete build.target;
  }
  return {
    source: { git },
    build, identity: [source, account.generation, registry, output.generation, ref, repository, context, dockerfile, target],
  };
}
