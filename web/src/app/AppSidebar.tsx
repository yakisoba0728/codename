import { Building2, Check, ChevronsUpDown, LogOut, UserRound, X } from "lucide-react";
import { memo, useEffect, useMemo, useRef, type KeyboardEvent, type MouseEvent } from "react";
import { BrandMark } from "@/components/BrandMark";
import { Ident } from "@/components/Ident";
import { UntrustedText } from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  useSidebar,
} from "@/components/ui/sidebar";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Spinner } from "@/components/ui/spinner";
import type { Organization } from "@/api/types";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { navigate } from "@/router/navigation";
import { href } from "@/router/routes";
import { useAppContext } from "./AppContext";
import { navGroups, organizationTarget } from "./navigation";
import type { NavKey } from "./screens";

/**
 * The signed-in sidebar (shadcn sidebar, inset variant): organization switcher,
 * grouped navigation, and the account with sign-out. On narrow screens the
 * same content opens as a sheet from the top-bar trigger.
 */
export function AppSidebar({ current }: { current: NavKey | null }) {
  const { t } = useI18n();
  const { currentOrg } = useAppContext();
  const { isMobile, open, setOpenMobile } = useSidebar();
  // Off-canvas desktop links are still mounted during the slide transition.
  const inert = !isMobile && !open;
  return (
    <Sidebar variant="inset" sheetTitle={t("app.mainNav")} sheetDescription={t("app.mainNavDescription")}>
      <SidebarHeader inert={inert} className="flex-row items-center">
        <OrgSwitcher current={current} />
        {isMobile ? (
          <Button type="button" size="icon" variant="ghost" onClick={() => setOpenMobile(false)}>
            <X />
            <span className="sr-only">{t("app.mainNav")} · {t("palette.hintClose")}</span>
          </Button>
        ) : null}
      </SidebarHeader>
      <SidebarContent inert={inert} className="overscroll-contain">
        <NavMain current={current} orgId={currentOrg?.metadata.uid} />
      </SidebarContent>
      <SidebarFooter inert={inert} className="pb-[max(0.5rem,env(safe-area-inset-bottom))]">
        <NavAccount />
      </SidebarFooter>
      <SidebarRail aria-label={t("app.toggleSidebar")} title={t("app.toggleSidebar")} />
    </Sidebar>
  );
}

/** Leave the sheet open when a modified click opens a link in another tab. */
function useCloseOnNavigate() {
  const { setOpenMobile } = useSidebar();
  return (event: MouseEvent<HTMLAnchorElement>) => {
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    setOpenMobile(false);
  };
}

/** Organization switcher (shadcn team-switcher). */
function OrgSwitcher({ current }: { current: NavKey | null }) {
  const { t } = useI18n();
  const { orgs, currentOrg } = useAppContext();
  const { setOpenMobile } = useSidebar();
  const closeOnNavigate = useCloseOnNavigate();
  const switching = useRef(false);
  const heading = (
    <>
      <BrandMark />
      <span className="grid min-w-0 flex-1 text-left leading-tight">
        {currentOrg ? (
          <UntrustedText text={currentOrg.metadata.name} source="organization" truncate className="font-semibold" />
        ) : (
          <span className="truncate font-semibold">{t(orgs.length ? "app.switchOrganization" : "nav.overview")}</span>
        )}
        <span className="truncate text-xs text-sidebar-foreground/70">{t("app.name")}</span>
      </span>
    </>
  );
  if (orgs.length === 0) {
    return (
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton size="lg" asChild>
            <Link to={{ name: "overview" }} onClick={closeOnNavigate}>{heading}</Link>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    );
  }
  const choose = (org: Organization) => {
    const target = organizationTarget(org.metadata.uid, current);
    switching.current = href(target) !== window.location.hash;
    setOpenMobile(false);
    if (switching.current) navigate(target);
  };
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu onOpenChange={(open) => {
          if (open) switching.current = false;
        }}>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              title={t("app.switchOrganization")}
              aria-label={currentOrg ? `${t("app.switchOrganization")} · ${currentOrg.metadata.name}` : t("app.switchOrganization")}
              className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              {heading}
              <ChevronsUpDown className="ml-auto" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-56 rounded-lg"
            align="start"
            side="bottom"
            sideOffset={4}
            onCloseAutoFocus={(event) => {
              if (switching.current) event.preventDefault();
            }}
          >
            <DropdownMenuLabel className="text-xs text-muted-foreground">{t("app.organization")}</DropdownMenuLabel>
            <OrgOptions choose={choose} />
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}

/** Build the potentially long list only while the menu portal is mounted. */
function OrgOptions({ choose }: { choose: (org: Organization) => void }) {
  const { t } = useI18n();
  const { orgs, currentOrg, orgsComplete } = useAppContext();
  return (
    <>
      {orgs.map((org) => (
        <DropdownMenuItem
          key={org.metadata.uid}
          textValue={org.metadata.name}
          aria-current={org.metadata.uid === currentOrg?.metadata.uid ? "true" : undefined}
          onSelect={() => choose(org)}
          className="gap-2 p-2 max-md:min-h-11"
        >
          <span className="flex size-6 shrink-0 items-center justify-center rounded-md border">
            <Building2 className="size-3.5" />
          </span>
          <UntrustedText text={org.metadata.name} source="organization" truncate />
          {org.metadata.uid === currentOrg?.metadata.uid ? <Check className="ml-auto" /> : null}
        </DropdownMenuItem>
      ))}
      {orgsComplete ? null : (
        <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">
          {t("app.orgsPartial")}
        </DropdownMenuLabel>
      )}
    </>
  );
}

/** Native links keep their usual tab order and modified-click behavior. */
function moveBetweenLinks(event: KeyboardEvent<HTMLElement>) {
  if (event.defaultPrevented || event.nativeEvent.isComposing || event.ctrlKey || event.altKey || event.metaKey || event.shiftKey) return;
  if (!["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
  const links = [...event.currentTarget.querySelectorAll<HTMLAnchorElement>("a")];
  const at = links.findIndex((link) => link === event.target);
  if (at < 0) return;
  event.preventDefault();
  const delta = event.key === "ArrowUp" ? -1 : 1;
  const next = event.key === "Home" ? 0 : event.key === "End" ? links.length - 1 : (at + delta + links.length) % links.length;
  links[next]?.focus();
}

/** Navigation, grouped under headings (the list is src/app/navigation.ts, shared with the palette). */
const NavMain = memo(function NavMain({ current, orgId }: { current: NavKey | null; orgId: string | undefined }) {
  const { t } = useI18n();
  const nav = useRef<HTMLElement>(null);
  const { isMobile, open, openMobile } = useSidebar();
  const closeOnNavigate = useCloseOnNavigate();
  const groups = useMemo(() => navGroups(orgId), [orgId]);
  const visible = isMobile ? openMobile : open;
  useEffect(() => {
    if (visible) nav.current?.querySelector<HTMLElement>('[aria-current="page"]')?.scrollIntoView?.({ block: "nearest" });
  }, [current, visible]);
  return (
    <nav ref={nav} aria-label={t("app.mainNav")} onKeyDown={moveBetweenLinks}>
      {groups.map(({ heading, items }) => (
        <SidebarGroup key={heading}>
          <SidebarGroupLabel>{t(heading)}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {items.map(({ key, label, icon: Icon, to }) =>
                to ? (
                  <SidebarMenuItem key={key}>
                    <SidebarMenuButton asChild isActive={key === current} className="max-md:h-11">
                      <Link
                        to={to}
                        aria-current={key === current ? "page" : undefined}
                        onClick={closeOnNavigate}
                      >
                        <Icon />
                        <span>{t(label)}</span>
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ) : null,
              )}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      ))}
    </nav>
  );
});

/** The signed-in admin session and sign-out (shadcn nav-user, without a menu: there is one action). */
function NavAccount() {
  const { t } = useI18n();
  const { session, signOut, signingOut } = useAppContext();
  const { setOpenMobile } = useSidebar();
  return (
    <div className="flex items-center gap-2 rounded-lg border border-sidebar-border bg-sidebar-accent/40 p-2">
      <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-sidebar-accent text-sidebar-accent-foreground">
        <UserRound className="size-4" />
      </span>
      <span className="grid min-w-0 flex-1 text-left text-sm leading-tight">
        <span className="truncate font-medium">{t("app.account")}</span>
        <Ident value={session.subjectRef} className="max-w-full text-xs text-sidebar-foreground/70" />
      </span>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            className="max-md:size-10"
            disabled={signingOut}
            aria-busy={signingOut}
            onClick={() => {
              setOpenMobile(false);
              signOut();
            }}
          >
            {signingOut ? <Spinner /> : <LogOut />}
            <span className="sr-only">{t("app.signOut")}</span>
          </Button>
        </TooltipTrigger>
        <TooltipContent side="top">{t("app.signOut")}</TooltipContent>
      </Tooltip>
    </div>
  );
}
