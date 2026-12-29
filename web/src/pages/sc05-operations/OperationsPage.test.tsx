import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { APP_ID, ENV_ID, ORG_ID, OP_ID, PROJECT_ID, operation } from "../../../test/fixtures";
import { click, renderPage, typeInto } from "../../../test/render";
import { OperationsPage } from "./OperationsPage";

const LIST = "GET /api/v1/operations";

describe("SC-05 operation list", () => {
  it("searches a deduplicated list without extra reads and keeps route filters when opening a result", async () => {
    const first = operation({ phase: "Failed", status: { failureClass: "user_build" } });
    const page = await renderPage(<OperationsPage params={{}} query={{ phase: "attention", org: ORG_ID }} />, {
      routes: {
        [LIST]: (request) => request.url.includes("pageToken=")
          ? json({ items: [first, operation({ uid: "second", phase: "Held", type: "rollback" })] })
          : json({ items: [first], nextPageToken: "p2" }),
      },
    });
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(2);
    const search = page.container.querySelector('input[type="search"]') as HTMLInputElement;
    await typeInto(search, "FAILED user_build");
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(1);
    expect(page.container.querySelector("tbody a")?.getAttribute("href")).toBe(`#/operations/${OP_ID}?org=${ORG_ID}&phase=attention`);
    await typeInto(search, "other");
    expect(page.text()).toContain("조건에 맞는 작업이 없습니다");
    await click([...page.container.querySelectorAll("button")].find((button) => button.textContent === "검색과 종류 초기화")!);
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(2);
    expect(page.calls).toHaveLength(2);
  });

  it("shows phase, kind, target and timing, and links each row to the operation and its app", async () => {
    const page = await renderPage(<OperationsPage params={{}} query={{}} />, {
      routes: {
        [LIST]: json({
          items: [
            operation({ phase: "Shift", name: "deploy-api-r15" }),
            operation({ uid: "00000000-0000-4000-8000-000000000802", name: "deploy-web-r12", phase: "Failed" }),
          ],
        }),
      },
    });
    const rows = page.container.querySelectorAll("tbody tr");
    expect(rows).toHaveLength(2);
    expect(rows[0]?.textContent).toContain("deploy-api-r15");
    expect(rows[0]?.textContent).toContain("Shift");
    expect(rows[0]?.textContent).toContain("deploy");
    expect(rows[0]?.textContent).toContain("Application");
    const hrefs = [...(rows[0]?.querySelectorAll("a") ?? [])].map((a) => a.getAttribute("href"));
    expect(hrefs).toContain(`#/operations/${OP_ID}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`);
    expect(rows[1]?.textContent).toContain("Failed");
    expect(page.container.querySelector("th[scope=col]")).not.toBeNull();
  });

  it("sends the org and app query values and the phase group as filters", async () => {
    const page = await renderPage(<OperationsPage params={{}} query={{ org: ORG_ID, app: APP_ID, phase: "attention" }} />, {
      routes: { [LIST]: json({ items: [operation({ phase: "Failed" })] }) },
    });
    const url = new URL(page.calls[0]?.url ?? "", "http://ui.test");
    expect(url.searchParams.get("organizationRef")).toBe(ORG_ID);
    expect(url.searchParams.get("applicationRef")).toBe(APP_ID);
    expect(url.searchParams.getAll("phase")).toEqual(["Failed", "PartiallyApplied", "Held"]);
    // The chips are links that keep the other filters.
    const current = page.container.querySelector('a[aria-current="true"]');
    expect(current?.textContent).toBe("실패·보류");
    const all = [...page.container.querySelectorAll("nav a")].find((a) => a.textContent === "전체");
    expect(all?.getAttribute("href")).toBe(`#/operations?org=${ORG_ID}&app=${APP_ID}`);
  });

  it("says so when nothing was accepted, and when a filter matches nothing", async () => {
    const empty = await renderPage(<OperationsPage params={{}} query={{}} />, { routes: { [LIST]: json({ items: [] }) } });
    expect(empty.text()).toContain("접수한 작업이 없습니다");
    expect(empty.text()).toContain("codename app deploy");
    expect(empty.container.querySelector("table")).toBeNull();

    const filtered = await renderPage(<OperationsPage params={{}} query={{ phase: "succeeded" }} />, {
      routes: { [LIST]: json({ items: [] }) },
    });
    expect(filtered.text()).toContain("조건에 맞는 작업이 없습니다");
  });

  it("notes that the list is partial when more pages exist than are read", async () => {
    let index = 0;
    const page = await renderPage(<OperationsPage params={{}} query={{}} />, {
      routes: {
        [LIST]: () => {
          index++;
          return json({ items: [operation({ uid: `00000000-0000-4000-8000-00000000080${index}` })], nextPageToken: `page-${index}` });
        },
      },
    });
    expect(page.calls).toHaveLength(4);
    expect(page.text()).toContain("최근 4개만 보입니다");
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await renderPage(<OperationsPage params={{}} query={{}} />, {
      routes: { [LIST]: () => (fail ? problem(503, "E-PLATFORM-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })) },
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-PLATFORM-002");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
  });

  it("renders a loading state first", async () => {
    const page = await renderPage(<OperationsPage params={{}} query={{}} />, {
      routes: { [LIST]: () => new Promise<Response>(() => undefined) },
    });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
