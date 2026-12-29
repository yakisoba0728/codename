import { SquareTerminal, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { cn } from "@/lib/utils";
import { Command } from "./Command";
import { CommandExample, type CommandExampleFile } from "./CommandExample";

interface Props {
  children: ReactNode;
  /** The CLI command for the next step. */
  command?: string | undefined;
  /** The file the command reads, shown as a collapsed example under it. */
  example?: CommandExampleFile | undefined;
  icon?: LucideIcon;
}

/**
 * A hint with a copyable CLI command. Long commands wrap below the hint.
 */
export function NextStep({ children, command, example, icon: Icon = SquareTerminal }: Props) {
  return (
    <Alert role="note" className="border-info/30 bg-info/5 [&>svg]:text-info">
      <Icon />
      <AlertDescription
        className={cn(
          "flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2 text-foreground",
          command && command.length > 48 && "flex-col items-start",
        )}
      >
        <p className="min-w-0">{children}</p>
        {command ? <Command>{command}</Command> : null}
        {example ? <CommandExample {...example} className="basis-full" /> : null}
      </AlertDescription>
    </Alert>
  );
}

/** Several next steps in a row, with a name for the group (a server that needs attention, a plan to approve). */
export function NextSteps({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section aria-label={label} className="flex min-w-0 flex-col gap-3">
      {children}
    </section>
  );
}
