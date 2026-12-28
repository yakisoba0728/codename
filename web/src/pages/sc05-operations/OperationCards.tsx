// The cards of the SC-05 operation screen. Each takes data already loaded by
// OperationPage; everything the API or an app controls (names, evidence text,
// hosts, log lines) is shown through <UntrustedText>.
import { Ban, CircleCheck, CircleDashed, CircleMinus, CircleX, Globe, Loader, Network, Siren, Undo2, type LucideIcon } from "lucide-react";
import { ApiError } from "@/api/errors";
import type { LogRecord, Operation, Release, Route, Target } from "@/api/types";
import { ConditionsTable } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NamedRef, PlacementRef } from "@/components/NamedRef";
import { NextStep } from "@/components/NextStep";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { Command } from "@/components/Command";
import { cli, heldCommands, isUuid, rollbackTarget, type HeldResolution } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { rollbackAdvice, summarizeTraffic, type Step, type StepState, type Timeline } from "./operations";

// ---------------------------------------------------------------------------
// Steps

const STEP_ICON: Readonly<Record<StepState, LucideIcon>> = {
  done: CircleCheck,
  current: Loader,
  pending: CircleDashed,
  skipped: CircleMinus,
  stopped: CircleX,
};
const STEP_CLASS: Readonly<Record<StepState, string>> = {
  done: "text-success",
  current: "text-info",
  pending: "text-muted-foreground",
  skipped: "text-muted-foreground",
  stopped: "text-destructive",
};
const STEP_LABEL: Readonly<Record<StepState, MessageKey>> = {
  done: "operation.stepDone",
  current: "operation.stepCurrent",
  pending: "operation.stepPending",
  skipped: "operation.stepSkipped",
  stopped: "operation.stepStopped",
};

export function StepList({ timeline, op }: { timeline: Timeline; op: Operation }) {
  const { t } = useI18n();
  return (
    <ol className="flex flex-col" aria-label={t("operation.stepsTitle")}>
      {timeline.steps.map((step) => (
        <StepRow key={step.phase} step={step} />
      ))}
      {timeline.aside ? (
        <li className="flex items-start gap-3 border-t pt-3 mt-1">
          <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center">
            <Siren className="size-4 text-muted-foreground" />
          </span>
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="flex flex-wrap items-center gap-2">
              <span className="text-sm text-muted-foreground">{t("operation.asideLabel")}</span>
              <PhaseBadge phase={timeline.aside} />
              {op.status.attempt ? (
                <span className="text-xs text-muted-foreground">
                  {t("operation.attempt", { count: op.status.attempt })}
                </span>
              ) : null}
            </span>
            <span className="text-sm text-muted-foreground">{t(asideHint(timeline.aside))}</span>
          </div>
        </li>
      ) : null}
    </ol>
  );
}

function asideHint(phase: string): MessageKey {
  switch (phase) {
    case "RetryWait":
      return "operation.hintRetryWait";
    case "Cancelling":
      return "operation.hintCancelling";
    case "Held":
      return "operation.hintHeld";
    case "PartiallyApplied":
      return "operation.hintPartiallyApplied";
    case "Failed":
      return "operation.hintFailed";
    case "Cancelled":
      return "operation.hintCancelled";
    default:
      return "operation.hintOther";
  }
}

function StepRow({ step }: { step: Step }) {
  const { t } = useI18n();
  const Icon = STEP_ICON[step.state];
  return (
    <li
      className="flex items-center gap-3 py-2 not-last:border-b"
      aria-current={step.state === "current" ? "step" : undefined}
      data-state={step.state}
    >
      <span className="flex size-5 shrink-0 items-center justify-center">
        <Icon className={cn("size-4", STEP_CLASS[step.state], step.state === "current" && "animate-spin")} />
      </span>
      <code className={cn("w-24 shrink-0 font-mono text-sm", step.state === "pending" && "text-muted-foreground")}>
        {step.phase}
      </code>
      <span className={cn("min-w-0 flex-1 text-sm", STEP_CLASS[step.state])}>{t(STEP_LABEL[step.state])}</span>
      <span className="text-xs text-muted-foreground">
        <Time value={step.at} mode="relative" />
      </span>
    </li>
  );
}

// ---------------------------------------------------------------------------
// Targets, traffic and the confirmed URL

export function TargetsBody({
  release,
  org,
  targets,
}: {
  release: Release | undefined;
  org: string;
  /** listTarget by UID, to name each endpoint's target (a server target is named after its server); empty when it could not be read. */
  targets: ReadonlyMap<string, Target>;
}) {
  const { t, formatNumber } = useI18n();
  if (release === undefined) {
    return (
      <EmptyState compact icon={Network}>
        {t("operation.targetsNoRelease")}
      </EmptyState>
    );
  }
  const endpoints = release.status.targets ?? [];
  const traffic = summarizeTraffic(release);
  if (endpoints.length === 0) {
    return (
      <EmptyState compact icon={Network}>
        {t("operation.targetsNone")}
      </EmptyState>
    );
  }
  return (
    <>
      <Facts
        className="lg:grid-cols-3"
        label={t("operation.trafficTitle")}
        items={[
          [t("operation.trafficReady"), `${formatNumber(traffic.ready)} / ${formatNumber(traffic.total)}`],
          [t("operation.trafficNew"), formatNumber(traffic.servingNew)],
          [t("operation.trafficOther"), formatNumber(traffic.servingOther)],
        ]}
      />
      {traffic.servingNew + traffic.servingOther === 0 ? (
        <p className="text-sm text-warning">{t("operation.trafficNone")}</p>
      ) : null}
      <DataTable
        caption={t("operation.targetsTitle")}
        framed
        minWidth="min-w-[44rem]"
        columns={[
          { label: t("operation.colTarget") },
          { label: t("operation.colPhase") },
          { label: t("operation.colRevision") },
          { label: t("operation.colReady") },
          { label: t("operation.colServing") },
          { label: t("operation.colObserved") },
        ]}
      >
        {endpoints.map((target) => {
          const known = targets.get(target.targetRef);
          const to = known?.spec.serverRef
            ? ({ name: "server", params: { org, server: known.spec.serverRef } } as const)
            : known?.spec.clusterRef
              ? ({ name: "cluster", params: { org, cluster: known.spec.clusterRef } } as const)
              : undefined;
          return (
            <TableRow key={target.targetRef}>
              <TableCell className="whitespace-normal">
                <NamedRef uid={target.targetRef} name={known?.metadata.name} source="target" to={to} />
              </TableCell>
              <TableCell>{target.phase ? <PhaseBadge phase={target.phase} /> : <Dash />}</TableCell>
              <TableCell>
                <span className="flex flex-wrap items-center gap-2">
                  <Ident value={target.revisionRef} />
                  {target.revisionRef ? (
                    <ToneBadge tone={target.revisionRef === release.spec.revisionRef ? "ok" : "neutral"}>
                      {target.revisionRef === release.spec.revisionRef ? t("operation.revNew") : t("operation.revOther")}
                    </ToneBadge>
                  ) : null}
                </span>
              </TableCell>
              <TableCell>
                <YesNo value={target.ready} />
              </TableCell>
              <TableCell>
                <YesNo value={target.serving} />
              </TableCell>
              <TableCell className="text-muted-foreground">
                <Time value={target.observedAt} mode="relative" />
              </TableCell>
            </TableRow>
          );
        })}
      </DataTable>
    </>
  );
}

/**
 * The public URL, with the three pieces of evidence kept apart (05 §2.6): the
 * operation's result, the runtime's readiness and the external probe. A host
 * is shown as text, never as a link.
 */
export function UrlBody({ op, release, routes }: { op: Operation; release: Release | undefined; routes: readonly Route[] }) {
  const { t, formatNumber } = useI18n();
  const traffic = release ? summarizeTraffic(release) : undefined;
  return (
    <>
      <Facts
        className="lg:grid-cols-3"
        label={t("operation.evidenceTitle")}
        items={[
          [t("operation.evOperation"), <PhaseBadge key="operation" phase={op.status.phase} />],
          [
            t("operation.evRuntime"),
            traffic ? `${formatNumber(traffic.ready)} / ${formatNumber(traffic.total)}` : t("operation.evNone"),
          ],
          [t("operation.evPublic"), <PublicEvidence key="public" routes={routes} />],
        ]}
      />
      {routes.length === 0 ? (
        <EmptyState compact icon={Globe}>
          {t("operation.urlNone")}
        </EmptyState>
      ) : (
        <DataTable
          caption={t("operation.urlTitle")}
          framed
          minWidth="min-w-[36rem]"
          columns={[
            { label: t("operation.colHost") },
            { label: t("operation.colPhase") },
            { label: t("operation.colExposure") },
            { label: t("operation.colProbe") },
          ]}
        >
          {routes.map((route) => (
            <TableRow key={route.metadata.uid}>
              <TableCell>
                <UntrustedText text={route.spec.host} source="route" mono className="text-[0.8125rem]" />
              </TableCell>
              <TableCell>
                <span className="flex flex-col items-start gap-1">
                  <PhaseBadge phase={route.status.phase} />
                  <span className="text-xs text-muted-foreground">
                    {isConfirmed(route) ? t("operation.urlConfirmed") : t("operation.urlUnconfirmed")}
                  </span>
                </span>
              </TableCell>
              <TableCell>
                <Code>{route.spec.exposure.mode}</Code>
              </TableCell>
              <TableCell className="text-muted-foreground">
                <Time value={route.status.lastProbeAt} mode="relative" />
              </TableCell>
            </TableRow>
          ))}
        </DataTable>
      )}
    </>
  );
}

/** A route counts as confirmed when it is Ready and an external probe saw it. */
export function isConfirmed(route: Route): boolean {
  return route.status.phase === "Ready" && route.status.lastProbeAt !== undefined;
}

function PublicEvidence({ routes }: { routes: readonly Route[] }) {
  const { t, formatNumber } = useI18n();
  if (routes.length === 0) return <span className="text-muted-foreground">{t("operation.evNone")}</span>;
  const confirmed = routes.filter(isConfirmed).length;
  return (
    <ToneBadge tone={confirmed === routes.length ? "ok" : "warn"}>
      {t("operation.evConfirmed", { confirmed: formatNumber(confirmed), total: formatNumber(routes.length) })}
    </ToneBadge>
  );
}

// ---------------------------------------------------------------------------
// Failure evidence

const REASON_LABEL: Readonly<Record<NonNullable<Operation["status"]["reason"]>, MessageKey>> = {
  "result-unknown": "operation.reasonResultUnknown",
  "principal-revoked": "operation.reasonPrincipalRevoked",
  "ai-disabled": "operation.reasonAiDisabled",
  "policy-changed": "operation.reasonPolicyChanged",
  "cp-history-regressed": "operation.reasonCpHistoryRegressed",
  "risk-escalated": "operation.reasonRiskEscalated",
};

export function hasEvidence(op: Operation): boolean {
  const s = op.status;
  return Boolean(s.problem || s.failureClass || s.reason || s.conditions.length > 0);
}

export function EvidenceBody({ op }: { op: Operation }) {
  const { t } = useI18n();
  const { problem, failureClass, reason, conditions } = op.status;
  return (
    <>
      {problem ? <ProblemCard error={new ApiError("problem", problem.status, problem.title, problem)} /> : null}
      <Facts
        className="lg:grid-cols-3"
        items={[
          [t("operation.failureClass"), failureClass ? <Code key="class">{failureClass}</Code> : undefined],
          [
            t("operation.holdReason"),
            reason ? (
              <span key="reason" className="flex flex-col gap-0.5">
                <Code>{reason}</Code>
                <span className="text-xs font-normal text-muted-foreground">{t(REASON_LABEL[reason])}</span>
              </span>
            ) : undefined,
          ],
        ]}
      />
      {conditions.length > 0 ? <ConditionsTable conditions={conditions} caption={t("operation.conditionsTitle")} framed /> : null}
    </>
  );
}

// ---------------------------------------------------------------------------
// Rollback path (read-only: the command is shown, never run)

const HELD_LABELS: Record<HeldResolution, [MessageKey, MessageKey]> = {
  retry: ["operation.heldRetry", "operation.heldRetryHint"],
  skip: ["operation.heldSkip", "operation.heldSkipHint"],
  rollback: ["operation.heldRollback", "operation.heldRollbackHint"],
};

export function HeldRecovery({ op }: { op: Operation }) {
  const { t } = useI18n();
  if (op.status.phase !== "Held") return null;
  if (op.status.reason === "cp-history-regressed") {
    return <NextStep icon={Ban}>{t("operation.heldHost")}</NextStep>;
  }
  const choices = heldCommands(op);
  if (!choices.length) return <NextStep icon={Ban}>{t("operation.heldUnavailable")}</NextStep>;
  const advice = op.status.reason === "result-unknown" ? "operation.heldUnknown"
    : op.status.reason === "risk-escalated" ? "operation.heldRisk"
    : op.status.reason === "policy-changed" ? "operation.heldPolicy"
    : "operation.heldAccess";
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <NextStep icon={Ban}>{t(advice)}</NextStep>
      <SectionNote>{t("operation.rollbackHeld")}</SectionNote>
      <div className="divide-y rounded-lg border">
        {choices.map(({ resolution, command }) => {
          const [label, hint] = HELD_LABELS[resolution];
          return (
            <details key={resolution} className="min-w-0 px-4 text-sm">
              <summary className="cursor-pointer py-3 font-medium">{t(label)}</summary>
              <div className="flex min-w-0 flex-col items-start gap-2 pb-4">
                <SectionNote>{t(hint)}</SectionNote>
                <Command>{command}</Command>
              </div>
            </details>
          );
        })}
      </div>
    </div>
  );
}

export function RollbackBody({ op, release }: { op: Operation; release: Release | undefined }) {
  const { t } = useI18n();
  const advice = rollbackAdvice(op);
  const placements = release?.status.placements ?? [];
  const { org, project, environment } = op.metadata;
  const subject = op.spec.subjectRef;
  const app = subject.kind === "Application" ? subject.uid : undefined;
  return (
    <>
      {advice === "wait" ? (
        <NextStep command={cli.operationWait(op.metadata.uid)}>{t("operation.rollbackWait")}</NextStep>
      ) : advice === "held" ? (
        <HeldRecovery op={op} />
      ) : advice === "review" ? (
        <NextStep icon={Undo2}>
          {op.status.phase === "PartiallyApplied" ? t("operation.rollbackPartial") : t("operation.rollbackReview")}
        </NextStep>
      ) : (
        <SectionNote>{t("operation.rollbackNone")}</SectionNote>
      )}
      {placements.length > 0 ? (
        <DataTable
          caption={t("operation.placementsTitle")}
          framed
          minWidth="min-w-[32rem]"
          columns={[
            { label: t("operation.colPlacement") },
            { label: t("operation.colActive") },
            { label: t("operation.colLastHealthy") },
            { label: t("release.colRollback") },
          ]}
        >
          {placements.map((placement) => {
            const target = rollbackTarget(placement);
            return (
              <TableRow key={placement.placementRef}>
                <TableCell><PlacementRef uid={placement.placementRef} /></TableCell>
                <TableCell><Ident value={placement.activeRevision} /></TableCell>
                <TableCell><Ident value={placement.lastHealthyRevision} /></TableCell>
                <TableCell>
                  <Ident value={target?.revision} />
                  {advice === "review" && target && isUuid(app) && isUuid(org) && isUuid(project) && isUuid(environment) ? (
                    <Command>{cli.releaseRollback(app, { org, project, environment }, target)}</Command>
                  ) : null}
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      ) : null}
    </>
  );
}

// ---------------------------------------------------------------------------
// The operation's own log lines

export function OperationLog({ lines, dropped }: { lines: readonly LogRecord[]; dropped: number }) {
  const { t, formatNumber } = useI18n();
  if (lines.length === 0) return <SectionNote>{t("operation.logsEmpty")}</SectionNote>;
  return (
    <>
      {dropped > 0 ? (
        <SectionNote className="text-xs">
          {t("operation.logsDropped", { count: formatNumber(lines.length), dropped: formatNumber(dropped) })}
        </SectionNote>
      ) : null}
      <div
        tabIndex={0}
        role="region"
        aria-label={t("operation.logsTitle")}
        className="max-h-80 overflow-auto rounded-lg border bg-muted/30 p-3 font-mono text-xs leading-relaxed focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
      >
        <ol className="flex flex-col gap-0.5">
          {lines.map((line) => (
            <li key={line.cursor} className="flex gap-3">
              <time dateTime={line.at} title={line.at} className="shrink-0 text-muted-foreground tabular-nums">
                {line.at.slice(11, 19)}
              </time>
              {line.stream ? (
                <span className="w-14 shrink-0 text-muted-foreground">{line.stream}</span>
              ) : null}
              <UntrustedText block={line.entry} mono className="min-w-0" />
            </li>
          ))}
        </ol>
      </div>
    </>
  );
}

