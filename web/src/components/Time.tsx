import { useI18n } from "../i18n/I18nProvider";

/** Absolute time with its zone; the raw RFC 3339 value stays available for copying. */
export function Time({ value }: { value: string | undefined }) {
  const { formatTime } = useI18n();
  if (!value) return <span>—</span>;
  return (
    <time dateTime={value} title={value}>
      {formatTime(value)}
    </time>
  );
}
