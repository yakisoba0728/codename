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
      `codename placement-group apply --name primary --server-id ${SERVER_ID} --edge-server-id ${SERVER_ID} --dry-run ${env}`,
      `codename app create hello --image ${draft.repository} --group-name primary --port 8080 --replicas 1 --health-path /ready --dry-run ${env}`,
      `codename artifact submit --app-name hello --registry-name images --digest ${digest} --dry-run ${env}`,
      `codename app deploy --app-name hello --registry-name images --digest ${digest} --dry-run ${env}`,
      `codename route set --name hello --host app.example.test --app-name hello --group-name primary --dry-run ${env}`,
    ]);
    expect(plan.approval).toEqual({ action: "lookup", command: `codename registry list ${org} -o json` });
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

  it("binds offline signing to the selected registry generation, with no implicit key or platform", () => {
    const plan = firstAppCommands(scope, { ...draft, registry: { id: SERVER_ID, generation: 11 } });
    if ("error" in plan) throw new Error(plan.error);
    if (plan.approval.action !== "sign") throw new Error("expected the registry-bound approval");
    expect(plan.approval.trustPreview).toBe(
      'sudo /usr/local/bin/codename-server install oci-trust --installation "$INSTALLATION_ID"' +
      ' --trust-file "$TRUST_FILE" --sha256 "$TRUST_FILE_SHA256"',
    );
    expect(plan.approval.trustPreview).not.toMatch(/--apply|CI_KEY_FILE/);
    expect(plan.approval.publish).toBe(
      'oras attach --artifact-type application/vnd.codename.oci-approval.v1+json' +
      ` --annotation-file "$ANNOTATION_FILE" ${draft.repository}@${digest}`,
    );
    expect(plan.approval.command).toBe(
      `codename artifact sign ${org} --registry-id ${SERVER_ID} --registry-generation 11 --image ${draft.repository} --digest ${digest}` +
      ' --platform "$TARGET_PLATFORM" --ci-key-file "$CI_KEY_FILE" --annotation-file "$ANNOTATION_FILE" --trust-file "$TRUST_FILE" -o json',
    );
    for (const generation of [undefined, -1, 0, 2.5, Number.MAX_SAFE_INTEGER + 1]) {
      const stale = firstAppCommands(scope, { ...draft, registry: { id: SERVER_ID, generation } });
      if ("error" in stale) throw new Error(stale.error);
      expect(stale.approval).toEqual({ action: "lookup", command: `codename registry show ${org} --registry-id ${SERVER_ID} -o json` });
    }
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
      { health: "/bad//path" }, { health: "/a/../ready" }, { health: "/./" },
      { health: "/ok?x=$(echo)" }, { digest: `sha256:${"0".repeat(64)}` }, { hostname: "127.0.0.1" },
      { hostname: "hello.example;ls" }, { group: { name: "api", server: SERVER_ID } }, { registry: { id: "bad" } },
      { group: { name: "bad!!", server: SERVER_ID } }, { registry: { name: "--help" } }, { group: { id: "no" } },
    ];
    for (const change of changes) expect(firstAppCommands(scope, { ...draft, ...change })).toHaveProperty("error");
    expect(firstAppCommands({ org: ORG_ID }, draft)).toEqual({ error: "scope" });
  });
});
