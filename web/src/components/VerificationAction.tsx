import { ShieldCheck } from "lucide-react";
import { useState } from "react";
import type { ApiClient } from "@/api/client";
import { assertResponse, writesLocked } from "@/api/changes";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { ProblemCard } from "@/components/ProblemCard";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { useSubmission } from "@/hooks/usePlanAction";
import { useI18n } from "@/i18n/I18nProvider";

type Verification = Schemas["Verification"];
type Props = {
  target: string;
  label: string;
  check: (client: ApiClient, signal: AbortSignal) => Promise<Verification>;
  onVerified?: (result: Verification) => void;
  requiredCondition?: string;
};

export function VerificationAction(props: Props) {
  const { access } = useAppContext();
  if (writesLocked(access)) return null;
  return <Check key={props.target} {...props} />;
}

function Check({ target, label, check, onVerified, requiredCondition }: Props) {
  const ko = useI18n().locale === "ko";
  const { client } = useAppContext();
  const [outcome, setOutcome] = useState<Verification>();
  const request = useSubmission<Verification>((result) => {
    setOutcome(result);
    if (succeeded(result)) onVerified?.(result);
  });
  function succeeded(result: Verification) {
    return result.conditions.length > 0 && result.conditions.every((condition) => condition.status === "True") &&
      (!requiredCondition || result.conditions.some((condition) => condition.type === requiredCondition));
  }
  return (
    <div className="grid min-w-0 justify-items-start gap-2 whitespace-normal">
      <Button type="button" variant="outline" size="sm" disabled={request.pending}
        onClick={() => {
          setOutcome(undefined);
          void request.submit(target, async ({ signal }) => {
            const result = await check(client, signal);
            assertResponse(Number.isFinite(Date.parse(result?.checkedAt)) && Array.isArray(result.conditions));
            return result;
          });
        }}>
        <ShieldCheck aria-hidden />{request.pending ? (ko ? "확인 중…" : "Checking…") : label}
      </Button>
      {request.error ? <ProblemCard error={request.error} headingLevel={3} /> : null}
      {outcome ? (
        <div role="status" className="grid max-w-72 gap-1 text-xs">
          <span className={succeeded(outcome) ? "font-medium" : "font-medium text-warning"}>
            {succeeded(outcome) ? (ko ? "검증 완료" : "Verified") : (ko ? "검증을 완료하지 못했습니다." : "Verification incomplete.")}
          </span>
          <Time value={outcome.checkedAt} mode="both" />
          {outcome.conditions.map((condition, index) => (
            <UntrustedText key={index} text={[condition.type, condition.status, condition.reason].filter(Boolean).join(" · ")} source="verification" />
          ))}
        </div>
      ) : null}
    </div>
  );
}
