import { act, type ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { json, pageNumber, problem, type Reply } from "../../../test/fake-fetch";
import {
  cluster,
  ENV_ID,
  envApp,
  environment,
  operation,
  ORG_ID,
  OP_ID,
  APP_ID,
  project,
  PROJECT_ID,
  server,
} from "../../../test/fixtures";
import { click, renderPage, settle, typeInto } from "../../../test/render";
import { useHash } from "../../router/navigation";
import { CommandPalette } from "./CommandPalette";

const ROUTES: Record<string, Reply> = {
  [`GET /api/v1/organizations/${ORG_ID}/servers`]: json({ items: [server("s1", "seoul-web-1", "Ready"), server("s2", "busan-edge", "Lost")] }),
  [`GET /api/v1/organizations/${ORG_ID}/clusters`]: json({ items: [cluster("c1", "prod-k3s", "Ready")] }),
  [`GET /api/v1/organizations/${ORG_ID}/projects`]: json({ items: [project(PROJECT_ID, "storefront")] }),
  [`GET /api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/environments`]: json({
    items: [environment(ENV_ID, "production", PROJECT_ID)],
  }),
  [`GET /api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/environments/${ENV_ID}/applications`]: json({
    items: [envApp(APP_ID, "checkout-api", "Ready")],
  }),
  "GET /api/v1/operations": json({ items: [operation({ uid: OP_ID, name: "deploy-checkout" })] }),
};

const roots: { unmount: () => void }[] = [];
async function mountPalette(ui: ReactElement, routes: Record<string, Reply>) {
  const page = await renderPage(ui, { routes });
  roots.push(page.root);
  return page;
}
const render = (routes: Record<string, Reply> = ROUTES) => mountPalette(<CommandPalette location="#/" />, routes);

async function key(target: EventTarget, init: KeyboardEventInit) {
  await act(async () => {
    target.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init }));
  });
}

const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const input = () => document.querySelector<HTMLInputElement>('[role="combobox"]');
const options = () => [...document.querySelectorAll<HTMLElement>('[role="option"]')];
const names = () => options().map((o) => o.textContent ?? "");

async function openByShortcut() {
  await key(window, { key: "k", ctrlKey: true });
  await settle();
}

beforeEach(() => {
  window.location.hash = "#/";
});

// The portal lives in <body>: unmount the roots before the shared cleanup empties it.
afterEach(async () => {
  await act(async () => {
    for (const root of roots.splice(0)) root.unmount();
  });
});

describe("SC-09 command palette", () => {
  it("opens with Ctrl+K and ⌘K, and closes with the same shortcut or Esc", async () => {
    await render();
    expect(dialog()).toBeNull();
    await openByShortcut();
    expect(dialog()).not.toBeNull();
    expect(document.activeElement).toBe(input());
    await key(window, { key: "k", ctrlKey: true });
    expect(dialog()).toBeNull();
    await key(window, { key: "K", metaKey: true });
    expect(dialog()).not.toBeNull();
    await key(document.activeElement ?? document.body, { key: "Escape" });
    expect(dialog()).toBeNull();
  });

  it("opens from the top-bar button", async () => {
    const page = await render();
    const trigger = page.container.querySelector("button");
    expect(trigger?.getAttribute("aria-keyshortcuts")).toBe("Control+K Meta+K");
    await click(trigger!);
    expect(dialog()?.textContent).toContain("명령 팔레트");
  });

  it("exposes combobox, listbox and option roles with aria-activedescendant", async () => {
    await render();
    await openByShortcut();
    const box = input()!;
    const list = document.querySelector('[role="listbox"]')!;
    expect(box.getAttribute("aria-controls")).toBe(list.id);
    expect(box.getAttribute("aria-expanded")).toBe("true");
    const active = options().filter((o) => o.getAttribute("aria-selected") === "true");
    expect(active).toHaveLength(1);
    expect(box.getAttribute("aria-activedescendant")).toBe(active[0]?.id);
    // every option sits in a labelled group
    for (const option of options()) expect(option.closest('[role="group"]')?.getAttribute("aria-labelledby")).toBeTruthy();
  });

  it("lists the screens at once and the organization's objects after the lists load", async () => {
    const page = await render();
    await openByShortcut();
    expect(names()).toContain("개요");
    const text = dialog()?.textContent ?? "";
    for (const name of ["seoul-web-1", "busan-edge", "prod-k3s", "storefront", "production", "checkout-api", "deploy-checkout"]) {
      expect(text).toContain(name);
    }
    for (const heading of ["화면", "서버", "클러스터", "프로젝트", "환경", "앱", "작업"]) {
      expect(text).toContain(heading);
    }
    // the organization lists are read once, on first open, not at mount
    const before = page.calls.length;
    await key(window, { key: "k", ctrlKey: true });
    await openByShortcut();
    expect(page.calls.length).toBe(before);
    expect(page.calls.filter((c) => c.path.endsWith("/servers"))).toHaveLength(1);
  });

  it("does not read anything until the palette is first opened", async () => {
    const page = await render();
    expect(page.calls).toHaveLength(0);
  });

  it("filters by name as the user types and says so when nothing matches", async () => {
    await render();
    await openByShortcut();
    await typeInto(input()!, "seoul");
    expect(names()).toEqual(["seoul-web-1Ready"]);
    await typeInto(input()!, "없는이름");
    expect(options()).toHaveLength(0);
    expect(dialog()?.textContent).toContain("「없는이름」와 맞는 항목이 없습니다");
    expect(input()?.hasAttribute("aria-activedescendant")).toBe(false);
  });

  it("moves with the arrow keys, Home and End, wrapping around", async () => {
    await render();
    await openByShortcut();
    const box = input()!;
    const activeText = () => options().find((o) => o.getAttribute("aria-selected") === "true")?.textContent;
    const count = options().length;
    expect(activeText()).toBe(options()[0]?.textContent);
    await key(box, { key: "ArrowDown" });
    expect(activeText()).toBe(options()[1]?.textContent);
    await key(box, { key: "ArrowUp" });
    await key(box, { key: "ArrowUp" });
    expect(activeText()).toBe(options()[count - 1]?.textContent);
    await key(box, { key: "Home" });
    expect(activeText()).toBe(options()[0]?.textContent);
    await key(box, { key: "End" });
    expect(activeText()).toBe(options()[count - 1]?.textContent);
    expect(box.getAttribute("aria-activedescendant")).toBe(options()[count - 1]?.id);
  });

  it("opens the active item with Enter and closes", async () => {
    await render();
    await openByShortcut();
    await typeInto(input()!, "busan");
    await key(input()!, { key: "Enter" });
    expect(window.location.hash).toBe(`#/orgs/${ORG_ID}/servers/s2`);
    expect(dialog()).toBeNull();
  });

  it("opens an item by clicking it", async () => {
    await render();
    await openByShortcut();
    await typeInto(input()!, "deploy-checkout");
    await click(options()[0]!);
    expect(window.location.hash).toBe(`#/operations/${OP_ID}`);
    expect(dialog()).toBeNull();
  });

  it("opens a screen, an app and an environment with their route references", async () => {
    await render();
    for (const [query, hash] of [
      ["감사", `#/orgs/${ORG_ID}/audit`],
      ["checkout-api", `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`],
      ["production", `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}`],
    ] as const) {
      await openByShortcut();
      await typeInto(input()!, query);
      await key(input()!, { key: "Enter" });
      expect(window.location.hash).toBe(hash);
    }
  });

  it("ignores Enter while an IME composition is open", async () => {
    await render();
    await openByShortcut();
    await typeInto(input()!, "busan");
    await key(input()!, { key: "Enter", isComposing: true });
    expect(dialog()).not.toBeNull();
    expect(window.location.hash).toBe("#/");
    await key(input()!, { key: "Enter", keyCode: 229 });
    expect(dialog()).not.toBeNull();
    expect(window.location.hash).toBe("#/");
  });

  it("shows recently visited items first, never the page it is on, and keeps them in memory only", async () => {
    await mountPalette(<Tracked />, ROUTES);
    for (const hash of [`#/orgs/${ORG_ID}/servers/s2`, `#/orgs/${ORG_ID}/servers/s1`, `#/orgs/${ORG_ID}/audit`]) {
      await act(async () => {
        window.location.hash = hash;
        window.dispatchEvent(new HashChangeEvent("hashchange"));
      });
    }
    await openByShortcut();
    const groups = [...document.querySelectorAll('[role="group"]')];
    expect(groups[0]?.querySelector('[role="presentation"]')?.textContent).toBe("최근 방문");
    const recent = [...(groups[0]?.querySelectorAll('[role="option"]') ?? [])].map((o) => o.textContent);
    expect(recent).toEqual(["seoul-web-1Ready", "busan-edgeLost", "개요"]);
    // typing leaves the group: ranking only
    await typeInto(input()!, "web");
    expect(document.querySelector('[role="group"] > [role="presentation"]')?.textContent).toBe("서버");
  });

  it("treats names as text, never as markup", async () => {
    const evil = "<img src=x onerror=alert(1)>";
    await render({ ...ROUTES, [`GET /api/v1/organizations/${ORG_ID}/servers`]: json({ items: [server("s9", evil, "Ready")] }) });
    await openByShortcut();
    expect(dialog()?.textContent).toContain(evil);
    expect(dialog()?.querySelector("img")).toBeNull();
  });

  it("still searches what it could read when one list fails, and retries", async () => {
    let fail = true;
    const page = await render({
      ...ROUTES,
      [`GET /api/v1/organizations/${ORG_ID}/clusters`]: () => (fail ? problem(503, "E-PLATFORM-002", "busy") : json({ items: [cluster("c1", "prod-k3s", "Ready")] })),
    });
    await openByShortcut();
    const text = dialog()?.textContent ?? "";
    expect(text).toContain("클러스터 목록을 읽지 못했습니다");
    expect(text).toContain("E-PLATFORM-002");
    expect(text).toContain("seoul-web-1");
    expect(text).not.toContain("prod-k3s");
    fail = false;
    const retry = [...document.querySelectorAll("button")].find((b) => b.textContent === "다시 시도")!;
    await click(retry);
    expect(dialog()?.textContent).toContain("prod-k3s");
    expect(dialog()?.textContent).not.toContain("읽지 못했습니다");
    expect(page.calls.filter((c) => c.path.endsWith("/servers")).length).toBe(2);
  });

  it("falls back to the screens when every list is empty", async () => {
    await render({
      [`GET /api/v1/organizations/${ORG_ID}/servers`]: json({ items: [] }),
      [`GET /api/v1/organizations/${ORG_ID}/clusters`]: json({ items: [] }),
      [`GET /api/v1/organizations/${ORG_ID}/projects`]: json({ items: [] }),
      "GET /api/v1/operations": json({ items: [] }),
    });
    await openByShortcut();
    expect(names()).toContain("개요");
    expect(dialog()?.textContent).not.toContain("읽지 못했습니다");
  });

  it("says when a list was cut off at its cap", async () => {
    await render({
      ...ROUTES,
      [`GET /api/v1/organizations/${ORG_ID}/servers`]: (request) =>
        json({ items: [server(`s${pageNumber(request)}`, "web", "Ready")], nextPageToken: `t${pageNumber(request)}` }),
    });
    await openByShortcut();
    expect(dialog()?.textContent).toContain("항목이 많아 앞쪽 일부만 찾습니다");
  });
});

/** A palette that follows the location, as it does in the shell. */
function Tracked() {
  return <CommandPalette location={useHash()} />;
}
