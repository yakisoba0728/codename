import { act } from "react";
import { describe, expect, it } from "vitest";
import { ApiError } from "@/api/errors";
import type { ChangePlan } from "@/api/types";
import { changePlan } from "../../test/fixtures";
import { renderPage } from "../../test/render";
import { unmountAll } from "../../test/roots";
import { usePlanAction, type WriteOptions } from "./usePlanAction";

async function renderAction() {
  let action: ReturnType<typeof usePlanAction>;
  function Form() {
    action = usePlanAction();
    return null;
  }
  await renderPage(<Form />, { routes: {} });
  return () => action;
}

describe("plan submission", () => {
  it("ignores duplicate submits and reuses the key on a lost reply for the same intent only", async () => {
    const action = await renderAction();
    const keys: string[] = [];
    const lost = async (options: WriteOptions): Promise<ChangePlan> => {
      keys.push(options.headers["Idempotency-Key"]!);
      throw new ApiError("network", 0, "lost");
    };
    await act(async () => {
      await Promise.all([action().submit("same", lost), action().submit("same", lost)]);
    });
    expect(keys).toHaveLength(1);
    expect(keys[0]).toMatch(/^[a-z0-9_-]{16,128}$/i);
    expect(action().error).toBeInstanceOf(ApiError);
    await act(() => action().submit("same", lost));
    expect(keys[1]).toBe(keys[0]);
    await act(() => action().submit("different", lost));
    expect(keys[2]).not.toBe(keys[0]);
    await act(() => action().reset());
    expect(action().error).toBeUndefined();
    await act(() => action().submit("different", lost));
    expect(keys[3]).not.toBe(keys[2]);
  });

  it("navigates only to a valid returned plan and never applies it", async () => {
    const action = await renderAction();
    const start = window.location.hash;
    await act(() => action().submit("invalid", async () => changePlan({}, "demo", "../other")));
    expect(action().error).toBeInstanceOf(ApiError);
    expect(window.location.hash).toBe(start);
    const plan = changePlan();
    await act(() => action().submit("create", async () => plan));
    expect(window.location.hash).toBe("#/change-plans/" + plan.metadata.uid);
    expect(action().pending).toBe(false);
    expect(action().error).toBeUndefined();
  });

  it("discards a late response after the operator leaves", async () => {
    const action = await renderAction();
    let signal: AbortSignal | undefined;
    let release!: (plan: ChangePlan) => void;
    const deferred = new Promise<ChangePlan>((resolve) => { release = resolve; });
    let work: Promise<void> | undefined;
    await act(async () => {
      work = action().submit("create", async (options) => {
        signal = options.signal;
        return deferred;
      });
    });
    expect(action().pending).toBe(true);
    window.location.hash = "#/operations";
    await unmountAll();
    expect(signal?.aborted).toBe(true);
    release(changePlan());
    await work;
    expect(window.location.hash).toBe("#/operations");
  });
});
