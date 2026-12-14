// The approvals mock, driven through the real API client like api.test.ts.
import { describe, expect, it } from "vitest";
import { createClient } from "../../../src/api/client";
import { ApiError } from "../../../src/api/errors";
import { collectPages } from "../../../src/api/paging";
import { createDevBearerSession } from "../../../src/session/dev-bearer";
import { createMockApi } from "../api";
import { ID } from "../fixtures";
import { DEFAULT_SCENARIO } from "../scenario";
import { APPROVAL_ID, EXTRA_PLAN_ID } from "./approvals";

const T0 = Date.parse("2026-12-15T03:00:00Z");

async function setup() {
  const api = createMockApi({ scenario: { ...DEFAULT_SCENARIO, latency: 0 }, now: () => T0, sleep: async () => undefined });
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

describe("approvals mock", () => {
  it("lists approvals across every state, each bound to a readable plan with its current digest", async () => {
    const client = await setup();
    const orgId = ID.org.main;
    const list = await collectPages((pageToken) =>
      client.get("/api/v1/organizations/{orgId}/approvals", { path: { orgId }, query: { pageSize: 100, pageToken } }),
    );
    expect(list.complete).toBe(true);
    expect(new Set(list.items.map((a) => a.status.phase))).toEqual(new Set(["Pending", "Approved", "Denied", "Expired", "Consumed"]));

    for (const approval of list.items) {
      const plan = await client.get("/api/v1/change-plans/{planId}", { path: { planId: approval.spec.planRef } });
      expect(plan.status.digest).toBe(approval.spec.planDigest);
      expect(approval.metadata.org).toBe(orgId);
    }
    const phases = new Map(list.items.map((a) => [a.metadata.uid, a.status.phase]));
    expect(phases.get(APPROVAL_ID.wikiPending)).toBe("Pending");
    // a superseded plan has a pending approval; a consumed approval's plan has the operation
    const superseded = await client.get("/api/v1/change-plans/{planId}", { path: { planId: EXTRA_PLAN_ID.webSuperseded } });
    expect(superseded.status.phase).toBe("Superseded");
    const consumed = await client.get("/api/v1/change-plans/{planId}", { path: { planId: ID.plan.apiDeploy } });
    expect(consumed.status.operationRef).toBe(ID.operation.apiDeploy);
  });

  it("decided approvals carry the decision time and actor", async () => {
    const client = await setup();
    const approval = await client.get("/api/v1/organizations/{orgId}/approvals/{approvalId}", {
      path: { orgId: ID.org.main, approvalId: APPROVAL_ID.adminApproved },
    });
    expect(approval.status.decidedAt).toBeDefined();
    expect(approval.status.actorRef).toBeDefined();
  });

  it("gives the empty organization an empty list and hides approvals of other organizations", async () => {
    const client = await setup();
    const empty = await client.get("/api/v1/organizations/{orgId}/approvals", { path: { orgId: ID.org.sandbox } });
    expect(empty.items).toEqual([]);
    await expect(
      client.get("/api/v1/organizations/{orgId}/approvals/{approvalId}", { path: { orgId: ID.org.sandbox, approvalId: APPROVAL_ID.wikiPending } }),
    ).rejects.toBeInstanceOf(ApiError);
  });

  it("pages with a small page size", async () => {
    const client = await setup();
    const first = await client.get("/api/v1/organizations/{orgId}/approvals", { path: { orgId: ID.org.main }, query: { pageSize: 3 } });
    expect(first.items).toHaveLength(3);
    expect(first.nextPageToken).toBeDefined();
  });
});
