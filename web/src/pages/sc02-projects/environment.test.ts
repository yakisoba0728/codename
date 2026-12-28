import { describe, expect, it } from "vitest";
import { createClient } from "../../api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import { envApp, environment, ENV_ID, ENV_PATH, newRelease, ORG_ID, PROJECT_ID, project, SCOPE } from "../../../test/fixtures";
import { appRows, countApps, filterApps, loadEnvironment, loadReleases, serviceLines, type ReleaseInfo } from "./environment";

describe("serviceLines", () => {
  it("sums placement replicas per service and reads observed ready replicas", () => {
    const app = envApp("a1", "api", "Progressing", {
      api: { replicas: 2, ready: 1 },
      worker: { type: "worker", replicas: 1 },
    });
    app.spec.placements.push({ name: "api-2", service: "api", groupRef: "g", replicas: 1 });
    expect(serviceLines(app)).toEqual([
      { name: "api", type: "web", desired: 3, ready: 1 },
      { name: "worker", type: "worker", desired: 1, ready: undefined },
    ]);
  });
});

describe("countApps", () => {
  it("counts Ready apps and apps that need a look", () => {
    const apps = [
      envApp("a1", "a", "Ready"),
      envApp("a2", "b", "Degraded"),
      envApp("a3", "c", "Mixed"),
      envApp("a4", "d", "Pending"),
    ];
    expect(countApps(apps)).toEqual({ total: 4, ready: 1, attention: 2 });
  });
});

describe("SC-02 service and release signals", () => {
  it("counts affected apps once per signal without treating missing observations as zero ready replicas", () => {
    const web = envApp("a1", "Store", "Ready", {
      api: { replicas: 3, ready: 0 }, jobs: { replicas: 2, ready: 1 }, cold: { replicas: 1 },
    });
    const observation = web.status.services?.[0];
    if (observation) observation.oomKilled = true;
    const apps = [web, envApp("a2", "checkout", "Mixed", { api: { replicas: 1 } }),
      envApp("a3", "idle", "Pending", { worker: { replicas: 0 } })];
    const releases = new Map<string, ReleaseInfo>([
      ["a1", { status: "unavailable" }],
      ["a2", { status: "found", release: newRelease({ phase: "Degraded" }) }],
      ["a3", { status: "none" }],
    ]);
    const { rows, counts } = appRows(apps, releases);
    expect(counts).toEqual({ all: 3, attention: 1, short: 1, unobserved: 2, oom: 1, release: 1, unavailable: 1 });
    expect(filterApps(rows, " STORE JoBs ", "short").map((row) => row.app.metadata.uid)).toEqual(["a1"]);
    expect(filterApps(rows, "a2", "short")).toEqual([]);
    expect(filterApps(rows, "api", "release").map((row) => row.app.metadata.uid)).toEqual(["a2"]);
    expect(filterApps(rows, "", "oom").map((row) => row.app.metadata.uid)).toEqual(["a1"]);
    expect(filterApps(rows, "", "all").map((row) => row.app)).toEqual(apps);
    expect(appRows(apps, new Map()).counts.unavailable).toBe(0);
  });
});

describe("SC-02 independent release loading", () => {
  const projectPath = `/api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}`;
  it("allows rendering before release reads and drops apps from another path", async () => {
    const other = envApp("other", "wrong", "Ready");
    other.metadata.project = "other";
    const fake = fakeFetch({
      [`GET ${projectPath}`]: json(project(PROJECT_ID, "store")),
      [`GET ${ENV_PATH}`]: json(environment(ENV_ID, "production", PROJECT_ID)),
      [`GET ${ENV_PATH}/applications`]: json({ items: [envApp("ok", "web", "Ready"), other] }),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    const view = await loadEnvironment(client, SCOPE, new AbortController().signal);
    expect(view.apps.items.map((a) => a.metadata.uid)).toEqual(["ok"]);
    expect(view.apps.complete).toBe(false);
    expect(view.apps.failure?.error).toMatchObject({ kind: "protocol" });
    expect(fake.calls).toHaveLength(3);
  });

  it("rejects a mismatched environment even if the project and app list succeed", async () => {
    const fake = fakeFetch({
      [`GET ${projectPath}`]: json(project(PROJECT_ID, "store")),
      [`GET ${ENV_PATH}`]: json(environment(ENV_ID, "production", "other")),
      [`GET ${ENV_PATH}/applications`]: json({ items: [] }),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    await expect(loadEnvironment(client, SCOPE, new AbortController().signal)).rejects.toMatchObject({ kind: "protocol" });
  });

  it("bounds one-item lookups, rejects foreign releases and retries only unavailable rows", async () => {
    const apps = Array.from({ length: 10 }, (_, i) => envApp(`a${i}`, `app-${i}`, "Pending"));
    const routes: Record<string, Reply> = {};
    const other = newRelease();
    other.metadata.environment = "other";
    let peak = 0;
    let active = 0;
    let retry = false;
    for (const { metadata: { uid } } of apps) {
      routes[`GET ${ENV_PATH}/applications/${uid}/releases`] = async () => {
        active++;
        peak = Math.max(peak, active);
        await Promise.resolve();
        active--;
        if (!retry && uid === "a0") return problem(503, "E-SYS-002");
        if (!retry && uid === "a1") return json({ items: [other] });
        return json({ items: uid === "a2" ? [] : [newRelease()] });
      };
    }
    const fake = fakeFetch(routes);
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    const signal = new AbortController().signal;
    const first = await loadReleases(client, SCOPE, apps, signal);
    expect(first.get("a0")?.status).toBe("unavailable");
    expect(first.get("a1")?.status).toBe("unavailable");
    expect(first.get("a2")?.status).toBe("none");
    expect(peak).toBeLessThanOrEqual(6);
    expect(peak).toBeGreaterThan(1);
    expect(fake.calls).toHaveLength(apps.length);
    expect(fake.calls.every((call) => new URL(call.url, "http://test").searchParams.get("pageSize") === "1")).toBe(true);
    retry = true;
    const next = await loadReleases(client, SCOPE, apps, signal, first);
    expect(next.get("a0")?.status).toBe("found");
    expect(next.get("a1")?.status).toBe("found");
    expect(next.get("a2")).toBe(first.get("a2"));
    expect(fake.calls).toHaveLength(apps.length + 2);
    expect(first.get("a0")?.status).toBe("unavailable");
  });
});
