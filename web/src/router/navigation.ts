import { useMemo, useSyncExternalStore } from "react";
import { href, parseRoute, type ParsedRoute, type RouteRef } from "./routes";

function subscribe(onChange: () => void): () => void {
  window.addEventListener("hashchange", onChange);
  return () => window.removeEventListener("hashchange", onChange);
}

const currentHash = () => window.location.hash;

/** The current hash, for keys that must change whenever the location does. */
export function useHash(): string {
  return useSyncExternalStore(subscribe, currentHash);
}

/** The route for the current location.hash; re-renders on hashchange. */
export function useRoute(): ParsedRoute {
  const hash = useHash();
  return useMemo(() => parseRoute(hash), [hash]);
}

/** Moves to a route. `replace` keeps the current entry out of history. */
export function navigate(ref: RouteRef, options: { replace?: boolean } = {}): void {
  const target = href(ref);
  if (options.replace) window.location.replace(target);
  else window.location.hash = target;
}
