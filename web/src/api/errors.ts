// Every failure the API client reports is an ApiError. Screens show it with
// <ProblemCard>, which prints the stable code (E-AUTH-001, ...) the server
// returned in its RFC 9457 problem details (final/05 §2.5, §8.2).
import type { Problem } from "./types";

/** Registered error codes look like E-AUTH-001 (OpenAPI Problem.code). */
export const STABLE_CODE = /^E-[A-Z]+-[0-9]{3}$/;

export type ApiErrorKind =
  /** The server answered with problem details; `problem` and `code` are set. */
  | "problem"
  /** The server answered with an error status but no usable problem body. */
  | "http"
  /** The request never got an HTTP response (offline, DNS, TLS, CORS). */
  | "network"
  /** The response broke the contract (wrong media type, malformed NDJSON). */
  | "protocol"
  /** The client refused to build the request (bad path parameter). */
  | "request";

export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  /** HTTP status, or 0 when there was no response. */
  readonly status: number;
  readonly problem: Problem | undefined;
  /** Delay requested by the control plane on a 429 or 503 response. */
  readonly retryAfterMs?: number;

  constructor(kind: ApiErrorKind, status: number, message: string, problem?: Problem, options?: ErrorOptions & { retryAfterMs?: number }) {
    super(message, options);
    this.name = "ApiError";
    this.kind = kind;
    this.status = status;
    this.problem = problem;
    this.retryAfterMs = options?.retryAfterMs;
  }

  /** The stable error code, when the server sent one. */
  get code(): string | undefined {
    return this.problem?.code;
  }

  get requestId(): string | undefined {
    return this.problem?.requestId;
  }

  get retryable(): boolean {
    if (this.problem) return this.problem.retryable;
    return this.kind === "network" || this.status === 429 || this.status >= 500;
  }
}

/** Accepts a body as problem details only if it carries the fields the UI relies on. */
export function isProblem(value: unknown): value is Problem {
  if (typeof value !== "object" || value === null) return false;
  const v = value as Record<string, unknown>;
  return (
    typeof v.title === "string" &&
    typeof v.status === "number" &&
    typeof v.code === "string" &&
    STABLE_CODE.test(v.code) &&
    typeof v.retryable === "boolean"
  );
}

/** RetryAfter is integer seconds in the API. Bound it to a valid timer delay. */
function retryDelay(response: Response): number | undefined {
  if (response.status !== 429 && response.status !== 503) return undefined;
  const value = response.headers.get("retry-after");
  if (value === null || !/^\d+$/.test(value) || Number(value) < 1) return undefined;
  return Math.min(2 ** 31 - 1, Number(value) * 1000);
}

/** Reads an error response. A malformed body degrades to the HTTP status. */
export async function errorFromResponse(response: Response): Promise<ApiError> {
  const type = response.headers.get("content-type") ?? "";
  const options = { retryAfterMs: retryDelay(response) };
  if (/^application\/(problem\+)?json\s*(?:;|$)/i.test(type)) {
    try {
      const body: unknown = await response.json();
      if (isProblem(body)) return new ApiError("problem", response.status, body.title, body, options);
    } catch (error) {
      if (isAbortError(error)) throw error;
      // Fall through to the status line.
    }
  } else {
    void response.body?.cancel().catch(() => undefined);
  }
  return new ApiError("http", response.status, `HTTP ${response.status}`, undefined, options);
}

/** True for a fetch or stream read cancelled through an AbortSignal. */
export function isAbortError(error: unknown): boolean {
  return error instanceof DOMException && error.name === "AbortError";
}

/** Wraps a fetch rejection. Abort errors pass through untouched so callers can ignore them. */
export function networkError(error: unknown): unknown {
  if (isAbortError(error) || error instanceof ApiError) return error;
  return new ApiError("network", 0, "network error", undefined, { cause: error });
}
