import { describe, expect, it } from "vitest";
import { json, pageNumber, problem } from "../../../test/fake-fetch";
import { access, backup, backupDestination, backupPolicy } from "../../../test/fixtures";
import { click, renderPage } from "../../../test/render";
import { BackupsPage } from "./BackupsPage";

const U = (n: number) => `00000000-0000-4000-8000-0000000000${n.toString(16).padStart(2, "0")}`;
const T = "2026-12-14T00:00:00Z";
const hoursAgo = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString();

const POLICIES = {
  items: [
    backupPolicy(U(10), "cp-daily", { targetRef: U(90), destinationRef: U(1), retentionDays: 30, checkpoint: { destinationRef: U(2), credentialRef: U(3) } }),
    backupPolicy(U(11), "shop-db", { targetRef: U(91), destinationRef: U(4), retentionDays: 14 }, "Degraded"),
  ],
};
const BACKUPS = {
  items: [
    backup(U(20), "cp-verified", U(10), { phase: "Verified", completedAt: hoursAgo(6), verifiedAt: hoursAgo(5), artifactDigest: `sha256:${"ab".repeat(32)}` }, T, U(90)),
    backup(
      U(21),
      "shop-failed",
      U(11),
      {
        phase: "Failed",
        conditions: [{ type: "Uploaded", status: "False", reason: "Unreachable", message: "<b>upload refused</b>", lastTransitionTime: T }],
        completedAt: hoursAgo(3),
      },
      T,
      U(91),
    ),
  ],
};
const DESTINATIONS = {
  items: [
    backupDestination(U(1), "cp-backups", { bucket: "cp-bkt", prefix: "seoul/", checkedAt: hoursAgo(2) }),
    backupDestination(U(2), "cp-checkpoints", { bucket: "cp-chk", checkedAt: hoursAgo(1) }),
    backupDestination(U(4), "app-dumps", { bucket: "app-bkt" }),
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
  it("guides an active recovery to its existing stage without suggesting a second restore or early unlock", async () => {
    const page = await renderPage(<BackupsPage params={{}} query={{}} />, {
      routes: ROUTES,
      context: { access: access({
        restoreLocked: true, recovery: { cause: "restore", stage: "awaiting-providers", emergency: false },
      }) },
    });
    expect(page.text()).toContain("awaiting-providers");
    expect(page.text()).toContain("codename-server restore status");
    expect(page.text()).not.toContain("codename-server restore --from");
    expect(page.text()).not.toContain("codename-server restore unlock");
  });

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

  const withBackups = (items: unknown[]) => ({ ...ROUTES, "GET /api/v1/backups": json({ items }) });
  const appBackup = backup(U(22), "shop-ok", U(11), { phase: "Verified", verifiedAt: hoursAgo(1), artifactDigest: `sha256:${"cd".repeat(32)}` }, T, U(91));

  it("keeps the digest placeholder and says why when the selected backup is app data", async () => {
    const page = await render(
      { ...withBackups([...BACKUPS.items, appBackup]), [`GET /api/v1/backups/${U(22)}`]: json(appBackup) },
      { backup: U(22) },
    );
    const text = page.text();
    expect(text).toContain("codename-server restore --from <archive-digest>");
    expect(text).not.toContain(`--from sha256:${"cd".repeat(32)}`);
    expect(text).toContain("앱 데이터 백업이라 컨트롤 플레인 복원에 쓸 수 없습니다");
    expect(text).toContain(`codename backup verify ${U(22)} `);
  });

  it("does not offer an unverified CP backup as a restore source and shows its verify command", async () => {
    const failed = backup(U(23), "cp-verify-failed", U(10), { phase: "VerifyFailed", verifiedAt: hoursAgo(9), artifactDigest: `sha256:${"ef".repeat(32)}` }, T, U(90));
    const page = await render(
      { ...withBackups([...BACKUPS.items, failed]), [`GET /api/v1/backups/${U(23)}`]: json(failed) },
      { backup: U(23) },
    );
    const text = page.text();
    expect(text).toContain("codename-server restore --from <archive-digest>");
    expect(text).not.toContain(`--from sha256:${"ef".repeat(32)}`);
    expect(text).toContain("현재 검증된 컨트롤 플레인 백업이 아니라");
    expect(text).toContain(`codename backup verify ${U(23)} `);
    expect(text).toContain("이전 검증 성공");
    expect(text).toContain('{"baseGeneration":1}');
  });

  it("uses the detail for restore after a re-verification has invalidated the list snapshot", async () => {
    const old = BACKUPS.items[0]!;
    const failed = { ...old, status: { ...old.status, phase: "VerifyFailed" } };
    const page = await render({ ...ROUTES, [`GET /api/v1/backups/${U(20)}`]: json(failed) }, { backup: U(20) });
    expect(page.text()).not.toContain(`--from ${old.status.artifactDigest}`);
    expect(page.text()).toContain("이전 검증 성공");
    expect(page.text()).toContain(`codename backup verify ${U(20)} `);
    expect(page.container.querySelectorAll(`tbody a[href="#/backups?backup=${U(20)}"]`)).toHaveLength(2);
  });

  it("does not bind restore commands to a mismatched detail, even when the list says verified", async () => {
    const page = await render({ ...ROUTES, [`GET /api/v1/backups/${U(20)}`]: json(appBackup) }, { backup: U(20) });
    expect(page.text()).toContain("응답이 API 계약과 다릅니다");
    expect(page.text()).not.toContain("--from sha256:");
    expect(page.text()).not.toContain(`codename backup verify ${U(22)}`);
  });

  it("lets an operator inspect a backup outside the list and keeps valid data if a destination read fails", async () => {
    const page = await render({
      ...withBackups([]),
      "GET /api/v1/backup-destinations": problem(503, "E-PLATFORM-002"),
      [`GET /api/v1/backups/${U(20)}`]: json(BACKUPS.items[0]),
    }, { backup: U(20) });
    expect(page.text()).toContain("E-PLATFORM-002");
    expect(page.text()).toContain("백업 cp-verified");
    expect(page.text()).toContain(`--from sha256:${"ab".repeat(32)} `);
    expect(page.text()).not.toContain("등록된 백업 위치가 없습니다");
    expect(page.calls.every((request) => request.method === "GET")).toBe(true);
  });

  it("keeps unresolved targets visible without implying app or CP verification", async () => {
    const missing = backup(U(32), "unknown-policy", U(77), {
      phase: "Verified", verifiedAt: T, artifactDigest: `sha256:${"ac".repeat(32)}`,
    });
    const page = await render({
      ...withBackups([missing]), [`GET /api/v1/backups/${U(32)}`]: json(missing),
    }, { backup: U(32) });
    expect(page.text()).toContain("구분 미확인 백업");
    expect(page.text()).toContain("unknown-policy");
    expect(page.text()).not.toContain("--from sha256:");
    expect(page.text()).not.toContain(`codename backup verify ${U(32)}`);
  });

  it("exposes held schedules and historical failures outside the first 20 rows without recommending a duplicate run", async () => {
    const cp = POLICIES.items[0]!;
    const policy = { ...cp, status: { ...cp.status, conditions: [
      { type: "BackupSucceeded", status: "True", reason: "Succeeded", lastTransitionTime: hoursAgo(30) },
      { type: "ScheduledBackup", status: "False", reason: "Held", message: "result-unknown", lastTransitionTime: hoursAgo(1) },
    ] } };
    const running = Array.from({ length: 21 }, (_, i) =>
      backup(U(60 + i), `running-${i}`, U(10), { phase: "Running" }, hoursAgo(i), U(90)));
    const failed = backup(U(58), "old-failure", U(10), { phase: "Failed" }, hoursAgo(40), U(90));
    const page = await render({
      ...withBackups([...running, failed]),
      "GET /api/v1/backup-policies": json({ items: [policy] }),
      [`GET /api/v1/backups/${U(60)}`]: json(running[0]),
    }, { backup: U(60) });
    expect(page.text()).toContain("result-unknown");
    expect(page.text()).toContain("마지막 성공");
    expect(page.text()).toContain("codename backup-policy list");
    expect(page.text()).not.toContain(`codename backup verify ${U(60)}`);
    expect(page.text()).not.toContain(`codename backup show ${U(58)}`);
    expect(page.text()).not.toContain("old-failure");
    await click([...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("실패만 보기"))!);
    expect(page.text()).toContain("old-failure");
    expect(page.text()).not.toContain("running-10");
    await click(page.container.querySelector('button[aria-pressed="true"]')!);
    await click([...page.container.querySelectorAll("button")].find((b) => b.textContent?.includes("더 보기"))!);
    expect(page.text()).toContain("running-20");
    expect(page.text()).toContain("old-failure");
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
      "GET /api/v1/backups": (request) => json({ items: [], nextPageToken: `t${pageNumber(request)}` }),
    });
    expect(page.text()).toContain("항목이 많아 앞쪽");
  });
});
