import { describe, expect, it } from "vitest";
import type { Application, Schemas } from "@/api/types";
import { json } from "../../../test/fake-fetch";
import { application, APP_ID, APP_PATH, changePlan, ENV_ID, ENV_PATH, GROUP_ID, ORG_ID, PROJECT_ID, secretRef, SERVER_ID } from "../../../test/fixtures";
import { closePlan, enter, openPlan, select } from "../../../test/plan";
import { renderPage, submit } from "../../../test/render";
import { DatabaseConnections } from "./DatabaseConnections";
import { canAttach, connectionPlan, currentLink, validDatabase } from "./databaseLink";
import { catalogImage, databaseProfile, mirrorImage, postgresImage } from "./dataService";

declare const __CODENAME_POSTGRES_TEST_PROFILE__: string;
const path = { orgId: ORG_ID, projectId: PROJECT_ID, environmentId: ENV_ID };
const consumerId = "00000000-0000-4000-8000-000000000710";
const dbId = "00000000-0000-4000-8000-000000000720";
const passwordId = APP_ID;
const planPath = "POST " + ENV_PATH + "/spec/plan";
const dbKey = "GET " + ENV_PATH + "/applications/" + dbId;
const appKey = "GET " + APP_PATH.replace(APP_ID, consumerId);
const secretKey = "GET /api/v1/organizations/" + ORG_ID + "/secret-refs/" + passwordId;
const password = secretRef(passwordId, "password", "PG_STORE_PASSWORD", { purpose: "runtime", version: 1, versionRef: SERVER_ID },
  { project: PROJECT_ID, environment: ENV_ID });

function database(image = postgresImage) {
  const app = application();
  app.metadata = { ...app.metadata, uid: dbId, name: "store" };
  app.spec = JSON.parse(__CODENAME_POSTGRES_TEST_PROFILE__.replaceAll("catalog-image", image));
  return app;
}

function consumer() {
  const app = application();
  app.metadata.uid = consumerId;
  app.spec.services = { api: { type: "web", availability: "replicated", env: { MODE: "prod" }, ports: [{ name: "http", port: 8080, protocol: "http" }] } };
  app.spec.placements = [{ name: "primary", service: "api", groupRef: GROUP_ID, replicas: 1 }];
  return app;
}

function spec(plan: Schemas["SpecPlan"]) {
  const doc = plan.documents[0];
  if (doc?.kind !== "Application") throw Error("expected an application");
  return doc.spec;
}

const db = databaseProfile(database(), path)!;
const linked = (): Application => ({ ...consumer(), spec: spec(connectionPlan(path, consumer(), dbId, { db, database: "store_2" })) });

describe("private database connections", () => {
  it("accepts only exact managed profiles and untagged mirrors with the original digest", () => {
    const mirror = mirrorImage("registry.example.test/team/postgres")!;
    expect(databaseProfile(database(mirror), path)?.server).toBe(SERVER_ID);
    expect(mirrorImage("docker.io/library/postgres")).toBeUndefined();
    expect(mirrorImage("registry.example.test/team/postgres:18")).toBeUndefined();
    expect(catalogImage(mirror.replace(/sha256:.+$/, "sha256:" + "f".repeat(64)))).toBe(false);
    const extra = database();
    extra.spec.placements[0]!.scheduling!.spread = "server";
    expect(databaseProfile(extra, path)).toBeUndefined();
    expect(databaseProfile(database(), { ...path, environmentId: GROUP_ID })).toBeUndefined();
  });

  it("will not replace operator variables, compatibility secrets, another server pin or a mounted claim", () => {
    const cases: Array<(app: Application) => void> = [
      (app) => { app.spec.services.api!.env!.PGHOST = "elsewhere"; },
      (app) => { app.spec.services.api!.env!.POSTGRES_PASSWORD = { secretRef: APP_ID }; },
      (app) => { app.spec.services.api!.env!.DB = { secretRef: APP_ID }; app.spec.services.api!.secretDelivery = { DB: "compat" }; },
      (app) => { app.spec.placements[0]!.scheduling = { serverRef: GROUP_ID }; },
      (app) => { app.spec.placements[0]!.scheduling = { require: { zone: "other" } }; },
      (app) => { app.spec.placements[0]!.replicas = 2; },
      (app) => { app.spec.services.api!.volumes = [{ claimRef: APP_ID, mountPath: "/data" }]; },
      (app) => { app.spec.services.api!.env!.CODENAME_COMPOSE_PROJECT = "store"; },
    ];
    for (const mutate of cases) {
      const app = consumer();
      mutate(app);
      expect(canAttach(path, app, db)).toBe(false);
    }
    for (const name of ["template0", "template1", "cn_restore_x", "a/b", "A", "0"]) expect(validDatabase(name)).toBe(false);
    expect(canAttach(path, consumer(), db)).toBe(true);
  });

  it("binds one client using only a secret reference and a current generation", async () => {
    const app = consumer();
    const page = await renderPage(<DatabaseConnections path={path} apps={[database(), app]} complete />, { routes: {
      [dbKey]: json(database()), [appKey]: json(app), [secretKey]: json(password), [planPath]: json(changePlan(), 201),
    } });
    expect(page.calls).toHaveLength(0);
    expect(page.container.textContent).toContain("db-" + dbId);
    expect(page.container.textContent).toContain("/run/secrets/POSTGRES_PASSWORD");
    expect(page.container.textContent).not.toContain(passwordId);
    const form = await openPlan(page.container, "앱 연결");
    await select(form, "client", consumerId);
    await enter(form, "database", "store_2");
    await submit(form);
    expect(page.calls.map((r) => r.method + " " + r.path)).toEqual([appKey, dbKey, secretKey, planPath]);
    const body = page.calls.at(-1)?.body as Schemas["SpecPlan"];
    expect(body.baseGenerations).toEqual({ "Application/api": app.metadata.generation });
    expect(spec(body).services.api).toMatchObject({
      env: { PGHOST: "db-" + dbId, PGPORT: "5432", PGDATABASE: "store_2", PGUSER: "postgres", MODE: "prod",
        CODENAME_POSTGRESQL_APPLICATION: dbId, POSTGRES_PASSWORD: { secretRef: passwordId } },
      secretDelivery: { POSTGRES_PASSWORD: "file" },
    });
    expect(spec(body).placements[0]?.scheduling?.serverRef).toBe(SERVER_ID);
    expect(app.spec.placements[0]?.scheduling).toBeUndefined();
    expect(app.spec.services.api?.env).toEqual({ MODE: "prod" });
  });

  it.each(["consumer", "database", "password"])("stops after the reviewed %s changes", async (resource) => {
    const app = consumer();
    const current = consumer();
    const target = database();
    if (resource === "consumer") current.metadata.generation++;
    if (resource === "database") target.metadata.generation++;
    const page = await renderPage(<DatabaseConnections path={path} apps={[database(), app]} complete />, { routes: {
      [dbKey]: json(target), [appKey]: json(current), [secretKey]: json({ ...password, status: { ...password.status, needsReview: true } }),
    } });
    const form = await openPlan(page.container, "앱 연결");
    await select(form, "client", consumerId);
    await submit(form);
    expect(page.calls.some((call) => call.method === "POST")).toBe(false);
    await closePlan(form);
  });

  it("preserves the pin and unrelated settings even after the database has been removed", async () => {
    const app = linked();
    expect(currentLink(path, app)?.database).toBe("store_2");
    const page = await renderPage(<DatabaseConnections path={path} apps={[app]} complete />, { routes: {
      [appKey]: json(app), [planPath]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container, "앱 연결 해제");
    await submit(form);
    expect(page.calls.map((r) => r.method + " " + r.path)).toEqual([appKey, planPath]);
    const after = spec(page.calls.at(-1)?.body as Schemas["SpecPlan"]);
    expect(after.services.api).toEqual(consumer().spec.services.api);
    expect(after.placements[0]?.scheduling?.serverRef).toBe(SERVER_ID);
    expect(currentLink(path, app)).toBeTruthy();
  });

  it("does not suggest a second connection from an incomplete app list", async () => {
    const page = await renderPage(<DatabaseConnections path={path} apps={[database(), consumer()]} complete={false} />, { routes: {} });
    expect(page.container.textContent).toContain("불완전");
    expect(page.container.textContent).not.toContain("앱 연결");
  });
});
