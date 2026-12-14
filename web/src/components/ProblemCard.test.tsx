import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, errorFromResponse } from "@/api/errors";
import { I18nProvider } from "@/i18n/I18nProvider";
import { problem } from "../../test/fake-fetch";
import { track } from "../../test/roots";
import { ProblemCard } from "./ProblemCard";

const DETAIL = "secret detail text";

async function render(error: unknown, props: { headingLevel?: 2 | 3 } = {}) {
  const container = document.createElement("div");
  document.body.append(container);
  await act(async () =>
    track(createRoot(container)).render(
      <I18nProvider locale="ko">
        <ProblemCard error={error} onRetry={() => undefined} {...props} />
      </I18nProvider>,
    ),
  );
  return container;
}

const button = (container: HTMLElement, label: string) =>
  [...container.querySelectorAll("button")].find((b) => b.textContent?.includes(label));

afterEach(() => {
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  window.location.hash = "";
});

describe("ProblemCard retry", () => {
  it("offers the default 다시 시도 button for a retryable problem", async () => {
    const error = await errorFromResponse(problem(503, "E-SYS-001", "unavailable", { retryable: true }));
    const card = await render(error);
    const retry = button(card, "다시 시도");
    expect(retry?.className).toContain("bg-primary");
    expect(button(card, "다시 불러오기")).toBeUndefined();
  });

  it("offers an outline 다시 불러오기 with a hint for a non-retryable problem", async () => {
    const error = await errorFromResponse(problem(404, "E-RES-001", "not found"));
    const card = await render(error);
    expect(button(card, "다시 시도")).toBeUndefined();
    const reload = button(card, "다시 불러오기");
    expect(reload?.className).toContain("border");
    expect(reload?.className).not.toContain("bg-primary");
    expect(card.textContent).toContain("원인을 해결한 뒤 다시 불러옵니다.");
  });

  it("points at the remedies when the problem carries some", async () => {
    const error = await errorFromResponse(
      problem(403, "E-AUTH-003", "forbidden", { remedies: [{ action: "grant-role" }] }),
    );
    const card = await render(error);
    expect(card.textContent).toContain("같은 요청은 같은 결과를 냅니다. 위 조치를 먼저 합니다.");
  });

  it("treats a network error and a plain Error as retryable", async () => {
    const network = await render(new ApiError("network", 0, "network error"));
    expect(button(network, "다시 시도")?.className).toContain("bg-primary");
    const plain = await render(new Error("boom"));
    expect(button(plain, "다시 시도")).toBeDefined();
  });
});

describe("ProblemCard support summary", () => {
  it("copies code, status, request ID, title, route and time, without the detail", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    window.location.hash = "#/orgs/o1/servers";
    const error = await errorFromResponse(problem(404, "E-RES-001", "not found", { detail: DETAIL }));
    const card = await render(error);
    expect(card.textContent).toContain(DETAIL);
    await act(async () => button(card, "지원 요청용 정보 복사")?.click());
    expect(writeText).toHaveBeenCalledTimes(1);
    const text = String(writeText.mock.calls[0]?.[0]);
    expect(text).toContain("code: E-RES-001");
    expect(text).toContain("status: 404");
    expect(text).toContain("requestId: 00000000-0000-4000-8000-0000000000aa");
    expect(text).toContain("title: not found");
    expect(text).toContain("route: #/orgs/o1/servers");
    expect(text).toMatch(/time: \d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}$/);
    expect(text).not.toContain(DETAIL);
    expect(card.textContent).toContain("복사했습니다");
  });

  it("is absent when the error is not a problem", async () => {
    const card = await render(new ApiError("network", 0, "network error"));
    expect(button(card, "지원 요청용 정보 복사")).toBeUndefined();
  });
});

describe("ProblemCard heading", () => {
  it("renders h2 by default and h3 for headingLevel 3", async () => {
    const error = await errorFromResponse(problem(404, "E-RES-001", "not found"));
    expect((await render(error)).querySelector("h2")).not.toBeNull();
    const nested = await render(error, { headingLevel: 3 });
    expect(nested.querySelector("h3")).not.toBeNull();
    expect(nested.querySelector("h2")).toBeNull();
  });
});
