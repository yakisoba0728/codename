import { validId } from "@/api/changes";
import type { Schemas, SecretRef } from "@/api/types";
import type { EnvPath } from "@/components/ResourceFields";

declare const __CODENAME_POSTGRES_18__: string;
export const postgresImage = __CODENAME_POSTGRES_18__;
export const postgresNameLimit = 52;
export type Claim = Schemas["VolumeClaim"];

// Keep the same integer boundary as validate.VolumeBytes, including sizes
// beyond the precise range of a JavaScript number.
export function volumeBytes(size: string) {
  const parsed = /^([1-9][0-9]{0,13})(Mi|Gi|Ti)$/.exec(size);
  if (!parsed?.[1]) return 0n;
  const bytes = BigInt(parsed[1]) << (parsed[2] === "Ti" ? 40n : parsed[2] === "Gi" ? 30n : 20n);
  return bytes <= (1n << 63n) - 1n ? bytes : 0n;
}

function inEnvironment({ metadata }: Claim | SecretRef, path: EnvPath) {
  return metadata.org === path.orgId && metadata.project === path.projectId && metadata.environment === path.environmentId &&
    validId(metadata.uid) && Number.isSafeInteger(metadata.generation) && metadata.generation > 0;
}

export function validClaim(claim: Claim, path: EnvPath) {
  return claim.kind === "VolumeClaim" && inEnvironment(claim, path) &&
    claim.spec.accessMode === "ReadWriteOnce" && validId(claim.spec.serverRef) &&
    claim.status.phase !== "Decommissioned" && volumeBytes(claim.spec.size) > 0n;
}

export function activePassword(secret: SecretRef, path: EnvPath) {
  const { status } = secret;
  return secret.kind === "SecretRef" && inEnvironment(secret, path) && status.phase === "Ready" &&
    status.purpose === "runtime" && !status.needsReview && (status.version ?? 0) > 0 && !status.platformGenerated;
}

export const passwordKey = (name: string) => "PG_" + name.toUpperCase().replaceAll("-", "_") + "_PASSWORD";

export function volumePlan(name: string, size: string, serverRef: string, generation: number): Schemas["SpecPlan"] {
  return {
    documents: [{
      apiVersion: "codename.example/v1alpha1", kind: "VolumeClaim", metadata: { name },
      spec: { accessMode: "ReadWriteOnce", size, serverRef },
    }],
    baseGenerations: { ["VolumeClaim/" + name]: generation },
  };
}

/** Exact managedpg.Render wire shape. The backend rejects non-catalog variants. */
export function postgresPlan(name: string, claim: Claim, groupRef: string, password: string): Schemas["SpecPlan"] {
  return {
    documents: [{
      apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name },
      spec: {
        source: { image: postgresImage },
        services: {
          postgresql: {
            type: "worker", availability: "stateful", image: postgresImage,
            ports: [{ name: "postgresql", port: 5432, protocol: "tcp" }],
            env: { POSTGRES_PASSWORD: { secretRef: password } },
            secretDelivery: { POSTGRES_PASSWORD: "file" },
            volumes: [{ claimRef: claim.metadata.uid, mountPath: "/var/lib/postgresql" }],
          },
        },
        placements: [{
          name: "primary", service: "postgresql", groupRef, replicas: 1,
          scheduling: { serverRef: claim.spec.serverRef },
        }],
      },
    }],
    baseGenerations: { ["Application/" + name]: 0 },
  };
}
