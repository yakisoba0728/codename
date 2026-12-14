import { ChevronRight, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import type { RouteRef } from "@/router/routes";

/**
 * A link inside text, a fact or a table cell. It is underlined (lightly) so
 * it reads as a link without relying on color.
 */
export function TextLink({ to, className, children }: { to: RouteRef; className?: string; children: ReactNode }) {
  return (
    <Link
      to={to}
      className={cn(
        "rounded-sm underline decoration-foreground/30 underline-offset-4 transition-colors hover:decoration-foreground",
        className,
      )}
    >
      {children}
    </Link>
  );
}

/** The action at the end of a table row: open the row's screen. */
export function RowLink({ to, children }: { to: RouteRef; children: ReactNode }) {
  return (
    <Button asChild variant="ghost" size="sm" className="-mr-2">
      <Link to={to}>
        {children}
        <ChevronRight />
      </Link>
    </Button>
  );
}

/** A link to a related screen among the page header actions (an app's logs, its operations). */
export function HeaderLink({ to, icon: Icon, children }: { to: RouteRef; icon?: LucideIcon; children: ReactNode }) {
  return (
    <Button asChild variant="outline" size="sm">
      <Link to={to}>
        {Icon ? <Icon /> : null}
        {children}
      </Link>
    </Button>
  );
}
