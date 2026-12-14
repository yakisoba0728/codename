// NDJSON reader for streamOperation and getAppLogs (application/x-ndjson).
// The contract: one StreamRecord JSON object per line, and only records that
// end with LF are consumed, so a cut connection never yields half a record.
import { ApiError } from "./errors";
import type { StreamRecord } from "./types";

const KINDS = new Set(["log", "progress", "gap", "heartbeat", "end"]);

// UntrustedBlock.text is at most 65536 characters; JSON escaping can grow it
// several times. A longer line is a broken or hostile stream, not a record.
export const MAX_LINE_LENGTH = 1 << 20;

/**
 * Yields each LF-terminated line of a byte stream as parsed JSON. The tail
 * after the last LF is dropped. Breaking out of the loop cancels the body.
 */
export async function* readNdjson(
  body: ReadableStream<Uint8Array>,
  maxLineLength: number = MAX_LINE_LENGTH,
): AsyncGenerator<unknown, void, undefined> {
  const reader = body.getReader();
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let buffer = "";
  let done = false;
  try {
    while (!done) {
      const chunk = await reader.read();
      done = chunk.done;
      try {
        buffer += done ? decoder.decode() : decoder.decode(chunk.value, { stream: true });
      } catch (error) {
        throw new ApiError("protocol", 200, "stream is not valid UTF-8", undefined, { cause: error });
      }
      let newline = buffer.indexOf("\n");
      while (newline >= 0) {
        const line = buffer.slice(0, newline);
        buffer = buffer.slice(newline + 1);
        if (line.trim() !== "") yield parseLine(line);
        newline = buffer.indexOf("\n");
      }
      if (buffer.length > maxLineLength) {
        throw new ApiError("protocol", 200, "stream record exceeds the line limit");
      }
    }
  } finally {
    if (!done) await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}

function parseLine(line: string): unknown {
  try {
    return JSON.parse(line);
  } catch (error) {
    throw new ApiError("protocol", 200, "stream record is not JSON", undefined, { cause: error });
  }
}

/**
 * Yields StreamRecords and stops after the `end` record. Records of a kind
 * this build does not know are skipped. A stream that closes without `end`
 * raises a protocol error: the caller cannot tell completion from a cut.
 */
export async function* readStreamRecords(
  body: ReadableStream<Uint8Array>,
): AsyncGenerator<StreamRecord, void, undefined> {
  for await (const value of readNdjson(body)) {
    if (typeof value !== "object" || value === null) {
      throw new ApiError("protocol", 200, "stream record is not an object");
    }
    const kind = (value as { kind?: unknown }).kind;
    if (typeof kind !== "string" || !KINDS.has(kind)) continue;
    const record = value as StreamRecord;
    yield record;
    if (record.kind === "end") return;
  }
  throw new ApiError("protocol", 200, "stream closed before its end record");
}
