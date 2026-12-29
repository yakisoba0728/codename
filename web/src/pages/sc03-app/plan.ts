import type { ApiClient } from "@/api/client";
import { ApiError } from "@/api/errors";
import type { Application, ChangePlan, Placement, Schemas } from "@/api/types";
import type { WriteOptions } from "@/hooks/usePlanAction";
import { isResourceName, resourceId } from "@/lib/cli";
import type { AppDetail, AppScope, EnvScope, PlacementRow } from "./app";
import { matchesApplication } from "./versions";

type AppOperation =
  | { kind: "deploy"; body: Schemas["DeployPlan"] }
  | { kind: "artifact"; body: Schemas["ArtifactPlan"] }
  | { kind: "scale"; body: Schemas["ScalePlan"] }
  | { kind: "restart"; body: Schemas["RestartPlan"] }
  | { kind: "rollback"; body: Schemas["RollbackPlan"] }
  | { kind: "archive"; body: Schemas["BaseGeneration"] };

/** Replacing a declaration must preserve the original environment and build
 * fields. Only public editor inputs belong in the idempotency identity. */
export type ApplicationPlan = (AppOperation & { appId: string }) | {
  kind: "spec";
  body: Schemas["SpecPlan"];
  edits: readonly (string | number | undefined)[];
};

export function specification(name: string, generation: number, spec: Application["spec"]): Schemas["SpecPlan"] {
  return {
    documents: [{ apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name }, spec }],
    baseGenerations: { [`Application/${name}`]: generation },
  };
}

function envPath({ org, project, env }: EnvScope) {
  return { orgId: org, projectId: project, environmentId: env };
}

export function planIdentity(scope: EnvScope, plan: ApplicationPlan): string {
  const inputs = plan.kind === "spec" ? [plan.body.baseGenerations, plan.edits] : [plan.appId, plan.body];
  return JSON.stringify([plan.kind, envPath(scope), ...inputs]);
}

function post(client: ApiClient, scope: EnvScope, plan: ApplicationPlan, options: WriteOptions) {
  if (plan.kind === "spec") {
    return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan",
      { path: envPath(scope), body: plan.body, ...options });
  }
  const path = { ...envPath(scope), appId: plan.appId };
  switch (plan.kind) {
    case "deploy":
      return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/plan",
        { path, body: plan.body, ...options });
    case "artifact":
      return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/artifacts/plan",
        { path, body: plan.body, ...options });
    case "scale":
      return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/scale/plan",
        { path, body: plan.body, ...options });
    case "restart":
      return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/restart/plan",
        { path, body: plan.body, ...options });
    case "rollback":
      return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/rollback/plan",
        { path, body: plan.body, ...options });
    case "archive":
      return client.post("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/delete/plan",
        { path, body: plan.body, ...options });
  }
}

export async function createApplicationPlan(
  client: ApiClient, scope: EnvScope, request: ApplicationPlan, options: WriteOptions,
): Promise<ChangePlan> {
  const created = await post(client, scope, request, options);
  const meta = created?.metadata;
  const subject = created?.spec?.subjectRef;
  // planSpecApply has the environment as subject; baseGenerations in the
  // request are per declaration, distinct from the environment generation.
  const target = request.kind === "spec"
    ? subject?.kind === "Environment" && subject.uid === scope.env && validGeneration(created.status?.baseGeneration)
    : subject?.kind === "Application" && subject.uid === request.appId &&
      created.status?.baseGeneration === request.body.baseGeneration;
  if (!target || meta?.org !== scope.org || meta.project !== scope.project || meta.environment !== scope.env) {
    throw new ApiError("protocol", 201, "Unexpected application plan scope");
  }
  return created;
}

export function validGeneration(value: number): boolean {
  return Number.isSafeInteger(value) && value > 0;
}

export function applicationIssue(app: Application, scope: AppScope) {
  if (!matchesApplication(app, scope) || !isResourceName(app.metadata.name)) return "scopeMismatch";
  if (!validGeneration(app.metadata.generation)) return "invalidGeneration";
  return;
}

export type PlanPlacement = Placement & { ref: string; state?: PlacementRow };

/** No name guessing or partial joins. A broken mapping must never widen an
 * explicit deployment selection to the default (every placement). */
export function planPlacements(app: Application, rows: readonly PlacementRow[]): PlanPlacement[] | undefined {
  const refs = new Map<string, string>();
  const ids = new Set<string>();
  for (const { name, placementRef } of app.status.placements ?? []) {
    if (!resourceId(placementRef) || refs.has(name) || ids.has(placementRef.toLowerCase())) return;
    refs.set(name, placementRef);
    ids.add(placementRef.toLowerCase());
  }
  if (refs.size !== app.spec.placements.length) return;
  const states = new Map(rows.map((row) => [row.ref, row]));
  const targets: PlanPlacement[] = [];
  for (const declaration of app.spec.placements) {
    const { name, service, groupRef, replicas } = declaration;
    const ref = refs.get(name);
    const spec = app.spec.services[service];
    if (!ref || !isResourceName(name) || !isResourceName(service) || !Object.hasOwn(app.spec.services, service) ||
        !spec || !resourceId(groupRef) || !Number.isSafeInteger(replicas) || replicas < 0 || replicas > 100 ||
        (spec.availability !== "replicated" && replicas > 1)) return;
    refs.delete(name);
    targets.push({ ...declaration, ref, state: states.get(ref) });
  }
  return targets;
}

export function hasRuntimeState(detail: AppDetail) {
  return detail.releases.items.length > 0 || !!detail.assignments?.items.length;
}

export function scalableTargets(detail: AppDetail, placements: readonly PlanPlacement[]) {
  if (!hasRuntimeState(detail)) return placements;
  return placements.filter(({ service, scheduling, state }) => {
    const spec = detail.app.spec.services[service];
    return spec?.availability === "replicated" && !spec.volumes?.length && !scheduling?.serverRef &&
      resourceId(state?.activeRevision);
  });
}

/** Docker may retain higher numbered assignments after a failed shrink.
 * A new plan with the same desired count then retries only the removals. */
export function canRetryShrink(target: PlanPlacement, detail: AppDetail) {
  const slots = target.state?.assignments.map(({ spec }) => spec.slot) ?? [];
  return detail.assignments?.complete === true && detail.groups.get(target.groupRef)?.spec.runtime === "docker" &&
    target.replicas > 0 && slots.length > target.replicas && new Set(slots).size === slots.length &&
    slots.every((slot) => Number.isSafeInteger(slot) && slot > 0 && slot <= 32) &&
    slots.filter((slot) => slot <= target.replicas).length === target.replicas;
}
