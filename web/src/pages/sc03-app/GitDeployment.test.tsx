import { describe, expect, it } from "vitest";
import type { Schemas } from "@/api/types";
import { application, GROUP_ID, OP_ID } from "../../../test/fixtures";
import { renderPage } from "../../../test/render";
import { GitDeployment } from "./GitDeployment";

const commit = "abc01234".repeat(5);
async function view(state?: Schemas["GitHubTriggerStatus"]) {
  const app = application({ gitTrigger: state }, {
    source: { git: { sourceRef: GROUP_ID, ref: "main", url: "https://github.com/example/demo" } },
  });
  const page = await renderPage(<GitDeployment app={app} />, { routes: {} });
  expect(page.calls).toHaveLength(0);
  return page.container;
}

describe("GitHub application deployment", () => {
  it("names an accepted head and links to the operation only once it exists", async () => {
    const page = await view({ headSha: commit, deferred: false, phase: "Build", operationRef: OP_ID });
    expect(page.textContent).toContain(commit);
    expect(page.querySelector("a")?.getAttribute("href")).toBe("#/operations/" + OP_ID);
  });

  it("shows that a busy application's waiting commit may be replaced", async () => {
    const page = await view({ headSha: commit, deferred: true });
    expect(page.textContent).toContain("선행 작업 대기");
    expect(page.textContent).toContain("바뀔 수 있습니다");
    expect(page.querySelector("a")).toBeNull();
  });

  it("distinguishes no record from a pending deployment", async () => {
    const page = await view();
    expect(page.textContent).toContain("기록이 없습니다");
    expect(page.querySelector("a")).toBeNull();
  });

  it("does not expose incomplete or contradictory links", async () => {
    const page = await view({ headSha: commit, deferred: true, phase: "Succeeded", operationRef: OP_ID });
    expect(page.textContent).not.toContain(commit);
    expect(page.querySelector("a")).toBeNull();
  });
});
