import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { track } from "../../test/roots";
import { DataTable } from "./DataTable";
import { Ident } from "./Ident";
import { TableCell, TableRow } from "./ui/table";

afterEach(() => vi.unstubAllGlobals());

describe("DataTable", () => {
  it("gives only overflowing tables a keyboard stop labelled by their caption", async () => {
    let measure!: () => void;
    const observe = vi.fn();
    const disconnect = vi.fn();
    vi.stubGlobal("ResizeObserver", class {
      constructor(callback: () => void) { measure = callback; }
      observe = observe;
      disconnect = disconnect;
    });
    const container = document.createElement("div");
    document.body.append(container);
    const root = track(createRoot(container));
    const uid = "00000000-0000-4000-8000-000000000101";
    await act(async () => root.render(
      <DataTable caption="Servers" columns={[{ label: "ID" }]} framed>
        <TableRow><TableCell><Ident value={uid} /></TableCell></TableRow>
      </DataTable>,
    ));
    const box = container.querySelector<HTMLElement>('[data-slot="table-container"]')!;
    expect(observe).toHaveBeenCalledWith(box);
    expect(observe).toHaveBeenCalledWith(container.querySelector("table"));
    expect(box.hasAttribute("tabindex")).toBe(false);
    expect(box.querySelector("code")?.textContent).toBe(uid);
    expect(box.querySelector("code")?.title).toBe(uid);
    expect(box.querySelector("code")?.lastChild?.textContent).toBe("000101");

    const resize = (scrollWidth: number, scrollHeight: number) => act(async () => {
      Object.defineProperties(box, {
        clientWidth: { configurable: true, value: 320 },
        clientHeight: { configurable: true, value: 240 },
        scrollWidth: { configurable: true, value: scrollWidth },
        scrollHeight: { configurable: true, value: scrollHeight },
      });
      measure();
    });
    await resize(640, 240);
    expect(box.tabIndex).toBe(0);
    expect(box.getAttribute("role")).toBe("region");
    expect(box.getAttribute("aria-labelledby")).toBe(box.querySelector("caption")?.id);
    await resize(320, 600);
    expect(box.tabIndex).toBe(0);
    await resize(320, 240);
    expect(box.hasAttribute("tabindex")).toBe(false);
    expect(box.hasAttribute("role")).toBe(false);
    expect(box.hasAttribute("aria-labelledby")).toBe(false);
    await act(async () => root.render(null));
    expect(disconnect).toHaveBeenCalledOnce();
  });
});
