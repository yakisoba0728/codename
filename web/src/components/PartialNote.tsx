import { Info } from "lucide-react";
import type { ReactNode } from "react";

/**
 * Says that a list hit collectPages' cap and only its front is shown or
 * counted (`complete: false`). Every paged list uses it the same way.
 */
export function PartialNote({ children }: { children: ReactNode }) {
  return (
    <p role="note" className="flex items-start gap-2 text-sm text-muted-foreground">
      <Info className="mt-0.5 size-4 shrink-0" />
      <span>{children}</span>
    </p>
  );
}
