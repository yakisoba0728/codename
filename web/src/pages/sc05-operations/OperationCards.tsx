// The cards of the SC-05 operation screen. Each takes data already loaded by
// OperationPage; everything the API or an app controls (names, evidence text,
// hosts, log lines) is shown through <UntrustedText>.
import {
  Ban,
  CircleCheck,
  CircleDashed,
  CircleMinus,
  CircleX,
  Globe,
  Loader,
  Network,
  Siren,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import { useId, type ReactNode } from "react";
import { ApiError } from "@/api/errors";
import type { Schemas } from "@/api/types";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PhaseBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import {
  rollbackAdvice,
  summarizeTraffic,
  untrusted,
  type Operation,
  type Release,
  type Step,
  type StepState,
  type Timeline,
} from "./operations";

type Route = Schemas["Route"];
type LogRecord = Schemas["LogRecord"];

/** A section card with a linked heading, so the page has a sensible outline. */
export function Section({
  icon: Icon,
  title,
  description,
  badge,
  children,
}: {
  icon: LucideIcon;
  title: string;
  description?: string;
  badge?: ReactNode;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className="gap-5">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Icon className="size-4 text-muted-foreground" />
            <h2 id={id}>{title}</h2>
          </CardTitle>
          {description ? <CardDescription>{description}</CardDescription> : null}
          {badge ? <CardAction>{badge}</CardAction> : null}
        </CardHeader>
        <CardContent className="flex flex-col gap-4">{children}</CardContent>
      </Card>
    </section>
  );
}

/** A yes/no value with an icon, so the answer does not rely on color. */
export function YesNo({ value }: { value: boolean | undefined }) {
  const { t } = useI18n();
  if (value === undefined) return <span className="text-muted-foreground">—</span>;
  const Icon = value ? CircleCheck : CircleMinus;
  return (
    <span className={cn("inline-flex items-center gap-1.5", value ? "text-success" : "text-warning")}>
      <Icon className="size-4" />
      {value ? t("app.yes") : t("app.no")}
    </span>
  );
}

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
      <span className="text-xs text-muted-foreground tabular-nums">
        <Time value={step.at} />
      </span>
    </li>
  );
}

// ---------------------------------------------------------------------------
// Targets, traffic and the confirmed URL

export function TargetsBody({ release }: { release: Release | undefined }) {
  const { t, formatNumber } = useI18n();
  if (release === undefined) return <EmptyState icon={Network}>{t("operation.targetsNoRelease")}</EmptyState>;
  const targets = release.status.targets ?? [];
  const traffic = summarizeTraffic(release);
  if (targets.length === 0) {
    return (
      <EmptyState icon={Network}>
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
      <div className="overflow-hidden rounded-lg border">
        <Table>
          <TableCaption className="sr-only">{t("operation.targetsTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className="pl-4 text-muted-foreground">
                {t("operation.colTarget")}
              </TableHead>
              <TableHead scope="col" className="text-muted-foreground">
                {t("operation.colRevision")}
              </TableHead>
              <TableHead scope="col" className="text-muted-foreground">
                {t("operation.colPhase")}
              </TableHead>
              <TableHead scope="col" className="text-muted-foreground">
                {t("operation.colReady")}
              </TableHead>
              <TableHead scope="col" className="text-muted-foreground">
                {t("operation.colServing")}
              </TableHead>
              <TableHead scope="col" className="pr-4 text-muted-foreground">
                {t("operation.colObserved")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {targets.map((target) => (
              <TableRow key={target.targetRef}>
                <TableCell className="py-3 pl-4">
                  <Ident value={target.targetRef} />
                </TableCell>
                <TableCell>
                  <span className="flex flex-wrap items-center gap-2">
                    <Ident value={target.revisionRef} />
                    {target.revisionRef ? (
                      <Badge variant="outline" className="text-muted-foreground">
                        {target.revisionRef === release.spec.revisionRef ? t("operation.revNew") : t("operation.revOther")}
                      </Badge>
                    ) : null}
                  </span>
                </TableCell>
                <TableCell>{target.phase ? <PhaseBadge phase={target.phase} /> : "—"}</TableCell>
                <TableCell>
                  <YesNo value={target.ready} />
                </TableCell>
                <TableCell>
                  <YesNo value={target.serving} />
                </TableCell>
                <TableCell className="pr-4 text-muted-foreground tabular-nums">
                  <Time value={target.observedAt} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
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
          [t("operation.evOperation"), <PhaseBadge phase={op.status.phase} />],
          [
            t("operation.evRuntime"),
            traffic ? `${formatNumber(traffic.ready)} / ${formatNumber(traffic.total)}` : t("operation.evNone"),
          ],
          [t("operation.evPublic"), <PublicEvidence routes={routes} />],
        ]}
      />
      {routes.length === 0 ? (
        <EmptyState icon={Globe}>{t("operation.urlNone")}</EmptyState>
      ) : (
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableCaption className="sr-only">{t("operation.urlTitle")}</TableCaption>
            <TableHeader className="bg-muted/40">
              <TableRow className="hover:bg-transparent">
                <TableHead scope="col" className="pl-4 text-muted-foreground">
                  {t("operation.colHost")}
                </TableHead>
                <TableHead scope="col" className="text-muted-foreground">
                  {t("operation.colPhase")}
                </TableHead>
                <TableHead scope="col" className="text-muted-foreground">
                  {t("operation.colExposure")}
                </TableHead>
                <TableHead scope="col" className="pr-4 text-muted-foreground">
                  {t("operation.colProbe")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {routes.map((route) => (
                <TableRow key={route.metadata.uid}>
                  <TableCell className="py-3 pl-4">
                    <UntrustedText block={untrusted("route", route.spec.host)} />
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
                    <code className="font-mono text-xs">{route.spec.exposure.mode}</code>
                  </TableCell>
                  <TableCell className="pr-4 text-muted-foreground tabular-nums">
                    <Time value={route.status.lastProbeAt} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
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
    <span className={confirmed === routes.length ? "text-success" : "text-warning"}>
      {t("operation.evConfirmed", { confirmed: formatNumber(confirmed), total: formatNumber(routes.length) })}
    </span>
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
          [t("operation.failureClass"), failureClass ? <code className="font-mono">{failureClass}</code> : undefined],
          [
            t("operation.holdReason"),
            reason ? (
              <span className="flex flex-col gap-0.5">
                <code className="font-mono">{reason}</code>
                <span className="text-xs font-normal text-muted-foreground">{t(REASON_LABEL[reason])}</span>
              </span>
            ) : undefined,
          ],
        ]}
      />
      {conditions.length > 0 ? (
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableCaption className="sr-only">{t("operation.conditionsTitle")}</TableCaption>
            <TableHeader className="bg-muted/40">
              <TableRow className="hover:bg-transparent">
                <TableHead scope="col" className="pl-4 text-muted-foreground">
                  {t("operation.colCondition")}
                </TableHead>
                <TableHead scope="col" className="text-muted-foreground">
                  {t("operation.colStatus")}
                </TableHead>
                <TableHead scope="col" className="text-muted-foreground">
                  {t("operation.colMessage")}
                </TableHead>
                <TableHead scope="col" className="pr-4 text-muted-foreground">
                  {t("operation.colSince")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {conditions.map((condition) => (
                <TableRow key={condition.type}>
                  <TableCell className="py-3 pl-4">
                    <code className="font-mono text-xs">{condition.type}</code>
                  </TableCell>
                  <TableCell>
                    <span className="flex flex-col gap-0.5 text-xs">
                      <code className="font-mono">{condition.status}</code>
                      <code className="font-mono text-muted-foreground">{condition.reason}</code>
                    </span>
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {condition.message ? <UntrustedText block={untrusted("condition", condition.message)} /> : "—"}
                  </TableCell>
                  <TableCell className="pr-4 text-muted-foreground tabular-nums">
                    <Time value={condition.lastTransitionTime} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      ) : null}
    </>
  );
}

// ---------------------------------------------------------------------------
// Rollback path (read-only: the command is shown, never run)

export function RollbackBody({ op, release }: { op: Operation; release: Release | undefined }) {
  const { t } = useI18n();
  const advice = rollbackAdvice(op);
  const placements = release?.status.placements ?? [];
  return (
    <>
      {advice === "wait" ? (
        <NextStep command="codename operation wait">{t("operation.rollbackWait")}</NextStep>
      ) : advice === "held" ? (
        <>
          <NextStep icon={Ban}>{t("operation.rollbackHeld")}</NextStep>
          <NextStep icon={Undo2} command="codename release rollback --dry-run">
            {t("operation.rollbackReview")}
          </NextStep>
        </>
      ) : advice === "review" ? (
        <NextStep icon={Undo2} command="codename release rollback --dry-run">
          {op.status.phase === "PartiallyApplied" ? t("operation.rollbackPartial") : t("operation.rollbackReview")}
        </NextStep>
      ) : (
        <p className="text-sm text-muted-foreground">{t("operation.rollbackNone")}</p>
      )}
      {placements.length > 0 ? (
        <div className="overflow-hidden rounded-lg border">
          <Table>
            <TableCaption className="sr-only">{t("operation.placementsTitle")}</TableCaption>
            <TableHeader className="bg-muted/40">
              <TableRow className="hover:bg-transparent">
                <TableHead scope="col" className="pl-4 text-muted-foreground">
                  {t("operation.colPlacement")}
                </TableHead>
                <TableHead scope="col" className="text-muted-foreground">
                  {t("operation.colActive")}
                </TableHead>
                <TableHead scope="col" className="pr-4 text-muted-foreground">
                  {t("operation.colLastHealthy")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {placements.map((placement) => (
                <TableRow key={placement.placementRef}>
                  <TableCell className="py-3 pl-4">
                    <Ident value={placement.placementRef} />
                  </TableCell>
                  <TableCell>
                    <Ident value={placement.activeRevision} />
                  </TableCell>
                  <TableCell className="pr-4">
                    <Ident value={placement.lastHealthyRevision} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      ) : null}
    </>
  );
}


// ---------------------------------------------------------------------------
// The operation's own log lines

export function OperationLog({ lines, dropped }: { lines: readonly LogRecord[]; dropped: number }) {
  const { t, formatNumber } = useI18n();
  if (lines.length === 0) return <p className="text-sm text-muted-foreground">{t("operation.logsEmpty")}</p>;
  return (
    <>
      {dropped > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t("operation.logsDropped", { count: formatNumber(lines.length), dropped: formatNumber(dropped) })}
        </p>
      ) : null}
      <div
        tabIndex={0}
        role="region"
        aria-label={t("operation.logsTitle")}
        className="max-h-80 overflow-auto rounded-lg border bg-muted/30 p-3 text-xs leading-relaxed focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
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
              <UntrustedText block={line.entry} />
            </li>
          ))}
        </ol>
      </div>
    </>
  );
}

