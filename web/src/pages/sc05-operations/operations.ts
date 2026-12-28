// Pure helpers for SC-05: the operation list's filters and paging, the step
// timeline derived from progress records, and the traffic and rollback
// summaries. No React here, so each piece has a unit test.
import type { ApiClient } from "@/api/client";
import { collectPages, type Collected } from "@/api/paging";
import type { Operation, OperationPhase, ProgressRecord, Release } from "@/api/types";

/** The phases an operation passes through in order (docs/design/05-ux.md §2.6); the last result is not one of them. */
export const PIPELINE: readonly OperationPhase[] = ["Queued", "Resolve", "Build", "Publish", "Prepare", "Verify", "Shift", "Drain"];

/** Phases that end an operation. `Held` and `RetryWait` wait for something and are not final. */
export const TERMINAL_PHASES: ReadonlySet<string> = new Set(["Succeeded", "Failed", "Cancelled", "PartiallyApplied"]);

export function isTerminal(phase: string): boolean {
  return TERMINAL_PHASES.has(phase);
}

/** Phases whose end is a failure the operator may need to act on. */
export const ATTENTION_PHASES: ReadonlySet<string> = new Set(["Failed", "PartiallyApplied", "Held"]);

// ---------------------------------------------------------------------------
// List: filters in the URL query, paging

export type PhaseGroup = "all" | "active" | "attention" | "succeeded" | "cancelled";

export const PHASE_GROUPS: Readonly<Record<PhaseGroup, readonly OperationPhase[] | undefined>> = {
  all: undefined,
  active: ["Queued", "Resolve", "Build", "Publish", "Prepare", "Verify", "Shift", "Drain", "RetryWait", "Cancelling"],
  attention: ["Failed", "PartiallyApplied", "Held"],
  succeeded: ["Succeeded"],
  cancelled: ["Cancelled"],
};

export const PHASE_GROUP_ORDER: readonly PhaseGroup[] = ["all", "active", "attention", "succeeded", "cancelled"];

export interface OperationFilters {
  /** Organization UID (`?org=`), set by the sidebar. */
  org: string | undefined;
  /** Application UID (`?app=`), set by links from an app. */
  app: string | undefined;
  group: PhaseGroup;
}

/** Reads the filters from a route query; anything not understood is ignored. */
export function parseFilters(query: Readonly<Record<string, string>>): OperationFilters {
  const group = PHASE_GROUP_ORDER.find((g) => g === query.phase) ?? "all";
  return { org: nonEmpty(query.org), app: nonEmpty(query.app), group };
}

/** The query a link keeps or sets; an absent value is left out of the URL. */
export function filterQuery(filters: OperationFilters, change: Partial<OperationFilters> = {}): Record<string, string> {
  const next = { ...filters, ...change };
  const query: Record<string, string> = {};
  if (next.org) query.org = next.org;
  if (next.app) query.app = next.app;
  if (next.group !== "all") query.phase = next.group;
  return query;
}

function nonEmpty(value: string | undefined): string | undefined {
  return value === undefined || value === "" ? undefined : value;
}

export const PAGE_SIZE = 50;
export const MAX_PAGES = 4;

/** Local lookup within the pages the operator is allowed to read. Keep IDs
 * searchable even though the table displays abbreviated references. */
export function filterOperations(items: readonly Operation[], search: string, kind: string): Operation[] {
  const terms = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return items.filter(({ metadata, spec, status }) => {
    if (kind && spec.type !== kind) return false;
    if (!terms.length) return true;
    const fields = [
      metadata.name, metadata.uid, spec.type, spec.subjectRef.kind, spec.subjectRef.uid, spec.planRef,
      status.phase, status.releaseRef, status.failureClass, status.reason, status.problem?.code,
    ].join("\n").toLowerCase();
    return terms.every((term) => fields.includes(term));
  });
}

/** Reads the filtered list newest first, up to MAX_PAGES pages; `complete: false` when more exist. */
export async function loadOperations(
  client: ApiClient,
  filters: OperationFilters,
  signal: AbortSignal,
): Promise<Collected<Operation>> {
  const phase = PHASE_GROUPS[filters.group];
  const result = await collectPages(
    (pageToken) =>
      client.get("/api/v1/operations", {
        query: {
          pageSize: PAGE_SIZE,
          ...(pageToken ? { pageToken } : {}),
          ...(filters.org ? { organizationRef: filters.org } : {}),
          ...(filters.app ? { applicationRef: filters.app } : {}),
          ...(phase ? { phase: [...phase] } : {}),
        },
        signal,
      }),
    MAX_PAGES,
  );
  // A moving list can repeat the last row across a page boundary. Keep the
  // first (newest) copy and count only the rows that can actually be opened.
  const seen = new Set<string>();
  const items = result.items.filter(({ metadata }) => {
    if (seen.has(metadata.uid)) return false;
    seen.add(metadata.uid);
    return true;
  });
  return { items, complete: result.complete };
}

// ---------------------------------------------------------------------------
// Time

/** Milliseconds an operation ran: until its last update when final, until `now` otherwise. */
export function elapsedMs(op: Operation, now: number): number {
  const start = Date.parse(op.metadata.createdAt);
  const end = isTerminal(op.status.phase) ? Date.parse(op.metadata.updatedAt) : now;
  return Number.isNaN(start) || Number.isNaN(end) ? 0 : Math.max(0, end - start);
}

/** A default stream covers just 15 minutes. Include the operation's earlier
 * steps, up to the server's 24 hour bound. A historical terminal operation
 * has a fixed end, while an active operation must keep following. */
export function operationWindow(op: Operation, now: number): { from?: string; until?: string } {
  const created = Date.parse(op.metadata.createdAt);
  const updated = Date.parse(op.metadata.updatedAt);
  if (!Number.isFinite(created) || created >= now) return {};
  const until = isTerminal(op.status.phase) && updated >= created && updated + 1000 < now ? updated + 1000 : undefined;
  // Leave room for the request to reach the server when it supplies the end.
  const start = Math.max(created, (until ?? now + 60_000) - 86_400_000);
  return { from: new Date(start).toISOString(), ...(until ? { until: new Date(until).toISOString() } : {}) };
}

/** Replay still populates the timeline. It must not undo a newer snapshot
 * (especially a final result) or leave an earlier step on the next phase. */
export function applyProgress(op: Operation, record: ProgressRecord): Operation {
  if (record.operationRef !== op.metadata.uid || isTerminal(op.status.phase) ||
      Date.parse(record.at) < Date.parse(op.metadata.updatedAt)) return op;
  const samePhase = op.status.phase === record.phase;
  const step = record.step ?? (samePhase ? op.status.step : undefined);
  if (samePhase && op.status.step === step) return op;
  return {
    ...op,
    metadata: { ...op.metadata, updatedAt: record.at },
    status: { ...op.status, phase: record.phase, step },
  };
}

export interface DurationParts {
  days: number;
  hours: number;
  minutes: number;
  seconds: number;
}

/** Splits a duration into whole days, hours, minutes and seconds. */
export function durationParts(ms: number): DurationParts {
  const total = Math.max(0, Math.floor(ms / 1000));
  return {
    days: Math.floor(total / 86_400),
    hours: Math.floor((total % 86_400) / 3600),
    minutes: Math.floor((total % 3600) / 60),
    seconds: total % 60,
  };
}

/** Compact text such as "4m 12s", using the given unit labels; shows at most the two largest units. */
export function formatDuration(ms: number, units: { d: string; h: string; m: string; s: string }): string {
  const p = durationParts(ms);
  const parts: string[] = [];
  if (p.days) parts.push(`${p.days}${units.d}`);
  if (p.hours) parts.push(`${p.hours}${units.h}`);
  if (p.minutes) parts.push(`${p.minutes}${units.m}`);
  if (parts.length === 0 || (p.seconds && parts.length < 2)) parts.push(`${p.seconds}${units.s}`);
  return parts.slice(0, 2).join(" ");
}

// ---------------------------------------------------------------------------
// Steps

export type StepState = "done" | "current" | "pending" | "skipped" | "stopped";

export interface Step {
  phase: OperationPhase;
  state: StepState;
  /** When the stream recorded the operation entering this step. */
  at?: string;
}

export interface Timeline {
  steps: Step[];
  /** The current or final phase when it is not one of the pipeline steps (RetryWait, Held, Failed ...). */
  aside: OperationPhase | undefined;
}

/**
 * Lays the operation's phase over the pipeline. A step the operation moved
 * past without a progress record is "skipped" (해당 없음, D-007) once the
 * records start at the beginning; without records it counts as done, because
 * nothing says otherwise.
 */
export function buildTimeline(phase: OperationPhase, records: readonly ProgressRecord[]): Timeline {
  const seen = new Map<OperationPhase, string>();
  let lastSeen = -1;
  for (const record of records) {
    const index = PIPELINE.indexOf(record.phase);
    if (index < 0) continue;
    if (index < lastSeen) {
      // A retry can return to an earlier step. Later timestamps then belong
      // to the previous attempt, not to the pending steps on this one.
      for (const later of PIPELINE.slice(index + 1)) seen.delete(later);
    }
    seen.set(record.phase, record.at);
    lastSeen = index;
  }
  const recordsFromStart = records.length > 0 && records[0]?.phase === "Queued";
  const inPipeline = PIPELINE.indexOf(phase);
  const succeeded = phase === "Succeeded";
  // The step the operation is at, or stopped at when it left the pipeline.
  const position = succeeded ? PIPELINE.length : inPipeline >= 0 ? inPipeline : lastSeen;
  const stoppedAtPosition = inPipeline < 0 && !succeeded && isTerminal(phase);

  const steps = PIPELINE.map((step, index): Step => {
    const at = seen.get(step);
    const base = at === undefined ? {} : { at };
    if (index < position) {
      const state: StepState = at === undefined && recordsFromStart ? "skipped" : "done";
      return { phase: step, state, ...base };
    }
    if (index === position) {
      if (stoppedAtPosition) return { phase: step, state: "stopped", ...base };
      return { phase: step, state: "current", ...base };
    }
    return { phase: step, state: "pending", ...base };
  });
  return { steps, aside: inPipeline < 0 && !succeeded ? phase : undefined };
}

// ---------------------------------------------------------------------------
// Targets and traffic

export interface TrafficSummary {
  total: number;
  ready: number;
  /** Targets sending traffic to the release's new revision. */
  servingNew: number;
  /** Targets still sending traffic to another revision. */
  servingOther: number;
}

/** What the release's targets report about who gets traffic now. */
export function summarizeTraffic(release: Release): TrafficSummary {
  const targets = release.status.targets ?? [];
  const next = release.spec.revisionRef;
  let ready = 0;
  let servingNew = 0;
  let servingOther = 0;
  for (const target of targets) {
    if (target.ready) ready++;
    if (target.serving) {
      if (target.revisionRef === next) servingNew++;
      else servingOther++;
    }
  }
  return { total: targets.length, ready, servingNew, servingOther };
}

// ---------------------------------------------------------------------------
// Evidence and next steps


export type RollbackAdvice = "wait" | "review" | "held" | "none";

/**
 * Which CLI path the screen points at (05 §5.4): wait for a running
 * operation, review a rollback after one that failed or stopped halfway, a
 * hold needs the release plan first. Nothing runs from the web.
 */
export function rollbackAdvice(op: Operation): RollbackAdvice {
  const phase = op.status.phase;
  if (phase === "Held") return "held";
  if (phase === "Failed" || phase === "PartiallyApplied") return "review";
  if (!isTerminal(phase)) return "wait";
  return op.spec.type === "deploy" || op.spec.type === "rollback" ? "review" : "none";
}

/** Appends to a list that keeps only the newest `max` entries. Returns how many were dropped. */
export function pushBounded<T>(list: readonly T[], item: T, max: number): { list: T[]; dropped: number } {
  const next = [...list, item];
  const dropped = Math.max(0, next.length - max);
  return { list: dropped ? next.slice(dropped) : next, dropped };
}
