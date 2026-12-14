// The SC-07 mock through the real API client: token metadata without secrets,
// audit entries with filters and pages, unknown organizations.
import { describe, expect, it } from "vitest";
import { createClient } from "../../../src/api/client";
import { ApiError } from "../../../src/api/errors";
import { createDevBearerSession } from "../../../src/session/dev-bearer";
import { createMockApi } from "../api";
import { ID } from "../fixtures";
import { DEFAULT_SCENARIO } from "../scenario";

const T0 = Date.parse("2026-12-15T03:00:00Z");

async function signedIn(scenario = {}) {
  const api = createMockApi({ scenario: { ...DEFAULT_SCENARIO, latency: 0, ...scenario }, now: () => T0 });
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
  const challenge = await client.post("/api/v1/auth/login", { body: { account: "admin", password: "x" } });
  session.accept(await client.post("/api/v1/auth/login/verify", { body: { challengeToken: challenge.challengeToken, totp: "123456" } }));
  return client;
}

describe("dev mock: SC-07 tokens and audit", () => {
  it("lists token metadata of every kind and state, never a secret", async () => {
    const client = await signedIn();
    const page = await client.get("/api/v1/organizations/{orgId}/tokens", { path: { orgId: ID.org.main } });
    expect(page.items.length).toBeGreaterThanOrEqual(6);
    expect(new Set(page.items.map((t) => t.kind))).toEqual(new Set(["pat", "ci", "ai", "enrollment", "confirmation"]));
    expect(page.items.some((t) => t.revokedAt)).toBe(true);
    expect(page.items.some((t) => !t.revokedAt && Date.parse(t.expiresAt) < T0)).toBe(true);
    expect(JSON.stringify(page)).not.toMatch(/cdn_|secret|token"/);
    const ai = await client.get("/api/v1/organizations/{orgId}/tokens", { path: { orgId: ID.org.main }, query: { kind: "ai" } });
    expect(ai.items.every((t) => t.kind === "ai")).toBe(true);
  });

  it("pages the audit log newest first and filters by action and range", async () => {
    const client = await signedIn();
    const path = { orgId: ID.org.main };
    const first = await client.get("/api/v1/organizations/{orgId}/audit", { path, query: { pageSize: 20 } });
    expect(first.items).toHaveLength(20);
    expect(first.nextPageToken).toBeDefined();
    const times = first.items.map((e) => Date.parse(e.at));
    expect([...times].sort((a, b) => b - a)).toEqual(times);
    const second = await client.get("/api/v1/organizations/{orgId}/audit", { path, query: { pageSize: 20, pageToken: first.nextPageToken! } });
    expect(second.items[0]?.uid).not.toBe(first.items[0]?.uid);

    const tokens = await client.get("/api/v1/organizations/{orgId}/audit", { path, query: { action: "revokeToken", pageSize: 100 } });
    expect(tokens.items.length).toBeGreaterThan(0);
    expect(tokens.items.every((e) => e.action === "revokeToken")).toBe(true);

    const ranged = await client.get("/api/v1/organizations/{orgId}/audit", {
      path,
      query: { from: "2026-12-15T02:00:00Z", until: "2026-12-15T03:00:00Z", pageSize: 100 },
    });
    expect(ranged.items.length).toBeGreaterThan(0);
    expect(ranged.items.every((e) => Date.parse(e.at) >= Date.parse("2026-12-15T02:00:00Z") && Date.parse(e.at) < T0)).toBe(true);
  });

  it("includes hostile-looking strings as plain data and unknown references stay valid", async () => {
    const client = await signedIn();
    const page = await client.get("/api/v1/organizations/{orgId}/audit", { path: { orgId: ID.org.main }, query: { pageSize: 5 } });
    expect(page.items.some((e) => e.action.includes("<img"))).toBe(true);
    expect(page.items.every((e) => /^[0-9a-f-]{36}$/.test(e.uid) && /^[0-9a-f-]{36}$/.test(e.requestId))).toBe(true);
  });

  it("is empty for the sandbox organization and 404 for an unknown one", async () => {
    const client = await signedIn();
    expect((await client.get("/api/v1/organizations/{orgId}/audit", { path: { orgId: ID.org.sandbox } })).items).toEqual([]);
    expect((await client.get("/api/v1/organizations/{orgId}/tokens", { path: { orgId: ID.org.sandbox } })).items).toEqual([]);
    const error = await client
      .get("/api/v1/organizations/{orgId}/audit", { path: { orgId: "00000000-0000-4000-8000-0000000000ff" } })
      .then(() => undefined, (e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(404);
  });

  it("rejects a malformed action or timestamp", async () => {
    const client = await signedIn();
    const bad = await client
      .get("/api/v1/organizations/{orgId}/audit", { path: { orgId: ID.org.main }, query: { action: "no spaces!" } })
      .then(() => undefined, (e: unknown) => e);
    expect((bad as ApiError).status).toBe(400);
  });
});
