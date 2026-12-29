import { act, useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { I18nProvider } from "@/i18n/I18nProvider";
import { json, ndjson, problem, type RecordedRequest, type Reply } from "../../../test/fake-fetch";
import { APP_PATH, SCOPE, appWithServices, endRecord, gapRecord, line, logRecord } from "../../../test/fixtures";
import { click, renderPage, settle, typeInto } from "../../../test/render";
import { LogsPage } from "./LogsPage";
import { LogViewer } from "./LogViewer";
import { pageItems, type LogWindow } from "./logs";

const APP = `GET ${APP_PATH}`;
const LOGS = `GET ${APP_PATH}/logs`;
const stamp = (n: number) => `2026-12-29T07:00:0${n}.123456Z`;
const wantsStream = (r: RecordedRequest) => r.headers.accept?.includes("x-ndjson");
const button = (container: HTMLElement, text: string) =>
  [...container.querySelectorAll("button")].find((b) => b.textContent?.includes(text))!;
const checkbox = (container: HTMLElement, text: string) =>
  [...container.querySelectorAll("label")].find((label) => label.textContent === text)?.querySelector<HTMLInputElement>("input")!;
const select = async (field: HTMLSelectElement, value: string) => {
  await act(async () => {
    field.value = value;
    field.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await settle();
};
const load = (logs: Reply) => renderPage(<LogsPage params={SCOPE} query={{}} />, {
  routes: { [APP]: json(appWithServices()), [LOGS]: logs },
});
const sample = () => ({
  items: [
    logRecord("opaque_a", stamp(1), "[stdout] ERROR also failed", { service: "api" }),
    logRecord("opaque_b", stamp(2), "[stderr] ready", { service: "api" }),
    { ...logRecord("opaque_c", stamp(3), "[stderr] ERROR User.* [REDACTED]", { service: "api" }), operationRef: "private-op" },
    logRecord("opaque_d", stamp(4), "[stderr] WARN user.*", { service: "worker" }),
    logRecord("opaque_e", stamp(5), "[stderr] error user.*", { service: "worker", truncated: true }),
    logRecord("opaque_f", stamp(6), "[stderr] retrying", { service: "worker" }),
  ],
  gaps: [gapRecord("gap_private", stamp(7), "spool-limit")],
  truncated: false,
});

describe("SC-06 log exploration", () => {
  it("combines local channel, case, diagnostic and context filters without exporting searches or cursors", async () => {
    const page = await renderPage(<I18nProvider locale="en"><LogsPage params={SCOPE} query={{}} /></I18nProvider>, {
      routes: { [APP]: json(appWithServices()), [LOGS]: json(sample()) },
    });
    const { container } = page;
    const region = container.querySelector<HTMLElement>('[role="region"]')!;
    const search = container.querySelector<HTMLInputElement>('input[type="search"]')!;
    const stream = container.querySelectorAll("select")[1]!;
    expect(button(container, "Error hints").textContent).toContain("3");
    await select(stream, "stderr");
    await typeInto(search, "User.*");
    expect(button(container, "Error hints").textContent).toContain("2");
    expect(button(container, "Warning hints").textContent).toContain("1");
    await click(button(container, "Error hints"));
    expect(region.querySelectorAll("li")).toHaveLength(3);
    expect(region.textContent).not.toContain("stdout");
    expect(region.textContent).toContain("spool-limit");
    await click(checkbox(container, "Match case"));
    expect(region.querySelectorAll("li")).toHaveLength(2);
    await click(checkbox(container, "Match case"));
    await click(checkbox(container, "Include two surrounding lines"));
    expect(region.querySelectorAll("li")).toHaveLength(5);
    expect(region.textContent).toContain("retrying");
    expect(region.textContent).not.toContain("ready");
    expect(container.textContent).toContain("2 / 6 lines");
    await click(button(container, "Next match"));
    expect(region.querySelector('[aria-current="true"]')?.textContent).toContain("User.*");
    expect(page.text()).toContain("Match 1 of 2");
    await click(button(container, "Previous match"));
    expect(region.querySelector('[aria-current="true"]')?.textContent).toContain("error user.*");
    expect(page.text()).toContain("Match 2 of 2");
    await click(button(container, "Clear search and filter"));
    expect(region.querySelectorAll("li")).toHaveLength(7);
    await typeInto(search, "private-op");
    expect(region.querySelectorAll("li")).toHaveLength(2);
    expect(page.text()).not.toContain("private-op");
    expect(window.location.hash).not.toContain("private-op");
    const attributes = [...region.querySelectorAll("*")].flatMap((el) => [...el.attributes].map((a) => a.value));
    expect(attributes.join(" ")).not.toMatch(/private-op|opaque_|gap_private|REDACTED/);
    expect(page.calls).toHaveLength(2);
    expect(page.calls.map(({ url }) => url).join(" ")).not.toMatch(/private-op|opaque_|gap_private|User/);
    expect(region.querySelector("a, script, button")).toBeNull();
    expect(region.querySelector("time")?.title).toContain(".123456");
  });

  it("navigates with Enter and Shift+Enter, ignores Korean IME confirmation and clears local state for a new service", async () => {
    const page = await load(json(sample()));
    const { container } = page;
    const search = container.querySelector<HTMLInputElement>('input[type="search"]')!;
    const enter = async (shiftKey: boolean, composing = false) => {
      const event = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, shiftKey });
      Object.defineProperty(event, "isComposing", { value: composing });
      await act(async () => { search.dispatchEvent(event); });
    };
    await typeInto(search, "error");
    await enter(false, true);
    expect(container.querySelector("[aria-current]")).toBeNull();
    await enter(false);
    expect(container.querySelector("[aria-current]")?.textContent).toContain("also failed");
    await enter(true);
    expect(container.querySelector("[aria-current]")?.textContent).toContain("error user.*");
    await click(button(container, "관측 공백 1곳"));
    expect(search.disabled).toBe(true);
    expect(container.querySelectorAll('[role="region"] li')).toHaveLength(1);
    await click(button(container, "다음 결과"));
    expect(container.querySelector("[aria-current]")?.textContent).toContain("spool-limit");
    await select(container.querySelector("select")!, "worker");
    expect(container.querySelector<HTMLInputElement>('input[type="search"]')?.value).toBe("");
    expect(container.querySelector("[aria-current]")).toBeNull();
    expect(page.calls).toHaveLength(3);
  });

  it("keeps one live subscription for local changes and distinguishes connection events from the last displayed log", async () => {
    let feed!: ReadableStreamDefaultController<Uint8Array>;
    const stream = new ReadableStream<Uint8Array>({ start(controller) { feed = controller; } });
    const page = await load((request) => wantsStream(request)
      ? new Response(stream, { headers: { "content-type": "application/x-ndjson" } }) : json(sample()));
    const { container } = page;
    await click(container.querySelector("input[role=switch]")!);
    await select(container.querySelectorAll("select")[1]!, "stderr");
    await click(button(container, "오류 단서"));
    await click(checkbox(container, "자동 스크롤"));
    await click(button(container, "표시 일시중지"));
    await act(async () => {
      feed.enqueue(new TextEncoder().encode(line({ kind: "heartbeat", at: stamp(8) })));
    });
    await settle();
    expect(page.text()).toContain("최근 스트림 이벤트 시각");
    expect(page.text()).toContain("마지막 로그 시각");
    expect(container.querySelector(`time[datetime="${new Date(stamp(8)).toISOString()}"]`)).not.toBeNull();
    expect(container.querySelector(`time[datetime="${stamp(6)}"]`)).not.toBeNull();
    await act(async () => {
      feed.enqueue(new TextEncoder().encode(line(logRecord("live", stamp(9), "[stderr] ERROR held line")) +
        line(endRecord("complete"))));
      feed.close();
    });
    await settle();
    expect(page.text()).not.toContain("held line");
    expect(page.text()).toContain("표시를 멈춘 뒤 받은 기록 1개");
    await click(button(container, "표시 재개"));
    expect(page.text()).toContain("held line");
    expect(page.text()).toContain("새로 받은 기록 1개");
    expect(page.calls).toHaveLength(3);
    expect(page.calls.filter(wantsStream)).toHaveLength(1);
  });

  it("retains the same visible row on FIFO eviction and simultaneous prepend and append, and honors an explicit opt-out", async () => {
    const rows = pageItems({
      items: Array.from({ length: 9 }, (_, index) => logRecord("row" + index, stamp(index), "row " + index)),
      truncated: false,
    });
    let publish!: (view: LogWindow) => void;
    function Window() {
      const [view, setView] = useState<LogWindow>({ items: rows.slice(0, 6), received: 0, dropped: 0 });
      publish = setView;
      return <LogViewer view={view} paused={false} pending={0} active dropped={view.dropped} togglePause={() => undefined} />;
    }
    const { container, text } = await renderPage(<Window />, { routes: {} });
    const region = container.querySelector<HTMLElement>('[role="region"]')!;
    const list = region.querySelector("ol")!;
    let top = 0;
    Object.defineProperties(region, {
      clientHeight: { get: () => 80 },
      scrollHeight: { get: () => list.children.length * 40 },
      scrollTop: { get: () => top, set: (value: number) => { top = Math.max(0, Math.min(value, region.scrollHeight - 80)); } },
    });
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const index = [...list.children].indexOf(this);
      return new DOMRect(0, index < 0 ? 0 : index * 40 - top, 200, index < 0 ? 80 : 40);
    });
    const automatic = checkbox(container, "자동 스크롤");
    expect(automatic.checked).toBe(true);
    await act(async () => {
      region.scrollTop = 90;
      region.dispatchEvent(new Event("scroll"));
    });
    expect(automatic.checked).toBe(false);
    await act(async () => publish({ items: rows.slice(1, 7), dropped: 1, received: 1 }));
    expect(region.scrollTop).toBe(50);
    expect(text()).toContain("새로 받은 기록 1개");
    await act(async () => publish({ items: rows.slice(0, 8), dropped: 1, received: 2 }));
    expect(region.scrollTop).toBe(90);
    expect(automatic.checked).toBe(false);
    await click(button(container, "맨 아래로"));
    expect(automatic.checked).toBe(true);
    expect(region.scrollTop).toBe(240);
    await click(automatic);
    await act(async () => { region.dispatchEvent(new Event("scroll")); });
    await act(async () => publish({ items: rows, dropped: 1, received: 3 }));
    expect(region.scrollTop).toBe(240);
    expect(automatic.checked).toBe(false);
    await click(automatic);
    expect(region.scrollTop).toBe(280);
    expect(text()).not.toContain("새로 받은 기록");
  });
});

describe("SC-06 scope and recovery", () => {
  it("does not request any logs when the returned app belongs to another environment", async () => {
    const app = appWithServices();
    app.metadata.environment = "00000000-0000-4000-8000-000000000001";
    const page = await renderPage(<LogsPage params={SCOPE} query={{}} />, {
      routes: { [APP]: json(app), [LOGS]: json(sample()) },
    });
    expect(page.text()).toContain("API 계약");
    expect(page.text()).not.toContain("also failed");
    expect(page.calls).toHaveLength(1);
  });

  it("stops automatic reloads after a second expired connection, even though the stream was remounted", async () => {
    const page = await load((request) => wantsStream(request) ? problem(410, "E-STREAM-001") : json(sample()));
    await click(page.container.querySelector("input[role=switch]")!);
    await settle();
    expect(page.calls.filter(wantsStream)).toHaveLength(2);
    expect(page.calls.filter((r) => r.path.endsWith("/logs"))).toHaveLength(4);
    expect(page.text()).toContain("410");
    expect(page.text()).toContain("위치가 만료");
  });

  it("removes the rendered window on revocation and does not revive it by toggling Follow", async () => {
    const page = await load((request) => wantsStream(request) ? ndjson([line(endRecord("revoked"))]) : json(sample()));
    const follow = page.container.querySelector("input[role=switch]")!;
    expect(page.text()).toContain("also failed");
    await click(follow);
    expect(page.container.querySelector('[role="region"]')).toBeNull();
    expect(page.text()).toContain("revoked");
    await click(follow);
    await click(follow);
    expect(page.text()).not.toContain("also failed");
    expect(page.calls.filter(wantsStream)).toHaveLength(1);
  });

  it("clears even a paused view on a failed authorization recheck and on a rejected next page", async () => {
    let release!: (value: Response) => void;
    const page = await load((request) => wantsStream(request)
      ? new Promise<Response>((resolve) => { release = resolve; }) : json(sample()));
    await click(page.container.querySelector("input[role=switch]")!);
    await click(button(page.container, "표시 일시중지"));
    await act(async () => release(problem(403, "E-AUTH-002")));
    await settle();
    expect(page.text()).not.toContain("User.*");
    expect(page.text()).toContain("E-AUTH-002");
    const next = await load((request) => request.url.includes("cursor=page")
      ? problem(404, "E-RES-001") : json({ ...sample(), truncated: true, cursor: "page" }));
    await click(button(next.container, "다음 로그 더 보기"));
    expect(next.text()).not.toContain("User.*");
    expect(next.text()).toContain("E-RES-001");
    expect(next.text()).toContain("화면을 비웠습니다");
  });
});
