// Light/dark choice. Dark is the default (index.html starts with
// <html class="dark">); the top-bar switch changes it for this tab. It lives
// only in memory: script-readable storage is off limits
// (scripts/check-source.mjs), so a reload starts dark again.
import { useCallback, useEffect, useSyncExternalStore } from "react";

export type Theme = "light" | "dark";

let current: Theme = "dark";
const listeners = new Set<() => void>();

const read = (): Theme => current;

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useTheme(): { theme: Theme; toggle: () => void } {
  const theme = useSyncExternalStore(subscribe, read, read);
  useEffect(() => {
    // Tailwind's dark: variant and the shadcn color tokens key off this class.
    document.documentElement.classList.toggle("dark", theme === "dark");
  }, [theme]);
  const toggle = useCallback(() => {
    current = current === "dark" ? "light" : "dark";
    for (const listener of listeners) listener();
  }, []);
  return { theme, toggle };
}
