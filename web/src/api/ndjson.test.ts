import { describe, expect, it } from "vitest";
import { ApiError } from "./errors";
import { readNdjson, readStreamRecords } from "./ndjson";

/** A byte stream that delivers the given pieces as separate chunks. */
function chunks(...pieces: string[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder();
  return new ReadableStream({
    start(controller) {
      for (const piece of pieces) controller.enqueue(encoder.encode(piece));
      controller.close();
    },
  });
}

async function collect<T>(iterable: AsyncIterable<T>): Promise<T[]> {
  const out: T[] = [];
  for await (const item of iterable) out.push(item);
  return out;
}

const end = '{"kind":"end","at":"2026-12-14T00:00:00Z","reason":"complete"}\n';

describe("NDJSON reader", () => {
  it("joins records split across chunks and skips blank lines", async () => {
    const values = await collect(readNdjson(chunks('{"a":', "1}\n\n", '{"b":2}\n')));
    expect(values).toEqual([{ a: 1 }, { b: 2 }]);
  });

  it("decodes UTF-8 split inside a character", async () => {
    const bytes = new TextEncoder().encode('{"t":"한"}\n');
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(bytes.slice(0, 7));
        controller.enqueue(bytes.slice(7));
        controller.close();
      },
    });
    expect(await collect(readNdjson(stream))).toEqual([{ t: "한" }]);
  });

  it("drops a final record that is not terminated by LF", async () => {
    expect(await collect(readNdjson(chunks('{"a":1}\n{"b":')))).toEqual([{ a: 1 }]);
  });

  it("rejects malformed JSON and over-long lines", async () => {
    await expect(collect(readNdjson(chunks("not json\n")))).rejects.toMatchObject({ kind: "protocol" });
    await expect(collect(readNdjson(chunks("x".repeat(20)), 10))).rejects.toBeInstanceOf(ApiError);
  });

  it.each([
    ["12345\n"],
    ["12", "345\n"],
    ["1\n12345\n2\n"],
    ["1\n123", "45\n"],
    ["     \n"],
  ])("checks terminated records independently of chunk boundaries (%s)", async (...pieces) => {
    await expect(collect(readNdjson(chunks(...pieces), 4))).rejects.toMatchObject({
      kind: "protocol",
      message: "stream record exceeds the line limit",
    });
  });

  it("applies the limit to each record, including a split record at the boundary", async () => {
    expect(await collect(readNdjson(chunks("12", "34\n1234\n", "1\n2\n3\n"), 4))).toEqual([1234, 1234, 1, 2, 3]);
  });

  it("yields stream records through the end record and ignores unknown kinds", async () => {
    const records = await collect(
      readStreamRecords(
        chunks(
          '{"kind":"heartbeat","at":"2026-12-14T00:00:00Z"}\n',
          '{"kind":"future-kind","at":"2026-12-14T00:00:00Z"}\n',
          end,
          '{"kind":"heartbeat","at":"2026-12-14T00:00:09Z"}\n',
        ),
      ),
    );
    expect(records.map((r) => r.kind)).toEqual(["heartbeat", "end"]);
  });

  it("fails when the stream closes without an end record", async () => {
    await expect(
      collect(readStreamRecords(chunks('{"kind":"heartbeat","at":"2026-12-14T00:00:00Z"}\n'))),
    ).rejects.toMatchObject({ kind: "protocol", message: "stream closed before its end record" });
  });

  it.each([
    { kind: "end", reason: "not-a-reason" },
    { kind: "end", reason: "complete", cursor: {} },
    { kind: "log", cursor: "c1" },
    { kind: "log", cursor: "c2", entry: { untrusted: true, source: "app", text: {}, truncated: false } },
    { kind: "progress", operationRef: "op", phase: "Build" },
    { kind: "gap", cursor: "c3", reason: {} },
  ])("rejects malformed $kind before the consumer can advance its cursor", async (record) => {
    const line = JSON.stringify({ at: "2026-12-14T00:00:00Z", ...record }) + "\n";
    await expect(readStreamRecords(chunks(line, end)).next()).rejects.toMatchObject({ kind: "protocol" });
  });

  it("keeps valid logs and gap notices", async () => {
    const at = "2026-12-14T00:00:00Z";
    const log = { kind: "log", at, cursor: "c1", entry: { source: "api", untrusted: true, text: "", truncated: false } };
    const gap = { kind: "gap", at, cursor: "c2", reason: "upstream-gap" };
    const records = await collect(readStreamRecords(chunks(JSON.stringify(log) + "\n", JSON.stringify(gap) + "\n", end)));
    expect(records.slice(0, 2)).toEqual([log, gap]);
  });

  it("cancels the body when the consumer stops early", async () => {
    let cancelled = false;
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('{"kind":"heartbeat","at":"2026-12-14T00:00:00Z"}\n'));
      },
      cancel() {
        cancelled = true;
      },
    });
    for await (const record of readStreamRecords(stream)) {
      expect(record.kind).toBe("heartbeat");
      break;
    }
    expect(cancelled).toBe(true);
  });
});
