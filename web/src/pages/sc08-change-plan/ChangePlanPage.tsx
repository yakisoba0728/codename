// SC-08 change review (docs/design/05-ux.md §9, §5.7, §8.1): one ChangePlan with
// its target, the before/after difference per field path, impact and risk,
// required approvals, expiry and digest. Apply only the reviewed, ready plan.
import {
  ClipboardCheck,
  Clock,
  GitCompare,
  Gauge,
  KeyRound,
  OctagonAlert,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  TriangleAlert,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import type { ReactNode } from "react";
import type { ChangePlan } from "@/api/types";
import { assertResponse } from "@/api/changes";
import { ApplyReviewedPlan } from "@/components/ReviewActions";
import { useAppContext } from "@/app/AppContext";
import { useAppName, useClusterName, useEnvName, useProjectName, useServerName } from "@/app/names";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NamedRef } from "@/components/NamedRef";
import { NextStep, NextSteps as NextStepList } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge, TONE_CLASSES, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { Badge } from "@/components/ui/badge";
import { useApi } from "@/hooks/useApi";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import type { Tone } from "@/lib/phase";
import { cn } from "@/lib/utils";
import { useExpiryClock } from "@/hooks/useExpiryClock";
import { expiryOf, nextAction, roughDuration, type Expiry } from "./changePlan";
import { DiffView } from "./DiffView";

type Impact = ChangePlan["status"]["impact"];
type Risk = ChangePlan["status"]["risk"];

const IMPACT: Readonly<Record<Impact, { label: MessageKey; hint: MessageKey; tone: Tone }>> = {
  instant: { label: "changePlan.impact.instant", hint: "changePlan.impact.instantHint", tone: "ok" },
  rolling: { label: "changePlan.impact.rolling", hint: "changePlan.impact.rollingHint", tone: "progress" },
  rebuild: { label: "changePlan.impact.rebuild", hint: "changePlan.impact.rebuildHint", tone: "progress" },
  disruptive: { label: "changePlan.impact.disruptive", hint: "changePlan.impact.disruptiveHint", tone: "warn" },
  data: { label: "changePlan.impact.data", hint: "changePlan.impact.dataHint", tone: "bad" },
};

const RISK: Readonly<Record<Risk, { label: MessageKey; hint: MessageKey; icon: LucideIcon; tone: Tone }>> = {
  read: { label: "changePlan.risk.read", hint: "changePlan.risk.readHint", icon: ShieldCheck, tone: "ok" },
  safe: { label: "changePlan.risk.safe", hint: "changePlan.risk.safeHint", icon: ShieldCheck, tone: "ok" },
  change: { label: "changePlan.risk.change", hint: "changePlan.risk.changeHint", icon: TriangleAlert, tone: "progress" },
  sensitive: { label: "changePlan.risk.sensitive", hint: "changePlan.risk.sensitiveHint", icon: ShieldAlert, tone: "warn" },
  destructive: {
    label: "changePlan.risk.destructive",
    hint: "changePlan.risk.destructiveHint",
    icon: OctagonAlert,
    tone: "bad",
  },
};

const APPROVAL: Readonly<Record<string, MessageKey>> = {
  person: "changePlan.approval.person",
  mfa: "changePlan.approval.mfa",
  "fresh-mfa": "changePlan.approval.fresh-mfa",
};

export function ChangePlanPage({ params }: PageProps<"changePlan">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const plan = useApi(
    async (signal) => {
      const current = await client.get("/api/v1/change-plans/{planId}", { path: { planId: params.plan }, signal });
      assertResponse(current?.kind === "ChangePlan" && current.metadata?.uid === params.plan);
      return current;
    },
    [client, params.plan],
  );

  const loaded = plan.status === "ready" ? plan.data : undefined;

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.metadata.name} source="change-plan" /> : t("screen.changePlan")}
        badges={
          loaded ? (
            <>
              <PhaseBadge phase={loaded.status.phase} />
              {loaded.status.irreversible ? (
                <ToneBadge tone="bad">
                  {t("changePlan.irreversible")}
                </ToneBadge>
              ) : null}
            </>
          ) : null
        }
        screen="SC-08"
        icon={GitCompare}
        description={t("changePlan.description")}
        back={{ to: { name: "operations" }, label: t("screen.operations") }}
        actions={<RefreshButton onClick={plan.reload} />}
      />
      <AsyncContent state={plan}>{(data) => <PlanView plan={data} />}</AsyncContent>
    </>
  );
}

function PlanView({ plan }: { plan: ChangePlan }) {
  const { status } = plan;
  const now = useExpiryClock([status.expiresAt]);
  const expiry = expiryOf(status.phase, status.expiresAt, now);
  return (
    <>
      <Summary plan={plan} expiry={expiry} />
      <NextSteps plan={plan} expiry={expiry} />
      <DiffView key={plan.metadata.uid} diff={status.diff} />
      <Approvals requirements={status.requiredApprovals} />
      {status.ownershipChallenge ? <OwnershipChallenge challenge={status.ownershipChallenge} /> : null}
      <Conditions conditions={status.conditions} />
      {expiry.state === "active" && status.phase === "Ready" ? (
        <ApplyReviewedPlan key={status.digest} plan={plan} />
      ) : null}
    </>
  );
}

function Summary({ plan, expiry }: { plan: ChangePlan; expiry: Expiry }) {
  const { t } = useI18n();
  const { status, metadata } = plan;

  return (
    <Section icon={ClipboardCheck} title={t("changePlan.summaryTitle")}>
      <div className="grid gap-4 md:grid-cols-2">
        <ImpactCard impact={status.impact} />
        <RiskCard risk={status.risk} irreversible={status.irreversible} />
      </div>
      <Facts
        items={[
          [t("changePlan.subject"), <Subject key="subject" plan={plan} />],
          [t("changePlan.subjectName"), status.subjectName ? <Ident key="subjectName" value={status.subjectName} /> : undefined],
          [t("changePlan.scope"), <Scope key="scope" plan={plan} />],
          [
            t("changePlan.expires"),
            <span key="expires" className="flex flex-col gap-0.5">
              <Time value={status.expiresAt} />
              {expiry.state === "moot" ? null : (
                <span
                  className={cn(
                    "inline-flex items-center gap-1.5 text-xs font-normal",
                    expiry.state === "active" ? "text-muted-foreground" : "text-destructive",
                  )}
                >
                  <Clock className="size-3.5" />
                  {expiry.state === "unknown" ? t("changePlan.expiryUnknown") : expiryText(t, expiry.state, expiry.seconds)}
                </span>
              )}
            </span>,
          ],
          [t("changePlan.operation"), status.operationRef ? <OperationLink key="operation" uid={status.operationRef} /> : undefined],
          [t("changePlan.baseGeneration"), <span key="generation" className="tabular-nums">{status.baseGeneration}</span>],
          [t("changePlan.created"), <Time key="created" value={metadata.createdAt} mode="both" />],
          [t("changePlan.updated"), <Time key="updated" value={metadata.updatedAt} mode="both" />],
          [t("changePlan.id"), <Ident key="id" value={metadata.uid} />],
        ]}
      />
      <Facts
        className="sm:grid-cols-1 lg:grid-cols-1"
        items={[
          [t("changePlan.digest"), <Code key="digest" className="[overflow-wrap:anywhere] select-all">{status.digest}</Code>],
        ]}
      />
    </Section>
  );
}

function expiryText(t: Translate, state: "expired" | "active", seconds: number): string {
  if (seconds < 60) return t(state === "expired" ? "changePlan.expiredNow" : "changePlan.expirySoon");
  const { unit, count } = roughDuration(seconds);
  const duration = t(`changePlan.duration.${unit}`, { count });
  return state === "expired" ? t("changePlan.expiredAgo", { duration }) : t("changePlan.expiresIn", { duration });
}

function LevelCard({
  icon: Icon,
  title,
  value,
  tone,
  hint,
  children,
}: {
  icon: LucideIcon;
  title: string;
  value: string;
  tone: Tone;
  hint: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-2 rounded-lg border bg-muted/20 p-4">
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <Icon className="size-4" />
        {title}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline" data-tone={tone} className={cn("px-2.5 py-1 text-sm font-semibold", TONE_CLASSES[tone])}>
          {value}
        </Badge>
        {children}
      </div>
      <p className="text-sm text-muted-foreground">{hint}</p>
    </div>
  );
}

function ImpactCard({ impact }: { impact: Impact }) {
  const { t } = useI18n();
  const entry = IMPACT[impact];
  return (
    <LevelCard icon={Gauge} title={t("changePlan.impactTitle")} value={t(entry.label)} tone={entry.tone} hint={t(entry.hint)}>
      <Code muted className="text-xs">
        {impact}
      </Code>
    </LevelCard>
  );
}

function RiskCard({ risk, irreversible }: { risk: Risk; irreversible: boolean }) {
  const { t } = useI18n();
  const entry = RISK[risk];
  return (
    <LevelCard
      icon={entry.icon}
      title={t("changePlan.riskTitle")}
      value={t(entry.label)}
      tone={entry.tone}
      hint={irreversible ? t("changePlan.irreversibleHint") : t("changePlan.riskNote")}
    >
      <Code muted className="text-xs">
        {risk}
      </Code>
      {irreversible ? (
        <span className="inline-flex items-center gap-1 text-xs text-destructive">
          <Undo2 className="size-3.5" />
          {t("changePlan.irreversible")}
        </span>
      ) : (
        <span className="text-xs text-muted-foreground">{t("changePlan.reversible")}</span>
      )}
    </LevelCard>
  );
}

/** The plan's target; links to its screen when the plan carries the IDs that screen needs. */
function Subject({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const { kind, uid } = plan.spec.subjectRef;
  const { org, project, environment } = plan.metadata;
  // The target's name, read once per ID (the breadcrumb cache); the UID is shown either way.
  const appName = useAppName(kind === "Application" ? org : undefined, project, environment, uid);
  const serverName = useServerName(kind === "Server" ? org : undefined, uid);
  const clusterName = useClusterName(kind === "Cluster" ? org : undefined, uid);
  const name = kind === "Application" ? appName : kind === "Server" ? serverName : kind === "Cluster" ? clusterName : undefined;
  let link: ReactNode = null;
  if (kind === "Application" && org && project && environment) {
    link = (
      <TextLink to={{ name: "app", params: { org, project, env: environment, app: uid } }}>{t("changePlan.openApp")}</TextLink>
    );
  } else if (kind === "Server" && org) {
    link = (
      <TextLink to={{ name: "server", params: { org, server: uid } }}>{t("changePlan.openServer")}</TextLink>
    );
  } else if (kind === "Cluster" && org) {
    link = (
      <TextLink to={{ name: "cluster", params: { org, cluster: uid } }}>{t("changePlan.openCluster")}</TextLink>
    );
  } else if (kind === "Operation") {
    link = <OperationLink uid={uid} />;
  }
  return (
    <span className="flex flex-col items-start gap-1">
      <span className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary" className="font-mono">
          {kind}
        </Badge>
        <NamedRef uid={uid} name={name} source={kind.toLowerCase()} inline />
      </span>
      {link}
    </span>
  );
}

function Scope({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const { orgs } = useAppContext();
  const { org, project, environment } = plan.metadata;
  const projectName = useProjectName(org, project);
  const envName = useEnvName(org, project, environment);
  const parts: [string, string, string | undefined][] = [];
  if (org) parts.push([t("changePlan.scopeOrg"), org, orgs.find((o) => o.metadata.uid === org)?.metadata.name]);
  if (project) parts.push([t("changePlan.scopeProject"), project, projectName]);
  if (environment) parts.push([t("changePlan.scopeEnv"), environment, envName]);
  if (parts.length === 0) return <Dash />;
  return (
    <span className="flex flex-col gap-0.5">
      {parts.map(([label, value, name]) => (
        <span key={label} className="flex items-baseline gap-2">
          <span className="w-16 shrink-0 text-xs text-muted-foreground">{label}</span>
          <NamedRef uid={value} name={name} source={label} inline />
        </span>
      ))}
    </span>
  );
}

function OperationLink({ uid }: { uid: string }) {
  const { t } = useI18n();
  return (
    <span className="flex flex-col items-start gap-0.5">
      <Ident value={uid} />
      <TextLink to={{ name: "operation", params: { operation: uid } }}>{t("changePlan.openOperation")}</TextLink>
    </span>
  );
}

function NextSteps({ plan, expiry }: { plan: ChangePlan; expiry: Expiry }) {
  const { t } = useI18n();
  const { status } = plan;
  if (expiry.state === "unknown") return <NextStep icon={RefreshCw}>{t("changePlan.expiryUnknown")}</NextStep>;
  const action = nextAction(status.phase, plan.metadata.uid, expiry.state === "expired", {
    digest: status.digest,
    org: plan.metadata.org,
  });
  switch (action.kind) {
    case "approve":
      return (
        <NextStepList label={t("changePlan.nextTitle")}>
          <NextStep command={action.reviewCommand}>{t("changePlan.nextReview")}</NextStep>
          <NextStep icon={KeyRound} command={action.approvalCommand}>
            {t("changePlan.nextApprove")}{" "}
            {plan.metadata.org ? (
              <TextLink to={{ name: "approvals", params: { org: plan.metadata.org }, query: { status: "pending" } }}>
                {t("screen.approvals")}
              </TextLink>
            ) : null}
          </NextStep>
        </NextStepList>
      );
    case "apply":
      return <NextStep command={action.command}>{t("changePlan.nextApply")}</NextStep>;
    case "applied":
      return (
        <NextStep icon={ShieldCheck}>
          {t("changePlan.nextApplied")}
          {status.operationRef ? (
            <>
              {" "}
              <TextLink to={{ name: "operation", params: { operation: status.operationRef } }}>
                {t("changePlan.openOperation")}
              </TextLink>
            </>
          ) : null}
        </NextStep>
      );
    case "replan":
      return <NextStep icon={RefreshCw}>{t("changePlan.nextReplan")}</NextStep>;
  }
}

function Approvals({ requirements }: { requirements: ChangePlan["status"]["requiredApprovals"] }) {
  const { t, formatNumber } = useI18n();
  return (
    <Section icon={KeyRound} title={t("changePlan.approvalsTitle")} description={t("changePlan.approvalsDescription")}>
      {requirements.length === 0 ? (
        <SectionNote>{t("changePlan.approvalsNone")}</SectionNote>
      ) : (
        <ul className="flex flex-wrap gap-3">
          {requirements.map((requirement) => {
            const key = APPROVAL[requirement.kind];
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

function OwnershipChallenge({
  challenge,
}: {
  challenge: NonNullable<ChangePlan["status"]["ownershipChallenge"]>;
}) {
  const { t } = useI18n();
  return (
    <Section icon={ShieldCheck} title={t("changePlan.ownershipTitle")} description={t("changePlan.ownershipDescription")}>
      <Facts
        className="lg:grid-cols-1"
        items={[
          [t("changePlan.txtName"), <Code key="name" className="[overflow-wrap:anywhere] select-all">{challenge.txtName}</Code>],
          [t("changePlan.txtValue"), <Code key="value" className="[overflow-wrap:anywhere] select-all">{challenge.txtValue}</Code>],
          [t("changePlan.txtExpires"), <Time key="expires" value={challenge.expiresAt} mode="both" />],
        ]}
      />
    </Section>
  );
}

/** The plan's conditions; messages are text the control plane reported and render only as text. */
function Conditions({ conditions }: { conditions: ChangePlan["status"]["conditions"] }) {
  const { t } = useI18n();
  return <ConditionsSection conditions={conditions} title={t("changePlan.conditionsTitle")} />;
}
