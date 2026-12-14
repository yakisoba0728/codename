import { describe, expect, it } from "vitest";
import { cluster, ENV_ID, environment, ORG_ID, project, PROJECT_ID, server } from "../../../test/fixtures";
import {
  buildGroups,
  GROUP_CAP,
  matchScore,
  moveIndex,
  objectItems,
  pushRecent,
  queryWords,
  screenEntries,
  screenItem,
  emptyLists,
  type PaletteItem,
} from "./items";

const kindLabel = (kind: string) => ({ screen: "화면", server: "서버", cluster: "클러스터", project: "프로젝트", environment: "환경", app: "앱", operation: "작업" })[kind] ?? kind;

const entry = (kind: PaletteItem["kind"], label: string, extra: Partial<PaletteItem> = {}): PaletteItem => ({
  key: `${kind}:${label}`,
  href: `#/${kind}/${label}`,
  kind,
  label,
  to: { name: "overview" },
  ...extra,
});

describe("screenEntries", () => {
  it("lists every sidebar screen of an organization", () => {
    const entries = screenEntries(ORG_ID);
    expect(entries.map((e) => e.label)).toEqual([
      "nav.overview",
      "nav.projects",
      "screen.servers",
      "screen.tunnels",
      "screen.operations",
      "screen.approvals",
      "screen.security",
      "screen.audit",
      "screen.secrets",
      "screen.notifications",
      "screen.backups",
      "nav.setup",
    ]);
  });

  it("leaves out organization screens when there is no organization", () => {
    expect(screenEntries(undefined).map((e) => e.to.name)).toEqual(["overview", "operations", "backups", "setup"]);
  });
});

describe("objectItems", () => {
  it("builds route references with the ids the lists carry", () => {
    const p = project(PROJECT_ID, "storefront");
    const e = environment(ENV_ID, "production", PROJECT_ID);
    const lists = {
      ...emptyLists(ORG_ID),
      servers: { items: [server("s1", "web-1", "Ready")], complete: true },
      clusters: { items: [cluster("c1", "prod-k3s", "Ready")], complete: true },
      projects: { items: [p], complete: true },
      environments: { items: [{ project: p, environment: e }], complete: true },
    };
    const items = objectItems(lists);
    expect(items.map((i) => [i.kind, i.label, i.phase])).toEqual([
      ["server", "web-1", "Ready"],
      ["cluster", "prod-k3s", "Ready"],
      ["project", "storefront", "Ready"],
      ["environment", "production", "Ready"],
    ]);
    expect(items[0]?.href).toBe(`#/orgs/${ORG_ID}/servers/s1`);
    expect(items[1]?.href).toBe(`#/orgs/${ORG_ID}/clusters/c1`);
    expect(items[3]?.href).toBe(`#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}`);
    expect(items[3]?.detail).toBe("storefront");
  });
});

describe("keys", () => {
  it("are unique even though every project opens the same list screen", () => {
    const lists = {
      ...emptyLists(ORG_ID),
      projects: { items: [project("p1", "a"), project("p2", "b")], complete: true },
    };
    const all = [...screenEntries(ORG_ID).map((e) => screenItem(e, "x")), ...objectItems(lists)];
    expect(new Set(all.map((i) => i.key)).size).toBe(all.length);
    // and a visit to that screen is remembered as the screen, not as every project
    const [group] = buildGroups(all, "", [`#/orgs/${ORG_ID}/projects`], (k) => k);
    expect(group?.kind).toBe("recent");
    expect(group?.items.map((i) => i.kind)).toEqual(["screen"]);
  });
});

describe("matching", () => {
  it("splits and lower-cases the query, and needs every word", () => {
    expect(queryWords("  Web   PROD ")).toEqual(["web", "prod"]);
    const e = entry("server", "web-prod-1", { phase: "Ready" });
    expect(matchScore(e, queryWords("web prod"), "서버")).toBeDefined();
    expect(matchScore(e, queryWords("web staging"), "서버")).toBeUndefined();
  });

  it("ranks a label prefix before a word start before a substring before another field", () => {
    const words = queryWords("api");
    const score = (label: string, extra: Partial<PaletteItem> = {}) => matchScore(entry("app", label, extra), words, "앱");
    const prefix = score("api-gateway");
    const wordStart = score("edge-api");
    const inside = score("rapid");
    const field = score("web", { detail: "api-team" });
    expect([prefix, wordStart, inside, field]).toEqual([0, 1, 2, 3]);
    expect(score("web")).toBeUndefined();
  });

  it("matches the kind name, so typing 서버 lists servers", () => {
    expect(matchScore(entry("server", "alpha"), queryWords("서버"), "서버")).toBeDefined();
    expect(matchScore(entry("app", "alpha"), queryWords("서버"), "앱")).toBeUndefined();
  });

  it("matches Korean names", () => {
    expect(matchScore(entry("screen", "서버·클러스터"), queryWords("클러"), "화면")).toBeDefined();
  });
});

describe("buildGroups", () => {
  const items = [
    entry("screen", "개요"),
    entry("screen", "프로젝트"),
    entry("server", "web-1"),
    entry("server", "web-2"),
    entry("app", "api"),
  ];

  it("groups by kind in a fixed order and keeps the sidebar order of screens", () => {
    const groups = buildGroups(items, "", [], kindLabel);
    expect(groups.map((g) => g.kind)).toEqual(["screen", "server", "app"]);
    expect(groups[0]?.items.map((i) => i.label)).toEqual(["개요", "프로젝트"]);
  });

  it("puts recently visited items first and does not repeat them", () => {
    const groups = buildGroups(items, "", [items[3]!.href, items[0]!.href], kindLabel);
    expect(groups[0]).toMatchObject({ kind: "recent" });
    expect(groups[0]?.items.map((i) => i.label)).toEqual(["web-2", "개요"]);
    expect(groups.flatMap((g) => g.items).filter((i) => i.label === "web-2")).toHaveLength(1);
  });

  it("filters by the query and drops empty groups", () => {
    const groups = buildGroups(items, "web", [], kindLabel);
    expect(groups.map((g) => g.kind)).toEqual(["server"]);
    expect(buildGroups(items, "zzz", [], kindLabel)).toEqual([]);
  });

  it("uses recency to order equal matches", () => {
    const groups = buildGroups(items, "web", [items[3]!.href], kindLabel);
    expect(groups[0]?.items.map((i) => i.label)).toEqual(["web-2", "web-1"]);
  });

  it("caps an object group and says how many are hidden, but never caps screens", () => {
    const many = Array.from({ length: GROUP_CAP + 5 }, (_, i) => entry("server", `srv-${String(i).padStart(2, "0")}`));
    const [group] = buildGroups(many, "", [], kindLabel);
    expect(group?.items).toHaveLength(GROUP_CAP);
    expect(group?.hidden).toBe(5);
    const screens = Array.from({ length: 20 }, (_, i) => entry("screen", `s${i}`));
    expect(buildGroups(screens, "", [], kindLabel)[0]?.items).toHaveLength(20);
  });
});

describe("recent and moveIndex", () => {
  it("keeps the newest first, without repeats, up to the limit", () => {
    expect(pushRecent(["a", "b", "c"], "b")).toEqual(["b", "a", "c"]);
    expect(pushRecent(["a", "b"], "z", 2)).toEqual(["z", "a"]);
  });

  it("wraps at both ends and handles an empty list", () => {
    expect(moveIndex(0, -1, 3)).toBe(2);
    expect(moveIndex(2, 1, 3)).toBe(0);
    expect(moveIndex(-1, 1, 3)).toBe(0);
    expect(moveIndex(-1, -1, 3)).toBe(2);
    expect(moveIndex(0, 1, 0)).toBe(-1);
  });
});
