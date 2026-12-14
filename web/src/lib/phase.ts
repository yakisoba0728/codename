// Every state is shown as its API phase text (final/05 §10); the tone only
// adds color and an icon and is never the sole signal. One table for every
// phase enum in the contract, so the same phase has the same tone on every
// screen: CommonPhase, OperationPhase, ChangePlan, Release, endpoint, route,
// pod, approval, DNS record, tunnel and backup phases.
export type Tone = "ok" | "progress" | "warn" | "bad" | "neutral";

const TONES: Readonly<Record<string, Tone>> = {
  // Done and healthy.
  Ready: "ok",
  Reconciled: "ok",
  Succeeded: "ok",
  Applied: "ok",
  Approved: "ok",
  Verified: "ok",
  Connected: "ok",
  Running: "ok",
  // On the way: the platform is working or waiting for its turn.
  Pending: "progress",
  Progressing: "progress",
  Planned: "progress",
  Queued: "progress",
  Resolve: "progress",
  Build: "progress",
  Publish: "progress",
  Prepare: "progress",
  Verify: "progress",
  Shift: "progress",
  Drain: "progress",
  RetryWait: "progress",
  Cancelling: "progress",
  Written: "progress",
  Propagating: "progress",
  Provisioning: "progress",
  Rotating: "progress",
  Deleting: "progress",
  // Needs a person's look or decision.
  Unknown: "warn",
  Degraded: "warn",
  Diverged: "warn",
  Mixed: "warn",
  Held: "warn",
  PartiallyApplied: "warn",
  AwaitingApproval: "warn",
  Stale: "warn",
  Disconnected: "warn",
  Orphaned: "warn",
  // Failed or refused.
  Failed: "bad",
  Lost: "bad",
  Denied: "bad",
  VerifyFailed: "bad",
  // Over: history that no longer acts.
  Cancelled: "neutral",
  Decommissioned: "neutral",
  Expired: "neutral",
  Superseded: "neutral",
  Outdated: "neutral",
  Consumed: "neutral",
  Deleted: "neutral",
};

export function toneOf(phase: string): Tone {
  return TONES[phase] ?? "neutral";
}

/** CommonPhase values that need an operator's look on the overview (SC-01). */
export const ATTENTION_PHASES: ReadonlySet<string> = new Set(["Unknown", "Degraded", "Diverged", "Lost"]);
