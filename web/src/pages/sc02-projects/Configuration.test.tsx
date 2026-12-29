import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import {
  APP_ID, changePlan, ENV_ID, ENV_PATH, environment, GROUP_ID, ORG_ID, PROJECT_ID, secretRef, SERVER_ID, server, TARGET_ID,
} from "../../../test/fixtures";
import { enter, openPlan, select } from "../../../test/plan";
import { click, renderPage, submit } from "../../../test/render";
import { BuildPoolPlan, GitHubPlan, RegistryPlan } from "./BuildConnections";
import { EnvironmentActions } from "./EnvironmentActions";

const org = "/api/v1/organizations/" + ORG_ID;
const path = { orgId: ORG_ID, projectId: PROJECT_ID, environmentId: ENV_ID };
const actions = <EnvironmentActions path={path} environment={environment(ENV_ID, "prod", PROJECT_ID)} />;

describe("placement and environment policies", () => {
  it("creates an environment-scoped group including the edge even when cluster discovery fails", async () => {
    const other = server(APP_ID, "not-in-this-org", "Ready");
    other.metadata.org = TARGET_ID;
    const page = await renderPage(actions, { routes: {
      ["GET " + org + "/servers"]: json({ items: [
        server(SERVER_ID, "work", "Ready"), server(TARGET_ID, "proxy", "Ready", { roles: ["edge"] }), other,
      ] }),
      ["GET " + org + "/clusters"]: json({}, 403),
      ["POST " + ENV_PATH + "/spec/plan"]: json(changePlan(), 201),
    } });
    expect(page.calls).toHaveLength(0);
    const form = await openPlan(page.container, "환경 배치 그룹 만들기");
    await enter(form, "name", "west");
    await select(form, "edge", TARGET_ID);
    await submit(form);
    expect(page.calls).toHaveLength(2);
    expect(form.querySelectorAll("[name=target]")).toHaveLength(1);
    await click(form.querySelector("[name=target]")!);
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({
      documents: [{ kind: "PlacementGroup", apiVersion: "codename.example/v1alpha1", metadata: { name: "west" },
        spec: { runtime: "docker", edgeServerRef: TARGET_ID, targetRefs: [
          { kind: "Server", uid: SERVER_ID }, { kind: "Server", uid: TARGET_ID },
        ] } }],
      baseGenerations: { "PlacementGroup/west": 0 },
    });
  });

  it("sends the viewed environment generation and rejects duplicate mutable keys", async () => {
    const page = await renderPage(actions, { routes: { ["POST " + ENV_PATH + "/ai-policy/plan"]: json(changePlan(), 201) } });
    const form = await openPlan(page.container, "AI 변경 정책");
    await click(form.querySelector("[name=protected]")!);
    await click(form.querySelector("[name=destructive]")!);
    await enter(form, "keys", "LOG_LEVEL LOG_LEVEL");
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await enter(form, "keys", "LOG_LEVEL, REGION");
    await submit(form);
    expect(page.calls[0]?.body).toEqual({ baseGeneration: 1, aiPolicy: {
      protected: true, mutableKeys: ["LOG_LEVEL", "REGION"], confirmationTokenRisks: ["destructive"],
    } });
  });
});

describe("source and build plans", () => {
  it("pins GitHub repository IDs and distinct credential versions without requesting secret bytes", async () => {
    const page = await renderPage(<GitHubPlan orgId={ORG_ID} />, { routes: {
      ["GET " + org + "/secret-refs"]: json({ items: [
        secretRef(APP_ID, "github-key", "KEY", { versionRef: TARGET_ID, purpose: "source-key", version: 1 }),
        secretRef(GROUP_ID, "github-hook", "HOOK", { versionRef: SERVER_ID, purpose: "webhook", version: 2 }),
      ] }),
      ["POST " + org + "/sources/github/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "store");
    await enter(form, "app", "100");
    await enter(form, "installation", "200");
    await enter(form, "repository", "300");
    await select(form, "privateKey-choice", TARGET_ID);
    await select(form, "webhook-choice", SERVER_ID);
    await enter(form, "branch", "release/../bad");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    await enter(form, "branch", "release/v3");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ baseGeneration: 0, name: "store", appId: "100", installationId: "200",
      repositoryId: "300", approvedBranch: "release/v3", privateKeyRef: TARGET_ID, webhookSecretRef: SERVER_ID });
  });

  it("keeps OCI origin and repository separate", async () => {
    const page = await renderPage(<RegistryPlan orgId={ORG_ID} />, { routes: {
      ["GET " + org + "/secret-refs"]: json({ items: [] }),
      ["POST " + org + "/registries/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    await enter(form, "name", "store");
    await enter(form, "origin", "https://ghcr.io/path");
    await enter(form, "repository", "team/store");
    await submit(form);
    expect(page.calls).toHaveLength(1);
    await enter(form, "origin", "https://ghcr.io");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ baseGeneration: 0, name: "store", origin: "https://ghcr.io", repository: "team/store" });
  });

  it("includes only dedicated builders and pins capacity", async () => {
    const page = await renderPage(<BuildPoolPlan orgId={ORG_ID} />, { routes: {
      ["GET " + org + "/servers"]: json({ items: [
        server(SERVER_ID, "build", "Ready", { roles: ["builder"] }),
        server(TARGET_ID, "mixed", "Ready", { roles: ["builder", "workload"] }),
      ] }),
      ["POST " + org + "/build-pools/plan"]: json(changePlan(), 201),
    } });
    const form = await openPlan(page.container);
    expect(form.querySelectorAll("[name=builder]")).toHaveLength(1);
    await enter(form, "name", "arm");
    await select(form, "architecture", "arm64");
    await click(form.querySelector("[name=builder]")!);
    await enter(form, "limit", "2");
    await submit(form);
    expect(page.calls.at(-1)?.body).toEqual({ baseGeneration: 0, name: "arm", spec: {
      architecture: "arm64", maxConcurrent: 2, serverRefs: [SERVER_ID],
    } });
  });
});
