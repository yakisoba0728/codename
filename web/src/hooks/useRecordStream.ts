import { useCallback, useEffect, useRef, useState, type DependencyList } from "react";
import { ApiError, isAbortError } from "../api/errors";
import type { Problem, StreamEnd, StreamRecord } from "../api/types";

/** A record that carries data (everything but `heartbeat` and `end`). */
export type DataRecord = Exclude<StreamRecord, { kind: "heartbeat" } | { kind: "end" }>;

export type StreamStatus =
  /** Not started (disabled) or stopped by the caller. */
  | "idle"
  /** Opening the first connection. */
  | "connecting"
  /** Connected; records and heartbeats arrive. */
  | "live"
  /** The connection ended or broke; waiting to open it again from the last cursor. */
  | "retrying"
  /** The server closed the stream for good (`complete`, `revoked`, `unavailable`); see `end`. */
  | "ended"
  /** The stream failed and will not be retried by itself; see `error`. */
  | "failed";

export interface StreamEndInfo {
  reason: StreamEnd["reason"];
  at: string;
  problem?: Problem | undefined;
}

export interface RecordStreamOptions {
  /** False keeps the stream closed. */
  enabled?: boolean;
  /**
   * Opens one connection. `cursor` is the last cursor the hook saw (undefined
   * on the first connection and after a stale cursor); the caller picks its own
   * start then (for logs: the snapshot's cursor).
   */
  open: (cursor: string | undefined, signal: AbortSignal) => AsyncGenerator<StreamRecord, void, undefined>;
  /** Called for each log, progress and gap record, in order. */
  onRecord: (record: DataRecord) => void;
  /**
   * The server no longer has the cursor (410 E-STREAM-001). Reload the
   * snapshot and drop what the screen shows; the hook then reads again from
   * the start (cursor undefined). May be async.
   */
  onStale?: (firstAvailableCursor: string | undefined) => void | Promise<void>;
  /**
   * Waits before reconnecting after a connection broke without an `end`
   * record; one entry per consecutive failed attempt, then the stream fails.
   * Default 1 s, 2 s, 4 s, 8 s, 15 s.
   */
  retryDelaysMs?: readonly number[];
  /** Waits before reconnecting after `end` with `limit`. Default 1000. */
  limitDelayMs?: number;
}

export interface RecordStream {
  status: StreamStatus;
  /** Why the server closed the stream, once it did (also while reconnecting after `deadline`/`limit`). */
  end: StreamEndInfo | undefined;
  /** The last failure (network, protocol, a problem response). */
  error: unknown;
  /** Time of the latest heartbeat or record, for "last seen" displays. */
  lastEventAt: string | undefined;
  /** How many times the stream was opened again after the first connection. */
  reconnects: number;
  /** Opens a stream that failed or ended with `unavailable`/`revoked` again, from the last cursor. */
  restart: () => void;
}

const DEFAULT_RETRY_MS: readonly number[] = [1000, 2000, 4000, 8000, 15000];
/** A stale cursor that keeps coming back means the snapshot reload does not help. */
const MAX_STALE_IN_A_ROW = 3;
/** Throttle the status timestamp independently of the data consumer's own buffering. */
const STATUS_INTERVAL_MS = 200;

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) return resolve();
    const done = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", done);
      resolve();
    };
    const timer = setTimeout(done, ms);
    signal.addEventListener("abort", done, { once: true });
  });
}

/** 410 on a cursor the server no longer keeps (E-STREAM-001). */
export function isStaleCursor(error: unknown): error is ApiError {
  return error instanceof ApiError && error.status === 410;
}

/** The opaque `firstAvailableCursor` of an E-STREAM-001 problem, if any. */
export function firstAvailableCursor(error: ApiError): string | undefined {
  const value = (error.problem as { firstAvailableCursor?: unknown } | undefined)?.firstAvailableCursor;
  return typeof value === "string" ? value : undefined;
}

/**
 * Reads an NDJSON stream (streamOperation, getAppLogs with follow) until it
 * ends and keeps it going across connection limits (docs/design/05-ux.md §2.6):
 *
 * - the connection is aborted when the component unmounts or `deps` change,
 *   and a new one starts from scratch for the new inputs;
 * - after `end` with `deadline` or `limit`, and after a cut connection, it
 *   opens again from the last complete record's cursor;
 * - `end` with `complete` stops; `revoked` (session revoked or target
 *   replaced) and `unavailable` stop and are reported through `end`, not
 *   retried by themselves;
 * - a 410 on the cursor calls `onStale` so the screen reloads a fresh
 *   snapshot, then reads again from the start.
 *
 * `open` and the callbacks are read through refs, so the caller may pass
 * fresh closures every render.
 */
export function useRecordStream(options: RecordStreamOptions, deps: DependencyList): RecordStream {
  const [state, setState] = useState<Omit<RecordStream, "restart">>({
    status: "idle",
    end: undefined,
    error: undefined,
    lastEventAt: undefined,
    reconnects: 0,
  });
  const [attempt, setAttempt] = useState(0);
  const optionsRef = useRef(options);
  useEffect(() => {
    optionsRef.current = options;
  });
  // Survives restart() so the stream resumes where it stopped; reset when deps change.
  const cursorRef = useRef<string | undefined>(undefined);
  const enabled = options.enabled ?? true;

  // A change of inputs starts a new stream from nothing.
  useEffect(() => {
    cursorRef.current = undefined;
    // `deps` are the caller's inputs.
  }, deps);

  useEffect(() => {
    if (!enabled) {
      setState((s) => (s.status === "idle" ? s : { ...s, status: "idle" }));
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    void run();
    return () => controller.abort();

    async function run(): Promise<void> {
      let failures = 0;
      let stale = 0;
      let reconnects = 0;
      setState({ status: "connecting", end: undefined, error: undefined, lastEventAt: undefined, reconnects: 0 });
      while (!signal.aborted) {
        const opts = optionsRef.current;
        let reason: StreamEnd["reason"] | undefined;
        let nextStatusAt = 0;
        let pendingAt: string | undefined;
        let timer: ReturnType<typeof setTimeout> | undefined;
        function publish(): void {
          clearTimeout(timer);
          timer = undefined;
          const lastEventAt = pendingAt;
          if (signal.aborted || !lastEventAt) return;
          pendingAt = undefined;
          nextStatusAt = performance.now() + STATUS_INTERVAL_MS;
          setState((s) => s.status === "live" && s.lastEventAt === lastEventAt
            ? s
            : { ...s, status: "live", lastEventAt, error: undefined, end: undefined });
        }
        try {
          for await (const record of opts.open(cursorRef.current, signal)) {
            if (signal.aborted) return;
            failures = 0;
            stale = 0;
            if (record.kind === "end") {
              publish();
              if (record.cursor) cursorRef.current = record.cursor;
              reason = record.reason;
              const end: StreamEndInfo = { reason: record.reason, at: record.at, problem: record.problem };
              setState((s) => ({ ...s, end, error: undefined }));
              break;
            }
            if (record.kind !== "heartbeat") {
              optionsRef.current.onRecord(record);
              cursorRef.current = record.cursor;
            }
            pendingAt = record.at;
            const delay = nextStatusAt - performance.now();
            if (delay <= 0) publish();
            else timer ??= setTimeout(publish, delay);
          }
          if (!signal.aborted && !reason) throw new ApiError("protocol", 200, "stream closed before its end record");
        } catch (error) {
          publish();
          if (signal.aborted || isAbortError(error)) return;
          if (isStaleCursor(error)) {
            if (++stale > MAX_STALE_IN_A_ROW) {
              setState((s) => ({ ...s, status: "failed", error }));
              return;
            }
            try {
              await opts.onStale?.(firstAvailableCursor(error));
            } catch (reloadError) {
              if (signal.aborted) return;
              setState((s) => ({ ...s, status: "failed", error: reloadError }));
              return;
            }
            if (signal.aborted) return;
            cursorRef.current = undefined;
            continue;
          }
          const delays = opts.retryDelaysMs ?? DEFAULT_RETRY_MS;
          const retryable = !(error instanceof ApiError) || error.kind === "network" || error.kind === "protocol" || error.retryable;
          if (!retryable || failures >= delays.length) {
            setState((s) => ({ ...s, status: "failed", error }));
            return;
          }
          const delay = Math.max(delays[failures] ?? 0, error instanceof ApiError ? error.retryAfterMs ?? 0 : 0);
          failures++;
          setState((s) => ({ ...s, status: "retrying", error, end: undefined }));
          await sleep(delay, signal);
          if (signal.aborted) return;
          reconnects++;
          setState((s) => ({ ...s, reconnects }));
          continue;
        } finally {
          clearTimeout(timer);
        }
        if (signal.aborted) return;
        // The stream closed with an `end` record.
        if (reason === "complete" || reason === "revoked" || reason === "unavailable") {
          setState((s) => ({ ...s, status: "ended" }));
          return;
        }
        // deadline or limit: the connection hit a server cap, the stream itself goes on.
        setState((s) => ({ ...s, status: "retrying" }));
        await sleep(reason === "limit" ? (opts.limitDelayMs ?? 1000) : 0, signal);
        if (signal.aborted) return;
        reconnects++;
        setState((s) => ({ ...s, reconnects }));
      }
    }
    // `deps` are the caller's inputs; options are read through the ref on purpose.
  }, [...deps, enabled, attempt]);

  const restart = useCallback(() => setAttempt((n) => n + 1), []);
  return { ...state, restart };
}
