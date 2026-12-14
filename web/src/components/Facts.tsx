import type { ReactNode } from "react";

/** A labelled list of facts (definition list). Rows with an undefined value are skipped. */
export function Facts({ items, label }: { items: ReadonlyArray<readonly [string, ReactNode]>; label?: string }) {
  return (
    <dl className="facts" aria-label={label}>
      {items
        .filter(([, value]) => value !== undefined)
        .map(([term, value]) => (
          <div key={term} className="facts__row">
            <dt>{term}</dt>
            <dd>{value}</dd>
          </div>
        ))}
    </dl>
  );
}
