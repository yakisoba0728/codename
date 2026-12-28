import { useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/i18n/I18nProvider";
import { domainText } from "./domainText";

export function ListTools({ label, hint, value, onSearch, onReset, children }: {
  label: string;
  hint?: string;
  value: string;
  onSearch: (value: string) => void;
  onReset: () => void;
  children?: ReactNode;
}) {
  const { locale } = useI18n();
  return (
    <div role="search" aria-label={label} className="flex min-w-0 flex-wrap items-center gap-2 border-b px-5 py-3">
      <Input type="search" className="flex-1 basis-60" autoComplete="off" value={value}
        aria-label={label} placeholder={hint ?? label} onChange={(e) => onSearch(e.currentTarget.value)} />
      {children}
      <Button type="button" variant="outline" onClick={onReset}>{domainText[locale].reset}</Button>
    </div>
  );
}

export function ListSelect<T extends string>({ label, value, options, onChange }: {
  label: string;
  value: T;
  options: ReadonlyArray<readonly [T, string]>;
  onChange: (value: T) => void;
}) {
  return (
    <select className="h-9 min-w-0 rounded-md border border-input bg-background px-2.5 text-sm focus-visible:ring-2 focus-visible:ring-ring"
      aria-label={label} value={value} onChange={(e) => onChange(e.currentTarget.value as T)}>
      {options.map(([id, text]) => <option key={id} value={id}>{text}</option>)}
    </select>
  );
}

const PAGE_SIZE = 25;

/** Keep table rendering bounded, including when the linked route is on a later page. */
export function useTablePage<T>(rows: readonly T[], filters: unknown, selectedIndex = 0) {
  const { locale, formatNumber } = useI18n();
  const copy = domainText[locale];
  const [page, setPage] = useState<{ filters: unknown; index: number }>();
  const last = Math.max(0, Math.ceil(rows.length / PAGE_SIZE) - 1);
  const initial = Math.floor(Math.max(0, selectedIndex) / PAGE_SIZE);
  const index = page && page.filters === filters ? Math.min(page.index, last) : initial;
  const start = index * PAGE_SIZE;
  const end = Math.min(start + PAGE_SIZE, rows.length);
  return {
    items: rows.slice(start, end),
    controls: last === 0 ? null : (
      <div className="flex flex-wrap items-center justify-end gap-2 border-t px-5 py-3 text-sm">
        <span className="tabular-nums text-muted-foreground" aria-live="polite">
          {formatNumber(start + 1)}–{formatNumber(end)} / {formatNumber(rows.length)}
        </span>
        <Button type="button" variant="outline" size="sm" disabled={index === 0}
          onClick={() => setPage({ filters, index: index - 1 })}>{copy.previous}</Button>
        <Button type="button" variant="outline" size="sm" disabled={index === last}
          onClick={() => setPage({ filters, index: index + 1 })}>{copy.next}</Button>
      </div>
    ),
  };
}
