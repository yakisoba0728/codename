import { ClipboardCheck, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { applyReviewed, canApply, decideReviewed, requiresMFA, writesLocked, type Decision } from "@/api/changes";
import type { Approval, ChangePlan, Operation } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, TextField } from "@/components/ActionFields";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { ActionFactorField, PasskeyProblem } from "@/components/ActionFactorField";
import { passkeyFactor, validFactor, type ActionFactor } from "@/api/passkeys";
import { Section } from "@/components/Section";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { useSubmission } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";
import { navigate } from "@/router/navigation";

export function ApplyReviewedPlan({ plan, approval }: { plan: ChangePlan; approval?: Approval }) {
  const { access } = useAppContext();
  if (writesLocked(access) || !canApply(plan)) return null;
  return <ApplyForm key={[plan.metadata.uid, plan.status.digest, approval?.metadata.uid].join(":")} plan={plan} approval={approval} />;
}

function ApplyForm({ plan, approval }: { plan: ChangePlan; approval?: Approval }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const { status } = plan;
  const [confirmed, setConfirmed] = useState(false);
  const [confirmation, setConfirmation] = useState("");
  const [totp, setTotp] = useState<ActionFactor>("");
  const action = useSubmission<Operation>((op) => navigate({ name: "operation", params: { operation: op.metadata.uid } }));

  const destructive = status.risk === "destructive";
  const needsMFA = requiresMFA(plan);
  const enabled = !action.pending && confirmed && (!destructive || confirmation === status.subjectName) &&
    (!needsMFA || validFactor(totp));
  return (
    <Section icon={ClipboardCheck} title={ko ? "검토한 계획 적용" : "Apply reviewed plan"}
      description={ko ? "표시된 변경 사항을 적용하고 작업 진행 화면을 엽니다." : "Submit these changes and open the operation to follow its progress."}>
      <ImeSafeForm aria-busy={action.pending} onSubmit={(event) => {
        event.preventDefault();
        if (!enabled) return;
        if (totp !== passkeyFactor) setTotp("");
        const intent = JSON.stringify([plan.metadata.uid, status.digest, approval?.metadata.uid]);
        void action.submit(intent, (options) => applyReviewed(client, plan, { confirmation, totp, approval }, options));
      }}>
        <fieldset className="grid min-w-0 gap-4" disabled={action.pending}>
          {destructive && status.subjectName ? (
            <TextField name="confirmation" required
              label={ko ? "대상 이름을 그대로 입력하세요" : "Type the exact target name"}
              hint={<UntrustedText text={status.subjectName} source="plan" />}
              value={confirmation} onChange={(event) => setConfirmation(event.target.value)} />
          ) : null}
          <CheckField required checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)}
            label={ko ? "대상과 변경 내역, 영향을 확인했습니다." : "I reviewed the target, changes and impact."} />
          {needsMFA ? <ActionFactorField value={totp} onChange={setTotp} /> : null}
          {action.error ? <PasskeyProblem error={action.error} alternative={totp === passkeyFactor} /> : null}
          <Button className="w-fit" type="submit" variant={destructive || status.irreversible ? "destructive" : "default"} disabled={!enabled}>
            {action.pending ? (ko ? "요청 중…" : "Submitting…") : (ko ? "계획 적용" : "Apply plan")}
          </Button>
        </fieldset>
      </ImeSafeForm>
    </Section>
  );
}

export function DecideApproval({ approval, plan, reload }: { approval: Approval; plan?: ChangePlan; reload: () => void }) {
  const { access } = useAppContext();
  if (writesLocked(access)) return null;
  return <DecisionForm key={[approval.metadata.uid, approval.spec.planDigest, plan?.status.digest].join(":")}
    approval={approval} plan={plan} reload={reload} />;
}

function DecisionForm({ approval, plan, reload }: { approval: Approval; plan?: ChangePlan; reload: () => void }) {
  const { client } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [decision, setDecision] = useState<Decision>();
  const [reviewed, setReviewed] = useState(false);
  const [digest, setDigest] = useState("");
  const [totp, setTotp] = useState<ActionFactor>("");
  const action = useSubmission<Approval>(reload);
  const expected = plan?.status.digest ?? digest;
  const enabled = reviewed && !action.pending && expected === approval.spec.planDigest && validFactor(totp);
  const approve = ko ? "승인" : "Approve";
  const deny = ko ? "거부" : "Deny";
  const choose = (next?: Decision) => {
    action.reset();
    setDecision(next);
    setTotp("");
    setReviewed(false);
    setDigest("");
  };
  return (
    <Section icon={ShieldCheck} title={ko ? "승인 요청 결정" : "Decide on this request"}
      description={ko ? "결정은 이 요청에만 기록됩니다. 승인 후 적용은 별도 단계입니다." : "Your decision applies to this request only. Applying the plan is a separate step."}>
      {!decision ? (
        <div className="flex flex-wrap gap-2">
          <Button type="button" onClick={() => choose("approve")}>{approve}</Button>
          <Button type="button" variant="outline" onClick={() => choose("deny")}>{deny}</Button>
        </div>
      ) : (
        <ImeSafeForm aria-busy={action.pending} onSubmit={(event) => {
          event.preventDefault();
          if (!enabled) return;
          if (totp !== passkeyFactor) setTotp("");
          void action.submit(JSON.stringify([approval.metadata.uid, decision, expected]),
            (options) => decideReviewed(client, approval, plan, decision, expected, totp, options));
        }}>
          <fieldset disabled={action.pending} className="grid min-w-0 gap-4">
            {!plan ? (
              <TextField name="reviewedDigest" label={ko ? "요청자의 검토 자료에 있는 계획 digest" : "Plan digest from the requester’s review"}
                value={digest} onChange={(e) => setDigest(e.target.value.trim())} required maxLength={71}
                hint={ko ? "원본 계획을 직접 조회할 수 없습니다. 별도로 전달받은 자료에서 대상과 변경 내역을 확인하세요." :
                  "The plan is unavailable to this session. Verify the target and changes against the separate review materials."} />
            ) : null}
            <CheckField required checked={reviewed} onChange={(e) => setReviewed(e.target.checked)}
              label={ko ? "검토한 계획 ID와 digest가 요청과 일치합니다." : "The reviewed plan ID and digest match this request."} />
            <ActionFactorField value={totp} onChange={setTotp} />
            {action.error ? <PasskeyProblem error={action.error} alternative={totp === passkeyFactor} /> : null}
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={!enabled} variant={decision === "deny" ? "destructive" : "default"}>
                {action.pending ? (ko ? "기록 중…" : "Recording…") : decision === "deny" ?
                  (ko ? "거부 확정" : "Confirm denial") : (ko ? "승인 확정" : "Confirm approval")}
              </Button>
              <Button type="button" variant="outline" onClick={() => choose()}>{ko ? "취소" : "Cancel"}</Button>
            </div>
          </fieldset>
        </ImeSafeForm>
      )}
    </Section>
  );
}
