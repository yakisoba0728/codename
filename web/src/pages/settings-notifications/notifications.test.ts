import { describe, expect, it } from "vitest";
import {
  attemptState, channelHistory, deliveryInProgress, discordEndpoint, failureAdvice, failureCode, isEnabled, sortChannels,
  splitEvents, summarize, uncertainTest, webhookEndpoint,
} from "./notifications";
import type { NotificationSummary } from "../../api/types";
import { notification } from "../../../test/fixtures";

const ID = "00000000-0000-4000-8000-0000000a1e01";
const channel = (name: string, extra: Partial<NotificationSummary> = {}): NotificationSummary => notification(ID, name, extra);

describe("notification helpers", () => {
  it("binds a canonical Discord ID to exactly one API method without precision loss", () => {
    for (const id of ["1", "1234567890123456789", "18446744073709551615"]) {
      const endpoint = `https://discord.com/api/v10/channels/${id}/messages`;
      expect(discordEndpoint(id)).toBe(endpoint);
      expect(webhookEndpoint(endpoint)).toBeUndefined();
    }
    for (const id of ["0", "01", " 1", "+1", "123\n", "1/2", "18446744073709551616", "123456789012345678901", "https://example.test"]) {
      expect(discordEndpoint(id)).toBeUndefined();
    }
    for (const endpoint of [
      "https://DISCORD.COM./api/webhooks/1/private", "https://discordapp.com/api/webhooks/1/private",
      "https://canary.discord.com/api/webhooks/1/private", "https://example.org?token=private",
    ]) expect(webhookEndpoint(endpoint)).toBeUndefined();
    expect(webhookEndpoint("https://hooks.example.org/events")).toBe("https://hooks.example.org/events");
  });

  it("keeps in-flight tests separate from a completed attempt with an unknown outcome", () => {
    const attempt = {
      eventId: ID, eventType: "example.codename.notification.test", attempt: 1,
      attemptedAt: "2026-12-15T00:00:00Z", status: "pending" as const, failureCode: "result-unknown",
    };
    expect(uncertainTest(attempt)).toBe(true);
    expect(deliveryInProgress(channel("team", { lastDeliveryStatus: "pending", recentDeliveries: [attempt] }))).toBe(false);
    expect(deliveryInProgress(channel("team", { lastDeliveryStatus: "pending" }))).toBe(true);
    expect(uncertainTest({ ...attempt, failureCode: undefined })).toBe(false);
    expect(uncertainTest({ ...attempt, failureCode: "provider body" })).toBe(false);
    expect(uncertainTest({ ...attempt, eventType: "example.codename.route.failed" })).toBe(false);
    expect(failureAdvice(failureCode(attempt))).toBe("confirmReceipt");
    expect(failureAdvice("http-401")).toBe("credential");
    expect(failureAdvice("http-403")).toBe("permissions");
    expect(failureAdvice("http-404")).toBe("notFound");
    expect(failureAdvice("http-429")).toBe("rateLimit");
  });

  it("limits a channel's history and keeps retries of the same event separate", () => {
    const rows = Array.from({ length: 12 }, (_, i) => ({
      eventId: i < 2 ? ID : String(i),
      attempt: i === 0 ? 2 : 1,
      eventType: "example.codename.deployment.failed",
      attemptedAt: "2026-12-15T00:00:00Z",
      status: i === 0 ? "delivered" as const : "failed" as const,
    }));
    const detail = channel("a", { recentDeliveries: rows });
    expect(channelHistory(detail, ID)).toEqual(rows.slice(0, 10));
    expect(channelHistory(detail, "other")).toBeUndefined();
    expect(channelHistory(channel("a"), ID)).toEqual([]);
  });

  it("treats a channel as enabled unless the API says otherwise", () => {
    expect(isEnabled(channel("a"))).toBe(true);
    expect(isEnabled(channel("a", { enabled: false }))).toBe(false);
  });

  it("does not present an old failure, a lease or a test as a live automatic retry", () => {
    const first = {
      eventId: ID, eventType: "example.codename.backup.failed", attempt: 1,
      attemptedAt: "2026-12-15T00:00:00Z", status: "failed" as const, nextRetryAt: "2026-12-15T00:00:10Z",
    };
    const second = { ...first, status: "delivered" as const, attempt: 2 };
    const rows = [second, second, first];
    expect(channelHistory(channel("a", { recentDeliveries: rows }), ID)).toEqual([second, first]);
    expect(attemptState(first, rows, true)).toBe("superseded");
    expect(attemptState(first, [first], true)).toBe("retry");
    expect(attemptState(first, [first], false)).toBe("failed");
    expect(attemptState({ ...first, status: "pending" }, [], true)).toBe("pending");
    expect(attemptState({ ...first, eventType: "example.codename.notification.test" }, [], true)).toBe("failed");
    expect(attemptState({ ...first, nextRetryAt: "invalid" }, [], true)).toBe("failed");
    expect(failureCode({ ...first, failureCode: "receiver body" })).toBeUndefined();
    expect(failureCode({ ...first, failureCode: "http-503" })).toBe("http-503");
    expect(failureCode({ ...second, failureCode: "timeout" })).toBeUndefined();
  });

  it("sorts failures first, then channels without a delivery, then by name", () => {
    const list = [
      channel("d", { lastDeliveryStatus: "delivered" }),
      channel("c"),
      channel("b", { lastDeliveryStatus: "failed" }),
      channel("a", { lastDeliveryStatus: "pending" }),
      channel("0", { enabled: false, lastDeliveryStatus: "failed" }),
    ];
    expect(sortChannels(list).map((c) => c.name)).toEqual(["b", "c", "a", "d", "0"]);
  });

  it("counts channels, enabled ones, failures and enabled channels that never delivered", () => {
    expect(
      summarize([
        channel("a", { lastDeliveryStatus: "failed" }),
        channel("b"),
        channel("c", { enabled: false, lastDeliveryStatus: "failed" }),
        channel("d", { lastDeliveryStatus: "delivered" }),
      ]),
    ).toEqual({ total: 4, enabled: 3, failing: 1, untested: 1 });
  });

  it("folds events after three", () => {
    expect(splitEvents(["a", "b", "c", "d", "e"])).toEqual({ shown: ["a", "b", "c"], rest: ["d", "e"] });
    expect(splitEvents(["a"])).toEqual({ shown: ["a"], rest: [] });
    expect(splitEvents(["a", "a", "b"])).toEqual({ shown: ["a", "b"], rest: [] });
  });
});
