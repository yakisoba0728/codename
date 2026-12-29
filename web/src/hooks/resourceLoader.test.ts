import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/errors";
import { createResourceLoader } from "./resourceLoader";

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

describe("live resource reads", () => {
  it("finishes the current read and coalesces a burst into one trailing read", async () => {
    const first = deferred<number>();
    const load = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValue(2);
    const publish = vi.fn();
    const loader = createResourceLoader(load, publish);
    const run = loader.refresh();
    for (let i = 0; i < 100; i++) void loader.refresh();
    expect(load).toHaveBeenCalledTimes(1);
    first.resolve(1);
    await run;
    expect(load).toHaveBeenCalledTimes(2);
    expect(publish.mock.calls).toEqual([[{ status: "ready", data: 1 }], [{ status: "ready", data: 2 }]]);
  });

  it("drops both late replies and queued reads on navigation", async () => {
    const first = deferred<number>();
    const load = vi.fn((_signal: AbortSignal) => first.promise);
    const publish = vi.fn();
    const loader = createResourceLoader(load, publish);
    const run = loader.refresh();
    void loader.refresh();
    loader.dispose();
    expect(load.mock.calls[0]?.[0].aborted).toBe(true);
    first.resolve(1);
    await run;
    await loader.refresh();
    expect(publish).not.toHaveBeenCalled();
    expect(load).toHaveBeenCalledTimes(1);
  });

  it.each([401, 403, 404, 410])("retains data during an outage and drops it on %i", async (status) => {
    const error = new ApiError("http", status, "unavailable");
    const publish = vi.fn();
    const load = vi.fn()
      .mockResolvedValueOnce("old")
      .mockRejectedValueOnce(new ApiError("http", 503, "busy"))
      .mockRejectedValueOnce(error)
      .mockResolvedValueOnce("new");
    const loader = createResourceLoader(load, publish);
    await loader.refresh();
    await loader.refresh();
    expect(publish).toHaveBeenCalledTimes(1);
    await loader.refresh();
    expect(publish).toHaveBeenLastCalledWith({ status: "error", error });
    await loader.refresh();
    expect(publish).toHaveBeenLastCalledWith({ status: "ready", data: "new" });
  });

  it("reports a synchronous failure of the first read", async () => {
    const publish = vi.fn();
    const loader = createResourceLoader(() => { throw new Error("invalid route"); }, publish);
    await loader.refresh();
    expect(publish).toHaveBeenCalledWith({ status: "error", error: expect.any(Error) });
  });
});
