import type { Schemas } from "@/api/types";
import { isHealthPath, isRepository, isResourceName, portNumber, resourceId, type NewApp } from "@/lib/cli";
import { specification, validGeneration, type ApplicationPlan } from "../sc03-app/plan";
import { validDigest } from "../sc03-app/versions";
import type { EnvironmentPath, EnvironmentView } from "./environment";
import { selectableGroup, registryPath, replicaLimit, type LaunchOptions } from "./launch";

/** Mirror the one-service declaration used by app create. A zero base prevents
 * this flow from updating an existing app, even with an incomplete app list. */
export function newAppPlan(path: EnvironmentPath, view: EnvironmentView, options: LaunchOptions, form: NewApp) {
  const { project, environment, apps } = view;
  const { name, port, health, replicas, digest, group, registry } = form;
  if (![path.org, path.project, path.env].every(resourceId) || project.kind !== "Project" ||
      project.metadata.uid !== path.project || project.metadata.org !== path.org ||
      !validGeneration(project.metadata.generation) || !validGeneration(environment.metadata.generation) ||
      environment.kind !== "Environment" || environment.metadata.org !== path.org ||
      environment.metadata.project !== path.project || environment.metadata.uid !== path.env) return { error: "scope" } as const;
  if (!isResourceName(name)) return { error: "name" } as const;
  if (apps.items.some((app) => app.metadata.name === name)) return { error: "duplicate" } as const;
  if (!("id" in group) || !("id" in registry)) return { error: "prerequisites" } as const;
  const destination = options.groups.find(({ metadata }) => metadata.uid === group.id);
  if (!destination || !resourceId(group.id) || destination.kind !== "PlacementGroup" ||
      destination.metadata.org !== path.org || !selectableGroup(destination)) {
    return { error: "group" } as const;
  }
  const account = options.registries.find(({ uid }) => uid === registry.id);
  if (!account || !resourceId(registry.id) || !isRepository(form.repository) || registryPath(account) !== form.repository) {
    return { error: "registry" } as const;
  }
  if (!portNumber(port)) return { error: "port" } as const;
  if (health && !isHealthPath(health)) return { error: "health" } as const;
  if (!/^[1-9][0-9]{0,2}$/.test(replicas) || Number(replicas) > replicaLimit(destination)) return { error: "replicas" } as const;
  if (digest && !validDigest(digest)) return { error: "digest" } as const;

  const image = digest ? `${form.repository}@${digest}` : form.repository;
  const service: Schemas["ApplicationService"] = {
    type: "web", availability: "replicated", ports: [{ name: "http", port: Number(port), protocol: "http" }],
  };
  if (health) service.probes = { readiness: { httpGet: { path: health }, interval: 10, timeout: 3 } };
  const body = specification(name, 0, {
    source: { image }, services: { web: service },
    placements: [{ name: "default", service: "web", groupRef: group.id, replicas: Number(replicas) }],
  });
  const request: ApplicationPlan = {
    kind: "spec", body, edits: [registry.id, account.generation, image, group.id, port, replicas, health],
  };
  return { request, image };
}
