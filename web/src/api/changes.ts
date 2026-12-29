import type { ApiClient } from "./client";
import { ApiError } from "./errors";
import type { AccessStatus, Approval, ChangePlan, Operation, Schemas } from "./types";
import { isUuid } from "@/lib/cli";
import { passkeyFactor, requestPasskey, validFactor, type ActionFactor } from "./passkeys";

interface Options {
  signal: AbortSignal;
  headers: Record<string, string>;
}

export const writesLocked = (access: AccessStatus) =>
  Boolean(access.writeLockReason || access.restoreLocked || access.upgradeFailureLocked);

export const validId = (id: string | undefined): id is string =>
  isUuid(id) && id !== "00000000-0000-0000-0000-000000000000";

const digestPattern = /^sha256:(?!0{64}$)[a-f0-9]{64}$/;
const fresh = (value: string) => Date.parse(value) > Date.now();

export function assertResponse(valid: boolean): asserts valid {
  if (!valid) throw new ApiError("protocol", 0, "Unexpected management response");
}

function assertIntent(valid: boolean): asserts valid {
  if (!valid) throw new ApiError("request", 0, "Review the current action before continuing");
}

export function requiresMFA(plan: ChangePlan): boolean {
  const { status } = plan;
  return status.irreversible ||
    status.conditions.some((c) => c.type === "ApplyStepUpRequired" && c.status === "True") ||
    status.requiredApprovals.some(({ kind }) => kind === "fresh-mfa" || kind === "mfa");
}

export function canApply(plan: ChangePlan): boolean {
  const { status, metadata } = plan;
  return plan.kind === "ChangePlan" && validId(metadata.uid) &&
    status.phase === "Ready" && !status.operationRef && fresh(status.expiresAt) &&
    digestPattern.test(status.digest) && (status.risk !== "destructive" || Boolean(status.subjectName));
}

// The only property names here are approvalRef and planDigest. Inserting
// those in lexical order gives exactly the canonical JSON used by ApplyDigest.
export async function applyDigest(planDigest: string, approvalRef?: string): Promise<string> {
  assertIntent(digestPattern.test(planDigest) && (approvalRef === undefined || validId(approvalRef)));
  return actionDigest({ approvalRef, planDigest });
}

/** Use only for the action-specific, already ordered request fields. */
export async function actionDigest(body: Record<string, string | number | undefined>) {
  const input = JSON.stringify(body);
  const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(input));
  return "sha256:" + Array.from(new Uint8Array(hash), (n) => n.toString(16).padStart(2, "0")).join("");
}

/** Only the final request receives the single-use proof. Never cache or persist it. */
export async function proveAction(client: ApiClient, body: Schemas["StepUpIntent"], factor: ActionFactor, signal: AbortSignal) {
  assertIntent(validFactor(factor) && body.method === undefined);
  if (factor === passkeyFactor) {
    assertIntent(body.operation !== "finishPasskeyRegistration" && body.operation !== "revokePasskey" && body.operation !== "configureOIDC");
  }
  signal.throwIfAborted();
  const challenge = await client.post("/api/v1/auth/step-up/challenge", {
    body: factor === passkeyFactor ? { ...body, method: "passkey" } : body, signal,
  });
  assertResponse(validId(challenge?.challengeId) && fresh(challenge.expiresAt));
  signal.throwIfAborted();
  assertResponse((factor === passkeyFactor) === Boolean(challenge.passkey));
  const evidence = factor === passkeyFactor
    ? { passkey: await requestPasskey(challenge.passkey!, challenge.expiresAt, signal) }
    : { totp: factor };
  signal.throwIfAborted();
  assertResponse(fresh(challenge.expiresAt));
  const issued = await client.post("/api/v1/auth/step-up/verify", {
    body: { challengeId: challenge.challengeId, ...evidence }, signal,
  });
  assertResponse(typeof issued?.proof === "string" && /^[A-Za-z0-9_-]{43}$/.test(issued.proof) && fresh(issued.expiresAt));
  signal.throwIfAborted();
  return issued.proof;
}

function intentScope({ org, project, environment }: ChangePlan["metadata"]) {
  return { orgRef: org, projectRef: project, environmentRef: environment };
}

export async function applyReviewed(
  client: ApiClient,
  plan: ChangePlan,
  input: { confirmation: string; totp: ActionFactor; approval?: Approval },
  options: Options,
): Promise<Operation> {
  const { approval, confirmation, totp } = input;
  const { status, metadata } = plan;
  const path = { planId: metadata.uid };
  const approvalRef = approval?.metadata.uid;
  const { signal } = options;
  const headers: Record<string, string> = { ...options.headers, "If-Match": '"' + status.digest + '"' };
  assertIntent(canApply(plan) && (status.risk !== "destructive" || confirmation === status.subjectName));
  if (approval) {
    assertIntent(matchesPlan(approval, plan) && approval.status.phase === "Approved" && fresh(approval.status.expiresAt));
  }
  if (requiresMFA(plan)) {
    headers["Codename-Step-Up"] = await proveAction(client, {
      operation: "applyChangePlan", ...intentScope(metadata), targetRef: plan.spec.subjectRef.uid,
      requestDigest: await applyDigest(status.digest, approvalRef),
    }, totp, signal);
  }
  signal.throwIfAborted();
  assertIntent(canApply(plan) && (!approval || fresh(approval.status.expiresAt)));
  const op = await client.post("/api/v1/change-plans/{planId}/apply", {
    path, body: approvalRef ? { approvalRef } : {}, signal, headers,
  });
  assertResponse(op?.kind === "Operation" && validId(op.metadata?.uid) &&
    (!op.spec?.planRef || op.spec.planRef === path.planId));
  return op;
}

function matchesPlan(approval: Approval, plan: ChangePlan) {
  return validId(approval.metadata.uid) && approval.metadata.org === plan.metadata.org &&
    approval.spec.planRef === plan.metadata.uid && approval.spec.planDigest === plan.status.digest;
}

export type Decision = "approve" | "deny";

export async function decideReviewed(
  client: ApiClient, approval: Approval, plan: ChangePlan | undefined,
  decision: Decision, reviewedDigest: string, totp: ActionFactor, options: Options,
): Promise<Approval> {
  const { metadata, status, spec } = approval;
  const orgId = metadata.org;
  assertIntent(approval.kind === "Approval" && validId(orgId) && validId(metadata.uid) && validId(spec.planRef) &&
    status.phase === "Pending" && digestPattern.test(reviewedDigest) && spec.planDigest === reviewedDigest);
  if (plan) {
    assertIntent(matchesPlan(approval, plan) && plan.status.phase === "AwaitingApproval" && !plan.status.operationRef);
  }
  const unexpired = () => fresh(status.expiresAt) && (!plan || fresh(plan.status.expiresAt));
  assertIntent(unexpired());
  const proof = await proveAction(client, {
    operation: decision === "approve" ? "approveApproval" : "denyApproval",
    ...intentScope(metadata), targetRef: metadata.uid, requestDigest: reviewedDigest,
  }, totp, options.signal);
  assertIntent(unexpired());
  const request = {
    path: { orgId, approvalId: metadata.uid }, body: {}, signal: options.signal,
    headers: { ...options.headers, "If-Match": '"' + reviewedDigest + '"', "Codename-Step-Up": proof },
  };
  const result = decision === "approve"
    ? await client.post("/api/v1/organizations/{orgId}/approvals/{approvalId}/approve", request)
    : await client.post("/api/v1/organizations/{orgId}/approvals/{approvalId}/deny", request);
  assertResponse(result?.kind === "Approval" && result.metadata?.uid === metadata.uid && result.metadata.org === orgId &&
    result.spec?.planDigest === reviewedDigest && result.spec.planRef === spec.planRef &&
    result.status?.phase === (decision === "approve" ? "Approved" : "Denied"));
  return result;
}
