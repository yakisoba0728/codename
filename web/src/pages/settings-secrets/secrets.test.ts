import { describe, expect, it } from "vitest";
import { secretCli, bindBody, revokeBody } from "./commands";
import { needsAttention, scopeOf, sortSecrets, summarize, usedByOf, versionOf } from "./secrets";
import type { SecretRef } from "../../api/types";

const ORG = "00000000-0000-4000-8000-0000000000a1";
const PROJECT = "00000000-0000-4000-8000-000000000301";
const ENV = "00000000-0000-4000-8000-000000000401";
const APP = "00000000-0000-4000-8000-000000000501";
const SECRET = "00000000-0000-4000-8000-000000000f40";

function secret(name: string, extra: Partial<SecretRef["status"]> = {}, metadata: Partial<SecretRef["metadata"]> = {}, key = "DATABASE_URL"): SecretRef {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "SecretRef",
    metadata: {
      uid: SECRET,
      name,
      generation: 1,
      resourceVersion: "1",
      createdAt: "2026-12-01T00:00:00Z",
      updatedAt: "2026-12-10T00:00:00Z",
      org: ORG,
      ...metadata,
    },
    spec: { key },
    status: { phase: "Ready", observedGeneration: 1, conditions: [], ...extra },
  };
}

describe("secret helpers", () => {
  it("takes the narrowest scope the secret carries", () => {
    expect(scopeOf(secret("a"))).toBe("org");
    expect(scopeOf(secret("a", {}, { project: PROJECT }))).toBe("project");
    expect(scopeOf(secret("a", {}, { project: PROJECT, environment: ENV }))).toBe("environment");
  });

  it("reads the observed version before the declared one", () => {
    expect(versionOf(secret("a", { version: 3 }))).toBe(3);
    expect(versionOf({ ...secret("a"), spec: { key: "K", version: 2 } })).toBe(2);
    expect(versionOf(secret("a"))).toBeUndefined();
  });

  it("puts apps first among the users", () => {
    const s = secret("a", { usedBy: [{ kind: "Server", uid: SECRET }, { kind: "Application", uid: APP }] });
    expect(usedByOf(s).map((u) => u.kind)).toEqual(["Application", "Server"]);
  });

  it("puts revoked secrets last", () => {
    expect(sortSecrets([secret("a", { phase: "Decommissioned" }), secret("b"), secret("c", { needsReview: true })]).map((s) => s.metadata.name)).toEqual(["c", "b", "a"]);
  });

  it("sorts secrets that need attention first, then by name, and summarizes", () => {
    const list = [
      secret("b"),
      secret("c", { phase: "Degraded", usedBy: [{ kind: "Application", uid: APP }] }),
      secret("a", { needsReview: true }),
      secret("d", { usedBy: [{ kind: "Application", uid: APP }] }),
    ];
    expect(sortSecrets(list).map((s) => s.metadata.name)).toEqual(["a", "c", "b", "d"]);
    expect(needsAttention(list[1] as SecretRef)).toBe(true);
    expect(summarize(list)).toEqual({ total: 4, needsAttention: 2, unused: 2 });
  });
});

describe("secret CLI commands", () => {
  it("never puts a value on the command line: set reads stdin", () => {
    expect(secretCli.set({ org: ORG })).toBe(
      `codename secret set <KEY> --org ${ORG} --purpose runtime --base-generation 0 --from-stdin --dry-run < secret.txt`,
    );
    expect(secretCli.set({ org: ORG, project: PROJECT, environment: ENV }, "DATABASE_URL", 3)).toBe(
      `codename secret set DATABASE_URL --org ${ORG} --project ${PROJECT} --environment ${ENV} --purpose runtime --base-generation 3 --from-stdin --dry-run < secret.txt`,
    );
  });

  it("turns anything that is not an ID or a key into a placeholder", () => {
    expect(secretCli.set({ org: "x; rm -rf /" }, "db url; ls", -1)).toBe(
      "codename secret set <KEY> --org <org-id> --purpose runtime --base-generation 0 --from-stdin --dry-run < secret.txt",
    );
    expect(secretCli.bind("$(evil)", { org: ORG })).toBe(
      `codename secret bind <secret-ref-id> --dry-run --from-stdin --org ${ORG} < bind.json`,
    );
    expect(secretCli.revoke(SECRET, { org: undefined })).toBe(
      `codename secret revoke ${SECRET} --dry-run --from-stdin --org <org-id> < revoke.json`,
    );
    expect(secretCli.list(ORG)).toBe(`codename secret list --org ${ORG}`);
    expect(secretCli.show(SECRET, ORG)).toBe(`codename secret show ${SECRET} --org-id ${ORG} -o json`);
  });

  it("shows the plan bodies the API expects", () => {
    expect(bindBody()).toContain('"applicationRef"');
    expect(bindBody()).toContain('"delivery":"file"');
    expect(revokeBody()).toBe('{"baseGeneration":<n>}');
  });
});
