// Light/dark choice. It starts from the system preference and lives only in
// memory: script-readable storage is off limits (scripts/check-source.mjs), so
// a reload goes back to the system preference.
import { useCallback, useEffect, useSyncExternalStore } from "react";

export type Theme = "light" | "dark";

function systemTheme(): Theme {
  return typeof matchMedia === "function" && matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark";
}

let current: Theme | null = null;
const listeners = new Set<() => void>();

function read(): Theme {
  current ??= systemTheme();
  return current;
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useTheme(): { theme: Theme; toggle: () => void } {
  const theme = useSyncExternalStore(subscribe, read, read);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);
  const toggle = useCallback(() => {
    current = read() === "dark" ? "light" : "dark";
    for (const listener of listeners) listener();
  }, []);
  return { theme, toggle };
}
