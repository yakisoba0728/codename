import { assertResponse, validId } from "@/api/changes";
import type { ApiClient } from "@/api/client";
import type { Application, Schemas } from "@/api/types";
import type { EnvPath } from "@/components/ResourceFields";
import { isResourceName } from "@/lib/cli";
import { publicKey, publicValue } from "../sc03-app/serviceSettings";
import { activeRuntimeSecret, databaseProfile, inEnvironment, type Database } from "./dataService";

const marker = "CODENAME_POSTGRESQL_APPLICATION";
const passwordKey = "POSTGRES_PASSWORD";
const clientKeys = [marker, "PGHOST", "PGPORT", "PGUSER", "PGDATABASE", passwordKey];

export function validDatabase(value: string) {
  return /^[a-z][a-z0-9_]{0,62}$/.test(value) && !value.startsWith("cn_restore_") && value !== "template0" && value !== "template1";
}

function singleClient(app: Application, path: EnvPath) {
  const { placements, services } = app.spec;
  const placement = placements[0];
  if (app.kind !== "Application" || !inEnvironment(app, path) || !isResourceName(app.metadata.name) ||
    placements.length !== 1 || !placement || placement.replicas !== 1 || !isResourceName(placement.service) ||
    Object.keys(services).length !== 1 || !Object.hasOwn(services, placement.service)) return undefined;
  const service = services[placement.service];
  if (!service || service.availability !== "replicated" || service.volumes || service.env?.CODENAME_COMPOSE_PROJECT !== undefined) return undefined;
  return { placement, service };
}

export function canAttach(path: EnvPath, app: Application, db: Database) {
  const parts = singleClient(app, path);
  if (!parts || app.metadata.uid === db.app.metadata.uid) return false;
  const { placement, service } = parts;
  const pin = placement.scheduling?.serverRef;
  return placement.groupRef === db.group && !placement.scheduling?.require && (pin === undefined || pin === db.server) &&
    Object.entries(service.env ?? {}).every(([key, value]) => !key.startsWith("PG") && !clientKeys.includes(key) &&
      (typeof value === "string" ? publicKey(key) && publicValue(value) :
        validId(value.secretRef) && service.secretDelivery?.[key] === "file")) &&
    Object.keys(service.secretDelivery ?? {}).every((key) => typeof service.env?.[key] === "object") &&
    !Object.hasOwn(service.secretDelivery ?? {}, passwordKey) && Object.keys(service.env ?? {}).length + clientKeys.length <= 128 &&
    Object.keys(service.secretDelivery ?? {}).length < 64;
}

// Unbinding remains possible after the database is gone. Only remove the
// managed variables of a fully recognized connection, retaining the server pin.
export function currentLink(path: EnvPath, app: Application) {
  const parts = singleClient(app, path);
  const env = parts?.service.env;
  const id = env?.[marker];
  const password = env?.[passwordKey];
  const database = env?.PGDATABASE;
  if (!env || typeof id !== "string" || !validId(id) || app.metadata.uid === id ||
    env.PGHOST !== "db-" + id || env.PGUSER !== "postgres" || env.PGPORT !== "5432" ||
    typeof database !== "string" || !validDatabase(database) ||
    !password || typeof password === "string" || !validId(password.secretRef) ||
    parts?.service.secretDelivery?.[passwordKey] !== "file" ||
    Object.keys(env).some((key) => key.startsWith("PG") && !clientKeys.includes(key))) return undefined;
  return { id, database, app };
}

export function connectionPlan(path: EnvPath, app: Application, databaseId: string, attach?: { db: Database; database: string }): Schemas["SpecPlan"] {
  const parts = singleClient(app, path);
  assertResponse(parts !== undefined);
  const service = { ...parts.service };
  const placement = { ...parts.placement };
  const env = { ...service.env };
  const delivery = { ...service.secretDelivery };
  if (attach) {
    const { db, database } = attach;
    assertResponse(databaseId === db.app.metadata.uid && inEnvironment(db.app, path) && canAttach(path, app, db) && validDatabase(database));
    placement.scheduling = { ...placement.scheduling, serverRef: db.server };
    Object.assign(env, {
      [marker]: databaseId, PGHOST: db.host, PGPORT: "5432", PGUSER: "postgres", PGDATABASE: database,
      [passwordKey]: { secretRef: db.password },
    });
    delivery[passwordKey] = "file";
  } else {
    assertResponse(currentLink(path, app)?.id === databaseId);
    for (const key of clientKeys) delete env[key];
    delete delivery[passwordKey];
  }
  if (Object.keys(env).length) service.env = env;
  else delete service.env;
  if (Object.keys(delivery).length) service.secretDelivery = delivery;
  else delete service.secretDelivery;
  const { name, generation } = app.metadata;
  return {
    documents: [{
      apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name },
      spec: { ...app.spec, placements: [placement], services: { [placement.service]: service } },
    }],
    baseGenerations: { ["Application/" + name]: generation },
  };
}

async function refreshApp(client: ApiClient, path: EnvPath, reviewed: Application, signal: AbortSignal) {
  const current = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}",
    { path: { ...path, appId: reviewed.metadata.uid }, signal });
  assertResponse(current.kind === "Application" && inEnvironment(current, path) && current.metadata.uid === reviewed.metadata.uid &&
    current.metadata.name === reviewed.metadata.name && current.metadata.generation === reviewed.metadata.generation);
  return current;
}

export async function prepareConnection(client: ApiClient, path: EnvPath, app: Application, databaseId: string,
  signal: AbortSignal, attach?: { db: Database; database: string }) {
  const current = await refreshApp(client, path, app, signal);
  if (!attach) return connectionPlan(path, current, databaseId);
  const db = databaseProfile(await refreshApp(client, path, attach.db.app, signal), path);
  assertResponse(db !== undefined && db.password === attach.db.password && db.server === attach.db.server &&
    db.group === attach.db.group && db.claim === attach.db.claim);
  const secret = await client.get("/api/v1/organizations/{orgId}/secret-refs/{secretRefId}",
    { path: { orgId: path.orgId, secretRefId: db.password }, signal });
  assertResponse(activeRuntimeSecret(secret, path) && secret.metadata.uid === db.password);
  return connectionPlan(path, current, databaseId, { db, database: attach.database });
}
