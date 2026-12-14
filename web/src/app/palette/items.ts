// Pure logic for the command palette (SC-09): what can be opened, how a query
// narrows it, and how the objects of an organization are read. No React here.
// The palette only navigates, so every item is a route reference.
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
  Server as ServerIcon,
  ShieldCheck,
  type LucideIcon,
} from "lucide-react";
import type { ApiClient } from "../../api/client";
import { isAbortError } from "../../api/errors";
import { collectPages, type Collected } from "../../api/paging";
import type { Application, Cluster, Environment, Operation, Project, Server } from "../../api/types";
import type { MessageKey } from "../../i18n/messages";
import { href, type RouteRef } from "../../router/routes";

export type ItemKind = "screen" | "server" | "cluster" | "project" | "environment" | "app" | "operation";

/** Groups appear in this order. */
export const KIND_ORDER: readonly ItemKind[] = ["screen", "server", "cluster", "project", "environment", "app", "operation"];

export const GROUP_LABELS: Readonly<Record<ItemKind, MessageKey>> = {
  screen: "palette.group.screen",
  server: "palette.group.server",
  cluster: "palette.group.cluster",
  project: "palette.group.project",
  environment: "palette.group.environment",
  app: "palette.group.app",
  operation: "palette.group.operation",
};

export interface PaletteItem {
  /** Unique among the palette's items (several projects open the same list screen). */
  key: string;
  /** The target's href: the same string as the location while that page is open. */
  href: string;
  kind: ItemKind;
  /** A translated screen name, or an object name from the API (untrusted). */
  label: string;
  /** Machine values shown beside the label (path, phase); never translated. */
  detail?: string;
  /** An API phase shown as a badge. */
  phase?: string;
  /** A screen's own icon; objects use their kind's. */
  icon?: LucideIcon;
  to: RouteRef;
}

function item(
  kind: ItemKind,
  to: RouteRef,
  label: string,
  extra: { detail?: string; phase?: string; uid?: string } = {},
): PaletteItem {
  const { uid, ...rest } = extra;
  const target = href(to);
  return { key: `${kind}:${uid ?? target}`, href: target, kind, label, to, ...rest };
}

/** A screen's item. */
export function screenItem(entry: ScreenEntry, label: string): PaletteItem {
  return { ...item("screen", entry.to, label), icon: entry.icon };
}

// ---------------------------------------------------------------------------
// Screens (the sidebar's entries)

export interface ScreenEntry {
  label: MessageKey;
  to: RouteRef;
  icon: LucideIcon;
}

/** The sidebar's screens, in its order. Organization screens need an organization. */
export function screenEntries(orgId: string | undefined): ScreenEntry[] {
  const orgScreens: ScreenEntry[] = orgId
    ? [
        { label: "nav.projects", icon: FolderKanban, to: { name: "projects", params: { org: orgId } } },
        { label: "screen.servers", icon: ServerIcon, to: { name: "servers", params: { org: orgId } } },
        { label: "screen.tunnels", icon: Cable, to: { name: "tunnels", params: { org: orgId } } },
        { label: "screen.operations", icon: Activity, to: { name: "operations", query: { org: orgId } } },
        { label: "screen.approvals", icon: ClipboardCheck, to: { name: "approvals", params: { org: orgId } } },
        { label: "screen.security", icon: ShieldCheck, to: { name: "security", params: { org: orgId } } },
        { label: "screen.audit", icon: ScrollText, to: { name: "audit", params: { org: orgId } } },
        { label: "screen.secrets", icon: KeyRound, to: { name: "secrets", params: { org: orgId } } },
        { label: "screen.notifications", icon: BellRing, to: { name: "notifications", params: { org: orgId } } },
      ]
    : [{ label: "screen.operations", icon: Activity, to: { name: "operations" } }];
  return [
    { label: "nav.overview", icon: LayoutDashboard, to: { name: "overview" } },
    ...orgScreens,
    { label: "screen.backups", icon: ArchiveRestore, to: { name: "backups" } },
    { label: "nav.setup", icon: BookOpen, to: { name: "setup" } },
  ];
}

// ---------------------------------------------------------------------------
// Objects

/** What the palette reads of one organization, each list with its own outcome. */
export interface ObjectLists {
  orgId: string;
  servers: Collected<Server>;
  clusters: Collected<Cluster>;
  projects: Collected<Project>;
  environments: Collected<{ project: Project; environment: Environment }>;
  apps: Collected<{ project: Project; environment: Environment; app: Application }>;
  operations: Collected<Operation>;
}

export type ListKey = "servers" | "clusters" | "projects" | "environments" | "apps" | "operations";

export interface ObjectsResult {
  lists: ObjectLists;
  /** The lists that could not be read; the others are still searched. */
  failed: ListKey[];
  /** The first failure, so the palette can show its stable code. */
  error: unknown;
}

/** Page and count caps: the palette reads a front of each list, not everything. */
export const LIMITS = { pages: 3, environmentPages: 1, appPages: 1, projects: 50, environments: 60, operationPages: 1, operationSize: 50 } as const;

function none<T>(): Collected<T> {
  return { items: [], complete: true };
}

export function emptyLists(orgId: string): ObjectLists {
  return {
    orgId,
    servers: none(),
    clusters: none(),
    projects: none(),
    environments: none(),
    apps: none(),
    operations: none(),
  };
}

/**
 * Reads the organization's objects with the existing list operations (paged,
 * capped). A list that fails does not stop the others; an abort stops all.
 */
export async function loadObjects(client: ApiClient, orgId: string, signal: AbortSignal): Promise<ObjectsResult> {
  const failures: { key: ListKey; error: unknown }[] = [];
  const run = async <T>(key: ListKey, load: () => Promise<Collected<T>>): Promise<Collected<T>> => {
    try {
      return await load();
    } catch (error) {
      if (signal.aborted || isAbortError(error)) throw error;
      failures.push({ key, error });
      return { items: [], complete: true };
    }
  };

  const projectsAndBelow = async () => {
    const projects = await run("projects", () =>
      collectPages(
        (pageToken) =>
          client.get("/api/v1/organizations/{orgId}/projects", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
        LIMITS.pages,
      ),
    );
    const shownProjects = projects.items.slice(0, LIMITS.projects);
    const perProject = await Promise.all(
      shownProjects.map(async (project) => {
        const projectId = project.metadata.uid;
        const envs = await run("environments", () =>
          collectPages(
            (pageToken) =>
              client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments", {
                path: { orgId, projectId },
                query: { pageSize: 100, pageToken },
                signal,
              }),
            LIMITS.environmentPages,
          ),
        );
        return { project, envs };
      }),
    );
    const pairs = perProject.flatMap(({ project, envs }) => envs.items.map((environment) => ({ project, environment })));
    const shownPairs = pairs.slice(0, LIMITS.environments);
    const environments: Collected<{ project: Project; environment: Environment }> = {
      items: pairs,
      complete:
        projects.complete &&
        shownProjects.length === projects.items.length &&
        perProject.every(({ envs }) => envs.complete),
    };
    const perEnv = await Promise.all(
      shownPairs.map(async ({ project, environment }) => {
        const projectId = project.metadata.uid;
        const environmentId = environment.metadata.uid;
        const apps = await run("apps", () =>
          collectPages(
            (pageToken) =>
              client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications", {
                path: { orgId, projectId, environmentId },
                query: { pageSize: 100, pageToken },
                signal,
              }),
            LIMITS.appPages,
          ),
        );
        return { project, environment, apps };
      }),
    );
    const apps: Collected<{ project: Project; environment: Environment; app: Application }> = {
      items: perEnv.flatMap(({ project, environment, apps: a }) => a.items.map((app) => ({ project, environment, app }))),
      complete: environments.complete && shownPairs.length === pairs.length && perEnv.every(({ apps: a }) => a.complete),
    };
    return { projects, environments, apps };
  };

  const [servers, clusters, tree, operations] = await Promise.all([
    run("servers", () =>
      collectPages(
        (pageToken) =>
          client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
        LIMITS.pages,
      ),
    ),
    run("clusters", () =>
      collectPages(
        (pageToken) =>
          client.get("/api/v1/organizations/{orgId}/clusters", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
        LIMITS.pages,
      ),
    ),
    projectsAndBelow(),
    run("operations", () =>
      collectPages(
        (pageToken) =>
          client.get("/api/v1/operations", {
            query: { organizationRef: orgId, pageSize: LIMITS.operationSize, pageToken },
            signal,
          }),
        LIMITS.operationPages,
      ),
    ),
  ]);

  const failed = [...new Set(failures.map((f) => f.key))];
  return {
    lists: { orgId, servers, clusters, ...tree, operations },
    failed,
    error: failures[0]?.error,
  };
}

/** True when any list was cut off at its cap. */
export function isPartial(lists: ObjectLists): boolean {
  return Object.values(lists).some((v) => typeof v === "object" && v !== null && "complete" in v && !(v as Collected<unknown>).complete);
}

/** The items for every loaded object, unsorted. Names are untrusted: show them only as text. */
export function objectItems(lists: ObjectLists): PaletteItem[] {
  const org = lists.orgId;
  const out: PaletteItem[] = [];
  for (const s of lists.servers.items) {
    out.push(item("server", { name: "server", params: { org, server: s.metadata.uid } }, s.metadata.name, { phase: s.status.phase }));
  }
  for (const c of lists.clusters.items) {
    out.push(item("cluster", { name: "cluster", params: { org, cluster: c.metadata.uid } }, c.metadata.name, { phase: c.status.phase }));
  }
  for (const p of lists.projects.items) {
    out.push(item("project", { name: "projects", params: { org } }, p.metadata.name, { phase: p.status.phase, uid: p.metadata.uid }));
  }
  for (const { project, environment: e } of lists.environments.items) {
    out.push(
      item(
        "environment",
        { name: "environment", params: { org, project: project.metadata.uid, env: e.metadata.uid } },
        e.metadata.name,
        { detail: project.metadata.name, phase: e.status.phase },
      ),
    );
  }
  for (const { project, environment: e, app } of lists.apps.items) {
    out.push(
      item(
        "app",
        { name: "app", params: { org, project: project.metadata.uid, env: e.metadata.uid, app: app.metadata.uid } },
        app.metadata.name,
        { detail: `${project.metadata.name} / ${e.metadata.name}`, phase: app.status.phase },
      ),
    );
  }
  for (const op of lists.operations.items) {
    out.push(
      item("operation", { name: "operation", params: { operation: op.metadata.uid } }, op.metadata.name, {
        detail: op.spec.type,
        phase: op.status.phase,
      }),
    );
  }
  return out;
}

// ---------------------------------------------------------------------------
// Filtering and grouping

/** Lower-cased, NFC-normalised words of a query. */
export function queryWords(query: string): string[] {
  return query.normalize("NFC").toLocaleLowerCase().split(/\s+/).filter(Boolean);
}

function haystacks(entry: PaletteItem, kindLabel: string): string[] {
  return [entry.label, entry.detail ?? "", entry.phase ?? "", kindLabel].map((s) => s.normalize("NFC").toLocaleLowerCase());
}

/**
 * How well an item matches: undefined when some word matches nothing, else a
 * smaller number for a better match (label prefix, label word start, label
 * contains, other fields).
 */
export function matchScore(entry: PaletteItem, words: readonly string[], kindLabel: string): number | undefined {
  if (words.length === 0) return 0;
  const [label = "", ...rest] = haystacks(entry, kindLabel);
  let total = 0;
  for (const word of words) {
    if (label.startsWith(word)) total += 0;
    else if (label.split(/[\s\-_./]+/).some((part) => part.startsWith(word))) total += 1;
    else if (label.includes(word)) total += 2;
    else if (rest.some((field) => field.includes(word))) total += 3;
    else return undefined;
  }
  return total;
}

export interface Group {
  /** Message key of the heading. */
  heading: MessageKey;
  kind: ItemKind | "recent";
  items: PaletteItem[];
  /** How many matched beyond the group's cap. */
  hidden: number;
}

export const GROUP_CAP = 8;

/**
 * The visible groups for a query. With no query the recently visited items
 * come first (and are not repeated below). Screens are never capped; each
 * object kind shows at most GROUP_CAP items and says how many are hidden.
 */
export function buildGroups(
  all: readonly PaletteItem[],
  query: string,
  recent: readonly string[],
  kindLabel: (kind: ItemKind) => string,
): Group[] {
  const words = queryWords(query);
  const recency = new Map(recent.map((href, index) => [href, index]));
  const scored: { entry: PaletteItem; score: number }[] = [];
  for (const entry of all) {
    const score = matchScore(entry, words, kindLabel(entry.kind));
    if (score !== undefined) scored.push({ entry, score });
  }
  const byRank = (a: { entry: PaletteItem; score: number }, b: { entry: PaletteItem; score: number }) =>
    a.score - b.score ||
    (recency.get(a.entry.href) ?? Infinity) - (recency.get(b.entry.href) ?? Infinity) ||
    a.entry.label.localeCompare(b.entry.label);

  const groups: Group[] = [];
  let pool = scored;
  if (words.length === 0) {
    // First item per href wins: screens come before the objects that share their page.
    const byHref = new Map<string, PaletteItem>();
    for (const { entry } of scored) if (!byHref.has(entry.href)) byHref.set(entry.href, entry);
    const recents = recent
      .map((href) => byHref.get(href))
      .filter((e): e is PaletteItem => e !== undefined)
      .slice(0, 6);
    if (recents.length > 0) {
      groups.push({ heading: "palette.group.recent", kind: "recent", items: recents, hidden: 0 });
      const shown = new Set(recents.map((e) => e.key));
      pool = scored.filter((s) => !shown.has(s.entry.key));
    }
  }
  for (const kind of KIND_ORDER) {
    const ranked = pool.filter((s) => s.entry.kind === kind);
    // Screens keep the sidebar's order when nothing was typed.
    if (!(kind === "screen" && words.length === 0)) ranked.sort(byRank);
    if (ranked.length === 0) continue;
    const cap = kind === "screen" ? ranked.length : GROUP_CAP;
    groups.push({
      heading: GROUP_LABELS[kind],
      kind,
      items: ranked.slice(0, cap).map((s) => s.entry),
      hidden: Math.max(0, ranked.length - cap),
    });
  }
  return groups;
}

/** Records a visit (an href): most recent first, no repeats, at most `max` kept. */
export function pushRecent(recent: readonly string[], href: string, max = 12): string[] {
  return [href, ...recent.filter((r) => r !== href)].slice(0, max);
}

/** Moves an index through `count` options, wrapping at both ends. */
export function moveIndex(current: number, delta: 1 | -1, count: number): number {
  if (count === 0) return -1;
  if (current < 0) return delta === 1 ? 0 : count - 1;
  return (current + delta + count) % count;
}
