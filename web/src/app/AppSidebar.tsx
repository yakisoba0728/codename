import { Building2, Check, ChevronsUpDown, LogOut, UserRound } from "lucide-react";
import { BrandMark } from "@/components/BrandMark";
import { Ident } from "@/components/Ident";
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
import type { Organization } from "@/api/types";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { navigate } from "@/router/navigation";
import { useAppContext } from "./AppContext";
import { navGroups } from "./navigation";
import type { NavKey } from "./screens";

/**
 * The signed-in sidebar (shadcn sidebar, inset variant): organization switcher,
 * grouped navigation, and the account with sign-out. On narrow screens the
 * same content opens as a sheet from the top-bar trigger.
 */
export function AppSidebar({ current }: { current: NavKey | null }) {
  const { t } = useI18n();
  return (
    <Sidebar variant="inset" sheetTitle={t("app.mainNav")} sheetDescription={t("app.mainNavDescription")}>
      <SidebarHeader>
        <OrgSwitcher />
      </SidebarHeader>
      <SidebarContent>
        <NavMain current={current} />
      </SidebarContent>
      <SidebarFooter>
        <NavAccount />
      </SidebarFooter>
      <SidebarRail aria-label={t("app.toggleSidebar")} title={t("app.toggleSidebar")} />
    </Sidebar>
  );
}

/** Organization switcher (shadcn team-switcher). Choosing one opens its projects, as before. */
function OrgSwitcher() {
  const { t } = useI18n();
  const { orgs, orgsComplete, currentOrg } = useAppContext();
  const { setOpenMobile } = useSidebar();
  const heading = (
    <>
      <BrandMark />
      <span className="grid min-w-0 flex-1 text-left leading-tight">
        <span className="truncate font-semibold">{currentOrg?.metadata.name ?? t("app.name")}</span>
        <span className="truncate text-xs text-sidebar-foreground/70">{t("app.name")}</span>
      </span>
    </>
  );
  if (!currentOrg) {
    return (
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton size="lg" asChild>
            <Link to={{ name: "overview" }}>{heading}</Link>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    );
  }
  const choose = (org: Organization) => {
    setOpenMobile(false);
    navigate({ name: "projects", params: { org: org.metadata.uid } });
  };
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              title={t("app.switchOrganization")}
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
          >
            <DropdownMenuLabel className="text-xs text-muted-foreground">{t("app.organization")}</DropdownMenuLabel>
            {orgs.map((org) => (
              <DropdownMenuItem key={org.metadata.uid} onSelect={() => choose(org)} className="gap-2 p-2">
                <span className="flex size-6 items-center justify-center rounded-md border">
                  <Building2 className="size-3.5" />
                </span>
                <span className="truncate">{org.metadata.name}</span>
                {org.metadata.uid === currentOrg.metadata.uid ? <Check className="ml-auto" /> : null}
              </DropdownMenuItem>
            ))}
            {orgsComplete ? null : (
              <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">
                {t("app.orgsPartial")}
              </DropdownMenuLabel>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}

/** Navigation, grouped under headings (the list is src/app/navigation.ts, shared with the palette). */
function NavMain({ current }: { current: NavKey | null }) {
  const { t } = useI18n();
  const { currentOrg } = useAppContext();
  const { setOpenMobile } = useSidebar();
  const groups = navGroups(currentOrg?.metadata.uid);
  return (
    <nav aria-label={t("app.mainNav")}>
      {groups.map(({ heading, items }) => (
        <SidebarGroup key={heading}>
          <SidebarGroupLabel>{t(heading)}</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {items.map(({ key, label, icon: Icon, to }) =>
                to ? (
                  <SidebarMenuItem key={key}>
                    <SidebarMenuButton asChild isActive={key === current}>
                      <Link
                        to={to}
                        aria-current={key === current ? "page" : undefined}
                        onClick={() => setOpenMobile(false)}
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
}

/** The signed-in admin session and sign-out (shadcn nav-user, without a menu: there is one action). */
function NavAccount() {
  const { t } = useI18n();
  const { session, signOut } = useAppContext();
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
          <Button type="button" variant="ghost" size="icon-sm" onClick={signOut}>
            <LogOut />
            <span className="sr-only">{t("app.signOut")}</span>
          </Button>
        </TooltipTrigger>
        <TooltipContent side="top">{t("app.signOut")}</TooltipContent>
      </Tooltip>
    </div>
  );
}
