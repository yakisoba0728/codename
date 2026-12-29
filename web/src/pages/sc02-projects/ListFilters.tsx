import { Search, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import { projectCopy } from "./copy";

interface Props<T extends string> {
  label: string;
  query: string;
  onQuery: (value: string) => void;
  filter: T;
  options: readonly { value: T; label: string; count?: number }[];
  onFilter: (value: T) => void;
  results: string;
}

/** Counts describe the loaded data. Search and filter changes never start another read. */
export function ListFilters<T extends string>({ label, query, onQuery, filter, options, onFilter, results }: Props<T>) {
  const { locale, formatNumber } = useI18n();
  const copy = projectCopy[locale];
  const first = options[0];
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <label className="relative min-w-0 basis-full sm:max-w-md sm:flex-1">
          <span className="sr-only">{label}</span>
          <Search className="pointer-events-none absolute top-2.5 left-3 size-4 text-muted-foreground" />
          <Input
            type="search"
            className="pl-9"
            autoComplete="off"
            spellCheck={false}
            placeholder={label}
            value={query}
            onChange={(event) => onQuery(event.currentTarget.value)}
          />
        </label>
        {first && (query || filter !== first.value) ? (
          <Button type="button" variant="ghost" size="sm" onClick={() => { onQuery(""); onFilter(first.value); }}>
            <X />{copy.clear}
          </Button>
        ) : null}
        <span role="status" className="text-sm text-muted-foreground tabular-nums">{results}</span>
      </div>
      <div className="flex flex-wrap gap-2" role="group" aria-label={label}>
        {options.map(({ value, label: text, count }) => (
          <Button
            key={value}
            type="button"
            size="sm"
            className="h-auto min-h-8 max-w-full whitespace-normal"
            variant={filter === value ? "default" : "outline"}
            aria-pressed={filter === value}
            onClick={() => onFilter(value)}
          >
            {text}
            {count === undefined ? null : <span className="tabular-nums">{formatNumber(count)}</span>}
          </Button>
        ))}
      </div>
    </div>
  );
}

export const ROW_BATCH = 25;

export function MoreRows({ shown, total, onMore }: { shown: number; total: number; onMore: () => void }) {
  const { locale, formatNumber } = useI18n();
  const copy = projectCopy[locale];
  if (shown >= total) return null;
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 px-5 py-3">
      <span role="status" className="text-sm text-muted-foreground">
        {copy.showing(formatNumber(shown), formatNumber(total))}
      </span>
      <Button type="button" variant="outline" size="sm" onClick={onMore}>
        {copy.showMore(formatNumber(Math.min(ROW_BATCH, total - shown)))}
      </Button>
    </div>
  );
}
