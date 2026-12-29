import { act } from "react";
import { describe, expect, it } from "vitest";
import { json, ndjson, problem, type RecordedRequest } from "../../../test/fake-fetch";
import { APP_ID, APP_PATH, ENV_ID, ORG_ID, PROJECT_ID, appWithServices, endRecord, gapRecord, line, logRecord } from "../../../test/fixtures";
import { click, renderPage, settle, typeInto } from "../../../test/render";
import { MAX_ITEMS } from "./logs";
import { LogsPage } from "./LogsPage";

const LOGS = `GET ${APP_PATH}/logs`;
const params = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
// Built from pieces: the source check forbids a literal markup element in sources.
const HOSTILE = ["<", 'script>alert("x")</', "script> https://evil.example/login"].join("");
const base = "2026-12-15T00:00:";
const at = (s: number) => `${base}${String(s).padStart(2, "0")}Z`;

const wantsStream = (r: RecordedRequest) => (r.headers.accept ?? "").includes("x-ndjson");
const wait = (ms: number) => act(async () => void (await new Promise((resolve) => setTimeout(resolve, ms))));
const button = (page: { container: HTMLElement }, label: string) =>
  [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes(label)) as HTMLButtonElement;

function jsonPage(extra: Record<string, unknown> = {}) {
  return {
    items: [
      logRecord("L1", at(1), "GET /products 200", { service: "api" }),
      logRecord("L2", at(2), HOSTILE, { service: "api" }),
      logRecord("L3", at(3), "DATABASE_URL=postgres://admin:[REDACTED]@db/shop", { service: "worker" }),
      logRecord("L4", at(4), "FATAL heap out of memory\n    at a\n    at b", { service: "worker", truncated: true }),
    ],
    gaps: [gapRecord("L5", at(5), "retention")],
    cursor: "L5",
    truncated: false,
    ...extra,
  };
}

const routes = (logs: (r: RecordedRequest) => Response) => ({ [`GET ${APP_PATH}`]: json(appWithServices()), [LOGS]: logs });

describe("SC-06 logs", () => {
  it("searches loaded text literally without requests, hides no gaps and clears the search", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, { routes: routes(() => json(jsonPage())) });
    const calls = page.calls.length;
    const search = page.container.querySelector('input[type="search"]') as HTMLInputElement;
    await typeInto(search, "[redacted]");
    const region = page.container.querySelector('[role="region"]') as HTMLElement;
    expect(region.querySelectorAll("li")).toHaveLength(2);
    expect(region.textContent).toContain("DATABASE_URL");
    expect(region.textContent).toContain("retention");
    await typeInto(search, ".*");
    expect(region.textContent).toContain("조건에 맞는 로그가 없습니다");
    expect(region.textContent).toContain("retention");
    await click(button(page, "검색과 필터 지우기"));
    expect(region.querySelectorAll("li")).toHaveLength(5);
    expect(page.calls).toHaveLength(calls);
  });

  it("continues a truncated prefix with its own cursor and the same bounds, even at a timestamp tie", async () => {
    const page = await renderPage(<LogsPage params={params} query={{ service: "api" }} />, {
      routes: routes((request) => {
        const cursor = new URL(request.url, "http://ui.test").searchParams.get("cursor");
        const first = logRecord("L1", at(1), "first");
        return cursor === "page-one"
          ? json({ items: [first, logRecord("L2", at(1), "second")], truncated: false })
          : json({ items: [first], truncated: true, cursor: "page-one" });
      }),
    });
    await click(button(page, "다음 로그 더 보기"));
    const [first, second] = page.calls.filter((call) => call.path.endsWith("/logs")).map((call) => new URL(call.url, "http://ui.test"));
    expect(second?.searchParams.get("cursor")).toBe("page-one");
    second?.searchParams.delete("cursor");
    expect(second?.search).toBe(first?.search);
    const rows = [...page.container.querySelectorAll('[role="region"] li')];
    expect(rows.map((row) => row.textContent)).toEqual([expect.stringContaining("first"), expect.stringContaining("second")]);
    expect(button(page, "다음 로그 더 보기")).toBeUndefined();
  });

  it("does not loop on a stalled page, and keeps the previous rows readable", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes(() => json(jsonPage({ truncated: true }))),
    });
    await click(button(page, "다음 로그 더 보기"));
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("API 계약");
    expect(page.text()).toContain("GET /products");
    expect(page.calls.filter((call) => call.path.endsWith("/logs"))).toHaveLength(2);
  });

  it("pauses just the display, resumes without reconnecting, and preserves an initially empty range when Follow is off", async () => {
    let feed!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({ start(controller) { feed = controller; } });
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes((request) => wantsStream(request)
        ? new Response(body, { headers: { "content-type": "application/x-ndjson" } })
        : json({ items: [], truncated: false })),
    });
    const follow = page.container.querySelector('input[role="switch"]') as HTMLInputElement;
    await click(follow);
    await click(button(page, "표시 일시중지"));
    await act(async () => {
      const fresh = line(logRecord("new", at(10), "visible after resuming"));
      feed.enqueue(new TextEncoder().encode(fresh + fresh + line(endRecord("complete"))));
      feed.close();
    });
    await settle();
    expect(page.text()).not.toContain("visible after resuming");
    expect(page.text()).toContain("표시를 멈춘 뒤 받은 기록 1");
    await click(button(page, "표시 재개"));
    expect(page.text()).toContain("visible after resuming");
    await click(follow);
    expect(page.text()).toContain("visible after resuming");
    expect(page.calls.filter(wantsStream)).toHaveLength(1);
  });

  it("replaces an expired follow cursor with a new snapshot before reopening the stream", async () => {
    const order: string[] = [];
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes((request) => {
        if (!wantsStream(request)) {
          order.push("page");
          return json({ items: [], truncated: false });
        }
        order.push("stream");
        if (order.length === 2) return ndjson([line(logRecord("old", at(1), "expired line")), line(endRecord("deadline"))]);
        if (request.url.includes("cursor=old")) return problem(410, "E-STREAM-001");
        return ndjson([line(logRecord("new", at(2), "replacement line")), line(endRecord("complete"))]);
      }),
    });
    await click(page.container.querySelector('input[role="switch"]') as HTMLInputElement);
    await settle();
    expect(order).toEqual(["page", "stream", "stream", "page", "stream"]);
    expect(page.text()).toContain("replacement line");
    expect(page.text()).not.toContain("expired line");
    expect(page.text()).toContain("위치가 만료");
  });

  it("renders every line as text and marks truncated lines, gaps and redacted values", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, { routes: routes(() => json(jsonPage())) });
    const region = page.container.querySelector('[role="region"]') as HTMLElement;
    const text = region.textContent ?? "";
    expect(text).toContain(HOSTILE);
    expect(region.querySelector("script")).toBeNull();
    expect(region.querySelector("a")).toBeNull();
    expect(region.querySelectorAll('[data-source="app"]')).toHaveLength(4);
    expect(text).toContain("잘린 줄");
    expect(text).toContain("가려진 값 포함");
    expect(text).toContain("관측 공백");
    expect(text).toContain("retention");
    expect(page.text()).toContain("4줄");
    expect(page.text()).toContain("관측 공백 1곳");
    // time order: the gap (00:05) comes after the last line
    const rows = [...region.querySelectorAll("li")].map((li) => li.textContent ?? "");
    expect(rows[4]).toContain("관측 공백");
    // the page asked for a bounded window with a limit
    const url = new URL(page.calls.find((c) => c.path.endsWith("/logs"))?.url ?? "", "http://ui.test");
    expect(url.searchParams.get("limit")).toBe("200");
    expect(url.searchParams.get("from") && url.searchParams.get("until")).toBeTruthy();
    expect(url.searchParams.has("follow")).toBe(false);
  });

  it("folds a long line until asked to show it all", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes(() => json(jsonPage({ gaps: [], items: [logRecord("L1", at(1), Array.from({ length: 12 }, (_, i) => `frame ${i}`).join("\n"))] }))),
    });
    const toggle = button(page, "전체 보기");
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(page.container.querySelector(".line-clamp-6")).not.toBeNull();
    await click(toggle);
    expect(page.container.querySelector(".line-clamp-6")).toBeNull();
    expect(button(page, "접기").getAttribute("aria-expanded")).toBe("true");
  });

  it("loads older lines before the oldest one shown, and says when the range is exhausted", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes((request) => {
        const until = new URL(request.url, "http://ui.test").searchParams.get("until");
        if (until === at(10)) return json({ items: [logRecord("L0", at(9), "older line")], cursor: "L0", truncated: false });
        return json({ items: [logRecord("L1", at(10), "newest line")], cursor: "L1", truncated: true });
      }),
    });
    expect(page.text()).toContain("newest line");
    await click(button(page, "이전 로그 더 보기"));
    const region = page.container.querySelector('[role="region"]') as HTMLElement;
    expect([...region.querySelectorAll("li")].map((li) => li.textContent)).toEqual([
      expect.stringContaining("older line"),
      expect.stringContaining("newest line"),
    ]);
    expect(page.text()).toContain("처음까지 불러왔습니다");
    expect(button(page, "이전 로그 더 보기")).toBeUndefined();
  });

  it("filters by service and by time range", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, { routes: routes(() => json(jsonPage())) });
    const select = page.container.querySelector("select") as HTMLSelectElement;
    expect([...select.options].map((o) => o.value)).toEqual(["", "api", "worker"]);
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value")?.set?.call(select, "worker");
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await settle();
    expect(new URL(page.calls.at(-1)?.url ?? "", "http://ui.test").searchParams.get("service")).toBe("worker");

    const before = page.calls.length;
    await click(button(page, "최근 6시간"));
    const url = new URL(page.calls.at(-1)?.url ?? "", "http://ui.test");
    expect(page.calls.length).toBe(before + 1);
    expect(Date.parse(url.searchParams.get("until") ?? "") - Date.parse(url.searchParams.get("from") ?? "")).toBe(6 * 3600_000);
  });

  it("preselects the service from the URL only when the app declares it", async () => {
    const open = async (service: string) => {
      const page = await renderPage(<LogsPage params={params} query={{ service }} />, { routes: routes(() => json(jsonPage())) });
      const select = page.container.querySelector("select") as HTMLSelectElement;
      const sent = new URL(page.calls.filter((c) => c.path.endsWith("/logs")).at(-1)?.url ?? "", "http://ui.test").searchParams.get("service");
      return { select, sent, text: page.text() };
    };
    const known = await open("worker");
    expect(known.select.value).toBe("worker");
    expect(known.sent).toBe("worker");

    for (const bad of ["billing", "web;rm -rf /"]) {
      const ignored = await open(bad);
      expect(ignored.select.value).toBe("");
      expect(ignored.sent).toBeNull();
      expect(ignored.text).not.toContain(bad);
    }
  });

  it("refuses a custom range longer than a day", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, { routes: routes(() => json(jsonPage())) });
    await click(button(page, "직접 지정"));
    const [from, until] = [...page.container.querySelectorAll('input[type="datetime-local"]')] as HTMLInputElement[];
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set;
    await act(async () => {
      setter?.call(from, "2026-12-10T00:00");
      from?.dispatchEvent(new Event("input", { bubbles: true }));
      setter?.call(until, "2026-12-15T00:00");
      until?.dispatchEvent(new Event("input", { bubbles: true }));
    });
    const before = page.calls.length;
    await click(button(page, "범위 적용"));
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("24시간");
    expect(page.calls.length).toBe(before);
    // a past range cannot be followed
    await act(async () => {
      setter?.call(from, "2026-12-14T23:00");
      from?.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await click(button(page, "범위 적용"));
    expect((page.container.querySelector('input[role="switch"]') as HTMLInputElement).disabled).toBe(true);
  });

  it("follows new lines when asked, from the end of the range, and shows the end of the stream", async () => {
    const pageRequests: string[] = [];
    const streamRequests: string[] = [];
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes((request) => {
        if (!wantsStream(request)) {
          pageRequests.push(request.url);
          return json(jsonPage());
        }
        streamRequests.push(request.url);
        // A connection cap ends the first connection; the second carries on.
        return streamRequests.length === 1
          ? ndjson([line(logRecord("L6", at(6), "fresh line")), line(endRecord("deadline"))])
          : ndjson([line(logRecord("L7", at(7), "later line")), line(endRecord("complete"))]);
      }),
    });
    expect(streamRequests).toHaveLength(0);
    await click(page.container.querySelector('input[role="switch"]') as HTMLInputElement);
    await wait(150);
    expect(streamRequests).toHaveLength(2);
    const snapshot = new URL(pageRequests[0] ?? "", "http://ui.test");
    const [first, second] = streamRequests.map((u) => new URL(u, "http://ui.test"));
    // The server binds a cursor to its request: a JSON page's cursor never goes into a follow request, and the
    // resumed connection repeats the first one's query with the stream's own cursor.
    expect(first?.searchParams.get("follow")).toBe("true");
    expect(first?.searchParams.get("from")).toBe(snapshot.searchParams.get("until"));
    expect(first?.searchParams.has("cursor")).toBe(false);
    expect(second?.searchParams.get("cursor")).toBe("L6");
    expect(second?.searchParams.get("from")).toBe(first?.searchParams.get("from"));
    expect(second?.searchParams.get("follow")).toBe("true");
    expect(page.text()).toContain("fresh line");
    expect(page.text()).toContain("later line");
    expect(page.text()).toContain("스트림 종료");
  });

  it("explains a revoked stream", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes((request) => (wantsStream(request) ? ndjson([line(endRecord("revoked"))]) : json(jsonPage()))),
    });
    await click(page.container.querySelector('input[role="switch"]') as HTMLInputElement);
    expect(page.text()).toContain("서버가 로그 스트림을 닫았습니다");
    expect(page.text()).toContain("revoked");
  });

  it("keeps the DOM bounded while following", async () => {
    const lines = Array.from({ length: MAX_ITEMS + 150 }, (_, i) => line(logRecord(`N${i}`, at(10), `line ${i}`)));
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes((request) =>
        wantsStream(request) ? ndjson([...lines, line(endRecord("complete"))]) : json(jsonPage({ gaps: [], truncated: true })),
      ),
    });
    await click(page.container.querySelector('input[role="switch"]') as HTMLInputElement);
    await wait(250);
    const rows = page.container.querySelectorAll('[role="region"] li');
    expect(rows.length).toBe(MAX_ITEMS);
    expect(page.text()).toContain(`line ${MAX_ITEMS + 149}`);
    expect(page.text()).toContain("오래된");
    // at the cap, "load older" gives way to the note
    expect(button(page, "이전 로그 더 보기")).toBeUndefined();
    expect(page.text()).toContain("최대 1,000줄");
  });

  it("points an empty range at widening it, and an app that cannot be read at the error", async () => {
    const empty = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes(() => json({ items: [], truncated: false })),
    });
    expect(empty.text()).toContain("이 범위에는 로그가 없습니다");

    let fail = true;
    const failed = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: {
        [`GET ${APP_PATH}`]: () => (fail ? problem(404, "E-RES-001", "앱을 찾을 수 없습니다") : json(appWithServices())),
        [LOGS]: () => json(jsonPage()),
      },
    });
    expect(failed.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    fail = false;
    await click(button(failed, "다시 불러오기"));
    expect(failed.container.querySelector('[role="alert"]')).toBeNull();
  });

  it("shows a problem from the log request with its code and retries", async () => {
    let fail = true;
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: routes(() => (fail ? problem(503, "E-PLATFORM-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json(jsonPage()))),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-PLATFORM-002");
    // the controls stay while the lines are unavailable
    expect(page.container.querySelector("select")).not.toBeNull();
    fail = false;
    await click(button(page, "다시 시도"));
    expect(page.text()).toContain("GET /products 200");
  });

  it("renders a loading state first", async () => {
    const page = await renderPage(<LogsPage params={params} query={{}} />, {
      routes: { [`GET ${APP_PATH}`]: () => new Promise<Response>(() => undefined), [LOGS]: () => json(jsonPage()) },
    });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
