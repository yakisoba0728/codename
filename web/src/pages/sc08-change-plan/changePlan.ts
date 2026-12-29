// Pure helpers for SC-08: grouping the plan's differences by target, counting
// them, collapsing long values, expiry and which CLI step comes next.
import type { ChangePlan, UntrustedBlock } from "@/api/types";
import { cli, isUuid } from "@/lib/cli";

export type PlanDifference = ChangePlan["status"]["diff"][number];
export type ChangeKind = PlanDifference["change"];
export type PlanPhase = ChangePlan["status"]["phase"];

export type DiffFilter = ChangeKind | "all" | "truncated";

/** Match field paths only. Do not index or copy the values into search state. */
export function filterDifferences(diff: readonly PlanDifference[], filter: DiffFilter, query: string): readonly PlanDifference[] {
  const needle = query.trim().toLowerCase();
  if (filter === "all" && !needle) return diff;
  return diff.filter((item) => {
    if (filter === "truncated") {
      if (!item.before?.truncated && !item.after?.truncated) return false;
    } else if (filter !== "all" && item.change !== filter) return false;
    return !needle || item.path.toLowerCase().includes(needle) ||
      pointerSegments(item.path).join("/").toLowerCase().includes(needle);
  });
}

/** A group of differences that touch the same target (a service, a route, a server). */
export interface DiffGroup {
  /** JSON pointer of the target, e.g. "/spec/services/api". */
  target: string;
  items: PlanDifference[];
}

/** Splits a JSON pointer into decoded segments ("~1" is "/", "~0" is "~"). */
export function pointerSegments(path: string): string[] {
  const parts = path.split("/");
  if (parts[0] === "") parts.shift();
  return parts.map((part) => part.replace(/~1/g, "/").replace(/~0/g, "~"));
}

function encodeSegment(segment: string): string {
  return segment.replace(/~/g, "~0").replace(/\//g, "~1");
}

/**
 * The target a field path belongs to: the first two segments, or the first
 * three under "/spec" (where the second segment only names a collection such
 * as services or placements). A path shorter than that is its own target.
 */
export function targetOf(path: string): string {
  const segments = pointerSegments(path);
  const depth = segments[0] === "spec" ? 3 : 2;
  if (segments.length === 0) return "/";
  return "/" + segments.slice(0, depth).map(encodeSegment).join("/");
}

/** Groups differences by target, in the order the plan lists them. */
export function groupDifferences(diff: readonly PlanDifference[]): DiffGroup[] {
  const groups = new Map<string, DiffGroup>();
  for (const item of diff) {
    const target = targetOf(item.path);
    let group = groups.get(target);
    if (group === undefined) {
      group = { target, items: [] };
      groups.set(target, group);
    }
    group.items.push(item);
  }
  return [...groups.values()];
}

export interface DiffCounts {
  add: number;
  replace: number;
  remove: number;
  total: number;
}

export function countDifferences(diff: readonly PlanDifference[]): DiffCounts {
  const counts: DiffCounts = { add: 0, replace: 0, remove: 0, total: diff.length };
  for (const item of diff) counts[item.change] += 1;
  return counts;
}

/** Values longer than this many lines or characters are shown collapsed. */
export const COLLAPSE_LINES = 6;
export const COLLAPSE_CHARS = 320;

export interface Collapsed {
  /** The part shown while collapsed (the whole text when `collapsible` is false). */
  preview: string;
  collapsible: boolean;
  lines: number;
}

export function collapseText(text: string, maxLines = COLLAPSE_LINES, maxChars = COLLAPSE_CHARS): Collapsed {
  let lines = 1;
  let end = Math.min(maxChars, text.length);
  for (let pos = text.indexOf("\n"); pos !== -1; pos = text.indexOf("\n", pos + 1)) {
    if (lines === maxLines) end = Math.min(end, pos);
    lines++;
  }
  // A character limit must not leave half of a UTF-16 surrogate pair.
  if (end < text.length && end > 0 && (text.codePointAt(end - 1) ?? 0) > 0xffff) end--;
  return { preview: text.slice(0, end), collapsible: end < text.length, lines };
}

/** The same block with different text, for showing only the collapsed part. */
export function withText(block: UntrustedBlock, text: string): UntrustedBlock {
  return { ...block, text };
}

export type ExpiryState = "expired" | "active" | "moot" | "unknown";

export interface Expiry {
  state: ExpiryState;
  /** Whole seconds until (active) or since (expired) the expiry; 0 when moot. */
  seconds: number;
}

const SETTLED: ReadonlySet<PlanPhase> = new Set(["Applied", "Denied", "Superseded"]);

/**
 * Whether the plan can still be applied. A plan that was applied, denied or
 * superseded no longer depends on the clock; otherwise the plan has expired
 * when the server says so or when its time has passed.
 */
export function expiryOf(phase: PlanPhase, expiresAt: string, now: number): Expiry {
  if (SETTLED.has(phase)) return { state: "moot", seconds: 0 };
  const at = Date.parse(expiresAt);
  if (Number.isNaN(at)) return { state: phase === "Expired" ? "expired" : "unknown", seconds: 0 };
  if (phase === "Expired" || at <= now) {
    return { state: "expired", seconds: Math.max(0, Math.floor((now - at) / 1000)) };
  }
  return { state: "active", seconds: Math.ceil((at - now) / 1000) };
}

export type DurationUnit = "minute" | "hour" | "day";

/** A rough duration for display: the largest whole unit, at least one minute. */
export function roughDuration(seconds: number): { unit: DurationUnit; count: number } {
  const minutes = Math.max(1, Math.floor(seconds / 60));
  if (minutes < 60) return { unit: "minute", count: minutes };
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return { unit: "hour", count: hours };
  return { unit: "day", count: Math.floor(hours / 24) };
}

export type NextAction =
  | { kind: "approve"; reviewCommand: string | undefined; approvalCommand: string }
  | { kind: "apply"; command: string | undefined }
  | { kind: "applied" }
  | { kind: "replan" };

/**
 * The CLI commands are ours; the plan ID is embedded only when it is a UUID.
 * `plan apply` needs the plan digest in --plan-digest, and the approval inbox
 * needs the organization.
 */
export function nextAction(
  phase: PlanPhase,
  uid: string,
  expired: boolean,
  { digest, org }: { digest?: string | undefined; org?: string | undefined } = {},
): NextAction {
  if (phase === "Applied") return { kind: "applied" };
  if (expired || phase === "Expired" || phase === "Stale" || phase === "Denied" || phase === "Superseded") {
    return { kind: "replan" };
  }
  if (phase === "AwaitingApproval") {
    return { kind: "approve", reviewCommand: isUuid(uid) ? cli.planShow(uid) : undefined, approvalCommand: cli.approvalList(org) };
  }
  return { kind: "apply", command: isUuid(uid) ? cli.planApply(uid, digest) : undefined };
}
