import { describe, expect, it } from "vitest";
import { access } from "../../test/fixtures";
import { renderPage } from "../../test/render";
import { InstanceAlerts } from "./InstanceAlerts";

describe("Emergency administrator notice", () => {
  it("shows a recent event alongside existing operational alerts", async () => {
    const status = access({ latestEmergencyAt: new Date(Date.now() - 60_000).toISOString(), isolationProfile: "evaluation" });
    const page = await renderPage(<InstanceAlerts access={status} />, { routes: {} });
    expect(page.text()).toContain("비상 관리자 계정으로 로그인했습니다");
    expect(page.container.querySelectorAll("[role=note]").length).toBeGreaterThanOrEqual(2);
  });

  it("does not announce absent, stale or invalid timestamps", async () => {
    for (const value of [undefined, "invalid", new Date(Date.now() - 24 * 60 * 60_000).toISOString()]) {
      const status = access(value ? { latestEmergencyAt: value } : {});
      const page = await renderPage(<InstanceAlerts access={status} />, { routes: {} });
      expect(page.text()).not.toContain("비상 관리자");
    }
  });
});
