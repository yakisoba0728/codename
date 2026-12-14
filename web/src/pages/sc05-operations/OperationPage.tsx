// SC-05 operation detail (docs/design/05-ux.md §9, §2.6): received → steps →
// targets → current traffic, the confirmed URL, failure evidence and the
// rollback path. A running operation is followed through streamOperation; the
// release and routes it touched are read again whenever its phase changes.
import {
  ClipboardList,
  Globe,
  ListChecks,
  Network,
  Octagon,
  RefreshCw,
  Rocket,
  ScrollText,
  Undo2,
  Unplug,
  Workflow,
  Zap,
} from "lucide-react";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError } from "@/api/errors";
import type { Schemas } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useLiveApi } from "@/hooks/useLiveApi";
import { useRecordStream, type DataRecord, type RecordStream } from "@/hooks/useRecordStream";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import {
  EvidenceBody,
  hasEvidence,
  OperationLog,
  RollbackBody,
  Section,
  StepList,
  TargetsBody,
  UrlBody,
} from "./OperationCards";
import {
  buildTimeline,
  elapsedMs,
  formatDuration,
  isTerminal,
  pushBounded,
  untrusted,
  type Operation,
  type ProgressRecord,
  type Release,
} from "./operations";

type LogRecord = Schemas["LogRecord"];

/** The newest progress records and log lines kept in memory while following. */
const MAX_PROGRESS = 200;
const MAX_LOG_LINES = 300;

export function OperationPage({ params }: PageProps<"operation">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const operationId = params.operation;
  const state = useApi(
    (signal) => client.get("/api/v1/operations/{operationId}", { path: { operationId }, signal }),
    [client, operationId],
  );
  return (
    <>
      <PageHeader
        title={t("screen.operation")}
        screen="SC-05"
        icon={Workflow}
        description={t("operation.description")}
        actions={
          <>
            <Button asChild variant="outline" size="sm">
              <Link to={{ name: "operations" }}>
                <ListChecks />
                {t("operation.backToList")}
              </Link>
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={state.reload}>
              <RefreshCw />
              {t("app.refresh")}
            </Button>
          </>
        }
      />
      <AsyncContent state={state}>
        {(operation) => <OperationView key={operation.metadata.uid} initial={operation} />}
      </AsyncContent>
    </>
  );
}

function OperationView({ initial }: { initial: Operation }) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const operationId = initial.metadata.uid;
  const [op, setOp] = useState(initial);
  const [progress, setProgress] = useState<ProgressRecord[]>([]);
  const [logs, setLogs] = useState<LogRecord[]>([]);
  const [droppedLogs, setDroppedLogs] = useState(0);
  // Whether the account may read the operation's log lines (includeLogs needs logs:read).
  const logsAllowed = useRef(true);
  const [logsDenied, setLogsDenied] = useState(false);

  // The phase the server last reported, so the stream's newer phase triggers one fresh read.
  const serverPhase = useRef(initial.status.phase);
  const refreshing = useRef<AbortController | null>(null);
  const refresh = useCallback(() => {
    refreshing.current?.abort();
    const controller = new AbortController();
    refreshing.current = controller;
    client.get("/api/v1/operations/{operationId}", { path: { operationId }, signal: controller.signal }).then(
      (fresh) => {
        if (controller.signal.aborted) return;
        serverPhase.current = fresh.status.phase;
        setOp(fresh);
      },
      () => undefined,
    );
  }, [client, operationId]);
  useEffect(() => () => refreshing.current?.abort(), []);

  const onRecord = useCallback((record: DataRecord) => {
    if (record.kind === "progress") {
      setProgress((list) => (list.some((p) => p.cursor === record.cursor) ? list : pushBounded(list, record, MAX_PROGRESS).list));
      setOp((current) =>
        current.status.phase === record.phase && current.status.step === record.step
          ? current
          : { ...current, status: { ...current.status, phase: record.phase, ...(record.step === undefined ? {} : { step: record.step }) } },
      );
    } else if (record.kind === "log") {
      setLogs((list) => {
        if (list.some((l) => l.cursor === record.cursor)) return list;
        const next = pushBounded(list, record, MAX_LOG_LINES);
        if (next.dropped) setDroppedLogs((n) => n + next.dropped);
        return next.list;
      });
    }
  }, []);

  const stream = useRecordStream(
    {
      open: async function* (cursor, signal) {
        const includeLogs = logsAllowed.current;
        let yielded = false;
        try {
          for await (const record of client.stream("/api/v1/operations/{operationId}/stream", {
            path: { operationId },
            query: { ...(cursor ? { cursor } : {}), ...(includeLogs ? { includeLogs: true } : {}) },
            signal,
          })) {
            yielded = true;
            yield record;
          }
        } catch (error) {
          // No logs:read: follow the steps without the log lines.
          if (includeLogs && !yielded && error instanceof ApiError && error.status === 403) {
            logsAllowed.current = false;
            setLogsDenied(true);
            yield* client.stream("/api/v1/operations/{operationId}/stream", {
              path: { operationId },
              query: cursor ? { cursor } : {},
              signal,
            });
            return;
          }
          throw error;
        }
      },
      onRecord,
      onStale: () => {
        // The server dropped the cursor: show nothing stale, read the operation again, replay from the start.
        setProgress([]);
        setLogs([]);
        setDroppedLogs(0);
        refresh();
      },
    },
    [client, operationId],
  );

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
  const scope = isApp ? { org, project, env: environment, app: subject.uid } : undefined;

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

  const evidence = hasEvidence(op) ? (
    <Section icon={Octagon} title={t("operation.failureTitle")} description={t("operation.failureHint")}>
      <EvidenceBody op={op} />
    </Section>
  ) : null;
  const timeline = buildTimeline(op.status.phase, progress);
  const running = !isTerminal(op.status.phase);

  return (
    <div className="flex flex-col gap-6">
      <ReceivedCard op={op} appName={appName} />
      <StreamNotice stream={stream} />
      <Section
        icon={Workflow}
        title={t("operation.stepsTitle")}
        description={t("operation.stepsHint")}
        badge={<StreamBadge stream={stream} running={running} />}
      >
        <StepList timeline={timeline} op={op} />
        {stream.lastEventAt && running ? (
          <p className="text-xs text-muted-foreground">
            {t("operation.lastEvent")} <Time value={stream.lastEventAt} />
          </p>
        ) : null}
      </Section>
      {scope ? <RelatedCards op={op} scope={scope} evidence={evidence} /> : <NotAnAppNote kind={subject.kind} />}
      {scope ? null : evidence}
      <Section icon={ScrollText} title={t("operation.logsTitle")} description={t("operation.logsHint")}>
        {logsDenied ? <p className="text-sm text-warning">{t("operation.logsDenied")}</p> : null}
        <OperationLog lines={logs} dropped={droppedLogs} />
      </Section>
    </div>
  );
}

// ---------------------------------------------------------------------------

function ReceivedCard({ op, appName }: { op: Operation; appName: string | undefined }) {
  const { t } = useI18n();
  const { org, project, environment } = op.metadata;
  const subject = op.spec.subjectRef;
  const units = { d: t("operation.unitDay"), h: t("operation.unitHour"), m: t("operation.unitMinute"), s: t("operation.unitSecond") };
  const appLink =
    subject.kind === "Application" && org && project && environment ? (
      <Link
        to={{ name: "app", params: { org, project, env: environment, app: subject.uid } }}
        className="underline-offset-4 hover:underline"
      >
        {appName ? <UntrustedText block={untrusted("app", appName)} /> : <Ident value={subject.uid} />}
      </Link>
    ) : undefined;
  const planLink = op.spec.planRef ? (
    <Link to={{ name: "changePlan", params: { plan: op.spec.planRef } }} className="underline-offset-4 hover:underline">
      <Ident value={op.spec.planRef} />
    </Link>
  ) : undefined;
  const logsLink =
    subject.kind === "Application" && org && project && environment ? (
      <Link
        to={{ name: "logs", params: { org, project, env: environment, app: subject.uid } }}
        className="underline-offset-4 hover:underline"
      >
        {t("operation.openLogs")}
      </Link>
    ) : undefined;
  const releaseLink =
    op.status.releaseRef && subject.kind === "Application" && org && project && environment ? (
      <Link
        to={{ name: "release", params: { org, project, env: environment, app: subject.uid, release: op.status.releaseRef } }}
        className="underline-offset-4 hover:underline"
      >
        <Ident value={op.status.releaseRef} />
      </Link>
    ) : undefined;
  return (
    <Section icon={ClipboardList} title={t("operation.receivedTitle")} description={t("operation.receivedHint")}>
      <Facts
        items={[
          [t("operation.factName"), <UntrustedText block={untrusted("operation", op.metadata.name)} />],
          [t("operation.factPhase"), <PhaseBadge phase={op.status.phase} />],
          [t("operation.factKind"), <code className="font-mono">{op.spec.type}</code>],
          [t("operation.factSubject"), <SubjectValue kind={subject.kind} uid={subject.uid} link={appLink} />],
          [t("operation.factPlan"), planLink],
          [t("operation.factRelease"), releaseLink],
          [t("operation.factCreated"), <Time value={op.metadata.createdAt} />],
          [t("operation.factUpdated"), <Time value={op.metadata.updatedAt} />],
          [t("operation.factElapsed"), formatDuration(elapsedMs(op, Date.now()), units)],
          [t("operation.factAttempt"), op.status.attempt === undefined ? undefined : String(op.status.attempt)],
          [t("operation.factStep"), op.status.step === undefined ? undefined : String(op.status.step)],
          [t("operation.factId"), <Ident value={op.metadata.uid} />],
        ]}
      />
      {logsLink ? <p className="text-sm">{logsLink}</p> : null}
    </Section>
  );
}

function SubjectValue({ kind, uid, link }: { kind: string; uid: string; link: React.ReactNode }) {
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      <span className="text-xs font-normal text-muted-foreground">{kind}</span>
      {link ?? <Ident value={uid} />}
    </span>
  );
}

function NotAnAppNote({ kind }: { kind: string }) {
  const { t } = useI18n();
  return (
    <Alert role="note" className="border-info/30 bg-info/5 [&>svg]:text-info">
      <Rocket />
      <AlertDescription className="text-foreground">{t("operation.notAnApp", { kind })}</AlertDescription>
    </Alert>
  );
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

function StreamBadge({ stream, running }: { stream: RecordStream; running: boolean }) {
  const { t, formatNumber } = useI18n();
  const tone =
    stream.status === "live"
      ? "border-success/30 bg-success/10 text-success"
      : stream.status === "failed"
        ? "border-destructive/30 bg-destructive/10 text-destructive"
        : stream.status === "ended"
          ? "text-muted-foreground"
          : "border-info/30 bg-info/10 text-info";
  return (
    <Badge variant="outline" className={cn("gap-1.5", tone)} role="status">
      <Zap />
      {stream.status === "retrying"
        ? t("operation.streamRetrying", { count: formatNumber(stream.reconnects) })
        : stream.status === "ended" && !running
          ? t("operation.streamDone")
          : t(STATUS_LABEL[stream.status])}
    </Badge>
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
            {t("operation.endReason")} <code className="font-mono">{stream.end.reason}</code> · <Time value={stream.end.at} />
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

function RelatedCards({ op, scope, evidence }: { op: Operation; scope: Scope; evidence: ReactNode }) {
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

  // A release that cannot be read is reported once, in the targets card; the other cards work without it.
  const releaseData = release.status === "ready" ? release.data : undefined;

  return (
    <>
      <Section icon={Network} title={t("operation.targetsTitle")} description={t("operation.targetsHint")}>
        <AsyncContent state={release}>{(data) => <TargetsBody release={data} />}</AsyncContent>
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
}
