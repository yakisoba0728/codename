// SC-14 one approval request (docs/design/05-ux.md §9, §4.4–§4.5, §5.7): who
// it is bound to (the plan and its digest), the target, a summary of the
// differences with a link to the plan review (SC-08), risk, expiry, state, the
// approvals and MFA the plan requires, and the operation once the plan was
// applied (SC-05). Each decision requires fresh, action-bound MFA.
import { Ban, ClipboardCheck, Clock, GitCompare, KeyRound, ListChecks, RefreshCw, ShieldCheck, TriangleAlert } from "lucide-react";
import { useEffect, useState } from "react";
import type { ChangePlan } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { CopyButton } from "@/components/CopyButton";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { ApplyReviewedPlan, DecideApproval } from "@/components/ReviewActions";
import { Section, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { Badge } from "@/components/ui/badge";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import {
  DIFF_PREVIEW,
  digestMatches,
  expiryInstants,
  filterQuery,
  isReviewDigest,
  isSettled,
  loadApproval,
  parseFilter,
  planExpiresFirst,
  reviewStep,
  secondsToExpiry,
  stateOf,
  subjectLink,
  type ApprovalDetail,
  type ApprovalState,
} from "./approvals";
import { approvalKindLabel, expiryText, IMPACT_LABEL, RiskBadge, Target } from "./parts";
import { approvalMessages } from "./messages";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { approvalCli, cli, isUuid } from "@/lib/cli";

export function ApprovalPage({ params, query }: PageProps<"approval">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const { org, approval: approvalId } = params;
  const detail = useApi((signal) => loadApproval(client, org, approvalId, signal), [client, org, approvalId]);
  const loaded = detail.status === "ready" ? detail.data : undefined;
  const now = useExpiryClock(loaded ? expiryInstants([loaded]) : []);
  const state = loaded ? stateOf(loaded.approval, loaded.plan, now) : undefined;
  // A reviewer often leaves this tab to run the CLI. Re-read the two
  // records on return instead of leaving the old decision commands in view.
  const reload = detail.reload;
  useEffect(() => {
    if (!state || isSettled(state)) return;
    let away = document.hidden;
    const onLeave = () => { away = true; };
    const onReturn = () => {
      if (away && !document.hidden) {
        away = false;
        reload();
      }
    };
    const visibility = () => { if (document.hidden) onLeave(); else onReturn(); };
    window.addEventListener("blur", onLeave);
    window.addEventListener("focus", onReturn);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.removeEventListener("blur", onLeave);
      window.removeEventListener("focus", onReturn);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [state, reload]);

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.approval.metadata.name} source="approval" /> : t("screen.approval")}
        badges={state ? <PhaseBadge phase={state} /> : null}
        screen="SC-14"
        icon={ClipboardCheck}
        description={t("approval.description")}
        back={{ to: { name: "approvals", params: { org }, query: filterQuery(parseFilter(query)) }, label: t("approval.back") }}
        actions={<RefreshButton onClick={detail.reload} />}
      />
      <AsyncContent state={detail}>
        {(data) => <ApprovalView org={org} detail={data} now={now} reload={reload} />}
      </AsyncContent>
    </>
  );
}

function ApprovalView({ org, detail, now, reload }: { org: string; detail: ApprovalDetail; now: number; reload: () => void }) {
  const { approval, plan } = detail;
  const state = stateOf(approval, plan, now);
  const step = reviewStep(detail, now);
  return (
    <>
      {/* Same order as SC-08: what it is, then what to do, then the details. */}
      <Summary detail={detail} state={state} now={now} />
      {detail.planError !== undefined ? <ProblemCard error={detail.planError} onRetry={reload} /> : null}
      <Next org={org} detail={detail} now={now} state={state} />
      {plan ? <DiffSummary plan={plan} /> : null}
      {plan ? <Requirements requirements={plan.status.requiredApprovals} /> : null}
      <OperationSection plan={plan} state={state} />
      <ConditionsSectionOf conditions={approval.status.conditions} />
      {detail.planError === undefined && (step === "decide" || step === "external") ? (
        <DecideApproval key={approval.spec.planDigest} approval={approval} plan={plan} reload={reload} />
      ) : null}
      {step === "apply" && plan ? (
        <ApplyReviewedPlan key={approval.spec.planDigest} plan={plan} approval={approval} />
      ) : null}
    </>
  );
}

function Next({ org, detail, state, now }: { org: string; detail: ApprovalDetail; state: ApprovalState; now: number }) {
  const { t, locale } = useI18n();
  const copy = approvalMessages[locale];
  const { approval, plan } = detail;
  const id = approval.metadata.uid;
  const digest = approval.spec.planDigest;
  const step = reviewStep(detail, now);
  if (step !== "settled" && detail.planError !== undefined) return null;
  if (step === "invalid") {
    return <NextStep icon={TriangleAlert} command={approvalCli.show(id, org)}>{copy.invalid}</NextStep>;
  }
  if (step === "refresh") {
    return (
      <NextStep icon={RefreshCw} command={cli.planShow(approval.spec.planRef)}>
        {state === "Pending" ? copy.pending : copy.approved}
      </NextStep>
    );
  }
  if (step === "external") {
    return <ExternalReview org={org} detail={detail} />;
  }
  switch (state) {
    case "Pending":
      return <DecisionCommands org={org} detail={detail} />;
    case "Approved":
      return (
        <NextStep icon={ShieldCheck} command={approvalCli.applyWithApproval(approval.spec.planRef, id, digest)}>
          {t("approval.nextApproved")}
          {plan?.status.risk === "destructive" ? ` ${copy.destructive}` : null}
        </NextStep>
      );
    case "Consumed":
      return (
        <NextStep icon={ListChecks}>
          {t("approval.nextConsumed")}
          {plan?.status.operationRef ? (
            <>
              {" "}
              <TextLink to={{ name: "operation", params: { operation: plan.status.operationRef } }}>{t("approval.openOperation")}</TextLink>
            </>
          ) : null}
        </NextStep>
      );
    case "Denied":
      return <NextStep icon={Ban}>{t("approval.nextDenied")}</NextStep>;
    case "Superseded":
      return (
        <NextStep icon={RefreshCw} command={approvalCli.list(org)}>
          {t("approval.nextSuperseded")}
        </NextStep>
      );
    case "Outdated":
      return (
        <NextStep icon={RefreshCw} command={approvalCli.list(org)}>
          {t("approval.nextOutdated")}
        </NextStep>
      );
    case "Expired":
      return <NextStep icon={Clock}>{t("approval.nextExpired")}</NextStep>;
  }
}

function DecisionCommands({ org, detail }: { org: string; detail: ApprovalDetail }) {
  const { t } = useI18n();
  const id = detail.approval.metadata.uid;
  const digest = detail.approval.spec.planDigest;
  return (
    <NextSteps label={t("approval.nextTitle")}>
      <NextStep icon={KeyRound} command={approvalCli.approve(id, org, digest)}>{t("approval.nextPending")}</NextStep>
      <NextStep command={approvalCli.deny(id, org, digest)}>{t("approval.nextDeny")}</NextStep>
    </NextSteps>
  );
}

function ExternalReview({ org, detail }: { org: string; detail: ApprovalDetail }) {
  const { locale } = useI18n();
  const copy = approvalMessages[locale];
  const [open, setOpen] = useState(false);
  return (
    <>
      <NextStep command={approvalCli.show(detail.approval.metadata.uid, org)}>{copy.checkRequest}</NextStep>
      <details onToggle={(event) => setOpen(event.currentTarget.open)}>
        <summary className="mb-3 cursor-pointer text-sm font-medium">{copy.reviewed}</summary>
        {open ? <DecisionCommands org={org} detail={detail} /> : null}
      </details>
    </>
  );
}

function Summary({ detail, state, now }: { detail: ApprovalDetail; state: ApprovalState; now: number }) {
  const { t, locale, formatRelative } = useI18n();
  const copy = approvalMessages[locale];
  const { approval, plan } = detail;
  const { status, metadata } = approval;
  const seconds = secondsToExpiry(approval, now);
  const earlier = !isSettled(state) && planExpiresFirst(detail);
  const expiry = (isSettled(state) && state !== "Expired") || (state === "Expired" && seconds !== undefined && seconds > 0) || earlier
    ? undefined
    : seconds !== undefined && Math.abs(seconds) < 60
      ? formatRelative(status.expiresAt, now)
      : expiryText(t, seconds);

  return (
    <Section icon={ClipboardCheck} title={t("approval.summaryTitle")}>
      {plan === undefined ? (
        <p role="note" className="flex items-start gap-2 text-sm text-warning">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" />
          <span>{detail.planError !== undefined ? copy.retryPlan : t("approval.planMissing")}</span>
        </p>
      ) : null}
      {plan && !digestMatches(approval, plan) ? (
        <p role="note" className="flex items-start gap-2 text-sm text-warning">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" />
          <span>{t("approval.digestChanged")}</span>
        </p>
      ) : null}
      <Facts
        items={[
          [
            t("approval.state"),
            <span key="state" className="flex flex-wrap items-center gap-2">
              <PhaseBadge phase={state} />
              {state === "Superseded" ? <ToneBadge tone="neutral">{t("approval.supersededBadge")}</ToneBadge> : null}
              {status.phase !== state ? (
                <span title={t("approval.apiPhase")}>
                  <Code muted className="text-xs">
                    {status.phase}
                  </Code>
                </span>
              ) : null}
            </span>,
          ],
          [
            t("approval.plan"),
            <span key="plan" className="flex flex-col items-start gap-1">
              {plan && plan.metadata.name !== approval.spec.planRef ? <UntrustedText text={plan.metadata.name} source="change-plan" /> : null}
              {plan ? <PhaseBadge phase={plan.status.phase} /> : null}
              <ReviewValue value={approval.spec.planRef} label={t("changePlan.id")} />
              <TextLink to={{ name: "changePlan", params: { plan: approval.spec.planRef } }}>{t("approval.openPlan")}</TextLink>
            </span>,
          ],
          [t("approval.target"), plan ? <TargetFact key="target" plan={plan} /> : <Dash key="target" />],
          [t("approval.risk"), plan ? <RiskFact key="risk" plan={plan} /> : undefined],
          [t("approval.impact"), plan ? t(IMPACT_LABEL[plan.status.impact]) : undefined],
          [
            plan && plan.status.expiresAt !== status.expiresAt ? copy.requestExpires : t("approval.expires"),
            <span key="expires" className="flex flex-col gap-0.5">
              <Time value={status.expiresAt} />
              {expiry ? (
                <span className={cn("inline-flex items-center gap-1.5 text-xs font-normal", state === "Expired" ? "text-destructive" : "text-muted-foreground")}>
                  <Clock className="size-3.5" />
                  {expiry}
                </span>
              ) : null}
            </span>,
          ],
          [
            copy.planExpires,
            plan && plan.status.expiresAt !== status.expiresAt ? (
              <span key="plan-expiry" className="flex flex-col gap-1">
                <Time value={plan.status.expiresAt} mode={earlier ? "both" : "absolute"} />
                {earlier ? <span className="text-xs text-warning">{copy.earlier}</span> : null}
              </span>
            ) : undefined,
          ],
          [t("approval.created"), <Time key="created" value={metadata.createdAt} mode="both" />],
          [t("approval.decided"), status.decidedAt ? <Time key="decided" value={status.decidedAt} mode="both" /> : undefined],
          [
            t("approval.decidedBy"),
            status.actorRef ? (
              <span key="actor" className="flex flex-col gap-0.5">
                <Ident value={status.actorRef} />
                <span className="text-xs font-normal text-muted-foreground">{t("approval.decidedByNote")}</span>
              </span>
            ) : undefined,
          ],
          [t("approval.id"), <ReviewValue key="id" value={metadata.uid} label={t("approval.id")} />],
        ]}
      />
      <Facts
        className="sm:grid-cols-1 lg:grid-cols-1"
        items={[
          [
            t("approval.digest"),
            <span key="digest" className="flex flex-col gap-1">
              <ReviewValue value={approval.spec.planDigest} label={t("approval.digest")} digest />
              <span className="text-xs font-normal text-muted-foreground">{t("approval.digestHint")}</span>
            </span>,
          ],
        ]}
      />
    </Section>
  );
}

function ReviewValue({ value, label, digest }: { value: string; label: string; digest?: boolean }) {
  const valid = digest ? isReviewDigest(value) : isUuid(value);
  return (
    <span role="group" aria-label={label} className="inline-flex max-w-full items-start gap-1">
      <Code className="min-w-0 select-all [overflow-wrap:anywhere]">{value}</Code>
      {valid ? <CopyButton text={value} /> : null}
    </span>
  );
}

const LINK_LABEL = {
  app: "approval.openApp",
  server: "approval.openServer",
  cluster: "approval.openCluster",
  operation: "approval.openOperation",
} as const;

function TargetFact({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const link = subjectLink(plan);
  return (
    <span className="flex flex-col items-start gap-1">
      <Target plan={plan} />
      {link ? <TextLink to={link.to}>{t(LINK_LABEL[link.label])}</TextLink> : null}
    </span>
  );
}

function RiskFact({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  return (
    <span className="flex flex-wrap items-center gap-2">
      <RiskBadge risk={plan.status.risk} />
      {plan.status.irreversible ? <ToneBadge tone="bad">{t("changePlan.irreversible")}</ToneBadge> : null}
    </span>
  );
}

function DiffSummary({ plan }: { plan: ChangePlan }) {
  const { t, formatNumber } = useI18n();
  const diff = plan.status.diff;
  const shown = diff.slice(0, DIFF_PREVIEW);
  return (
    <Section icon={GitCompare} title={t("approval.diffTitle")} description={t("approval.diffDescription")} count={diff.length}>
      {diff.length === 0 ? (
        <SectionNote>{t("approval.diffEmpty")}</SectionNote>
      ) : (
        <ul className="flex flex-col gap-1.5">
          {shown.map((item) => (
            <li key={`${item.change}:${item.path}`} className="flex min-w-0 items-center gap-2 text-sm">
              <Badge variant="secondary" className="shrink-0">
                {t(`changePlan.change.${item.change}`)}
              </Badge>
              <Code className="min-w-0 [overflow-wrap:anywhere]">{item.path}</Code>
            </li>
          ))}
        </ul>
      )}
      {diff.length > shown.length ? (
        <SectionNote>{t("approval.diffMore", { count: formatNumber(diff.length - shown.length) })}</SectionNote>
      ) : null}
      <TextLink to={{ name: "changePlan", params: { plan: plan.metadata.uid } }}>{t("approval.openPlan")}</TextLink>
    </Section>
  );
}

function Requirements({ requirements }: { requirements: ChangePlan["status"]["requiredApprovals"] }) {
  const { t, formatNumber } = useI18n();
  return (
    <Section icon={KeyRound} title={t("approval.mfaTitle")} description={t("approval.mfaDescription")}>
      {requirements.length === 0 ? (
        <SectionNote>{t("approval.mfaNone")}</SectionNote>
      ) : (
        <ul className="flex flex-wrap gap-3">
          {requirements.map((requirement) => {
            const key = approvalKindLabel(requirement.kind);
            return (
              <li key={requirement.kind} className="flex items-center gap-2 rounded-lg border bg-muted/20 px-3 py-2 text-sm">
                <span className="font-medium">{key ? t(key) : requirement.kind}</span>
                <Code muted className="text-xs">
                  {requirement.kind}
                </Code>
                <Badge variant="secondary" className="tabular-nums">
                  {t("changePlan.approvalCount", { count: formatNumber(requirement.count) })}
                </Badge>
              </li>
            );
          })}
        </ul>
      )}
    </Section>
  );
}

/** The operation of the applied plan (SC-05). Never says the approval "ran": only the operation did. */
function OperationSection({ plan, state }: { plan: ChangePlan | undefined; state: ApprovalState }) {
  const { t } = useI18n();
  const operation = plan?.status.operationRef;
  if (!operation && state !== "Consumed") return null;
  return (
    <Section icon={ListChecks} title={t("approval.operationTitle")} description={t("approval.operationDescription")}>
      {operation ? (
        <span className="flex flex-wrap items-center gap-3 text-sm">
          <Ident value={operation} />
          <TextLink to={{ name: "operation", params: { operation } }}>{t("approval.openOperation")}</TextLink>
        </span>
      ) : (
        <SectionNote>{t("approval.operationNone")}</SectionNote>
      )}
    </Section>
  );
}

function ConditionsSectionOf({ conditions }: { conditions: ApprovalDetail["approval"]["status"]["conditions"] }) {
  const { t } = useI18n();
  return <ConditionsSection conditions={conditions} title={t("approval.conditionsTitle")} />;
}
