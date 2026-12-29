// SC-05 operation detail (docs/design/05-ux.md §9, §2.6): received → steps →
// targets → current traffic, the confirmed URL, failure evidence and the
// rollback path. A running operation is followed through streamOperation; the
// release and routes it touched are read again whenever its phase changes.
import { ClipboardList, Globe, Network, Octagon, RefreshCw, Rocket, ScrollText, Undo2, Unplug, Workflow } from "lucide-react";
import { memo, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ApiError } from "@/api/errors";
import { loadTargets } from "@/api/names";
import type { Operation, ProgressRecord, Release, Target } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { NextStep } from "@/components/NextStep";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useLiveApi } from "@/hooks/useLiveApi";
import { useRecordStream, type DataRecord, type RecordStream } from "@/hooks/useRecordStream";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import type { Tone } from "@/lib/phase";
import { checkLogRecord } from "../sc06-logs/logs";
import { LogViewer } from "../sc06-logs/LogViewer";
import { useLogBuffer } from "../sc06-logs/useLogBuffer";
import { EvidenceBody, hasEvidence, HeldRecovery, RollbackBody, StepList, TargetsBody, UrlBody } from "./OperationCards";
import { OperationActions } from "./OperationActions";
import {
  applyProgress, buildTimeline, elapsedMs, filterQuery, formatDuration, isTerminal, operationWindow, parseFilters, pushBounded,
} from "./operations";

/** The newest progress records and log lines kept in memory while following. */
const MAX_PROGRESS = 200;
const MAX_LOG_LINES = 300;
const NO_TARGETS: ReadonlyMap<string, Target> = new Map();

export function OperationPage({ params, query }: PageProps<"operation">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const operationId = params.operation;
  const state = useApi(
    async (signal) => {
      const op = await client.get("/api/v1/operations/{operationId}", { path: { operationId }, signal });
      if (op.metadata.uid !== operationId) throw new ApiError("protocol", 200, "Unexpected operation ID");
      return op;
    },
    [client, operationId],
  );
  // The phase changes while the operation runs, so it is shown in the cards (which follow the stream), not here.
  const name = state.status === "ready" ? state.data.metadata.name : undefined;
  return (
    <>
      <PageHeader
        title={name ? <UntrustedText text={name} source="operation" /> : t("screen.operation")}
        screen="SC-05"
        icon={Workflow}
        description={t("operation.description")}
        back={{ to: { name: "operations", query: filterQuery(parseFilters(query)) }, label: t("screen.operations") }}
        actions={<RefreshButton onClick={state.reload} />}
      />
      <AsyncContent state={state}>
        {(operation) => <OperationView key={operation.metadata.uid} initial={operation} />}
      </AsyncContent>
    </>
  );
}

function OperationView({ initial }: { initial: Operation }) {
  const { client } = useAppContext();
  const { t, locale } = useI18n();
  const operationId = initial.metadata.uid;
  const [op, setOp] = useState(initial);
  const [progress, setProgress] = useState<ProgressRecord[]>([]);
  const { append, reset, flush, view, dropped, paused, pending, togglePause } = useLogBuffer(MAX_LOG_LINES);
  const [logsDenied, setLogsDenied] = useState(false);
  const [recovered, setRecovered] = useState(false);
  const includeLogs = initial.spec.subjectRef.kind === "Application" && !logsDenied;
  const range = useRef<ReturnType<typeof operationWindow>>({});
  const seenProgress = useRef(new Set<string>());
  const clearHistory = useCallback(() => {
    seenProgress.current.clear();
    setProgress([]);
    reset();
  }, [reset]);

  // A background failure must not quietly leave old traffic or failure
  // evidence looking current. Keep the last snapshot and offer a retry.
  const serverPhase = useRef(initial.status.phase);
  const refreshing = useRef<AbortController | null>(null);
  const [refreshError, setRefreshError] = useState<unknown>();
  const refresh = useCallback(() => {
    refreshing.current?.abort();
    const controller = new AbortController();
    refreshing.current = controller;
    client.get("/api/v1/operations/{operationId}", { path: { operationId }, signal: controller.signal }).then(
      (fresh) => {
        if (controller.signal.aborted) return;
        if (fresh.metadata.uid !== operationId || fresh.metadata.org !== initial.metadata.org) {
          setRefreshError(new ApiError("protocol", 200, "Unexpected operation scope"));
          return;
        }
        setRefreshError(undefined);
        serverPhase.current = fresh.status.phase;
        setOp((current) => {
          if (isTerminal(current.status.phase) && !isTerminal(fresh.status.phase)) return current;
          return Date.parse(fresh.metadata.updatedAt) < Date.parse(current.metadata.updatedAt) ? current : fresh;
        });
      },
      (error: unknown) => {
        if (!controller.signal.aborted) setRefreshError(error);
      },
    );
  }, [client, operationId, initial.metadata.org]);
  useEffect(() => () => refreshing.current?.abort(), []);

  const onRecord = useCallback((record: DataRecord) => {
    if (record.kind !== "progress") {
      append(record);
      return;
    }
    const seen = seenProgress.current;
    if (seen.has(record.cursor)) return;
    seen.add(record.cursor);
    if (seen.size > MAX_PROGRESS) {
      const first = seen.values().next();
      if (!first.done) seen.delete(first.value);
    }
    setProgress((list) => pushBounded(list, record, MAX_PROGRESS).list);
    setOp((current) => applyProgress(current, record));
  }, [append]);

  const stream = useRecordStream(
    {
      open: async function* (cursor, signal) {
        if (!cursor) range.current = operationWindow(initial, Date.now());
        let yielded = false;
        try {
          for await (const record of client.stream("/api/v1/operations/{operationId}/stream", {
            path: { operationId },
            query: { ...range.current, ...(cursor ? { cursor } : {}), ...(includeLogs ? { includeLogs: true } : {}) },
            signal,
          })) {
            if (signal.aborted) return;
            yielded = true;
            if (record.kind === "progress" && (record.operationRef !== operationId || !record.cursor)) {
              throw new ApiError("protocol", 200, "Unexpected operation progress");
            }
            if (record.kind === "log" || record.kind === "gap") {
              if (!includeLogs) continue;
              checkLogRecord(record);
              if (record.kind === "log" && record.operationRef && record.operationRef !== operationId) {
                throw new ApiError("protocol", 200, "Unexpected operation log");
              }
            }
            yield record;
          }
        } catch (error) {
          if (!signal.aborted && includeLogs && !yielded && error instanceof ApiError && error.status === 403) {
            // includeLogs is part of the cursor binding. Restart without the
            // old cursor and discard any logs from a previous connection.
            clearHistory();
            setLogsDenied(true);
          }
          throw error;
        }
      },
      onRecord,
      onStale: () => {
        clearHistory();
        setRecovered(true);
        refresh();
      },
    },
    [client, operationId, includeLogs],
  );
  const active = stream.status !== "failed" && stream.status !== "ended";
  useEffect(() => {
    if (!active) flush();
  }, [active, flush]);

  // A phase the stream moved to (or the end of the stream) means the operation record has changed.
  useEffect(() => {
    if (op.status.phase !== serverPhase.current) refresh();
  }, [op.status.phase, refresh]);
  useEffect(() => {
    if (stream.end?.reason === "complete") refresh();
  }, [stream.end, refresh]);

  const subject = op.spec.subjectRef;
  const { org, project, environment } = op.metadata;
  const isApp = subject.kind === "Application" && org !== undefined && project !== undefined && environment !== undefined;
  const scope = useMemo(() => isApp ? { org, project, env: environment, app: subject.uid } : undefined,
    [isApp, org, project, environment, subject.uid]);

  // The application's name for the link; its absence only means the link shows the ID.
  const app = useApi(
    (signal) =>
      scope
        ? client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
            path: { orgId: scope.org, projectId: scope.project, environmentId: scope.env, appId: scope.app },
            signal,
          })
        : Promise.resolve(undefined),
    [client, scope?.org, scope?.project, scope?.env, scope?.app],
  );
  const appName = app.status === "ready" ? app.data?.metadata.name : undefined;

  const evidence = useMemo(() => hasEvidence(op) ? (
    <Section icon={Octagon} title={t("operation.failureTitle")} description={t("operation.failureHint")}>
      <EvidenceBody op={op} />
    </Section>
  ) : null, [op, t]);
  const timeline = useMemo(() => buildTimeline(op.status.phase, progress), [op.status.phase, progress]);
  const running = !isTerminal(op.status.phase);

  return (
    <div className="flex flex-col gap-6">
      <ReceivedCard op={op} appName={appName} />
      <StreamNotice stream={stream} />
      {refreshError ? <ProblemCard error={refreshError} onRetry={refresh} /> : null}
      {recovered ? (
        <p role="status" className="text-sm text-warning">
          {locale === "ko" ? "이어서 읽을 위치가 만료되어 남아 있는 작업 기록을 다시 불러왔습니다."
            : "The resume position expired. Only retained operation history is available."}
        </p>
      ) : null}
      <Section
        icon={Workflow}
        title={t("operation.stepsTitle")}
        description={t("operation.stepsHint")}
        aside={<StreamBadge stream={stream} running={running} />}
      >
        <StepList timeline={timeline} op={op} />
        {stream.lastEventAt && running ? (
          <SectionNote className="text-xs">
            {t("operation.lastEvent")} <Time value={stream.lastEventAt} mode="relative" />
          </SectionNote>
        ) : null}
      </Section>
      {scope ? <RelatedCards op={op} scope={scope} evidence={evidence} /> : <NotAnAppNote kind={subject.kind} />}
      {scope ? null : evidence}
      {scope || op.status.phase !== "Held" ? null : <HeldRecovery op={op} />}
      <Section icon={ScrollText} title={t("operation.logsTitle")} description={t("operation.logsHint")} flush>
        {logsDenied ? (
          <div className="p-4"><ToneBadge tone="warn" className="whitespace-normal">{t("operation.logsDenied")}</ToneBadge></div>
        ) : !includeLogs || (!view.items.length && !paused && !active) ? (
          <SectionNote className="p-4">{t("operation.logsEmpty")}</SectionNote>
        ) : (
          <LogViewer operation view={view} active={active} paused={paused} pending={pending} dropped={dropped} togglePause={togglePause} />
        )}
      </Section>
    </div>
  );
}

// ---------------------------------------------------------------------------

const ReceivedCard = memo(function ReceivedCard({ op, appName }: { op: Operation; appName: string | undefined }) {
  const { t } = useI18n();
  const { org, project, environment } = op.metadata;
  const subject = op.spec.subjectRef;
  const units = { d: t("operation.unitDay"), h: t("operation.unitHour"), m: t("operation.unitMinute"), s: t("operation.unitSecond") };
  const appLink =
    subject.kind === "Application" && org && project && environment ? (
      <TextLink to={{ name: "app", params: { org, project, env: environment, app: subject.uid } }}>
        {appName ? <UntrustedText text={appName} source="application" /> : <Ident value={subject.uid} />}
      </TextLink>
    ) : undefined;
  const planLink = op.spec.planRef ? (
    <TextLink to={{ name: "changePlan", params: { plan: op.spec.planRef } }}>
      <Ident value={op.spec.planRef} />
    </TextLink>
  ) : undefined;
  const logsLink =
    subject.kind === "Application" && org && project && environment ? (
      <TextLink to={{ name: "logs", params: { org, project, env: environment, app: subject.uid } }}>
        {t("operation.openLogs")}
      </TextLink>
    ) : undefined;
  const releaseLink =
    op.status.releaseRef && subject.kind === "Application" && org && project && environment ? (
      <TextLink to={{ name: "release", params: { org, project, env: environment, app: subject.uid, release: op.status.releaseRef } }}>
        <Ident value={op.status.releaseRef} />
      </TextLink>
    ) : undefined;
  return (
    <Section icon={ClipboardList} title={t("operation.receivedTitle")} description={t("operation.receivedHint")}
      aside={<OperationActions op={op} />}>
      <Facts
        items={[
          [t("operation.factPhase"), <PhaseBadge key="phase" phase={op.status.phase} />],
          [t("operation.factName"), <UntrustedText key="name" text={op.metadata.name} source="operation" />],
          [t("operation.factKind"), <Code key="kind">{op.spec.type}</Code>],
          [t("operation.factSubject"), <SubjectValue key="subject" kind={subject.kind} uid={subject.uid} link={appLink} />],
          [t("operation.factPlan"), planLink],
          [t("operation.factRelease"), releaseLink],
          [t("operation.factCreated"), <Time key="created" value={op.metadata.createdAt} mode="both" />],
          [t("operation.factUpdated"), <Time key="updated" value={op.metadata.updatedAt} mode="both" />],
          [t("operation.factElapsed"), <span key="elapsed" className="tabular-nums">{formatDuration(elapsedMs(op, Date.now()), units)}</span>],
          [t("operation.factAttempt"), op.status.attempt === undefined ? undefined : String(op.status.attempt)],
          [t("operation.factStep"), op.status.step === undefined ? undefined : String(op.status.step)],
          [t("operation.factId"), <Ident key="id" value={op.metadata.uid} />],
        ]}
      />
      {logsLink ? <p className="text-sm">{logsLink}</p> : null}
    </Section>
  );
});

function SubjectValue({ kind, uid, link }: { kind: string; uid: string; link: ReactNode }) {
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      <Code muted className="text-xs font-normal">
        {kind}
      </Code>
      {link ?? <Ident value={uid} />}
    </span>
  );
}

function NotAnAppNote({ kind }: { kind: string }) {
  const { t } = useI18n();
  return <NextStep icon={Rocket}>{t("operation.notAnApp", { kind })}</NextStep>;
}

// ---------------------------------------------------------------------------
// Live status

const STATUS_LABEL = {
  idle: "operation.streamIdle",
  connecting: "operation.streamConnecting",
  live: "operation.streamLive",
  retrying: "operation.streamRetrying",
  ended: "operation.streamEnded",
  failed: "operation.streamFailed",
} as const satisfies Record<RecordStream["status"], MessageKey>;

const STATUS_TONE = {
  idle: "neutral",
  connecting: "progress",
  live: "ok",
  retrying: "progress",
  ended: "neutral",
  failed: "bad",
} as const satisfies Record<RecordStream["status"], Tone>;

function StreamBadge({ stream, running }: { stream: RecordStream; running: boolean }) {
  const { t, formatNumber } = useI18n();
  return (
    <span role="status">
      <ToneBadge tone={STATUS_TONE[stream.status]}>
        {stream.status === "retrying"
          ? t("operation.streamRetrying", { count: formatNumber(stream.reconnects) })
          : stream.status === "ended" && !running
            ? t("operation.streamDone")
            : t(STATUS_LABEL[stream.status])}
      </ToneBadge>
    </span>
  );
}

/** Why the stream stopped, when the reason is something the operator should know. */
function StreamNotice({ stream }: { stream: RecordStream }) {
  const { t } = useI18n();
  if (stream.status === "failed") {
    return (
      <div className="flex flex-col gap-3">
        <ProblemCard error={stream.error} onRetry={stream.restart} />
      </div>
    );
  }
  if (stream.status !== "ended" || !stream.end) return null;
  if (stream.end.reason === "revoked" || stream.end.reason === "unavailable") {
    const revoked = stream.end.reason === "revoked";
    return (
      <Alert role="status" className="border-warning/40 bg-warning/5 [&>svg]:text-warning">
        <Unplug />
        <AlertTitle>{revoked ? t("operation.revokedTitle") : t("operation.unavailableTitle")}</AlertTitle>
        <AlertDescription className="flex flex-col gap-3 text-foreground">
          <p>{revoked ? t("operation.revokedBody") : t("operation.unavailableBody")}</p>
          <p className="text-xs text-muted-foreground">
            {t("operation.endReason")} <Code>{stream.end.reason}</Code> · <Time value={stream.end.at} />
          </p>
          {stream.end.problem ? (
            <ProblemCard
              error={new ApiError("problem", stream.end.problem.status, stream.end.problem.title, stream.end.problem)}
            />
          ) : null}
          <div>
            <Button type="button" variant="outline" size="sm" onClick={stream.restart}>
              <RefreshCw />
              {t("operation.reconnect")}
            </Button>
          </div>
        </AlertDescription>
      </Alert>
    );
  }
  return null;
}

// ---------------------------------------------------------------------------
// Targets, URL, rollback: what the operation touched

interface Scope {
  org: string;
  project: string;
  env: string;
  app: string;
}

const RelatedCards = memo(function RelatedCards({ op, scope, evidence }: { op: Operation; scope: Scope; evidence: ReactNode }) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const releaseRef = op.status.releaseRef;
  // The stream says when something moved; read the release and routes again then, without a loading flash.
  const refreshKey = `${op.status.phase}:${op.status.step ?? ""}:${releaseRef ?? ""}`;

  const release = useLiveApi<Release | undefined>(
    (signal) =>
      releaseRef
        ? client.get(
            "/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/{releaseId}",
            {
              path: { orgId: scope.org, projectId: scope.project, environmentId: scope.env, appId: scope.app, releaseId: releaseRef },
              signal,
            },
          )
        : Promise.resolve(undefined),
    [client, scope.org, scope.project, scope.env, scope.app, releaseRef],
    refreshKey,
  );
  const routes = useLiveApi(
    (signal) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes", {
        path: { orgId: scope.org, projectId: scope.project, environmentId: scope.env },
        query: { applicationRef: scope.app, pageSize: 20 },
        signal,
      }),
    [client, scope.org, scope.project, scope.env, scope.app],
    refreshKey,
  );

  // Names for the endpoints' targets: one listTarget, not one request per target. Without it the UID is shown.
  const targets = useApi((signal) => loadTargets(client, scope.org, signal), [client, scope.org]);

  // A release that cannot be read is reported once, in the targets card; the other cards work without it.
  const releaseData = release.status === "ready" ? release.data : undefined;

  return (
    <>
      <Section icon={Network} title={t("operation.targetsTitle")} description={t("operation.targetsHint")}>
        <AsyncContent state={release}>
          {(data) => <TargetsBody release={data} org={scope.org} targets={targets.status === "ready" ? targets.data : NO_TARGETS} />}
        </AsyncContent>
      </Section>
      <Section icon={Globe} title={t("operation.urlTitle")} description={t("operation.urlHint")}>
        <AsyncContent state={routes}>{(page) => <UrlBody op={op} release={releaseData} routes={page.items} />}</AsyncContent>
      </Section>
      {evidence}
      <Section icon={Undo2} title={t("operation.rollbackTitle")} description={t("operation.rollbackHint")}>
        <RollbackBody op={op} release={releaseData} />
      </Section>
    </>
  );
});
