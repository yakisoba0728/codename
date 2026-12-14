import { describe, expect, it } from "vitest";
import { createClient } from "../api/client";
import { fakeFetch, json } from "../../test/fake-fetch";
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

describe("dev bearer session (development proxy only)", () => {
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
