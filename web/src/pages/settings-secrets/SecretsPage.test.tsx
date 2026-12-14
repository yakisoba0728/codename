import { describe, expect, it } from "vitest";
import type { Schemas } from "../../api/types";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { APP_ID, ENV_ID, ORG_ID, PROJECT_ID } from "../../../test/fixtures";
import { SecretsPage } from "./SecretsPage";

type SecretRef = Schemas["SecretRef"];

const SECRETS = `GET /api/v1/organizations/${ORG_ID}/secret-refs`;
const PROJECTS = `GET /api/v1/organizations/${ORG_ID}/projects`;
const ENVS = `GET /api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/environments`;
const APPS = `GET /api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/environments/${ENV_ID}/applications`;
const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<SecretsPage params={{ org: ORG_ID }} query={{}} />, { routes });

function secret(n: number, name: string, key: string, status: Partial<SecretRef["status"]> = {}, metadata: Partial<SecretRef["metadata"]> = {}): SecretRef {
  return {
    apiVersion: "codename.example/v1alpha1",
    kind: "SecretRef",
    metadata: {
      uid: `00000000-0000-4000-8000-000000000f${n.toString(16).padStart(2, "0")}`,
      name,
      generation: 1,
      resourceVersion: "1",
      createdAt: "2026-12-01T00:00:00Z",
      updatedAt: "2026-12-10T00:00:00Z",
      org: ORG_ID,
      ...metadata,
    },
    spec: { key },
    status: { phase: "Ready", observedGeneration: 1, conditions: [], ...status },
  };
}

const names = {
  [PROJECTS]: json({ items: [{ metadata: { uid: PROJECT_ID, name: "storefront" } }] }),
  [ENVS]: json({ items: [{ metadata: { uid: ENV_ID, name: "production" } }] }),
  [APPS]: json({ items: [{ metadata: { uid: APP_ID, name: "api" } }] }),
};

describe("secrets screen", () => {
  it("lists metadata with scope, version, users and state, attention first", async () => {
    const page = await render({
      ...names,
      [SECRETS]: json({
        items: [
          secret(1, "registry-token", "REGISTRY_TOKEN", { version: 5 }),
          secret(
            2,
            "database-url",
            "DATABASE_URL",
            { version: 3, usedBy: [{ kind: "Application", uid: APP_ID }, { kind: "Server", uid: "00000000-0000-4000-8000-000000000101" }] },
            { project: PROJECT_ID, environment: ENV_ID },
          ),
          secret(3, "smtp-password", "SMTP_PASSWORD", { phase: "Degraded", needsReview: true, version: 4 }, { project: PROJECT_ID }),
        ],
      }),
    });

    const rows = [...page.container.querySelectorAll("tbody tr")];
    expect(rows.map((r) => r.querySelector("td")?.textContent)).toEqual([
      "smtp-passwordSMTP_PASSWORD",
      "database-urlDATABASE_URL",
      "registry-tokenREGISTRY_TOKEN",
    ]);
    // needs attention: the phase and the review mark
    expect(rows[0]?.textContent).toContain("Degraded");
    expect(rows[0]?.textContent).toContain("검토 필요");
    expect(rows[0]?.textContent).toContain("프로젝트");
    expect(rows[0]?.textContent).toContain("storefront");
    expect(rows[0]?.textContent).toContain("v4");
    // an environment secret names its project and environment, and links to the app that uses it
    expect(rows[1]?.textContent).toContain("환경");
    expect(rows[1]?.textContent).toContain("storefront / production");
    const links = [...(rows[1]?.querySelectorAll("a") ?? [])].map((a) => [a.textContent, a.getAttribute("href")]);
    expect(links).toContainEqual(["production", `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}`]);
    expect(links).toContainEqual(["api", `#/orgs/${ORG_ID}/projects/${PROJECT_ID}/envs/${ENV_ID}/apps/${APP_ID}`]);
    expect(rows[1]?.textContent).toContain("Server");
    // an organization secret nobody uses
    expect(rows[2]?.textContent).toContain("조직");
    expect(rows[2]?.textContent).toContain("사용하는 곳 없음");
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
    // CLI next steps: values come in on stdin, and nothing here shows a value
    expect(page.text()).toContain("codename secret set <KEY>");
    expect(page.text()).toContain("--from-stdin");
    expect(page.text()).toContain("codename secret bind <secret-ref-id>");
    expect(page.text()).toContain("codename secret revoke <secret-ref-id>");
    expect(page.text()).toContain("codename plan apply");
  });

  it("renders no secret value even if a response carries a value-like field", async () => {
    const leaky = secret(1, "database-url", "DATABASE_URL");
    const page = await render({
      [SECRETS]: json({
        items: [{ ...leaky, value: "hunter2-super-secret", spec: { ...leaky.spec, value: "hunter2-super-secret" }, status: { ...leaky.status, plaintext: "hunter2-super-secret" } }],
      }),
    });
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(1);
    expect(page.text()).not.toContain("hunter2");
    expect(page.container.querySelector("[title*=\"hunter2\"]")).toBeNull();
  });

  it("shows IDs when the names cannot be read, and the row text as text", async () => {
    const page = await render({
      [SECRETS]: json({
        items: [secret(1, "<b>bold</b>", "KEY", { usedBy: [{ kind: "Application", uid: APP_ID }] }, { project: PROJECT_ID, environment: ENV_ID })],
      }),
    });
    const row = page.container.querySelector("tbody tr");
    expect(row?.querySelector("b")).toBeNull();
    expect(row?.textContent).toContain("<b>bold</b>");
    expect(row?.querySelector(`code[title="${ENV_ID}"]`)).not.toBeNull();
    expect(row?.querySelector(`code[title="${APP_ID}"]`)).not.toBeNull();
  });

  it("says so when the list was cut off at the page cap", async () => {
    const page = await render({
      [SECRETS]: (request) => json({ items: [secret(request.url.length, "s", "K")], nextPageToken: `t${request.url.length}` }),
    });
    expect(page.text()).toContain("앞쪽");
  });

  it("points an empty organization at setting a secret from stdin", async () => {
    const page = await render({ [SECRETS]: json({ items: [] }) });
    expect(page.text()).toContain("등록된 시크릿이 없습니다");
    expect(page.text()).toContain("codename secret set <KEY>");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("shows the error code and retries", async () => {
    let fail = true;
    const page = await render({ [SECRETS]: () => (fail ? problem(503, "E-SYS-002", "제어 평면을 사용할 수 없습니다", { retryable: true }) : json({ items: [] })) });
    expect(page.container.querySelector('[role="alert"]')?.textContent).toContain("E-SYS-002");
    fail = false;
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent === "다시 시도");
    await click(retry as HTMLButtonElement);
    expect(page.container.querySelector('[role="alert"]')).toBeNull();
    expect(page.text()).toContain("등록된 시크릿이 없습니다");
  });

  it("renders a loading state first", async () => {
    const page = await render({ [SECRETS]: () => new Promise<Response>(() => undefined) });
    expect(page.container.querySelector('[role="status"]')?.textContent).toBe("불러오는 중…");
  });
});
