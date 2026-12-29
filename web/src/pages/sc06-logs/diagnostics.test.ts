import { describe, expect, it } from "vitest";
import { gapRecord, logRecord } from "../../../test/fixtures";
import { exploreLogs, signals } from "./diagnostics";
import { compareLogTimes, localSearch, pageItems, type LogItem, type LogRecord } from "./logs";

const at = "2026-12-29T07:15:20.000001Z";
const log = (cursor: string, text: string, overrides: Partial<LogRecord> = {}): LogItem => ({
  kind: "log", record: { ...logRecord(cursor, at, text, { service: "api" }), ...overrides },
});
const gap = (cursor: string): LogItem => ({ kind: "gap", record: gapRecord(cursor, at) });
const keys = (items: Iterable<LogItem>) => Array.from(items, (item) => item.record.cursor);

describe("SC-06 local diagnostics", () => {
  it("recognizes bounded level hints without treating stderr, prose or a second line as a failure", () => {
    const level = (s: string) => signals(logRecord("line", at, s)).level;
    for (const text of [
      "[stderr] 2026-12-29T00:03:45.789Z ERROR timeout", "[FATAL] oom", "panic: bad index",
      '{"time":"07:00", "level":"error","body":"masked"}', "severity=CRIT failed", "오류 대기 시간 초과",
    ]) expect(level(text), text).toBe("errors");
    for (const text of ["[stdout] WARN retry", "warning: retry", "lvl=Warn retry", '[stderr] {"log.level":"WARNING"}', "[경고] 대기 중"]) {
      expect(level(text), text).toBe("warnings");
    }
    for (const text of [
      "[stderr] restarting", "INFO no error found", "error-free", "warningCount=2", "trace\nERROR on another line",
      '{"message":"ERROR in text"}', "x".repeat(600) + " level=fatal",
    ]) expect(level(text), text).toBeUndefined();
  });

  it("combines text, case, output and diagnostic filters while preserving every gap and only counting loaded lines", () => {
    const items = [
      log("a", "[stderr] ERROR User.* [REDACTED]"),
      log("b", "[stdout] ERROR User.*"),
      log("c", "[stderr] WARN user.*"),
      log("d", "[stderr] WARN User.*", { stream: "build" }),
      log("e", "missing stream", { stream: undefined, operationRef: "op-42" }),
      log("f", "[stderr] permission denied", { entry: logRecord("f", at, "[stderr] User.*", { truncated: true }).entry }),
      gap("g1"), gap("g2"),
    ];
    const explore = (search: string, exact = false) => exploreLogs(items, {
      source: "stderr", search: localSearch(search, exact), diagnostic: "errors", context: false,
    });
    const result = explore("User.*");
    expect(keys(result.visible)).toEqual(["a", "g1", "g2"]);
    expect(result.counts).toEqual({ errors: 1, warnings: 1, truncated: 1, redacted: 1, gaps: 2 });
    expect(result.positions).toEqual([0]);
    expect(explore("User.*", true).counts.warnings).toBe(0);
    expect(keys(explore("user.*", true).visible)).toEqual(["g1", "g2"]);
    const unmarked = exploreLogs(items, { source: "unknown", search: localSearch("OP-42"), diagnostic: "all", context: false });
    expect(keys(unmarked.visible)).toEqual(["e", "g1", "g2"]);
    const gaps = exploreLogs(items, { source: "stdout", search: localSearch("absent"), diagnostic: "gaps", context: true });
    expect(keys(gaps.visible)).toEqual(["g1", "g2"]);
    expect(gaps.positions).toEqual([0, 1]);
    expect(gaps.neighbors.size).toBe(0);
  });

  it("keeps only adjacent context, never bridging service, operation, channel or observation boundaries", () => {
    const items = [
      log("too-far", "[stdout] begin"),
      log("prev2", "[stdout] opening"),
      log("prev1", "[stdout] opened"),
      log("a", "[stdout] ERROR slow"),
      log("next1", "[stdout] backing off"),
      log("op", "[stdout] unrelated", { operationRef: "different" }),
      log("b", "[stdout] ERROR timeout"),
      gap("g"),
      log("after", "[stdout] unrelated"),
      log("foreign", "[stdout] other", { service: "worker" }),
      log("c", "[stdout] ERROR failed"),
      log("channel", "[stderr] close"),
      log("d", "[stdout] ERROR abort"),
      log("build", "[stdout] other", { stream: "build" }),
    ];
    const view = exploreLogs(items, { source: "stdout", diagnostic: "errors", context: true });
    expect(keys(view.visible)).toEqual(["prev2", "prev1", "a", "next1", "b", "g", "c", "d"]);
    expect(keys(view.neighbors).sort()).toEqual(["next1", "prev1", "prev2"]);
    expect(view.positions).toEqual([2, 4, 6, 7]);
    expect(view.counts.errors).toBe(4);
    expect(view.visible.length).toBeLessThanOrEqual(items.length);
  });

  it("orders microsecond-separated rows before applying the same-instant gap rule, irrespective of time zone", () => {
    const first = "2026-12-29T16:15:20.000000999+09:00";
    expect(compareLogTimes(first, at)).toBeLessThan(0);
    expect(compareLogTimes("2026-12-29T16:15:20.000001000+09:00", at)).toBe(0);
    const items = pageItems({
      items: [logRecord("after", at, "after"), logRecord("before", first, "before")],
      gaps: [gapRecord("gap", at)], truncated: false,
    });
    expect(keys(items)).toEqual(["before", "gap", "after"]);
  });
});
