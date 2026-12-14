// Synthetic SC-03 objects shaped by the generated types, for the page and helper tests.
import type { Application, Assignment, Release, Revision, Target } from "../../api/types";

const T0 = "2026-12-14T00:00:00Z";
export const ORG = "00000000-0000-4000-8000-0000000000a1";
export const PROJECT = "00000000-0000-4000-8000-000000000301";
export const ENV = "00000000-0000-4000-8000-000000000401";
export const APP = "00000000-0000-4000-8000-000000000502";
export const SCOPE = { org: ORG, project: PROJECT, env: ENV, app: APP };
export const ENV_PATH = `/api/v1/organizations/${ORG}/projects/${PROJECT}/environments/${ENV}`;
export const APP_PATH = `${ENV_PATH}/applications/${APP}`;

const meta = (uid: string, name: string, createdAt = T0) => ({
  uid,
  name,
  generation: 3,
  resourceVersion: "1",
  createdAt,
  updatedAt: createdAt,
  org: ORG,
  project: PROJECT,
  environment: ENV,
});

export const PLACEMENT_API = "00000000-0000-4000-8000-0000000000d1";
export const PLACEMENT_WORKER = "00000000-0000-4000-8000-0000000000d2";
export const REV_OLD = "00000000-0000-4000-8000-000000000601";
export const REV_NEW = "00000000-0000-4000-8000-000000000602";
export const SERVER = "00000000-0000-4000-8000-000000000101";
export const TARGET = "00000000-0000-4000-8000-0000000000b1";

export function application(overrides: Partial<Application["status"]> = {}, spec: Partial<Application["spec"]> = {}): Application {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Application",
    metadata: meta(APP, "api"),
    spec: {
      source: { git: { url: "https://github.com/acme/api", ref: "main", context: "." } },
      build: { strategy: "dockerfile", dockerfile: "Dockerfile" },
      services: {
        api: {
          type: "web",
          availability: "replicated",
          ports: [{ name: "http", port: 8080, protocol: "http" }],
          probes: { readiness: { httpGet: { path: "/healthz" }, interval: 5, timeout: 2 } },
          env: { MODE: "prod", DB: { secretRef: "00000000-0000-4000-8000-0000000000f4" } },
        },
        worker: { type: "worker", availability: "replicated" },
      },
      placements: [
        { name: "api-seoul", service: "api", groupRef: "00000000-0000-4000-8000-0000000000c1", replicas: 2 },
        { name: "worker-seoul", service: "worker", groupRef: "00000000-0000-4000-8000-0000000000c1", replicas: 1 },
      ],
      ...spec,
    },
    status: {
      phase: "Degraded",
      observedGeneration: 3,
      conditions: [
        { type: "Available", status: "False", reason: "ReplicaUnhealthy", message: "<b>1/2</b> ready", lastTransitionTime: T0 },
      ],
      services: [
        { name: "api", readyReplicas: 1, observedAt: T0, restarts: 7, lastExitCode: 137, oomKilled: true },
        { name: "worker", readyReplicas: 1, observedAt: T0 },
      ],
      ...overrides,
    },
  };
}

export function revision(uid: string, name: string, createdAt = T0): Revision {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Revision",
    metadata: meta(uid, name, createdAt),
    spec: { applicationRef: APP, sourceSha: "abcdef1234567890abcdef1234567890abcdef12", artifactRefs: ["00000000-0000-4000-8000-0000000000e1"], specDigest: "sha256:0123456789abcdef" },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

export function release(
  uid: string,
  name: string,
  revisionRef: string,
  createdAt: string,
  status: Partial<Release["status"]> = {},
): Release {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Release",
    metadata: meta(uid, name, createdAt),
    spec: { revisionRef, placementRefs: [PLACEMENT_API, PLACEMENT_WORKER] },
    status: { phase: "Progressing", observedGeneration: 1, conditions: [], ...status },
  };
}

export const RELEASE_NEW = "00000000-0000-4000-8000-000000000702";
export const RELEASE_OLD = "00000000-0000-4000-8000-000000000701";

export const newRelease = (status: Partial<Release["status"]> = {}) =>
  release(RELEASE_NEW, "api-r2", REV_NEW, "2026-12-14T02:00:00Z", {
    placements: [
      { placementRef: PLACEMENT_API, activeRevision: REV_NEW, lastHealthyRevision: REV_OLD },
      { placementRef: PLACEMENT_WORKER, activeRevision: REV_NEW, lastHealthyRevision: REV_NEW },
    ],
    targets: [{ targetRef: TARGET, ready: true, phase: "Shift", serving: true, revisionRef: REV_NEW, observedAt: T0 }],
    ...status,
  });
export const oldRelease = () => release(RELEASE_OLD, "api-r1", REV_OLD, "2026-12-13T02:00:00Z", { phase: "Reconciled" });

export function assignment(n: number, placementRef: string, name: string, slot: number): Assignment {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Assignment",
    metadata: meta(`00000000-0000-4000-8000-000000000a0${n}`, name),
    spec: { placementRef, serverRef: SERVER, slot, reservation: { cpu: "250m", memory: "256Mi" } },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

export const ASSIGNMENTS = [
  assignment(1, PLACEMENT_API, "api-seoul-0", 0),
  assignment(2, PLACEMENT_API, "api-seoul-1", 1),
  assignment(3, PLACEMENT_WORKER, "worker-seoul-0", 0),
];

export function target(): Target {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Target",
    metadata: { uid: TARGET, name: "t", generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0, org: ORG },
    spec: { runtime: "docker", serverRef: SERVER },
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}
