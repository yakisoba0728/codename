import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

interface Props {
  items: ReadonlyArray<readonly [string, ReactNode]>;
  label?: string;
  /** Grid columns and spacing; defaults to up to three columns. */
  className?: string;
}

/** A labelled list of facts (definition list). Rows with an undefined value are skipped. */
export function Facts({ items, label, className }: Props) {
  return (
    <dl aria-label={label} className={cn("grid gap-x-6 gap-y-4 sm:grid-cols-2 lg:grid-cols-3", className)}>
      {items
        .filter(([, value]) => value !== undefined)
        .map(([term, value]) => (
          <div key={term} className="flex min-w-0 flex-col gap-1">
            <dt className="text-xs text-muted-foreground">{term}</dt>
            <dd className="min-w-0 text-sm font-medium">{value}</dd>
          </div>
        ))}
    </dl>
  );
}
