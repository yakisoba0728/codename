import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";
import { I18nProvider } from "@/i18n/I18nProvider";
import { assertAccessible } from "../../test/a11y";
import { EmptyState } from "./EmptyState";
import { NextStep } from "./NextStep";

const EXAMPLE = { file: "server.json", body: '{\n  "name": "<name>"\n}' };

async function render(ui: React.ReactNode) {
  const container = document.createElement("div");
  document.body.append(container);
  await act(async () => createRoot(container).render(<I18nProvider locale="ko">{ui}</I18nProvider>));
  return container;
}

afterEach(() => document.body.replaceChildren());

describe("a command example", () => {
  it("is a collapsed details block under the command of an empty state", async () => {
    const container = await render(
      <EmptyState command="codename server add < server.json" example={EXAMPLE}>
        서버가 없습니다.
      </EmptyState>,
    );
    const details = container.querySelector("details");
    expect(container.querySelector('[role="status"]')?.textContent).toBe("서버가 없습니다.");
    expect(details?.open).toBe(false);
    expect(details?.querySelector("summary")?.textContent).toBe("server.json 예시");
    expect(details?.querySelector("pre")?.textContent).toBe(EXAMPLE.body);
    expect(details?.querySelector("button")?.getAttribute("aria-describedby")).toBe(details?.querySelector("summary")?.id);
    expect(details?.textContent).toContain("복사");
    assertAccessible(container);
  });

  it("is also shown under the command of a next step", async () => {
    const container = await render(
      <NextStep command="codename env create < env.json" example={{ file: "env.json", body: "{}" }}>
        환경이 없습니다.
      </NextStep>,
    );
    expect(container.querySelector("summary")?.textContent).toBe("env.json 예시");
    assertAccessible(container);
  });

  it("is left out when no example is given", async () => {
    const container = await render(<EmptyState command="codename doctor">없습니다.</EmptyState>);
    expect(container.querySelector("details")).toBeNull();
  });
});
