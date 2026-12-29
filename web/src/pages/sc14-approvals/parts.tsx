// Small pieces both SC-14 pages share: risk, required approvals, target, differences.
import type { ChangePlan } from "@/api/types";
import { Ident } from "@/components/Ident";
import { ToneBadge } from "@/components/PhaseBadge";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash } from "@/components/Values";
import { Badge } from "@/components/ui/badge";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import type { Tone } from "@/lib/phase";
import { countDifferences, roughDuration } from "../sc08-change-plan/changePlan";

type Risk = ChangePlan["status"]["risk"];

const RISK_TONE: Readonly<Record<Risk, Tone>> = { read: "ok", safe: "ok", change: "progress", sensitive: "warn", destructive: "bad" };

export const RISK_LABEL: Readonly<Record<Risk, MessageKey>> = {
  read: "changePlan.risk.read",
  safe: "changePlan.risk.safe",
  change: "changePlan.risk.change",
  sensitive: "changePlan.risk.sensitive",
  destructive: "changePlan.risk.destructive",
};

export const IMPACT_LABEL: Readonly<Record<ChangePlan["status"]["impact"], MessageKey>> = {
  instant: "changePlan.impact.instant",
  rolling: "changePlan.impact.rolling",
  rebuild: "changePlan.impact.rebuild",
  disruptive: "changePlan.impact.disruptive",
  data: "changePlan.impact.data",
};

/** The full names (detail page) and the short ones (list badges). */
const APPROVAL_KIND: Readonly<Record<string, MessageKey>> = {
  person: "changePlan.approval.person",
  mfa: "changePlan.approval.mfa",
  "fresh-mfa": "changePlan.approval.fresh-mfa",
};
const APPROVAL_KIND_SHORT: Readonly<Record<string, MessageKey>> = {
  person: "approvals.kind.person",
  mfa: "approvals.kind.mfa",
  "fresh-mfa": "approvals.kind.fresh-mfa",
};

export function RiskBadge({ risk }: { risk: Risk }) {
  const { t } = useI18n();
  return <ToneBadge tone={RISK_TONE[risk]}>{t(RISK_LABEL[risk])}</ToneBadge>;
}

/** The kinds of approval the plan requires, as badges (one per kind). */
export function RequiredKinds({ requirements }: { requirements: ChangePlan["status"]["requiredApprovals"] }) {
  const { t, formatNumber } = useI18n();
  if (requirements.length === 0) return <Dash />;
  return (
    <span className="flex flex-wrap gap-1.5">
      {requirements.map((requirement) => {
        const key = APPROVAL_KIND_SHORT[requirement.kind];
        return (
          <Badge key={requirement.kind} variant="secondary" title={requirement.kind}>
            {key ? t(key) : requirement.kind}
            {requirement.count > 1 ? ` × ${formatNumber(requirement.count)}` : null}
          </Badge>
        );
      })}
    </span>
  );
}

export function approvalKindLabel(kind: string): MessageKey | undefined {
  return APPROVAL_KIND[kind];
}

/** The plan's target kind and name (the destructive-plan snapshot) or ID. */
export function Target({ plan }: { plan: ChangePlan }) {
  const { kind, uid } = plan.spec.subjectRef;
  return (
    <span className="flex flex-col items-start gap-1">
      <Badge variant="secondary" className="font-mono">
        {kind}
      </Badge>
      {plan.status.subjectName ? <UntrustedText text={plan.status.subjectName} source="change-plan" mono /> : null}
      {plan.status.subjectName !== uid ? <Ident value={uid} className="text-xs text-muted-foreground" /> : null}
    </span>
  );
}

/** "추가 2 · 변경 1 · 삭제 0" */
export function DiffCounts({ plan }: { plan: ChangePlan }) {
  const { t, formatNumber } = useI18n();
  const counts = countDifferences(plan.status.diff);
  if (counts.total === 0) return <span className="text-muted-foreground">{t("approvals.noDiff")}</span>;
  return (
    <span className="text-sm tabular-nums">
      {t("changePlan.diffCounts", {
        add: formatNumber(counts.add),
        replace: formatNumber(counts.replace),
        remove: formatNumber(counts.remove),
      })}
    </span>
  );
}

/** Expiry in words for a number of seconds from now (negative: ago). */
export function expiryText(t: Translate, seconds: number | undefined): string | undefined {
  if (seconds === undefined) return undefined;
  const { unit, count } = roughDuration(Math.abs(seconds));
  const duration = t(`changePlan.duration.${unit}`, { count });
  return t(seconds > 0 ? "approval.expiresIn" : "approval.expiredAgo", { duration });
}
