import { describe, expect, it } from "vitest";
import { json, problem } from "../../../test/fake-fetch";
import { click, renderPage } from "../../../test/render";
import { BackupsPage } from "./BackupsPage";

const U = (n: number) => `00000000-0000-4000-8000-0000000000${n.toString(16).padStart(2, "0")}`;
const T = "2026-12-14T00:00:00Z";
const meta = (n: number, name: string) => ({ uid: U(n), name, generation: 1, resourceVersion: "1", createdAt: T, updatedAt: T });
const hoursAgo = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString();

const POLICIES = {
  items: [
    {
      apiVersion: "codename.example/v1alpha1",
      kind: "BackupPolicy",
      metadata: meta(10, "cp-daily"),
      spec: { targetRef: U(90), schedule: "daily", destinationRef: U(1), retentionDays: 30, recoveryCheckpoint: { destinationRef: U(2), credentialRef: U(3) } },
      status: { phase: "Ready", observedGeneration: 1, conditions: [] },
    },
    {
      apiVersion: "codename.example/v1alpha1",
      kind: "BackupPolicy",
      metadata: meta(11, "shop-db"),
      spec: { targetRef: U(91), schedule: "daily", destinationRef: U(4), retentionDays: 14 },
      status: { phase: "Degraded", observedGeneration: 1, conditions: [] },
    },
  ],
};
const BACKUPS = {
  items: [
    {
      apiVersion: "codename.example/v1alpha1",
      kind: "Backup",
      metadata: meta(20, "cp-verified"),
      spec: { policyRef: U(10), targetRef: U(90) },
      status: { phase: "Verified", observedGeneration: 1, conditions: [], completedAt: hoursAgo(6), verifiedAt: hoursAgo(5), artifactDigest: `sha256:${"ab".repeat(32)}` },
    },
    {
      apiVersion: "codename.example/v1alpha1",
      kind: "Backup",
      metadata: meta(21, "shop-failed"),
      spec: { policyRef: U(11), targetRef: U(91) },
      status: {
        phase: "Failed",
        observedGeneration: 1,
        conditions: [{ type: "Uploaded", status: "False", reason: "Unreachable", message: "<b>upload refused</b>", lastTransitionTime: T }],
        completedAt: hoursAgo(3),
      },
    },
  ],
};
const DESTINATIONS = {
  items: [
    { uid: U(1), name: "cp-backups", bucket: "cp-bkt", prefix: "seoul/", checkedAt: hoursAgo(2) },
    { uid: U(2), name: "cp-checkpoints", bucket: "cp-chk", checkedAt: hoursAgo(1) },
    { uid: U(4), name: "app-dumps", bucket: "app-bkt" },
  ],
};

const ROUTES = {
  "GET /api/v1/backup-policies": json(POLICIES),
  "GET /api/v1/backups": json(BACKUPS),
  "GET /api/v1/backup-destinations": json(DESTINATIONS),
};
const render = (routes: Parameters<typeof renderPage>[1]["routes"], query: Record<string, string> = {}) =>
  renderPage(<BackupsPage params={{}} query={query} />, { routes });

describe("SC-13 backups and restore", () => {
  it("shows CP and app data apart, with last verification, destinations and the restore guidance", async () => {
    const page = await render(ROUTES);
    const text = page.text();
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
    const h2 = [...page.container.querySelectorAll("h2")].map((h) => h.textContent);
    expect(h2).toEqual(["컨트롤 플레인 백업", "앱 데이터 백업", "백업 위치", "복원"]);

    // CP: last verified backup is named and linked to its detail
    const cpLink = [...page.container.querySelectorAll("a")].find((a) => a.textContent === "cp-verified");
    expect(cpLink?.getAttribute("href")).toBe(`#/backups?backup=${U(20)}`);
    // App: nothing verified
    expect(text).toContain("검증된 백업이 없습니다");

    // destinations: verified, and never verified
    expect(text).toContain("cp-bkt");
    expect(text).toContain("seoul/");
    expect(text).toContain("검증 안 됨");
    expect(text).toContain("확인 기록 없음");
    expect(text).toContain("체크포인트 cp-daily");

    // a failed backup shows its message as text, never as markup
    expect(text).toContain("<b>upload refused</b>");
    expect(page.container.querySelector("b")).toBeNull();
    expect(text).toContain(`codename backup show ${U(21)}`);

    // restore: guidance and commands, no button
    expect(text).toContain("codename-server restore --from <archive-digest>");
    expect(text).toContain("codename-server restore continue --previous-cp-stopped");
    expect(text).toContain("codename-server restore unlock");
    expect(text).toContain("새 위치");
    const restore = [...page.container.querySelectorAll("section")].find((s) => s.querySelector("h2")?.textContent === "복원");
    expect([...(restore?.querySelectorAll("button") ?? [])].every((b) => b.textContent === "" || b.querySelector("svg") !== null)).toBe(true);
  });

  it("opens one backup with its digest, conditions and its digest in the restore command", async () => {
    const detail = BACKUPS.items[1];
    const page = await render(
      { ...ROUTES, [`GET /api/v1/backups/${U(20)}`]: json(BACKUPS.items[0]), [`GET /api/v1/backups/${U(21)}`]: json(detail) },
      { backup: U(20) },
    );
    const text = page.text();
    expect(text).toContain("백업 cp-verified");
    expect(text).toContain("컨트롤 플레인");
    expect(text).toContain(`--from sha256:${"ab".repeat(32)} `);
    expect(page.container.querySelectorAll("h1")).toHaveLength(1);
  });

  it("shows the failure message of an unreadable backup id", async () => {
    const page = await render({ ...ROUTES, [`GET /api/v1/backups/${U(30)}`]: problem(404, "E-RES-001") }, { backup: U(30) });
    expect(page.text()).toContain("E-RES-001");
    // the lists still render around it
    expect(page.container.querySelectorAll("h2").length).toBeGreaterThan(2);
  });

  it("explains an installation with nothing configured", async () => {
    const page = await render({
      "GET /api/v1/backup-policies": json({ items: [] }),
      "GET /api/v1/backups": json({ items: [] }),
      "GET /api/v1/backup-destinations": json({ items: [] }),
    });
    expect(page.text()).toContain("백업 정책도 백업 위치도 없습니다");
    expect(page.text()).toContain("codename backup-destination list");
    expect(page.container.querySelector("table")).toBeNull();
  });

  it("warns about a CP without a recovery checkpoint destination", async () => {
    const page = await render({
      ...ROUTES,
      "GET /api/v1/backup-policies": json({ items: [] }),
      "GET /api/v1/backups": json({ items: [] }),
    });
    expect(page.text()).toContain("복구 체크포인트 위치가 없습니다");
    expect(page.text()).toContain("이 구분의 백업 정책이 없습니다");
  });

  it("shows the error card with its code and retries", async () => {
    let calls = 0;
    const page = await render({
      ...ROUTES,
      "GET /api/v1/backups": () => (++calls === 1 ? problem(503, "E-PLATFORM-002", undefined, { retryable: true }) : json(BACKUPS)),
    });
    expect(page.text()).toContain("E-PLATFORM-002");
    const retry = [...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("다시 시도"));
    expect(retry).toBeDefined();
    await click(retry as HTMLElement);
    expect(page.text()).toContain("cp-verified");
  });

  it("says so when a list was cut off at the page cap", async () => {
    const page = await render({
      ...ROUTES,
      "GET /api/v1/backups": (request) => json({ items: [], nextPageToken: `t${request.url.length}` }),
    });
    expect(page.text()).toContain("항목이 많아 앞쪽");
  });
});
