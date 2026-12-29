import { describe, expect, it, vi } from "vitest";
import { fakeFetch, json, ndjson, problem } from "../../test/fake-fetch";
import { createDevBearerSession } from "../session/dev-bearer";
import { buildUrl, createClient } from "./client";
import { ApiError } from "./errors";

function client(routes: Parameters<typeof fakeFetch>[0], onUnauthorized = vi.fn()) {
  const fake = fakeFetch(routes);
  return {
    api: createClient({ session: createDevBearerSession(), fetch: fake.fetch, language: () => "en", onUnauthorized }),
    calls: fake.calls,
    onUnauthorized,
  };
}

describe("API client", () => {
  it("fills path parameters, encodes them and drops empty query values", () => {
    expect(
      buildUrl("/api/v1/organizations/{orgId}/servers", {
        path: { orgId: "a/b" },
        query: { pageSize: 100, pageToken: undefined, role: "" },
      }),
    ).toBe("/api/v1/organizations/a%2Fb/servers?pageSize=100");
  });

  it("refuses path parameters the URL parser would resolve as dot segments", () => {
    for (const orgId of ["", ".", ".."]) {
      expect(() => buildUrl("/api/v1/organizations/{orgId}", { path: { orgId } })).toThrow(ApiError);
    }
  });

  it("returns the typed JSON body and sends Accept-Language", async () => {
    const { api, calls } = client({ "GET /api/v1/organizations": json({ items: [] }) });
    await expect(api.get("/api/v1/organizations", { query: { pageSize: 5 } })).resolves.toEqual({ items: [] });
    expect(calls[0]?.url).toBe("/api/v1/organizations?pageSize=5");
    expect(calls[0]?.headers["accept-language"]).toBe("en");
    expect(calls[0]?.headers.accept).toBe("application/json");
  });

  it("reports invalid JSON separately from a network outage", async () => {
    const { api } = client({
      "GET /api/v1/access": () => new Response("{", { headers: { "content-type": "application/json; charset=utf-8" } }),
    });
    await expect(api.get("/api/v1/access")).rejects.toMatchObject({ kind: "protocol", status: 200, retryable: false });
  });

  it("cancels an unexpected body instead of reading a stream as a JSON document", async () => {
    const cancel = vi.fn();
    const { api } = client({
      "GET /api/v1/access": () => new Response(new ReadableStream({ cancel }), {
        headers: { "content-type": "application/json-seq" },
      }),
    });
    await expect(api.get("/api/v1/access")).rejects.toMatchObject({ kind: "protocol" });
    expect(cancel).toHaveBeenCalledTimes(1);
  });

  it.each([
    [429, "12", 12000],
    [503, "3", 3000],
    [503, "1.5", undefined],
    [429, "-2", undefined],
    [400, "60", undefined],
  ] as const)("reads the server delay for %i with Retry-After %s", async (status, value, expected) => {
    const { api } = client({
      "GET /api/v1/access": () => new Response(null, { status, headers: { "retry-after": value } }),
    });
    await expect(api.get("/api/v1/access")).rejects.toMatchObject({ status, retryAfterMs: expected });
  });

  it("surfaces problem details with the stable code", async () => {
    const { api } = client({
      "GET /api/v1/access": problem(403, "E-AUTHZ-001", "Forbidden", {
        retryable: false,
        remedies: [{ action: "reauthenticate" }],
      }),
    });
    const error = await api.get("/api/v1/access").catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({ kind: "problem", status: 403, code: "E-AUTHZ-001", message: "Forbidden" });
    expect((error as ApiError).problem?.remedies?.[0]?.action).toBe("reauthenticate");
    expect((error as ApiError).requestId).toBe("00000000-0000-4000-8000-0000000000aa");
  });

  it("degrades a body without a valid code to the HTTP status", async () => {
    const { api } = client({
      "GET /api/v1/access": new Response("<html>bad gateway</html>", { status: 502, headers: { "content-type": "text/html" } }),
      "GET /api/v1/auth/session": json({ title: "x", status: 500, code: "not-a-code", retryable: true }, 500),
    });
    await expect(api.get("/api/v1/access")).rejects.toMatchObject({ kind: "http", status: 502, code: undefined });
    await expect(api.get("/api/v1/auth/session")).rejects.toMatchObject({ kind: "http", status: 500 });
  });

  it("wraps a failed fetch as a network error and lets aborts through", async () => {
    const failing = createClient({
      session: createDevBearerSession(),
      fetch: () => Promise.reject(new TypeError("Failed to fetch")),
    });
    await expect(failing.get("/api/v1/access")).rejects.toMatchObject({ kind: "network", status: 0, retryable: true });

    const aborting = createClient({
      session: createDevBearerSession(),
      fetch: () => Promise.reject(new DOMException("aborted", "AbortError")),
    });
    await expect(aborting.get("/api/v1/access")).rejects.toMatchObject({ name: "AbortError" });
  });

  it("rejects a success response that is not JSON", async () => {
    const { api } = client({ "GET /api/v1/access": new Response("ok", { headers: { "content-type": "text/plain" } }) });
    await expect(api.get("/api/v1/access")).rejects.toMatchObject({ kind: "protocol" });
  });

  it("reports 401 on an authenticated request, but not a failed login", async () => {
    const { api, onUnauthorized } = client({
      "GET /api/v1/access": problem(401, "E-AUTH-001", "Unauthorized"),
      "POST /api/v1/auth/login": problem(401, "E-AUTH-001", "Unauthorized"),
    });
    await expect(api.post("/api/v1/auth/login", { body: { account: "a", password: "b" } })).rejects.toBeInstanceOf(ApiError);
    expect(onUnauthorized).not.toHaveBeenCalled();
    await expect(api.get("/api/v1/access")).rejects.toMatchObject({ code: "E-AUTH-001" });
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });

  it("streams NDJSON records with the NDJSON Accept header", async () => {
    const { api, calls } = client({
      "GET /api/v1/operations/op1/stream": () => ndjson([
        '{"kind":"progress","cursor":"c1","at":"2026-12-14T00:00:00Z","phase":"Build","operationRef":"op1"}\n',
        '{"kind":"end","at":"2026-12-14T00:00:01Z","reason":"complete"}\n',
      ]),
    });
    const kinds: string[] = [];
    for await (const record of api.stream("/api/v1/operations/{operationId}/stream", { path: { operationId: "op1" } })) {
      kinds.push(record.kind);
    }
    expect(kinds).toEqual(["progress", "end"]);
    expect(calls[0]?.headers.accept).toBe("application/x-ndjson");
  });
});
