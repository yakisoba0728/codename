import type { Schemas } from "@/api/types";
import { isRepository, isResourceName, resourceId, type NewApp } from "@/lib/cli";
import { resolveGit, type GitSelection } from "../sc03-app/gitSource";
import { specification, validGeneration, type ApplicationPlan } from "../sc03-app/plan";
import { updateService, type Service, type ServiceSettings } from "../sc03-app/serviceSettings";
import { validDigest } from "../sc03-app/versions";
import type { EnvironmentPath, EnvironmentView } from "./environment";
import { selectableGroup, registryPath, replicaLimit, type LaunchOptions } from "./launch";

export const presets = ["web", "static", "api", "worker"] as const;
export type Preset = typeof presets[number];

/** Presets change service settings only. They never supply an image, command
 * or network binding. Even an unrouted worker needs one internal port. */
export function presetService(preset: Preset): Service {
  const worker = preset === "worker";
  const protocol = worker ? "tcp" : "http";
  const port = worker ? 9000 : preset === "static" ? 80 : 8080;
  const service: Service = {
    type: worker ? "worker" : "web", availability: "replicated", ports: [{ name: protocol, port, protocol }],
  };
  if (preset === "static" || preset === "api") {
    service.probes = { readiness: { httpGet: { path: preset === "static" ? "/" : "/healthz" }, interval: 10, timeout: 3 } };
  }
  return service;
}

interface Settings {
  preset: Preset;
  fields: ServiceSettings;
  revision: number;
  git?: GitSelection;
}

/** A zero base prevents updating an existing app with an incomplete app list. */
export function newAppPlan(path: EnvironmentPath, view: EnvironmentView, options: LaunchOptions, form: NewApp, settings: Settings) {
  const { project, environment, apps } = view;
  const { name, replicas, digest, group, registry } = form;
  const { preset, fields, git } = settings;
  if (![path.org, path.project, path.env].every(resourceId) || project.kind !== "Project" ||
      project.metadata.uid !== path.project || project.metadata.org !== path.org ||
      !validGeneration(project.metadata.generation) || !validGeneration(environment.metadata.generation) ||
      environment.kind !== "Environment" || environment.metadata.org !== path.org ||
      environment.metadata.project !== path.project || environment.metadata.uid !== path.env) return { error: "scope" } as const;
  if (!isResourceName(name)) return { error: "name" } as const;
  if (apps.items.some((app) => app.metadata.name === name)) return { error: "duplicate" } as const;
  if (!("id" in group)) return { error: "prerequisites" } as const;
  const destination = options.groups.find(({ metadata }) => metadata.uid === group.id);
  if (!destination || !resourceId(group.id) || destination.kind !== "PlacementGroup" ||
      destination.metadata.org !== path.org || !validGeneration(destination.metadata.generation) || !selectableGroup(destination)) {
    return { error: "group" } as const;
  }
  if (!/^[1-9][0-9]{0,2}$/.test(replicas) || Number(replicas) > replicaLimit(destination)) return { error: "replicas" } as const;
  const result = updateService(presetService(preset), fields, destination.spec.runtime === "docker");
  if ("issue" in result) return { error: result.issue } as const;
  const service = preset === "worker" || preset === "api" ? preset : "web";
  const spec: Schemas["ApplicationSpec"] = {
    services: { [service]: result.service },
    placements: [{ name: "default", service, groupRef: group.id, replicas: Number(replicas) }],
  };
  const edits: (string | number | undefined)[] = [preset, group.id, replicas, settings.revision];
  let description: string;
  if (git) {
    const resolved = resolveGit(git, options.registries);
    if ("issue" in resolved) return { error: resolved.issue } as const;
    spec.source = resolved.source;
    spec.build = resolved.build;
    description = git.fields.repository + " · " + resolved.source.git.ref + " · " + git.fields.dockerfile;
    edits.push("git", ...resolved.identity);
  } else {
    if (!("id" in registry)) return { error: "prerequisites" } as const;
    const account = options.registries.find(({ uid }) => uid === registry.id);
    if (!account || !resourceId(registry.id) || !isRepository(form.repository) || registryPath(account) !== form.repository ||
        (account.generation !== undefined && !validGeneration(account.generation))) {
      return { error: "registry" } as const;
    }
    if (digest && !validDigest(digest)) return { error: "digest" } as const;
    description = digest ? `${form.repository}@${digest}` : form.repository;
    spec.source = { image: description };
    edits.push("image", registry.id, account.generation, description);
  }
  const request: ApplicationPlan = { kind: "spec", body: specification(name, 0, spec), edits };
  return { request, description, service };
}
