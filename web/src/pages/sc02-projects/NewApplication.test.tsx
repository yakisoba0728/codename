import { act } from "react";
import { describe, expect, it } from "vitest";
import { I18nProvider } from "@/i18n/I18nProvider";
import { json, problem, type Reply } from "../../../test/fake-fetch";
import {
  access, APP_ID, changePlan, ENV_ID, ENV_PATH, envApp, environment, GROUP_ID, ORG_ID, placementGroup, PROJECT_ID,
  project, server, SERVER_ID,
} from "../../../test/fixtures";
import { click, renderPage, submit, typeInto } from "../../../test/render";
import { EnvironmentPage } from "./EnvironmentPage";

const params = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID };
const org = `/api/v1/organizations/${ORG_ID}`;
const projectPath = `${org}/projects/${PROJECT_ID}`;
const sibling = "00000000-0000-4000-8000-000000000402";
const registry = {
  uid: "00000000-0000-4000-8000-000000000403", name: "ci", generation: 4,
  origin: "https://registry.example", repository: "team/hello",
};
const digest = `sha256:${"a".repeat(64)}`;
const spec = `${ENV_PATH}/spec/plan`;

function response() {
  const plan = changePlan({ baseGeneration: 1 });
  plan.spec.subjectRef = { kind: "Environment", uid: ENV_ID };
  return json(plan, 201);
}

async function render(over: Record<string, Reply> = {}, locale: "ko" | "en" = "ko", open = true, locked = false) {
  const group = placementGroup(GROUP_ID, "workloads");
  group.status.phase = "Unknown";
  group.spec.edgeServerRef = SERVER_ID;
  const { container, calls, text } = await renderPage(
    <I18nProvider locale={locale}><EnvironmentPage params={params} query={open ? { newApp: "1" } : {}} /></I18nProvider>,
    { context: { access: access({ restoreLocked: locked }) }, routes: {
      [`GET ${projectPath}`]: json(project(PROJECT_ID, "store")),
      [`GET ${ENV_PATH}`]: json(environment(ENV_ID, "production", PROJECT_ID)),
      [`GET ${ENV_PATH}/applications`]: json({ items: [] }),
      [`GET ${projectPath}/environments`]: json({ items: [environment(sibling, "staging", PROJECT_ID)] }),
      [`GET ${org}/registries`]: json({ items: [registry] }),
      [`GET ${org}/servers`]: json({ items: [server(SERVER_ID, "work", "Ready")] }),
      [`GET ${org}/placement-groups`]: json({ items: [group] }),
      [`POST ${spec}`]: response,
      ...over,
    } },
  );
  const form = () => container.querySelector("form")!;
  return {
    calls, container, form, text,
    writes: () => calls.filter((c) => c.method !== "GET"),
    async choose(value: string) {
      const select = [...form().querySelectorAll("select")].find((s) => [...s.options].some((o) => o.value === value))!;
      await act(async () => {
        select.value = value;
        select.dispatchEvent(new Event("change", { bubbles: true }));
      });
    },
    field(label: string) {
      return [...form().querySelectorAll("label")].find((row) => row.textContent === label)!.querySelector("input")!;
    },
    input: (placeholder = "hello") => form().querySelector<HTMLInputElement>(`input[placeholder="${placeholder}"]`)!,
    button: (label: string) => [...container.querySelectorAll("button")].find((b) => b.textContent === label)!,
    disabled: () => form().querySelector<HTMLButtonElement>('button[type="submit"]')!.disabled,
  };
}

describe("SC-02 image application creation", () => {
  it("opens on demand, guards IME Enter and cancels without saving the draft", async () => {
    const p = await render({}, "ko", false);
    expect(p.form()).toBeNull();
    expect(p.calls.some((c) => c.path.endsWith("/registries"))).toBe(false);
    const open = p.button("새 앱 만들기");
    await click(open);
    expect(p.form().textContent).toContain("운영 환경입니다");
    expect(p.form().textContent).toContain("Unknown");
    await typeInto(p.input(), "hello-world");
    expect(p.disabled()).toBe(false);
    const enter = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true, isComposing: true });
    await act(async () => { p.input().dispatchEvent(enter); });
    expect(enter.defaultPrevented).toBe(true);
    await click(p.button("취소"));
    expect(p.form()).toBeNull();
    expect(document.activeElement).toBe(open);
    await click(open);
    expect(p.input().value).toBe("");
    expect(p.writes()).toHaveLength(0);
  });

  it("uses the chosen repository and group and keeps public routing out of a creation plan", async () => {
    const p = await render();
    await typeInto(p.input(), "hello");
    await typeInto(p.input("sha256:…"), digest);
    await typeInto(p.input("/healthz"), "/ready");
    await typeInto(p.input("app.example.test"), "hello.example.test");
    expect(p.text()).toContain(`codename app create hello --image registry.example/team/hello@${digest}`);
    expect(p.text()).toContain("codename route set");
    await submit(p.form());
    expect(p.writes()).toHaveLength(1);
    expect(p.writes()[0]?.path).toBe(spec);
    expect(p.writes()[0]?.body).toEqual({
      documents: [{
        apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name: "hello" },
        spec: {
          source: { image: `registry.example/team/hello@${digest}` },
          services: { web: {
            type: "web", availability: "replicated", ports: [{ name: "http", port: 8080, protocol: "http" }],
            probes: { readiness: { httpGet: { path: "/ready" }, interval: 10, timeout: 3 } },
          } },
          placements: [{ name: "default", service: "web", groupRef: GROUP_ID, replicas: 1 }],
        },
      }],
      baseGenerations: { "Application/hello": 0 },
    });
    expect(window.location.hash).toBe(`#/change-plans/${changePlan().metadata.uid}`);
  });

  it("keeps an unpinned English draft and its request key when a submission is retried", async () => {
    let fail = true;
    const p = await render({ [`POST ${spec}`]: () => fail ? problem(503, "E-SYS-002", "later", { retryable: true }) : response() }, "en");
    await typeInto(p.input(), "hello");
    expect(p.text()).toContain("Create and review plan");
    expect(p.text()).toContain("spec-plan.json");
    await submit(p.form());
    expect(p.text()).toContain("E-SYS-002");
    expect(p.input().value).toBe("hello");
    fail = false;
    await submit(p.form());
    expect(p.writes()).toHaveLength(2);
    expect(p.writes()[1]!.body).toMatchObject({ documents: [{ spec: { source: { image: "registry.example/team/hello" } } }] });
    expect(p.writes()[0]!.headers["idempotency-key"]).toBeTruthy();
    expect(p.writes()[0]!.headers["idempotency-key"]).toBe(p.writes()[1]!.headers["idempotency-key"]);
    expect(window.location.hash).toBe(`#/change-plans/${changePlan().metadata.uid}`);
  });

  it("requires following a scoped link to change environment and never writes across scopes", async () => {
    const p = await render({
      [`GET ${projectPath}/environments`]: json({ items: [
        environment(sibling, "staging", PROJECT_ID), environment(APP_ID, "outside", GROUP_ID),
      ] }),
    });
    await typeInto(p.input(), "hello");
    const env = p.form().querySelector("select")!;
    expect(env.options).toHaveLength(2);
    await act(async () => {
      env.value = sibling;
      env.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(p.disabled()).toBe(true);
    expect(p.form().querySelector("a")?.getAttribute("href")).toBe(
      `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${sibling}?newApp=1`,
    );
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
  });

  it("rejects duplicate names, invalid digests, excessive replicas, paths and ports before submitting", async () => {
    const p = await render({
      [`GET ${ENV_PATH}/applications`]: json({ items: [envApp(APP_ID, "taken", "Ready")] }),
      [`GET ${ENV_PATH}/applications/${APP_ID}/releases`]: json({ items: [] }),
    });
    for (const name of ["taken", "hello;id", "-invalid"]) {
      await typeInto(p.input(), name);
      expect(p.disabled()).toBe(true);
    }
    await typeInto(p.input(), "good");
    const [port, replicas] = p.form().querySelectorAll<HTMLInputElement>('input[type="number"]');
    for (const [field, value] of [
      [port!, "65536"], [replicas!, "2"], [p.input("/healthz"), "/../path"], [p.input("sha256:…"), `sha256:${"0".repeat(64)}`],
    ] as const) {
      const previous = field.value;
      await typeInto(field, value);
      expect(p.disabled()).toBe(true);
      await submit(p.form());
      await typeInto(field, previous);
      expect(p.disabled()).toBe(false);
    }
    expect(p.writes()).toHaveLength(0);
  });

  it("omits ambiguous and foreign choices and keeps unregistered resources in the CLI guide", async () => {
    const foreign = placementGroup(GROUP_ID, "wrong-org");
    foreign.metadata.org = ENV_ID;
    const p = await render({
      [`GET ${org}/placement-groups`]: json({ items: [foreign] }),
      [`GET ${org}/registries`]: json({ items: [registry, registry, { ...registry, uid: APP_ID, origin: "https://user@invalid.example" }] }),
    });
    expect(p.form().textContent).not.toContain("wrong-org");
    expect(p.form().textContent).not.toContain(registry.repository);
    expect(p.form().textContent).not.toContain("invalid.example");
    await typeInto(p.input(), "launch");
    await typeInto(p.input("registry.example.test/team/hello"), "images.example/work/demo");
    await typeInto(p.input("sha256:…"), digest);
    expect(p.text()).toContain("codename registry set");
    expect(p.text()).toContain("codename placement-group apply");
    expect(p.disabled()).toBe(true);
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
  });
});

describe("SC-02 application presets and GitHub builds", () => {
  const source = {
    uid: "00000000-0000-4000-8000-000000000404", generation: 2, name: "connected", repositoryId: "12345",
    approvedBranch: { text: "refs/heads/stable", source: "github.branch", truncated: false, untrusted: true },
  };
  const pool = {
    ...placementGroup(APP_ID, "builder-east"), kind: "BuildPool",
    spec: { architecture: "amd64", serverRefs: [SERVER_ID], maxConcurrent: 3 }, status: { phase: "Pending" },
  };

  it("hides the form and does not fetch choices when writes are locked", async () => {
    const p = await render({}, "ko", true, true);
    expect(p.form()).toBeNull();
    expect(p.text()).toContain("쓰기가 잠겨");
    expect(p.calls.some((c) => /\/(registries|sources|build-pools)$/.test(c.path))).toBe(false);
    expect(p.writes()).toHaveLength(0);
  });

  it("plans an API from one connected source and its fixed branch, leaving build pool selection to deployment", async () => {
    const p = await render({
      [`GET ${org}/sources`]: json({ items: [source] }),
      [`GET ${org}/build-pools`]: json({ items: [pool] }),
    }, "en");
    expect(p.text()).toContain("whole organization");
    expect(p.calls.some((c) => c.path.endsWith("/sources"))).toBe(false);
    await typeInto(p.input(), "hello");
    await p.choose("api");
    await p.choose("git");
    expect(p.form().textContent).toContain("builder-east");
    expect(p.input("app.example.test")).toBeNull();
    expect(p.input("sha256:…")).toBeNull();
    expect(p.input("/healthz").value).toBe("/healthz");
    await p.choose(source.uid);
    expect(p.form().textContent).toContain("refs/heads/stable");
    expect(p.form().querySelector('input[value="refs/heads/stable"]')).toBeNull();
    expect(p.disabled()).toBe(true);
    await p.choose(registry.uid);
    for (const invalid of ["https://github.com/team/api", "team/api.git", "team/../api", "team/api?ref=test"]) {
      await typeInto(p.input("owner/repository"), invalid);
      expect(p.disabled()).toBe(true);
    }
    await typeInto(p.input("owner/repository"), "Team/Api");
    await typeInto(p.input("."), "../outside");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input("."), "app");
    await typeInto(p.input("Dockerfile"), "docker/Api.Dockerfile");
    await typeInto(p.input("production"), "build stage");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input("production"), "production");
    await typeInto(p.field("Readiness interval (seconds)"), "15");
    await typeInto(p.field("Timeout (seconds)"), "4");
    expect(p.text()).not.toContain("codename app create");
    expect(p.text()).toContain("spec-plan.json");
    await submit(p.form());
    expect(p.writes()).toHaveLength(1);
    expect(p.writes()[0]?.path).toBe(spec);
    expect(p.writes()[0]?.body).toEqual({
      documents: [{
        apiVersion: "codename.example/v1alpha1", kind: "Application", metadata: { name: "hello" },
        spec: {
          source: { git: { url: "https://github.com/Team/Api", sourceRef: source.uid, ref: "refs/heads/stable", context: "app" } },
          build: { strategy: "dockerfile", dockerfile: "docker/Api.Dockerfile", target: "production", registryRef: registry.uid },
          services: { api: {
            type: "web", availability: "replicated", ports: [{ name: "http", port: 8080, protocol: "http" }],
            probes: { readiness: { httpGet: { path: "/healthz" }, interval: 15, timeout: 4 } },
          } },
          placements: [{ name: "default", service: "api", groupRef: GROUP_ID, replicas: 1 }],
        },
      }],
      baseGenerations: { "Application/hello": 0 },
    });
    expect(window.location.hash).toBe(`#/change-plans/${changePlan().metadata.uid}`);
  });

  it("keeps Docker edits across presets and does not print variable values in the CLI preview", async () => {
    let fail = true;
    const p = await render({ [`POST ${spec}`]: () => fail ? problem(503, "E-SYS-002", "later", { retryable: true }) : response() });
    expect(p.text()).toContain("환경 화면 상단");
    await typeInto(p.input(), "events");
    await p.choose("static");
    expect(p.input("/healthz").value).toBe("/");
    expect(p.form().querySelector<HTMLInputElement>('input[type="number"]')?.value).toBe("80");
    await typeInto(p.input("500m"), "500m");
    await typeInto(p.input("256Mi"), "5Mi");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input("256Mi"), "256Mi");
    await click(p.button("환경 변수 추가"));
    expect(document.activeElement).toBe(p.input("LOG_LEVEL"));
    await typeInto(p.input("LOG_LEVEL"), "AUTH");
    await typeInto(p.field("새 공개 값"), "first-public-value");
    expect(p.disabled()).toBe(true);
    await typeInto(p.input("LOG_LEVEL"), "MODE");
    await p.choose("worker");
    expect(p.input("/healthz")).toBeNull();
    expect(p.input("app.example.test")).toBeNull();
    expect(p.field("새 공개 값").value).toBe("first-public-value");
    expect(p.text()).not.toContain("first-public-value");
    expect(p.text()).not.toContain("codename app create");
    expect(p.text()).toContain("환경 변수 값은 CLI 예시에 넣지 않습니다");
    await submit(p.form());
    expect(p.writes()).toHaveLength(1);
    expect(p.text()).toContain("E-SYS-002");
    await typeInto(p.field("새 공개 값"), "second-public-value");
    expect(p.text()).not.toContain("E-SYS-002");
    fail = false;
    await submit(p.form());
    expect(p.writes()).toHaveLength(2);
    expect(p.writes()[1]!.headers["idempotency-key"]).not.toBe(p.writes()[0]!.headers["idempotency-key"]);
    expect(p.writes()[1]!.body).toMatchObject({ documents: [{ spec: {
      services: { worker: {
        type: "worker", availability: "replicated", ports: [{ name: "tcp", port: 9000, protocol: "tcp" }],
        env: { MODE: "second-public-value" }, resources: { limits: { cpu: "500m", memory: "256Mi" } },
      } },
      placements: [{ name: "default", service: "worker", groupRef: GROUP_ID, replicas: 1 }],
    } }] });
    expect(JSON.stringify(p.writes()[1]!.body)).not.toContain("probes");
  });

  it("keeps the draft during a resource refresh but requires a fresh group selection when its ID disappears", async () => {
    let next = false;
    const p = await render({
      [`GET ${org}/placement-groups`]: () => json({ items: [placementGroup(next ? APP_ID : GROUP_ID, "workloads")] }),
    });
    await typeInto(p.input(), "hello");
    await typeInto(p.input("500m"), "350m");
    expect(p.disabled()).toBe(false);
    const refresh = [...p.form().querySelectorAll("button")].find((button) => button.textContent === "새로 고침")!;
    next = true;
    await click(refresh);
    expect(p.input().value).toBe("hello");
    expect(p.disabled()).toBe(true);
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
    await p.choose(APP_ID);
    expect(p.input("500m").value).toBe("350m");
    await submit(p.form());
    expect(p.writes()[0]?.body).toMatchObject({ documents: [{ spec: {
      services: { web: { resources: { limits: { cpu: "350m" } } } }, placements: [{ groupRef: APP_ID }],
    } }] });
  });

  it("recovers the GitHub list independently without losing the app draft", async () => {
    let failed = true;
    const p = await render({
      [`GET ${org}/sources`]: () => failed ? problem(503, "E-SYS-002", "later", { retryable: true }) : json({ items: [source] }),
      [`GET ${org}/build-pools`]: json({ items: [pool] }),
    }, "en");
    await typeInto(p.input(), "retry-app");
    await p.choose("git");
    expect(p.text()).toContain("E-SYS-002");
    expect(p.disabled()).toBe(true);
    await p.choose(registry.uid);
    failed = false;
    await click(p.button("Try again"));
    expect(p.input().value).toBe("retry-app");
    await p.choose(source.uid);
    await typeInto(p.input("owner/repository"), "Team/Api");
    expect(p.disabled()).toBe(false);
    expect(p.calls.filter((row) => row.path.endsWith("/sources"))).toHaveLength(2);
    expect(p.calls.filter((row) => row.path.endsWith("/build-pools"))).toHaveLength(1);
    expect(p.writes()).toHaveLength(0);
  });

  it("rejects ambiguous connections, truncated branches and foreign or invalid build pools", async () => {
    const invalid = { ...source, uid: SERVER_ID, name: "truncated", approvedBranch: { ...source.approvedBranch, truncated: true } };
    const foreign = { ...pool, metadata: { ...pool.metadata, name: "other-org", org: ENV_ID } };
    const p = await render({
      [`GET ${org}/sources`]: json({ items: [source, source, invalid, { ...source, uid: GROUP_ID, name: "stale", generation: 0 }] }),
      [`GET ${org}/build-pools`]: json({ items: [foreign, { ...pool, metadata: { ...pool.metadata, uid: SERVER_ID }, spec: { ...pool.spec, serverRefs: [] } }] }),
    });
    await typeInto(p.input(), "hello");
    await p.choose("git");
    for (const name of ["other-org", "builder-east", "truncated", "stale", "connected"]) expect(p.form().textContent).not.toContain(name);
    expect(p.text()).toContain("사용 가능한 GitHub 연결이 없습니다");
    expect(p.text()).toContain("선택할 수 있는 빌드 풀이 없습니다");
    await submit(p.form());
    expect(p.writes()).toHaveLength(0);
  });
});
