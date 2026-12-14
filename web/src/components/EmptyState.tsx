import { Inbox, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia } from "@/components/ui/empty";
import { cn } from "@/lib/utils";
import { Command } from "./Command";
import { CommandExample, type CommandExampleFile } from "./CommandExample";

interface Props {
  children: ReactNode;
  /** The CLI command that gets the operator out of the empty state. */
  command?: string | undefined;
  /** The file the command reads, shown as a collapsed example under it. */
  example?: CommandExampleFile | undefined;
  icon?: LucideIcon;
  /** Inside a section card: no frame of its own and less padding. */
  compact?: boolean;
}

/** Shown when a list is empty: say why, and what to do next (final/05 §1). */
export function EmptyState({ children, command, example, icon: Icon = Inbox, compact = false }: Props) {
  return (
    <Empty className={cn(compact ? "gap-4 p-4 md:p-6" : "border bg-card/40 md:p-10")}>
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Icon />
        </EmptyMedia>
        <EmptyDescription className="text-foreground/80">{children}</EmptyDescription>
      </EmptyHeader>
      {command ? (
        // A command with scope flags is long: give it room and wrap it from the left, not balanced and centered.
        <EmptyContent className="max-w-2xl text-left text-wrap">
          <Command>{command}</Command>
          {example ? <CommandExample {...example} /> : null}
        </EmptyContent>
      ) : null}
    </Empty>
  );
}
