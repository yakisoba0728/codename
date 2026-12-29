// The navigation list: one source for the sidebar (grouped, src/app/AppSidebar.tsx)
// and the command palette's screens (flat, src/app/palette/items.ts). An entry
// whose screen needs an organization has no target until one is chosen.
import {
  Activity,
  ArchiveRestore,
  BellRing,
  BookOpen,
  Cable,
  ClipboardCheck,
  FolderKanban,
  KeyRound,
  LayoutDashboard,
  ScrollText,
  Server,
  ShieldCheck,
  Users,
  type LucideIcon,
} from "lucide-react";
import type { MessageKey } from "../i18n/messages";
import type { ParsedRoute, RouteRef } from "../router/routes";
import type { NavKey } from "./screens";

export interface NavEntry {
  key: NavKey;
  label: MessageKey;
  icon: LucideIcon;
  /** Undefined while the screen needs an organization and none is chosen. */
  to: RouteRef | undefined;
}

export interface NavGroup {
  heading: MessageKey;
  items: NavEntry[];
}

/** Operations links carry their organization in the query instead of the path. */
export function routeOrganization(route: ParsedRoute): string | undefined {
  if (route.name === "operations") return route.query.org || undefined;
  return "org" in route.params ? route.params.org : undefined;
}

/**
 * The sidebar's groups (final/05 §9: home, infrastructure, operations,
 * settings, help), in order. Organization screens point at `orgId`.
 */
export function navGroups(orgId: string | undefined): NavGroup[] {
  const inOrg = (to: (org: string) => RouteRef): RouteRef | undefined => (orgId ? to(orgId) : undefined);
  const groups: NavGroup[] = [
    {
      heading: "nav.groupHome",
      items: [
        { key: "overview", label: "nav.overview", icon: LayoutDashboard, to: { name: "overview" } },
        { key: "projects", label: "nav.projects", icon: FolderKanban, to: inOrg((org) => ({ name: "projects", params: { org } })) },
      ],
    },
    {
      heading: "nav.infrastructure",
      items: [
        { key: "infrastructure", label: "screen.servers", icon: Server, to: inOrg((org) => ({ name: "servers", params: { org } })) },
        { key: "tunnels", label: "screen.tunnels", icon: Cable, to: inOrg((org) => ({ name: "tunnels", params: { org } })) },
      ],
    },
    {
      heading: "nav.operations",
      items: [
        // The operations list works without an organization (it then lists all).
        { key: "operations", label: "screen.operations", icon: Activity, to: { name: "operations", ...(orgId ? { query: { org: orgId } } : {}) } },
        { key: "approvals", label: "screen.approvals", icon: ClipboardCheck, to: inOrg((org) => ({ name: "approvals", params: { org } })) },
      ],
    },
    {
      heading: "nav.settings",
      items: [
        { key: "security", label: "screen.security", icon: ShieldCheck, to: inOrg((org) => ({ name: "security", params: { org } })) },
        { key: "members", label: "screen.members", icon: Users, to: inOrg((org) => ({ name: "members", params: { org } })) },
        { key: "audit", label: "screen.audit", icon: ScrollText, to: inOrg((org) => ({ name: "audit", params: { org } })) },
        { key: "secrets", label: "screen.secrets", icon: KeyRound, to: inOrg((org) => ({ name: "secrets", params: { org } })) },
        { key: "notifications", label: "screen.notifications", icon: BellRing, to: inOrg((org) => ({ name: "notifications", params: { org } })) },
        // Backups are installation-scoped: no organization needed.
        { key: "backups", label: "screen.backups", icon: ArchiveRestore, to: { name: "backups" } },
      ],
    },
    { heading: "nav.groupHelp", items: [{ key: "setup", label: "nav.setup", icon: BookOpen, to: { name: "setup" } }] },
  ];
  return groups.filter((group) => group.items.some((entry) => entry.to));
}

/** The entries that can be opened now, flat and in the sidebar's order. */
export function navEntries(orgId: string | undefined): (NavEntry & { to: RouteRef })[] {
  return navGroups(orgId)
    .flatMap((group) => group.items)
    .filter((entry): entry is NavEntry & { to: RouteRef } => entry.to !== undefined);
}

/** Stay in the same section across organizations, dropping object IDs and filters. */
export function organizationTarget(org: string, current: NavKey | null): RouteRef {
  const target = navEntries(org).find((entry) => entry.key === current)?.to;
  if (target && (target.params || target.name === "operations")) return target;
  return { name: "projects", params: { org } };
}
