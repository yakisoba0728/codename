import { describe, expect, it } from "vitest";
import { gapRecord, logRecord } from "../../../test/fixtures";
import {
  appendBatch,
  checkLogRecord,
  createLogBuffer,
  customRange,
  filterLogs,
  foldedText,
  isLong,
  isRedacted,
  mergeOlder,
  oldestAt,
  pageItems,
  presetRange,
  type LogItem,
} from "./logs";

const log = (cursor: string, at: string): LogItem => ({ kind: "log", record: logRecord(cursor, at, `line ${cursor}`) });

describe("time range", () => {
  it("ends a preset at now and starts that long before", () => {
    const range = presetRange("1h", Date.parse("2026-12-15T10:00:00Z"));
    expect(range).toEqual({ from: "2026-12-15T09:00:00.000Z", until: "2026-12-15T10:00:00.000Z" });
  });

  it("turns datetime-local values into a UTC range or names the problem", () => {
    expect(customRange("2026-12-15T09:00", "2026-12-15T10:00")).toMatchObject({ from: expect.stringMatching(/Z$/) });
    expect(customRange("", "2026-12-15T10:00")).toBe("invalid");
    expect(customRange("2026-12-15T10:00", "2026-12-15T10:00")).toBe("order");
    expect(customRange("2026-12-14T09:00", "2026-12-15T10:00")).toBe("tooLong");
  });
});

describe("items", () => {
  it("places a spool gap before its line, keeps same-time continuations in order, and removes cursor repeats", () => {
    const at = "2026-12-15T00:00:00.123456Z";
    const entries = pageItems({
      items: [logRecord("a", at, "same"), logRecord("a", at, "same")],
      gaps: [gapRecord("g", at), gapRecord("g", at)],
      truncated: true,
    });
    const buffer = createLogBuffer(10, entries);
    buffer.merge([log("b", at), log("b", at), log("a", at)], "next");
    expect(buffer.snapshot().items.map((item) => item.record.cursor)).toEqual(["g", "a", "b"]);
  });

  it("bounds a burst before any flush, freezes published rows, and resets all counters on expiry", () => {
    const buffer = createLogBuffer(3, [log("zero", "t0")]);
    const frozen = buffer.snapshot();
    for (let i = 1; i <= 500; i++) {
      const row = log(String(i), "t");
      buffer.append(row);
      buffer.append(row);
    }
    expect(frozen.items.map((item) => item.record.cursor)).toEqual(["zero"]);
    const latest = buffer.snapshot();
    expect(latest.items.map((item) => item.record.cursor)).toEqual(["498", "499", "500"]);
    expect(latest).toMatchObject({ dropped: 498, received: 500 });
    buffer.clear();
    expect(buffer.snapshot()).toEqual({ items: [], dropped: 0, received: 0 });
  });

  it("merges an older request that finishes after a live batch without replacing new records", () => {
    const buffer = createLogBuffer(3, [log("b", "2026-12-15T00:00:02Z")]);
    buffer.append(log("d", "2026-12-15T00:00:04Z"));
    buffer.merge([log("c", "2026-12-15T00:00:03Z"), log("a", "2026-12-15T00:00:01Z")], "next");
    expect(buffer.snapshot().items.map((item) => item.record.cursor)).toEqual(["b", "c", "d"]);
    expect(buffer.snapshot().dropped).toBe(1);
  });

  it("puts a page's gaps back among its lines by time", () => {
    const items = pageItems({
      items: [logRecord("a", "2026-12-15T00:00:00Z", "1"), logRecord("c", "2026-12-15T00:00:20Z", "3")],
      gaps: [gapRecord("b", "2026-12-15T00:00:10Z")],
      truncated: false,
    });
    expect(items.map((i) => i.record.cursor)).toEqual(["a", "b", "c"]);
    expect(items.map((i) => i.kind)).toEqual(["log", "gap", "log"]);
  });

  it("puts older lines in front and drops repeats", () => {
    const current = [log("c", "t3"), log("d", "t4")];
    const merged = mergeOlder(current, [log("a", "t1"), log("c", "t3")]);
    expect(merged.map((i) => i.record.cursor)).toEqual(["a", "c", "d"]);
  });

  it("appends to the end, ignores a repeated record and drops the oldest past the cap", () => {
    const first = appendBatch([], ["a", "b", "c", "c"].map((c) => log(c, c)), 3);
    const second = appendBatch(first.items, [log("d", "d"), log("b", "b")], 3);
    const items = second.items;
    const dropped = first.dropped + second.dropped;
    expect(items.map((i) => i.record.cursor)).toEqual(["b", "c", "d"]);
    expect(dropped).toBe(1);
    expect(oldestAt(items)).toBe("b");
  });
});

describe("line flags", () => {
  it("filters literal log text, metadata and flags without hiding observation gaps", () => {
    const at = "2026-12-15T00:00:00Z";
    const items = pageItems({
      items: [
        logRecord("a", at, "한글 [.*] text", { service: "API", truncated: true }),
        { ...logRecord("b", at, "token [REDACTED]"), stream: "build", operationRef: "OP-42" },
      ],
      gaps: [gapRecord("g", at)],
      truncated: false,
    });
    const keys = (rows: readonly LogItem[]) => rows.map((item) => item.record.cursor);
    expect(keys(filterLogs(items, "[.*] TEXT", "all"))).toEqual(["g", "a"]);
    expect(keys(filterLogs(items, "api", "truncated"))).toEqual(["g", "a"]);
    expect(keys(filterLogs(items, "op-42", "redacted"))).toEqual(["g", "b"]);
    expect(keys(filterLogs(items, "한글", "build"))).toEqual(["g"]);
    expect(keys(filterLogs(items, "", "gaps"))).toEqual(["g"]);
    expect(filterLogs(items, " ", "all")).toBe(items);
  });

  it("trims folded content without cutting an emoji in half", () => {
    expect(foldedText("a\nb\nc\nd\ne\nf\ng")).toBe("a\nb\nc\nd\ne\nf …");
    expect(foldedText("x".repeat(599) + "😀")).toBe("x".repeat(599) + " …");
    expect(foldedText("short")).toBe("short");
  });

  it("rejects damaged or misclassified rows before a cursor is advanced", () => {
    const at = "2026-12-15T00:00:00Z";
    const record = logRecord("c", at, "text");
    expect(() => checkLogRecord({ ...record, cursor: "" })).toThrow();
    expect(() => checkLogRecord({ ...record, entry: null } as unknown as typeof record)).toThrow();
    expect(() => checkLogRecord(gapRecord("g", at), "log")).toThrow();
    expect(() => checkLogRecord(record)).not.toThrow();
  });

  it("recognises the redaction marker", () => {
    expect(isRedacted("postgres://admin:[REDACTED]@db")).toBe(true);
    expect(isRedacted("token=*****")).toBe(true);
    expect(isRedacted("plain line")).toBe(false);
  });

  it("calls a line long by its height or length", () => {
    expect(isLong("one line")).toBe(false);
    expect(isLong(Array.from({ length: 8 }, (_, i) => `l${i}`).join("\n"))).toBe(true);
    expect(isLong("x".repeat(700))).toBe(true);
  });
});
