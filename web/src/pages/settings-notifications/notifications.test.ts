import { describe, expect, it } from "vitest";
import { notificationCli, setBody, testBody } from "./commands";
import { isEnabled, sortChannels, splitEvents, summarize } from "./notifications";
import type { NotificationSummary } from "../../api/types";

const ORG = "00000000-0000-4000-8000-0000000000a1";
const ID = "00000000-0000-4000-8000-0000000a1e01";
const channel = (name: string, extra: Partial<NotificationSummary> = {}): NotificationSummary => ({ uid: ID, name, eventTypes: [], ...extra });

describe("notification helpers", () => {
  it("treats a channel as enabled unless the API says otherwise", () => {
    expect(isEnabled(channel("a"))).toBe(true);
    expect(isEnabled(channel("a", { enabled: false }))).toBe(false);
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
        channel("c", { enabled: false }),
        channel("d", { lastDeliveryStatus: "delivered" }),
      ]),
    ).toEqual({ total: 4, enabled: 3, failing: 1, untested: 1 });
  });

  it("folds events after three", () => {
    expect(splitEvents(["a", "b", "c", "d", "e"])).toEqual({ shown: ["a", "b", "c"], rest: ["d", "e"] });
    expect(splitEvents(["a"])).toEqual({ shown: ["a"], rest: [] });
  });
});

describe("notification CLI commands", () => {
  it("builds set and test as plan-apply commands", () => {
    expect(notificationCli.set(ORG)).toBe(`codename notification set --dry-run --from-stdin --org ${ORG} < notification.json`);
    expect(notificationCli.test(ID, ORG)).toBe(`codename notification test ${ID} --dry-run --from-stdin --org ${ORG} < test.json`);
    expect(notificationCli.list(ORG)).toBe(`codename notification list --org ${ORG}`);
    expect(notificationCli.show(ID, ORG)).toBe(`codename notification show ${ID} --org-id ${ORG} -o json`);
  });

  it("turns anything that is not an ID into a placeholder", () => {
    expect(notificationCli.test("ops; rm -rf /", "$(x)")).toBe(
      "codename notification test <notification-id> --dry-run --from-stdin --org <org-id> < test.json",
    );
  });

  it("shows the plan bodies the API expects", () => {
    expect(setBody()).toContain('"eventTypes"');
    expect(setBody()).toContain('"baseGeneration"');
    expect(testBody()).toBe('{"baseGeneration":<n>}');
  });
});
