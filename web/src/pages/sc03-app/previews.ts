import { validId } from "@/api/changes";
import type { Application, Schemas } from "@/api/types";
import type { AppScope } from "./app";
import { applicationIssue } from "./plan";

export type PreviewSettings = Schemas["PreviewGroupSpec"];
type Limits = Pick<PreviewSettings, "runtimeKeys" | "autoDeploy" | "ttlSeconds" | "maxActive" | "placementGroupRef" | "variablesEnvironmentRef">;

export function validPreviewKeys(keys: readonly string[]) {
  const names = new Set(keys);
  return keys.length <= 64 && names.size === keys.length &&
    keys.every((key) => /^[A-Z_][A-Z0-9_]{0,63}$/.test(key) && !names.has(`${key}_FILE`));
}

export function supportsPreviews({ metadata, spec, status }: Application) {
  const git = spec.source?.git;
  const placement = spec.placements[0];
  const service = placement && spec.services[placement.service];
  return metadata.name.length <= 41 && validId(git?.sourceRef) && !spec.source?.image &&
    (!status.previewGroup || status.previewGroup.spec.sourceRef === git.sourceRef) &&
    spec.build?.strategy === "dockerfile" && validId(spec.build.registryRef) && !spec.build.secrets?.length &&
    Object.keys(spec.services).length === 1 && spec.placements.length === 1 && service?.type === "web" &&
    service.availability === "replicated" && !service.image && !service.build && !service.volumes?.length &&
    service.ports?.length === 1 && service.ports[0]?.protocol === "http";
}

// A pause persists the last reviewed references even if their grants have
// expired. Never copy the application, build arguments or runtime variables.
export function previewPlan(app: Application, scope: AppScope, limits: Limits | "pause"): Schemas["SpecPlan"] | undefined {
  const { metadata, status } = app;
  const group = status.previewGroup;
  if (applicationIssue(app, scope) || (group && (!validId(group.uid) || !Number.isSafeInteger(group.generation) ||
      group.generation < 1 || group.spec.applicationRef !== scope.app))) return;
  let spec: PreviewSettings;
  if (limits === "pause") {
    if (!group?.spec.enabled) return;
    spec = { ...group.spec, enabled: false, autoDeploy: false };
  } else {
    const sourceRef = app.spec.source?.git?.sourceRef;
    if (!supportsPreviews(app) || !sourceRef) return;
    const { ttlSeconds, maxActive, placementGroupRef, variablesEnvironmentRef } = limits;
    const keys = limits.runtimeKeys ?? [];
    if (!validPreviewKeys(keys) || (keys.length && !limits.autoDeploy)) return;
    if (!validId(placementGroupRef) || !validId(variablesEnvironmentRef) || variablesEnvironmentRef === scope.env ||
        app.spec.placements.some((p) => p.groupRef === placementGroupRef) || !Number.isSafeInteger(ttlSeconds) ||
        ttlSeconds < 3600 || ttlSeconds > 2592000 || !Number.isSafeInteger(maxActive) || maxActive < 1 || maxActive > 100 ||
        (group && group.candidates.filter((c) => c.phase === "active").length > maxActive)) return;
    if (group?.spec.enabled && (Boolean(group.spec.autoDeploy) !== Boolean(limits.autoDeploy) || group.spec.placementGroupRef !== placementGroupRef ||
        group.spec.variablesEnvironmentRef !== variablesEnvironmentRef || keys.join(",") !== (group.spec.runtimeKeys ?? []).join(",") ||
        (group.spec.ttlSeconds === ttlSeconds && group.spec.maxActive === maxActive))) return;
    spec = { applicationRef: scope.app, sourceRef, placementGroupRef, variablesEnvironmentRef, ttlSeconds, maxActive, enabled: true,
      ...(limits.autoDeploy ? { autoDeploy: true } : {}), ...(keys.length ? { runtimeKeys: keys } : {}) };
  }
  return {
    documents: [{ apiVersion: "codename.example/v1alpha1", kind: "PreviewGroup", metadata: { name: metadata.name }, spec }],
    baseGenerations: { [`PreviewGroup/${metadata.name}`]: group?.generation ?? 0 },
  };
}
