// NDJSON reader for streamOperation and getAppLogs (application/x-ndjson).
// The contract: one StreamRecord JSON object per line, and only records that
// end with LF are consumed, so a cut connection never yields half a record.
import { ApiError, isProblem } from "./errors";
import type { StreamRecord } from "./types";

const KINDS = new Set(["log", "progress", "gap", "heartbeat", "end"]);
const END_REASONS = new Set(["complete", "limit", "deadline", "revoked", "unavailable"]);
const GAP_REASONS = new Set(["retention", "spool-limit", "upstream-gap"]);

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
  let tail = "";
  let done = false;
  try {
    while (!done) {
      const chunk = await reader.read();
      done = chunk.done;
      let decoded: string;
      try {
        decoded = done ? decoder.decode() : decoder.decode(chunk.value, { stream: true });
      } catch (error) {
        throw new ApiError("protocol", 200, "stream is not valid UTF-8", undefined, { cause: error });
      }
      // Scan only newly decoded text. Check each record before parsing it,
      // even if the entire record and its LF arrived in the same chunk.
      let start = 0;
      while (start < decoded.length) {
        const lf = decoded.indexOf("\n", start);
        const end = lf < 0 ? decoded.length : lf;
        if (tail.length + (end - start) > maxLineLength) {
          throw new ApiError("protocol", 200, "stream record exceeds the line limit");
        }
        if (lf < 0) {
          tail += decoded.slice(start);
          break;
        }
        const line = tail + decoded.slice(start, lf);
        tail = "";
        start = lf + 1;
        if (line.trim() !== "") yield parseLine(line);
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

/** Validate before committing a cursor or handing untrusted data to a view. */
function usableRecord(record: Record<string, unknown>): boolean {
  if (typeof record.at !== "string" || !record.at) return false;
  if (record.kind === "heartbeat") return true;
  if (record.kind === "end") {
    return typeof record.reason === "string" && END_REASONS.has(record.reason) &&
      (record.cursor === undefined || typeof record.cursor === "string") &&
      (record.problem === undefined || isProblem(record.problem));
  }
  if (typeof record.cursor !== "string" || !record.cursor) return false;
  if (record.kind === "gap") return typeof record.reason === "string" && GAP_REASONS.has(record.reason);
  if (record.kind === "progress") {
    return typeof record.operationRef === "string" && typeof record.phase === "string" &&
      (record.step === undefined || typeof record.step === "number");
  }
  if (record.kind !== "log" || !record.entry || typeof record.entry !== "object") return false;
  const entry = record.entry as Record<string, unknown>;
  return entry.untrusted === true && typeof entry.text === "string" &&
    typeof entry.truncated === "boolean" && typeof entry.source === "string" &&
    (record.service === undefined || typeof record.service === "string") &&
    (record.stream === undefined || record.stream === "build" || record.stream === "runtime");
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
    if (typeof value !== "object" || value === null || Array.isArray(value)) {
      throw new ApiError("protocol", 200, "stream record is not an object");
    }
    const kind = (value as { kind?: unknown }).kind;
    if (typeof kind !== "string") throw new ApiError("protocol", 200, "stream record has no kind");
    if (!KINDS.has(kind)) continue;
    if (!usableRecord(value as Record<string, unknown>)) {
      throw new ApiError("protocol", 200, "stream record is incomplete or invalid");
    }
    const record = value as StreamRecord;
    yield record;
    if (record.kind === "end") return;
  }
  throw new ApiError("protocol", 200, "stream closed before its end record");
}
