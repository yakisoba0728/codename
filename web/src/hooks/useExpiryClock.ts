import { useEffect, useState } from "react";

const MAX_TIMEOUT = 2 ** 31 - 1;

/**
 * One local timer for the current plan or approvals. Compute the next deadline during
 * render so an expiry between render and effect still causes an update.
 * Relative labels need a minute tick, and seconds in the last minute.
 */
export function useExpiryClock(instants: readonly string[], relative = true): number {
  const [revision, setRevision] = useState(0);
  const now = Date.now();
  let next = Infinity;
  for (const instant of instants) {
    const at = Date.parse(instant);
    if (at > now && at < next) next = at;
  }
  const interval = relative ? (next - now <= 60_000 ? 1000 : 60_000) : MAX_TIMEOUT;
  const wakeAt = Math.min(next, now + interval);
  const running = Number.isFinite(next) || (relative && instants.length > 0);
  useEffect(() => {
    if (!running) return;
    const tick = () => setRevision((n) => n + 1);
    const resume = () => {
      if (!document.hidden) tick();
    };
    const timer = setTimeout(tick, Math.max(0, Math.min(wakeAt - Date.now(), MAX_TIMEOUT)));
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("pageshow", resume);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("pageshow", resume);
    };
  }, [running, wakeAt, revision]);
  return now;
}
