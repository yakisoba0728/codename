// Typed fetch layer over the generated OpenAPI types (schema.d.ts). Paths,
// path and query parameters, request bodies and response bodies all come from
// the contract, so a call that does not match api/openapi/openapi.yaml does
// not compile:
//
//   const page = await client.get("/api/v1/organizations/{orgId}/servers", {
//     path: { orgId }, query: { pageSize: 100 }, signal,
//   });
//
// This is the only module that calls fetch (scripts/check-source.mjs).
import { ApiError, errorFromResponse, networkError } from "./errors";
import { readStreamRecords } from "./ndjson";
import type { paths, StreamRecord } from "./types";
import type { Session } from "../session/types";

type Method = "get" | "post" | "put" | "patch" | "delete";

/** Paths that define the given method. */
export type PathsFor<M extends Method> = {
  [P in keyof paths]: paths[P][M] extends { responses: unknown } ? P : never;
}[keyof paths];

/** GET paths whose 200 response may be application/x-ndjson. */
export type StreamPath = {
  [P in PathsFor<"get">]: paths[P]["get"] extends {
    responses: { 200: { content: { "application/x-ndjson": unknown } } };
  }
    ? P
    : never;
}[PathsFor<"get">];

type Op<P extends keyof paths, M extends Method> = Exclude<paths[P][M], undefined>;
type Params<O> = O extends { parameters: infer X } ? X : Record<string, never>;

type PathPart<O> = Params<O> extends { path: infer X } ? { path: X } : { path?: undefined };
type QueryPart<O> =
  Params<O> extends { query: infer X }
    ? { query: X }
    : Params<O> extends { query?: infer X }
      ? [NonNullable<X>] extends [never]
        ? { query?: undefined }
        : { query?: NonNullable<X> }
      : { query?: undefined };
type BodyPart<O> = O extends { requestBody?: never }
  ? { body?: undefined }
  : O extends { requestBody: { content: { "application/json": infer B } } }
    ? { body: B }
    : O extends { requestBody?: { content: { "application/json": infer B } } }
      ? { body?: B }
      : { body?: undefined };

type Simplify<T> = { [K in keyof T]: T[K] } & {};

export type RequestOptions<O> = Simplify<
  PathPart<O> &
    QueryPart<O> &
    BodyPart<O> & {
      signal?: AbortSignal | undefined;
      /** Operation headers such as Idempotency-Key or If-Match. */
      headers?: Record<string, string>;
    }
>;

/** The options argument may be left out when nothing in it is required. */
type Args<O> = object extends RequestOptions<O> ? [options?: RequestOptions<O>] : [options: RequestOptions<O>];

type JsonOf<R> = R extends { content: { "application/json": infer B } } ? B : undefined;
export type ResponseOf<O> = O extends { responses: infer R }
  ? 200 extends keyof R
    ? JsonOf<R[200]>
    : 201 extends keyof R
      ? JsonOf<R[201]>
      : 202 extends keyof R
        ? JsonOf<R[202]>
        : undefined
  : never;

export interface ApiClient {
  get<P extends PathsFor<"get">>(path: P, ...args: Args<Op<P, "get">>): Promise<ResponseOf<Op<P, "get">>>;
  post<P extends PathsFor<"post">>(path: P, ...args: Args<Op<P, "post">>): Promise<ResponseOf<Op<P, "post">>>;
  /**
   * Opens an NDJSON stream (streamOperation, getAppLogs with follow) and
   * yields its records until the `end` record. Abort through `signal` or by
   * leaving the for-await loop.
   */
  stream<P extends StreamPath>(path: P, ...args: Args<Op<P, "get">>): AsyncGenerator<StreamRecord, void, undefined>;
}

export interface ClientOptions {
  /** Supplies the per-request credential headers (cookie CSRF or dev bearer). */
  session: Session;
  /** Accept-Language for localized problem titles. */
  language?: () => string;
  /** Called once per 401 on an authenticated request; the app signs out. */
  onUnauthorized?: (error: ApiError) => void;
  /** Injected in tests. */
  fetch?: typeof fetch;
}

/** Operations that run before a session exists; their 401 is a wrong password, not an expired session. */
const ANONYMOUS_PATHS: ReadonlySet<string> = new Set([
  "/api/v1/auth/login", "/api/v1/auth/login/verify", "/api/v1/auth/oidc",
  "/api/v1/auth/oidc/start", "/api/v1/auth/oidc/callback", "/api/v1/auth/oidc/verify",
]);

interface AnyOptions {
  path?: Record<string, unknown> | undefined;
  query?: Record<string, unknown> | undefined;
  body?: unknown;
  signal?: AbortSignal | undefined;
  headers?: Record<string, string> | undefined;
}

/** Fills {name} placeholders and appends the query. Exported for tests. */
export function buildUrl(template: string, options: AnyOptions = {}): string {
  const filled = template.replace(/\{([^}]+)\}/g, (_match, name: string) => {
    const value = options.path?.[name];
    const text = value === undefined || value === null ? "" : String(value);
    // "." and ".." would be resolved as path segments by the URL parser and
    // move the request to another endpoint.
    if (text === "" || text === "." || text === "..") {
      throw new ApiError("request", 0, `invalid path parameter ${name}`);
    }
    return encodeURIComponent(text);
  });
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(options.query ?? {})) {
    if (value === undefined || value === null || value === "") continue;
    if (Array.isArray(value)) for (const item of value) params.append(key, String(item));
    else params.set(key, String(value));
  }
  const query = params.toString();
  return query ? `${filled}?${query}` : filled;
}

export function createClient(options: ClientOptions): ApiClient {
  const doFetch = options.fetch ?? globalThis.fetch.bind(globalThis);

  async function send(method: string, template: string, request: AnyOptions, accept: string): Promise<Response> {
    const url = buildUrl(template, request);
    const headers: Record<string, string> = {
      Accept: accept,
      // Marks a web request. With mode "same-origin" the browser refuses to
      // send this custom header anywhere but the management origin (R-4).
      "X-Codename-Client": "web",
      ...options.session.requestHeaders(method),
      ...request.headers,
    };
    const language = options.language?.();
    if (language) headers["Accept-Language"] = language;
    if (request.body !== undefined) headers["Content-Type"] = "application/json";

    let response: Response;
    try {
      response = await doFetch(url, {
        method,
        headers,
        body: request.body === undefined ? null : JSON.stringify(request.body),
        mode: "same-origin",
        credentials: "same-origin",
        cache: "no-store",
        redirect: "error",
        referrerPolicy: "no-referrer",
        signal: request.signal ?? null,
      });
    } catch (error) {
      throw networkError(error);
    }
    if (!response.ok) {
      const error = await errorFromResponse(response);
      if (response.status === 401 && !ANONYMOUS_PATHS.has(template)) options.onUnauthorized?.(error);
      throw error;
    }
    return response;
  }

  async function json(method: string, template: string, request: AnyOptions = {}): Promise<unknown> {
    const response = await send(method, template, request, "application/json");
    if (response.status === 204) return undefined;
    const type = response.headers.get("content-type") ?? "";
    if (!/^application\/json\s*(?:;|$)/i.test(type)) {
      void response.body?.cancel().catch(() => undefined);
      throw new ApiError("protocol", response.status, `unexpected content type ${type || "(none)"}`);
    }
    try {
      return await response.json();
    } catch (error) {
      if (error instanceof SyntaxError) {
        throw new ApiError("protocol", response.status, "response is not valid JSON", undefined, { cause: error });
      }
      throw networkError(error);
    }
  }

  async function* stream(template: string, request: AnyOptions = {}): AsyncGenerator<StreamRecord, void, undefined> {
    const response = await send("GET", template, request, "application/x-ndjson");
    const type = response.headers.get("content-type") ?? "";
    if (!/^application\/x-ndjson\s*(?:;|$)/i.test(type) || response.body === null) {
      void response.body?.cancel().catch(() => undefined);
      throw new ApiError("protocol", response.status, `unexpected content type ${type || "(none)"}`);
    }
    yield* readStreamRecords(response.body);
  }

  // The generic signatures live on ApiClient; at runtime every call is the
  // same untyped request.
  return {
    get: (path: string, request?: AnyOptions) => json("GET", path, request),
    post: (path: string, request?: AnyOptions) => json("POST", path, request),
    stream: (path: string, request?: AnyOptions) => stream(path, request),
  } as unknown as ApiClient;
}
