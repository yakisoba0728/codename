import type { ReactNode } from "react";
import { Command } from "./Command";

interface Props {
  children: ReactNode;
  /** The CLI command that gets the operator out of the empty state. */
  command?: string;
}

/** Shown when a list is empty: say why, and what to do next (final/05 §1). */
export function EmptyState({ children, command }: Props) {
  return (
    <div className="empty-state">
      <p>{children}</p>
      {command ? (
        <p>
          <Command>{command}</Command>
        </p>
      ) : null}
    </div>
  );
}
