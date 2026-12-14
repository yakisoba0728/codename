import { describe, expect, it } from "vitest";
import { gapRecord, logRecord } from "../../../test/operations-fixtures";
import {
  appendBatch,
  customRange,
  isLong,
  isRedacted,
  mergeOlder,
  newestCursor,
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
    expect(newestCursor(items)).toBe("d");
    expect(oldestAt(items)).toBe("b");
  });
});

describe("line flags", () => {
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
