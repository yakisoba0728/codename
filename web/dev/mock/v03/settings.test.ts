// The settings mock (secrets and notifications), driven through the real API
// client like api.test.ts: shapes, scopes, the empty organization, the
// scenarios, and the one rule that matters most here: no secret value.
import { describe, expect, it } from "vitest";
import { createClient } from "../../../src/api/client";
import { ApiError } from "../../../src/api/errors";
import { collectPages } from "../../../src/api/paging";
import { createDevBearerSession } from "../../../src/session/dev-bearer";
import { createMockApi } from "../api";
import { buildWorld, ID, KINDS, uid } from "../fixtures";
import { DEFAULT_SCENARIO, type Scenario } from "../scenario";

const T0 = Date.parse("2026-12-15T03:00:00Z");

async function setup(scenario: Partial<Scenario> = {}) {
  const api = createMockApi({ scenario: { ...DEFAULT_SCENARIO, latency: 0, ...scenario }, now: () => T0, sleep: async () => undefined });
  const fetch = async (input: Parameters<typeof globalThis.fetch>[0], init: RequestInit = {}) => {
    const headers: Record<string, string> = {};
    for (const [k, v] of Object.entries((init.headers ?? {}) as Record<string, string>)) headers[k.toLowerCase()] = v;
    const reply = await api.handle({
      method: init.method ?? "GET",
      url: String(input),
      headers,
      body: typeof init.body === "string" ? init.body : undefined,
    });
    return new Response(typeof reply.body === "string" ? reply.body : null, { status: reply.status, headers: reply.headers });
  };
  const session = createDevBearerSession();
  const client = createClient({ session, fetch: fetch as typeof globalThis.fetch });
  const challenge = await client.post("/api/v1/auth/login", { body: { account: "admin", password: "anything" } });
  session.accept(await client.post("/api/v1/auth/login/verify", { body: { challengeToken: challenge.challengeToken, totp: "123456" } }));
  return client;
}

const SECRETS = "/api/v1/organizations/{orgId}/secret-refs" as const;
const NOTIFICATIONS = "/api/v1/organizations/{orgId}/notifications" as const;
const path = { orgId: ID.org.main };

describe("dev mock: secrets", () => {
  it("lists metadata for every scope and never a value", async () => {
    const client = await setup();
    const page = await client.get(SECRETS, { path });
    expect(page.items.length).toBeGreaterThanOrEqual(6);
    const scopes = new Set(
      page.items.map((s) => (s.metadata.environment ? "environment" : s.metadata.project ? "project" : "org")),
    );
    expect([...scopes].sort()).toEqual(["environment", "org", "project"]);
    expect(new Set(page.items.map((s) => s.status.phase))).toContain("Degraded");
    expect(page.items.some((s) => s.status.needsReview === true)).toBe(true);
    expect(page.items.some((s) => (s.status.usedBy ?? []).length === 0)).toBe(true);
    // Only metadata: no field name or text that could carry a value.
    const text = JSON.stringify(page.items);
    expect(text).not.toMatch(/"(value|secret|password|token|plaintext)"\s*:/i);
    for (const s of page.items) expect(Object.keys(s.spec).sort()).toEqual(["key", "version"]);
  });

  it("uses the secretRef the storefront api app declares, and parents that exist", async () => {
    const client = await setup();
    const page = await client.get(SECRETS, { path });
    const database = page.items.find((s) => s.spec.key === "DATABASE_URL");
    expect(database?.metadata.uid).toBe(uid(KINDS.other, 0x40));
    const w = buildWorld(T0);
    for (const s of page.items) {
      if (s.metadata.environment) {
        const env = w.environments.find((e) => e.metadata.uid === s.metadata.environment);
        expect(env?.metadata.project).toBe(s.metadata.project);
      }
      for (const subject of s.status.usedBy ?? []) {
        if (subject.kind === "Application") expect(w.applications.some((a) => a.metadata.uid === subject.uid)).toBe(true);
        if (subject.kind === "Server") expect(w.servers.some((v) => v.metadata.uid === subject.uid)).toBe(true);
      }
    }
  });

  it("filters by project and environment, pages, and gets one secret", async () => {
    const client = await setup();
    const env = await client.get(SECRETS, { path, query: { environmentRef: ID.env.storefrontProd } });
    expect(env.items.map((s) => s.spec.key).sort()).toEqual(["DATABASE_URL", "STRIPE_API_KEY", "WEBHOOK_SIGNING_KEY"]);
    const project = await client.get(SECRETS, { path, query: { projectRef: ID.project.internalTools } });
    expect(project.items.map((s) => s.spec.key).sort()).toEqual(["CDN_TOKEN", "SMTP_PASSWORD"]);
    const all = await client.get(SECRETS, { path });
    const paged = await collectPages((pageToken) => client.get(SECRETS, { path, query: { pageSize: 2, pageToken } }));
    expect(paged.items.map((s) => s.metadata.uid)).toEqual(all.items.map((s) => s.metadata.uid));
    const one = await client.get("/api/v1/organizations/{orgId}/secret-refs/{secretRefId}", {
      path: { ...path, secretRefId: all.items[0]?.metadata.uid ?? "" },
    });
    expect(one.metadata.uid).toBe(all.items[0]?.metadata.uid);
  });

  it("is empty in the sandbox organization and answers an unknown secret with 404", async () => {
    const client = await setup();
    expect((await client.get(SECRETS, { path: { orgId: ID.org.sandbox } })).items).toEqual([]);
    const error = await client
      .get("/api/v1/organizations/{orgId}/secret-refs/{secretRefId}", { path: { ...path, secretRefId: uid(KINDS.other, 0xee) } })
      .catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(404);
  });

  it("follows the empty and fail scenarios", async () => {
    const empty = await setup({ empty: ["listSecrets", "listNotification"] });
    expect((await empty.get(SECRETS, { path })).items).toEqual([]);
    expect((await empty.get(NOTIFICATIONS, { path })).items).toEqual([]);
    const failing = await setup({ fail: ["listSecrets"] });
    const error = await failing.get(SECRETS, { path }).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(503);
  });
});

describe("dev mock: notifications", () => {
  it("lists channels in each delivery state, with no destination", async () => {
    const client = await setup();
    const page = await client.get(NOTIFICATIONS, { path });
    const statuses = new Set(page.items.map((c) => c.lastDeliveryStatus));
    expect(statuses).toEqual(new Set(["delivered", "failed", "pending", undefined]));
    expect(page.items.some((c) => c.enabled === false)).toBe(true);
    expect(page.items.some((c) => c.eventTypes.length > 3)).toBe(true);
    for (const c of page.items) {
      for (const event of c.eventTypes) expect(event).toMatch(/^example\.codename\.[a-z_.]+$/);
      expect(Object.keys(c)).not.toContain("endpoint");
    }
    const one = await client.get("/api/v1/organizations/{orgId}/notifications/{notificationId}", {
      path: { ...path, notificationId: page.items[0]?.uid ?? "" },
    });
    expect(one.name).toBe(page.items[0]?.name);
  });

  it("is empty in the sandbox organization", async () => {
    const client = await setup();
    expect((await client.get(NOTIFICATIONS, { path: { orgId: ID.org.sandbox } })).items).toEqual([]);
  });
});
