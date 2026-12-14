import { SquareTerminal, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Command } from "./Command";

interface Props {
  children: ReactNode;
  /** The CLI command for the next step. */
  command?: string;
  icon?: LucideIcon;
}

/** A one-line hint about what to do next, with the command (final/05 §1). */
export function NextStep({ children, command, icon: Icon = SquareTerminal }: Props) {
  return (
    <Alert role="note" className="items-start gap-y-2 lg:items-center border-info/30 bg-info/5 [&>svg]:text-info">
      <Icon />
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3 text-foreground">
        <p>{children}</p>
        {command ? <Command>{command}</Command> : null}
      </AlertDescription>
    </Alert>
  );
}
