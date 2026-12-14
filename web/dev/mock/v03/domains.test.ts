// The SC-12 mock handlers, driven through the real API client without a network.
import { describe, expect, it } from "vitest";
import { createClient, type ApiClient } from "../../../src/api/client";
import { createDevBearerSession } from "../../../src/session/dev-bearer";
import { createMockApi } from "../api";
import { DEFAULT_SCENARIO } from "../scenario";
import { ID } from "../fixtures";
import { ACCOUNT, buildDomainsDemo, TUNNEL } from "./domains";

const T0 = Date.parse("2026-12-15T03:00:00Z");

async function setup(): Promise<ApiClient> {
  const api = createMockApi({ scenario: { ...DEFAULT_SCENARIO, latency: 0 }, now: () => T0, sleep: async () => undefined });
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

describe("SC-12 mock", () => {
  it("lists tunnels in different states and reads one by ID", async () => {
    const client = await setup();
    const page = await client.get("/api/v1/organizations/{orgId}/tunnels", { path: { orgId: ID.org.main } });
    expect(page.items.map((t) => t.status.phase).sort()).toEqual(["Connected", "Deleted", "Disconnected", "Rotating"]);
    const wiki = await client.get("/api/v1/organizations/{orgId}/tunnels/{tunnelId}", { path: { orgId: ID.org.main, tunnelId: TUNNEL.wiki } });
    expect(wiki.metadata.name).toBe("k3s-prod-tunnel");
    expect(wiki.status.connectorCount).toBe(2);
  });

  it("ties tunnels to accounts and the demo route's tunnel", async () => {
    const client = await setup();
    const tunnels = await client.get("/api/v1/organizations/{orgId}/tunnels", { path: { orgId: ID.org.main } });
    const accounts = await client.get("/api/v1/organizations/{orgId}/provider-accounts", { path: { orgId: ID.org.main } });
    const known = new Set(accounts.items.map((a) => a.metadata.uid));
    expect(tunnels.items.every((t) => known.has(t.spec.providerAccountRef))).toBe(true);
    expect(accounts.items.map((a) => a.spec.type).sort()).toEqual(["cloudflare", "tailscale"]);
    const account = await client.get("/api/v1/organizations/{orgId}/provider-accounts/{providerAccountId}", {
      path: { orgId: ID.org.main, providerAccountId: ACCOUNT.cloudflare },
    });
    expect(account.status.phase).toBe("Ready");
    // fixtures.ts's wiki route points at the first tunnel
    const routes = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
      path: { orgId: ID.org.main, projectId: ID.project.internalTools, environmentId: ID.env.toolsProd },
    });
    expect(routes.items.map((r) => r.spec.exposure.tunnelRef)).toContain(TUNNEL.wiki);
  });

  it("answers an empty organization and 404s unknown IDs", async () => {
    const client = await setup();
    expect((await client.get("/api/v1/organizations/{orgId}/tunnels", { path: { orgId: ID.org.sandbox } })).items).toEqual([]);
    await expect(
      client.get("/api/v1/organizations/{orgId}/tunnels/{tunnelId}", { path: { orgId: ID.org.main, tunnelId: "00000000-0000-4000-8000-0000000000ff" } }),
    ).rejects.toMatchObject({ status: 404 });
  });

  it("keeps the demo times relative to now", () => {
    const demo = buildDomainsDemo(T0);
    expect(Date.parse(demo.tunnels[0]!.status.lastCheckedAt!)).toBeLessThan(T0);
  });
});
