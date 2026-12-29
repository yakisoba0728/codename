import { describe, expect, it } from "vitest";
import {
  attentionRank,
  certificateOf,
  dnsSummaryOf,
  indexRoutes,
  loadDomains,
  loadRouteNames,
  ownershipOf,
  recordDiffers,
  routeFacts,
  routeFilters,
  routeQuery,
  selectRoute,
  sortRoutes,
  tlsRowOf,
  visibleRoutes,
} from "./domains";
import { createClient } from "../../api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json } from "../../../test/fake-fetch";
import {
  APPS_PATH, application, condition, ENV_ID, ORG_ID, PROJECT_ID, ROUTE_ID, ROUTES_PATH, routeWith, TUNNEL_ID, tunnelWith,
} from "../../../test/fixtures";

const NOW = Date.parse("2026-12-15T00:00:00Z");
const inDays = (days: number) => new Date(NOW + days * 86_400_000).toISOString();

describe("TLS row (05 §6.4)", () => {
  it("follows the exposure path and where the browser's TLS ends", () => {
    expect(tlsRowOf(routeWith())).toBe("edge");
    expect(tlsRowOf(routeWith({ status: { tlsTermination: "edge" } }))).toBe("edge");
    expect(tlsRowOf(routeWith({ status: { tlsTermination: "cloudflare" } }))).toBe("edgeCloudflare");
    expect(tlsRowOf(routeWith({ spec: { exposure: { mode: "tunnel" } }, status: { tlsTermination: "cloudflare" } }))).toBe("tunnel");
  });
});

describe("ownership", () => {
  it("is pending while a TXT challenge waits, with the challenge", () => {
    const challenge = { txtName: "_codename-verify.shop.example.com", txtValue: "abc", expiresAt: inDays(7) };
    const result = ownershipOf(routeWith({ status: { ownershipChallenge: challenge } }));
    expect(result.state).toBe("pending");
    expect(result.challenge).toEqual(challenge);
  });

  it("reads the DNSVerified condition", () => {
    expect(ownershipOf(routeWith({ conditions: [condition("DNSVerified", "True", "TXTVerified")] }))).toMatchObject({ state: "verified", reason: "TXTVerified" });
    expect(ownershipOf(routeWith({ conditions: [condition("DNSVerified", "False", "OwnershipUnverified")] }))).toMatchObject({ state: "failed", reason: "OwnershipUnverified" });
    expect(ownershipOf(routeWith({ conditions: [condition("DNSVerified", "Unknown", "Checking")] })).state).toBe("unknown");
  });

  it("infers nothing when the route reports nothing", () => {
    expect(ownershipOf(routeWith({ phase: "Ready" }))).toEqual({ state: "unknown", reason: undefined, challenge: undefined });
  });
});

describe("certificate", () => {
  it("is failed when CertificateReady is False, whatever the expiry", () => {
    const route = routeWith({ conditions: [condition("CertificateReady", "False", "AcmeFailed")], status: { certificateExpiresAt: inDays(60) } });
    expect(certificateOf(route, NOW)).toMatchObject({ kind: "failed", reason: "AcmeFailed", days: 60 });
  });

  it("is ready, expiring or expired by its expiry", () => {
    expect(certificateOf(routeWith({ status: { certificateExpiresAt: inDays(60) } }), NOW)).toMatchObject({ kind: "ready", days: 60 });
    expect(certificateOf(routeWith({ status: { certificateExpiresAt: inDays(13) } }), NOW).kind).toBe("expiring");
    expect(certificateOf(routeWith({ status: { certificateExpiresAt: inDays(14) } }), NOW).kind).toBe("ready");
    expect(certificateOf(routeWith({ status: { certificateExpiresAt: inDays(-2) } }), NOW)).toMatchObject({ kind: "expired", days: -2 });
  });

  it("distinguishes a few hours in the past and future and expires at the exact boundary", () => {
    const at = (days: number) => certificateOf(routeWith({ status: { certificateExpiresAt: inDays(days) } }), NOW);
    expect(at(-0.5)).toMatchObject({ kind: "expired", days: 0 });
    expect(at(0)).toMatchObject({ kind: "expired", days: 0 });
    expect(at(0.5)).toMatchObject({ kind: "expiring", days: 0 });
    expect(at(13.99).kind).toBe("expiring");
    expect(at(-1.5)).toMatchObject({ kind: "expired", days: -1 });
  });

  it("trusts CertificateReady=True without an expiry, calls a tunnel route managed, and otherwise says unknown", () => {
    expect(certificateOf(routeWith({ conditions: [condition("CertificateReady", "True", "Issued")] }), NOW).kind).toBe("ready");
    expect(certificateOf(routeWith({ spec: { exposure: { mode: "tunnel" } } }), NOW).kind).toBe("managed");
    expect(certificateOf(routeWith(), NOW).kind).toBe("unknown");
  });
});

describe("DNS observation", () => {
  it("summarizes the worst record", () => {
    expect(dnsSummaryOf(routeWith())).toBe("unknown");
    expect(dnsSummaryOf(routeWith({ status: { dnsRecords: [{ phase: "Verified" }, { phase: "Verified" }] } }))).toBe("verified");
    expect(dnsSummaryOf(routeWith({ status: { dnsRecords: [{ phase: "Verified" }, { phase: "Propagating" }] } }))).toBe("pending");
    expect(dnsSummaryOf(routeWith({ status: { dnsRecords: [{ phase: "Propagating" }, { phase: "Orphaned" }] } }))).toBe("failed");
  });

  it("flags a managed record whose observed value differs", () => {
    expect(recordDiffers({ phase: "Failed", managedValue: "a", observedValue: "b" })).toBe(true);
    expect(recordDiffers({ phase: "Verified", managedValue: "a", observedValue: "a" })).toBe(false);
    expect(recordDiffers({ phase: "Pending", managedValue: "a" })).toBe(false);
  });
});

describe("ordering and selection", () => {
  const healthy = routeWith({
    uid: "r-ok",
    host: "ok.example.com",
    conditions: [condition("DNSVerified", "True", "ZoneVerified"), condition("CertificateReady", "True", "Issued")],
    status: { certificateExpiresAt: inDays(60), dnsRecords: [{ phase: "Verified" }] },
  });
  const failed = routeWith({ uid: "r-bad", host: "bad.example.com", conditions: [condition("DNSVerified", "False", "OwnershipUnverified")] });
  const pending = routeWith({
    uid: "r-pending",
    host: "new.example.com",
    phase: "Pending",
    status: { ownershipChallenge: { txtName: "n", txtValue: "v", expiresAt: inDays(7) } },
  });
  const unknown = routeWith({ uid: "r-unknown", host: "a-unknown.example.com" });

  it("ranks failures, then pending, then unverified, then healthy", () => {
    expect(attentionRank(failed, NOW)).toBe(0);
    expect(attentionRank(pending, NOW)).toBe(2);
    expect(attentionRank(unknown, NOW)).toBe(3);
    expect(attentionRank(healthy, NOW)).toBe(4);
    expect(sortRoutes([healthy, unknown, pending, failed], NOW).map((r) => r.metadata.uid)).toEqual(["r-bad", "r-pending", "r-unknown", "r-ok"]);
  });

  it("defaults only without an explicit route and never redirects an absent ID to a different host", () => {
    const sorted = sortRoutes([healthy, failed], NOW);
    expect(selectRoute(sorted, "r-ok")?.metadata.uid).toBe("r-ok");
    expect(selectRoute(sorted, "missing")).toBeUndefined();
    expect(selectRoute(sorted, undefined)?.metadata.uid).toBe("r-bad");
    expect(selectRoute([], undefined)).toBeUndefined();
  });
});

describe("domain triage", () => {
  it("marks an expired TXT as urgent even while the API is waiting for ownership", () => {
    const challenge = { txtName: "_codename-verify.shop.example.com", txtValue: "v", expiresAt: inDays(0) };
    const route = routeWith({ status: { ownershipChallenge: challenge } });
    expect(routeFacts(route, NOW)).toMatchObject({ priority: 0, challengeExpired: true, ownership: { state: "pending" } });
    expect(routeFacts(route, NOW - 1).challengeExpired).toBe(false);
  });

  it("filters by related names and DNS values, keeping filters in a selected route's link", () => {
    const app = application();
    const route = routeWith({
      spec: { exposure: { mode: "tunnel", tunnelRef: TUNNEL_ID } },
      status: { dnsRecords: [{ phase: "Verified", managedValue: "first", observedValue: "second" }] },
    });
    const index = indexRoutes([route, routeWith({ uid: "other" })], NOW, {
      apps: new Map([[app.metadata.uid, app]]),
      tunnels: new Map([[TUNNEL_ID, tunnelWith(TUNNEL_ID, "seoul", "Connected")]]),
      incomplete: false,
    });
    const filters = routeFilters({ q: "API seoul SeCond", mode: "tunnel", status: "mismatch", sort: "host" });
    expect(visibleRoutes(index, filters).map((row) => row.route.metadata.uid)).toEqual([ROUTE_ID]);
    expect(routeFilters(routeQuery(ROUTE_ID, filters))).toEqual(filters);
    expect(routeFilters({ sort: "bogus", mode: "bogus", status: "bogus" })).toEqual(routeFilters({}));
  });

  it("orders by timestamps instead of relative labels, with absent dates last", () => {
    const index = indexRoutes([
      routeWith({ uid: "unknown", host: "a.example.test" }),
      routeWith({ uid: "soon", status: { certificateExpiresAt: inDays(2), lastProbeAt: inDays(-2) } }),
      routeWith({ uid: "late", status: { certificateExpiresAt: inDays(30), lastProbeAt: inDays(-4) } }),
    ], NOW);
    const ids = (query: Record<string, string>) => visibleRoutes(index, routeFilters(query)).map((r) => r.route.metadata.uid);
    expect(ids({ sort: "expiry" })).toEqual(["soon", "late", "unknown"]);
    expect(ids({ sort: "probe" })).toEqual(["late", "soon", "unknown"]);
    expect(ids({ status: "certificate" })).toEqual(["soon"]);
    expect(ids({ status: "unprobed" })).toEqual(["unknown"]);
  });
});

describe("route loading", () => {
  const params = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID };
  it("skips the organization tunnel list for edge-only environments", async () => {
    const faked = fakeFetch({ [APPS_PATH]: json({ items: [] }) });
    const client = createClient({ session: createDevBearerSession(), fetch: faked.fetch });
    const names = await loadRouteNames(client, params, [routeWith()], new AbortController().signal);
    expect(faked.calls).toHaveLength(1);
    expect(names.incomplete).toBe(false);
  });

  it("recovers a linked route beyond the page limit only when its full scope matches", async () => {
    const linked = routeWith();
    let cursor = 0;
    const faked = fakeFetch({
      [ROUTES_PATH]: () => json({ items: [], nextPageToken: `route-page-${++cursor}` }),
      [`${ROUTES_PATH}/${ROUTE_ID}`]: () => json(linked),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: faked.fetch });
    const read = () => loadDomains(client, params, new AbortController().signal, ROUTE_ID);
    expect(await read()).toMatchObject({ complete: false, items: [linked] });
    linked.metadata.environment = "another-environment";
    expect(await read()).toMatchObject({ complete: false, items: [] });
    expect(faked.calls.every((call) => call.method === "GET")).toBe(true);
  });
});
