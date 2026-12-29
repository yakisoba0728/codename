import { act } from "react";
import { describe, expect, it } from "vitest";
import { I18nProvider } from "@/i18n/I18nProvider";
import { json, problem, type Reply } from "../../../test/fake-fetch";
import {
  APP_ID, changePlan, ENV_ID, ENV_PATH, envApp, environment, GROUP_ID, ORG_ID, placementGroup, PROJECT_ID,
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

async function render(over: Record<string, Reply> = {}, locale: "ko" | "en" = "ko", open = true) {
  const group = placementGroup(GROUP_ID, "workloads");
  group.status.phase = "Unknown";
  group.spec.edgeServerRef = SERVER_ID;
  const { container, calls, text } = await renderPage(
    <I18nProvider locale={locale}><EnvironmentPage params={params} query={open ? { newApp: "1" } : {}} /></I18nProvider>,
    { routes: {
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
