import { describe, expect, it } from "vitest";
import { json, ndjson, problem, type Reply } from "../../../test/fake-fetch";
import {
  APP_ID,
  APP_PATH,
  ENV_ID,
  OP_ID,
  OP_PATH,
  ORG_ID,
  PLAN_ID,
  PROJECT_ID,
  RELEASE_NEW,
  REV_NEW,
  REV_OLD,
  appWithServices,
  endRecord,
  endpoint,
  gapRecord,
  line,
  logRecord,
  operation,
  progress,
  rolloutRelease,
  route,
  target,
} from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { OperationPage } from "./OperationPage";

// Built from pieces: the source check forbids a literal markup element in sources.
const HOSTILE = ["<", 'script>alert("x")</', "script> https://evil.example/login"].join("");
const ROUTES_PATH = `/api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/environments/${ENV_ID}/routes`;
const get = (path: string) => `GET ${path}`;

const history = [
  line(progress("o0000", "Queued", "2026-12-15T00:00:01Z", 0)),
  line(progress("o0001", "Resolve", "2026-12-15T00:00:20Z", 1)),
  line(progress("o0002", "Publish", "2026-12-15T00:01:00Z", 3)),
  line(logRecord("o0003", "2026-12-15T00:01:01Z", "이미지 게시 완료")),
  line(progress("o0004", "Shift", "2026-12-15T00:02:00Z", 6)),
  line(endRecord("complete")),
];

function running(extra: Record<string, Reply> = {}) {
  return {
    [get(OP_PATH)]: json(operation({ phase: "Shift", status: { step: 6, attempt: 1, releaseRef: RELEASE_NEW }, planRef: PLAN_ID })),
    [get(`${OP_PATH}/stream`)]: () => ndjson(history),
    [get(APP_PATH)]: json(appWithServices()),
    [get(`${APP_PATH}/releases/${RELEASE_NEW}`)]: json(
      rolloutRelease(
        [endpoint("00000000-0000-4000-8000-000000000a01", REV_NEW), endpoint("00000000-0000-4000-8000-000000000a02", REV_OLD, { ready: false })],
        [{ placementRef: "00000000-0000-4000-8000-000000000b01", activeRevision: REV_OLD, lastHealthyRevision: REV_OLD }],
      ),
    ),
    [get(ROUTES_PATH)]: json({ items: [route("api.hanbit.example", "Ready", "2026-12-15T00:03:00Z")] }),
    [get(`/api/v1/organizations/${ORG_ID}/targets`)]: json({ items: [target("00000000-0000-4000-8000-000000000a01", "seoul-app-01")] }),
    ...extra,
  };
}

describe("SC-05 operation", () => {
  it("preserves observation gaps and flags and never turns operation output into an action", async () => {
    const at = "2026-12-15T00:01:01Z";
    const output = line(logRecord("text", at, HOSTILE + " [REDACTED]", { truncated: true }));
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{ org: ORG_ID, phase: "active" }} />, {
      routes: running({
        [get(`${OP_PATH}/stream`)]: () => ndjson([line(gapRecord("gap", at, "spool-limit")), output, output, line(endRecord("complete"))]),
      }),
    });
    const logs = page.container.querySelector('[aria-label="작업 로그"][role="region"]') as HTMLElement;
    expect(logs.querySelectorAll("li")).toHaveLength(2);
    expect(logs.textContent).toContain("spool-limit");
    expect(logs.textContent).toContain("잘린 줄");
    expect(logs.textContent).toContain("가려진 값");
    expect(logs.textContent).toContain(HOSTILE);
    expect(logs.querySelector("a,script,button")).toBeNull();
    expect(page.container.querySelector("header a")?.getAttribute("href")).toBe(`#/operations?org=${ORG_ID}&phase=active`);
  });

  it("does not reuse a log-enabled cursor after a permission change", async () => {
    const requests: URL[] = [];
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(`${OP_PATH}/stream`)]: (request) => {
          requests.push(new URL(request.url, "http://ui.test"));
          if (requests.length === 1) return ndjson([line(logRecord("with-logs", "2026-12-15T00:01:01Z", "old output")), line(endRecord("deadline"))]);
          if (requests.length === 2) return problem(403, "E-AUTH-002");
          return ndjson([line(progress("step", "Shift", "2026-12-15T00:01:01Z")), line(endRecord("complete"))]);
        },
      }),
    });
    expect(requests).toHaveLength(3);
    expect(requests[1]?.searchParams.get("cursor")).toBe("with-logs");
    expect(requests[2]?.searchParams.has("includeLogs")).toBe(false);
    expect(requests[2]?.searchParams.has("cursor")).toBe(false);
    expect(page.text()).not.toContain("old output");
    expect(page.text()).toContain("작업 로그를 읽을 권한이 없어");
  });

  it("reports a failed final refresh without discarding the snapshot", async () => {
    let reads = 0;
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(OP_PATH)]: () => ++reads === 2 ? problem(503, "E-PLATFORM-002", "읽기 실패", { retryable: true }) : json(operation()),
      }),
    });
    expect(page.text()).toContain("deploy-api-r15");
    expect(page.text()).toContain("E-PLATFORM-002");
    await click([...page.container.querySelectorAll("button")].find((button) => button.textContent === "다시 시도")!);
    expect(page.text()).not.toContain("E-PLATFORM-002");
    expect(reads).toBe(3);
  });

  it("shows received, steps, targets, traffic, the URL evidence and the rollback path", async () => {
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, { routes: running() });
    const text = page.text();
    expect(text).toContain("deploy-api-r15");
    // steps follow the stream: Build was never recorded, so it is not applicable
    const steps = [...page.container.querySelectorAll("ol[aria-label='단계'] li")].map((li) => li.getAttribute("data-state"));
    expect(steps).toEqual(["done", "done", "skipped", "done", "skipped", "skipped", "current", "pending"]);
    expect(text).toContain("해당 없음");
    // targets and current traffic
    expect(text).toContain("1 / 2");
    expect(page.container.querySelectorAll("section")[2]?.textContent).toContain("새 리비전이 받는 대상");
    // an endpoint's target is named from one listTarget call; the one without a match keeps its UID
    expect(text).toContain("seoul-app-01");
    expect(page.container.querySelector('[title="00000000-0000-4000-8000-000000000a01"]')).not.toBeNull();
    expect(page.container.querySelector('[title="00000000-0000-4000-8000-000000000a02"]')).not.toBeNull();
    expect(page.calls.filter((c) => c.path.endsWith("/targets"))).toHaveLength(1);
    // the placement shows a neutral label and the UID
    expect(page.container.querySelector('[title="00000000-0000-4000-8000-000000000b01"]')).not.toBeNull();
    // the URL is plain text, never a link
    expect(text).toContain("api.hanbit.example");
    expect(page.container.querySelector('a[href*="api.hanbit.example"]')).toBeNull();
    expect(text).toContain("1 / 1 확인");
    // rollback path: command only
    expect(text).toContain(`codename operation wait ${OP_ID}`);
    // log line from the stream, as text
    expect(text).toContain("이미지 게시 완료");
    // neighbours: app (by name), change plan, release
    const hrefs = [...page.container.querySelectorAll("a")].map((a) => a.getAttribute("href"));
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`);
    expect(hrefs).toContain(`#/change-plans/${PLAN_ID}`);
    expect(hrefs).toContain(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}/releases/${RELEASE_NEW}`);
    // the stream asked for logs and nothing is a control that changes state
    expect(page.calls.find((c) => c.path.endsWith("/stream"))?.url).toContain("includeLogs=true");
    expect(page.calls.every((c) => c.method === "GET")).toBe(true);
  });

  it("shows failure evidence as text and omits rollback when no earlier revision was observed", async () => {
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(OP_PATH)]: json(
          operation({
            phase: "Failed",
            status: {
              failureClass: "user_build",
              conditions: [
                {
                  type: "BuildFailed",
                  status: "True",
                  reason: "ExitCode2",
                  message: HOSTILE,
                  lastTransitionTime: "2026-12-15T00:01:00Z",
                },
              ],
              problem: {
                type: "about:blank",
                title: "빌드 실패",
                status: 422,
                detail: "npm run build가 종료 코드 2로 끝났습니다.",
                instance: "/x",
                code: "E-BUILD-001",
                requestId: "00000000-0000-4000-8000-0000000000aa",
                retryable: false,
              },
            },
          }),
        ),
        [get(`${OP_PATH}/stream`)]: () => ndjson([line(progress("o0", "Queued", "t0")), line(progress("o1", "Build", "t1")), line(endRecord("complete"))]),
      }),
    });
    const text = page.text();
    expect(text).toContain("E-BUILD-001");
    expect(text).toContain("user_build");
    expect(text).toContain("npm run build가 종료 코드 2로 끝났습니다.");
    // hostile text stays text: no element, no link
    expect(text).toContain(HOSTILE);
    expect(page.container.querySelector("script")).toBeNull();
    expect(page.container.querySelector('a[href*="evil.example"]')).toBeNull();
    expect(text).not.toContain("codename release rollback");
    const states = [...page.container.querySelectorAll("ol[aria-label='단계'] li")].map((li) => li.getAttribute("data-state"));
    expect(states[2]).toBe("stopped");
  });

  it("explains a revoked stream with its reason and offers to reconnect", async () => {
    let opened = 0;
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(`${OP_PATH}/stream`)]: () => {
          opened++;
          return ndjson([line(progress("o0", "Queued", "t0")), line(endRecord("revoked"))]);
        },
      }),
    });
    expect(page.text()).toContain("서버가 진행 스트림을 닫았습니다");
    expect(page.text()).toContain("revoked");
    expect(opened).toBe(1);
    const reconnect = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 연결");
    await click(reconnect as HTMLButtonElement);
    expect(opened).toBe(2);
  });

  it("reloads from a fresh snapshot when the server no longer has the cursor", async () => {
    let streams = 0;
    let reads = 0;
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(OP_PATH)]: () => {
          reads++;
          return json(operation({ phase: "Shift", status: { step: 6, releaseRef: RELEASE_NEW } }));
        },
        [get(`${OP_PATH}/stream`)]: (request) => {
          streams++;
          // The first connection hits its deadline after a record; resuming with that cursor is refused.
          if (streams === 1) return ndjson([line(progress("o0000", "Queued", "t0")), line(endRecord("deadline"))]);
          if (request.url.includes("cursor=")) return problem(410, "E-STREAM-001", "커서가 보존 범위 밖입니다");
          return ndjson(history);
        },
      }),
    });
    expect(streams).toBe(3);
    expect(reads).toBeGreaterThanOrEqual(2);
    expect(page.text()).toContain("이미지 게시 완료");
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
  });

  it("falls back to the steps alone when the account may not read operation logs", async () => {
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(`${OP_PATH}/stream`)]: (request) =>
          request.url.includes("includeLogs=true") ? problem(403, "E-AUTH-002", "logs:read가 필요합니다") : ndjson(history.filter((l) => !l.includes('"log"'))),
      }),
    });
    expect(page.text()).toContain("작업 로그를 읽을 권한이 없어");
    expect(page.container.querySelector("ol[aria-label='단계'] li[data-state='current']")).not.toBeNull();
  });

  it("says a non-app operation has no targets or URL", async () => {
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({
        [get(OP_PATH)]: json(operation({ phase: "Queued", type: "serverAdd", subject: { kind: "Server", uid: "00000000-0000-4000-8000-000000000108" } })),
      }),
    });
    expect(page.text()).toContain("대상은 앱이 아니라 Server입니다");
    expect(page.text()).not.toContain("확인된 URL");
    expect(page.calls.find((call) => call.path.endsWith("/stream"))?.url).not.toContain("includeLogs");
  });

  it("shows the error code and retries when the operation cannot be read", async () => {
    let fail = true;
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({ [get(OP_PATH)]: () => (fail ? problem(404, "E-RES-001", "작업을 찾을 수 없습니다") : json(operation())) }),
    });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-RES-001");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 불러오기");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("deploy-api-r15");
  });

  it("renders a loading state first", async () => {
    const page = await renderPage(<OperationPage params={{ operation: OP_ID }} query={{}} />, {
      routes: running({ [get(OP_PATH)]: () => new Promise<Response>(() => undefined) }),
    });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
