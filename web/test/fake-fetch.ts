// A fetch stand-in keyed by "METHOD /path". It records every request so tests
// can assert on headers, credentials mode and call counts.

export interface RecordedRequest {
  method: string;
  url: string;
  path: string;
  headers: Record<string, string>;
  body: unknown;
  init: RequestInit;
}

export type Reply = Response | ((request: RecordedRequest) => Response | Promise<Response>);

export function json(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });
}

export function problem(status: number, code: string, title = "problem title", extra: Record<string, unknown> = {}): Response {
  return new Response(
    JSON.stringify({
      type: "about:blank",
      title,
      status,
      detail: `${title} detail`,
      instance: "/api/v1/test",
      code,
      requestId: "00000000-0000-4000-8000-0000000000aa",
      retryable: false,
      ...extra,
    }),
    { status, headers: { "content-type": "application/problem+json" } },
  );
}

// Use a reply factory (() => ndjson(...)) for streams. Cloning a Response
// tees the body, so early cancellation can wait on the unread original.
export function ndjson(lines: string[], status = 200): Response {
  return new Response(lines.join(""), { status, headers: { "content-type": "application/x-ndjson" } });
}

/** Deterministic, unique page numbers for fixtures that intentionally exceed a page cap. */
export function pageNumber(request: RecordedRequest): number {
  const token = new URL(request.url, "http://ui.test").searchParams.get("pageToken");
  return token === null ? 1 : Number(token.slice(1)) + 1;
}

export function fakeFetch(routes: Record<string, Reply>) {
  const calls: RecordedRequest[] = [];
  const impl = async (input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> => {
    const url = String(input);
    const method = (init.method ?? "GET").toUpperCase();
    const path = new URL(url, "http://ui.test").pathname;
    const headers: Record<string, string> = {};
    for (const [name, value] of Object.entries((init.headers ?? {}) as Record<string, string>)) {
      headers[name.toLowerCase()] = value;
    }
    const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
    const request: RecordedRequest = { method, url, path, headers, body, init };
    calls.push(request);
    if (init.signal?.aborted) throw new DOMException("aborted", "AbortError");
    const reply = routes[`${method} ${path}`];
    if (reply === undefined) return problem(404, "E-TEST-404", `no fake route for ${method} ${path}`);
    // A Response body can be read once; clone so a route can answer repeatedly.
    return typeof reply === "function" ? reply(request) : reply.clone();
  };
  return { fetch: impl as typeof fetch, calls };
}
