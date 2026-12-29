import { describe, expect, it } from "vitest";
import { collectPages, mapLimit } from "./paging";

const tick = () => new Promise<void>((resolve) => setTimeout(resolve, 1));

describe("collectPages", () => {
  it("rejects a cycle before issuing a duplicate request", async () => {
    const seen: (string | undefined)[] = [];
    await expect(collectPages(async (token) => {
      seen.push(token);
      return { items: [seen.length], nextPageToken: token === "a" ? "b" : "a" };
    })).rejects.toMatchObject({ kind: "protocol" });
    expect(seen).toEqual([undefined, "a", "b"]);
  });

  it("marks a capped list as incomplete and keeps the last page", async () => {
    const result = await collectPages(async (token) => ({
      items: [token ?? "first"], nextPageToken: token ? "c" : "b",
    }), 2);
    expect(result).toEqual({ items: ["first", "b"], complete: false });
  });
});

describe("mapLimit", () => {
  it.each([0, -1, NaN, 0.5])("rejects an unusable concurrency of %s", async (limit) => {
    await expect(mapLimit([1], limit, async (n) => n)).rejects.toThrow(RangeError);
  });
  it("keeps the input order whatever order the calls finish in", async () => {
    const out = await mapLimit([30, 1, 10, 2], 2, async (ms) => {
      await new Promise((resolve) => setTimeout(resolve, ms));
      return ms * 2;
    });
    expect(out).toEqual([60, 2, 20, 4]);
  });

  it("never has more than `limit` calls in flight", async () => {
    let inFlight = 0;
    let peak = 0;
    const out = await mapLimit(Array.from({ length: 25 }, (_, i) => i), 4, async (i) => {
      inFlight++;
      peak = Math.max(peak, inFlight);
      await tick();
      inFlight--;
      return i;
    });
    expect(peak).toBe(4);
    expect(out).toHaveLength(25);
  });

  it("rejects with the first failure and starts nothing after it", async () => {
    const started: number[] = [];
    await expect(
      mapLimit([0, 1, 2, 3, 4, 5], 2, async (i) => {
        started.push(i);
        await tick();
        if (i === 1) throw new Error("boom");
        return i;
      }),
    ).rejects.toThrow("boom");
    expect(started.length).toBeLessThan(6);
  });

  it("starts no new call once the signal is aborted", async () => {
    const controller = new AbortController();
    const started: number[] = [];
    await expect(
      mapLimit(
        [0, 1, 2, 3],
        1,
        async (i) => {
          started.push(i);
          controller.abort();
          await tick();
        },
        controller.signal,
      ),
    ).rejects.toThrow();
    expect(started).toEqual([0]);
  });

  it("returns an empty list for empty input", async () => {
    expect(await mapLimit([], 3, async (x: number) => x)).toEqual([]);
  });
});
