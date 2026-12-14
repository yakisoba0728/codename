// SC-06 app logs (docs/design/05-ux.md §9, §10): pick a service and a time
// range, read the newest lines, load older ones, or follow new ones over
// NDJSON. Truncated lines, observation gaps and redacted values are shown
// explicitly. Every line is app text and goes through <UntrustedText>; the
// view keeps a bounded number of lines and never moves focus by itself.
import {
  ArrowUpToLine,
  CircleSlash,
  EyeOff,
  Radio,
  RefreshCw,
  ScrollText,
  Scissors,
  TriangleAlert,
  Unplug,
} from "lucide-react";
import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { ApiError } from "@/api/errors";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { ProblemCard } from "@/components/ProblemCard";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useApi } from "@/hooks/useApi";
import { useRecordStream, type DataRecord, type RecordStream } from "@/hooks/useRecordStream";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import {
  appendBatch,
  FLUSH_MS,
  customRange,
  followLogs,
  isLong,
  isRangeProblem,
  isRedacted,
  loadOlder,
  loadSnapshot,
  MAX_ITEMS,
  mergeOlder,
  newestCursor,
  oldestAt,
  pageItems,
  PRESETS,
  presetRange,
  toLocalInput,
  type AppScope,
  type GapRecord,
  type LogItem,
  type LogPage,
  type LogQuery,
  type LogRecord,
  type Preset,
  type Range,
  type RangeProblem,
} from "./logs";

/** What the user picked: a recent window (ends now) or a fixed past range. */
type RangeChoice = { kind: "preset"; preset: Preset } | { kind: "custom"; range: Range };

const PRESET_LABEL: Readonly<Record<Preset, MessageKey>> = {
  "15m": "logs.preset15m",
  "1h": "logs.preset1h",
  "6h": "logs.preset6h",
  "24h": "logs.preset24h",
};

export function LogsPage({ params }: PageProps<"logs">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const scope: AppScope = { org: params.org, project: params.project, env: params.env, app: params.app };
  const app = useApi(
    (signal) =>
      client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
        path: { orgId: scope.org, projectId: scope.project, environmentId: scope.env, appId: scope.app },
        signal,
      }),
    [client, scope.org, scope.project, scope.env, scope.app],
  );

  return (
    <>
      <PageHeader
        title={t("screen.logs")}
        screen="SC-06"
        icon={ScrollText}
        description={t("logs.description")}
        actions={
          <Button asChild variant="outline" size="sm">
            <Link to={{ name: "app", params: { org: scope.org, project: scope.project, env: scope.env, app: scope.app } }}>
              {t("logs.backToApp")}
            </Link>
          </Button>
        }
      />
      <AsyncContent state={app}>
        {(data) => (
          <LogsView
            scope={scope}
            appName={data.metadata.name}
            services={Object.keys(data.spec.services).sort()}
          />
        )}
      </AsyncContent>
    </>
  );
}

function LogsView({ scope, appName, services }: { scope: AppScope; appName: string; services: string[] }) {
  const { t } = useI18n();
  const [service, setService] = useState("");
  const [choice, setChoice] = useState<RangeChoice>({ kind: "preset", preset: "15m" });
  const [follow, setFollow] = useState(false);
  const canFollow = choice.kind === "preset";

  // The window is fixed when the snapshot is read ("last 15 minutes" means up to that moment).
  const loadKey = JSON.stringify([service, choice]);
  const { client } = useAppContext();
  const snapshot = useApi(
    async (signal) => {
      const range = choice.kind === "preset" ? presetRange(choice.preset, Date.now()) : choice.range;
      const query: LogQuery = { service, range };
      const page = await loadSnapshot(client, scope, query, signal);
      return { query, page };
    },
    [client, scope.org, scope.project, scope.env, scope.app, loadKey],
  );

  return (
    <div className="flex flex-col gap-6">
      <p className="text-sm text-muted-foreground">
        {t("logs.appLine")} <span className="font-medium text-foreground">
          <UntrustedText block={{ untrusted: true, source: "app", text: appName, truncated: false }} />
        </span>
      </p>
      <Controls
        services={services}
        service={service}
        onService={setService}
        choice={choice}
        onChoice={setChoice}
        follow={follow && canFollow}
        canFollow={canFollow}
        onFollow={setFollow}
        onRefresh={snapshot.reload}
      />
      <AsyncContent
        state={snapshot}
        isEmpty={(data) => data.page.items.length === 0 && (data.page.gaps?.length ?? 0) === 0 && !(follow && canFollow)}
        empty={
          <EmptyState icon={ScrollText}>
            {t("logs.empty")}
          </EmptyState>
        }
      >
        {(data) => (
          <LogView
            // A new snapshot (service, range, refresh) starts the view over.
            key={`${loadKey}:${data.query.range.until}`}
            scope={scope}
            query={data.query}
            page={data.page}
            follow={follow && canFollow}
            reload={snapshot.reload}
          />
        )}
      </AsyncContent>
      <NextStep command="codename app logs">{t("logs.cli")}</NextStep>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Controls

interface ControlsProps {
  services: readonly string[];
  service: string;
  onService: (value: string) => void;
  choice: RangeChoice;
  onChoice: (value: RangeChoice) => void;
  follow: boolean;
  canFollow: boolean;
  onFollow: (value: boolean) => void;
  onRefresh: () => void;
}

const SELECT_CLASS =
  "h-9 w-full min-w-0 rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

function Controls({ services, service, onService, choice, onChoice, follow, canFollow, onFollow, onRefresh }: ControlsProps) {
  const { t } = useI18n();
  const serviceId = useId();
  const followId = useId();
  const [customOpen, setCustomOpen] = useState(choice.kind === "custom");
  return (
    <Card className="gap-4">
      <CardContent className="flex flex-col gap-4">
        <div className="grid gap-4 md:grid-cols-[minmax(0,16rem)_1fr_auto] md:items-end">
          <div className="flex flex-col gap-2">
            <Label htmlFor={serviceId}>{t("logs.service")}</Label>
            <select id={serviceId} className={SELECT_CLASS} value={service} onChange={(e) => onService(e.target.value)}>
              <option value="">{t("logs.serviceAll")}</option>
              {services.map((name) => (
                <option key={name} value={name}>
                  {name}
                </option>
              ))}
            </select>
          </div>
          <fieldset className="flex min-w-0 flex-col gap-2">
            <legend className="mb-2 text-sm leading-none font-medium">{t("logs.range")}</legend>
            <div className="flex flex-wrap gap-2">
              {PRESETS.map((preset) => {
                const selected = choice.kind === "preset" && choice.preset === preset;
                return (
                  <Button
                    key={preset}
                    type="button"
                    size="sm"
                    variant={selected ? "default" : "outline"}
                    aria-pressed={selected}
                    onClick={() => {
                      setCustomOpen(false);
                      onChoice({ kind: "preset", preset });
                    }}
                  >
                    {t(PRESET_LABEL[preset])}
                  </Button>
                );
              })}
              <Button
                type="button"
                size="sm"
                variant={choice.kind === "custom" ? "default" : "outline"}
                aria-pressed={choice.kind === "custom"}
                aria-expanded={customOpen}
                onClick={() => setCustomOpen((open) => !open)}
              >
                {t("logs.rangeCustom")}
              </Button>
            </div>
          </fieldset>
          <div className="flex items-center gap-3">
            <label
              htmlFor={followId}
              className={cn("flex items-center gap-2 text-sm font-medium", !canFollow && "text-muted-foreground")}
            >
              <input
                id={followId}
                type="checkbox"
                role="switch"
                className="size-4 accent-primary"
                checked={follow}
                disabled={!canFollow}
                onChange={(e) => onFollow(e.target.checked)}
              />
              <Radio className="size-4" />
              {t("logs.follow")}
            </label>
            <Button type="button" variant="outline" size="sm" onClick={onRefresh}>
              <RefreshCw />
              {t("app.refresh")}
            </Button>
          </div>
        </div>
        {customOpen ? <CustomRange current={choice.kind === "custom" ? choice.range : undefined} onApply={onChoice} /> : null}
        <p className="text-xs text-muted-foreground">{canFollow ? t("logs.followHint") : t("logs.followDisabled")}</p>
      </CardContent>
    </Card>
  );
}

const RANGE_PROBLEM: Readonly<Record<RangeProblem, MessageKey>> = {
  invalid: "logs.rangeInvalid",
  order: "logs.rangeOrder",
  tooLong: "logs.rangeTooLong",
};

function CustomRange({ current, onApply }: { current: Range | undefined; onApply: (choice: RangeChoice) => void }) {
  const { t } = useI18n();
  const fromId = useId();
  const untilId = useId();
  const errorId = useId();
  const [from, setFrom] = useState(() => toLocalInput(current ? Date.parse(current.from) : Date.now() - 3600_000));
  const [until, setUntil] = useState(() => toLocalInput(current ? Date.parse(current.until) : Date.now()));
  const [problem, setProblem] = useState<RangeProblem | undefined>(undefined);
  return (
    <ImeSafeForm
      className="flex flex-wrap items-end gap-4 border-t pt-4"
      onSubmit={(event) => {
        event.preventDefault();
        const result = customRange(from, until);
        if (isRangeProblem(result)) {
          setProblem(result);
          return;
        }
        setProblem(undefined);
        onApply({ kind: "custom", range: result });
      }}
    >
      <div className="flex flex-col gap-2">
        <Label htmlFor={fromId}>{t("logs.rangeFrom")}</Label>
        <Input
          id={fromId}
          type="datetime-local"
          value={from}
          onChange={(e) => setFrom(e.target.value)}
          aria-invalid={problem !== undefined}
          aria-describedby={problem ? errorId : undefined}
        />
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor={untilId}>{t("logs.rangeUntil")}</Label>
        <Input
          id={untilId}
          type="datetime-local"
          value={until}
          onChange={(e) => setUntil(e.target.value)}
          aria-invalid={problem !== undefined}
          aria-describedby={problem ? errorId : undefined}
        />
      </div>
      <Button type="submit" size="sm">
        {t("logs.rangeApply")}
      </Button>
      {problem ? (
        <p id={errorId} role="alert" className="basis-full text-sm text-destructive">
          {t(RANGE_PROBLEM[problem])}
        </p>
      ) : null}
    </ImeSafeForm>
  );
}

// ---------------------------------------------------------------------------
// The log view

interface LogViewProps {
  scope: AppScope;
  query: LogQuery;
  page: LogPage;
  follow: boolean;
  /** Reads a fresh snapshot (after the server dropped our cursor). */
  reload: () => void;
}

function LogView({ scope, query, page, follow, reload }: LogViewProps) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const [items, setItems] = useState<LogItem[]>(() => pageItems(page));
  // Lines older than the page exist in the range (the server cut the page).
  const [hasOlder, setHasOlder] = useState(page.truncated);
  const [dropped, setDropped] = useState(0);
  const [older, setOlder] = useState<{ status: "idle" | "loading" } | { status: "error"; error: unknown }>({ status: "idle" });
  const snapshotCursor = useRef(page.cursor ?? newestCursor(pageItems(page)));

  // Scrolling: stay at the newest line while the reader is there; keep the place when older lines are added above.
  const scroller = useRef<HTMLDivElement>(null);
  const pinned = useRef(true);
  const anchor = useRef<{ height: number; top: number } | null>(null);
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    if (anchor.current) {
      el.scrollTop = anchor.current.top + (el.scrollHeight - anchor.current.height);
      anchor.current = null;
    } else if (pinned.current) {
      el.scrollTop = el.scrollHeight;
    }
  }, [items]);
  const onScroll = useCallback(() => {
    const el = scroller.current;
    if (el) pinned.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
  }, []);

  // Records collect here and reach the screen every FLUSH_MS, so a fast stream does not redraw per line.
  const pending = useRef<LogItem[]>([]);
  const flushTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const flush = useCallback(() => {
    flushTimer.current = undefined;
    const batch = pending.current;
    pending.current = [];
    if (batch.length === 0) return;
    setItems((current) => {
      const next = appendBatch(current, batch);
      if (next.dropped) setDropped((n) => n + next.dropped);
      return next.items;
    });
  }, []);
  useEffect(() => () => clearTimeout(flushTimer.current), []);
  const onRecord = useCallback(
    (record: DataRecord) => {
      if (record.kind !== "log" && record.kind !== "gap") return;
      pending.current.push(record.kind === "log" ? { kind: "log", record } : { kind: "gap", record });
      flushTimer.current ??= setTimeout(flush, FLUSH_MS);
    },
    [flush],
  );

  const stream = useRecordStream(
    {
      enabled: follow,
      open: (cursor, signal) => followLogs(client, scope, query, cursor ?? snapshotCursor.current, signal),
      onRecord,
      // The cursor fell out of retention: read the range again instead of showing a hole.
      onStale: () => reload(),
    },
    [client, scope.app, query.service, query.range.until],
  );

  const atCap = items.length >= MAX_ITEMS;
  const loadOlderLines = () => {
    const before = oldestAt(items);
    if (!before || older.status === "loading") return;
    const el = scroller.current;
    const controller = new AbortController();
    setOlder({ status: "loading" });
    loadOlder(client, scope, query, before, controller.signal).then(
      (olderPage) => {
        if (el) anchor.current = { height: el.scrollHeight, top: el.scrollTop };
        pinned.current = false;
        setItems((current) => mergeOlder(current, pageItems(olderPage)).slice(-MAX_ITEMS));
        setHasOlder(olderPage.truncated);
        setOlder({ status: "idle" });
      },
      (error: unknown) => setOlder({ status: "error", error }),
    );
  };

  const logLines = items.filter((i) => i.kind === "log").length;
  const gaps = items.length - logLines;

  return (
    <div className="flex flex-col gap-4">
      <StreamNotice stream={stream} follow={follow} />
      <Card className="gap-0 overflow-hidden py-0">
        <CardHeader className="border-b px-5 py-4 [.border-b]:pb-4">
          <CardTitle className="flex items-center gap-2">
            <ScrollText className="size-4 text-muted-foreground" />
            <h2>{t("logs.title")}</h2>
          </CardTitle>
          <CardDescription>{t("logs.legend")}</CardDescription>
          <CardAction className="flex items-center gap-2">
            {follow ? <FollowBadge stream={stream} /> : null}
            <Badge variant="secondary" className="tabular-nums">
              {t("logs.count", { count: formatNumber(logLines) })}
            </Badge>
            {gaps > 0 ? (
              <Badge variant="outline" className="border-warning/40 bg-warning/10 text-warning tabular-nums">
                {t("logs.gapCount", { count: formatNumber(gaps) })}
              </Badge>
            ) : null}
          </CardAction>
        </CardHeader>
        <div className="flex flex-wrap items-center gap-3 border-b px-5 py-3">
          {hasOlder && !atCap ? (
            <Button type="button" variant="outline" size="sm" onClick={loadOlderLines} disabled={older.status === "loading"}>
              <ArrowUpToLine />
              {older.status === "loading" ? t("logs.loadingOlder") : t("logs.loadOlder")}
            </Button>
          ) : (
            <span className="text-xs text-muted-foreground">
              {atCap ? t("logs.capReached", { max: formatNumber(MAX_ITEMS) }) : t("logs.noOlder")}
            </span>
          )}
          {dropped > 0 ? (
            <span className="text-xs text-muted-foreground">{t("logs.dropped", { dropped: formatNumber(dropped) })}</span>
          ) : null}
        </div>
        {older.status === "error" ? (
          <div className="border-b p-4">
            <ProblemCard error={older.error} onRetry={loadOlderLines} />
          </div>
        ) : null}
        <div
          ref={scroller}
          onScroll={onScroll}
          tabIndex={0}
          role="region"
          aria-label={t("logs.title")}
          className="max-h-[70vh] min-h-48 overflow-auto bg-muted/20 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none focus-visible:ring-inset"
        >
          {items.length === 0 ? (
            <p className="p-5 text-sm text-muted-foreground">{follow ? t("logs.waiting") : t("logs.empty")}</p>
          ) : (
            <ol className="flex flex-col text-xs leading-relaxed">
              {items.map((item) => (
                <li key={`${item.kind}:${item.record.cursor}`} className="border-b border-border/50 last:border-b-0">
                  {item.kind === "gap" ? <GapRow record={item.record} /> : <LogRow record={item.record} />}
                </li>
              ))}
            </ol>
          )}
        </div>
      </Card>
    </div>
  );
}

function LogRow({ record }: { record: LogRecord }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const text = record.entry.text;
  const long = isLong(text);
  const redacted = isRedacted(text);
  const truncated = record.entry.truncated;
  return (
    <div className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 px-4 py-1.5 sm:grid-cols-[auto_5.5rem_1fr]">
      <time dateTime={record.at} title={record.at} className="text-muted-foreground tabular-nums">
        {record.at.slice(11, 19)}
      </time>
      <span className="truncate font-mono text-muted-foreground" title={record.service}>
        {record.service ?? ""}
      </span>
      <div className="col-span-2 flex min-w-0 flex-col gap-1 sm:col-span-1">
        <div className={cn("min-w-0", long && !open && "line-clamp-6 overflow-hidden")}>
          <UntrustedText block={record.entry} />
        </div>
        {long || truncated || redacted ? (
          <div className="flex flex-wrap items-center gap-2">
            {truncated ? (
              <Badge variant="outline" className="gap-1 border-warning/40 text-warning">
                <Scissors />
                {t("logs.flagTruncated")}
              </Badge>
            ) : null}
            {redacted ? (
              <Badge variant="outline" className="gap-1 border-info/40 text-info">
                <EyeOff />
                {t("logs.flagRedacted")}
              </Badge>
            ) : null}
            {long ? (
              <Button type="button" variant="ghost" size="xs" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
                {open ? t("logs.fold") : t("logs.unfold")}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
}

const GAP_REASON: Readonly<Record<GapRecord["reason"], MessageKey>> = {
  retention: "logs.gapRetention",
  "spool-limit": "logs.gapSpoolLimit",
  "upstream-gap": "logs.gapUpstream",
};

function GapRow({ record }: { record: GapRecord }) {
  const { t } = useI18n();
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 bg-warning/5 px-4 py-2 text-warning">
      <CircleSlash className="size-4" />
      <span className="font-medium">{t("logs.gapTitle")}</span>
      <code className="font-mono">{record.reason}</code>
      <span className="text-foreground/80">{t(GAP_REASON[record.reason])}</span>
      <span className="text-muted-foreground tabular-nums">
        <Time value={record.at} />
      </span>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Follow status

function FollowBadge({ stream }: { stream: RecordStream }) {
  const { t, formatNumber } = useI18n();
  const label =
    stream.status === "live"
      ? t("logs.streamLive")
      : stream.status === "retrying"
        ? t("logs.streamRetrying", { count: formatNumber(stream.reconnects) })
        : stream.status === "ended"
          ? t("logs.streamEnded")
          : stream.status === "failed"
            ? t("logs.streamFailed")
            : t("logs.streamConnecting");
  const tone =
    stream.status === "live"
      ? "border-success/30 bg-success/10 text-success"
      : stream.status === "failed"
        ? "border-destructive/30 bg-destructive/10 text-destructive"
        : "border-info/30 bg-info/10 text-info";
  return (
    <Badge variant="outline" className={cn("gap-1.5", tone)} role="status">
      <Radio />
      {label}
    </Badge>
  );
}

function StreamNotice({ stream, follow }: { stream: RecordStream; follow: boolean }) {
  const { t } = useI18n();
  if (!follow) return null;
  if (stream.status === "failed") return <ProblemCard error={stream.error} onRetry={stream.restart} />;
  if (stream.status !== "ended" || !stream.end) return null;
  const revoked = stream.end.reason === "revoked";
  return (
    <Alert role="status" className="border-warning/40 bg-warning/5 [&>svg]:text-warning">
      {revoked ? <Unplug /> : <TriangleAlert />}
      <AlertTitle>{revoked ? t("logs.revokedTitle") : t("logs.endedTitle")}</AlertTitle>
      <AlertDescription className="flex flex-col gap-3 text-foreground">
        <p>{revoked ? t("logs.revokedBody") : t("logs.endedBody")}</p>
        <p className="text-xs text-muted-foreground">
          {t("logs.endReason")} <code className="font-mono">{stream.end.reason}</code> · <Time value={stream.end.at} />
        </p>
        {stream.end.problem ? (
          <ProblemCard
            error={new ApiError("problem", stream.end.problem.status, stream.end.problem.title, stream.end.problem)}
          />
        ) : null}
        <div>
          <Button type="button" variant="outline" size="sm" onClick={stream.restart}>
            <RefreshCw />
            {t("logs.reconnect")}
          </Button>
        </div>
      </AlertDescription>
    </Alert>
  );
}
