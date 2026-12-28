import { ArrowLeft, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import type { RouteRef } from "@/router/routes";

interface Props {
  /** The h1. A name from the API goes in as <UntrustedText>. */
  title: ReactNode;
  /** Screen ID from final/05 §9 (SC-01, ...), shown so reports can name the screen. */
  screen?: string | undefined;
  /** One line under the title: what the screen is for. */
  description?: ReactNode;
  icon?: LucideIcon;
  /** State next to the title on a detail page, usually a PhaseBadge. */
  badges?: ReactNode;
  /** The screen one level up, shown above the title on detail pages. */
  back?: { to: RouteRef; label: string } | undefined;
  /** Links to related screens and refresh; they move under the title when the page is narrow. */
  actions?: ReactNode;
}

/**
 * The page's single h1, with the way back and the page actions. The shell
 * moves focus to the h1 after each navigation.
 */
export function PageHeader({ title, screen, description, icon: Icon, badges, back, actions }: Props) {
  const { t } = useI18n();
  return (
    <header className="@container/page-header flex flex-col gap-3 border-b pb-6">
      {back ? (
        <div>
          <Button asChild variant="ghost" size="sm" className="-ml-2.5 h-auto min-h-7 max-w-full px-2 py-1 text-left whitespace-normal text-muted-foreground hover:text-foreground">
            <Link to={back.to}>
              <ArrowLeft />
              <span className="sr-only">{t("app.backTo")} </span>
              <span className="min-w-0">{back.label}</span>
            </Link>
          </Button>
        </div>
      ) : null}
      <div className="flex flex-col gap-4 @2xl/page-header:flex-row @2xl/page-header:flex-wrap @2xl/page-header:items-start">
        <div className="flex min-w-0 flex-1 items-start gap-4 @2xl/page-header:basis-80">
          {Icon ? (
            <span className="flex size-10 shrink-0 items-center justify-center rounded-lg border bg-muted/50 text-muted-foreground">
              <Icon className="size-5" />
            </span>
          ) : null}
          <div className="flex min-w-0 flex-1 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5">
              <h1 tabIndex={-1} className="max-w-full min-w-0 text-2xl font-semibold tracking-tight outline-none">
                {title}
              </h1>
              {badges}
              {screen ? (
                <Badge variant="outline" className="font-mono text-muted-foreground">
                  {screen}
                </Badge>
              ) : null}
            </div>
            {description ? <p className="text-sm text-muted-foreground">{description}</p> : null}
          </div>
        </div>
        {actions ? (
          <div className="flex max-w-full min-w-0 flex-wrap items-center gap-2 @2xl/page-header:justify-end">
            {actions}
          </div>
        ) : null}
      </div>
    </header>
  );
}
