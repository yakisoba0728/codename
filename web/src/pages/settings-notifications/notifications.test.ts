import { describe, expect, it } from "vitest";
import { attemptState, channelHistory, failureCode, isEnabled, sortChannels, splitEvents, summarize } from "./notifications";
import type { NotificationSummary } from "../../api/types";
import { notification } from "../../../test/fixtures";

const ID = "00000000-0000-4000-8000-0000000a1e01";
const channel = (name: string, extra: Partial<NotificationSummary> = {}): NotificationSummary => notification(ID, name, extra);

describe("notification helpers", () => {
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
