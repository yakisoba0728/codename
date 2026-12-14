import { useEffect, useState } from "react";

const MAX_TIMEOUT = 2 ** 31 - 1;

/**
 * The current time, re-read when the soonest future instant in `instants`
 * passes, so a request that expires while the page is open stops offering its
 * commands. One timer, no polling, no refetch.
 */
export function useExpiryClock(instants: readonly string[]): number {
  const [tick, setTick] = useState(0);
  const key = instants.join("|");
  useEffect(() => {
    const now = Date.now();
    const future = key
      .split("|")
      .map((value) => Date.parse(value))
      .filter((at) => at > now);
    if (future.length === 0) return;
    const delay = Math.min(Math.max(Math.min(...future) - now, 1000), MAX_TIMEOUT);
    const timer = setTimeout(() => setTick((n) => n + 1), delay);
    return () => clearTimeout(timer);
  }, [key, tick]);
  return Date.now();
}
