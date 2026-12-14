// Scenario switches: states the screens must handle (loading, empty, error,
// public exposure, instance alerts), chosen without editing code. One query
// string format everywhere:
//
//   CODENAME_MOCK_SCENARIO="latency=800&exposure=public" npm run dev:mock
//   http://127.0.0.1:5173/__mock/scenario?empty=listServer,listCluster
//   http://127.0.0.1:5173/__mock/scenario?reset
//
// README (개발용 목 API) lists every key.
import { CODES, isCode, type Code } from "./contract";

export type Alert = "write-lock" | "recovery" | "upgrade" | "evaluation";
const ALERTS: readonly Alert[] = ["write-lock", "recovery", "upgrade", "evaluation"];

export interface Scenario {
  /** Added to every /api/v1 response, in milliseconds. */
  latency: number;
  /** operationIds (or "*") that wait slowMs more: the loading state of one screen. */
  slow: string[];
  slowMs: number;
  /** List operationIds (or "*") that answer with no items. */
  empty: string[];
  /** operationIds (or "*") that answer with the failCode problem. */
  fail: string[];
  failCode: Code;
  /** getAccess.publicExposure and the login replies' publicExposure. */
  exposure: "private" | "public";
  /** Instance alerts in getAccess (InstanceAlerts banner). */
  alerts: Alert[];
  /** Largest page a list returns, below the contract's 100; 0 = no cap. Exercises nextPageToken. */
  pageCap: number;
  /** Longest NDJSON connection in seconds before `end` with reason deadline (contract: 300). */
  streamSec: number;
}

export const DEFAULT_SCENARIO: Scenario = {
  latency: 120,
  slow: [],
  slowMs: 3000,
  empty: [],
  fail: [],
  failCode: "E-PLATFORM-002",
  exposure: "private",
  alerts: [],
  pageCap: 0,
  streamSec: 300,
};

const list = (value: string): string[] =>
  value
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);

function count(key: string, value: string, max: number): number {
  const n = Number(value);
  if (!Number.isInteger(n) || n < 0 || n > max) throw new Error(`${key}: expected an integer 0..${max}, got "${value}"`);
  return n;
}

/**
 * Applies query-string settings on top of `base`. `reset` starts from
 * DEFAULT_SCENARIO. Unknown keys and bad values throw, so a typo is reported
 * instead of silently ignored.
 */
export function applyScenario(base: Scenario, query: string | URLSearchParams): Scenario {
  const params = typeof query === "string" ? new URLSearchParams(query.replace(/^\?/, "")) : query;
  let next: Scenario = { ...base };
  if (params.has("reset")) next = { ...DEFAULT_SCENARIO };
  for (const [key, value] of params) {
    switch (key) {
      case "reset":
        break;
      case "latency":
        next.latency = count(key, value, 60_000);
        break;
      case "slow":
        next.slow = list(value);
        break;
      case "slowMs":
        next.slowMs = count(key, value, 600_000);
        break;
      case "empty":
        next.empty = list(value);
        break;
      case "fail":
        next.fail = list(value);
        break;
      case "failCode":
        if (!isCode(value)) throw new Error(`failCode: one of ${Object.keys(CODES).join(", ")}`);
        next.failCode = value;
        break;
      case "exposure":
        if (value !== "private" && value !== "public") throw new Error(`exposure: private or public`);
        next.exposure = value;
        break;
      case "alerts": {
        const alerts = list(value).filter((a) => a !== "none");
        for (const alert of alerts) {
          if (!ALERTS.includes(alert as Alert)) throw new Error(`alerts: any of ${ALERTS.join(", ")} or none`);
        }
        next.alerts = alerts as Alert[];
        break;
      }
      case "pageCap":
        next.pageCap = count(key, value, 100);
        break;
      case "streamSec":
        next.streamSec = count(key, value, 3600);
        break;
      default:
        throw new Error(`unknown scenario key "${key}"`);
    }
  }
  return next;
}

/** True when `operationId` is named in a scenario list ("*" names every operation). */
export function names(list: readonly string[], operationId: string): boolean {
  return list.includes("*") || list.includes(operationId);
}

export const SCENARIO_HELP = {
  usage: "GET /__mock/scenario?key=value&… changes the running mock; ?reset restores the defaults. CODENAME_MOCK_SCENARIO sets the start value.",
  keys: {
    latency: "ms added to every /api/v1 response (default 120)",
    slow: "operationIds, comma separated, or * — these wait slowMs more (loading state)",
    slowMs: "extra wait for slow operations (default 3000)",
    empty: "list operationIds or * — answer with no items (empty state)",
    fail: "operationIds or * — answer with failCode (error state)",
    failCode: `problem code for fail (default E-PLATFORM-002): ${Object.keys(CODES).join(", ")}`,
    exposure: "private | public — getAccess.publicExposure and the login replies",
    alerts: "write-lock, recovery, upgrade, evaluation (comma separated) or none — instance alert banner",
    pageCap: "largest page size a list returns, 0 = no cap (exercise nextPageToken)",
    streamSec: "NDJSON connection limit in seconds before end{reason: deadline} (default 300)",
  },
} as const;
