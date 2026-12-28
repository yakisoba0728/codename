import { useSyncExternalStore } from "react";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";

interface Props {
  value: string | undefined;
  /**
   * absolute (default): `2026-12-15 01:36:37 GMT+9`.
   * relative: `3분 전` on screen, the absolute time in the tooltip and for screen readers (tables).
   * both: the absolute time followed by the relative one (facts such as last seen).
   */
  mode?: "absolute" | "relative" | "both";
  className?: string;
}

// One clock for the entire list, even when it contains hundreds of rows.
const listeners = new Set<() => void>();
let timer: number | undefined;

function tick() {
  if (!document.hidden) listeners.forEach((notify) => notify());
}

function subscribe(notify: () => void) {
  listeners.add(notify);
  if (listeners.size === 1) {
    timer = window.setInterval(tick, 1000);
    document.addEventListener("visibilitychange", tick);
  }
  return () => {
    listeners.delete(notify);
    if (listeners.size === 0) {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
    }
  };
}

function RelativeTime({ value, at }: { value: string; at: number }) {
  const { formatRelative } = useI18n();
  // Match the formatter's rounding. Beyond the first minute the snapshot
  // stays stable between minute boundaries, so those rows skip re-rendering.
  const seconds = useSyncExternalStore(subscribe, () => {
    const delta = Math.round((at - Date.now()) / 1000);
    return Math.abs(delta) < 60 ? delta : Math.trunc(delta / 60) * 60;
  });
  return formatRelative(value, at - seconds * 1000);
}

/**
 * A timestamp from the API. The absolute time with its zone can always be
 * found (final/05 §10); the raw RFC 3339 value stays in `dateTime`.
 */
export function Time({ value, mode = "absolute", className }: Props) {
  const { formatTime } = useI18n();
  if (!value) return <span className={cn("text-muted-foreground", className)}>—</span>;
  const absolute = formatTime(value);
  const at = mode === "absolute" ? NaN : Date.parse(value);
  if (!Number.isFinite(at)) {
    return (
      <time dateTime={value} title={value} className={cn("tabular-nums", className)}>
        {absolute}
      </time>
    );
  }
  if (mode === "relative") {
    return (
      <time dateTime={value} title={absolute} className={cn("tabular-nums", className)}>
        <RelativeTime value={value} at={at} />
        <span className="sr-only"> ({absolute})</span>
      </time>
    );
  }
  return (
    <span className={cn("inline-flex flex-wrap items-baseline gap-x-1.5", className)}>
      <time dateTime={value} title={value} className="tabular-nums">
        {absolute}
      </time>
      <span className="text-xs font-normal text-muted-foreground">
        <RelativeTime value={value} at={at} />
      </span>
    </span>
  );
}
