// Synthetic operations, releases, routes, apps and log records for the SC-05
// and SC-06 tests, shaped by the generated types.
import type { Schemas } from "../src/api/types";

type S = Schemas;
const T0 = "2026-12-15T00:00:00Z";

export const ORG = "00000000-0000-4000-8000-0000000000a1";
export const PROJECT = "00000000-0000-4000-8000-000000000301";
export const ENV = "00000000-0000-4000-8000-000000000401";
export const APP = "00000000-0000-4000-8000-000000000502";
export const OP = "00000000-0000-4000-8000-000000000801";
export const PLAN = "00000000-0000-4000-8000-000000000901";
export const RELEASE = "00000000-0000-4000-8000-000000000704";
export const REV_NEW = "00000000-0000-4000-8000-000000000615";
export const REV_OLD = "00000000-0000-4000-8000-000000000614";

export const APP_PATH = `/api/v1/organizations/${ORG}/projects/${PROJECT}/environments/${ENV}/applications/${APP}`;
export const OP_PATH = `/api/v1/operations/${OP}`;

export function operation(
  overrides: {
    uid?: string;
    name?: string;
    type?: string;
    phase?: S["OperationPhase"];
    subject?: S["SubjectRef"];
    status?: Partial<S["OperationStatus"]>;
    planRef?: string;
    createdAt?: string;
    updatedAt?: string;
  } = {},
): S["Operation"] {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Operation",
    metadata: {
      uid: overrides.uid ?? OP,
      name: overrides.name ?? "deploy-api-r15",
      generation: 1,
      resourceVersion: "1",
      createdAt: overrides.createdAt ?? T0,
      updatedAt: overrides.updatedAt ?? "2026-12-15T00:05:00Z",
      org: ORG,
      project: PROJECT,
      environment: ENV,
    },
    spec: {
      type: overrides.type ?? "deploy",
      subjectRef: overrides.subject ?? { kind: "Application", uid: APP },
      ...(overrides.planRef ? { planRef: overrides.planRef } : {}),
    },
    status: {
      phase: overrides.phase ?? "Succeeded",
      observedGeneration: 1,
      conditions: [],
      ...overrides.status,
    },
  };
}

export function release(targets: S["ReleaseEndpoint"][], placements: S["ReleasePlacementState"][] = []): S["Release"] {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Release",
    metadata: {
      uid: RELEASE,
      name: "api-r15",
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
      org: ORG,
      project: PROJECT,
      environment: ENV,
    },
    spec: { revisionRef: REV_NEW, placementRefs: [] },
    status: { phase: "Progressing", observedGeneration: 1, conditions: [], targets, placements },
  };
}

export function endpoint(
  targetRef: string,
  revisionRef: string,
  overrides: Partial<S["ReleaseEndpoint"]> = {},
): S["ReleaseEndpoint"] {
  return { targetRef, revisionRef, ready: true, serving: true, phase: "Ready", observedAt: T0, ...overrides };
}

export function route(host: string, phase: S["Route"]["status"]["phase"], lastProbeAt?: string): S["Route"] {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Route",
    metadata: {
      uid: "00000000-0000-4000-8000-0000000000f1",
      name: "api",
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
      org: ORG,
      project: PROJECT,
      environment: ENV,
    },
    spec: {
      host,
      applicationRef: APP,
      service: "api",
      port: "http",
      exposure: { mode: "edge" },
      dns: { mode: "manual" },
      routing: { mode: "single", groupRefs: [] },
    },
    status: { phase, observedGeneration: 1, conditions: [], ...(lastProbeAt ? { lastProbeAt } : {}) },
  } as S["Route"];
}

export function app(services: string[] = ["api", "worker"]): S["Application"] {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Application",
    metadata: {
      uid: APP,
      name: "api",
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
      org: ORG,
      project: PROJECT,
      environment: ENV,
    },
    spec: {
      services: Object.fromEntries(services.map((name) => [name, { type: "web", availability: "replicated" }])),
      placements: [],
    },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  } as S["Application"];
}

export const progress = (cursor: string, phase: S["OperationPhase"], at: string, step?: number): S["ProgressRecord"] => ({
  kind: "progress",
  cursor,
  at,
  phase,
  operationRef: OP,
  ...(step === undefined ? {} : { step }),
});

export const logRecord = (
  cursor: string,
  at: string,
  text: string,
  extra: { service?: string; truncated?: boolean } = {},
): S["LogRecord"] => ({
  kind: "log",
  cursor,
  at,
  entry: { untrusted: true, source: "app", text, truncated: extra.truncated ?? false },
  ...(extra.service ? { service: extra.service } : {}),
  stream: "runtime",
});

export const gapRecord = (cursor: string, at: string, reason: S["GapRecord"]["reason"] = "upstream-gap"): S["GapRecord"] => ({
  kind: "gap",
  cursor,
  at,
  reason,
});

export const endRecord = (reason: S["StreamEnd"]["reason"], extra: Partial<S["StreamEnd"]> = {}): S["StreamEnd"] => ({
  kind: "end",
  at: "2026-12-15T00:10:00Z",
  reason,
  ...extra,
});

/** One NDJSON line. */
export const line = (record: unknown): string => `${JSON.stringify(record)}\n`;
