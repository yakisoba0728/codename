import {
  Activity,
  ArchiveRestore,
  BellRing,
  BookOpen,
  Cable,
  ClipboardCheck,
  KeyRound,
  ScrollText,
  ShieldCheck,
  Building2,
  Check,
  ChevronsUpDown,
  FolderKanban,
  LayoutDashboard,
  LogOut,
  Server,
  UserRound,
  type LucideIcon,
} from "lucide-react";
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
import type { MessageKey } from "@/i18n/messages";
import { Link } from "@/router/Link";
import { navigate } from "@/router/navigation";
import type { RouteRef } from "@/router/routes";
import { useAppContext } from "./AppContext";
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

interface Item {
  key: NavKey;
  label: MessageKey;
  icon: LucideIcon;
  to: RouteRef | undefined;
}

/**
 * Navigation (final/05 §9: overview, projects, infrastructure, operations;
 * settings arrives with SC-07 in v0.3), grouped under headings.
 */
function NavMain({ current }: { current: NavKey | null }) {
  const { t } = useI18n();
  const { currentOrg } = useAppContext();
  const { setOpenMobile } = useSidebar();
  const orgId = currentOrg?.metadata.uid;
  const groups: [MessageKey, Item[]][] = [
    [
      "nav.groupHome",
      [
        { key: "overview", label: "nav.overview", icon: LayoutDashboard, to: { name: "overview" } },
        {
          key: "projects",
          label: "nav.projects",
          icon: FolderKanban,
          to: orgId ? { name: "projects", params: { org: orgId } } : undefined,
        },
      ],
    ],
    [
      "nav.infrastructure",
      [
        {
          key: "infrastructure",
          label: "screen.servers",
          icon: Server,
          to: orgId ? { name: "servers", params: { org: orgId } } : undefined,
        },
        {
          key: "tunnels",
          label: "screen.tunnels",
          icon: Cable,
          to: orgId ? { name: "tunnels", params: { org: orgId } } : undefined,
        },
      ],
    ],
    [
      "nav.operations",
      [
        {
          key: "operations",
          label: "screen.operations",
          icon: Activity,
          to: { name: "operations", query: orgId ? { org: orgId } : {} },
        },
        {
          key: "approvals",
          label: "screen.approvals",
          icon: ClipboardCheck,
          to: orgId ? { name: "approvals", params: { org: orgId } } : undefined,
        },
      ],
    ],
    [
      "nav.settings",
      [
        {
          key: "security",
          label: "screen.security",
          icon: ShieldCheck,
          to: orgId ? { name: "security", params: { org: orgId } } : undefined,
        },
        { key: "audit", label: "screen.audit", icon: ScrollText, to: orgId ? { name: "audit", params: { org: orgId } } : undefined },
        { key: "secrets", label: "screen.secrets", icon: KeyRound, to: orgId ? { name: "secrets", params: { org: orgId } } : undefined },
        {
          key: "notifications",
          label: "screen.notifications",
          icon: BellRing,
          to: orgId ? { name: "notifications", params: { org: orgId } } : undefined,
        },
        { key: "backups", label: "screen.backups", icon: ArchiveRestore, to: { name: "backups" } },
      ],
    ],
    ["nav.groupHelp", [{ key: "setup", label: "nav.setup", icon: BookOpen, to: { name: "setup" } }]],
  ];
  return (
    <nav aria-label={t("app.mainNav")}>
      {groups.map(([heading, items]) => (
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
