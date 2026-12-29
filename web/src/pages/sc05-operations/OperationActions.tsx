import { CircleStop, GitCompareArrows, ListRestart } from "lucide-react";
import { validId } from "@/api/changes";
import type { Operation } from "@/api/types";
import { TextField } from "@/components/ActionFields";
import { IdField, PlanDialog, type Fields } from "@/components/PlanDialog";
import { useI18n } from "@/i18n/I18nProvider";
import { heldCommands, type HeldResolution } from "@/lib/cli";
import { PIPELINE } from "./operations";

function identity(op: Operation) {
  const { metadata: { uid, generation }, status: { phase, step, attempt, reason, releaseRef } } = op;
  return [uid, generation, phase, step, attempt, reason, releaseRef].join(":");
}

function eligible(op: Operation) {
  const { uid, org, generation } = op.metadata;
  return op.kind === "Operation" && validId(uid) && validId(org) && Number.isSafeInteger(generation) && generation > 0;
}

function Reason() {
  const ko = useI18n().locale === "ko";
  return <TextField name="reason" required maxLength={512} label={ko ? "결정 사유" : "Decision reason"}
    hint={ko ? "감사 기록에 남습니다. 인증 정보와 시크릿은 제외합니다." :
      "The reason is recorded for audit. Omit credentials and secrets."} />;
}

function reasonRequired(ko: boolean) {
  return (input: Fields) => input.get("reason") ? undefined : ko ? "사유를 입력해야 합니다." : "Enter a reason.";
}

export function OperationActions({ op }: { op: Operation }) {
  const ko = useI18n().locale === "ko";
  if (!eligible(op)) return null;
  const { uid: operationId, generation: baseGeneration } = op.metadata;
  const { phase, reason } = op.status;
  if (PIPELINE.includes(phase) || phase === "RetryWait") {
    return (
      <PlanDialog target={identity(op)} title={ko ? "작업 취소" : "Cancel operation"} icon={CircleStop} destructive
        description={<>{operationId} · {phase}. {ko ? "처리 중인 단계의 결과는 남을 수 있습니다. 계획 적용 후 실제 중단 상태를 확인합니다." :
          "Started steps can still have effects. Check the final state after applying the cancellation."}</>}
        create={(client, _, options) => client.post("/api/v1/operations/{operationId}/cancel/plan", {
          path: { operationId }, body: { baseGeneration }, ...options,
        })} />
    );
  }
  if (phase !== "Held" || (reason !== "result-unknown" && reason !== "cp-history-regressed")) return null;
  return (
    <PlanDialog target={identity(op)} title={ko ? "전환 기준 채택" : "Adopt transition"} icon={GitCompareArrows} destructive
      description={<>{operationId} · {ko ?
        "실제 전환 결과를 확인한 운영자가 대상 한 곳의 새 기준을 채택합니다. 서비스나 경로의 자원 ID와 실행 대상 ID를 대조합니다." :
        "After confirming the observed transition, adopt a new baseline for one target. Check the service or route resource ID and execution target ID."}</>}
      validate={reasonRequired(ko)}
      create={(client, input, options) => client.post("/api/v1/operations/{operationId}/adopt-transition/plan", {
        path: { operationId }, body: {
          baseGeneration, resourceRef: input.get("resource"), targetRef: input.get("target"), reason: input.get("reason"),
        }, ...options,
      })}>
      <IdField name="resource" label={ko ? "서비스 또는 경로 자원 ID" : "Service or route resource ID"} />
      <IdField name="target" label={ko ? "전환 대상 ID" : "Transition target ID"} />
      <Reason />
    </PlanDialog>
  );
}

export function ResolveHeld({ op, resolution, label, hint }: { op: Operation; resolution: HeldResolution; label: string; hint: string }) {
  const ko = useI18n().locale === "ko";
  const { uid: operationId, generation: baseGeneration } = op.metadata;
  if (!eligible(op) || !heldCommands(op).some((item) => item.resolution === resolution)) return null;
  return (
    <PlanDialog target={identity(op) + resolution} title={label} description={<>{operationId} · {hint}</>}
      icon={ListRestart} destructive={resolution !== "retry"} validate={reasonRequired(ko)}
      create={(client, input, options) => client.post("/api/v1/operations/{operationId}/resolve-held/plan", {
        path: { operationId }, body: { baseGeneration, resolution, reason: input.get("reason") }, ...options,
      })}>
      <Reason />
    </PlanDialog>
  );
}
