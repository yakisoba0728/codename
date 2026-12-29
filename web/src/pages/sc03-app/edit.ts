import type { Application } from "@/api/types";
import { isRepository, isResourceName } from "@/lib/cli";
import { registryPath, replicaLimit, selectableGroup } from "../sc02-projects/launch";
import type { AppDetail } from "./app";
import { gitFields, repositoryClaim, resolveGit, treePath, validBranch, type GitIssue, type GitSelection, type Registry } from "./gitSource";
import { hasRuntimeState, specification, type ApplicationPlan, type PlanPlacement } from "./plan";
import { supportedProbe, updateService, type ServiceChange, type ServiceIssue, type ServiceSettings } from "./serviceSettings";
import { declaredImage, validDigest, validRef } from "./versions";

export function movablePlacements(detail: AppDetail, targets: readonly PlanPlacement[]) {
  if (hasRuntimeState(detail)) return [];
  return targets.filter((p) => !p.scheduling?.serverRef && !detail.app.spec.services[p.service]?.volumes?.length);
}

/** The runtime is a property of every destination, including any proposed move. */
export function dockerService(detail: AppDetail, name: string, move?: string, group?: string) {
  const destinations = detail.app.spec.placements.filter((p) => p.service === name);
  return destinations.length > 0 && destinations.every((p) => {
    const id = p.name === move && group ? group : p.groupRef;
    const destination = detail.groups.get(id);
    return destination?.metadata.org === detail.app.metadata.org && destination.metadata.uid === id &&
      destination.spec.runtime === "docker";
  });
}

export interface AppEdits {
  registry: string;
  pin: string;
  placement: string;
  group: string;
  git?: GitSelection;
  services: ReadonlyMap<string, ServiceSettings>;
  revision: number;
}

type Issue = "gitBinding" | "invalidPin" | "invalidPlacements" | "unchanged" | "registryMissing" | "replicas" | ServiceIssue | GitIssue;
type Change = Omit<ServiceChange, "field"> & {
  field: ServiceChange["field"] | "image" | "group" | "connection" | "repository" | "branch" | "context" | "dockerfile" | "target" | "output";
  service?: string;
};
type Result = { issue: Issue; service?: string } | { request: ApplicationPlan; changes: Change[] };

/** Copy only the branches edited here. Never reconstruct the full declaration
 * from the subset visible in the editor, or include it in a CLI preview. */
export function editApplication(detail: AppDetail, placements: readonly PlanPlacement[], registries: readonly Registry[], edits: AppEdits): Result {
  const { app } = detail;
  const { name, uid, generation } = app.metadata;
  const { registry, pin, placement, group, services, revision } = edits;
  const spec: Application["spec"] = { ...app.spec };
  const git = spec.source?.git;
  const allServices = Object.values(spec.services);
  if ((git && spec.source?.image !== undefined) ||
      (!edits.git && (git ? !validRef(git.sourceRef) || !validRef(spec.build?.registryRef) : spec.build?.registryRef !== undefined)) ||
      allServices.some((s) => s.build?.registryRef !== undefined)) return { issue: "gitBinding" };
  if (git && (!repositoryClaim(git.url) || !validBranch(git.ref) || (git.context && !treePath(git.context, true)))) {
    return { issue: "gitProtected" };
  }
  if (spec.release || allServices.some((s) => !supportedProbe(s))) return { issue: "unsupported" };
  const changes: Change[] = [];
  const identity: (string | number | undefined)[] = [uid, placement, group, revision];
  const source = declaredImage(spec.source?.image);
  if (spec.source?.image !== undefined && !source) return { issue: "invalidPin" };
  if (edits.git) {
    const resolved = resolveGit(edits.git, registries, spec);
    if ("issue" in resolved) return resolved;
    const current = gitFields(spec);
    const next = edits.git.fields;
    const before = git?.ref && validBranch(git.ref) ? git.ref : "";
    const after = resolved.source.git.ref;
    if (source) changes.push({ field: "image", before: spec.source?.image ?? "", after: "" });
    if (current.source !== next.source) changes.push({ field: "connection", before: current.source, after: next.source });
    if (current.registry !== next.registry) changes.push({ field: "output", before: current.registry, after: next.registry });
    if (before !== after) changes.push({ field: "branch", before, after });
    for (const field of ["repository", "context", "dockerfile", "target"] as const) {
      if (!git || current[field] !== next[field]) {
        if (next[field] || git) changes.push({ field, before: git ? current[field] : "", after: next[field] });
      }
    }
    if (changes.length) {
      spec.source = resolved.source;
      spec.build = resolved.build;
    }
    identity.push("git", ...resolved.identity);
  } else if (registry || pin !== (source?.pin ?? "")) {
    if (!source || (pin && !validDigest(pin))) return { issue: "invalidPin" };
    const account = registries.find((row) => row.uid === registry);
    if (registry && (!validRef(registry) || !account || !isRepository(registryPath(account)))) return { issue: "registryMissing" };
    const repository = account ? registryPath(account) : source.name;
    const image = pin ? `${repository}@${pin}` : repository;
    if (image !== app.spec.source?.image) {
      changes.push({ field: "image", before: app.spec.source?.image ?? "", after: image });
      spec.source = { ...spec.source, image };
    }
    identity.push("image", registry, account?.generation, pin);
  }
  const target = movablePlacements(detail, placements).find((p) => p.ref === placement);
  if (group) {
    const destination = detail.groups.get(group);
    if (!target || !destination || destination.metadata.org !== app.metadata.org || !validRef(group) ||
        destination.metadata.uid !== group || !selectableGroup(destination)) return { issue: "invalidPlacements" };
    if (target.replicas > replicaLimit(destination)) return { issue: "replicas" };
    if (group !== target.groupRef) {
      spec.placements = spec.placements.map((p) => p.name === target.name ? { ...p, groupRef: group } : p);
      changes.push({ field: "group", before: target.groupRef, after: group });
    }
  }
  for (const [key, values] of services) {
    const current = spec.services[key];
    if (!isResourceName(key) || !Object.hasOwn(spec.services, key) || !current) return { issue: "unsupported" };
    const result = updateService(current, values, dockerService(detail, key, target?.name, group));
    if ("issue" in result) return { issue: result.issue, service: key };
    if (result.changes.length) {
      spec.services = { ...spec.services, [key]: result.service };
      changes.push(...result.changes.map((change) => ({ ...change, service: key })));
    }
  }
  if (!changes.length) return { issue: "unchanged" };
  return { changes, request: { kind: "spec", body: specification(name, generation, spec), edits: identity } };
}
