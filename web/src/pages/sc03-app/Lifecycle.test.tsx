import { act } from "react";
import { describe, expect, it } from "vitest";
import { createClient } from "@/api/client";
import { createCookieSession } from "@/session/cookie";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import {
  APP_ID, APP_PATH, application, assignment, ASSIGNMENTS, changePlan, ENV_ID, ENV_PATH, GROUP_ID, newRelease,
  ORG_ID, PLACEMENT_API, PLACEMENT_WORKER, placementGroup, PROJECT_ID, REV_NEW, REV_OLD, revision, sessionStatus,
} from "../../../test/fixtures";
import { click, renderPage, settle, submit, typeInto } from "../../../test/render";
import { AppPage } from "./AppPage";

const scope = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
const org = `/api/v1/organizations/${ORG_ID}`;
const sha = "b".repeat(40);
const digest = `sha256:${"c".repeat(64)}`;
const origin = "#/apps";
const registry = { uid: "00000000-0000-4000-8000-0000000009aa", name: "containers", origin: "https://registry.example:5443", repository: "work/api" };
const image = "registry.example:5443/work/api";
const group = placementGroup(GROUP_ID, "seoul");
const pool = { ...group, kind: "BuildPool", spec: { architecture: "amd64" }, status: { phase: "Pending" } };
const dormant = () => ({
  [`GET ${APP_PATH}/releases`]: json({ items: [] }),
  [`GET ${ENV_PATH}/assignments`]: json({ items: [] }),
  [`GET ${ENV_PATH}/routes`]: json({ items: [] }),
});

function planResponse(spec = false) {
  const plan = changePlan();
  plan.spec.subjectRef = spec ? { kind: "Environment", uid: ENV_ID } : { kind: "Application", uid: APP_ID };
  return json(plan, 201);
}

async function render(over: Record<string, Reply> = {}) {
  window.location.hash = origin;
  const session = createCookieSession();
  session.confirm({ ...sessionStatus(), csrfToken: "test-csrf" });
  const api = fakeFetch({
    [`GET ${APP_PATH}`]: json(application()),
    [`GET ${APP_PATH}/releases`]: json({ items: [newRelease()] }),
    [`GET ${APP_PATH}/revisions`]: json({ items: [revision(REV_NEW, "latest"), revision(REV_OLD, "previous")] }),
    [`GET ${ENV_PATH}/artifacts`]: json({ items: [] }),
    [`GET ${ENV_PATH}/assignments`]: json({ items: ASSIGNMENTS }),
    [`GET ${org}/servers`]: json({ items: [] }),
    [`GET ${org}/registries`]: json({ items: [registry] }),
    [`GET ${org}/placement-groups`]: json({ items: [group] }),
    [`GET ${org}/build-pools`]: json({ items: [pool] }),
    [`POST ${APP_PATH}/releases/plan`]: planResponse(),
    [`POST ${APP_PATH}/scale/plan`]: planResponse(),
    [`POST ${APP_PATH}/restart/plan`]: planResponse(),
    [`POST ${APP_PATH}/artifacts/plan`]: planResponse(),
    [`POST ${APP_PATH}/delete/plan`]: planResponse(),
    [`POST ${APP_PATH}/releases/rollback/plan`]: planResponse(),
    [`POST ${ENV_PATH}/spec/plan`]: planResponse(true),
    ...over,
  });
  const client = createClient({ session, fetch: api.fetch });
  const { container, text } = await renderPage(<AppPage params={scope} query={{}} />, { routes: {}, context: { client } });
  const form = () => container.querySelector("form")!;
  const button = (name: string) => [...form().querySelectorAll("button")].find((b) => b.textContent === name)!;
  const writes = () => api.calls.filter((call) => call.method !== "GET");
  return {
    container, text, form, writes, calls: api.calls,
    press: (name: string) => click(button(name)),
    input: (selector = "input") => form().querySelector<HTMLInputElement>(selector)!,
    disabled: () => form().querySelector<HTMLButtonElement>('button[type="submit"]')!.disabled,
    async choose(value: string) {
      const select = [...form().querySelectorAll("select")].find((s) => [...s.options].some((o) => o.value === value))!;
      await act(async () => {
        select.value = value;
        select.dispatchEvent(new Event("change", { bubbles: true }));
      });
    },
    async review(path: string, body: unknown) {
      await submit(form());
      expect(writes()).toHaveLength(1);
      expect(writes()[0]).toMatchObject({
        path, method: "POST", headers: { "x-csrf-token": "test-csrf", "x-codename-client": "web" },
        init: { mode: "same-origin", credentials: "same-origin" },
      });
      expect(writes()[0]!.body).toEqual(body);
      expect(writes()[0]!.headers["idempotency-key"]).toBeTruthy();
      expect(window.location.hash).toBe(`#/change-plans/${changePlan().metadata.uid}`);
    },
  };
}

describe("application plan inputs and target binding", () => {
  it("compares a commit, checks the chosen build pool and never widens an empty placement subset", async () => {
    const p = await render();
    await typeInto(p.input(), "0".repeat(40));
    expect(p.disabled()).toBe(true);
    await typeInto(p.input(), sha);
    expect(p.form().textContent).toContain("커밋 변경");
    await p.choose(pool.metadata.uid);
    await p.choose("subset");
    expect(p.disabled()).toBe(true);
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
    await click(p.input('[type="checkbox"]'));
    expect(p.text()).toContain(`--build-pool-id ${pool.metadata.uid} --placement-id ${PLACEMENT_API}`);
    await p.review(`${APP_PATH}/releases/plan`, {
      baseGeneration: 3, git: { sourceSha: sha, buildPoolRef: pool.metadata.uid }, placementRefs: [PLACEMENT_API],
    });
  });

  it("compares a registered digest against the active artifact and only submits the OCI source", async () => {
    const rev = revision(REV_NEW, "latest");
    const artifact = {
      ...rev, kind: "Artifact", metadata: { ...rev.metadata, uid: rev.spec.artifactRefs[0] },
      spec: { platforms: ["linux/amd64"], digest },
    };
    const p = await render({ [`GET ${ENV_PATH}/artifacts`]: json({ items: [artifact] }) });
    await typeInto(p.input(), sha);
    await p.choose("image");
    expect(p.input().value).toBe("");
    await p.choose(digest);
    expect(p.form().textContent).toContain("동일한 이미지");
    await p.review(`${APP_PATH}/releases/plan`, { baseGeneration: 3, oci: { digest } });
  });

  it("rejects a foreign revision and one without an artifact, then binds the exact eligible revision", async () => {
    const foreign = revision(GROUP_ID, "foreign");
    foreign.spec.applicationRef = GROUP_ID;
    const invalid = revision(REV_OLD, "invalid");
    invalid.spec.artifactRefs = [];
    const p = await render({ [`GET ${APP_PATH}/revisions`]: json({ items: [foreign, invalid, revision(REV_NEW, "ok")] }) });
    await p.choose("revision");
    expect(p.form().textContent).not.toContain("foreign");
    await p.choose(REV_OLD);
    expect(p.disabled()).toBe(true);
    await p.choose(REV_NEW);
    await p.review(`${APP_PATH}/releases/plan`, { baseGeneration: 3, revisionRef: REV_NEW });
  });

  it("limits live Docker scale to positive integers, requires a change and includes the placement", async () => {
    const p = await render();
    await p.press("복제 수 조절");
    await p.choose(PLACEMENT_API);
    for (const count of ["0", "1.5", "2", "33"]) {
      await typeInto(p.input(), count);
      expect(p.disabled()).toBe(true);
    }
    await typeInto(p.input(), "1");
    expect(p.form().textContent).toContain("축소할 슬롯");
    await p.review(`${APP_PATH}/scale/plan`, { baseGeneration: 3, placementRef: PLACEMENT_API, replicas: 1 });
  });

  it("allows a same-count plan to recover remaining slots after a partial Docker shrink", async () => {
    const p = await render({
      [`GET ${ENV_PATH}/assignments`]: json({ items: [...ASSIGNMENTS, assignment(4, PLACEMENT_API, 3)] }),
    });
    await p.press("복제 수 조절");
    await p.choose(PLACEMENT_API);
    await typeInto(p.input(), "2");
    expect(p.form().textContent).toContain("미완료된 제거 작업");
    await p.review(`${APP_PATH}/scale/plan`, { baseGeneration: 3, placementRef: PLACEMENT_API, replicas: 2 });
  });

  it.each([0, 1])("prepares %i replicas before deployment and never claims a runtime transition", async (replicas) => {
    const app = application();
    app.spec.placements[0]!.replicas = replicas ? 0 : 2;
    const p = await render({ ...dormant(), [`GET ${APP_PATH}`]: json(app) });
    expect(p.form().textContent).not.toContain("재시작");
    await p.press("복제 수 조절");
    await p.choose(PLACEMENT_API);
    await p.press(replicas ? "시작 준비 (1개)" : "중지 준비 (0개)");
    expect(p.form().textContent).toContain("실제 실행은 별도 배포");
    if (!replicas) expect(p.text()).toContain("< scale.json");
    await p.review(`${APP_PATH}/scale/plan`, { baseGeneration: 3, placementRef: PLACEMENT_API, replicas });
  });

  it("only submits a restart across placements when all were explicitly selected", async () => {
    const p = await render();
    await p.press("재시작");
    expect(p.disabled()).toBe(true);
    await p.choose(PLACEMENT_WORKER);
    expect(p.text()).toContain(`--placement-id ${PLACEMENT_WORKER}`);
    await p.choose("all");
    expect(p.text()).toContain("--all --base-generation 3");
    await p.review(`${APP_PATH}/restart/plan`, { baseGeneration: 3 });
  });

  it("binds a service restart to an explicit selection of its active placements", async () => {
    const app = application();
    app.spec.placements[1]!.service = "api";
    const p = await render({ [`GET ${APP_PATH}`]: json(app) });
    await p.press("재시작");
    await p.choose("service/api");
    expect(p.text()).toContain("--service api --base-generation 3");
    await p.review(`${APP_PATH}/restart/plan`, { baseGeneration: 3, service: "api" });
  });

  it("cannot submit an empty active set, and only permits live scaling for unpinned replicated placements", async () => {
    const app = application();
    app.spec.placements[0]!.scheduling = { serverRef: GROUP_ID, spread: "server", maxPerServer: 1 };
    const p = await render({
      [`GET ${APP_PATH}`]: json(app),
      [`GET ${APP_PATH}/releases`]: json({ items: [newRelease({ placements: [] })] }),
    });
    expect(p.form().querySelectorAll('[aria-pressed]')).toHaveLength(5);
    await p.press("복제 수 조절");
    expect(p.form().querySelector("select")!.options).toHaveLength(1);
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
    const active = await render({ [`GET ${APP_PATH}`]: json(app) });
    await active.press("복제 수 조절");
    expect(active.form().querySelector(`option[value="${PLACEMENT_API}"]`)).toBeNull();
    expect(active.form().querySelector("select")!.value).toBe(PLACEMENT_WORKER);
  });

  it("recovers a historical rollback revision even when it differs from today's image pin", async () => {
    const p = await render({
      [`GET ${APP_PATH}`]: json(application({}, { source: { image: `${image}@${digest}` } })),
      [`GET ${APP_PATH}/revisions`]: json({ items: [revision(REV_NEW, "v2")] }),
      [`GET ${APP_PATH}/revisions/${REV_OLD}`]: json(revision(REV_OLD, "v1")),
    });
    await p.press("이전 버전 복귀");
    await p.review(`${APP_PATH}/releases/rollback/plan`, {
      baseGeneration: 3, placementRef: PLACEMENT_API, revisionRef: REV_OLD,
    });
  });

  it("fetches older rollback metadata by app and refuses a foreign revision", async () => {
    const row = revision(REV_OLD, "v1");
    row.metadata.environment = GROUP_ID;
    const p = await render({
      [`GET ${APP_PATH}/revisions`]: json({ items: [] }),
      [`GET ${APP_PATH}/revisions/${REV_OLD}`]: json(row),
    });
    await p.press("이전 버전 복귀");
    expect(p.calls.some((c) => c.path.endsWith(`/revisions/${REV_OLD}`))).toBe(true);
    expect(p.disabled()).toBe(true);
    expect(p.form().textContent).toContain("이 앱의 리비전인지 확인할 수 없습니다");
    expect(p.text()).not.toContain("codename release rollback");
  });

  it("requires a matching approved repository to register an image and disallows invalid digest or SHA", async () => {
    const p = await render({
      [`GET ${APP_PATH}`]: json(application({}, { source: { image: `${image}:candidate` } })),
      [`GET ${org}/registries`]: json({ items: [registry, { ...registry, uid: GROUP_ID, repository: "another" }] }),
    });
    await p.press("이미지 등록");
    expect(p.form().textContent).not.toContain("another");
    const [hash, commit] = p.form().querySelectorAll("input");
    await typeInto(hash!, `sha256:${"0".repeat(64)}`);
    expect(p.disabled()).toBe(true);
    await typeInto(hash!, digest);
    await typeInto(commit!, "main");
    expect(p.disabled()).toBe(true);
    await typeInto(commit!, sha);
    expect(p.text()).toContain(`codename artifact submit ${APP_ID} --registry-id ${registry.uid}`);
    await p.review(`${APP_PATH}/artifacts/plan`, { baseGeneration: 3, registryRef: registry.uid, digest, sourceSha: sha });
  });

  it("preserves unrelated declaration fields while keeping env values out of previews", async () => {
    const app = application();
    app.spec.source!.git!.sourceRef = REV_OLD;
    app.spec.build!.registryRef = registry.uid;
    const service = app.spec.services.api!;
    service.env!.MODE = "private-original-value";
    const p = await render({ [`GET ${APP_PATH}`]: json(app) });
    await p.press("선언 수정");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input('[type="number"]'), "9090");
    await typeInto(p.input('[placeholder="/healthz"]'), "https://invalid.example");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input('[placeholder="/healthz"]'), "/ready");
    expect(p.text()).toContain("8080 → 9090");
    expect(p.text()).not.toContain("private-original-value");
    expect(p.text()).not.toContain("00000000-0000-4000-8000-0000000000f4");
    service.ports![0]!.port = 9090;
    service.probes!.readiness!.httpGet!.path = "/ready";
    await p.review(`${ENV_PATH}/spec/plan`, {
      documents: [{ apiVersion: app.apiVersion, kind: app.kind, metadata: { name: "api" }, spec: app.spec }],
      baseGenerations: { "Application/api": 3 },
    });
  });

  it("moves an undeployed placement and resets the digest pin when changing repositories", async () => {
    const app = application({}, { source: { image: `${image}:v2@${digest}` } });
    const next = { ...registry, uid: REV_OLD, repository: "work/other" };
    const target = placementGroup(REV_NEW, "next");
    const p = await render({
      ...dormant(), [`GET ${APP_PATH}`]: json(app),
      [`GET ${org}/registries`]: json({ items: [registry, next] }),
      [`GET ${org}/placement-groups`]: json({ items: [group, target] }),
    });
    await p.press("선언 수정");
    expect(p.input('[placeholder="sha256:…"]').value).toBe(digest);
    await p.choose(next.uid);
    expect(p.input('[placeholder="sha256:…"]').value).toBe("");
    await p.choose(target.metadata.uid);
    expect(p.disabled()).toBe(true); // api needs two distinct Docker hosts.
    await p.choose(PLACEMENT_WORKER);
    await p.choose(target.metadata.uid);
    app.spec.source!.image = "registry.example:5443/work/other";
    app.spec.placements[1]!.groupRef = target.metadata.uid;
    await p.review(`${ENV_PATH}/spec/plan`, {
      documents: [{ apiVersion: app.apiVersion, kind: app.kind, metadata: { name: "api" }, spec: app.spec }],
      baseGenerations: { "Application/api": 3 },
    });
  });

  it("keeps an unsupported legacy Git declaration read-only when its source binding is absent", async () => {
    const p = await render();
    await p.press("선언 수정");
    await typeInto(p.input('[type="number"]'), "9090");
    expect(p.form().textContent).toContain("소스 연결과 빌드용 레지스트리 참조");
    expect(p.disabled()).toBe(true);
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
  });

  it("guards used apps and route dependencies, and requires acknowledgment before archiving", async () => {
    const live = await render();
    await live.press("앱 삭제·보관");
    expect(live.disabled()).toBe(true);
    const routed = await render({ ...dormant(), [`GET ${ENV_PATH}/routes`]: json({ items: [{}] }) });
    await routed.press("앱 삭제·보관");
    expect(routed.disabled()).toBe(true);
    expect(routed.calls.find((c) => c.path.endsWith("/routes"))?.url).toContain(`applicationRef=${APP_ID}`);
    const p = await render(dormant());
    await p.press("앱 삭제·보관");
    expect(p.disabled()).toBe(true);
    await click(p.input('[type="checkbox"]'));
    await p.review(`${APP_PATH}/delete/plan`, { baseGeneration: 3 });
  });
});

describe("application plan recovery", () => {
  it("reuses the key for an ambiguous failure, and clears the error and key after editing", async () => {
    let failures = 2;
    const p = await render({
      [`POST ${APP_PATH}/releases/plan`]: () => failures-- ? problem(503, "E-SYS-002", "down", { retryable: true }) : planResponse(),
    });
    await typeInto(p.input(), sha);
    await submit(p.form());
    expect(p.text()).toContain("E-SYS-002");
    expect(p.input().value).toBe(sha);
    await submit(p.form());
    await typeInto(p.input(), "e".repeat(40));
    expect(p.text()).not.toContain("E-SYS-002");
    await submit(p.form());
    const keys = p.writes().map((c) => c.headers["idempotency-key"]);
    expect(keys).toHaveLength(3);
    expect(keys[0]).toBeTruthy();
    expect(keys[0]).toBe(keys[1]);
    expect(keys[2]).not.toBe(keys[0]);
    expect(window.location.hash).toBe(`#/change-plans/${changePlan().metadata.uid}`);
  });

  it("locks concurrent submits, cancels waiting and ignores a stale success", async () => {
    let respond!: (response: Response) => void;
    const p = await render({ [`POST ${APP_PATH}/releases/plan`]: () => new Promise<Response>((resolve) => { respond = resolve; }) });
    await typeInto(p.input(), sha);
    await act(async () => { p.form().requestSubmit(); p.form().requestSubmit(); });
    expect(p.writes()).toHaveLength(1);
    expect(p.form().querySelector("fieldset")?.disabled).toBe(true);
    await p.press("기다리기 중단");
    expect(p.writes()[0]!.init.signal?.aborted).toBe(true);
    await act(async () => respond(planResponse()));
    await settle();
    expect(window.location.hash).toBe(origin);
    expect(p.input().value).toBe("");
    expect(document.activeElement?.textContent).toBe("배포");
  });

  it.each(["app", "generation", "placement"])("blocks every action when the %s is ambiguous", async (issue) => {
    const app = application();
    if (issue === "app") app.metadata.uid = GROUP_ID;
    if (issue === "generation") app.metadata.generation = 0;
    if (issue === "placement") app.status.placements![1]!.placementRef = PLACEMENT_API;
    const p = await render({ [`GET ${APP_PATH}`]: json(app) });
    expect(p.form()).toBeNull();
    expect(p.text()).not.toContain("codename release rollback");
  });

  it.each(["generation", "scope", "subject"])("does not navigate on an unexpected plan %s", async (issue) => {
    const plan = changePlan();
    if (issue !== "subject") plan.spec.subjectRef.uid = APP_ID;
    if (issue === "generation") plan.status.baseGeneration = 4;
    if (issue === "scope") plan.metadata.environment = GROUP_ID;
    const p = await render({ [`POST ${APP_PATH}/releases/plan`]: json(plan, 201) });
    await typeInto(p.input(), sha);
    await submit(p.form());
    expect(p.container.querySelector('[role="alert"]')).not.toBeNull();
    expect(p.disabled()).toBe(true);
    expect(window.location.hash).toBe(origin);
  });
});
