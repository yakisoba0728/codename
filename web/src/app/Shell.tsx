import { useEffect, useRef, type ReactNode, type RefObject } from "react";
import { ProblemCard } from "@/components/ProblemCard";
import { Separator } from "@/components/ui/separator";
import { SidebarInset, SidebarProvider, SidebarTrigger, useSidebar } from "@/components/ui/sidebar";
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
  const signOutFailure = useRef<HTMLParagraphElement>(null);

  useEffect(() => {
    if (signOutError !== undefined) signOutFailure.current?.focus();
  }, [signOutError]);

  return (
    <SidebarProvider>
      <SkipLink target={mainRef} />
      <AppSidebar current={nav} />
      <SidebarInset className="@container/shell min-w-0">
        <header className="sticky top-0 z-10 flex min-h-14 shrink-0 flex-wrap items-center gap-x-1 border-b bg-background/95 px-2 py-1 backdrop-blur md:rounded-t-xl @xl/shell:flex-nowrap @xl/shell:gap-x-2 @xl/shell:px-4">
          <NavigationTrigger location={location} main={mainRef} />
          <Separator orientation="vertical" className="mr-1 hidden data-[orientation=vertical]:h-4 @xl/shell:block" />
          <Breadcrumbs route={route} orgs={orgs} title={title} />
          <div className="ml-auto flex shrink-0 items-center gap-1">
            <CommandPalette location={location} />
            <ExposureIndicator access={access} />
            <Separator orientation="vertical" className="mx-1 hidden data-[orientation=vertical]:h-4 @xl/shell:block" />
            <ThemeToggle />
            <LanguageToggle onToggle={onToggleLocale} />
          </div>
        </header>
        <InstanceAlerts access={access} />
        {signOutError === undefined ? null : (
          <div className="mx-auto flex w-full max-w-6xl flex-col gap-2 px-4 pt-4 md:px-6 lg:px-8">
            <p ref={signOutFailure} tabIndex={-1} className="scroll-mt-24 text-sm font-medium text-destructive">{t("app.signOutFailed")}</p>
            <ProblemCard error={signOutError} onRetry={signOut} />
          </div>
        )}
        <main id="main" ref={mainRef} tabIndex={-1} className="flex min-w-0 flex-1 scroll-mt-24 flex-col outline-none [&_h1]:scroll-mt-28">
          <div className="mx-auto flex w-full max-w-6xl flex-col gap-6 p-4 md:p-6 lg:p-8">{children}</div>
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}

/** The mobile sheet has no Radix trigger of its own to restore focus to. */
function NavigationTrigger({ location, main }: { location: string; main: RefObject<HTMLElement | null> }) {
  const { t } = useI18n();
  const { isMobile, open, openMobile, setOpenMobile } = useSidebar();
  const trigger = useRef<HTMLButtonElement>(null);
  const previous = useRef({ location, openMobile, open });

  useEffect(() => {
    const before = previous.current;
    // Also dismiss on Back/Forward or when crossing the desktop breakpoint.
    // Keep the previous location until the sheet releases its focus trap.
    if (openMobile && (!isMobile || location !== before.location)) {
      setOpenMobile(false);
      return;
    }
    previous.current = { location, openMobile, open };
    if (before.location !== location) {
      const heading = main.current?.querySelector<HTMLElement>("h1");
      (heading ?? main.current)?.focus();
    } else if (before.openMobile && !openMobile && isMobile) {
      trigger.current?.focus();
    } else if (!isMobile && before.open && !open) {
      const active = document.activeElement;
      if (active === document.body || active?.closest("[data-sidebar]")) trigger.current?.focus();
    }
  }, [location, main, openMobile, open, isMobile, setOpenMobile]);

  return (
    <SidebarTrigger
      ref={trigger}
      className="size-10 max-[23rem]:size-9 md:size-8 @xl/shell:-ml-1"
      label={t("app.toggleSidebar")}
      title={t("app.toggleSidebar")}
      aria-expanded={isMobile ? openMobile : open}
      aria-keyshortcuts="Control+B Meta+B"
    />
  );
}
