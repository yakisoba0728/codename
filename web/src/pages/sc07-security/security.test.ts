import { describe, expect, it } from "vitest";
import {
  auditQuery,
  hasAuditFilters,
  parseAuditFilters,
  sortTokens,
  subjectRoute,
  toRange,
  tokenState,
} from "./security";
import type { TokenMetadata } from "@/api/types";

const NOW = Date.parse("2026-12-15T00:00:00Z");
const token = (uid: string, rest: Partial<TokenMetadata>): TokenMetadata => ({
  uid,
  kind: "pat",
  expiresAt: "2026-12-20T00:00:00Z",
  ...rest,
});

describe("token state", () => {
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
  it("reads filters from the query and ignores the rest", () => {
    expect(parseAuditFilters({ action: " createToken ", from: "2026-12-01", until: "garbage", other: "x" })).toEqual({
      action: "createToken",
      from: "2026-12-01",
      until: undefined,
    });
    expect(hasAuditFilters(parseAuditFilters({}))).toBe(false);
    expect(hasAuditFilters(parseAuditFilters({ action: "listAudit" }))).toBe(true);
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
  });

  it("links the subjects that have a screen", () => {
    expect(subjectRoute({ kind: "Server", uid: "s1" }, "o1")).toEqual({ name: "server", params: { org: "o1", server: "s1" } });
    expect(subjectRoute({ kind: "Operation", uid: "op" }, "o1")).toEqual({ name: "operation", params: { operation: "op" } });
    expect(subjectRoute({ kind: "Route", uid: "r" }, "o1")).toBeUndefined();
  });
});
