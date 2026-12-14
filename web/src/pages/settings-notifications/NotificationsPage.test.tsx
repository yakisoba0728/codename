import { describe, expect, it } from "vitest";
import type { Schemas } from "../../api/types";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { ORG_ID } from "../../../test/fixtures";
import { NotificationsPage } from "./NotificationsPage";

type Notification = Schemas["NotificationSummary"];

const LIST = `GET /api/v1/organizations/${ORG_ID}/notifications`;
const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<NotificationsPage params={{ org: ORG_ID }} query={{}} />, { routes });

const id = (n: number) => `00000000-0000-4000-8000-0000000a1e${n.toString(16).padStart(2, "0")}`;
const channel = (n: number, name: string, extra: Partial<Notification> = {}): Notification => ({
  uid: id(n),
  name,
  eventTypes: ["example.codename.release.failed"],
  enabled: true,
  generation: 1,
  ...extra,
});

describe("notifications screen", () => {
  it("lists channels with their events and last delivery, failures first", async () => {
    const page = await render({
      [LIST]: json({
        items: [
          channel(1, "ops", {
            eventTypes: ["example.codename.release.failed", "example.codename.app.degraded", "example.codename.backup.failed", "example.codename.storage.low", "example.codename.server.lost"],
            lastDeliveryStatus: "delivered",
            lastDeliveryAt: "2026-12-14T23:00:00Z",
            generation: 4,
          }),
          channel(2, "oncall", { lastDeliveryStatus: "failed", lastDeliveryAt: "2026-12-14T22:00:00Z" }),
          channel(3, "staging"),
          channel(4, "archive", { enabled: false, eventTypes: [] }),
        ],
      }),
    });

    const rows = [...page.container.querySelectorAll("tbody tr")];
    expect(rows.map((r) => r.querySelector("td")?.textContent)).toEqual(["oncall", "staging", "ops", "archive"]);
    expect(rows[0]?.textContent).toContain("실패");
    expect(rows[1]?.textContent).toContain("전달 기록 없음");
    expect(rows[3]?.textContent).toContain("중지됨");
    expect(rows[3]?.textContent).toContain("다루는 이벤트 없음");
    // the event list folds after three and keeps the rest readable
    expect(rows[2]?.textContent).toContain("example.codename.release.failed");
    expect(rows[2]?.textContent).toContain("외 2개");
    expect(rows[2]?.textContent).toContain("example.codename.server.lost");
    expect(rows[2]?.textContent).toContain("전달됨");
    expect(rows[2]?.querySelectorAll("td")[4]?.textContent).toBe("4");

    // delivery health summary: channels, enabled, failing, no delivery yet (staging is enabled, archive is not)
    const facts = [...page.container.querySelectorAll("dl > div")].map((d) => d.textContent);
    expect(facts).toEqual(["채널4", "사용 중3", "마지막 전달 실패1", "전달 기록 없음1"]);
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
  });

  it("offers a test of the failing channel and the set command", async () => {
    const page = await render({ [LIST]: json({ items: [channel(1, "ok", { lastDeliveryStatus: "delivered" }), channel(2, "bad", { lastDeliveryStatus: "failed" })] }) });
    expect(page.text()).toContain(`codename notification test ${id(2)} --dry-run --from-stdin --org ${ORG_ID} < test.json`);
    expect(page.text()).toContain(`codename notification set --dry-run --from-stdin --org ${ORG_ID} < notification.json`);
    expect(page.text()).toContain("codename plan apply");
  });

  it("uses a placeholder for the test when no channel failed, and renders names as text", async () => {
    const page = await render({ [LIST]: json({ items: [channel(1, "<i>ops</i>", { lastDeliveryStatus: "delivered" })] }) });
    expect(page.text()).toContain("codename notification test <notification-id>");
    expect(page.container.querySelector("tbody i")).toBeNull();
    expect(page.container.querySelector("tbody")?.textContent).toContain("<i>ops</i>");
  });

  it("says so when the list was cut off at the page cap", async () => {
    const page = await render({
      [LIST]: (request) => json({ items: [channel(request.url.length, "n")], nextPageToken: `t${request.url.length}` }),
    });
    expect(page.text()).toContain("앞쪽");
  });

  it("points an empty organization at setting up a channel", async () => {
    const page = await render({ [LIST]: json({ items: [] }) });
    expect(page.text()).toContain("알림 채널이 없습니다");
    expect(page.text()).toContain("codename notification set");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({ [LIST]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })) });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-SYS-002");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("알림 채널이 없습니다");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [LIST]: () => new Promise<Response>(() => undefined) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
