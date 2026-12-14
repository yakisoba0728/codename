import { describe, expect, it } from "vitest";
import { href, parseRoute, ROUTES, type RouteRef } from "./routes";

describe("hash router", () => {
  it("treats an empty hash as the overview", () => {
    expect(parseRoute("")).toMatchObject({ name: "overview", params: {} });
    expect(parseRoute("#")).toMatchObject({ name: "overview" });
    expect(parseRoute("#/")).toMatchObject({ name: "overview" });
  });

  it("extracts and decodes parameters", () => {
    expect(parseRoute("#/orgs/a%2Fb/servers/s%201")).toEqual({
      name: "server",
      params: { org: "a/b", server: "s 1" },
      query: {},
    });
  });

  it("reads the query after the path", () => {
    expect(parseRoute("#/operations?org=o1&app=a1&org=ignored")).toEqual({
      name: "operations",
      params: {},
      query: { org: "o1", app: "a1" },
    });
  });

  it("returns notFound for unknown, malformed or relative paths", () => {
    expect(parseRoute("#/nope").name).toBe("notFound");
    expect(parseRoute("#/orgs/x").name).toBe("notFound");
    expect(parseRoute("#/orgs/%E0%A4%A/servers").name).toBe("notFound");
    expect(parseRoute("#main").name).toBe("notFound");
  });

  it("round-trips every pattern through href and parseRoute", () => {
    for (const [name, pattern] of Object.entries(ROUTES)) {
      const params = Object.fromEntries(
        pattern
          .split("/")
          .filter((s) => s.startsWith(":"))
          .map((s) => [s.slice(1), `${s.slice(1)} ?#/%`]),
      );
      const ref = { name, params, query: { q: "a b" } } as unknown as RouteRef;
      const parsed = parseRoute(href(ref));
      expect(parsed).toEqual({ name, params, query: { q: "a b" } });
    }
  });

  it("encodes parameters so they cannot leave their segment", () => {
    expect(href({ name: "server", params: { org: "../x", server: "a/b?c#d" } })).toBe(
      "#/orgs/..%2Fx/servers/a%2Fb%3Fc%23d",
    );
  });
});
