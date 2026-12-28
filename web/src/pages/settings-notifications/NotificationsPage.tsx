// Org settings: notification channels (docs/design/05-ux.md §9, P-8 failure
// notifications). Read-only: the channels, the events each covers, whether it
// is enabled and its last delivery. The summary has no destination URL or
// credential, so none is shown. Setting up a channel and sending a test are
// CLI commands, shown as next steps.
import { Bell, BellOff, BellRing, ChevronDown, ChevronUp, HeartPulse, TerminalSquare } from "lucide-react";
import { Fragment, useState } from "react";
import { Button } from "@/components/ui/button";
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
  channelHistory,
  DELIVERY_TONES,
  loadChannel,
  isEnabled,
  loadNotifications,
  sortChannels,
  splitEvents,
  summarize,
} from "./notifications";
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
        actions={<RefreshButton onClick={channels.reload} />}
      />
      <AsyncContent
        state={channels}
        isEmpty={(data) => data.items.length === 0}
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
            <Summary channels={data.items} />
            <ChannelsTable key={org} org={org} channels={data.items} />
            <ChangeSteps org={org} channels={data.items} />
          </>
        )}
      </AsyncContent>
    </>
  );
}

function Summary({ channels }: { channels: readonly NotificationSummary[] }) {
  const { t, formatNumber } = useI18n();
  const summary = summarize(channels);
  return (
    <Section icon={HeartPulse} title={t("notifications.summaryTitle")} description={t("notifications.summaryHint")}>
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

function ChannelsTable({ org, channels }: { org: string; channels: readonly NotificationSummary[] }) {
  const [selected, setSelected] = useState<string>();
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
                  disabled={!isUuid(channel.uid)} onClick={() => setSelected((id) => id === channel.uid ? undefined : channel.uid)}>
                  {selected === channel.uid ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}
                  {selected === channel.uid ? t("notifications.historyClose") : t("notifications.history")}
                </Button>
              </TableCell>
            </TableRow>
            {selected === channel.uid && isUuid(selected) ? (
              <TableRow>
                <TableCell colSpan={6} className="bg-muted/25 p-4 whitespace-normal">
                  <History org={org} uid={selected} />
                </TableCell>
              </TableRow>
            ) : null}
          </Fragment>
        ))}
      </DataTable>
    </Section>
  );
}

function History({ org, uid }: { org: string; uid: string }) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const detail = useApi((signal) => loadChannel(client, org, uid, signal), [client, org, uid]);
  const statuses = {
    delivered: t("notifications.deliveryDelivered"),
    pending: t("notifications.deliveryPending"),
    failed: t("notifications.deliveryFailed"),
  };
  return (
    <AsyncContent state={detail}>
      {(channel) => {
        const attempts = channelHistory(channel, uid);
        if (!attempts) return <PartialNote>{t("notifications.historyOther")}</PartialNote>;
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
                {attempts.map((row) => (
                  <li key={`${row.eventId}/${row.attempt}`} className="grid min-w-0 gap-2 p-3 text-sm lg:grid-cols-[1fr_1fr_1fr]">
                    <div className="flex min-w-0 flex-col items-start gap-1">
                      <Code className="[overflow-wrap:anywhere]">{row.eventType}</Code>
                      <span className="text-xs text-muted-foreground">
                        {t("notifications.eventId")} <Ident value={row.eventId} />
                      </span>
                    </div>
                    <div className="flex flex-col items-start gap-1">
                      <span className="flex flex-wrap items-center gap-2">
                        <ToneBadge tone={DELIVERY_TONES[row.status]}>{statuses[row.status]}</ToneBadge>
                        {t("notifications.attempt")} {formatNumber(row.attempt)}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {t("notifications.attemptedAt")} <Time value={row.attemptedAt} mode="both" />
                      </span>
                    </div>
                    <div className="flex min-w-0 flex-col items-start gap-1">
                      {row.failureCode ? (
                        <span className="[overflow-wrap:anywhere]">{t("notifications.failureCode")} <Code>{row.failureCode}</Code></span>
                      ) : null}
                      {row.nextRetryAt ? (
                        <span className="text-xs text-muted-foreground">
                          {t("notifications.retryAt")} <Time value={row.nextRetryAt} mode="both" />
                        </span>
                      ) : null}
                    </div>
                  </li>
                ))}
              </ol>
            ) : <p>{t("notifications.historyEmpty")}</p>}
            {isEnabled(channel) && channel.generation ? (
              <NextStep command={notificationCli.test(uid, org, channel.generation)}>{t("notifications.testHere")}</NextStep>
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
        <li className="px-1 py-0.5 text-xs text-muted-foreground" title={rest.join(", ")}>
          {t("notifications.moreEvents", { count: formatNumber(rest.length) })}
          <span className="sr-only"> ({rest.join(", ")})</span>
        </li>
      ) : null}
    </ul>
  );
}

function Delivery({ channel }: { channel: NotificationSummary }) {
  const { t } = useI18n();
  const status = channel.lastDeliveryStatus;
  if (status === undefined) return <span className="text-muted-foreground">{t("notifications.noDelivery")}</span>;
  const label = { delivered: t("notifications.deliveryDelivered"), pending: t("notifications.deliveryPending"), failed: t("notifications.deliveryFailed") }[status];
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <ToneBadge tone={DELIVERY_TONES[status]}>{label}</ToneBadge>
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

/** Setting a channel and sending a test are CLI commands (the web UI is read-only). */
function ChangeSteps({ org, channels }: { org: string; channels: readonly NotificationSummary[] }) {
  const { t } = useI18n();
  const failing = sortChannels(channels).find((c) => isEnabled(c) && c.lastDeliveryStatus === "failed");
  return (
    <Section icon={TerminalSquare} title={t("notifications.changeTitle")} description={t("notifications.changeHint")}>
      <NextSteps label={t("notifications.changeTitle")}>
        <NextStep command={notificationCli.set(org)}>{t("notifications.nextSet")}</NextStep>
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {t("notifications.bodySet")}
          <JsonBody>{setBody()}</JsonBody>
        </div>
        {failing === undefined ? (
          <NextStep command={notificationCli.test(undefined, org)}>{t("notifications.nextTest")}</NextStep>
        ) : (
          <NextStep command={notificationCli.test(failing.uid, org, failing.generation)}>{t("notifications.nextTestFailed")}</NextStep>
        )}
        {failing?.generation ? null : (
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            {t("notifications.bodyTest")}
            <JsonBody>{testBody()}</JsonBody>
          </div>
        )}
        <NextStep command={cli.planApply()}>{t("notifications.nextApply")}</NextStep>
      </NextSteps>
    </Section>
  );
}
