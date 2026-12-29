import { ChannelActions, ChannelPlan } from "./ChannelActions";
import { DiscordGuide } from "./ReceiverFields";
import { Bell, BellOff, BellRing, ChevronDown, ChevronUp, HeartPulse, TerminalSquare } from "lucide-react";
import { Fragment, useCallback, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/CopyButton";
import { TextLink } from "@/components/TextLink";
import { Ident } from "@/components/Ident";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, isUuid, notificationCli, setBody, testBody } from "@/lib/cli";
import { cn } from "@/lib/utils";
import {
  attemptState,
  channelHistory,
  DELIVERY_TONES,
  deliveryInProgress,
  failureAdvice,
  failureCode,
  loadChannel,
  isEnabled,
  loadNotifications,
  sortChannels,
  splitEvents,
  summarize,
  uncertainTest,
} from "./notifications";
import { historyMessages } from "./historyMessages";
import type { NotificationSummary } from "@/api/types";

export function NotificationsPage({ params }: PageProps<"notifications">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const org = params.org;
  const channels = useApi((signal) => loadNotifications(client, org, signal), [client, org]);

  return (
    <>
      <PageHeader
        title={t("screen.notifications")}
        icon={BellRing}
        description={t("notifications.description")}
        actions={<><ChannelPlan orgId={org} /><RefreshButton onClick={channels.reload} /></>}
      />
      <AsyncContent
        state={channels}
        isEmpty={(data) => data.complete && data.items.length === 0}
        empty={
          <EmptyState icon={BellOff} command={notificationCli.set(org)}>
            {t("notifications.empty")}
          </EmptyState>
        }
      >
        {(data) => (
          <>
            {data.complete ? null : (
              <PartialNote>{t("notifications.partialNote", { count: formatNumber(data.items.length) })}</PartialNote>
            )}
            {data.items.length ? <ChannelOverview key={org} org={org} initial={data.items} /> : null}
          </>
        )}
      </AsyncContent>
      <DiscordGuide orgId={org} />
    </>
  );
}

function ChannelOverview({ org, initial }: { org: string; initial: NotificationSummary[] }) {
  const [channels, setChannels] = useState(initial);
  const [selected, setSelected] = useState<string>();
  // The detail is a newer snapshot than the list. Keep the summary, row and
  // test command in sync even after the operator closes the history.
  const update = useCallback((detail: NotificationSummary) => {
    setChannels((rows) => rows.map((row) => row.uid === detail.uid ? detail : row));
  }, []);
  return (
    <>
      <Summary channels={channels} />
      <ChannelsTable org={org} channels={channels} selected={selected} update={update}
        toggle={(uid) => setSelected((current) => current === uid ? undefined : uid)} />
      <ChangeSteps org={org} channels={channels}
        showTest={selected === undefined && channels.some((channel) => isEnabled(channel) && !deliveryInProgress(channel))} />
    </>
  );
}

function Summary({ channels }: { channels: readonly NotificationSummary[] }) {
  const { t, formatNumber, locale } = useI18n();
  const summary = summarize(channels);
  return (
    <Section icon={HeartPulse} title={t("notifications.summaryTitle")}
      description={`${t("notifications.summaryHint")} ${historyMessages[locale].active}`}>
      <Facts
        label={t("notifications.summaryTitle")}
        items={[
          [t("notifications.summaryChannels"), formatNumber(summary.total)],
          [t("notifications.summaryEnabled"), formatNumber(summary.enabled)],
          [t("notifications.summaryFailing"), formatNumber(summary.failing)],
          [t("notifications.summaryUntested"), formatNumber(summary.untested)],
        ]}
        className="sm:grid-cols-2 lg:grid-cols-4"
      />
    </Section>
  );
}

interface ChannelsTableProps {
  org: string;
  channels: readonly NotificationSummary[];
  selected: string | undefined;
  toggle: (uid: string) => void;
  update: (detail: NotificationSummary) => void;
}

function ChannelsTable({ org, channels, selected, toggle, update }: ChannelsTableProps) {
  const { t, formatNumber } = useI18n();
  const rows = sortChannels(channels);
  return (
    <Section
      icon={Bell}
      title={t("notifications.listTitle")}
      description={t("notifications.listHint")}
      count={rows.length}
      flush
    >
      <DataTable
        caption={t("notifications.listTitle")}
        minWidth="min-w-[52rem]"
        columns={[
          { label: t("notifications.colName") },
          { label: t("notifications.colStatus") },
          { label: t("notifications.colEvents") },
          { label: t("notifications.colDelivery") },
          { label: t("notifications.colGeneration"), align: "right" },
          { label: t("notifications.history"), align: "right" },
        ]}
      >
        {rows.map((channel) => (
          <Fragment key={channel.uid}>
            <TableRow className={cn(!isEnabled(channel) && "opacity-70")}>
              <TableCell className="max-w-[16rem]">
                <UntrustedText text={channel.name} source="notification" className="font-medium" />
              </TableCell>
              <TableCell>
                <ToneBadge tone={isEnabled(channel) ? "ok" : "neutral"}>
                  {isEnabled(channel) ? t("notifications.enabled") : t("notifications.disabled")}
                </ToneBadge>
              </TableCell>
              <TableCell className="max-w-[24rem]">
                <Events events={channel.eventTypes} />
              </TableCell>
              <TableCell>
                <Delivery channel={channel} />
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {channel.generation === undefined ? <Dash /> : formatNumber(channel.generation)}
              </TableCell>
              <TableCell className="text-right">
                <Button size="sm" variant="outline" type="button" aria-expanded={selected === channel.uid}
                  disabled={!isUuid(channel.uid)} onClick={() => toggle(channel.uid)}>
                  {selected === channel.uid ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}
                  {selected === channel.uid ? t("notifications.historyClose") : t("notifications.history")}
                  <span className="sr-only"> <UntrustedText text={channel.name} source="notification" /></span>
                </Button>
                <ChannelActions orgId={org} channel={channel} />
              </TableCell>
            </TableRow>
            {selected === channel.uid && isUuid(selected) ? (
              <TableRow>
                <TableCell colSpan={6} className="bg-muted/25 p-4 whitespace-normal">
                  <History org={org} current={channel} update={update} />
                </TableCell>
              </TableRow>
            ) : null}
          </Fragment>
        ))}
      </DataTable>
    </Section>
  );
}

function History({ org, current, update }: { org: string; current: NotificationSummary; update: ChannelsTableProps["update"] }) {
  const { client } = useAppContext();
  const { t, formatNumber, locale } = useI18n();
  const copy = historyMessages[locale];
  const uid = current.uid;
  const detail = useApi((signal) => loadChannel(client, org, uid, signal), [client, org, uid]);
  const snapshot = detail.status === "ready" ? detail.data : undefined;
  const matches = snapshot?.uid === uid && (snapshot.generation ?? 0) >= (current.generation ?? 0);
  useEffect(() => {
    if (matches && snapshot) update(snapshot);
  }, [matches, snapshot, update]);
  const statuses = {
    delivered: t("notifications.deliveryDelivered"),
    pending: t("notifications.deliveryPending"),
    failed: t("notifications.deliveryFailed"),
  };
  return (
    <AsyncContent state={detail}>
      {(channel) => {
        const attempts = channelHistory(channel, uid);
        if (!matches || !attempts) return (
          <div className="flex flex-wrap items-center gap-2">
            <PartialNote>{t("notifications.historyOther")}</PartialNote>
            <Button type="button" size="sm" variant="outline" onClick={detail.reload}>{t("notifications.historyRefresh")}</Button>
          </div>
        );
        return (
          <div className="flex min-w-0 flex-col gap-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <p className="text-sm text-muted-foreground">{t("notifications.historyHint")}</p>
              <Button type="button" size="sm" variant="ghost" onClick={detail.reload}>
                {t("notifications.historyRefresh")}
              </Button>
            </div>
            {attempts.length ? (
              <ol aria-label={t("notifications.history")} className="divide-y rounded-md border bg-background">
                {attempts.map((row) => {
                  const state = attemptState(row, attempts, isEnabled(channel));
                  const code = failureCode(row);
                  const unknown = uncertainTest(row);
                  return (
                  <li key={`${row.eventId}/${row.attempt}`} className="grid min-w-0 gap-2 p-3 text-sm lg:grid-cols-[1fr_1fr_1fr]">
                    <div className="flex min-w-0 flex-col items-start gap-1">
                      <Code className="[overflow-wrap:anywhere]">{row.eventType}</Code>
                      <span className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                        {t("notifications.eventId")} <Ident value={row.eventId} />
                        {isUuid(row.eventId) ? <CopyButton text={row.eventId} label={`${t("notifications.eventId")} ${t("app.copy")}`} /> : null}
                      </span>
                      {row.operationRef && isUuid(row.operationRef) && (
                        <TextLink to={{ name: "operation", params: { operation: row.operationRef } }}>
                          {locale === "ko" ? "작업 상세 보기" : "View operation"}
                        </TextLink>
                      )}
                    </div>
                    <div className="flex flex-col items-start gap-1">
                      <span className="flex flex-wrap items-center gap-2">
                        <ToneBadge tone={state === "superseded" ? "neutral" : unknown ? "warn" : DELIVERY_TONES[row.status]}>
                          {unknown ? copy.unknown : statuses[row.status]}
                        </ToneBadge>
                        {t("notifications.attempt")} {formatNumber(row.attempt)}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {t("notifications.attemptedAt")} <Time value={row.attemptedAt} mode="both" />
                      </span>
                    </div>
                    <div className="flex min-w-0 flex-col items-start gap-1">
                      {code ? (
                        <span className="[overflow-wrap:anywhere]">{t("notifications.failureCode")} <Code>{code}</Code></span>
                      ) : null}
                      {state === "superseded" ? <span className="text-xs text-muted-foreground">{copy.superseded}</span> : null}
                      {state === "retry" ? (
                        <span className="text-xs text-muted-foreground">
                          <ToneBadge tone="progress">{copy.retry}</ToneBadge>{" "}
                          {t("notifications.retryAt")} <Time value={row.nextRetryAt} mode="both" />
                        </span>
                      ) : null}
                      {state === "failed" ? <span className="text-xs text-muted-foreground">{copy.noRetry}</span> : null}
                      {state === "pending" && unknown ? (
                        <span className="text-xs text-warning">{copy.uncertain}</span>
                      ) : null}
                      {state === "failed" || state === "retry" || (state === "pending" && code) ? (
                        <span className="text-xs">{copy[failureAdvice(code)]}</span>
                      ) : null}
                    </div>
                  </li>
                  );
                })}
              </ol>
            ) : <p>{t("notifications.historyEmpty")}</p>}
            <NextStep command={notificationCli.show(uid, org)}>{copy.inspect}</NextStep>
            {isEnabled(channel) ? (
              deliveryInProgress(channel) ? <PartialNote>{copy.wait}</PartialNote> : (
                <NextStep command={notificationCli.test(uid, org, channel.generation)}
                  example={validGeneration(channel.generation) ? undefined : { file: "test.json", body: testBody() }}>
                  {t("notifications.testHere")} {copy.test}
                </NextStep>
              )
            ) : null}
          </div>
        );
      }}
    </AsyncContent>
  );
}

function Events({ events }: { events: readonly string[] }) {
  const { t, formatNumber } = useI18n();
  if (events.length === 0) return <span className="text-muted-foreground">{t("notifications.noEvents")}</span>;
  const { shown, rest } = splitEvents(events);
  return (
    <ul className="flex min-w-0 flex-wrap gap-1">
      {shown.map((event) => (
        <li key={event} className="min-w-0 max-w-full rounded-md border bg-muted/40 px-1.5 py-0.5">
          <Code className="[overflow-wrap:anywhere]">{event}</Code>
        </li>
      ))}
      {rest.length > 0 ? (
        <li className="min-w-0 max-w-full px-1 py-0.5 text-xs text-muted-foreground">
          <details>
            <summary className="cursor-pointer">{t("notifications.moreEvents", { count: formatNumber(rest.length) })}</summary>
            {rest.map((event) => <Code key={event} className="block [overflow-wrap:anywhere]">{event}</Code>)}
          </details>
        </li>
      ) : null}
    </ul>
  );
}

function Delivery({ channel }: { channel: NotificationSummary }) {
  const { t, locale } = useI18n();
  const status = channel.lastDeliveryStatus;
  if (status === undefined) return <span className="text-muted-foreground">{t("notifications.noDelivery")}</span>;
  const latest = channel.recentDeliveries?.[0];
  const unknown = status === "pending" && latest && uncertainTest(latest);
  const label = { delivered: t("notifications.deliveryDelivered"), pending: t("notifications.deliveryPending"), failed: t("notifications.deliveryFailed") }[status];
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <ToneBadge tone={unknown ? "warn" : DELIVERY_TONES[status]}>{unknown ? historyMessages[locale].unknown : label}</ToneBadge>
      <span className="text-muted-foreground">
        <Time value={channel.lastDeliveryAt} mode="relative" />
      </span>
    </div>
  );
}

/** A JSON request body for a plan command: text to write into the file, not a command to run. */
function JsonBody({ children }: { children: string }) {
  return (
    <code className="min-w-0 rounded-md border bg-muted/50 px-3 py-1.5 font-mono text-sm text-foreground [overflow-wrap:anywhere] select-all">
      {children}
    </code>
  );
}

/** Equivalent CLI workflows for operators who prefer the terminal. */
function ChangeSteps({ org, channels, showTest }: { org: string; channels: readonly NotificationSummary[]; showTest: boolean }) {
  const { t, locale } = useI18n();
  const failing = sortChannels(channels).find((c) => isEnabled(c) && c.lastDeliveryStatus === "failed" && !deliveryInProgress(c));
  return (
    <Section icon={TerminalSquare} title={t("notifications.changeTitle")} description={t("notifications.changeHint")}>
      <NextSteps label={t("notifications.changeTitle")}>
        <NextStep command={notificationCli.set(org)}>{t("notifications.nextSet")}</NextStep>
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {t("notifications.bodySet")}
          <JsonBody>{setBody()}</JsonBody>
        </div>
        {showTest && (failing === undefined ? (
          <NextStep command={notificationCli.test(undefined, org)}>{t("notifications.nextTest")}</NextStep>
        ) : (
          <NextStep command={notificationCli.test(failing.uid, org, failing.generation)}>
            {t("notifications.nextTestFailed")} {historyMessages[locale].test}
          </NextStep>
        ))}
        {showTest && !validGeneration(failing?.generation) ? (
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            {t("notifications.bodyTest")}
            <JsonBody>{testBody()}</JsonBody>
          </div>
        ) : null}
        <NextStep command={cli.planApply()}>{t("notifications.nextApply")}</NextStep>
      </NextSteps>
    </Section>
  );
}

function validGeneration(value: number | undefined): boolean {
  return value !== undefined && Number.isSafeInteger(value) && value > 0;
}
