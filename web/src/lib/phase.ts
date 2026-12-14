// Every state is shown as its API phase text (final/05 §10); the tone only
// adds color and is never the sole signal.
export type Tone = "ok" | "progress" | "warn" | "bad" | "neutral";

const TONES: Readonly<Record<string, Tone>> = {
  Ready: "ok",
  Reconciled: "ok",
  Succeeded: "ok",
  Pending: "progress",
  Progressing: "progress",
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
  Unknown: "warn",
  Degraded: "warn",
  Diverged: "warn",
  Mixed: "warn",
  Held: "warn",
  PartiallyApplied: "warn",
  Failed: "bad",
  Lost: "bad",
  Cancelled: "neutral",
  Decommissioned: "neutral",
};

export function toneOf(phase: string): Tone {
  return TONES[phase] ?? "neutral";
}

/** CommonPhase values that need an operator's look on the overview (SC-01). */
export const ATTENTION_PHASES: ReadonlySet<string> = new Set(["Unknown", "Degraded", "Diverged", "Lost"]);
