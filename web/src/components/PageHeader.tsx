import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Badge } from "@/components/ui/badge";

interface Props {
  title: string;
  /** Screen ID from final/05 §9 (SC-01, ...), shown so reports can name the screen. */
  screen?: string | undefined;
  /** One line under the title: what the screen is for. */
  description?: ReactNode;
  icon?: LucideIcon;
  /** Buttons such as refresh, placed at the end of the header. */
  actions?: ReactNode;
}

/** The page's single h1. The shell moves focus here after each navigation. */
export function PageHeader({ title, screen, description, icon: Icon, actions }: Props) {
  return (
    <header className="flex flex-wrap items-start gap-4 border-b pb-6">
      {Icon ? (
        <span className="flex size-10 shrink-0 items-center justify-center rounded-lg border bg-muted/50 text-muted-foreground">
          <Icon className="size-5" />
        </span>
      ) : null}
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <h1 tabIndex={-1} className="text-2xl font-semibold tracking-tight outline-none">
            {title}
          </h1>
          {screen ? (
            <Badge variant="outline" className="font-mono text-muted-foreground">
              {screen}
            </Badge>
          ) : null}
        </div>
        {description ? <p className="text-sm text-muted-foreground">{description}</p> : null}
      </div>
      {actions ? <div className="flex shrink-0 items-center gap-2">{actions}</div> : null}
    </header>
  );
}
