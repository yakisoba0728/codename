import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import {
  APP_ID, changePlan, ENV_ID, ENV_PATH, GROUP_ID, ORG_ID, placementGroup, PROJECT_ID, secretRef, SERVER_ID, server, TARGET_ID,
} from "../../../test/fixtures";
import { closePlan, enter, openPlan, select } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { PasswordAction, PostgresAction, VolumeAction } from "./DataServices";
import { type Claim, postgresImage, volumeBytes } from "./dataService";

declare const __CODENAME_POSTGRES_TEST_PROFILE__: string;
const path = { orgId: ORG_ID, projectId: PROJECT_ID, environmentId: ENV_ID };
const org = "/api/v1/organizations/" + ORG_ID;
const plan = "POST " + ENV_PATH + "/spec/plan";
const claim: Claim = {
  apiVersion: "codename.example/v1alpha1", kind: "VolumeClaim",
  metadata: { ...server(TARGET_ID, "store-data", "Ready").metadata, project: PROJECT_ID, environment: ENV_ID, generation: 3 },
  spec: { size: "1Gi", accessMode: "ReadWriteOnce", serverRef: SERVER_ID },
  status: { phase: "Unknown", observedGeneration: 0, conditions: [] },
};

describe("data service plans", () => {
  it("compares exact signed 64-bit capacities across units", () => {
    expect(volumeBytes("1024Mi")).toBe(volumeBytes("1Gi"));
    expect(volumeBytes("8388607Ti")).toBe(8388607n << 40n);
    for (const invalid of ["8388608Ti", "01Mi", "1.5Gi", "1GB", "0Gi", "1Gi "]) expect(volumeBytes(invalid)).toBe(0n);
  });

  it("pins a new volume to a workload server", async () => {
    const page = await renderPage(<VolumeAction path={path} />, { routes: {
      ["GET " + org + "/servers"]: json({ items: [server(SERVER_ID, "db", "Ready")] }),
      [plan]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await select(form, "host", SERVER_ID);
    await enter(form, "name", "store-data");
    await enter(form, "size", "10Gi");
    await submit(form);
    expect(page.calls.at(-1)?.body).toMatchObject({
      documents: [{ kind: "VolumeClaim", spec: { size: "10Gi", accessMode: "ReadWriteOnce", serverRef: SERVER_ID } }],
      baseGenerations: { "VolumeClaim/store-data": 0 },
    });
  });

  it("prevents shrinking and preserves the reviewed generation and host", async () => {
    const page = await renderPage(<VolumeAction path={path} claim={claim} />, { routes: { [plan]: json(changePlan(), 201) } });
    const form = await openPlan(page.container);
    await enter(form, "size", "1023Mi");
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await enter(form, "size", "1025Mi");
    await submit(form);
    expect(page.calls[0]?.body).toMatchObject({
      baseGenerations: { "VolumeClaim/store-data": 3 },
      documents: [{ spec: { size: "1025Mi", serverRef: SERVER_ID } }],
    });
  });

  it("keeps the generated value out of the rendered form and stable across an ambiguous retry", async () => {
    const page = await renderPage(<PasswordAction path={path} />, { routes: {
      ["POST " + org + "/secret-refs/value/plan"]: json({}, 503),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "store-db");
    await submit(form);
    const first = page.calls[0]!;
    expect(first.body).toMatchObject({ purpose: "runtime", key: "PG_STORE_DB_PASSWORD", projectRef: PROJECT_ID,
      environmentRef: ENV_ID, baseGeneration: 0, value: expect.stringMatching(/^[0-9a-f]{64}$/) });
    const generated = (first.body as { value: string }).value;
    expect(form.textContent).not.toContain(generated);
    expect(Array.from(form.querySelectorAll("input"), (input) => input.value)).not.toContain(generated);
    await submit(form);
    expect(page.calls[1]?.body).toEqual(first.body);
    expect(page.calls[1]?.headers["idempotency-key"]).toBe(first.headers["idempotency-key"]);
    await enter(form, "name", "other");
    await submit(form);
    expect((page.calls[2]?.body as { value: string }).value).not.toBe((first.body as { value: string }).value);
    await closePlan(form);
  });

  it.each(["catalog", "stale", "mirror", "removed", "rotated"])("rechecks the volume and pinned image before submission, case=%s", async (mode) => {
    const stale = mode === "stale";
    const mirror = mode === "mirror" || mode === "removed";
    const repo = "registry.example.test/team/postgres";
    const registry = { uid: GROUP_ID, name: "pg", origin: "https://registry.example.test", repository: "team/postgres", generation: 3 };
    let calls = 0;
    const group = placementGroup(GROUP_ID, "docker");
    const secret = secretRef(APP_ID, "database", "PG_STORE_PASSWORD", { purpose: "runtime", version: 1, versionRef: SERVER_ID },
      { project: PROJECT_ID, environment: ENV_ID });
    const page = await renderPage(<PostgresAction path={path} claim={claim} />, { routes: {
      ["GET " + org + "/registries"]: () => json({ items: ++calls > 1 && mode === "removed" ? [] : [registry] }),
      ["GET " + org + "/secret-refs/" + APP_ID]: json(mode === "rotated" ?
        { ...secret, status: { ...secret.status, version: 2, versionRef: GROUP_ID } } : secret),
      ["GET " + org + "/secret-refs"]: json({ items: [
        { ...secret, status: { ...secret.status, observedGeneration: 0 } },
        { ...secret, status: { ...secret.status, versionRef: APP_ID } },
        secret, { ...secret, metadata: { ...secret.metadata, environment: APP_ID, uid: PROJECT_ID } },
      ] }),
      ["GET " + org + "/placement-groups"]: json({ items: [group] }),
      ["GET " + ENV_PATH + "/volume-claims/" + TARGET_ID]: json(stale ? { ...claim, metadata: { ...claim.metadata, generation: 4 } } : claim),
      [plan]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "store");
    await select(form, "group", GROUP_ID);
    expect(form.querySelectorAll("select[name=password] option")).toHaveLength(2);
    await select(form, "password", APP_ID);
    if (mirror) {
      await click(form.querySelector("input[name=useMirror]")!);
      await select(form, "mirror", repo);
    }
    await submit(form);
    if (stale || mode === "removed" || mode === "rotated") {
      expect(page.calls.some((call) => call.method === "POST")).toBe(false);
      await closePlan(form);
      return;
    }
    expect(postgresImage).toMatch(/^docker\.io\/library\/postgres:18\.[0-9]+@sha256:[a-f0-9]{64}$/);
    const image = mirror ? repo + postgresImage.slice(postgresImage.indexOf("@")) : postgresImage;
    expect(page.calls.at(-1)?.body).toEqual({ baseGenerations: { "Application/store": 0 },
      documents: [{ apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name: "store" },
        spec: JSON.parse(__CODENAME_POSTGRES_TEST_PROFILE__.replaceAll("catalog-image", image)) }] });
  });
});
