import type { SessionIssuedReply, SessionStatusReply } from "../api/pending-contract";

/**
 * How the browser proves the human session to the control plane (ruling
 * web-ui-v02 R-1). The API client asks the session for per-request headers;
 * screens never touch credentials.
 */
export interface Session {
  readonly kind: "cookie" | "dev-bearer";
  /** Headers this transport adds to a request with the given HTTP method. */
  requestHeaders(method: string): Record<string, string>;
  /** Extra finishLogin input fields this transport needs. */
  finishLoginFields(): Record<string, string>;
  /** Takes a finished login. A cookie session never keeps a token. */
  accept(issued: SessionIssuedReply): void;
  /** Takes a getSession reply that confirmed the session. */
  confirm(status: SessionStatusReply): void;
  /**
   * False only when the transport knows there is no session to probe. The
   * cookie is HttpOnly, so the cookie transport always has to ask the server.
   */
  mayHaveSession(): boolean;
  clear(): void;
}

/** Methods that never change state and so never carry the CSRF token. */
export const SAFE_METHODS: ReadonlySet<string> = new Set(["GET", "HEAD", "OPTIONS"]);
