// Pure helpers for SC-07: loading the org's tokens and audit entries, the
// derived token state, the audit filters in the URL query, and where a
// subject reference leads. No React here, so each piece has a unit test.
import type { ApiClient } from "@/api/client";
import { collectPages, type Collected } from "@/api/paging";
import type { Schemas } from "@/api/types";
import type { RouteRef } from "@/router/routes";

export type TokenMetadata = Schemas["TokenMetadata"];
export type AuditEntry = Schemas["AuditEntry"];
export type SubjectRef = Schemas["SubjectRef"];

export const PAGE_SIZE = 50;
export const TOKEN_MAX_PAGES = 4;

// ---------------------------------------------------------------------------
// Tokens

export type TokenState = "active" | "expired" | "revoked";

/** Revoked beats expired: a revoked token stays revoked after its expiry. */
export function tokenState(token: TokenMetadata, now: number): TokenState {
  if (token.revokedAt) return "revoked";
  const expires = Date.parse(token.expiresAt);
  return Number.isFinite(expires) && expires <= now ? "expired" : "active";
}

const STATE_ORDER: Readonly<Record<TokenState, number>> = { active: 0, expired: 1, revoked: 2 };

/** Usable tokens first (soonest expiry first), then expired, then revoked. */
export function sortTokens(tokens: readonly TokenMetadata[], now: number): TokenMetadata[] {
  return [...tokens].sort(
    (a, b) =>
      STATE_ORDER[tokenState(a, now)] - STATE_ORDER[tokenState(b, now)] ||
      Date.parse(a.expiresAt) - Date.parse(b.expiresAt) ||
      a.uid.localeCompare(b.uid),
  );
}

export function loadTokens(client: ApiClient, org: string, signal: AbortSignal): Promise<Collected<TokenMetadata>> {
  return collectPages(
    (pageToken) =>
      client.get("/api/v1/organizations/{orgId}/tokens", {
        path: { orgId: org },
        query: { pageSize: 100, ...(pageToken ? { pageToken } : {}) },
        signal,
      }),
    TOKEN_MAX_PAGES,
  );
}

/** Tokens of the kinds a person issues for automation (the ones this screen's commands create). */
export function isAutomationKind(kind: TokenMetadata["kind"]): boolean {
  return kind === "pat" || kind === "ci" || kind === "ai";
}

// ---------------------------------------------------------------------------
// Audit

export interface AuditFilters {
  action: string | undefined;
  from: string | undefined;
  until: string | undefined;
}

const DATE = /^\d{4}-\d{2}-\d{2}$/;

/** Reads the filters from a route query; anything not understood is ignored. */
export function parseAuditFilters(query: Readonly<Record<string, string>>): AuditFilters {
  const text = (value: string | undefined) => (value === undefined || value.trim() === "" ? undefined : value.trim());
  const date = (value: string | undefined) => {
    const v = text(value);
    return v !== undefined && (DATE.test(v) || Number.isFinite(Date.parse(v))) ? v : undefined;
  };
  return { action: text(query.action), from: date(query.from), until: date(query.until) };
}

/** The query a form submit or a link sets; an absent value is left out of the URL. */
export function auditQuery(filters: AuditFilters): Record<string, string> {
  const query: Record<string, string> = {};
  if (filters.action) query.action = filters.action;
  if (filters.from) query.from = filters.from;
  if (filters.until) query.until = filters.until;
  return query;
}

export function hasAuditFilters(filters: AuditFilters): boolean {
  return filters.action !== undefined || filters.from !== undefined || filters.until !== undefined;
}

/** A plain date means the start of that day in UTC (`from`) or the start of the next day (`until` is exclusive). */
export function toRange(filters: AuditFilters): { from?: string; until?: string } {
  const out: { from?: string; until?: string } = {};
  if (filters.from) out.from = DATE.test(filters.from) ? `${filters.from}T00:00:00Z` : filters.from;
  if (filters.until) {
    if (DATE.test(filters.until)) {
      const next = new Date(`${filters.until}T00:00:00Z`);
      next.setUTCDate(next.getUTCDate() + 1);
      out.until = next.toISOString().replace(".000Z", "Z");
    } else out.until = filters.until;
  }
  return out;
}

export function loadAuditPage(
  client: ApiClient,
  org: string,
  filters: AuditFilters,
  pageToken: string | undefined,
  signal: AbortSignal,
) {
  const range = toRange(filters);
  return client.get("/api/v1/organizations/{orgId}/audit", {
    path: { orgId: org },
    query: {
      pageSize: PAGE_SIZE,
      ...(pageToken ? { pageToken } : {}),
      ...(filters.action ? { action: filters.action } : {}),
      ...range,
    },
    signal,
  });
}

/** Where a subject reference has a screen of its own; other kinds show as text. */
export function subjectRoute(subject: SubjectRef, org: string): RouteRef | undefined {
  switch (subject.kind) {
    case "Server":
      return { name: "server", params: { org, server: subject.uid } };
    case "Cluster":
      return { name: "cluster", params: { org, cluster: subject.uid } };
    case "Operation":
      return { name: "operation", params: { operation: subject.uid } };
    default:
      return undefined;
  }
}
