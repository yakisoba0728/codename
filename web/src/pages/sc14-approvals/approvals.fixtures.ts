// Builders for the SC-14 tests (an Approval and the ChangePlan it is bound to).
// test/fixtures.ts is shared and owned elsewhere, so the approval-specific
// builders live next to the screen.
import type { ChangePlan } from "@/api/types";
import { ENV_ID, ORG_ID, PROJECT_ID } from "../../../test/fixtures";
import type { Approval } from "./approvals";

export const NOW = Date.parse("2026-12-15T03:00:00Z");
export const APPROVAL_ID = "00000000-0000-4000-8000-0000000000f1";
export const PLAN_ID = "00000000-0000-4000-8000-000000000902";
export const APP_ID = "00000000-0000-4000-8000-000000000508";
export const OP_ID = "00000000-0000-4000-8000-000000000801";
export const DIGEST = `sha256:${"ab".repeat(32)}`;

const at = (secondsFromNow: number) => new Date(NOW + secondsFromNow * 1000).toISOString();

export function plan(status: Partial<ChangePlan["status"]> = {}, name = "first-deploy-wiki", planId = PLAN_ID): ChangePlan {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "ChangePlan",
    metadata: {
      uid: planId,
      name,
      generation: 1,
      resourceVersion: "1",
      createdAt: at(-3600),
      updatedAt: at(-3000),
      org: ORG_ID,
      project: PROJECT_ID,
      environment: ENV_ID,
    },
    spec: { subjectRef: { kind: "Application", uid: APP_ID } },
    status: {
      phase: "AwaitingApproval",
      observedGeneration: 1,
      conditions: [],
      digest: DIGEST,
      diff: [
        { path: "/spec/services/wiki", change: "add", after: { untrusted: true, source: "plan", text: "type: web", truncated: false } },
        { path: "/spec/services/wiki/image", change: "replace", before: { untrusted: true, source: "plan", text: "a", truncated: false }, after: { untrusted: true, source: "plan", text: "b", truncated: false } },
      ],
      impact: "rolling",
      risk: "change",
      irreversible: false,
      expiresAt: at(1200),
      baseGeneration: 3,
      requiredApprovals: [
        { kind: "person", count: 1 },
        { kind: "fresh-mfa", count: 1 },
      ],
      ...status,
    } as ChangePlan["status"],
  };
}

export function approval(
  status: Partial<Approval["status"]> = {},
  options: { id?: string; planRef?: string; planDigest?: string; name?: string } = {},
): Approval {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "Approval",
    metadata: {
      uid: options.id ?? APPROVAL_ID,
      name: options.name ?? "approval-first-deploy-wiki",
      generation: 1,
      resourceVersion: "11",
      createdAt: at(-2400),
      updatedAt: at(-2400),
      org: ORG_ID,
    },
    spec: { planRef: options.planRef ?? PLAN_ID, planDigest: options.planDigest ?? DIGEST },
    status: { phase: "Pending", observedGeneration: 1, conditions: [], expiresAt: at(1200), ...status },
  };
}
