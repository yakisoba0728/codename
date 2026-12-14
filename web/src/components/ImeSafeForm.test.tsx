import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it, vi } from "vitest";
import { track } from "../../test/roots";
import { ImeSafeForm } from "./ImeSafeForm";

async function renderForm(onSubmit: () => void) {
  const container = document.createElement("div");
  document.body.append(container);
  await act(async () =>
    track(createRoot(container)).render(
      <ImeSafeForm onSubmit={onSubmit}>
        <input name="q" aria-label="q" />
      </ImeSafeForm>,
    ),
  );
  return container.querySelector("input") as HTMLInputElement;
}

function enter(input: HTMLInputElement, init: KeyboardEventInit & { keyCode?: number }) {
  const event = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true, ...init });
  if (init.keyCode !== undefined) Object.defineProperty(event, "keyCode", { value: init.keyCode });
  act(() => {
    input.dispatchEvent(event);
  });
  return event;
}

describe("ImeSafeForm", () => {
  it("swallows the Enter that confirms an IME composition", async () => {
    const input = await renderForm(vi.fn());
    expect(enter(input, { isComposing: true }).defaultPrevented).toBe(true);
    expect(enter(input, { keyCode: 229 }).defaultPrevented).toBe(true);
  });

  it("leaves an ordinary Enter alone", async () => {
    const input = await renderForm(vi.fn());
    expect(enter(input, {}).defaultPrevented).toBe(false);
  });
});
