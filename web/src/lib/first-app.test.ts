import { describe, expect, it } from "vitest";
import { firstAppCommands, isRepository, type NewApp } from "./cli";
import { ENV_ID, GROUP_ID, ORG_ID, PROJECT_ID, SERVER_ID } from "../../test/fixtures";

const scope = { org: ORG_ID, project: PROJECT_ID, environment: ENV_ID };
const org = `--org ${ORG_ID}`;
const env = `${org} --project ${PROJECT_ID} --environment ${ENV_ID}`;
const digest = `sha256:${"a".repeat(64)}`;
const draft: NewApp = {
  name: "hello",
  repository: "registry.example.test/team/hello",
  registry: { name: "images" },
  group: { name: "primary", server: SERVER_ID, edge: SERVER_ID },
  port: "8080",
  health: "/ready",
  replicas: "1",
  hostname: "app.example.test",
  digest,
};

describe("preparing the first app", () => {
  it("binds six independent plans to the chosen environment and keeps status read-only", () => {
    const plan = firstAppCommands(scope, draft);
    if ("error" in plan) throw new Error(plan.error);
    expect(plan.steps.map((s) => s.command)).toEqual([
      `codename registry set --name images --image ${draft.repository} --dry-run ${org}`,
      `codename placement-group set --name primary --server-id ${SERVER_ID} --edge-server-id ${SERVER_ID} --dry-run ${org}`,
      `codename app create hello --image ${draft.repository} --group-name primary --port 8080 --replicas 1 --health-path /ready --dry-run ${env}`,
      `codename artifact submit --app-name hello --registry-name images --digest ${digest} --dry-run ${env}`,
      `codename app deploy --app-name hello --digest ${digest} --dry-run ${env}`,
      `codename route set --name hello --host app.example.test --app-name hello --group-name primary --dry-run ${env}`,
    ]);
    expect(plan.status).toBe(`codename app status --app-name hello ${env}`);
  });

  it("uses existing IDs, skips provisioning and leaves an internal app without a public route", () => {
    const plan = firstAppCommands(scope, {
      ...draft, group: { id: GROUP_ID }, registry: { id: SERVER_ID }, replicas: "2", health: "", hostname: "",
    });
    if ("error" in plan) throw new Error(plan.error);
    expect(plan.steps.map((s) => s.kind)).toEqual(["create", "submit", "deploy"]);
    expect(plan.steps[0]?.command).toContain(`--group-id ${GROUP_ID} --port 8080 --replicas 2 --dry-run`);
    expect(plan.steps[1]?.command).toContain(`--registry-id ${SERVER_ID}`);
  });

  it("only accepts canonical host and repository pairs", () => {
    for (const repository of ["registry.test/a/b", "mirror:5000/a__b/one--two", "ghcr.io/example/app.dev"]) {
      expect(isRepository(repository)).toBe(true);
    }
    for (const repository of ["repo", "reg/hello", "host.test/a:b", "host.test/a@sha256:abc", "example.test/a__",
      "host.test:443/repo", "host.test:90000/repo", "host.test/a/../b", "host.test/r;echo", "https://host.test/r"]) {
      expect(isRepository(repository)).toBe(false);
    }
  });

  it("withholds every command if a field is unsafe, inconsistent or incomplete", () => {
    const changes: Partial<NewApp>[] = [
      { name: "bad name" }, { repository: "r.example/app;echo" }, { port: "65536" }, { replicas: "2" },
      { health: "/ok?x=$(echo)" }, { digest: `sha256:${"0".repeat(64)}` }, { hostname: "127.0.0.1" },
      { hostname: "hello.example;ls" }, { group: { name: "api", server: SERVER_ID } }, { registry: { id: "bad" } },
      { group: { name: "bad!!", server: SERVER_ID } }, { registry: { name: "--help" } }, { group: { id: "no" } },
    ];
    for (const change of changes) expect(firstAppCommands(scope, { ...draft, ...change })).toHaveProperty("error");
    expect(firstAppCommands({ org: ORG_ID }, draft)).toEqual({ error: "scope" });
  });
});
