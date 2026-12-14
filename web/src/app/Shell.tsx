import { useEffect, useRef, type ReactNode } from "react";
import { ProblemCard } from "@/components/ProblemCard";
import { Separator } from "@/components/ui/separator";
import { SidebarInset, SidebarProvider, SidebarTrigger } from "@/components/ui/sidebar";
import { useI18n } from "@/i18n/I18nProvider";
import type { ParsedRoute } from "@/router/routes";
import { useAppContext } from "./AppContext";
import { AppSidebar } from "./AppSidebar";
import { Breadcrumbs } from "./Breadcrumbs";
import { LanguageToggle, SkipLink, ThemeToggle } from "./Controls";
import { ExposureIndicator } from "./ExposureIndicator";
import { InstanceAlerts } from "./InstanceAlerts";
import { CommandPalette } from "./palette/CommandPalette";
import type { NavKey } from "./screens";

interface Props {
  route: ParsedRoute;
  /** Key that changes on every navigation (the hash). */
  location: string;
  title: string;
  nav: NavKey | null;
  onToggleLocale: () => void;
  children: ReactNode;
}

/**
 * The signed-in layout (shadcn sidebar-08 pattern): inset sidebar, a top bar
 * with the sidebar trigger, breadcrumb trail, exposure indicator and the
 * theme and language switches, instance alerts, then the page.
 */
export function Shell({ route, location, title, nav, onToggleLocale, children }: Props) {
  const { t } = useI18n();
  const { access, orgs, signOut, signOutError } = useAppContext();
  const mainRef = useRef<HTMLElement>(null);
  const first = useRef(true);

  useEffect(() => {
    document.title = `${title} · ${t("app.name")}`;
  }, [title, t]);

  // Move focus to the new page's heading after navigation, so keyboard and
  // screen-reader users start at the content (not on the first load).
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    const heading = mainRef.current?.querySelector<HTMLElement>("h1");
    (heading ?? mainRef.current)?.focus();
  }, [location]);

  return (
    <SidebarProvider>
      <SkipLink target={mainRef} />
      <AppSidebar current={nav} />
      <SidebarInset className="min-w-0">
        <header className="sticky top-0 z-10 flex h-14 shrink-0 items-center gap-2 border-b bg-background/90 px-4 backdrop-blur md:rounded-t-xl">
          <SidebarTrigger className="-ml-1" label={t("app.toggleSidebar")} />
          <Separator orientation="vertical" className="mr-1 data-[orientation=vertical]:h-4" />
          <Breadcrumbs route={route} orgs={orgs} title={title} />
          <div className="ml-auto flex shrink-0 items-center gap-1">
            <CommandPalette location={location} />
            <ExposureIndicator access={access} />
            <Separator orientation="vertical" className="mx-1 data-[orientation=vertical]:h-4" />
            <ThemeToggle />
            <LanguageToggle onToggle={onToggleLocale} />
          </div>
        </header>
        <InstanceAlerts access={access} />
        {signOutError === undefined ? null : (
          <div className="mx-auto flex w-full max-w-6xl flex-col gap-2 px-4 pt-4 md:px-6 lg:px-8">
            <p className="text-sm font-medium text-destructive">{t("app.signOutFailed")}</p>
            <ProblemCard error={signOutError} onRetry={signOut} />
          </div>
        )}
        <main id="main" ref={mainRef} tabIndex={-1} className="flex flex-1 flex-col outline-none">
          <div className="mx-auto flex w-full max-w-6xl flex-col gap-6 p-4 md:p-6 lg:p-8">{children}</div>
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}
