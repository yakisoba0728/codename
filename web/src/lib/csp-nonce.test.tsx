import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it } from "vitest";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { track, untrack } from "../../test/roots";
import { adoptScriptNonce } from "./csp-nonce";

// get-nonce keeps the nonce in module state, so the cases run in this order.
describe("CSP nonce for the Radix scroll lock (ruling R-2, amended 2026-12-14)", () => {
  it("does nothing without a nonce, as on the development server", () => {
    expect(adoptScriptNonce()).toBeUndefined();
  });

  it("gives the style element that an open sheet adds the entry script's nonce", async () => {
    const script = document.createElement("script");
    script.type = "module";
    script.setAttribute("nonce", "c2VydmVyLW5vbmNl");
    document.head.append(script);
    expect(adoptScriptNonce()).toBe("c2VydmVyLW5vbmNl");

    const container = document.createElement("div");
    document.body.append(container);
    const root = track(createRoot(container));
    await act(async () =>
      root.render(
        <Sheet open>
          <SheetContent>
            <SheetTitle>t</SheetTitle>
            <SheetDescription>d</SheetDescription>
          </SheetContent>
        </Sheet>,
      ),
    );

    const styles = [...document.querySelectorAll("style")];
    expect(styles.length).toBeGreaterThan(0);
    for (const style of styles) expect(style.getAttribute("nonce")).toBe("c2VydmVyLW5vbmNl");

    untrack(root);
    await act(async () => root.unmount());
    expect(document.querySelectorAll("style")).toHaveLength(0);
    script.remove();
  });
});
