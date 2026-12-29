import { validId } from "@/api/changes";
import type { Schemas, SecretRef, Application } from "@/api/types";
import { isRepository, isResourceName } from "@/lib/cli";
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

export function inEnvironment({ metadata }: Claim | SecretRef | Application, path: EnvPath) {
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
export function postgresPlan(name: string, claim: Claim, groupRef: string, password: string, image = postgresImage): Schemas["SpecPlan"] {
  return {
    documents: [{
      apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name },
      spec: postgresSpec(claim.metadata.uid, claim.spec.serverRef, groupRef, password, image),
    }],
    baseGenerations: { ["Application/" + name]: 0 },
  };
}

function postgresSpec(claimRef: string, serverRef: string, groupRef: string, password: string, image: string): Application["spec"] {
  return {
    source: { image },
    services: {
      postgresql: {
        type: "worker", availability: "stateful", image,
        ports: [{ name: "postgresql", port: 5432, protocol: "tcp" }],
        env: { POSTGRES_PASSWORD: { secretRef: password } },
        secretDelivery: { POSTGRES_PASSWORD: "file" },
        volumes: [{ claimRef, mountPath: "/var/lib/postgresql" }],
      },
    },
    placements: [{
      name: "primary", service: "postgresql", groupRef, replicas: 1,
      scheduling: { serverRef },
    }],
  };
}

const postgresDigest = postgresImage.slice(postgresImage.lastIndexOf("@sha256:"));

export function mirrorImage(repository: string) {
  if (!isRepository(repository) || repository.startsWith("docker.io/library/")) return undefined;
  return repository + postgresDigest;
}

export function catalogImage(image: string) {
  if (image === postgresImage) return true;
  return image.endsWith(postgresDigest) && image === mirrorImage(image.slice(0, -postgresDigest.length));
}

function exactShape(value: unknown, reference: unknown): boolean {
  if (value === reference) return true;
  if (!value || !reference || typeof value !== "object" || typeof reference !== "object" ||
    Array.isArray(value) !== Array.isArray(reference) || Object.keys(value).length !== Object.keys(reference).length) return false;
  return Object.entries(reference).every(([key, expected]) =>
    Object.hasOwn(value, key) && exactShape((value as Record<string, unknown>)[key], expected));
}

export function databaseProfile(app: Application, path: EnvPath) {
  const { metadata, spec } = app;
  if (app.kind !== "Application" || !inEnvironment(app, path) || metadata.name.length > postgresNameLimit ||
    !isResourceName(metadata.name)) return undefined;
  const svc = spec.services.postgresql;
  const password = svc?.env?.POSTGRES_PASSWORD;
  const claim = svc?.volumes?.[0]?.claimRef;
  const placement = spec.placements[0];
  const server = placement?.scheduling?.serverRef;
  const group = placement?.groupRef;
  const image = svc?.image;
  if (!image || !catalogImage(image) || !validId(server) || !validId(group) || !validId(claim) ||
    !password || typeof password === "string" || !validId(password.secretRef) ||
    !exactShape(spec, postgresSpec(claim, server, group, password.secretRef, image))) return undefined;
  return { app, server, group, claim, password: password.secretRef, host: "db-" + metadata.uid };
}

export type Database = NonNullable<ReturnType<typeof databaseProfile>>;
