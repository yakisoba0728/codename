import type { ReactNode } from "react";
import { Command } from "./Command";
import { Icon, type IconName } from "./Icon";

interface Props {
  children: ReactNode;
  /** The CLI command that gets the operator out of the empty state. */
  command?: string;
  icon?: IconName;
}

/** Shown when a list is empty: say why, and what to do next (final/05 §1). */
export function EmptyState({ children, command, icon = "inbox" }: Props) {
  return (
    <div className="empty-state">
      <div className="empty-state__head">
        <Icon name={icon} size={20} />
        <p>{children}</p>
      </div>
      {command ? <Command>{command}</Command> : null}
    </div>
  );
}
