// Synthetic API objects for the SC-02 tests, typed by the generated schema.
import { ORG_ID } from "../../../test/fixtures";
import type { Schemas } from "../../api/types";
import type { Application, Environment, Project, Release } from "../../api/types";

const T0 = "2026-12-14T00:00:00Z";
const API_VERSION = "codename.example/v1alpha1";
export { ORG_ID };
export const PROJECT_ID = "00000000-0000-4000-8000-000000000301";
export const ENV_ID = "00000000-0000-4000-8000-000000000401";

export function project(uid: string, name: string, phase: Project["status"]["phase"] = "Ready"): Project {
  return {
    apiVersion: API_VERSION,
    kind: "Project",
    metadata: { uid, name, org: ORG_ID, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: {},
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}

export function environment(
  uid: string,
  name: string,
  projectUid: string,
  phase: Environment["status"]["phase"] = "Ready",
  extra: { protected?: boolean; conditions?: Environment["status"]["conditions"] } = {},
): Environment {
  return {
    apiVersion: API_VERSION,
    kind: "Environment",
    metadata: {
      uid,
      name,
      org: ORG_ID,
      project: projectUid,
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
    },
    spec: { aiPolicy: { protected: extra.protected ?? false, mutableKeys: [], confirmationTokenRisks: [] } },
    status: { phase, observedGeneration: 1, conditions: extra.conditions ?? [] },
  };
}

export function application(
  uid: string,
  name: string,
  phase: Application["status"]["phase"],
  services: Record<string, { type?: "web" | "worker"; replicas: number; ready?: number }> = {},
): Application {
  const entries = Object.entries(services);
  return {
    apiVersion: API_VERSION,
    kind: "Application",
    metadata: {
      uid,
      name,
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: "2026-12-14T01:00:00Z",
    },
    spec: {
      services: Object.fromEntries(
        entries.map(([n, s]): [string, Schemas["ApplicationService"]] => [
          n,
          { type: s.type ?? "web", availability: "replicated" },
        ]),
      ),
      placements: entries.map(([n, s]) => ({
        name: `${n}-group`,
        service: n,
        groupRef: "00000000-0000-4000-8000-000000000a01",
        replicas: s.replicas,
      })),
    },
    status: {
      phase,
      observedGeneration: 1,
      conditions: [],
      services: entries
        .filter(([, s]) => s.ready !== undefined)
        .map(([n, s]) => ({ name: n, readyReplicas: s.ready ?? 0, observedAt: T0 })),
    },
  };
}

export function release(
  uid: string,
  name: string,
  revisionRef: string,
  phase: Release["status"]["phase"],
  createdAt: string,
): Release {
  return {
    apiVersion: API_VERSION,
    kind: "Release",
    metadata: {
      uid,
      name,
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
      generation: 1,
      resourceVersion: "1",
      createdAt,
      updatedAt: createdAt,
    },
    spec: { revisionRef, placementRefs: [] },
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}
