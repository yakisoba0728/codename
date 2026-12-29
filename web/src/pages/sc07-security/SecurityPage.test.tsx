import { describe, expect, it } from "vitest";
import type { TokenMetadata } from "@/api/types";
import { json, pageNumber, problem } from "../../../test/fake-fetch";
import { access, org, ENV_ID, ORG_ID, PROJECT_ID, token } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { SecurityPage } from "./SecurityPage";

const ACCESS = "GET /api/v1/access";
const TOKENS = `GET /api/v1/organizations/${ORG_ID}/tokens`;
const T = (n: number) => `00000000-0000-4000-8000-00000000a${n.toString(16).padStart(3, "0")}`;
const FUTURE = "2999-01-01T00:00:00Z";

const tokens: TokenMetadata[] = [
  token(T(1), { expiresAt: "2000-01-01T00:00:00Z", scopes: ["projects:read"] }),
  token(T(2), {
    kind: "ai",
    expiresAt: FUTURE,
    projectRef: PROJECT_ID,
    environmentRef: ENV_ID,
    scopes: ["applications:read", "releases:read", "logs:read", "audit:read", "projects:read"],
  }),
  token(T(3), { kind: "ci", expiresAt: FUTURE, revokedAt: "2026-12-01T00:00:00Z" }),
];

const render = (routes: Parameters<typeof renderPage>[1]["routes"]) =>
  renderPage(<SecurityPage params={{ org: ORG_ID }} query={{}} />, {
    routes: { ["GET /api/v1/organizations/" + ORG_ID]: json(org(ORG_ID, "acme")), ...routes },
  });

describe("SC-07 security and access", () => {
  it("shows the access state and the token table with the CLI commands", async () => {
    const page = await render({ [ACCESS]: json(access()), [TOKENS]: json({ items: tokens }) });
    const text = page.text();
    expect(text).toContain("https://manage.codename.example");
    expect(text).toContain("비공개 접속");
    expect(text).toContain("tailscale");
    expect(text).toContain("구성됨");
    expect(text).toContain("사용 중");
    expect(text).toContain("standard");
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);

    const rows = [...page.container.querySelectorAll("tbody tr")];
    expect(rows).toHaveLength(3);
    // usable first (the AI token), then expired, then revoked
    expect(rows[0]?.textContent).toContain("ai");
    expect(rows[0]?.textContent).toContain("사용 가능");
    expect(rows[0]?.textContent).toContain("+2");
    expect(rows[0]?.querySelector("a")?.getAttribute("href")).toBe(
      `#/orgs/${ORG_ID}/projects/00000000-0000-4000-8000-000000000301/envs/00000000-0000-4000-8000-000000000401`,
    );
    expect(rows[1]?.textContent).toContain("만료됨");
    expect(rows[2]?.textContent).toContain("폐기됨");

    expect(text).toContain("codename status");
    expect(text).toContain(`codename token create --kind ai --org-id ${ORG_ID}`);
    expect(text).toContain(`codename token revoke <token-id> --org-id ${ORG_ID}`);
    expect(text).toContain("codename ai disable");
    // metadata only: no secret-looking value anywhere
    expect(text).not.toMatch(/cdn_(pat|ai|ci)_/);
  });

  it("shows the exposure exactly as the shell indicator does and warns about gaps", async () => {
    const page = await render({
      [ACCESS]: json(access({ publicExposure: true, accessProfile: "public", adminMfaConfigured: false, managementTlsTermination: "edge" })),
      [TOKENS]: json({ items: [] }),
    });
    expect(page.text()).toContain("공개 노출");
    expect(page.text()).toContain("관리 UI와 API가 공개 출처에 놓여 있습니다");
    expect(page.text()).toContain("관리자 MFA 또는 로그인 속도 제한이 빠져 있습니다");
    expect(page.text()).toContain("에지에서 끝납니다");
    expect(page.text()).toContain("구성 안 됨");
  });

  it("points an organization without tokens at issuing one", async () => {
    const page = await render({ [ACCESS]: json(access()), [TOKENS]: json({ items: [] }) });
    expect(page.text()).toContain("발급된 토큰이 없습니다");
    expect(page.text()).toContain("codename token create --kind ai");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("says so when the token list was cut off at the page cap", async () => {
    const page = await render({
      [ACCESS]: json(access()),
      [TOKENS]: (request) =>
        json({ items: [{ uid: T(pageNumber(request)), kind: "pat", expiresAt: FUTURE }], nextPageToken: `t${pageNumber(request)}` }),
    });
    expect(page.text()).toContain("앞쪽");
  });

  it("shows an error with its code and retries", async () => {
    let calls = 0;
    const page = await render({
      [ACCESS]: json(access()),
      [TOKENS]: () => (++calls === 1 ? problem(503, "E-PLATFORM-002", "unavailable", { retryable: true }) : json({ items: tokens })),
    });
    expect(page.text()).toContain("E-PLATFORM-002");
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("다시 시도"));
    expect(retry).toBeDefined();
    await click(retry!);
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(3);
  });

  it("shows an access error without hiding the tokens", async () => {
    const page = await render({ [ACCESS]: problem(500, "E-PLATFORM-001"), [TOKENS]: json({ items: tokens }) });
    expect(page.text()).toContain("E-PLATFORM-001");
    expect(page.container.querySelectorAll("tbody tr")).toHaveLength(3);
  });
});
