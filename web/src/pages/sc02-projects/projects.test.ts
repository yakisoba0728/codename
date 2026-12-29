import { describe, expect, it } from "vitest";
import { createClient } from "../../api/client";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import { environment, ORG_ID, PROJECT_ID, project } from "../../../test/fixtures";
import { countEnvironments, filterProjects, isComplete, isProduction, loadProjects, projectCounts, sortEnvironments } from "./projects";

describe("isProduction", () => {
  it("is true only for the environment named production", () => {
    expect(isProduction(environment("e1", "production", PROJECT_ID))).toBe(true);
    expect(isProduction(environment("e2", "staging", PROJECT_ID))).toBe(false);
    expect(isProduction(environment("e3", "production-eu", PROJECT_ID))).toBe(false);
  });
});

describe("sortEnvironments", () => {
  it("puts production first, then orders by name, without changing the input", () => {
    const input = [
      environment("e1", "staging", PROJECT_ID),
      environment("e2", "dev", PROJECT_ID),
      environment("e3", "production", PROJECT_ID),
    ];
    expect(sortEnvironments(input).map((e) => e.metadata.name)).toEqual(["production", "dev", "staging"]);
    expect(input.map((e) => e.metadata.name)).toEqual(["staging", "dev", "production"]);
  });
});

describe("SC-02 project filters", () => {
  const entries = [
    {
      project: project("p1", "Store"),
      environments: { complete: true, items: [
        environment("a1", "production", "p1", "Ready", { protected: true }),
        environment("a2", "staging", "p1", "Unknown"),
      ] },
    },
    {
      project: project("p2", "tools", "Diverged"),
      environments: { complete: false, items: [environment("b1", "production-eu", "p2")] },
    },
  ];
  it("combines names and IDs without matching across sibling environments", () => {
    expect(filterProjects(entries, "  STORE  a2  ", "all")[0]?.visible.map((env) => env.metadata.name)).toEqual(["staging"]);
    expect(filterProjects(entries, "production staging", "all")).toEqual([]);
    expect(filterProjects(entries, "p1", "production")[0]?.visible.map((env) => env.metadata.uid)).toEqual(["a1"]);
    expect(filterProjects(entries, "stage", "protected")).toEqual([]);
    expect(filterProjects(entries, "", "incomplete").map(({ entry }) => entry.project.metadata.uid)).toEqual(["p2"]);
  });

  it("keeps a project-level issue without labeling its healthy environments as affected", () => {
    const matches = filterProjects(entries, "", "attention");
    expect(matches.map((m) => m.visible.map((env) => env.metadata.uid))).toEqual([["a2"], []]);
    expect(matches[1]?.entry.environments.items).toHaveLength(1);
    expect(projectCounts(entries)).toEqual({ projects: 1, environments: 1, production: 1, protectedEnvs: 1, incomplete: 1 });
  });
});

describe("SC-02 project loading", () => {
  it("bounds fan-out, preserves healthy projects, and never follows a foreign parent", async () => {
    const base = `/api/v1/organizations/${ORG_ID}/projects`;
    const projects = Array.from({ length: 12 }, (_, i) => project(`p${i}`, `project-${i}`));
    const other = project("foreign", "foreign");
    other.metadata.org = "other";
    const routes: Record<string, Reply> = { [`GET ${base}`]: json({ items: [...projects, other] }) };
    let active = 0;
    let peak = 0;
    for (const { metadata: { uid } } of projects) {
      routes[`GET ${base}/${uid}/environments`] = async () => {
        active++;
        peak = Math.max(peak, active);
        await Promise.resolve();
        active--;
        if (uid === "p0") return problem(503, "E-SYS-002");
        return json({ items: [
          environment(`${uid}-env`, "production", uid),
          ...(uid === "p1" ? [environment("wrong", "other", "p0")] : []),
        ] });
      };
    }
    const fake = fakeFetch(routes);
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    const view = await loadProjects(client, ORG_ID, new AbortController().signal);
    expect(peak).toBeLessThanOrEqual(6);
    expect(peak).toBeGreaterThan(1);
    expect(fake.calls).toHaveLength(13);
    expect(view.entries).toHaveLength(12);
    expect(countEnvironments(view)).toBe(11);
    expect(isComplete(view)).toBe(false);
    expect(view.entries[0]?.environments.failure?.error).toMatchObject({ code: "E-SYS-002" });
    expect(view.entries[1]?.environments.failure?.error).toMatchObject({ kind: "protocol" });
    expect(projectCounts(view.entries).incomplete).toBe(2);
  });
});
