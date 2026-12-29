// @vitest-environment-options {"url":"https://manage.codename.example/"}
import { act } from "react";
import { describe, expect, it } from "vitest";
import { actionDigest } from "@/api/changes";
import { createClient } from "@/api/client";
import { createDevBearerSession } from "@/session/dev-bearer";
import { assertAccessible } from "../../../test/a11y";
import { fakeFetch, json, problem, type Reply } from "../../../test/fake-fetch";
import { APP_ID, ENV_ID, GROUP_ID, OP_ID, ORG_ID, PLAN_ID, PROJECT_ID, REV_NEW, SERVER_ID, TARGET_ID, access } from "../../../test/fixtures";
import { click, renderPage, settle, submit, typeInto } from "../../../test/render";
import { PreviewAccessActions } from "./PreviewAccessActions";
import { changePreviewAccess, eligiblePreview, loadPreviewAccess, trustedManagement, type PreviewProps } from "./previewAccess";

const path = `/api/v1/organizations/${ORG_ID}/projects/${PROJECT_ID}/preview-groups/${GROUP_ID}/access`;
const management = "https://manage.codename.example";
const zone = "preview.example.test";
const host = "pr-71-api-preview." + zone;
const headSha = "a".repeat(40);
const token = "d".repeat(460) + "." + "a".repeat(86);
const proof = "p".repeat(43);
const future = (seconds: number) => new Date(Date.now() + seconds * 1000).toISOString();
const expiresAt = future(7200);
const scope = { org: ORG_ID, project: PROJECT_ID, env: ENV_ID, app: APP_ID };
const binding = { generation: 3, headSha, number: 71 };
const candidate = {
  ...binding, phase: "active", applicationRef: TARGET_ID, environmentRef: SERVER_ID, operationRef: OP_ID, operationPhase: "Succeeded", expiresAt,
} as const;
const props: PreviewProps = { scope, groupId: GROUP_ID, candidate };
const target = { ...binding, environmentRef: SERVER_ID, applicationRef: TARGET_ID, host, expiresAt, links: [{ id: REV_NEW, expiresAt }] };
const status = { canShare: true, groupRef: GROUP_ID, projectRef: PROJECT_ID, zone, targets: [target] };
const issued = { ...binding, id: PLAN_ID, groupRef: GROUP_ID, projectRef: PROJECT_ID, environmentRef: SERVER_ID, host, token,
  exchangeBefore: future(50), expiresAt };
const options = () => ({ headers: { "Idempotency-Key": crypto.randomUUID() }, signal: new AbortController().signal });
const challenge = "/api/v1/auth/step-up/challenge";
const verify = "/api/v1/auth/step-up/verify";

function api(routes: Record<string, Reply>) {
  const mock = fakeFetch(routes);
  return { calls: mock.calls, client: createClient({ session: createDevBearerSession(), fetch: mock.fetch, language: () => "ko" }) };
}

function button(text: string) {
  const result = Array.from(document.querySelectorAll("button")).find((element) => element.textContent === text);
  expect(result).toBeDefined();
  return result!;
}

function routes() {
  const until = future(3590);
  return {
    ["GET " + path]: json(status),
    ["POST " + path + "/share"]: json({ ...issued, exchangeBefore: until, expiresAt: until }),
    ["POST " + path + "/revoke"]: json({ id: REV_NEW, revokedAt: new Date().toISOString() }),
    ["POST " + challenge]: json({ challengeId: TARGET_ID, expiresAt: future(120) }),
    ["POST " + verify]: json({ proof, expiresAt: future(120) }),
  };
}

describe("dedicated preview access", () => {
  it("requires a complete live deployment and a matching HTTPS origin", () => {
    expect(trustedManagement(management, management)).toBe(true);
    expect(trustedManagement("http://localhost", "http://localhost")).toBe(false);
    expect(trustedManagement(management, "https://other.example")).toBe(false);
    expect(eligiblePreview(props, Date.now())).toBe(true);
    for (const override of [
      { generation: 0 }, { headSha: "z".repeat(40) }, { phase: "retired" as const }, { operationPhase: "Prepare" as const },
      { applicationRef: APP_ID }, { environmentRef: ENV_ID }, { expiresAt: future(-1) }, { failure: "blocked" as const },
    ]) {
      expect(eligiblePreview({ ...props, candidate: { ...candidate, ...override } }, Date.now())).toBe(false);
    }
  });

  it("binds open to the target and uses only the reserved path with a fragment", async () => {
    const { client, calls } = api({ ["GET " + path]: json(status), ["POST " + path + "/open"]: json(issued) });
    const live = await loadPreviewAccess(client, props, management, options().signal);
    const result = await changePreviewAccess(client, props, live, { kind: "open" }, options());
    expect(result).toEqual({ kind: "open", url: "https://" + host + "/.well-known/codename/preview/exchange#" + token });
    expect(calls[1]?.body).toEqual(binding);
    expect(calls[1]?.headers["idempotency-key"]).toBeTruthy();
    expect(JSON.stringify(calls)).not.toContain(token);
  });

  it("rejects unbound hosts, cross-project data, stale generations and excess share privileges", async () => {
    for (const mismatch of [
      { ...status, zone: "example.test" }, { ...status, projectRef: TARGET_ID }, { ...status, groupRef: SERVER_ID },
      { ...status, canShare: false }, { ...status, targets: [target, target] },
      ...[{ generation: 2 }, { applicationRef: APP_ID }, { host: "pr-2-api-preview." + zone }, { host: host + "@example.test" },
        { host: host + "/path" }, { host: host + ".test" }, { expiresAt: future(600) }].map((change) =>
        ({ ...status, targets: [{ ...target, ...change }] })),
    ]) {
      const { client } = api({ ["GET " + path]: json(mismatch) });
      await expect(loadPreviewAccess(client, props, management, options().signal)).rejects.toThrow();
    }
  });

  it("does not reveal an invalid grant or accept a late response after cancellation", async () => {
    for (const change of [
      { host: "pr-71-other-preview." + zone }, { token: token + "#extra" }, { headSha: "b".repeat(40) },
      { generation: 4 }, { exchangeBefore: future(90) }, { expiresAt: future(13000) }, { environmentRef: TARGET_ID },
    ]) {
      const { client } = api({ ["GET " + path]: json(status), ["POST " + path + "/open"]: json({ ...issued, ...change }) });
      const live = await loadPreviewAccess(client, props, management, options().signal);
      await expect(changePreviewAccess(client, props, live, { kind: "open" }, options())).rejects.toThrow();
    }
    const controller = new AbortController();
    const { client } = api({ ["GET " + path]: json(status), ["POST " + path + "/open"]: () => {
      controller.abort();
      return json(issued);
    } });
    const live = await loadPreviewAccess(client, props, management, options().signal);
    await expect(changePreviewAccess(client, props, live, { kind: "open" }, { ...options(), signal: controller.signal })).rejects.toThrow();
  });

  it("binds fresh authentication to project, group and the exact share or revoke body", async () => {
    const { client, calls } = api(routes());
    const live = await loadPreviewAccess(client, props, management, options().signal);
    await changePreviewAccess(client, props, live, { kind: "share", ttlSeconds: 3600, factor: "123456" }, options());
    await changePreviewAccess(client, props, live, { kind: "revoke", id: REV_NEW, factor: "654321" }, options());
    for (const [offset, operation, body] of [
      [1, "sharePreview", { ...binding, ttlSeconds: 3600 }],
      [4, "revokePreview", { generation: 3, headSha, linkRef: REV_NEW, number: 71 }],
    ] as const) {
      expect(calls[offset]?.body).toEqual({ operation, orgRef: ORG_ID, projectRef: PROJECT_ID, targetRef: GROUP_ID, requestDigest: await actionDigest(body) });
      expect(calls[offset + 2]?.body).toEqual(body);
      expect(calls[offset + 2]?.headers["codename-step-up"]).toBe(proof);
    }
  });

  it("lets a project reader open an eligible preview without listing or managing shares", async () => {
    const { calls } = await renderPage(<PreviewAccessActions {...props} reader />, {
      routes: { ["GET " + path]: json({ ...status, canShare: false, targets: [{ ...target, links: [] }] }) },
    });
    expect(calls).toHaveLength(0);
    await click(button("PR #71 미리보기 접속"));
    expect(button("미리보기 열기").disabled).toBe(false);
    expect(document.body.textContent).not.toContain("공유 링크");
    expect(calls.map((call) => call.method)).toEqual(["GET"]);
    await click(button("닫기"));
  });

  it("rejects an administrator response or share request from the reader view", async () => {
    const { client, calls } = api(routes());
    const reader = { ...props, reader: true } as const;
    await expect(loadPreviewAccess(client, reader, management, options().signal)).rejects.toThrow();
    const live = await loadPreviewAccess(client, props, management, options().signal);
    await expect(changePreviewAccess(client, reader, live, { kind: "share", ttlSeconds: 3600, factor: "123456" }, options())).rejects.toThrow();
    expect(calls.every((call) => call.method === "GET")).toBe(true);
  });

  it("reads only after expansion and never shares from an untrusted management origin", async () => {
    const { calls } = await renderPage(<PreviewAccessActions {...props} />, {
      routes: routes(), context: { access: access({ managementOrigin: "https://other.example" }) },
    });
    expect(calls).toHaveLength(0);
    await click(button("접속 및 공유"));
    expect(document.body.textContent).toContain("HTTPS 관리 주소");
    expect(calls).toHaveLength(0);
    assertAccessible(document.querySelector("[role=dialog]")!);
    await click(button("닫기"));
  });

  it("shows a single copy action, keeps credentials out of page text, and clears them on close", async () => {
    const { calls } = await renderPage(<PreviewAccessActions {...props} />, { routes: routes() });
    expect(calls).toHaveLength(0);
    await click(button("접속 및 공유"));
    await settle();
    await click(button("공유 링크 만들기"));
    expect(button("링크 발급").disabled).toBe(true);
    await click(document.querySelector("input[type=checkbox]")!);
    await typeInto(document.querySelector<HTMLInputElement>("input[name=totp]")!, "123456");
    const form = document.querySelector("form")!;
    await act(async () => {
      form.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true, cancelable: true }));
    });
    expect(calls.filter((request) => request.method === "POST")).toHaveLength(0);
    await submit(form);
    await settle();
    expect(calls.filter((request) => request.path.endsWith("/share"))).toHaveLength(1);
    expect(document.body.textContent).toContain("공유 링크 복사");
    expect(document.body.textContent).not.toContain(token);
    expect(document.body.textContent).not.toContain("123456");
    await click(button("닫기"));
    await settle();
    expect(document.body.textContent).not.toContain("공유 링크 복사");
  });

  it("does not repeat a failed load automatically or expose a private error", async () => {
    const { calls } = await renderPage(<PreviewAccessActions {...props} />, {
      routes: { ["GET " + path]: problem(404, "E-RES-001", token) },
    });
    await click(button("접속 및 공유"));
    await settle();
    expect(document.body.textContent).not.toContain(token);
    expect(calls).toHaveLength(1);
    await click(button("다시 확인"));
    await settle();
    expect(calls).toHaveLength(2);
    assertAccessible(document.querySelector("[role=dialog]")!);
    await click(button("닫기"));
  });
});
