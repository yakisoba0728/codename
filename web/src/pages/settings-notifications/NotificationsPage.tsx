// Org settings: notification channels (docs/design/05-ux.md §9, P-8 failure
// notifications). Read-only: the channels, the events each covers, whether it
// is enabled and its last delivery. The summary has no destination URL or
// credential, so none is shown. Setting up a channel and sending a test are
// CLI commands, shown as next steps.
import { Bell, BellOff, HeartPulse, TerminalSquare } from "lucide-react";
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
import { cli } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { notificationCli, setBody, testBody } from "./commands";
import {
  DELIVERY_TONES,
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
        icon={Bell}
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
            <ChannelsTable channels={data.items} />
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

function ChannelsTable({ channels }: { channels: readonly NotificationSummary[] }) {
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
        ]}
      >
        {rows.map((channel) => (
          <TableRow key={channel.uid} className={cn(!isEnabled(channel) && "opacity-70")}>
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
          </TableRow>
        ))}
      </DataTable>
    </Section>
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
  const failing = sortChannels(channels).find((c) => c.lastDeliveryStatus === "failed");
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
          <NextStep command={notificationCli.test(failing.uid, org)}>{t("notifications.nextTestFailed")}</NextStep>
        )}
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {t("notifications.bodyTest")}
          <JsonBody>{testBody()}</JsonBody>
        </div>
        <NextStep command={cli.planApply()}>{t("notifications.nextApply")}</NextStep>
      </NextSteps>
    </Section>
  );
}
