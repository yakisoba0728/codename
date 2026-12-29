import { act } from "react";
import { describe, expect, it } from "vitest";
import { createClient } from "@/api/client";
import { createCookieSession } from "@/session/cookie";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import {
  access, APP_ID, APP_PATH, application, assignment, ASSIGNMENTS, changePlan, ENV_ID, ENV_PATH, GROUP_ID, newRelease,
  ORG_ID, PLACEMENT_API, PLACEMENT_WORKER, placementGroup, PROJECT_ID, REV_NEW, REV_OLD, revision, SERVER_ID, sessionStatus, T0,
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
const pool = {
  ...group, kind: "BuildPool",
  spec: { architecture: "amd64", serverRefs: [GROUP_ID], maxConcurrent: 2 }, status: { phase: "Pending" },
};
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

async function render(over: Record<string, Reply> = {}, locked = false) {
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
  const { container, text } = await renderPage(<AppPage params={scope} query={{}} />, { routes: {}, context: { client, access: access(locked ? { writeLockReason: "upgrade-in-progress" } : {}) } });
  const form = () => container.querySelector("form")!;
  const button = (name: string) => [...form().querySelectorAll("button")].find((b) => b.textContent === name)!;
  const writes = () => api.calls.filter((call) => call.method !== "GET");
  return {
    container, text, form, writes, calls: api.calls,
    press: (name: string) => click(button(name)),
    named: (name: string) => form().querySelector<HTMLButtonElement>(`button[aria-label="${name}"]`)!,
    field: (label: string) => [...form().querySelectorAll("label")].find((item) => item.textContent === label)!.querySelector("input")!,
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

describe("application declaration editor", () => {
  const connected = {
    name: "github-app", repositoryId: "789", uid: REV_OLD, generation: 1,
    approvedBranch: { untrusted: true, truncated: false, text: "main", source: "github.branch" },
  };
  const source = { [`GET ${org}/sources`]: () => json({ items: [connected] }) };
  function existingGit() {
    const app = application();
    app.spec.source!.git!.sourceRef = connected.uid;
    app.spec.build!.registryRef = registry.uid;
    return app;
  }

  it("omits the app form and its action-only reads under a write lock", async () => {
    const p = await render({}, true);
    expect(p.form()).toBeNull();
    expect(p.text()).toContain("쓰기가 잠겨");
    expect(p.calls.some((c) => /\/(sources|registries|build-pools)$/.test(c.path))).toBe(false);
    expect(p.writes()).toHaveLength(0);
  });

  it("changes build settings while preserving unedited inputs and hiding build arguments", async () => {
    const app = existingGit();
    app.spec.build!.args = { PROFILE: "unshown-build-argument" };
    const p = await render({ ...source, [`GET ${APP_PATH}`]: json(app) });
    await p.press("선언 수정");
    expect(p.calls.some((c) => c.path.endsWith("/sources"))).toBe(false);
    await p.choose("git");
    expect(p.input('[placeholder="owner/repository"]').value).toBe("acme/api");
    expect(p.form().textContent).toContain("github-app");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input('[placeholder="owner/repository"]'), "other/repo");
    expect(p.disabled()).toBe(true);
    expect(p.text()).toContain("빌드 자료");
    await typeInto(p.input('[placeholder="owner/repository"]'), "acme/api");
    await typeInto(p.input('[placeholder="."]'), "services/api");
    await typeInto(p.input('[placeholder="Dockerfile"]'), "Dockerfile.release");
    await typeInto(p.input('[placeholder="production"]'), "runtime");
    expect(p.text()).not.toContain("unshown-build-argument");
    expect(p.text()).toContain("Dockerfile → Dockerfile.release");
    app.spec.source!.git!.context = "services/api";
    app.spec.build!.dockerfile = "Dockerfile.release";
    app.spec.build!.target = "runtime";
    await p.review(`${ENV_PATH}/spec/plan`, {
      documents: [{ apiVersion: app.apiVersion, kind: app.kind, metadata: { name: "api" }, spec: app.spec }],
      baseGenerations: { "Application/api": 3 },
    });
  });

  it("replaces a pinned image only after an approved Git source and registry are selected", async () => {
    const app = application({}, { source: { image: `${image}@${digest}` } });
    delete app.spec.build;
    const p = await render({ ...source, [`GET ${APP_PATH}`]: json(app) });
    await p.press("선언 수정");
    await p.choose("git");
    expect(p.text()).toContain("고정 다이제스트가 해제");
    expect(p.input('[placeholder="sha256:…"]')).toBeNull();
    await p.choose(connected.uid);
    await typeInto(p.input('[placeholder="owner/repository"]'), "acme/api");
    expect(p.disabled()).toBe(true);
    await p.choose(registry.uid);
    expect(p.disabled()).toBe(false);
    app.spec.source = { git: { sourceRef: connected.uid, url: "https://github.com/acme/api", ref: "main", context: "." } };
    app.spec.build = { strategy: "dockerfile", dockerfile: "Dockerfile", registryRef: registry.uid };
    await p.review(`${ENV_PATH}/spec/plan`, {
      documents: [{ apiVersion: app.apiVersion, kind: app.kind, metadata: { name: "api" }, spec: app.spec }],
      baseGenerations: { "Application/api": 3 },
    });
  });

  it("updates and removes only explicitly edited variables and reviews multiple services together", async () => {
    const app = existingGit();
    const api = app.spec.services.api!;
    api.resources = { limits: { cpu: "1", memory: "32Mi" } };
    api.secretDelivery = { DB: "file" };
    api.env!.REMOVE_ME = "old-value-never-shown";
    api.env!.MODE = "unchanged-until-edited";
    const p = await render({ [`GET ${APP_PATH}`]: json(app) });
    await p.press("선언 수정");
    expect(p.named("DB · 값 변경")).toBeNull();
    await click(p.named("MODE · 값 변경"));
    const value = p.field("새 공개 값");
    expect(value.value).toBe("");
    expect(document.activeElement).toBe(value);
    expect(p.disabled()).toBe(true);
    await typeInto(value, "user-edited-value");
    await click(p.named("REMOVE_ME · 삭제"));
    expect(document.activeElement?.textContent).toBe("취소");
    expect(p.form().textContent).toContain("삭제 예정");
    await click(document.activeElement!);
    expect(p.named("REMOVE_ME · 삭제")).toBeTruthy();
    await click(p.named("REMOVE_ME · 삭제"));
    await typeInto(p.input('[placeholder="500m"]'), "250m");
    await typeInto(p.input('[placeholder="256Mi"]'), "");
    await p.choose("worker");
    await p.press("환경 변수 추가");
    await typeInto(p.input('[placeholder="LOG_LEVEL"]'), "LOG_LEVEL");
    await click(p.input('[type="checkbox"]'));
    expect(p.disabled()).toBe(false);
    await p.choose("api");
    expect(p.field("새 공개 값").value).toBe("user-edited-value");
    expect(p.text()).toContain("~MODE, -REMOVE_ME");
    expect(p.text()).toContain("+LOG_LEVEL");
    for (const hidden of ["unchanged-until-edited", "old-value-never-shown", "user-edited-value", "00000000-0000-4000-8000-0000000000f4"]) {
      expect(p.text()).not.toContain(hidden);
    }
    api.resources = { limits: { cpu: "250m" } };
    api.env!.MODE = "user-edited-value";
    delete api.env!.REMOVE_ME;
    app.spec.services.worker!.env = { LOG_LEVEL: "" };
    await p.review(`${ENV_PATH}/spec/plan`, {
      documents: [{ apiVersion: app.apiVersion, kind: app.kind, metadata: { name: "api" }, spec: app.spec }],
      baseGenerations: { "Application/api": 3 },
    });
  });

  it("does not send Docker-only fields after selecting a Kubernetes destination", async () => {
    const app = existingGit();
    const target = placementGroup(REV_NEW, "cluster");
    target.spec.runtime = "kubernetes";
    target.spec.targetRefs = [{ kind: "Cluster", uid: APP_ID }];
    const p = await render({
      ...dormant(), [`GET ${APP_PATH}`]: json(app), [`GET ${org}/placement-groups`]: json({ items: [group, target] }),
    });
    await p.press("선언 수정");
    await typeInto(p.input('[placeholder="500m"]'), "500m");
    await p.choose(target.metadata.uid);
    expect(p.input('[placeholder="500m"]')).toBeNull();
    expect(p.disabled()).toBe(true);
    expect(p.text()).toContain("Docker 그룹");
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
    await p.press("이 서비스 변경 취소");
    expect(p.disabled()).toBe(false);
    app.spec.placements[0]!.groupRef = target.metadata.uid;
    await p.review(`${ENV_PATH}/spec/plan`, {
      documents: [{ apiVersion: app.apiVersion, kind: app.kind, metadata: { name: "api" }, spec: app.spec }],
      baseGenerations: { "Application/api": 3 },
    });
  });

  it("does not put unsupported read-model content in a form, a command or a preview", async () => {
    const app = existingGit();
    app.spec.release = { command: ["unsupported-command-argument"], idempotent: false };
    app.spec.source!.git!.url = "https://invalid.test/hidden/private-repository";
    app.spec.build!.dockerfile = "../hidden-dockerfile";
    app.spec.services.api!.resources = { limits: { cpu: "hidden-cpu" } };
    app.spec.services.api!.probes!.readiness!.httpGet!.path = "https://hidden-probe.test";
    const p = await render({ ...source, [`GET ${APP_PATH}`]: json(app) });
    await p.press("선언 수정");
    await p.choose("git");
    const rendered = [p.text(), ...Array.from(p.container.querySelectorAll("input"), (field) => field.value)];
    for (const hidden of ["unsupported-command-argument", "private-repository", "hidden-dockerfile", "hidden-cpu", "hidden-probe"]) {
      expect(rendered.join(" ")).not.toContain(hidden);
    }
    expect(p.disabled()).toBe(true);
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
  });
});

describe("managed PostgreSQL as a stateful application", () => {
  // The pinned image and topology come from managedpg.Render. These tests
  // exercise the existing generic deploy and approved artifact contracts.
  const pin = "sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328";
  const image = `docker.io/library/postgres:18.7@${pin}`;
  const account = { ...registry, name: "postgres-images", uid: "00000000-0000-4000-8000-000000000181", origin: "https://docker.io", repository: "library/postgres" };
  const password = "00000000-0000-4000-8000-000000000180";
  function managed() {
    const app = application({
      placements: [{ name: "primary", placementRef: PLACEMENT_API }],
      services: [{ name: "postgresql", readyReplicas: 1, observedAt: T0 }],
    }, {
      source: { image },
      services: {
        postgresql: {
          type: "worker", availability: "stateful", image,
          ports: [{ name: "postgresql", port: 5432, protocol: "tcp" }],
          env: { POSTGRES_PASSWORD: { secretRef: password } }, secretDelivery: { POSTGRES_PASSWORD: "file" },
          volumes: [{ claimRef: REV_OLD, mountPath: "/var/lib/postgresql" }],
        },
      },
      placements: [{ name: "primary", service: "postgresql", groupRef: GROUP_ID, replicas: 1, scheduling: { serverRef: SERVER_ID } }],
    });
    delete app.spec.build;
    return render({ [`GET ${APP_PATH}`]: json(app), [`GET ${org}/registries`]: json({ items: [account, registry] }) });
  }

  it("keeps the digest pinned and offers a redeploy with the data-loss warning", async () => {
    const p = await managed();
    expect(p.input().readOnly).toBe(true);
    expect(p.input().value).toBe(pin);
    expect(p.form().textContent).toContain("먼저 백업을 확인");
    expect(p.disabled()).toBe(false);
    expect(p.text()).not.toContain(password);
    await p.review(`${APP_PATH}/releases/plan`, { baseGeneration: 3, oci: { digest: pin } });
  });

  it("allows artifact registration with the matching registry and without a Git SHA", async () => {
    const p = await managed();
    await p.press("이미지 등록");
    expect(p.form().textContent).toContain("docker.io/library/postgres");
    expect(p.form().textContent).not.toContain("registry.example:5443");
    expect(p.input().value).toBe(pin);
    expect(p.disabled()).toBe(false);
    expect(p.text()).not.toContain("POSTGRES_PASSWORD");
    expect(p.text()).not.toContain(password);
    await p.review(`${APP_PATH}/artifacts/plan`, { baseGeneration: 3, registryRef: account.uid, digest: pin });
  });
});
