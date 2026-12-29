import { useMemo, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import { useAppLabels } from "./labels";

export const selectClass =
  "h-9 w-full min-w-0 rounded-md border border-input bg-background px-3 text-sm shadow-xs focus-visible:ring-2 focus-visible:ring-ring";

interface Props<T> {
  rows: readonly T[];
  searchLabel: string;
  fields: (row: T) => readonly (string | undefined)[];
  filters: readonly { key: string; label: string; matches: (row: T) => boolean }[];
  size?: number;
  children: (rows: readonly T[]) => ReactNode;
}

/** Filter the whole loaded list before paging. Local state keeps typing from re-rendering other tables. */
export function ResultList<T>({ rows, searchLabel, fields, filters, size = 20, children }: Props<T>) {
  const labels = useAppLabels();
  const { formatNumber } = useI18n();
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);
  const term = query.trim().toLowerCase();
  const searching = term.length > 0;
  const index = useMemo(() => searching ? rows.map((row) => fields(row).join("\n").toLowerCase()) : undefined,
    [rows, fields, searching]);
  const selected = filters.find((option) => option.key === filter);
  const results = useMemo(() => !selected && !index ? rows : rows.filter((row, i) =>
    (!selected || selected.matches(row)) && (!index || index[i]?.includes(term)),
  ), [rows, selected, term, index]);
  if (rows.length < 2) return children(rows);
  const lastPage = Math.max(0, Math.ceil(results.length / size) - 1);
  const start = Math.min(page, lastPage) * size;
  const end = Math.min(start + size, results.length);

  return (
    <>
      <div role="group" aria-label={searchLabel} className="flex flex-wrap items-center gap-2 border-b px-5 py-3">
        <Input type="search" className="min-w-0 flex-[2_1_16rem]" autoComplete="off" spellCheck={false}
          aria-label={searchLabel} placeholder={searchLabel} value={query}
          onChange={(e) => { setQuery(e.currentTarget.value); setPage(0); }} />
        {filters.length ? (
          <select aria-label={labels.filter} className={`${selectClass} flex-[1_1_9rem] sm:max-w-56`}
            value={filter} onChange={(e) => { setFilter(e.currentTarget.value); setPage(0); }}>
            <option value="">{labels.all}</option>
            {filters.map(({ key, label }) => <option key={key} value={key}>{label}</option>)}
          </select>
        ) : null}
        {query || filter ? (
          <Button size="sm" type="button" variant="ghost" onClick={() => { setQuery(""); setFilter(""); setPage(0); }}>
            {labels.reset}
          </Button>
        ) : null}
        <span role="status" className="text-xs text-muted-foreground tabular-nums">
          {results.length ? labels.range(formatNumber(start + 1), formatNumber(end), formatNumber(results.length)) : labels.noMatches}
        </span>
        {lastPage > 0 ? (
          <div className="flex items-center gap-1">
            <Button type="button" variant="outline" size="sm" disabled={!start} onClick={() => setPage(page - 1)}>
              {labels.previous}
            </Button>
            <Button type="button" variant="outline" size="sm" disabled={page >= lastPage} onClick={() => setPage(page + 1)}>
              {labels.next}
            </Button>
          </div>
        ) : null}
      </div>
      {results.length ? children(results.slice(start, end)) : null}
    </>
  );
}
