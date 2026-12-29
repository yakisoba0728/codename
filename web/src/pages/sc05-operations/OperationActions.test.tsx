import { describe, expect, it } from "vitest";
import { json } from "../../../test/fake-fetch";
import { access, APP_ID, changePlan, OP_ID, operation, TARGET_ID } from "../../../test/fixtures";
import { enter, openPlan } from "../../../test/plan";
import { renderPage, submit } from "../../../test/render";
import { OperationActions, ResolveHeld } from "./OperationActions";

const root = "POST /api/v1/operations/" + OP_ID;

describe("operation actions", () => {
  it("creates a cancel plan for the observed generation", async () => {
    const op = operation({ phase: "Build" });
    const page = await renderPage(<OperationActions op={op} />, {
      routes: { [root + "/cancel/plan"]: json(changePlan(), 201) },
    });
    await submit(await openPlan(page.container, "작업 취소"));
    expect(page.calls.at(-1)?.body).toEqual({ baseGeneration: op.metadata.generation });
  });

  it("omits cancellation for held, terminal, cancelling and locked operations", async () => {
    const page = await renderPage(<>{(["Held", "Failed", "Cancelling", "Succeeded", "Cancelled", "PartiallyApplied"] as const)
      .map((phase) => <OperationActions key={phase} op={operation({ phase })} />)}</>, { routes: {} });
    expect(page.text()).toBe("");
    const locked = await renderPage(<OperationActions op={operation({ phase: "Queued" })} />, {
      routes: {}, context: { access: access({ restoreLocked: true }) },
    });
    expect(locked.text()).toBe("");
  });

  it("rejects a blank reason and limits choices after policy changes", async () => {
    const op = operation({ phase: "Held", type: "planAppDeploy", status: { reason: "policy-changed" } });
    const page = await renderPage(<>{(["retry", "skip", "rollback"] as const).map((resolution) =>
      <ResolveHeld key={resolution} op={op} label={resolution} hint="reason" resolution={resolution} />)}</>, {
      routes: { [root + "/resolve-held/plan"]: json(changePlan(), 201) },
    });
    expect(page.text()).toBe("skip");
    const form = await openPlan(page.container);
    await enter(form, "reason", "   ");
    await submit(form);
    expect(page.calls).toHaveLength(0);
    await enter(form, "reason", "  policy superseded  ");
    await submit(form);
    expect(page.calls[0]?.body).toEqual({ baseGeneration: op.metadata.generation, reason: "policy superseded", resolution: "skip" });
  });

  it("binds operator adoption to one observed resource and target", async () => {
    const op = operation({ phase: "Held", status: { reason: "result-unknown" } });
    const page = await renderPage(<OperationActions op={op} />, {
      routes: { [root + "/adopt-transition/plan"]: json(changePlan(), 201) },
    });
    const form = await openPlan(page.container);
    await enter(form, "resource", APP_ID);
    await enter(form, "target", TARGET_ID);
    await enter(form, "reason", "reviewed traffic");
    await submit(form);
    expect(page.calls[0]?.body).toEqual({
      baseGeneration: op.metadata.generation, reason: "reviewed traffic", resourceRef: APP_ID, targetRef: TARGET_ID,
    });
  });
});
