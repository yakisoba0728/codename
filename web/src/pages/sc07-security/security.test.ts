import { describe, expect, it } from "vitest";
import {
  auditQuery,
  hasAuditFilters,
  parseAuditFilters,
  sortTokens,
  subjectRoute,
  toRange,
  tokenState,
  validAuditRange,
} from "./security";
import { token } from "../../../test/fixtures";

const NOW = Date.parse("2026-12-15T00:00:00Z");

describe("token state", () => {
  it("changes at the expiry instant and never labels an unreadable expiry active", () => {
    const item = token("a", { expiresAt: new Date(NOW).toISOString() });
    expect(tokenState(item, NOW - 1)).toBe("active");
    expect(tokenState(item, NOW)).toBe("expired");
    expect(tokenState(token("a", { expiresAt: "unknown" }), NOW)).toBe("unknown");
  });

  it("tells active, expired and revoked apart; revoked wins", () => {
    expect(tokenState(token("a", {}), NOW)).toBe("active");
    expect(tokenState(token("a", { expiresAt: "2026-12-14T00:00:00Z" }), NOW)).toBe("expired");
    expect(tokenState(token("a", { expiresAt: "2026-12-14T00:00:00Z", revokedAt: "2026-12-13T00:00:00Z" }), NOW)).toBe("revoked");
    expect(tokenState(token("a", { revokedAt: "2026-12-14T00:00:00Z" }), NOW)).toBe("revoked");
  });

  it("sorts usable tokens first, soonest expiry first", () => {
    const sorted = sortTokens(
      [
        token("revoked", { revokedAt: "2026-12-14T00:00:00Z" }),
        token("late", { expiresAt: "2027-01-01T00:00:00Z" }),
        token("expired", { expiresAt: "2026-12-01T00:00:00Z" }),
        token("soon", { expiresAt: "2026-12-16T00:00:00Z" }),
      ],
      NOW,
    );
    expect(sorted.map((t) => t.uid)).toEqual(["soon", "late", "expired", "revoked"]);
  });
});

describe("audit filters", () => {
  it("checks actual calendar dates and compares the normalized UTC bounds", () => {
    expect(parseAuditFilters({ from: "2026-02-29", until: "2026-04-31T00:00:00Z" })).toMatchObject({
      from: undefined, until: undefined,
    });
    expect(parseAuditFilters({ from: "2024-02-29" }).from).toBe("2024-02-29");
    expect(validAuditRange(parseAuditFilters({ from: "2026-12-01", until: "2026-12-01" }))).toBe(true);
    expect(validAuditRange(parseAuditFilters({ from: "2026-12-02", until: "2026-12-01" }))).toBe(false);
    expect(validAuditRange(parseAuditFilters({ from: "2026-12-01T09:00:00+09:00", until: "2026-12-01T00:00:00Z" }))).toBe(false);
  });

  it("reads filters from the query and ignores the rest", () => {
    expect(parseAuditFilters({ action: " createToken ", from: "2026-12-01", until: "garbage", other: "x" })).toEqual({
      action: "createToken",
      from: "2026-12-01",
      until: undefined,
    });
    expect(hasAuditFilters(parseAuditFilters({}))).toBe(false);
    expect(hasAuditFilters(parseAuditFilters({ action: "listAudit" }))).toBe(true);
  });

  it("keeps only plain dates and RFC 3339 timestamps with an offset", () => {
    const from = (value: string) => parseAuditFilters({ from: value }).from;
    for (const bad of ["2026-12-01T09:00", "Dec 1 2026", "2026-12-01 09:00:00", "2026-13-45", "2026-12-01T09:00:00"]) {
      expect(from(bad)).toBeUndefined();
    }
    for (const good of ["2026-12-01", "2026-12-01T09:00:00Z", "2026-12-01T09:00:00+09:00"]) {
      expect(from(good)).toBe(good);
    }
  });

  it("leaves absent filters out of the query", () => {
    expect(auditQuery({ action: undefined, from: "2026-12-01", until: undefined })).toEqual({ from: "2026-12-01" });
  });

  it("turns dates into a UTC range with an exclusive end", () => {
    expect(toRange({ action: undefined, from: "2026-12-01", until: "2026-12-31" })).toEqual({
      from: "2026-12-01T00:00:00Z",
      until: "2027-01-01T00:00:00Z",
    });
    expect(toRange({ action: undefined, from: "2026-12-01T05:00:00Z", until: undefined })).toEqual({ from: "2026-12-01T05:00:00Z" });
    expect(toRange({ action: undefined, from: "2026-12-01T09:00:00+09:00", until: "2026-12-01T09:00:00.250+09:00" })).toEqual({
      from: "2026-12-01T00:00:00Z",
      until: "2026-12-01T00:00:00.250Z",
    });
  });

  it("links the subjects that have a screen", () => {
    expect(subjectRoute({ kind: "Server", uid: "s1" }, "o1")).toEqual({ name: "server", params: { org: "o1", server: "s1" } });
    expect(subjectRoute({ kind: "Operation", uid: "op" }, "o1")).toEqual({ name: "operation", params: { operation: "op" } });
    expect(subjectRoute({ kind: "Route", uid: "r" }, "o1")).toBeUndefined();
  });
});
