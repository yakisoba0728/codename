// Synthetic API objects shaped by the generated OpenAPI types, so a contract
// change that breaks a fixture fails tsc.
import type { AccessStatus, Cluster, Organization, Server, SessionStatus } from "../src/api/types";

const T0 = "2026-12-14T00:00:00Z";
export const ORG_ID = "00000000-0000-4000-8000-0000000000a1";

export function access(overrides: Partial<AccessStatus> = {}): AccessStatus {
  return {
    accessProfile: "tailscale",
    publicExposure: false,
    listenAddresses: ["100.64.0.1"],
    listenPorts: [443],
    managementTlsTermination: "tailscale",
    adminMfaConfigured: true,
    loginRateLimitEnabled: true,
    isolationProfile: "standard",
    managementOrigin: "https://manage.codename.example",
    ...overrides,
  };
}

export function sessionStatus(): SessionStatus {
  return { subjectRef: "00000000-0000-4000-8000-000000000001", expiresAt: "2026-12-14T12:00:00Z", mfaVerified: true };
}

export function org(uid: string, name: string): Organization {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Organization",
    metadata: { uid, name, generation: 1, resourceVersion: "1", createdAt: T0, updatedAt: T0 },
    spec: {},
    status: { phase: "Ready", observedGeneration: 1, conditions: [] },
  };
}

export function server(
  uid: string,
  name: string,
  phase: Server["status"]["phase"],
  overrides: { roles?: Server["spec"]["roles"]; lastSeenAt?: string; conditions?: Server["status"]["conditions"] } = {},
): Server {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Server",
    metadata: {
      uid,
      name,
      org: ORG_ID,
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
    },
    spec: { roles: overrides.roles ?? ["workload"], network: { provider: "tailscale" }, openTailnetAccepted: false },
    status: {
      phase,
      observedGeneration: 1,
      conditions: overrides.conditions ?? [],
      ...(overrides.lastSeenAt ? { lastSeenAt: overrides.lastSeenAt } : {}),
    },
  };
}

export function cluster(uid: string, name: string, phase: Cluster["status"]["phase"]): Cluster {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Cluster",
    metadata: {
      uid,
      name,
      org: ORG_ID,
      generation: 1,
      resourceVersion: "1",
      createdAt: T0,
      updatedAt: T0,
    },
    spec: { runtime: "kubernetes", distribution: "k3s" },
    status: { phase, observedGeneration: 1, conditions: [] },
  };
}

