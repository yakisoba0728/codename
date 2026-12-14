import { describe, expect, it } from "vitest";
import {
  attentionRank,
  certificateOf,
  dnsSummaryOf,
  ownershipOf,
  recordDiffers,
  selectRoute,
  sortRoutes,
  tlsRowOf,
} from "./domains";
import { condition, routeWith } from "../../../test/fixtures";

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

  it("selects the route named in the URL, else the first", () => {
    const sorted = sortRoutes([healthy, failed], NOW);
    expect(selectRoute(sorted, "r-ok")?.metadata.uid).toBe("r-ok");
    expect(selectRoute(sorted, "missing")?.metadata.uid).toBe("r-bad");
    expect(selectRoute(sorted, undefined)?.metadata.uid).toBe("r-bad");
    expect(selectRoute([], undefined)).toBeUndefined();
  });
});
