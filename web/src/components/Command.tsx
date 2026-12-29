import { Fragment, useId } from "react";
import { cn } from "@/lib/utils";
import { CopyButton } from "./CopyButton";

/**
 * A CLI command the operator can read and copy, e.g. `codename server add`.
 * The text is always ours (a literal in the page or built from API IDs),
 * never free API text. A long command (scope flags, UUIDs) wraps inside the
 * box instead of being cut, and the copy button stays at its end. It wraps
 * between words, never after the hyphen of `--project` or `<org-id>`; only a
 * word longer than the box breaks inside.
 */
export function Command({ children, className }: { children: string; className?: string }) {
  const commandId = useId();
  return (
    <div
      className={cn(
        "inline-grid max-w-full min-w-0 grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-1 rounded-md border bg-muted/50 py-1 pr-1 pl-3 font-mono text-sm",
        className,
      )}
    >
      <span aria-hidden="true" className="py-0.5 text-muted-foreground select-none">
        $
      </span>
      <code id={commandId} className="min-w-0 py-0.5 whitespace-pre-wrap select-all">
        {children.split(" ").map((word, index) => (
          <Fragment key={index}>
            {index > 0 ? " " : null}
            <span className="inline-block max-w-full [overflow-wrap:anywhere]">{word}</span>
          </Fragment>
        ))}
      </code>
      <CopyButton text={children} describedBy={commandId} className="ml-1" />
    </div>
  );
}
