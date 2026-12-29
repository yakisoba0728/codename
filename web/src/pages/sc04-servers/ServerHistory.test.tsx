import { act } from "react";
import { describe, expect, it } from "vitest";
import { I18nProvider } from "@/i18n/I18nProvider";
import { json, problem, type Reply } from "../../../test/fake-fetch";
import { ORG_ID, serverWith } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { ServerPage } from "./ServerPage";
import { historyBuckets, measurement, series, type History } from "./metricWindow";

const id = "00000000-0000-4000-8000-000000000104";
const route = `GET /api/v1/organizations/${ORG_ID}/servers/${id}`;
const flags = { sessionChanged: false, previousSession: false, hadGap: false, clockAnomaly: false };
const one = {
  ...flags, minute: "2026-01-01T23:01:00Z", previousSession: true,
  sample: { observedAt: "2026-01-01T23:01:22Z", cpuMillicores: 1500, diskBytes: 2 ** 30 },
};
const latest = {
  ...flags, minute: "2026-01-01T23:58:00Z", hadGap: true, sessionChanged: true,
  sample: { observedAt: "2026-01-01T23:58:50Z", cpuMillicores: 0, memoryBytes: 2 ** 34, networkRxBytes: 0, networkTxBytes: 1024 },
};
const history: History = {
  windowEnd: "2026-01-02T00:01:00Z",
  lastObservedAt: latest.sample.observedAt,
  points: [
    one,
    latest,
    { ...flags, minute: "2026-01-01T23:59:00Z", hadGap: true, clockAnomaly: true },
  ],
};

function render(reply: Reply, locale: "ko" | "en" = "ko") {
  return renderPage(
    <I18nProvider locale={locale}>
      <ServerPage params={{ org: ORG_ID, server: id }} query={{}} />
    </I18nProvider>,
    { routes: { [route]: reply } },
  );
}

describe("server metric windows", () => {
  it("uses server minutes across midnight and preserves measured zero, partial readings and absent buckets", () => {
    const buckets = historyBuckets(history, 60)!;
    expect(buckets).toHaveLength(60);
    expect(buckets[0]?.point).toEqual(one);
    expect(buckets[57]?.point).toEqual(latest);
    expect(buckets[58]?.point?.clockAnomaly).toBe(true);
    expect(buckets[59]?.point).toBeUndefined();
    expect(series(buckets, "cpuMillicores")).toMatchObject({ count: 2, last: 0, max: 1500 });
    expect(series(buckets, "diskBytes")).toMatchObject({ count: 1, last: 2 ** 30 });
    const recent = historyBuckets(history, 15)!;
    expect(series(recent, "cpuMillicores")).toMatchObject({ count: 1, last: 0, max: 0 });
    expect(series(recent, "diskBytes")).toMatchObject({ count: 0, last: undefined, max: undefined });
    expect(measurement(0)).toBe(0);
    for (const value of [null, undefined, "0", -2, 2 ** 53, NaN, Infinity, 0.5]) expect(measurement(value)).toBeUndefined();
  });

  it("rejects unbounded, ambiguous, out-of-order and malformed windows", () => {
    for (const points of [
      [one, one], [latest, one], Array(61).fill(one),
      [{ ...one, minute: history.windowEnd }],
      [{ ...one, minute: "2026-01-01T23:00:00Z" }],
      [{ ...one, minute: "2026-01-01T23:01:01Z" }],
      [{ ...one, sample: { observedAt: latest.sample.observedAt, memoryBytes: 3 } }],
      [{ ...one, sample: { observedAt: one.sample.observedAt, memoryBytes: -1 } }],
      [{ ...one, sessionChanged: "yes" }], [null],
    ]) {
      expect(historyBuckets({ ...history, points } as History, 60)).toBeUndefined();
    }
    expect(historyBuckets({ ...history, windowEnd: "later" }, 60)).toBeUndefined();
    expect(historyBuckets({ ...history, windowEnd: "2026-01-02T00:01:00" }, 60)).toBeUndefined();
    expect(historyBuckets({ ...history, lastObservedAt: "2026-01-02T00:01:05Z" }, 60)).toBeUndefined();
  });
});

describe("SC-04 resource history", () => {
  it("shows history when disconnected and changes the range without further reads", async () => {
    const page = await render(json(serverWith(id, "seoul", "Lost", { metricsHistory: history })));
    expect(page.calls).toHaveLength(1);
    expect(page.calls[0]!.url).toContain("includeMetricsHistory=true");
    for (const text of ["자원 사용 추이", "현재 유효한 자원 표본이 없습니다", "관측한 분 2/60", "관측 공백 58", "일부 누락 1",
      "시계 이상 1", "세션 전환 1", "1500m", "16 GiB", "1 GiB"]) expect(page.text()).toContain(text);
    const { container } = page;
    expect(container.querySelectorAll("figure")).toHaveLength(3);
    expect(container.querySelectorAll("figure svg g")).toHaveLength(180);
    expect(container.querySelector("figure rect[height='2']")).not.toBeNull();
    expect(container.querySelector("figure path[stroke-dasharray]")).not.toBeNull();
    const details = container.querySelector<HTMLDetailsElement>("details:has(> summary)")!;
    expect(details.textContent).toContain("분별 관측값");
    expect(details.querySelector("table")).toBeNull();
    await act(async () => {
      details.open = true;
      details.dispatchEvent(new Event("toggle"));
    });
    expect(details.querySelectorAll("tbody tr")).toHaveLength(60);
    expect(details.querySelector("tbody tr")?.textContent).toContain("불명");
    expect(details.querySelector("tbody tr:last-child")?.textContent).toContain("이전 세션");
    for (const text of ["네트워크 누적 수신", "0 B", "1 KiB", "0m", "시계 이상"]) expect(details.textContent).toContain(text);
    const ranges = container.querySelectorAll('[role="group"][aria-label="조회 기간"] button');
    expect(ranges[2]?.getAttribute("aria-pressed")).toBe("true");
    await click(ranges[1]!);
    expect(details.querySelectorAll("tbody tr")).toHaveLength(30);
    await click(ranges[0]!);
    expect(ranges[0]?.getAttribute("aria-pressed")).toBe("true");
    expect(details.querySelectorAll("tbody tr")).toHaveLength(15);
    expect(page.text()).toContain("관측한 분 1/15");
    expect(page.text()).not.toContain("1500m");
    expect(page.calls).toHaveLength(1);
  });

  it("distinguishes a live reading from an empty, expired, or malformed history in English", async () => {
    const live = await render(json(serverWith(id, "seoul", "Ready", { metrics: latest.sample, metricsHistory: history })), "en");
    for (const text of ["Resource history", "Last observation", "Clock anomaly", "Total network received", "16 GiB", "1 KiB"]) {
      expect(live.text()).toContain(text);
    }
    const empty = { windowEnd: history.windowEnd, points: [] };
    for (const [data, expected] of [
      [empty, "No valid samples yet"],
      [{ ...empty, lastObservedAt: "2025-08-01T20:00:00Z" }, "No samples in this time range"],
      [{ ...history, points: [latest, latest] }, "Could not verify the observation window"],
    ] satisfies [History, string][]) {
      const page = await render(json(serverWith(id, "seoul", "Ready", { metricsHistory: data })), "en");
      expect(page.text()).toContain(expected);
      expect(page.container.querySelector("figure")).toBeNull();
    }
  });

  it("does not display samples for another server or a pending or retired server", async () => {
    for (const item of [
      serverWith(id, "seoul", "Pending", { metricsHistory: history }),
      serverWith(id, "seoul", "Decommissioned", { metricsHistory: history }),
      serverWith("00000000-0000-4000-8000-000000000105", "seoul", "Ready", { metricsHistory: history }),
    ]) {
      const page = await render(json(item));
      expect(page.text()).not.toContain("자원 사용 추이");
      expect(page.text()).not.toContain("1500m");
    }
  });

  it("allows one legacy fallback for unsupported parameters and never retries denial or throttling", async () => {
    for (const status of [400, 422, 403, 404, 429, 500]) {
      const page = await render(({ url }) => url.includes("includeMetricsHistory=")
        ? problem(status, "REQ002") : json(serverWith(id, "legacy-server", "Ready")));
      const legacy = status === 400 || status === 422;
      expect(page.calls).toHaveLength(legacy ? 2 : 1);
      if (legacy) expect(page.calls[1]?.url).not.toContain("includeMetricsHistory=");
      expect(page.text().includes("legacy-server")).toBe(legacy);
      expect(page.text()).not.toContain("자원 사용 추이");
    }
  });
});
