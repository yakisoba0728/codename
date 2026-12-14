import { Inbox, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia } from "@/components/ui/empty";
import { Command } from "./Command";

interface Props {
  children: ReactNode;
  /** The CLI command that gets the operator out of the empty state. */
  command?: string;
  icon?: LucideIcon;
}

/** Shown when a list is empty: say why, and what to do next (final/05 §1). */
export function EmptyState({ children, command, icon: Icon = Inbox }: Props) {
  return (
    <Empty className="border bg-card/40 md:p-10">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Icon />
        </EmptyMedia>
        <EmptyDescription className="text-foreground/80">{children}</EmptyDescription>
      </EmptyHeader>
      {command ? (
        <EmptyContent>
          <Command>{command}</Command>
        </EmptyContent>
      ) : null}
    </Empty>
  );
}
