import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, it, vi } from "vitest";
import { createI18n, I18nProvider } from "@/i18n/I18nProvider";
import { track } from "../../test/roots";
import { Time } from "./Time";

afterEach(() => {
  vi.useRealTimers();
});

it("updates relative labels on a shared clock while keeping the exact timestamp available", async () => {
  vi.useFakeTimers();
  const value = "2026-12-15T01:36:00Z";
  vi.setSystemTime(Date.parse(value) + 59_000);
  const interval = vi.spyOn(window, "setInterval");
  const clear = vi.spyOn(window, "clearInterval");
  const container = document.createElement("div");
  document.body.append(container);
  const root = track(createRoot(container));
  const { formatTime, formatRelative } = createI18n("en");
  await act(async () => root.render(
    <I18nProvider locale="en">
      <Time value={value} mode="relative" />
      <Time value={value} mode="both" />
    </I18nProvider>,
  ));
  expect(interval).toHaveBeenCalledTimes(1);
  const first = container.querySelector("time")!;
  expect(first.title).toBe(formatTime(value));
  expect(first.dateTime).toBe(value);
  expect(first.textContent).toContain(formatRelative(value, Date.now()));
  await act(async () => { vi.advanceTimersByTime(1000); });
  expect(first.textContent).toContain("1 minute ago");
  expect(container.lastElementChild?.textContent).toContain("1 minute ago");
  await act(async () => root.render(
    <I18nProvider locale="en">
      <Time value={value} />
      <Time value="unknown" mode="relative" />
      <Time value={undefined} mode="both" />
    </I18nProvider>,
  ));
  expect(clear).toHaveBeenCalledWith(interval.mock.results[0]?.value);
  expect(container.textContent).toBe(`${formatTime(value)}unknown—`);
});
