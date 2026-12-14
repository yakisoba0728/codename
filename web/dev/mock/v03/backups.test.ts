// The SC-13 mock, called through the real API client with a direct fetch.
import { describe, expect, it } from "vitest";
import { createClient } from "../../../src/api/client";
import { ApiError } from "../../../src/api/errors";
import { createDevBearerSession } from "../../../src/session/dev-bearer";
import { createMockApi } from "../api";
import { DEFAULT_SCENARIO, type Scenario } from "../scenario";
import { BACKUP_IDS, DESTINATION_IDS, POLICY_IDS } from "./backups";

const NOW = Date.parse("2026-12-15T03:00:00Z");

async function signedInClient(scenario: Partial<Scenario> = {}) {
  const api = createMockApi({ scenario: { ...DEFAULT_SCENARIO, latency: 0, ...scenario }, now: () => NOW, sleep: async () => undefined });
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
    return new Response(typeof reply.body === "string" ? reply.body : null, { status: reply.status, headers: reply.headers });
  };
  const session = createDevBearerSession();
  const client = createClient({ session, fetch: fetch as typeof globalThis.fetch });
  const challenge = await client.post("/api/v1/auth/login", { body: { account: "admin", password: "anything" } });
  session.accept(await client.post("/api/v1/auth/login/verify", { body: { challengeToken: challenge.challengeToken, totp: "123456" } }));
  return client;
}

describe("SC-13 mock", () => {
  it("serves CP and app policies, backups and destinations that refer to each other", async () => {
    const client = await signedInClient();
    const policies = await client.get("/api/v1/backup-policies", {});
    const backups = await client.get("/api/v1/backups", {});
    const destinations = await client.get("/api/v1/backup-destinations", {});

    const destinationIds = new Set(destinations.items.map((d) => d.uid));
    const policyIds = new Set(policies.items.map((p) => p.metadata.uid));
    for (const p of policies.items) {
      expect(destinationIds.has(p.spec.destinationRef)).toBe(true);
      if (p.spec.recoveryCheckpoint) expect(destinationIds.has(p.spec.recoveryCheckpoint.destinationRef)).toBe(true);
    }
    for (const b of backups.items) expect(policyIds.has(b.spec.policyRef)).toBe(true);

    expect(policies.items.filter((p) => p.spec.recoveryCheckpoint)).toHaveLength(1);
    expect(policies.items.length).toBeGreaterThan(1);
    const phases = new Set(backups.items.map((b) => b.status.phase));
    expect(phases).toContain("Verified");
    expect(phases).toContain("Failed");
    // a destination that was never verified, and one that was
    expect(destinations.items.some((d) => d.checkedAt === undefined)).toBe(true);
    expect(destinations.items.some((d) => d.checkedAt !== undefined)).toBe(true);
  });

  it("reads one backup, policy and destination, and 404s an unknown ID", async () => {
    const client = await signedInClient();
    expect((await client.get("/api/v1/backups/{backupId}", { path: { backupId: BACKUP_IDS.cpVerified } })).status.phase).toBe("Verified");
    expect((await client.get("/api/v1/backup-policies/{backupPolicyId}", { path: { backupPolicyId: POLICY_IDS.cp } })).spec.schedule).toBe("daily");
    expect((await client.get("/api/v1/backup-destinations/{targetId}", { path: { targetId: DESTINATION_IDS.cp } })).name).toBe("cp-backups");
    const missing = await client
      .get("/api/v1/backups/{backupId}", { path: { backupId: "00000000-0000-4000-8000-000000000f99" } })
      .catch((error: unknown) => error);
    expect(missing).toBeInstanceOf(ApiError);
    expect((missing as ApiError).status).toBe(404);
    expect((missing as ApiError).problem?.code).toBe("E-RES-001");
  });

  it("follows the empty and fail scenarios", async () => {
    const empty = await signedInClient({ empty: ["listBackup"] });
    expect((await empty.get("/api/v1/backups", {})).items).toEqual([]);
    const fail = await signedInClient({ fail: ["listBackupDestination"] });
    await expect(fail.get("/api/v1/backup-destinations", {})).rejects.toBeInstanceOf(ApiError);
  });
});
