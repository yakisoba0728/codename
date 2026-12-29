// Data loading and pure helpers for the notifications screen (org settings,
// docs/design/05-ux.md §9 and P-8). NotificationSummary carries the channel
// name, the events it covers and the last delivery; it never carries the
// destination URL or a credential, so the screen shows neither.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { NotificationSummary } from "../../api/types";
import { validDestination } from "../../lib/destination";
import type { Tone } from "../../lib/phase";

export type DeliveryStatus = NonNullable<NotificationSummary["lastDeliveryStatus"]>;
export type Attempt = NonNullable<NotificationSummary["recentDeliveries"]>[number];

/** Keep Discord snowflakes as strings up to and including the uint64 maximum. */
export function discordEndpoint(channel: string): string | undefined {
  if (!/^[1-9][0-9]{0,19}$/.test(channel) || (channel.length === 20 && channel > "18446744073709551615")) return;
  return `https://discord.com/api/v10/channels/${channel}/messages`;
}

/** Never accept an incoming webhook token in a Discord URL or switch
 * authentication schemes from inside the generic receiver field. */
export function webhookEndpoint(endpoint: string) {
  if (!validDestination(endpoint)) return;
  const host = new URL(endpoint).hostname.replace(/\.$/, "").toLowerCase();
  if (/(^|\.)(discord|discordapp)\.com$/.test(host)) return;
  return endpoint;
}

/** listNotification for one organization, all pages up to collectPages' cap. */
export async function loadNotifications(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Collected<NotificationSummary>> {
  const page = await collectPages<NotificationSummary>((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/notifications", {
      path: { orgId },
      query: { pageSize: 100, pageToken },
      signal,
    }),
  );
  const channels = new Map(page.items.map((channel) => [channel.uid, channel]));
  return { items: [...channels.values()], complete: page.complete && channels.size === page.items.length };
}

export function loadChannel(client: ApiClient, orgId: string, notificationId: string, signal: AbortSignal) {
  return client.get("/api/v1/organizations/{orgId}/notifications/{notificationId}", {
    path: { orgId, notificationId },
    signal,
  });
}

export function channelHistory(detail: NotificationSummary, uid: string) {
  if (uid !== detail.uid) return;
  // The API returns newest first. A repeated row is not another attempt.
  const seen = new Set<string>();
  const attempts: Attempt[] = [];
  for (const row of detail.recentDeliveries ?? []) {
    const key = `${row.eventId}/${row.attempt}`;
    if (seen.has(key)) continue;
    seen.add(key);
    attempts.push(row);
    if (attempts.length === 10) break;
  }
  return attempts;
}

export type AttemptState = DeliveryStatus | "superseded" | "retry";

/** A retry timestamp is eligibility, not proof that another attempt ran. */
export function attemptState(row: Attempt, rows: readonly Attempt[], enabled: boolean): AttemptState {
  if (rows.some((other) => other.eventId === row.eventId && other.attempt > row.attempt)) return "superseded";
  if (row.status === "failed" && enabled && row.eventType !== "example.codename.notification.test" &&
      row.nextRetryAt && Number.isFinite(Date.parse(row.nextRetryAt))) return "retry";
  return row.status;
}

export function deliveryInProgress(channel: NotificationSummary): boolean {
  const rows = channelHistory(channel, channel.uid) ?? [];
  if (channel.lastDeliveryStatus === "pending" && (!rows[0] || !uncertainTest(rows[0]))) return true;
  return rows.some((row) => {
    const state = attemptState(row, rows, isEnabled(channel));
    return state === "retry" || (state === "pending" && !uncertainTest(row));
  });
}

// A fenced one-shot test may have reached its receiver. A recorded failure
// with a pending status is an unknown outcome and has no automatic retry.
export function uncertainTest(row: Attempt) {
  return row.status === "pending" && row.eventType === "example.codename.notification.test" && Boolean(failureCode(row));
}

/** Only the documented failure categories are fit for the operator view. */
export function failureCode(row: Attempt): string | undefined {
  const code = row.failureCode;
  return (row.status === "failed" || row.status === "pending") && code &&
    /^(http-[1345][0-9]{2}|credential|destination|invalid-request|network|timeout|lease-expired|result-unknown)$/.test(code)
    ? code : undefined;
}

export function failureAdvice(code: string | undefined) {
  switch (code) {
    case "credential":
    case "http-401":
      return "credential";
    case "http-403":
      return "permissions";
    case "http-404":
      return "notFound";
    case "http-429":
      return "rateLimit";
    case "network":
    case "timeout":
    case "lease-expired":
    case "result-unknown":
    case "http-408":
      return "confirmReceipt";
    default:
      if (code?.startsWith("http-5")) return "receiver";
      return "destination";
  }
}

export const DELIVERY_TONES: Readonly<Record<DeliveryStatus, Tone>> = {
  delivered: "ok",
  pending: "progress",
  failed: "bad",
};

/** A channel is enabled unless the API says otherwise (a new channel is enabled by default). */
export function isEnabled(channel: NotificationSummary): boolean {
  return channel.enabled !== false;
}

/** Failing channels first, then enabled channels that never delivered, then the rest by name; disabled channels last. */
export function sortChannels(channels: readonly NotificationSummary[]): NotificationSummary[] {
  const rank = (c: NotificationSummary) =>
    !isEnabled(c) ? 3 : c.lastDeliveryStatus === "failed" ? 0 : c.lastDeliveryStatus === undefined ? 1 : 2;
  return [...channels].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

export interface ChannelSummary {
  total: number;
  enabled: number;
  failing: number;
  /** Enabled channels that have no delivery on record yet. */
  untested: number;
}

export function summarize(channels: readonly NotificationSummary[]): ChannelSummary {
  return {
    total: channels.length,
    enabled: channels.filter(isEnabled).length,
    failing: channels.filter((c) => isEnabled(c) && c.lastDeliveryStatus === "failed").length,
    untested: channels.filter((c) => isEnabled(c) && c.lastDeliveryStatus === undefined).length,
  };
}

/** How many event types a row lists before it folds the rest into "+N". */
export const EVENTS_SHOWN = 3;

export function splitEvents(events: readonly string[]): { shown: string[]; rest: string[] } {
  const unique = [...new Set(events)];
  return { shown: unique.slice(0, EVENTS_SHOWN), rest: unique.slice(EVENTS_SHOWN) };
}
