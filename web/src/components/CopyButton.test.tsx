import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "@/i18n/I18nProvider";
import type { Locale } from "@/i18n/messages";
import { track } from "../../test/roots";
import { Command } from "./Command";

const command = "codename  plan show <plan-id>";

async function render(locale: Locale = "ko") {
  const container = document.createElement("div");
  document.body.append(container);
  const root = track(createRoot(container));
  const update = (text: string) => act(async () => {
    root.render(<I18nProvider locale={locale}><Command>{text}</Command></I18nProvider>);
  });
  await update(command);
  const button = container.querySelector("button")!;
  const click = () => act(async () => button.click());
  const feedback = () => container.querySelector('[aria-live="polite"]')?.textContent;
  return { container, button, click, update, feedback };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("CopyButton", () => {
  it("copies the exact command, announces success and restarts the feedback timer on a new click", async () => {
    vi.useFakeTimers();
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const { container, button, click, feedback } = await render();
    const code = container.querySelector("code")!;
    expect(button.getAttribute("aria-describedby")).toBe(code.id);
    expect(code.textContent).toBe(command);
    await click();
    expect(writeText).toHaveBeenCalledWith(command);
    expect(feedback()).toBe("복사했습니다");
    await act(async () => { vi.advanceTimersByTime(1500); });
    await click();
    await act(async () => { vi.advanceTimersByTime(600); });
    expect(feedback()).toBe("복사했습니다");
    await act(async () => { vi.advanceTimersByTime(1400); });
    expect(feedback()).toBe("");
  });

  it("offers manual selection without stealing focus when the Clipboard API is missing", async () => {
    vi.stubGlobal("navigator", {});
    const { container, button, click, feedback } = await render("en");
    button.focus();
    await click();
    expect(feedback()).toContain("copy it manually");
    expect(document.activeElement).toBe(button);
    const field = container.querySelector("textarea")!;
    expect(field.readOnly).toBe(true);
    expect(field.value).toBe(command);
    await act(async () => field.focus());
    expect([field.selectionStart, field.selectionEnd]).toEqual([0, command.length]);
  });

  it("lets the user retry after a refusal and ignores a late answer from an older attempt", async () => {
    let finish!: () => void;
    const deferred = new Promise<void>((resolve) => { finish = resolve; });
    const writeText = vi.fn()
      .mockReturnValueOnce(deferred)
      .mockRejectedValueOnce(new Error("denied"))
      .mockResolvedValueOnce(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const { container, button, click, feedback } = await render();
    await click();
    expect(button.getAttribute("aria-busy")).toBe("true");
    await click();
    await act(async () => finish());
    expect(feedback()).toContain("직접 복사");
    await click();
    expect(feedback()).toBe("복사했습니다");
    expect(container.querySelector("textarea")).toBeNull();
  });

  it("does not report success on a replacement command", async () => {
    let finish!: () => void;
    const deferred = new Promise<void>((resolve) => { finish = resolve; });
    vi.stubGlobal("navigator", { clipboard: { writeText: () => deferred } });
    const { click, update, feedback } = await render();
    await click();
    await update("codename doctor");
    await act(async () => finish());
    expect(feedback()).toBe("");
  });
});
