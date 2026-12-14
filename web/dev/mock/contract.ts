// Types and helpers that bind the development mock to the generated OpenAPI
// types (src/api/schema.d.ts). Routes are declared by their OpenAPI path
// string and operationId, and each handler returns the operation's 200 body
// type, so a contract change that the mock does not follow fails tsc
// (`npm run typecheck`, tsconfig.node.json).
//
// Development only: nothing under dev/ may be imported by src/, and the
// bundle guard (vite.config.ts) and scripts/check-dist.mjs fail a build that
// contains it.
import type { operations } from "../../src/api/schema";
import type { paths, Problem, StreamRecord } from "../../src/api/types";

export type Method = "get" | "post";

/** Paths that define the method (same rule as src/api/client.ts). */
export type PathsFor<M extends Method> = {
  [P in keyof paths]: paths[P][M] extends { responses: unknown } ? P : never;
}[keyof paths];

export type Op<P extends keyof paths, M extends Method> = NonNullable<paths[P][M]>;

/** The operationId whose type is exactly this path and method, or never. */
export type OperationIdOf<O> = {
  [K in keyof operations]: [O] extends [operations[K]] ? ([operations[K]] extends [O] ? K : never) : never;
}[keyof operations];

export type PathParams<O> = O extends { parameters: { path: infer X } } ? X : Record<string, never>;
type QueryOf<O> = O extends { parameters: { query?: infer X } } ? NonNullable<X> : never;
/** Query parameter names the operation declares. */
export type QueryName<O> = [QueryOf<O>] extends [never] ? never : keyof QueryOf<O> & string;
export type RequestBody<O> = O extends { requestBody: { content: { "application/json": infer B } } } ? B : undefined;
export type Json200<O> = O extends { responses: { 200: { content: { "application/json": infer B } } } } ? B : never;

/** An application/x-ndjson reply: one StreamRecord per LF-terminated line. */
export class NdjsonReply {
  constructor(readonly records: AsyncIterable<StreamRecord>) {}
}

/** A 204 reply (logout). */
export const NO_CONTENT: unique symbol = Symbol("no content");

export type Reply<O> = Json200<O> | NdjsonReply | typeof NO_CONTENT;

// ---------------------------------------------------------------------------
// Problem details. Titles, statuses and retryability copy the server's
// registry (internal/platform/errcode/registry.go); the type and instance
// follow errcode.ToProblem.

interface CodeEntry {
  title: string;
  status: number;
  retryable: boolean;
}

export const CODES = {
  "E-REQ-001": { title: "잘못된 구문·헤더·필수 인자", status: 400, retryable: false },
  "E-REQ-002": { title: "범위·정렬·주체 또는 만료가 맞지 않는 페이지 토큰", status: 400, retryable: false },
  "E-REQ-005": { title: "허용하지 않는 Accept", status: 406, retryable: false },
  "E-REQ-006": { title: "타입 검증·허용 필드·실행 전제 실패", status: 422, retryable: false },
  "E-AUTH-001": { title: "없거나 만료·무효·회수된 자격", status: 401, retryable: false },
  "E-AUTH-002": { title: "현재 대상·목적·범위에서 거부", status: 403, retryable: false },
  "E-AUTH-004": { title: "속도·동시성 제한, Retry-After", status: 429, retryable: true },
  "E-RES-001": { title: "존재하지 않거나 숨겨진 자원", status: 404, retryable: false },
  "E-STREAM-001": { title: "커서가 보존 범위 밖", status: 410, retryable: false },
  "E-PLATFORM-001": { title: "일반 내부 실패", status: 500, retryable: false },
  "E-PLATFORM-002": { title: "일시적 가용성, 접수 여부 재확인", status: 503, retryable: true },
} as const satisfies Record<string, CodeEntry>;

export type Code = keyof typeof CODES;

export function isCode(value: string): value is Code {
  return Object.hasOwn(CODES, value);
}

/** Thrown by handlers; the dispatcher turns it into application/problem+json. */
export class MockProblem extends Error {
  constructor(
    readonly code: Code,
    readonly detail: string,
    readonly extra: Partial<Pick<Problem, "errors" | "remedies" | "operationRef" | "firstAvailableCursor">> = {},
  ) {
    super(`${code}: ${detail}`);
  }

  body(requestId: string): Problem {
    const entry = CODES[this.code];
    return {
      type: `https://docs.codename.example/problems/${this.code}`,
      title: entry.title,
      status: entry.status,
      retryable: entry.retryable,
      detail: this.detail,
      instance: `urn:uuid:${requestId}`,
      code: this.code,
      requestId,
      ...this.extra,
    };
  }
}

export const notFound = (what: string) => new MockProblem("E-RES-001", `${what}을(를) 찾을 수 없습니다.`);
export const badRequest = (detail: string) => new MockProblem("E-REQ-001", detail);
