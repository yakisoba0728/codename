import { act, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useAppContext, AppContext } from "@/app/AppContext";
import { I18nProvider } from "@/i18n/I18nProvider";
import { json, problem, type Reply } from "../../../test/fake-fetch";
import { org, ORG_ID, serverWith } from "../../../test/fixtures";
import { click, renderPage, typeInto } from "../../../test/render";
import { OverviewPage } from "./OverviewPage";
import { POLL_MS, canWatch } from "./watchServers";

const SERVERS = `GET /api/v1/organizations/${ORG_ID}/servers`;
const CLUSTERS = `GET /api/v1/organizations/${ORG_ID}/clusters`;
const OPS = "GET /api/v1/operations";
const routes = (servers: Reply) => ({ [SERVERS]: servers, [CLUSTERS]: json({ items: [] }), [OPS]: json({ items: [] }) });
const row = (name: string, cpu: number, at = Date.now()) => serverWith(name, name, "Ready", {
  metrics: { observedAt: new Date(at).toISOString(), cpuMillicores: cpu, memoryBytes: 0, diskBytes: 2 * 1024 ** 3 },
});
const button = (el: HTMLElement, text: string) =>
  [...el.querySelectorAll("button")].find((b) => b.textContent?.includes(text))!;
const advance = async (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
const overview = <OverviewPage params={{}} query={{}} />;

afterEach(() => { vi.useRealTimers(); });

describe("SC-01 monitoring", () => {
  it("surfaces highest recent usage, missing measurements and server links without extra reads", async () => {
    const partial = row("worker", 0);
    delete partial.status.metrics?.diskBytes;
    const old = row("older", 9000, Date.now() - 40_000);
    const page = await renderPage(overview, {
      routes: routes(json({ items: [row("edge", 700), partial, old, serverWith("offline", "offline", "Lost")] })),
    });
    const panel = [...page.container.querySelectorAll("h3")].find((h) => h.textContent === "서버 자원 사용량")!.closest("section")!;
    expect(button(panel, "CPU · 최고 사용량").textContent).toContain("700medge");
    expect(panel.textContent).toContain("이전 관측");
    expect(panel.textContent).toContain("일부 누락");
    expect(panel.textContent).toContain("관측 없음");
    expect(panel.textContent).toContain("0 B");
    expect(panel.textContent).toContain("2 GiB");
    expect(panel.querySelector("li a")?.getAttribute("href")).toBe(`#/orgs/${ORG_ID}/servers/edge`);
    await click(button(panel, "누락·지연"));
    expect(panel.querySelectorAll("li")).toHaveLength(3);
    await typeInto(panel.querySelector("input[type=search]")!, "worker ready");
    expect(panel.querySelectorAll("li")).toHaveLength(1);
    expect(button(panel, "CPU · 최고 사용량").textContent).toContain("0mworker");
    expect(button(panel, "디스크 · 최고 사용량").textContent).toContain("최근 값 없음");
    await click(button(panel, "메모리 · 최고 사용량"));
    expect(button(panel, "메모리 · 최고 사용량").getAttribute("aria-pressed")).toBe("true");
    expect(page.calls).toHaveLength(4);
  });

  it("extends a manual series once per observed instant and discards it on a scope change", async () => {
    function Scope() {
      const value = useAppContext();
      const [other, setOther] = useState(false);
      return (
        <AppContext.Provider value={{ ...value, currentOrg: other ? org("elsewhere", "different") : value.currentOrg }}>
          <button type="button" onClick={() => setOther(true)}>Change scope</button>
          {overview}
        </AppContext.Provider>
      );
    }
    let at = Date.now() - 10_000;
    let cpu = 100;
    const page = await renderPage(<Scope />, { routes: routes(() => json({ items: [row("web", cpu, at)] })) });
    await click(button(page.container, "새로 고침"));
    expect(page.container.querySelector("details")).toBeNull();
    cpu = 230;
    at += 9000;
    await click(button(page.container, "새로 고침"));
    expect(page.text()).toContain("관측값 2개 보기");
    expect(page.text()).toContain("+130m");
    expect(page.container.querySelectorAll('svg[viewBox="0 0 120 24"] circle')).toHaveLength(6);
    const select = page.container.querySelector("select")!;
    await act(async () => {
      select.value = "increase";
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(button(page.container, "CPU · 최대 증가량").textContent).toContain("+130mweb");
    expect(button(page.container, "디스크 · 최대 증가량").textContent).toContain("증가한 값 없음");
    await click(button(page.container, "Change scope"));
    expect(page.text()).toContain("230m");
    expect(page.text()).not.toContain("관측값 2개 보기");
  });

  it("ages a previously fresh value out of the comparison without making a request", async () => {
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"], shouldAdvanceTime: true });
    const page = await renderPage(<I18nProvider locale="en">{overview}</I18nProvider>, {
      routes: routes(json({ items: [row("api", 55)] })),
    });
    expect(button(page.container, "CPU · Highest usage").textContent).toContain("55mapi");
    await advance(31_000);
    expect(button(page.container, "CPU · Highest usage").textContent).toContain("No recent value");
    expect(page.text()).toContain("Last known");
    expect(page.calls).toHaveLength(4);
  });

  it("updates inventory and measurements together, ignores repeated observations and stops on demand", async () => {
    let reads = 0;
    const first = row("api", 30);
    const page = await renderPage(overview, {
      routes: routes(() => json({ items: ++reads <= 2 ? [first] : [row("api", 450), row("added", 10)] })),
    });
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"] });
    const toggle = page.container.querySelector<HTMLInputElement>("input[role=switch]")!;
    await act(async () => toggle.click());
    await advance(POLL_MS);
    expect(page.container.querySelector("details")).toBeNull();
    await advance(POLL_MS);
    expect(page.text()).toContain("2 / 2 Ready");
    expect(page.text()).toContain("관측값 2개 보기");
    expect(button(page.container, "CPU · 최고 사용량").textContent).toContain("450mapi");
    await act(async () => toggle.click());
    await advance(POLL_MS * 3);
    expect(reads).toBe(3);
    expect(page.calls.slice(4).map((request) => request.path)).toEqual([SERVERS.slice(4), SERVERS.slice(4)]);
  });

  it("polls only the chosen organization and only one server page, then stops on a partial list", async () => {
    const secondOrg = "other";
    const second = `GET /api/v1/organizations/${secondOrg}/servers`;
    const another = row("other-web", 800);
    another.metadata.org = secondOrg;
    let reads = 0;
    const page = await renderPage(overview, {
      context: { orgs: [org(ORG_ID, "one"), org(secondOrg, "two")] },
      routes: {
        ...routes(json({ items: [row("web", 120)] })),
        [second]: () => ++reads === 1 ? json({ items: [another] }) :
          json({ items: [another], nextPageToken: "never-follow-automatically" }),
        [`GET /api/v1/organizations/${secondOrg}/clusters`]: json({ items: [] }),
      },
    });
    const start = page.calls.length;
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"] });
    const [one, two] = page.container.querySelectorAll<HTMLInputElement>("input[role=switch]");
    await act(async () => one!.click());
    await act(async () => two!.click());
    expect(one?.checked).toBe(false);
    expect(two?.checked).toBe(true);
    await advance(POLL_MS - 1);
    expect(page.calls.length).toBe(start);
    await advance(POLL_MS * 3);
    expect(page.calls.slice(start).map((request) => request.path)).toEqual([second.slice(4)]);
    expect(page.text()).toContain("목록이 한 페이지를 넘거나 불완전");
    expect(page.container.querySelectorAll("input[role=switch]")).toHaveLength(1);
    expect(canWatch({ complete: true, items: Array.from({ length: 101 }, (_, i) => row(String(i), i)) })).toBe(false);
  });

  it("does not overlap, cancels on hide and drops old values after permission loss", async () => {
    let hidden = false;
    vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
    let reads = 0;
    let late!: (response: Response) => void;
    const page = await renderPage(overview, { routes: routes(() => {
      reads++;
      if (reads === 1) return json({ items: [row("web", 200)] });
      if (reads === 2) return new Promise<Response>((resolve) => { late = resolve; });
      return problem(403, "E-AUTH-002");
    }) });
    vi.useFakeTimers({ toFake: ["Date", "setTimeout", "clearTimeout"] });
    await act(async () => page.container.querySelector<HTMLInputElement>("input[role=switch]")!.click());
    await advance(POLL_MS * 3);
    expect(reads).toBe(2);
    hidden = true;
    await act(async () => { document.dispatchEvent(new Event("visibilitychange")); });
    expect(page.calls.at(-1)?.init.signal?.aborted).toBe(true);
    late(json({ items: [row("stale-response", 900)] }));
    await advance(POLL_MS * 2);
    expect(reads).toBe(2);
    expect(page.text()).not.toContain("stale-response");
    hidden = false;
    await act(async () => { document.dispatchEvent(new Event("visibilitychange")); });
    await advance(POLL_MS * 3);
    expect(reads).toBe(3);
    expect(page.text()).not.toContain("200m");
    expect(page.text()).toContain("E-AUTH-002");
  });
});
