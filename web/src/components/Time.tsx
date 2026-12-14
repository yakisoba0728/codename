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

/**
 * A timestamp from the API. The absolute time with its zone can always be
 * found (final/05 §10); the raw RFC 3339 value stays in `dateTime`.
 */
export function Time({ value, mode = "absolute", className }: Props) {
  const { formatTime, formatRelative } = useI18n();
  if (!value) return <span className={cn("text-muted-foreground", className)}>—</span>;
  const absolute = formatTime(value);
  const relative = mode === "absolute" ? undefined : formatRelative(value, Date.now());
  if (relative === undefined) {
    return (
      <time dateTime={value} title={value} className={cn("tabular-nums", className)}>
        {absolute}
      </time>
    );
  }
  if (mode === "relative") {
    return (
      <time dateTime={value} title={absolute} className={cn("tabular-nums", className)}>
        {relative}
        <span className="sr-only"> ({absolute})</span>
      </time>
    );
  }
  return (
    <span className={cn("inline-flex flex-wrap items-baseline gap-x-1.5", className)}>
      <time dateTime={value} title={value} className="tabular-nums">
        {absolute}
      </time>
      <span className="text-xs font-normal text-muted-foreground">{relative}</span>
    </span>
  );
}
