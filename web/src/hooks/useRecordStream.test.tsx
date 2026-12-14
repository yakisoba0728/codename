import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it } from "vitest";
import { ApiError } from "../api/errors";
import type { StreamRecord } from "../api/types";
import { settle } from "../../test/render";
import { track, untrack } from "../../test/roots";
import { endRecord, logRecord } from "../../test/fixtures";
import { useRecordStream, type DataRecord, type RecordStream } from "./useRecordStream";

type Open = (cursor: string | undefined, signal: AbortSignal) => AsyncGenerator<StreamRecord, void, undefined>;

interface Harness {
  stream: () => RecordStream;
  received: DataRecord[];
  stale: number;
  unmount: () => Promise<void>;
}

async function mount(open: Open, extra: { onStale?: () => void; retryDelaysMs?: number[]; param?: string } = {}): Promise<Harness> {
  const received: DataRecord[] = [];
  const state = { stale: 0, stream: undefined as RecordStream | undefined };
  function Probe() {
    const [, setTick] = useState(0);
    void setTick;
    state.stream = useRecordStream(
      {
        open,
        onRecord: (r) => received.push(r),
        onStale: () => {
          state.stale++;
          extra.onStale?.();
        },
        retryDelaysMs: extra.retryDelaysMs ?? [0, 0],
        limitDelayMs: 0,
      },
      [extra.param ?? "a"],
    );
    return null;
  }
  const container = document.createElement("div");
  document.body.append(container);
  const root = track(createRoot(container));
  await act(async () => root.render(<Probe />));
  await settle();
  return {
    stream: () => state.stream as RecordStream,
    received,
    get stale() {
      return state.stale;
    },
    unmount: async () => {
      untrack(root);
      await act(async () => root.unmount());
    },
  };
}

const problem410 = () =>
  new ApiError("problem", 410, "gone", {
    type: "about:blank",
    title: "gone",
    status: 410,
    code: "E-STREAM-001",
    requestId: "r",
    retryable: false,
    instance: "/x",
    firstAvailableCursor: "L1",
  } as never);

describe("useRecordStream", () => {
  it("delivers records in order and stops after end complete", async () => {
    const h = await mount(async function* () {
      yield logRecord("c1", "t1", "a");
      yield logRecord("c2", "t2", "b");
      yield endRecord("complete");
    });
    expect(h.received.map((r) => r.cursor)).toEqual(["c1", "c2"]);
    expect(h.stream().status).toBe("ended");
    expect(h.stream().end?.reason).toBe("complete");
  });

  it("reopens from the last cursor after a deadline end", async () => {
    const cursors: Array<string | undefined> = [];
    const h = await mount(async function* (cursor) {
      cursors.push(cursor);
      if (cursors.length === 1) {
        yield logRecord("c1", "t1", "a");
        yield endRecord("deadline");
      } else {
        yield logRecord("c2", "t2", "b");
        yield endRecord("complete");
      }
    });
    expect(cursors).toEqual([undefined, "c1"]);
    expect(h.received.map((r) => r.cursor)).toEqual(["c1", "c2"]);
    expect(h.stream().status).toBe("ended");
    expect(h.stream().reconnects).toBe(1);
  });

  it("does not reconnect after revoked and reports the reason", async () => {
    let opened = 0;
    const h = await mount(async function* () {
      opened++;
      yield endRecord("revoked");
    });
    expect(opened).toBe(1);
    expect(h.stream().status).toBe("ended");
    expect(h.stream().end?.reason).toBe("revoked");
  });

  it("retries a cut connection from the last cursor, then gives up after the delays", async () => {
    const cursors: Array<string | undefined> = [];
    const h = await mount(async function* (cursor) {
      cursors.push(cursor);
      if (cursors.length === 1) yield logRecord("c1", "t1", "a");
      throw new ApiError("protocol", 200, "stream closed before its end record");
    });
    expect(cursors).toEqual([undefined, "c1", "c1"]);
    expect(h.stream().status).toBe("failed");
    expect(h.stream().error).toBeInstanceOf(ApiError);
  });

  it("does not retry a problem that will not go away", async () => {
    let opened = 0;
    const h = await mount(async function* () {
      opened++;
      throw new ApiError("problem", 404, "missing", { code: "E-RES-001", retryable: false } as never);
    });
    expect(opened).toBe(1);
    expect(h.stream().status).toBe("failed");
  });

  it("calls onStale on a 410 and reads again from the start", async () => {
    const cursors: Array<string | undefined> = [];
    const h = await mount(async function* (cursor) {
      cursors.push(cursor);
      if (cursors.length === 1) {
        yield logRecord("c1", "t1", "a");
        throw problem410();
      }
      yield logRecord("c9", "t9", "z");
      yield endRecord("complete");
    });
    expect(h.stale).toBe(1);
    expect(cursors).toEqual([undefined, undefined]);
    expect(h.received.map((r) => r.cursor)).toEqual(["c1", "c9"]);
  });

  it("gives up when the cursor is stale again and again", async () => {
    const h = await mount(async function* () {
      throw problem410();
    });
    expect(h.stream().status).toBe("failed");
    expect(h.stale).toBe(3);
  });

  it("aborts the connection when the component unmounts", async () => {
    let signal: AbortSignal | undefined;
    const h = await mount(async function* (_cursor, s) {
      signal = s;
      yield logRecord("c1", "t1", "a");
      await new Promise((resolve) => s.addEventListener("abort", resolve));
    });
    expect(signal?.aborted).toBe(false);
    await h.unmount();
    expect(signal?.aborted).toBe(true);
  });
});
