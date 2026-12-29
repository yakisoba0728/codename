import { describe, expect, it } from "vitest";
import type { NotificationSummary } from "../../api/types";
import { json, pageNumber, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { notification, ORG_ID } from "../../../test/fixtures";
import { NotificationsPage } from "./NotificationsPage";

const LIST = `GET /api/v1/organizations/${ORG_ID}/notifications`;
const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<NotificationsPage params={{ org: ORG_ID }} query={{}} />, { routes });

const id = (n: number) => `00000000-0000-4000-8000-0000000a1e${n.toString(16).padStart(2, "0")}`;
const channel = (n: number, name: string, extra: Partial<NotificationSummary> = {}): NotificationSummary =>
  notification(id(n), name, { eventTypes: ["example.codename.release.failed"], enabled: true, generation: 1, ...extra });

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
    expect(page.text()).toContain(`codename notification test ${id(2)} --base-generation 1 --dry-run --org ${ORG_ID}`);
    expect(page.text()).toContain(`codename notification set --dry-run --from-stdin --org ${ORG_ID} < notification.json`);
    expect(page.text()).toContain("codename plan apply");
  });

  it("refreshes the row, summary and test generation with the latest attempt, keeping earlier attempts historical", async () => {
    const failed = {
      eventId: id(7), operationRef: id(9), eventType: "example.codename.backup.failed", attempt: 1, status: "failed" as const,
      attemptedAt: "2026-12-14T22:00:00Z", failureCode: "timeout", nextRetryAt: "2026-12-14T22:00:10Z",
    };
    const retry = { ...failed, attempt: 2, status: "delivered" as const, attemptedAt: "2026-12-14T22:00:15Z" };
    let recovered = false;
    const page = await render({
      [LIST]: json({ items: [channel(1, "ops", { lastDeliveryStatus: "failed" })] }),
      [`${LIST}/${id(1)}`]: () => json(channel(1, "ops", {
        generation: 2, lastDeliveryStatus: recovered ? "delivered" : "failed",
        recentDeliveries: recovered ? [retry, failed] : [failed, failed],
      })),
    });
    await click(page.container.querySelector("tbody button[aria-expanded]:not([aria-haspopup])")!);
    expect(page.container.querySelectorAll("ol > li")).toHaveLength(1);
    expect(page.container.querySelector("ol li a")?.getAttribute("href")).toBe("#/operations/" + id(9));
    expect(page.text()).toContain("자동 재시도 대기");
    expect(page.text()).toContain("수신 기록에서 사건 ID");
    expect(page.text()).not.toContain("codename notification test");
    recovered = true;
    await click([...page.container.querySelectorAll("button")].find((button) => button.textContent === "이력 새로 고침")!);
    expect(page.container.querySelectorAll("ol > li")).toHaveLength(2);
    expect(page.text()).toContain("이후 시도 있음");
    expect(page.text()).not.toContain("재시도 가능 시각");
    expect(page.text()).toContain("마지막 전달 실패0");
    expect(page.text()).toContain(`codename notification test ${id(1)} --base-generation 2`);
    await click(page.container.querySelector("tbody button[aria-expanded]:not([aria-haspopup])")!);
    expect(page.text()).not.toContain(`codename notification test ${id(1)}`);
    expect(page.calls.every(({ method }) => method === "GET")).toBe(true);
  });

  it("rejects another channel’s detail and leaves a way to retry", async () => {
    const page = await render({
      [LIST]: json({ items: [channel(1, "ops", { lastDeliveryStatus: "failed" })] }),
      [`${LIST}/${id(1)}`]: json(channel(2, "wrong channel", { generation: 8 })),
    });
    await click(page.container.querySelector("tbody button[aria-expanded]:not([aria-haspopup])")!);
    expect(page.text()).toContain("이력 새로 고침");
    expect(page.text()).not.toContain("wrong channel");
    expect(page.text()).not.toContain("codename notification test");
  });

  it("uses a placeholder for the test when no channel failed, and renders names as text", async () => {
    const page = await render({ [LIST]: json({ items: [channel(1, "<i>ops</i>", { lastDeliveryStatus: "delivered" })] }) });
    expect(page.text()).toContain("codename notification test <notification-id>");
    expect(page.container.querySelector("tbody i")).toBeNull();
    expect(page.container.querySelector("tbody")?.textContent).toContain("<i>ops</i>");
  });

  it("says so when the list was cut off at the page cap", async () => {
    const page = await render({
      [LIST]: (request) => json({ items: [channel(pageNumber(request), "n")], nextPageToken: `t${pageNumber(request)}` }),
    });
    expect(page.text()).toContain("앞쪽");
  });

  it("points an empty organization at setting up a channel", async () => {
    const page = await render({ [LIST]: json({ items: [] }) });
    expect(page.text()).toContain("알림 채널이 없습니다");
    expect(page.text()).toContain("codename notification set");
    expect(page.text()).toContain("Discord 봇으로 알림 받기");
    expect(page.text()).toContain(`codename notification set --dry-run --org-id ${ORG_ID}`);
    expect(page.text()).toContain("--discord-channel-id <channel-id> --credential-id <secret-version-id>");
    expect(page.calls).toHaveLength(1);
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows Discord permission checks, distinguishes an uncertain test and discards raw failure text", async () => {
    const test = {
      eventId: id(7), eventType: "example.codename.notification.test", attempt: 1, status: "pending" as const,
      attemptedAt: "2026-12-14T22:00:00Z", failureCode: "result-unknown",
    };
    const item = channel(1, "chat", { lastDeliveryStatus: "pending" });
    const page = await render({
      [LIST]: json({ items: [item] }),
      [`${LIST}/${id(1)}`]: json({ ...item, recentDeliveries: [
        test, { ...test, eventId: id(6), status: "failed", failureCode: "http-403" },
        { ...test, eventId: id(5), status: "failed", failureCode: "sensitive-remote-error" },
      ] }),
    });
    await click(page.container.querySelector("tbody button[aria-expanded]:not([aria-haspopup])")!);
    const history = page.container.querySelector("ol")!;
    expect(page.container.querySelector("tbody tr")?.textContent).toContain("결과 미확정");
    expect(history.textContent).toContain("시험 결과를 확정할 수 없습니다");
    expect(history.textContent).toContain("result-unknown");
    expect(history.textContent).toContain("Discord에서는 대상 채널에서 봇에");
    expect(history.textContent).not.toContain("sensitive-remote-error");
    expect(page.calls.map(({ method }) => method)).toEqual(["GET", "GET"]);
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
