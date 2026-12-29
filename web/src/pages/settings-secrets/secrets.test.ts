import { describe, expect, it } from "vitest";
import { loadSecrets, MAX_PROJECTS, needsAttention, runtimeSetExample, scopeOf, sortSecrets, summarize, usedByOf, versionOf } from "./secrets";
import { createClient } from "../../api/client";
import type { SecretRef } from "../../api/types";
import { createDevBearerSession } from "../../session/dev-bearer";
import { fakeFetch, json } from "../../../test/fake-fetch";
import { environment, ORG_ID, project, secretRef } from "../../../test/fixtures";

const PROJECT = "00000000-0000-4000-8000-000000000301";
const ENV = "00000000-0000-4000-8000-000000000401";
const APP = "00000000-0000-4000-8000-000000000501";
const SECRET = "00000000-0000-4000-8000-000000000f40";

const secret = (name: string, extra: Partial<SecretRef["status"]> = {}, metadata: Partial<SecretRef["metadata"]> = {}, key = "DATABASE_URL"): SecretRef =>
  secretRef(SECRET, name, key, extra, metadata);

describe("secret helpers", () => {
  it("uses the secret generation and full scope, never an ambiguous target or a held reference", () => {
    const metadata = { project: PROJECT, environment: ENV, generation: 9 };
    const example = runtimeSetExample(secret("a", { version: 3 }, metadata), ORG_ID);
    expect(example).toContain(`DATABASE_URL --org ${ORG_ID} --project ${PROJECT} --environment ${ENV}`);
    expect(example).toContain("--base-generation 9 --from-stdin --dry-run");
    expect(runtimeSetExample(secret("a", { needsReview: true }, metadata), ORG_ID)).toBeUndefined();
    expect(runtimeSetExample(secret("a", {}, { environment: ENV }), ORG_ID)).toBeUndefined();
    expect(runtimeSetExample(secret("a", {}, metadata), PROJECT)).toBeUndefined();
    expect(runtimeSetExample(secret("a", {}, metadata, "not a key"), ORG_ID)).toBeUndefined();
  });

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

describe("loadSecrets", () => {
  it("discards unrecognized data and skips environment reads for project-only references", async () => {
    const row = secret("a", {}, { project: PROJECT });
    const fake = fakeFetch({
      [`GET /api/v1/organizations/${ORG_ID}/secret-refs`]: json({
        items: [{ ...row, value: "extra", spec: { ...row.spec, value: "extra" }, status: { ...row.status, plaintext: "extra" } }],
      }),
      [`GET /api/v1/organizations/${ORG_ID}/projects`]: json({ items: [project(PROJECT, "site")] }),
    });
    const client = createClient({ session: createDevBearerSession(), fetch: fake.fetch });
    const data = await loadSecrets(client, ORG_ID, new AbortController().signal);
    expect(JSON.stringify(data.secrets.items)).not.toContain("extra");
    expect(data.projects.get(PROJECT)).toBe("site");
    expect(fake.calls).toHaveLength(2);
  });

  it("bounds the requests in flight and still names the first projects", async () => {
    const orgPath = `/api/v1/organizations/${ORG_ID}`;
    const uid = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
    const projects = Array.from({ length: 120 }, (_, i) => project(uid(i + 1), `p${i}`));
    let inFlight = 0;
    let peak = 0;
    const slow = (body: unknown) => async () => {
      inFlight++;
      peak = Math.max(peak, inFlight);
      await new Promise((resolve) => setTimeout(resolve, 1));
      inFlight--;
      return json(body);
    };
    const routes: Parameters<typeof fakeFetch>[0] = {
      [`GET ${orgPath}/secret-refs`]: json({
        items: [secretRef(SECRET, "db", "DATABASE_URL", { usedBy: [{ kind: "Application", uid: APP }] }, { project: projects[0]?.metadata.uid })],
      }),
      [`GET ${orgPath}/projects`]: slow({ items: projects }),
    };
    const envReads = new Set<string>();
    for (const p of projects) {
      const projectId = p.metadata.uid;
      const envId = uid(1000 + Number(projectId.slice(-12)));
      routes[`GET ${orgPath}/projects/${projectId}/environments`] = async () => {
        envReads.add(projectId);
        return slow({ items: [environment(envId, "prod", projectId)] })();
      };
      routes[`GET ${orgPath}/projects/${projectId}/environments/${envId}/applications`] = slow({ items: [] });
    }
    const client = createClient({ session: createDevBearerSession(), fetch: fakeFetch(routes).fetch });
    const data = await loadSecrets(client, ORG_ID, new AbortController().signal);
    expect(peak).toBeLessThanOrEqual(6);
    expect(envReads.size).toBe(MAX_PROJECTS);
    expect(data.projects.get(uid(1))).toBe("p0");
    expect(data.projects.has(uid(MAX_PROJECTS + 1))).toBe(false);
  });
});
