// The development mock, driven through the real API client (src/api/client.ts)
// with a fetch that calls the handler directly: no network, no Vite. Shape
// sanity, pagination, NDJSON framing, scenarios and the references between
// fixtures that keep screen links working.
import { describe, expect, it } from "vitest";
import { createClient, type ApiClient } from "../../src/api/client";
import { ApiError, isProblem } from "../../src/api/errors";
import { collectPages } from "../../src/api/paging";
import type { StreamRecord } from "../../src/api/types";
import { createDevBearerSession } from "../../src/session/dev-bearer";
import { createMockApi, type MockApi } from "./api";
import { buildWorld, ID } from "./fixtures";
import { applyScenario, DEFAULT_SCENARIO, type Scenario } from "./scenario";

const T0 = Date.parse("2026-12-15T03:00:00Z");

function setup(scenario: Partial<Scenario> = {}) {
  let clock = T0;
  const api = createMockApi({
    scenario: { ...DEFAULT_SCENARIO, latency: 0, ...scenario },
    now: () => clock,
    // Timers advance the fake clock instead of waiting.
    sleep: async (ms) => {
      clock += ms;
    },
  });
  const fetch = async (input: Parameters<typeof globalThis.fetch>[0], init: RequestInit = {}) => {
    const headers: Record<string, string> = {};
    for (const [k, v] of Object.entries((init.headers ?? {}) as Record<string, string>)) headers[k.toLowerCase()] = v;
    const reply = await api.handle({
      method: init.method ?? "GET",
      url: String(input),
      headers,
      body: typeof init.body === "string" ? init.body : undefined,
      ...(init.signal ? { signal: init.signal } : {}),
    });
    const body = reply.body;
    const stream =
      body === null || typeof body === "string"
        ? body
        : new ReadableStream<Uint8Array>({
            async start(controller) {
              const encoder = new TextEncoder();
              for await (const line of body) controller.enqueue(encoder.encode(line));
              controller.close();
            },
          });
    return new Response(stream, { status: reply.status, headers: reply.headers });
  };
  const session = createDevBearerSession();
  const client = createClient({ session, fetch: fetch as typeof globalThis.fetch });
  return { api, client, session, advance: (ms: number) => (clock += ms) };
}

async function signIn(client: ApiClient, session: ReturnType<typeof createDevBearerSession>) {
  const challenge = await client.post("/api/v1/auth/login", { body: { account: "admin", password: "anything" } });
  const issued = await client.post("/api/v1/auth/login/verify", { body: { challengeToken: challenge.challengeToken, totp: "123456" } });
  session.accept(issued);
}

async function collect(records: AsyncIterable<StreamRecord>): Promise<StreamRecord[]> {
  const out: StreamRecord[] = [];
  for await (const r of records) out.push(r);
  return out;
}

async function problemOf(promise: Promise<unknown>): Promise<ApiError> {
  const error = await promise.then(
    () => undefined,
    (e: unknown) => e,
  );
  expect(error).toBeInstanceOf(ApiError);
  return error as ApiError;
}

describe("dev mock: session and errors", () => {
  it("signs in with any credentials in two steps and refuses requests without the bearer", async () => {
    const { client, session } = setup();
    const unauth = await problemOf(client.get("/api/v1/access"));
    expect(unauth.status).toBe(401);
    expect(unauth.code).toBe("E-AUTH-001");
    expect(unauth.requestId).toMatch(/^[0-9a-f-]{36}$/);
    expect(isProblem(unauth.problem)).toBe(true);

    await signIn(client, session);
    const status = await client.get("/api/v1/auth/session");
    expect(status.mfaVerified).toBe(true);
    const orgs = await client.get("/api/v1/organizations");
    expect(orgs.items.map((o) => o.metadata.name)).toEqual(["hanbit-labs", "sandbox"]);

    await client.post("/api/v1/auth/logout", { body: {} });
    expect((await problemOf(client.get("/api/v1/access"))).code).toBe("E-AUTH-001");
  });

  it("shows the sign-in errors for password 'wrong' and TOTP 000000", async () => {
    const { client } = setup();
    expect((await problemOf(client.post("/api/v1/auth/login", { body: { account: "a", password: "wrong" } }))).code).toBe("E-AUTH-001");
    const challenge = await client.post("/api/v1/auth/login", { body: { account: "a", password: "x" } });
    const error = await problemOf(client.post("/api/v1/auth/login/verify", { body: { challengeToken: challenge.challengeToken, totp: "000000" } }));
    expect(error.status).toBe(401);
  });

  it("issues only the development bearer and refuses the cookie transport like a non-management origin", async () => {
    const { client } = setup();
    const challenge = await client.post("/api/v1/auth/login", { body: { account: "a", password: "x" } });
    const refused = await problemOf(
      client.post("/api/v1/auth/login/verify", { body: { challengeToken: challenge.challengeToken, totp: "123456", sessionTransport: "cookie" } }),
    );
    expect([refused.status, refused.code]).toEqual([403, "E-AUTH-002"]);
    const issued = await client.post("/api/v1/auth/login/verify", {
      body: { challengeToken: challenge.challengeToken, totp: "123456", sessionTransport: "bearer" },
    });
    expect(issued.sessionToken).toMatch(/^mock-session-/);
    expect(issued.csrfToken).toBeUndefined();
  });

  it("answers unknown paths and objects with 404 E-RES-001", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const missing = await problemOf(client.get("/api/v1/organizations/{orgId}/servers/{serverId}", { path: { orgId: ID.org.main, serverId: ID.cluster.prodK3s } }));
    expect([missing.status, missing.code]).toEqual([404, "E-RES-001"]);
    // An existing project under the wrong organization is hidden the same way.
    const hidden = await problemOf(client.get("/api/v1/organizations/{orgId}/projects/{projectId}", { path: { orgId: ID.org.sandbox, projectId: ID.project.storefront } }));
    expect(hidden.code).toBe("E-RES-001");
    const notMocked = await problemOf(client.get("/api/v1/organizations/{orgId}/build-pools", { path: { orgId: ID.org.main } }));
    expect([notMocked.status, notMocked.code]).toEqual([404, "E-RES-001"]);
  });
});

describe("dev mock: lists", () => {
  it("pages with nextPageToken and binds the token to the list", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const path = { orgId: ID.org.main };
    const all = await client.get("/api/v1/organizations/{orgId}/servers", { path, query: { pageSize: 100 } });
    expect(all.nextPageToken).toBeUndefined();
    expect(all.items).toHaveLength(8);

    const first = await client.get("/api/v1/organizations/{orgId}/servers", { path, query: { pageSize: 3 } });
    expect(first.items).toHaveLength(3);
    expect(first.nextPageToken).toBeTruthy();
    const paged = await collectPages((pageToken) => client.get("/api/v1/organizations/{orgId}/servers", { path, query: { pageSize: 3, pageToken } }));
    expect(paged.complete).toBe(true);
    expect(paged.items.map((s) => s.metadata.uid)).toEqual(all.items.map((s) => s.metadata.uid));

    // A token from another list (or other filters) is refused.
    const wrong = await problemOf(client.get("/api/v1/organizations/{orgId}/clusters", { path, query: { pageToken: first.nextPageToken } }));
    expect([wrong.status, wrong.code]).toEqual([400, "E-REQ-002"]);
    const tooBig = await problemOf(client.get("/api/v1/organizations/{orgId}/servers", { path, query: { pageSize: 101 } }));
    expect(tooBig.code).toBe("E-REQ-001");
  });

  it("filters servers by role and operations by organization, app and phase", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const edge = await client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId: ID.org.main }, query: { role: "edge" } });
    expect(edge.items.map((s) => s.metadata.name)).toEqual(["seoul-edge-01"]);

    const byApp = await client.get("/api/v1/operations", { query: { organizationRef: ID.org.main, applicationRef: ID.app.shopApi } });
    expect(byApp.items.map((o) => o.metadata.uid)).toEqual([ID.operation.apiDeploy]);
    const failed = await client.get("/api/v1/operations", { query: { phase: ["Failed", "PartiallyApplied"] } });
    expect(failed.items.map((o) => o.status.phase).sort()).toEqual(["Failed", "PartiallyApplied"]);
    const sandbox = await client.get("/api/v1/operations", { query: { organizationRef: ID.org.sandbox } });
    expect(sandbox.items).toEqual([]);
  });

  it("returns releases newest first", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const path = { orgId: ID.org.main, projectId: ID.project.storefront, environmentId: ID.env.storefrontProd };
    const releases = await client.get(
      "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases",
      { path: { ...path, appId: ID.app.shopWeb } },
    );
    const order = releases.items.map((r) => `${r.metadata.createdAt} ${r.metadata.uid}`);
    expect(order).toEqual([...order].sort().reverse());
  });

  it("lists one app's assignments", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const path = { orgId: ID.org.main, projectId: ID.project.storefront, environmentId: ID.env.storefrontProd };
    const all = await collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments", { path, query: { pageToken } }),
    );
    const mine = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments", {
      path,
      query: { applicationRef: ID.app.shopWeb },
    });
    const ids = new Set(all.items.map((a) => a.metadata.uid));
    expect(mine.items.length).toBeGreaterThan(0);
    expect(mine.items.length).toBeLessThan(all.items.length);
    expect(mine.items.every((a) => ids.has(a.metadata.uid))).toBe(true);
  });

  it("names an app's placements, which its assignments point at", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const path = { orgId: ID.org.main, projectId: ID.project.storefront, environmentId: ID.env.storefrontProd };
    const app = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
      path: { ...path, appId: ID.app.shopWeb },
    });
    const placements = app.status.placements ?? [];
    expect(placements.map((p) => p.name)).toEqual(app.spec.placements.map((p) => p.name));
    const mine = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments", {
      path,
      query: { applicationRef: ID.app.shopWeb },
    });
    const refs = new Set(placements.map((p) => p.placementRef));
    expect(mine.items.length).toBeGreaterThan(0);
    expect(mine.items.every((a) => refs.has(a.spec.placementRef))).toBe(true);
  });
});

describe("dev mock: fixtures", () => {
  it("references only objects that exist, so links between screens resolve", () => {
    const w = buildWorld(T0);
    const uids = (items: Array<{ metadata: { uid: string } }>) => new Set(items.map((i) => i.metadata.uid));
    const orgs = uids(w.orgs);
    const projects = uids(w.projects);
    const envs = uids(w.environments);
    const apps = uids(w.applications);
    const revisions = uids(w.revisions);
    const releases = uids(w.releases);
    const servers = uids(w.servers);
    const clusters = uids(w.clusters);
    const targets = uids(w.targets);
    const groups = uids(w.groups);
    const placements = new Set(w.placements.map((p) => p.uid));
    const operations = uids(w.operations);
    const subjects = new Set([...apps, ...servers, ...clusters, ...uids(w.routes)]);
    const all = [w.orgs, w.servers, w.clusters, w.projects, w.environments, w.applications, w.revisions, w.releases, w.assignments, w.routes, w.operations, w.changePlans].flat();
    expect(new Set(all.map((o) => o.metadata.uid)).size).toBe(all.length);

    for (const p of w.projects) expect(orgs).toContain(p.metadata.org);
    for (const e of w.environments) expect(projects).toContain(e.metadata.project);
    for (const item of [...w.applications, ...w.revisions, ...w.releases, ...w.assignments, ...w.routes]) {
      expect(envs).toContain(item.metadata.environment);
      const env = w.environments.find((e) => e.metadata.uid === item.metadata.environment);
      expect(env?.metadata.project).toBe(item.metadata.project);
    }
    for (const a of w.applications) for (const p of a.spec.placements) expect(groups).toContain(p.groupRef);
    for (const r of w.revisions) expect(apps).toContain(r.spec.applicationRef);
    for (const r of w.releases) {
      expect(revisions).toContain(r.spec.revisionRef);
      for (const p of r.spec.placementRefs) expect(placements).toContain(p);
      for (const t of r.status.targets ?? []) expect(targets).toContain(t.targetRef);
    }
    for (const a of w.assignments) {
      expect(placements).toContain(a.spec.placementRef);
      expect(servers).toContain(a.spec.serverRef);
      // Contract-shaped, as the real API returns it: named by its own UID, slots from 1 (AssignmentSpec.slot minimum: 1).
      expect(a.metadata.name).toBe(a.metadata.uid);
      expect(a.spec.slot).toBeGreaterThanOrEqual(1);
    }
    // `runtime.*` is not a capability key of the contract; the mock must not teach the screens to read it.
    for (const item of [...w.servers, ...w.clusters]) {
      expect(Object.keys(item.status.capabilities ?? {}).filter((key) => key.startsWith("runtime."))).toEqual([]);
    }
    for (const g of w.groups) for (const t of g.spec.targetRefs) expect(t.kind === "Server" ? servers : clusters).toContain(t.uid);
    for (const o of w.operations) {
      expect(subjects).toContain(o.spec.subjectRef.uid);
      if (o.status.releaseRef) expect(releases).toContain(o.status.releaseRef);
      expect(w.scripts[o.metadata.uid]).toBeDefined();
    }
    for (const p of w.changePlans) {
      expect(subjects).toContain(p.spec.subjectRef.uid);
      if (p.status.operationRef) expect(operations).toContain(p.status.operationRef);
    }
  });
});

describe("dev mock: NDJSON", () => {
  it("replays a finished operation and ends with end{complete}", async () => {
    const { client, session } = setup();
    await signIn(client, session);
    const records = await collect(client.stream("/api/v1/operations/{operationId}/stream", { path: { operationId: ID.operation.webDeploy }, query: { includeLogs: true } }));
    const phases = records.flatMap((r) => (r.kind === "progress" ? [r.phase] : []));
    expect(phases).toEqual(["Queued", "Resolve", "Build", "Publish", "Prepare", "Verify", "Shift", "Drain", "Succeeded"]);
    expect(records.some((r) => r.kind === "log" && r.stream === "build")).toBe(true);
    expect(records.at(-1)).toMatchObject({ kind: "end", reason: "complete" });

    // Resuming after a cursor skips what was read; an unknown cursor is 410 with firstAvailableCursor.
    const third = records.filter((r) => r.kind === "progress")[2];
    const resumed = await collect(
      client.stream("/api/v1/operations/{operationId}/stream", { path: { operationId: ID.operation.webDeploy }, query: { cursor: third?.kind === "progress" ? third.cursor : "" } }),
    );
    expect(resumed.flatMap((r) => (r.kind === "progress" ? [r.phase] : []))[0]).toBe("Publish");
    const gone = await problemOf(collect(client.stream("/api/v1/operations/{operationId}/stream", { path: { operationId: ID.operation.webDeploy }, query: { cursor: "elsewhere" } })));
    expect([gone.status, gone.code, gone.problem?.firstAvailableCursor]).toEqual([410, "E-STREAM-001", "o0000"]);
  });

  it("keeps a running operation open with live lines until the connection deadline", async () => {
    const { client, session } = setup({ streamSec: 20 });
    await signIn(client, session);
    const records = await collect(client.stream("/api/v1/operations/{operationId}/stream", { path: { operationId: ID.operation.apiDeploy }, query: { includeLogs: true } }));
    const progress = records.filter((r) => r.kind === "progress");
    expect(progress.at(-1)).toMatchObject({ phase: "Shift" });
    const live = records.filter((r) => r.kind === "log" && r.entry.source === "operation" && r.entry.text.includes("유지"));
    expect(live.length).toBeGreaterThan(0);
    expect(records.at(-1)).toMatchObject({ kind: "end", reason: "deadline" });
  });

  it("returns a bounded log page as JSON and follows new lines as NDJSON", async () => {
    const { client, session, advance } = setup({ streamSec: 30 });
    await signIn(client, session);
    const path = { orgId: ID.org.main, projectId: ID.project.storefront, environmentId: ID.env.storefrontProd, appId: ID.app.shopWeb };
    const logs = "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs" as const;

    const page = await client.get(logs, { path });
    expect(page.items).toHaveLength(100); // default limit; 15 minutes hold 300 lines
    expect(page.truncated).toBe(true);
    expect(page.items[0]?.entry).toMatchObject({ untrusted: true, source: "app" });
    expect(page.cursor).toBe(page.items.at(-1)?.cursor);

    advance(9000);
    const next = await client.get(logs, { path, query: { cursor: page.cursor } });
    expect(next.items.length).toBeGreaterThanOrEqual(2);
    expect(next.truncated).toBe(false);

    const followed = await collect(client.stream(logs, { path, query: { follow: true, limit: 5 } }));
    expect(followed.filter((r) => r.kind === "log").length).toBeGreaterThan(5); // history plus lines that arrived while following
    expect(followed.at(-1)).toMatchObject({ kind: "end", reason: "deadline" });

    const staging = { orgId: ID.org.main, projectId: ID.project.storefront, environmentId: ID.env.storefrontStaging, appId: ID.app.stagingApi };
    const withGap = await client.get(logs, { path: staging, query: { limit: 1000, from: new Date(T0 - 20 * 60_000).toISOString() } });
    expect(withGap.gaps?.[0]).toMatchObject({ kind: "gap", reason: "upstream-gap" });
    const badService = await problemOf(client.get(logs, { path, query: { service: "nope" } }));
    expect(badService.code).toBe("E-REQ-006");
  });
});

describe("dev mock: scenarios", () => {
  it("fails, empties and exposes on request", async () => {
    const { client, session, api } = setup({
      fail: ["listCluster"],
      empty: ["listServer"],
      exposure: "public",
      alerts: ["write-lock", "upgrade"],
    });
    await signIn(client, session);
    const error = await problemOf(client.get("/api/v1/organizations/{orgId}/clusters", { path: { orgId: ID.org.main } }));
    expect([error.status, error.code, error.retryable]).toEqual([503, "E-PLATFORM-002", true]);
    expect((await client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId: ID.org.main } })).items).toEqual([]);
    const access = await client.get("/api/v1/access");
    expect(access).toMatchObject({ publicExposure: true, accessProfile: "public", writeLockReason: "upgrade-in-progress", availableVersion: "0.2.1" });

    // The /__mock/scenario endpoint changes the running mock.
    const reply = await api.handle({ method: "GET", url: "/__mock/scenario?fail=&exposure=private&alerts=recovery", headers: {} });
    expect(reply.status).toBe(200);
    expect(api.scenario()).toMatchObject({ fail: [], exposure: "private", alerts: ["recovery"] });
    expect(await client.get("/api/v1/access")).toMatchObject({ publicExposure: false, recovery: { cause: "restore" } });
    const bad = await api.handle({ method: "GET", url: "/__mock/scenario?latncy=5", headers: {} });
    expect(bad.status).toBe(400);
  });

  it("parses the start value", () => {
    expect(applyScenario(DEFAULT_SCENARIO, "latency=0&slow=listApp&pageCap=2&failCode=E-AUTH-002")).toMatchObject({
      latency: 0,
      slow: ["listApp"],
      pageCap: 2,
      failCode: "E-AUTH-002",
    });
    expect(() => applyScenario(DEFAULT_SCENARIO, "failCode=E-NOPE-001")).toThrow(/failCode/);
  });
});
