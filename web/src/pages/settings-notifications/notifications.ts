// Data loading and pure helpers for the notifications screen (org settings,
// docs/design/05-ux.md §9 and P-8). NotificationSummary carries the channel
// name, the events it covers and the last delivery; it never carries the
// destination URL or a credential, so the screen shows neither.
import type { ApiClient } from "../../api/client";
import { collectPages, type Collected } from "../../api/paging";
import type { NotificationSummary } from "../../api/types";
import type { Tone } from "../../lib/phase";

export type DeliveryStatus = NonNullable<NotificationSummary["lastDeliveryStatus"]>;

/** listNotification for one organization, all pages up to collectPages' cap. */
export function loadNotifications(client: ApiClient, orgId: string, signal: AbortSignal): Promise<Collected<NotificationSummary>> {
  return collectPages((pageToken) =>
    client.get("/api/v1/organizations/{orgId}/notifications", {
      path: { orgId },
      query: { pageSize: 100, pageToken },
      signal,
    }),
  );
}

export function loadChannel(client: ApiClient, orgId: string, notificationId: string, signal: AbortSignal) {
  return client.get("/api/v1/organizations/{orgId}/notifications/{notificationId}", {
    path: { orgId, notificationId },
    signal,
  });
}

export function channelHistory(detail: NotificationSummary, uid: string) {
  if (uid !== detail.uid) return;
  return (detail.recentDeliveries ?? []).slice(0, 10);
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
    failing: channels.filter((c) => c.lastDeliveryStatus === "failed").length,
    untested: channels.filter((c) => isEnabled(c) && c.lastDeliveryStatus === undefined).length,
  };
}

/** How many event types a row lists before it folds the rest into "+N". */
export const EVENTS_SHOWN = 3;

export function splitEvents(events: readonly string[]): { shown: string[]; rest: string[] } {
  return { shown: events.slice(0, EVENTS_SHOWN), rest: events.slice(EVENTS_SHOWN) };
}
