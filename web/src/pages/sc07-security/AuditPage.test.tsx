import { act } from "react";
import { describe, expect, it } from "vitest";
import type { AuditEntry } from "@/api/types";
import { json, problem } from "../../../test/fake-fetch";
import { auditEntry, ORG_ID } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { AuditPage } from "./AuditPage";

const AUDIT = `GET /api/v1/organizations/${ORG_ID}/audit`;
const U = (kind: string, n: number) => `00000000-0000-4000-8000-00000000${kind}${n.toString(16).padStart(3, "0")}`;
const HOSTILE = `<img src=x onerror="alert(1)">`;

const entry = (n: number, rest: Partial<AuditEntry> = {}): AuditEntry =>
  auditEntry(U("f", n), `2026-12-14T0${n % 10}:00:00Z`, { requestId: U("e", n), actorRef: U("a", 1), ...rest });

const render = (routes: Parameters<typeof renderPage>[1]["routes"], query: Record<string, string> = {}) =>
  renderPage(<AuditPage params={{ org: ORG_ID }} query={query} />, { routes });

describe("SC-07 audit log", () => {
  it("lists entries with actor, action, target, result, time and request ID", async () => {
    const op = "00000000-0000-4000-8000-000000000801";
    const page = await render({
      [AUDIT]: json({
        items: [
          entry(1, { action: "applyChangePlan", subjectRef: { kind: "Operation", uid: op }, planRef: U("9", 1) }),
          entry(2, { action: "startLogin", result: "failed", actorRef: undefined, code: "E-AUTH-001", count: 12 }),
          entry(3, { action: "approveApproval", result: "denied", subjectRef: { kind: "Route", uid: U("f", 9) } }),
        ],
      }),
    });
    const rows = [...page.container.querySelectorAll("tbody tr")];
    expect(rows).toHaveLength(3);
    expect(rows[0]?.textContent).toContain("applyChangePlan");
    expect(rows[0]?.textContent).toContain("Operation");
    expect(rows[0]?.textContent).toContain("completed");
    expect(rows[0]?.textContent).toContain(U("e", 1).slice(0, 8));
    const hrefs = [...(rows[0]?.querySelectorAll("a") ?? [])].map((a) => a.getAttribute("href"));
    expect(hrefs).toContain(`#/operations/${op}`);
    expect(hrefs).toContain(`#/change-plans/${U("9", 1)}`);
    expect(rows[1]?.textContent).toContain("행위자 없음");
    expect(rows[1]?.textContent).toContain("failed");
    expect(rows[1]?.textContent).toContain("E-AUTH-001");
    expect(rows[1]?.textContent).toContain("인증 실패 12건 요약");
    expect(rows[2]?.textContent).toContain("denied");
    // a route has no screen: the subject is text, not a link
    expect(rows[2]?.querySelector("a")).toBeNull();
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
  });

  it("renders untrusted strings as plain text, never as markup", async () => {
    const page = await render({
      [AUDIT]: json({ items: [entry(1, { action: HOSTILE, toolName: `<${"scr" + "ipt"}>alert(1)</${"scr" + "ipt"}>`, pathIds: { appId: "https://evil.example/<b>" } })] }),
    });
    expect(page.container.querySelector("img")).toBeNull();
    expect(page.container.querySelector("script")).toBeNull();
    expect(page.container.querySelector("tbody b")).toBeNull();
    expect(page.text()).toContain(HOSTILE);
    expect(page.container.querySelector('tbody a[href*="evil"]')).toBeNull();
  });

  it("sends the filters from the query to the API", async () => {
    const page = await render(
      { [AUDIT]: json({ items: [entry(1)] }) },
      { action: "createToken", from: "2026-12-01", until: "2026-12-31" },
    );
    const url = new URL(page.calls[0]!.url, "http://ui.test");
    expect(url.searchParams.get("action")).toBe("createToken");
    expect(url.searchParams.get("from")).toBe("2026-12-01T00:00:00Z");
    expect(url.searchParams.get("until")).toBe("2027-01-01T00:00:00Z");
    expect(page.text()).toContain("조건 지우기");
    expect(page.text()).toContain("codename audit list");
    expect(page.text()).toContain("--action createToken --from 2026-12-01T00:00:00Z --until 2027-01-01T00:00:00Z");
  });

  it("ignores a timestamp without an offset instead of sending it to the API", async () => {
    const page = await render({ [AUDIT]: json({ items: [entry(1)] }) }, { from: "2026-12-01T09:00" });
    expect(new URL(page.calls[0]!.url, "http://ui.test").searchParams.has("from")).toBe(false);
    expect(page.container.querySelector("tbody tr")).not.toBeNull();
  });

  it("shows a full timestamp filter in the form as read-only text", async () => {
    const page = await render({ [AUDIT]: json({ items: [entry(1)] }) }, { from: "2026-12-01T00:00:00Z" });
    const input = page.container.querySelector<HTMLInputElement>('input[name="from"]');
    expect(input?.value).toBe("2026-12-01T00:00:00Z");
    expect(input?.readOnly).toBe(true);
    expect(page.container.querySelector('input[name="until"]')?.getAttribute("type")).toBe("date");
  });

  it("cancels a pending load more when the page goes away", async () => {
    let signal: AbortSignal | undefined;
    const page = await render({
      [AUDIT]: (request) => {
        if (!new URL(request.url, "http://ui.test").searchParams.has("pageToken")) return json({ items: [entry(1)], nextPageToken: "next-1" });
        signal = request.init.signal ?? undefined;
        return new Promise<Response>(() => undefined);
      },
    });
    const more = [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("더 보기"))!;
    await click(more);
    expect(signal?.aborted).toBe(false);
    await act(async () => page.root.unmount());
    expect(signal?.aborted).toBe(true);
    expect(page.text()).not.toContain("다음 항목을 불러오지 못했습니다");
  });

  it("loads more entries with the page token and stops at the end", async () => {
    const page = await render({
      [AUDIT]: (request) => {
        const token = new URL(request.url, "http://ui.test").searchParams.get("pageToken");
        return token ? json({ items: [entry(3), entry(4)] }) : json({ items: [entry(1), entry(2)], nextPageToken: "next-1" });
      },
    });
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(2);
    const more = [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("더 보기"));
    expect(more).toBeDefined();
    await click(more!);
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(4);
    expect(page.calls.at(-1)?.url).toContain("pageToken=next-1");
    expect([...page.container.querySelectorAll("button")].some((b) => b.textContent?.includes("더 보기"))).toBe(false);
    expect(page.text()).toContain("마지막 항목입니다");
  });

  it("keeps the loaded entries and offers a retry when load more fails", async () => {
    let second = 0;
    const page = await render({
      [AUDIT]: (request) => {
        const token = new URL(request.url, "http://ui.test").searchParams.get("pageToken");
        if (!token) return json({ items: [entry(1)], nextPageToken: "next-1" });
        return ++second === 1 ? problem(503, "E-PLATFORM-002", undefined, { retryable: true }) : json({ items: [entry(2)] });
      },
    });
    const more = () => [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("더 보기"))!;
    await click(more());
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(1);
    expect(page.text()).toContain("다음 항목을 불러오지 못했습니다");
    await click(more());
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(2);
  });

  it("explains an empty log and an empty filtered log", async () => {
    const plain = await render({ [AUDIT]: json({ items: [] }) });
    expect(plain.text()).toContain("감사 기록이 없습니다");
    expect(plain.container.querySelector("table")).toBeNull();
    const filtered = await render({ [AUDIT]: json({ items: [] }) }, { action: "listAudit" });
    expect(filtered.text()).toContain("조건에 맞는 감사 항목이 없습니다");
    expect(filtered.text()).toContain("--action listAudit");
  });

  it("shows an error with its code and retries", async () => {
    let calls = 0;
    const page = await render({ [AUDIT]: () => (++calls === 1 ? problem(403, "E-AUTHZ-001", "forbidden") : json({ items: [entry(1)] })) });
    expect(page.text()).toContain("E-AUTHZ-001");
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("다시 불러오기"));
    await click(retry!);
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(1);
  });
});
