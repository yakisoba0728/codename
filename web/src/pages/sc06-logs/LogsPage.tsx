// SC-06 app logs (docs/design/05-ux.md §9, §10): pick a service and a time
// range, page through history, or follow new lines over
// NDJSON. Truncated lines, observation gaps and redacted values are shown
// explicitly. Every line is app text and goes through <UntrustedText>; the
// view keeps a bounded number of lines and never moves focus by itself.
import {
  ArrowDownToLine,
  ArrowUpToLine,
  Radio,
  RefreshCw,
  ScrollText,
  TriangleAlert,
  Unplug,
} from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { ApiError } from "@/api/errors";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { ImeSafeForm } from "@/components/ImeSafeForm";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useApi } from "@/hooks/useApi";
import { isStaleCursor, useRecordStream, type DataRecord, type RecordStream } from "@/hooks/useRecordStream";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli, routeScope } from "@/lib/cli";
import type { Tone } from "@/lib/phase";
import { cn } from "@/lib/utils";
import { matchesApplication } from "../sc03-app/versions";
import {
  compareLogTimes,
  customRange,
  followLogs,
  isRangeProblem,
  itemKey,
  loadOlder,
  loadSnapshot,
  MAX_ITEMS,
  oldestAt,
  pageItems,
  PRESETS,
  presetRange,
  toLocalInput,
  type AppScope,
  type LogPage,
  type LogQuery,
  type Preset,
  type Range,
  type RangeProblem,
} from "./logs";
import { LogViewer } from "./LogViewer";
import { useLogBuffer } from "./useLogBuffer";

/** What the user picked: a recent window (ends now) or a fixed past range. */
type RangeChoice = { kind: "preset"; preset: Preset } | { kind: "custom"; range: Range };

const PRESET_LABEL: Readonly<Record<Preset, MessageKey>> = {
  "15m": "logs.preset15m",
  "1h": "logs.preset1h",
  "6h": "logs.preset6h",
  "24h": "logs.preset24h",
};

export function LogsPage({ params, query }: PageProps<"logs">) {
  const { client, session } = useAppContext();
  const { t } = useI18n();
  const scope: AppScope = { org: params.org, project: params.project, env: params.env, app: params.app };
  const app = useApi(
    async (signal) => {
      const application = await client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}", {
        path: { orgId: scope.org, projectId: scope.project, environmentId: scope.env, appId: scope.app },
        signal,
      });
      if (!application?.metadata || !matchesApplication(application, scope) || !application.spec?.services) {
        throw new ApiError("protocol", 200, "Unexpected application in log scope");
      }
      return application;
    },
    [client, session, scope.org, scope.project, scope.env, scope.app],
  );

  return (
    <>
      <PageHeader
        title={t("screen.logs")}
        screen="SC-06"
        icon={ScrollText}
        description={t("logs.description")}
        back={{
          to: { name: "app", params: { org: scope.org, project: scope.project, env: scope.env, app: scope.app } },
          label: t("screen.app"),
        }}
      />
      <AsyncContent state={app}>
        {(data) => (
          <LogsView
            scope={scope}
            appName={data.metadata.name}
            services={Object.keys(data.spec.services).sort()}
            initialService={query.service}
          />
        )}
      </AsyncContent>
    </>
  );
}

interface LogsViewProps {
  scope: AppScope;
  appName: string;
  services: string[];
  /** From the URL: used only when it is one of the app's declared services. */
  initialService: string | undefined;
}

function LogsView({ scope, appName, services, initialService }: LogsViewProps) {
  const { t } = useI18n();
  const [recovered, setRecovered] = useState(false);
  const [service, setService] = useState(() => (initialService !== undefined && services.includes(initialService) ? initialService : ""));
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
      return { query, page, loadKey };
    },
    [client, scope.org, scope.project, scope.env, scope.app, loadKey],
  );

  return (
    <div className="flex flex-col gap-6">
      <p className="text-sm text-muted-foreground">
        {t("logs.appLine")}{" "}
        <UntrustedText text={appName} source="application" className="font-medium text-foreground" />
      </p>
      <Controls
        services={services}
        service={service}
        onService={(value) => {
          setRecovered(false);
          setService(value);
        }}
        choice={choice}
        onChoice={(value) => {
          setRecovered(false);
          if (value.kind === "custom") setFollow(false);
          setChoice(value);
        }}
        follow={follow && canFollow}
        canFollow={canFollow}
        onFollow={setFollow}
        onRefresh={() => {
          setRecovered(false);
          snapshot.reload();
        }}
      />
      {recovered ? (
        <p role="status" className="text-sm text-warning">
          {t("logs.expired")}
        </p>
      ) : null}
      <AsyncContent state={snapshot}>
        {(data) => (
          <LogView
            // A new snapshot (service, range, refresh) starts the view over.
            key={`${data.loadKey}:${data.query.range.until}`}
            scope={scope}
            query={data.query}
            page={data.page}
            follow={follow && canFollow}
            recovered={recovered}
            reload={() => {
              setRecovered(true);
              snapshot.reload();
            }}
          />
        )}
      </AsyncContent>
      <NextStep command={cli.appLogs(scope.app, routeScope(scope), service || undefined)}>{t("logs.cli")}</NextStep>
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
    <Card className="gap-0 py-0">
      <SectionBody>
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
            <RefreshButton onClick={onRefresh} />
          </div>
        </div>
        {customOpen ? <CustomRange current={choice.kind === "custom" ? choice.range : undefined} onApply={onChoice} /> : null}
        <p className="text-xs text-muted-foreground">{canFollow ? t("logs.followHint") : t("logs.followDisabled")}</p>
      </SectionBody>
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
  const [problem, setProblem] = useState<RangeProblem | "future">();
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
        if (Date.parse(result.until) > Date.now()) {
          setProblem("future");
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
          {problem === "future" ? t("logs.future") : t(RANGE_PROBLEM[problem])}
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
  recovered: boolean;
  /** Reads a fresh snapshot (after the server dropped our cursor). */
  reload: () => void;
}

type Direction = "earlier" | "next";
type Paging = { status: "idle" } | { status: "loading"; direction: Direction } |
  { status: "error"; direction: Direction; error: unknown };

function lostAccess(error: unknown): error is ApiError {
  return error instanceof ApiError && [401, 403, 404].includes(error.status);
}

function LogView({ scope, query, page, follow, recovered, reload }: LogViewProps) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const { append, flush, merge, view, paused, pending, dropped, togglePause, reset } = useLogBuffer(MAX_ITEMS, () => pageItems(page));
  const [paging, setPaging] = useState<Paging>({ status: "idle" });
  const [blocked, setBlocked] = useState(false);
  // Production JSON responses are prefixes. A tail snapshot can also be
  // explored backwards with an exclusive time bound, never a follow cursor.
  const [next, setNext] = useState(page.truncated ? page.cursor : undefined);
  const [earlier, setEarlier] = useState(page.truncated);
  const request = useRef<AbortController | null>(null);
  const expired = useRef(false);
  useEffect(() => () => request.current?.abort(), []);

  const onRecord = useCallback((record: DataRecord) => {
    if (record.kind !== "progress") append(record);
  }, [append]);
  const stream = useRecordStream(
    {
      enabled: follow && !blocked,
      open: async function* (cursor, signal) {
        // useRecordStream normally reconnects immediately after onStale.
        // Here the new JSON snapshot owns a different follow boundary.
        if (expired.current) throw new DOMException("Log range replaced", "AbortError");
        yield* followLogs(client, scope, query, cursor, signal);
      },
      onRecord,
      onStale: () => {
        // A replacement snapshot remounts the whole stream hook, including
        // its retry counters. Bound recovery across that remount as well.
        if (recovered) throw new ApiError("http", 410, "Repeated log cursor expiration");
        expired.current = true;
        request.current?.abort();
        reload();
      },
    },
    [client, scope.org, scope.project, scope.env, scope.app, query.service, query.range.until],
  );
  const active = follow && stream.status !== "failed" && stream.status !== "ended";
  useEffect(() => {
    if (!active) flush();
  }, [active, flush]);

  const accessError = paging.status === "error" && lostAccess(paging.error) ? paging.error :
    lostAccess(stream.error) ? stream.error : undefined;
  const denied = !!accessError || stream.end?.reason === "revoked" ||
    [401, 403, 404].includes(stream.end?.problem?.status ?? 0);
  useEffect(() => {
    if (!denied) return;
    request.current?.abort();
    setBlocked(true);
    reset();
  }, [denied, reset]);

  const before = oldestAt(view.items) ?? "";
  const atCap = view.items.length >= MAX_ITEMS;
  const canAdvance = !!next && view.received < MAX_ITEMS;
  const canGoBack = earlier && !atCap && !!before && compareLogTimes(before, query.range.from) !== 0;
  const readPage = async (direction: Direction) => {
    if (request.current || paused || (direction === "next" ? !canAdvance : !canGoBack)) return;
    const controller = new AbortController();
    request.current = controller;
    setPaging({ status: "loading", direction });
    try {
      const result = direction === "next"
        ? await loadSnapshot(client, scope, query, controller.signal, next)
        : await loadOlder(client, scope, query, before, controller.signal);
      if (controller.signal.aborted) return;
      const history = pageItems(result);
      if (direction === "next") {
        const existing = new Set(view.items.map(itemKey));
        if (result.truncated && (!result.cursor || history.every((item) => existing.has(itemKey(item))))) {
          throw new ApiError("protocol", 200, "Missing or stalled continuation cursor");
        }
        setNext(result.truncated ? result.cursor : undefined);
        if (history.length > 0) setEarlier(false);
      } else {
        const first = oldestAt(history);
        if (result.truncated && (!first || compareLogTimes(first, before) >= 0)) {
          throw new ApiError("protocol", 200, "Previous log page did not advance");
        }
        setEarlier(result.truncated);
      }
      merge(history, direction);
      setPaging({ status: "idle" });
    } catch (error) {
      if (!controller.signal.aborted) setPaging({ status: "error", direction, error });
    } finally {
      if (request.current === controller) request.current = null;
    }
  };

  // A revoked connection must not reveal the old window by switching Follow
  // off and back on. A fresh authorized snapshot starts a new view.
  if (denied || blocked) {
    return (
      <div className="flex flex-col gap-3">
        {accessError ? <ProblemCard error={accessError} /> : null}
        <Alert role="status">
          <Unplug />
          <AlertTitle>{t(stream.end?.reason === "revoked" ? "logs.revokedTitle" : "logs.accessLost")}</AlertTitle>
          <AlertDescription>
            {stream.end?.reason === "revoked" ? (
              <>
                <p>{t("logs.revokedBody")}</p>
                <p>{t("logs.endReason")} <code>{stream.end.reason}</code> · <Time value={stream.end.at} /></p>
              </>
            ) : t("logs.resetAccess")}
          </AlertDescription>
        </Alert>
      </div>
    );
  }

  // Keep this component mounted when Follow is switched off. Even a range
  // that started empty may now have received lines and a resume cursor.
  if (!follow && !view.items.length && !paused) return <EmptyState icon={ScrollText}>{t("logs.empty")}</EmptyState>;

  return (
    <div className="flex flex-col gap-4">
      <StreamNotice stream={stream} follow={follow} reload={reload} />
      <Section
        icon={ScrollText}
        title={t("logs.title")}
        description={t("logs.legend")}
        aside={follow ? <FollowBadge stream={stream} /> : null}
        flush
      >
        <div className="flex flex-wrap items-center gap-3 border-b px-4 py-3">
          {canAdvance ? (
            <Button type="button" variant="outline" size="sm" onClick={() => void readPage("next")} disabled={paused || paging.status === "loading"}>
              <ArrowDownToLine />
              {paging.status === "loading" && paging.direction === "next"
                ? t("logs.loadingOlder")
                : t("logs.nextPage")}
            </Button>
          ) : null}
          {canGoBack ? (
            <Button type="button" variant="outline" size="sm" onClick={() => void readPage("earlier")} disabled={paused || paging.status === "loading"}>
              <ArrowUpToLine />
              {paging.status === "loading" && paging.direction === "earlier" ? t("logs.loadingOlder") : t("logs.loadOlder")}
            </Button>
          ) : null}
          {next ? (
            <span className="text-xs text-warning">
              {t("logs.partial")}
            </span>
          ) : null}
          {atCap || (!canGoBack && !next) || !earlier ? (
            <span className="text-xs text-muted-foreground">
              {atCap ? t("logs.capReached", { max: formatNumber(MAX_ITEMS) }) : t("logs.noOlder")}
            </span>
          ) : null}
          <span className="basis-full text-xs text-muted-foreground">
            <Time value={query.range.from} /> – <Time value={query.range.until} />
          </span>
          {active && stream.lastEventAt && Number.isFinite(Date.parse(stream.lastEventAt)) ? (
            <span className="text-xs text-muted-foreground">
              {t("logs.lastEvent")} <Time value={new Date(stream.lastEventAt).toISOString()} mode="relative" />
            </span>
          ) : null}
        </div>
        {paging.status === "error" ? (
          <div className="border-b p-4">
            <ProblemCard error={paging.error} onRetry={paging.error instanceof ApiError && paging.error.status === 410
              ? reload : () => void readPage(paging.direction)} />
          </div>
        ) : null}
        <LogViewer view={view} active={active} paused={paused} pending={pending} dropped={dropped} togglePause={togglePause} />
      </Section>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Follow status

const FOLLOW_TONE = {
  idle: "progress",
  connecting: "progress",
  live: "ok",
  retrying: "progress",
  ended: "neutral",
  failed: "bad",
} as const satisfies Record<RecordStream["status"], Tone>;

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
  return (
    <span role="status">
      <ToneBadge tone={FOLLOW_TONE[stream.status]}>{label}</ToneBadge>
    </span>
  );
}

function StreamNotice({ stream, follow, reload }: { stream: RecordStream; follow: boolean; reload: () => void }) {
  const { t } = useI18n();
  if (!follow) return null;
  if (stream.status === "failed") return <ProblemCard error={stream.error} onRetry={isStaleCursor(stream.error) ? reload : stream.restart} />;
  if (stream.status !== "ended" || !stream.end) return null;
  return (
    <Alert role="status" className="border-warning/40 bg-warning/5 [&>svg]:text-warning">
      <TriangleAlert />
      <AlertTitle>{t("logs.endedTitle")}</AlertTitle>
      <AlertDescription className="flex flex-col gap-3 text-foreground">
        <p>{t("logs.endedBody")}</p>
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
