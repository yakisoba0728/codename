import type { Application, Schemas } from "@/api/types";
import { isHealthPath, isRepository, portNumber } from "@/lib/cli";
import { registryPath, replicaLimit, selectableGroup } from "../sc02-projects/launch";
import type { AppDetail } from "./app";
import { hasRuntimeState, specification, type ApplicationPlan, type PlanPlacement } from "./plan";
import { declaredImage, validDigest, validRef } from "./versions";

export type Service = Schemas["ApplicationService"];
export type Registry = Schemas["RegistrySummary"];

export function editableHttp(service: Service) {
  return service.type === "web" && service.ports?.length === 1 && service.ports[0]?.protocol === "http";
}

export function movablePlacements(detail: AppDetail, targets: readonly PlanPlacement[]) {
  if (hasRuntimeState(detail)) return [];
  return targets.filter((p) => !p.scheduling?.serverRef && !detail.app.spec.services[p.service]?.volumes?.length);
}

export interface AppEdits {
  service: string;
  port: string;
  health: string;
  registry: string;
  pin: string;
  placement: string;
  group: string;
}

type Issue = "unsupported" | "gitBinding" | "invalidPin" | "invalidPlacements" | "unchanged" | "registryMissing" |
  "port" | "health" | "replicas";
type Value = string | number;
type Change = { field: "image" | "port" | "health" | "group"; before: Value; after: Value };
type Result = { issue: Issue } | { request: ApplicationPlan; changes: Change[] };

/** Copy only the branches edited here. Never reconstruct the full declaration
 * from the subset visible in the editor, or include it in a CLI preview. */
export function editApplication(detail: AppDetail, placements: readonly PlanPlacement[], registries: readonly Registry[], edits: AppEdits): Result {
  const { app } = detail;
  const { name, uid, generation } = app.metadata;
  const { service, port, health, registry, pin, placement, group } = edits;
  const spec: Application["spec"] = { ...app.spec };
  const git = spec.source?.git;
  // A Git URL is just a display claim. Only an existing source and a push
  // registry binding can be reused for an application declaration plan.
  if ((git && (!validRef(git.sourceRef) || !validRef(spec.build?.registryRef) || spec.source?.image !== undefined)) ||
      (!git && spec.build?.registryRef !== undefined) ||
      Object.values(spec.services).some((s) => s.build?.registryRef !== undefined)) return { issue: "gitBinding" };
  if (spec.release || Object.values(spec.services).some((s) => s.probes &&
      (!s.probes.readiness?.httpGet || !editableHttp(s) || s.probes.startup || s.probes.liveness))) return { issue: "unsupported" };
  const changes: Change[] = [];
  const source = declaredImage(spec.source?.image);
  if (spec.source?.image !== undefined && !source) return { issue: "invalidPin" };
  if (service) {
    const current = spec.services[service];
    const http = current?.ports?.[0];
    if (!current || !Object.hasOwn(spec.services, service) || !editableHttp(current) || !http) return { issue: "unsupported" };
    if (!portNumber(port)) return { issue: "port" };
    if (health && !isHealthPath(health)) return { issue: "health" };
    const next: Service = { ...current };
    if (Number(port) !== http.port) {
      next.ports = [{ ...http, port: Number(port) }];
      changes.push({ field: "port", before: http.port, after: Number(port) });
    }
    const oldProbe = current.probes?.readiness;
    const previous = oldProbe?.httpGet?.path ?? "";
    if (previous !== health) {
      if (health) {
        next.probes = { readiness: { interval: oldProbe?.interval ?? 10, timeout: oldProbe?.timeout ?? 3, httpGet: { path: health } } };
      } else {
        delete next.probes;
      }
      changes.push({ field: "health", before: previous, after: health });
    }
    spec.services = { ...spec.services, [service]: next };
  }
  if (registry || pin !== (source?.pin ?? "")) {
    if (!source || (pin && !validDigest(pin))) return { issue: "invalidPin" };
    const account = registries.find((row) => row.uid === registry);
    if (registry && (!validRef(registry) || !account || !isRepository(registryPath(account)))) return { issue: "registryMissing" };
    const repository = account ? registryPath(account) : source.name;
    const image = pin ? `${repository}@${pin}` : repository;
    if (image !== app.spec.source?.image) {
      changes.push({ field: "image", before: app.spec.source?.image ?? "", after: image });
      spec.source = { image };
    }
  }
  if (group) {
    const target = movablePlacements(detail, placements).find((p) => p.ref === placement);
    const destination = detail.groups.get(group);
    if (!target || !destination || destination.metadata.org !== app.metadata.org || !validRef(group) ||
        destination.metadata.uid !== group || !selectableGroup(destination)) return { issue: "invalidPlacements" };
    if (target.replicas > replicaLimit(destination)) return { issue: "replicas" };
    if (group !== target.groupRef) {
      spec.placements = spec.placements.map((p) => p.name === target.name ? { ...p, groupRef: group } : p);
      changes.push({ field: "group", before: target.groupRef, after: group });
    }
  }
  if (!changes.length) return { issue: "unchanged" };
  return {
    changes,
    request: {
      kind: "spec", body: specification(name, generation, spec),
      edits: [uid, service, port, health, registry, pin, placement, group],
    },
  };
}
