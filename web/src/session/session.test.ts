import { describe, expect, it } from "vitest";
import { createClient } from "../api/client";
import { finishLogin, loadSignedIn, signOut } from "../app/auth";
import { fakeFetch, json, ndjson } from "../../test/fake-fetch";
import { createCookieSession } from "./cookie";
import { createDevBearerSession } from "./dev-bearer";

const issued = {
  publicExposure: false,
  session: { subjectRef: "00000000-0000-4000-8000-000000000001", expiresAt: "2026-12-14T12:00:00Z", mfaVerified: true },
};

function setup(session: ReturnType<typeof createCookieSession>) {
  const fake = fakeFetch({
    "GET /api/v1/access": json({}),
    "POST /api/v1/auth/logout": new Response(null, { status: 204 }),
  });
  return { client: createClient({ session, fetch: fake.fetch }), calls: fake.calls };
}

describe("cookie session (shipped)", () => {
  it("sends the web client header and same-origin credentials, never Authorization", async () => {
    const session = createCookieSession();
    session.accept({ ...issued, sessionToken: "must-be-dropped", csrfToken: "csrf-1" });
    const { client, calls } = setup(session);

    await client.get("/api/v1/access");
    const [get] = calls;
    expect(get?.headers["x-codename-client"]).toBe("web");
    expect(get?.headers.authorization).toBeUndefined();
    expect(get?.headers["x-csrf-token"]).toBeUndefined();
    expect(get?.init).toMatchObject({ credentials: "same-origin", mode: "same-origin", redirect: "error" });
  });

  it("adds the CSRF token to state-changing requests only", async () => {
    const session = createCookieSession();
    session.accept({ ...issued, csrfToken: "csrf-1" });
    const { client, calls } = setup(session);

    await client.post("/api/v1/auth/logout", { body: {} });
    expect(calls[0]?.headers["x-csrf-token"]).toBe("csrf-1");
    expect(calls[0]?.headers.authorization).toBeUndefined();
    expect(calls[0]?.headers["x-codename-client"]).toBe("web");
  });

  it("asks finishLogin for the cookie transport and forgets the CSRF token on clear", () => {
    const session = createCookieSession();
    expect(session.finishLoginFields()).toEqual({ sessionTransport: "cookie" });
    session.accept({ ...issued, csrfToken: "csrf-1" });
    session.clear();
    expect(session.requestHeaders("POST")).toEqual({});
    expect(session.mayHaveSession()).toBe(true);
  });

  it("takes a CSRF token from getSession after a reload", () => {
    const session = createCookieSession();
    session.confirm({ ...issued.session, csrfToken: "csrf-2" });
    expect(session.requestHeaders("POST")).toEqual({ "X-CSRF-Token": "csrf-2" });
  });
});

describe("cookie session against the contract (R-1, R-4)", () => {
  const status = issued.session;

  it("asks for the cookie transport and keeps only the CSRF token from the reply", async () => {
    const session = createCookieSession();
    const fake = fakeFetch({
      "POST /api/v1/auth/login/verify": json({ ...issued, csrfToken: "csrf-login" }),
      "POST /api/v1/auth/logout": new Response(null, { status: 204 }),
    });
    const client = createClient({ session, fetch: fake.fetch });

    await finishLogin(client, session, { challengeToken: "c".repeat(43), totp: "123456" });
    expect(fake.calls[0]?.body).toEqual({ challengeToken: "c".repeat(43), totp: "123456", sessionTransport: "cookie" });

    await signOut(client, session);
    expect(fake.calls[1]?.headers["x-csrf-token"]).toBe("csrf-login");
    expect(fake.calls[1]?.headers.authorization).toBeUndefined();
  });

  it("recovers the CSRF token from getSession after a reload, then signs out with it", async () => {
    // A reload builds a new session object: the HttpOnly cookie survived, the token did not.
    const session = createCookieSession();
    expect(session.requestHeaders("POST")).toEqual({});
    const fake = fakeFetch({
      "GET /api/v1/auth/session": json({ ...status, csrfToken: "csrf-after-reload" }),
      "GET /api/v1/access": json({}),
      "GET /api/v1/organizations": json({ items: [] }),
      "POST /api/v1/auth/logout": new Response(null, { status: 204 }),
    });
    const client = createClient({ session, fetch: fake.fetch });

    await loadSignedIn(client, session, new AbortController().signal);
    await signOut(client, session);

    const logout = fake.calls.find((c) => c.path === "/api/v1/auth/logout");
    expect(logout?.headers["x-csrf-token"]).toBe("csrf-after-reload");
    expect(logout?.init).toMatchObject({ credentials: "same-origin", mode: "same-origin" });
    for (const call of fake.calls) {
      expect(call.headers["x-codename-client"]).toBe("web");
      expect(call.headers.authorization).toBeUndefined();
      if (call.method === "GET") expect(call.headers["x-csrf-token"]).toBeUndefined();
    }
    // Signing out forgets the token; the next page starts from getSession again.
    expect(session.requestHeaders("POST")).toEqual({});
  });

  it("opens NDJSON streams as same-origin web reads without the CSRF token", async () => {
    const session = createCookieSession();
    session.accept({ ...issued, csrfToken: "csrf-1" });
    const fake = fakeFetch({
      "GET /api/v1/operations/op1/stream": () => ndjson(['{"kind":"end","at":"2026-12-14T00:00:01Z","reason":"revoked"}\n']),
    });
    const client = createClient({ session, fetch: fake.fetch });
    const reasons: string[] = [];
    for await (const record of client.stream("/api/v1/operations/{operationId}/stream", { path: { operationId: "op1" } })) {
      if (record.kind === "end") reasons.push(record.reason);
    }
    expect(reasons).toEqual(["revoked"]);
    const [call] = fake.calls;
    expect(call?.headers["x-codename-client"]).toBe("web");
    expect(call?.headers["x-csrf-token"]).toBeUndefined();
    expect(call?.headers.authorization).toBeUndefined();
    expect(call?.init).toMatchObject({ credentials: "same-origin", mode: "same-origin" });
  });

  it("keeps the CSRF token when a getSession reply carries none", () => {
    const session = createCookieSession();
    session.accept({ ...issued, csrfToken: "csrf-1" });
    session.confirm(status);
    expect(session.requestHeaders("POST")).toEqual({ "X-CSRF-Token": "csrf-1" });
    expect(session.requestHeaders("get")).toEqual({});
  });
});

describe("dev bearer session (development proxy only)", () => {
  it("reports a missing login credential and drops the previous session", () => {
    const session = createDevBearerSession();
    session.accept({ ...issued, sessionToken: "previous" });
    expect(() => session.accept(issued)).toThrowError(expect.objectContaining({ kind: "protocol" }));
    expect(session.mayHaveSession()).toBe(false);
    expect(session.requestHeaders("GET")).toEqual({});
  });

  it("sends the in-memory token as a bearer credential and no CSRF token", async () => {
    const session = createDevBearerSession();
    expect(session.mayHaveSession()).toBe(false);
    session.accept({ ...issued, sessionToken: "tok" });
    const { client, calls } = setup(session);

    await client.post("/api/v1/auth/logout", { body: {} });
    expect(calls[0]?.headers.authorization).toBe("Bearer tok");
    expect(calls[0]?.headers["x-csrf-token"]).toBeUndefined();
    expect(calls[0]?.headers["x-codename-client"]).toBe("web");
    expect(session.finishLoginFields()).toEqual({});

    session.clear();
    expect(session.mayHaveSession()).toBe(false);
    expect(session.requestHeaders("GET")).toEqual({});
  });
});
