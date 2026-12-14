// SC-08 change review (docs/design/05-ux.md §9, §5.7, §8.1): one ChangePlan with
// its target, the before/after difference per field path, impact and risk,
// required approvals, expiry and digest. Read-only in v0.2: approval and apply
// belong to the CLI (and to the v0.3 approval inbox), so the page shows the
// command instead of a button.
import {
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
import { useId, type ReactNode } from "react";
import type { Condition } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useApi } from "@/hooks/useApi";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import { expiryOf, nextAction, roughDuration, type ChangePlan } from "./changePlan";
import { DiffView } from "./DiffView";

type Impact = ChangePlan["status"]["impact"];
type Risk = ChangePlan["status"]["risk"];

const IMPACT: Readonly<Record<Impact, { label: MessageKey; hint: MessageKey; className: string }>> = {
  instant: {
    label: "changePlan.impact.instant",
    hint: "changePlan.impact.instantHint",
    className: "border-success/30 bg-success/10 text-success",
  },
  rolling: {
    label: "changePlan.impact.rolling",
    hint: "changePlan.impact.rollingHint",
    className: "border-info/30 bg-info/10 text-info",
  },
  rebuild: {
    label: "changePlan.impact.rebuild",
    hint: "changePlan.impact.rebuildHint",
    className: "border-info/30 bg-info/10 text-info",
  },
  disruptive: {
    label: "changePlan.impact.disruptive",
    hint: "changePlan.impact.disruptiveHint",
    className: "border-warning/30 bg-warning/10 text-warning",
  },
  data: {
    label: "changePlan.impact.data",
    hint: "changePlan.impact.dataHint",
    className: "border-destructive/30 bg-destructive/10 text-destructive",
  },
};

const RISK: Readonly<Record<Risk, { label: MessageKey; hint: MessageKey; icon: LucideIcon; className: string }>> = {
  read: {
    label: "changePlan.risk.read",
    hint: "changePlan.risk.readHint",
    icon: ShieldCheck,
    className: "border-success/30 bg-success/10 text-success",
  },
  safe: {
    label: "changePlan.risk.safe",
    hint: "changePlan.risk.safeHint",
    icon: ShieldCheck,
    className: "border-success/30 bg-success/10 text-success",
  },
  change: {
    label: "changePlan.risk.change",
    hint: "changePlan.risk.changeHint",
    icon: TriangleAlert,
    className: "border-info/30 bg-info/10 text-info",
  },
  sensitive: {
    label: "changePlan.risk.sensitive",
    hint: "changePlan.risk.sensitiveHint",
    icon: ShieldAlert,
    className: "border-warning/30 bg-warning/10 text-warning",
  },
  destructive: {
    label: "changePlan.risk.destructive",
    hint: "changePlan.risk.destructiveHint",
    icon: OctagonAlert,
    className: "border-destructive/30 bg-destructive/10 text-destructive",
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
    (signal) => client.get("/api/v1/change-plans/{planId}", { path: { planId: params.plan }, signal }),
    [client, params.plan],
  );

  return (
    <>
      <PageHeader
        title={t("screen.changePlan")}
        screen="SC-08"
        icon={GitCompare}
        description={t("changePlan.description")}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={plan.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <AsyncContent state={plan}>{(data) => <PlanView plan={data} />}</AsyncContent>
    </>
  );
}

function PlanView({ plan }: { plan: ChangePlan }) {
  const { status } = plan;
  return (
    <>
      <Summary plan={plan} />
      <NextSteps plan={plan} />
      <DiffView diff={status.diff} />
      <Approvals requirements={status.requiredApprovals} />
      {status.ownershipChallenge ? <OwnershipChallenge challenge={status.ownershipChallenge} /> : null}
      {status.conditions.length > 0 ? <Conditions conditions={status.conditions} /> : null}
    </>
  );
}

function Summary({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const id = useId();
  const { status, metadata } = plan;
  const expiry = expiryOf(status.phase, status.expiresAt, Date.now());

  return (
    <section aria-labelledby={id}>
      <Card className="gap-5">
        <CardHeader>
          <CardTitle className="flex flex-wrap items-center gap-2">
            <h2 id={id}>{t("changePlan.summaryTitle")}</h2>
            <PhaseBadge phase={status.phase} />
            {status.irreversible ? (
              <Badge variant="outline" className="border-destructive/40 bg-destructive/10 text-destructive">
                <Undo2 />
                {t("changePlan.irreversible")}
              </Badge>
            ) : null}
          </CardTitle>
          <CardDescription>
            <span className="font-mono">{metadata.name}</span>
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-6">
          <div className="grid gap-4 md:grid-cols-2">
            <ImpactCard impact={status.impact} />
            <RiskCard risk={status.risk} irreversible={status.irreversible} />
          </div>
          <Facts
            items={[
              [t("changePlan.subject"), <Subject plan={plan} />],
              [t("changePlan.subjectName"), status.subjectName ? <Ident value={status.subjectName} /> : undefined],
              [t("changePlan.scope"), <Scope plan={plan} />],
              [
                t("changePlan.expires"),
                <span className="flex flex-col gap-0.5">
                  <Time value={status.expiresAt} />
                  {expiry.state === "moot" ? null : (
                    <span
                      className={cn(
                        "inline-flex items-center gap-1.5 text-xs",
                        expiry.state === "expired" ? "text-destructive" : "text-muted-foreground",
                      )}
                    >
                      <Clock className="size-3.5" />
                      {expiryText(t, expiry.state, expiry.seconds)}
                    </span>
                  )}
                </span>,
              ],
              [t("changePlan.operation"), status.operationRef ? <OperationLink uid={status.operationRef} /> : undefined],
              [t("changePlan.baseGeneration"), <span className="tabular-nums">{status.baseGeneration}</span>],
              [t("changePlan.created"), <Time value={metadata.createdAt} />],
              [t("changePlan.updated"), <Time value={metadata.updatedAt} />],
              [t("changePlan.id"), <code className="font-mono text-[0.8125rem] [overflow-wrap:anywhere]">{metadata.uid}</code>],
            ]}
          />
          <Facts
            className="sm:grid-cols-1 lg:grid-cols-1"
            items={[
              [
                t("changePlan.digest"),
                <code className="font-mono text-[0.8125rem] [overflow-wrap:anywhere] select-all">{status.digest}</code>,
              ],
            ]}
          />
        </CardContent>
      </Card>
    </section>
  );
}

function expiryText(t: Translate, state: "expired" | "active", seconds: number): string {
  const { unit, count } = roughDuration(seconds);
  const duration = t(`changePlan.duration.${unit}`, { count });
  return state === "expired" ? t("changePlan.expiredAgo", { duration }) : t("changePlan.expiresIn", { duration });
}

function LevelCard({
  icon: Icon,
  title,
  value,
  className,
  hint,
  children,
}: {
  icon: LucideIcon;
  title: string;
  value: string;
  className: string;
  hint: string;
  children?: ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-2 rounded-lg border bg-card/40 p-4">
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <Icon className="size-4" />
        {title}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="outline" className={cn("px-2.5 py-1 text-sm font-semibold", className)}>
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
    <LevelCard icon={Gauge} title={t("changePlan.impactTitle")} value={t(entry.label)} className={entry.className} hint={t(entry.hint)}>
      <code className="font-mono text-xs text-muted-foreground">{impact}</code>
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
      className={entry.className}
      hint={irreversible ? t("changePlan.irreversibleHint") : t("changePlan.riskNote")}
    >
      <code className="font-mono text-xs text-muted-foreground">{risk}</code>
      <span className="text-xs text-muted-foreground">
        {irreversible ? t("changePlan.irreversible") : t("changePlan.reversible")}
      </span>
    </LevelCard>
  );
}

/** The plan's target; links to its screen when the plan carries the IDs that screen needs. */
function Subject({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const { kind, uid } = plan.spec.subjectRef;
  const { org, project, environment } = plan.metadata;
  let link: ReactNode = null;
  if (kind === "Application" && org && project && environment) {
    link = (
      <Link to={{ name: "app", params: { org, project, env: environment, app: uid } }} className="underline-offset-4 hover:underline">
        {t("changePlan.openApp")}
      </Link>
    );
  } else if (kind === "Server" && org) {
    link = (
      <Link to={{ name: "server", params: { org, server: uid } }} className="underline-offset-4 hover:underline">
        {t("changePlan.openServer")}
      </Link>
    );
  } else if (kind === "Cluster" && org) {
    link = (
      <Link to={{ name: "cluster", params: { org, cluster: uid } }} className="underline-offset-4 hover:underline">
        {t("changePlan.openCluster")}
      </Link>
    );
  } else if (kind === "Operation") {
    link = <OperationLink uid={uid} />;
  }
  return (
    <span className="flex flex-col gap-0.5">
      <span className="flex flex-wrap items-center gap-2">
        <Badge variant="secondary" className="font-mono">
          {kind}
        </Badge>
        <Ident value={uid} />
      </span>
      {link}
    </span>
  );
}

function Scope({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const { org, project, environment } = plan.metadata;
  const parts: [string, string][] = [];
  if (org) parts.push([t("changePlan.scopeOrg"), org]);
  if (project) parts.push([t("changePlan.scopeProject"), project]);
  if (environment) parts.push([t("changePlan.scopeEnv"), environment]);
  if (parts.length === 0) return <span className="text-muted-foreground">—</span>;
  return (
    <span className="flex flex-col gap-0.5">
      {parts.map(([label, value]) => (
        <span key={label} className="flex items-baseline gap-2">
          <span className="w-16 shrink-0 text-xs text-muted-foreground">{label}</span>
          <Ident value={value} />
        </span>
      ))}
    </span>
  );
}

function OperationLink({ uid }: { uid: string }) {
  const { t } = useI18n();
  return (
    <span className="flex flex-col gap-0.5">
      <Ident value={uid} />
      <Link to={{ name: "operation", params: { operation: uid } }} className="underline-offset-4 hover:underline">
        {t("changePlan.openOperation")}
      </Link>
    </span>
  );
}

function NextSteps({ plan }: { plan: ChangePlan }) {
  const { t } = useI18n();
  const { status } = plan;
  const expiry = expiryOf(status.phase, status.expiresAt, Date.now());
  const action = nextAction(status.phase, plan.metadata.uid, expiry.state === "expired");
  // The plan command carries a full UUID; let it wrap on a narrow screen instead of overflowing the card.
  const wrap = "min-w-0 [&_code]:break-all [&_code]:overflow-visible [&_code]:whitespace-normal";
  switch (action.kind) {
    case "approve":
      return (
        <div className={cn("flex flex-col gap-3", wrap)}>
          <NextStep icon={KeyRound} command={action.approvalCommand}>
            {t("changePlan.nextApprove")}
          </NextStep>
          <NextStep command={action.applyCommand}>{t("changePlan.nextApplyAfter")}</NextStep>
        </div>
      );
    case "apply":
      return (
        <div className={wrap}>
          <NextStep command={action.command}>{t("changePlan.nextApply")}</NextStep>
        </div>
      );
    case "applied":
      return (
        <NextStep icon={ShieldCheck}>
          {t("changePlan.nextApplied")}
          {status.operationRef ? (
            <>
              {" "}
              <Link
                to={{ name: "operation", params: { operation: status.operationRef } }}
                className="underline underline-offset-4"
              >
                {t("changePlan.openOperation")}
              </Link>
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
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className="gap-4">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <KeyRound className="size-4 text-muted-foreground" />
            <h2 id={id}>{t("changePlan.approvalsTitle")}</h2>
          </CardTitle>
          <CardDescription>{t("changePlan.approvalsDescription")}</CardDescription>
        </CardHeader>
        <CardContent>
          {requirements.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t("changePlan.approvalsNone")}</p>
          ) : (
            <ul className="flex flex-wrap gap-3">
              {requirements.map((requirement) => {
                const key = APPROVAL[requirement.kind];
                return (
                  <li key={requirement.kind} className="flex items-center gap-2 rounded-lg border bg-card/40 px-3 py-2 text-sm">
                    <span className="font-medium">{key ? t(key) : requirement.kind}</span>
                    <code className="font-mono text-xs text-muted-foreground">{requirement.kind}</code>
                    <Badge variant="secondary" className="tabular-nums">
                      {t("changePlan.approvalCount", { count: formatNumber(requirement.count) })}
                    </Badge>
                  </li>
                );
              })}
            </ul>
          )}
        </CardContent>
      </Card>
    </section>
  );
}

function OwnershipChallenge({
  challenge,
}: {
  challenge: NonNullable<ChangePlan["status"]["ownershipChallenge"]>;
}) {
  const { t } = useI18n();
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className="gap-4">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldCheck className="size-4 text-muted-foreground" />
            <h2 id={id}>{t("changePlan.ownershipTitle")}</h2>
          </CardTitle>
          <CardDescription>{t("changePlan.ownershipDescription")}</CardDescription>
        </CardHeader>
        <CardContent>
          <Facts
            className="lg:grid-cols-1"
            items={[
              [t("changePlan.txtName"), <code className="font-mono text-[0.8125rem] [overflow-wrap:anywhere] select-all">{challenge.txtName}</code>],
              [t("changePlan.txtValue"), <code className="font-mono text-[0.8125rem] [overflow-wrap:anywhere] select-all">{challenge.txtValue}</code>],
              [t("changePlan.txtExpires"), <Time value={challenge.expiresAt} />],
            ]}
          />
        </CardContent>
      </Card>
    </section>
  );
}

function Conditions({ conditions }: { conditions: readonly Condition[] }) {
  const { t } = useI18n();
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className="gap-4">
        <CardHeader>
          <CardTitle>
            <h2 id={id}>{t("changePlan.conditionsTitle")}</h2>
          </CardTitle>
        </CardHeader>
        <CardContent>
          <ul className="flex flex-col gap-3">
            {conditions.map((condition) => (
              <li key={condition.type} className="flex flex-col gap-0.5 text-sm">
                <span className="flex flex-wrap items-center gap-2">
                  <code className="font-mono text-xs">{condition.type}</code>
                  <span className="text-xs text-muted-foreground">
                    {t("changePlan.conditionStatus", { status: condition.status })} · {condition.reason}
                  </span>
                </span>
                {condition.message ? <span>{condition.message}</span> : null}
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>
    </section>
  );
}
