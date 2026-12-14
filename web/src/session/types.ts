import type { MFAInput, SessionIssued, SessionStatus } from "../api/types";

/**
 * How the browser proves the human session to the control plane (ruling
 * web-ui-v02 R-1). The API client asks the session for per-request headers;
 * screens never touch credentials.
 */
export interface Session {
  readonly kind: "cookie" | "dev-bearer";
  /** Headers this transport adds to a request with the given HTTP method. */
  requestHeaders(method: string): Record<string, string>;
  /** The finishLogin transport field this session asks for. */
  finishLoginFields(): Pick<MFAInput, "sessionTransport">;
  /** Takes a finished login. A cookie session never keeps a token. */
  accept(issued: SessionIssued): void;
  /**
   * Takes a getSession reply that confirmed the session. For a cookie session
   * it carries the CSRF token again, which is how a reloaded page gets it back.
   */
  confirm(status: SessionStatus): void;
  /**
   * False only when the transport knows there is no session to probe. The
   * cookie is HttpOnly, so the cookie transport always has to ask the server.
   */
  mayHaveSession(): boolean;
  clear(): void;
}

/** Methods that never change state and so never carry the CSRF token. */
export const SAFE_METHODS: ReadonlySet<string> = new Set(["GET", "HEAD", "OPTIONS"]);
