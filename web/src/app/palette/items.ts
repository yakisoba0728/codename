// Pure logic for the command palette (SC-09): what can be opened, how a query
// narrows it, and how the objects of an organization are read. No React here.
// The palette only navigates, so every item is a route reference.
import { Globe, ListChecks, Package, ScrollText, type LucideIcon } from "lucide-react";
import type { ApiClient } from "../../api/client";
import { isAbortError } from "../../api/errors";
import { collectPages, mapLimit, type Collected } from "../../api/paging";
import type { Application, Cluster, Environment, Operation, Organization, Project, Server } from "../../api/types";
import { MESSAGES, type MessageKey } from "../../i18n/messages";
import { href, type ParsedRoute, type RouteRef } from "../../router/routes";
import { navEntries } from "../navigation";

export type ItemKind = "screen" | "organization" | "server" | "cluster" | "project" | "environment" | "app" | "operation";

/** Groups appear in this order. */
export const KIND_ORDER: readonly ItemKind[] = ["screen", "organization", "server", "cluster", "project", "environment", "app", "operation"];

export const GROUP_LABELS: Readonly<Record<ItemKind, MessageKey>> = {
  screen: "palette.group.screen",
  organization: "app.organization",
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
  /** Search by a copied identifier even if it does not occur in the display name. */
  uid?: string;
  /** Alternate screen names, including the other UI language. */
  aliases?: string;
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
  const target = href(to);
  const identity = kind === "project" ? extra.uid : target;
  return { key: `${kind}:${identity ?? target}`, href: target, kind, label, to, ...extra };
}

/** A screen's item. */
export function screenItem(entry: ScreenEntry, label: string): PaletteItem {
  const aliases = [MESSAGES.ko[entry.label], MESSAGES.en[entry.label], entry.to.name].join(" ");
  return { ...item("screen", entry.to, label), icon: entry.icon, aliases };
}

// ---------------------------------------------------------------------------
// Screens (the sidebar's entries)

export interface ScreenEntry {
  label: MessageKey;
  to: RouteRef;
  icon: LucideIcon;
}

/** The sidebar's screens, in its order (src/app/navigation.ts). Organization screens need an organization. */
export function screenEntries(orgId: string | undefined, route?: ParsedRoute): ScreenEntry[] {
  const screens: ScreenEntry[] = navEntries(orgId).map(({ label, icon, to }) => ({ label, icon, to }));
  // Only expose context links for the active organization. Construct fresh
  // params so a release ID or an unrelated query never travels with them.
  if (!orgId || !route || !("env" in route.params) || route.params.org !== orgId) return screens;
  const { org, project, env } = route.params;
  if (route.name !== "domains") {
    screens.push({ label: "screen.domains", icon: Globe, to: { name: "domains", params: { org, project, env } } });
  }
  if ("app" in route.params) {
    const { app } = route.params;
    const params = { org, project, env, app };
    if (route.name !== "app") screens.push({ label: "screen.app", icon: Package, to: { name: "app", params } });
    if (route.name !== "logs") screens.push({ label: "screen.logs", icon: ScrollText, to: { name: "logs", params } });
    screens.push({ label: "release.openOperations", icon: ListChecks, to: { name: "operations", query: { org, app } } });
  }
  return screens;
}

/** The session's visible organizations, without any additional list requests. */
export function organizationItems(orgs: readonly Organization[], current: string | undefined): PaletteItem[] {
  return orgs.filter(({ metadata }) => metadata.uid !== current).map(({ metadata }) =>
    item("organization", { name: "projects", params: { org: metadata.uid } }, metadata.name, { uid: metadata.uid }),
  );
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

// Match the bounded scans on the tunnels and secrets screens. Opening search
// must leave room for the current page's requests, even in a large organization.
const SCAN_CONCURRENCY = 6;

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
export async function loadObjects(
  client: ApiClient,
  orgId: string,
  signal: AbortSignal,
  onProgress?: (lists: ObjectLists) => void,
): Promise<ObjectsResult> {
  let lists = emptyLists(orgId);
  const publish = (patch: Partial<ObjectLists>) => {
    lists = { ...lists, ...patch };
    if (!signal.aborted) onProgress?.(lists);
  };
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
    publish({ projects });
    const shownProjects = projects.items.slice(0, LIMITS.projects);
    const perProject = await mapLimit(
      shownProjects,
      SCAN_CONCURRENCY,
      async (project) => {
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
      },
      signal,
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
    publish({ environments });
    const perEnv = await mapLimit(
      shownPairs,
      SCAN_CONCURRENCY,
      async ({ project, environment }) => {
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
      },
      signal,
    );
    const apps: Collected<{ project: Project; environment: Environment; app: Application }> = {
      items: perEnv.flatMap(({ project, environment, apps: a }) => a.items.map((app) => ({ project, environment, app }))),
      complete: environments.complete && shownPairs.length === pairs.length && perEnv.every(({ apps: a }) => a.complete),
    };
    return apps;
  };

  const [, , apps] = await Promise.all([
    run("servers", () =>
      collectPages(
        (pageToken) =>
          client.get("/api/v1/organizations/{orgId}/servers", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
        LIMITS.pages,
      ),
    ).then((servers) => publish({ servers })),
    run("clusters", () =>
      collectPages(
        (pageToken) =>
          client.get("/api/v1/organizations/{orgId}/clusters", { path: { orgId }, query: { pageSize: 100, pageToken }, signal }),
        LIMITS.pages,
      ),
    ).then((clusters) => publish({ clusters })),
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
    ).then((operations) => publish({ operations })),
  ]);

  const failed = [...new Set(failures.map((f) => f.key))];
  return {
    lists: { ...lists, apps },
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
    out.push(item("server", { name: "server", params: { org, server: s.metadata.uid } }, s.metadata.name, { uid: s.metadata.uid, phase: s.status.phase }));
  }
  for (const c of lists.clusters.items) {
    out.push(item("cluster", { name: "cluster", params: { org, cluster: c.metadata.uid } }, c.metadata.name, { uid: c.metadata.uid, phase: c.status.phase }));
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
        { uid: e.metadata.uid, detail: project.metadata.name, phase: e.status.phase },
      ),
    );
  }
  for (const { project, environment: e, app } of lists.apps.items) {
    out.push(
      item(
        "app",
        { name: "app", params: { org, project: project.metadata.uid, env: e.metadata.uid, app: app.metadata.uid } },
        app.metadata.name,
        { uid: app.metadata.uid, detail: `${project.metadata.name} / ${e.metadata.name}`, phase: app.status.phase },
      ),
    );
  }
  for (const op of lists.operations.items) {
    out.push(
      item("operation", { name: "operation", params: { operation: op.metadata.uid } }, op.metadata.name, {
        uid: op.metadata.uid,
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

interface SearchFields {
  kindLabel: string;
  label: string;
  parts: string[];
  other: string;
}

// Objects are immutable snapshots. Normalize and split their names only on
// the first keystroke, and let a discarded snapshot release its index.
const fieldsByItem = new WeakMap<PaletteItem, SearchFields>();

function searchFields(entry: PaletteItem, kindLabel: string): SearchFields {
  const known = fieldsByItem.get(entry);
  if (known?.kindLabel === kindLabel) return known;
  const label = entry.label.normalize("NFC").toLocaleLowerCase();
  const key = GROUP_LABELS[entry.kind];
  const fields = {
    kindLabel,
    label,
    parts: label.split(/[\s\-_./·]+/),
    other: [entry.detail, entry.phase, entry.uid, entry.aliases, kindLabel, MESSAGES.ko[key], MESSAGES.en[key]]
      .join(" ").normalize("NFC").toLocaleLowerCase(),
  };
  fieldsByItem.set(entry, fields);
  return fields;
}

/**
 * How well an item matches: undefined when some word matches nothing, else a
 * smaller number for a better match (label prefix, label word start, label
 * contains, other fields).
 */
export function matchScore(entry: PaletteItem, words: readonly string[], kindLabel: string): number | undefined {
  if (words.length === 0) return 0;
  const { label, parts, other } = searchFields(entry, kindLabel);
  let total = 0;
  for (const word of words) {
    if (label.startsWith(word)) total += 0;
    else if (parts.some((part) => part.startsWith(word))) total += 1;
    else if (label.includes(word)) total += 2;
    else if (other.includes(word)) total += 3;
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

interface RankedItem {
  entry: PaletteItem;
  score: number;
  recency: number;
}

function byRank(a: RankedItem, b: RankedItem): number {
  return a.score - b.score || a.recency - b.recency || a.entry.label.localeCompare(b.entry.label);
}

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
  const groups: Group[] = [];
  const shown = new Set<string>();
  if (words.length === 0 && recent.length) {
    // First item per href wins: screens come before the objects that share their page.
    const byHref = new Map<string, PaletteItem>();
    for (const entry of all) {
      if (recency.has(entry.href) && !byHref.has(entry.href)) byHref.set(entry.href, entry);
      if (byHref.size === recency.size) break;
    }
    const recents = recent
      .map((href) => byHref.get(href))
      .filter((e): e is PaletteItem => e !== undefined)
      .slice(0, 6);
    if (recents.length > 0) {
      groups.push({ heading: "palette.group.recent", kind: "recent", items: recents, hidden: 0 });
      for (const entry of recents) shown.add(entry.key);
    }
  }

  // Keep only the best eight results per object kind. A broad query may
  // match thousands of apps, most of which never reach the DOM.
  const buckets = new Map<ItemKind, { ranked: RankedItem[]; hidden: number }>();
  for (const entry of all) {
    if (shown.has(entry.key)) continue;
    const score = words.length ? matchScore(entry, words, kindLabel(entry.kind)) : 0;
    if (score === undefined) continue;
    let bucket = buckets.get(entry.kind);
    if (!bucket) {
      bucket = { ranked: [], hidden: 0 };
      buckets.set(entry.kind, bucket);
    }
    const next = { entry, score, recency: recency.get(entry.href) ?? Infinity };
    const ranked = bucket.ranked;
    if (entry.kind === "screen") {
      ranked.push(next);
      continue;
    }
    const last = ranked[GROUP_CAP - 1];
    if (last) {
      bucket.hidden++;
      if (byRank(next, last) >= 0) continue;
      ranked.pop();
    }
    const at = ranked.findIndex((other) => byRank(next, other) < 0);
    if (at === -1) ranked.push(next);
    else ranked.splice(at, 0, next);
  }
  for (const kind of KIND_ORDER) {
    const bucket = buckets.get(kind);
    if (!bucket) continue;
    // Screens keep the sidebar's order when nothing was typed.
    if (kind === "screen" && words.length > 0) bucket.ranked.sort(byRank);
    groups.push({
      heading: GROUP_LABELS[kind],
      kind,
      items: bucket.ranked.map((s) => s.entry),
      hidden: bucket.hidden,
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
