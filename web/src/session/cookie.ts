import { SAFE_METHODS, type Session } from "./types";

// Shipped transport (ruling web-ui-v02 R-1, 03 §3.5). finishLogin with
// sessionTransport: cookie makes the control plane set the
// __Host-codename-session HttpOnly cookie, so script never sees the
// credential; the browser attaches it to same-origin requests. The reply
// carries the CSRF token bound to the session instead, and state-changing
// requests send it as X-CSRF-Token. The token lives only in this closure:
// after a reload the cookie is still there but the token is gone, so the app's
// first getSession hands it back (SessionStatus.csrfToken, cookie sessions
// only). A sessionToken a reply might still contain is never kept.
export function createCookieSession(): Session {
  let csrfToken: string | undefined;
  return {
    kind: "cookie",
    requestHeaders: (method): Record<string, string> =>
      SAFE_METHODS.has(method.toUpperCase()) || csrfToken === undefined ? {} : { "X-CSRF-Token": csrfToken },
    finishLoginFields: () => ({ sessionTransport: "cookie" }),
    accept: (issued) => {
      csrfToken = issued.csrfToken;
    },
    confirm: (status) => {
      if (status.csrfToken !== undefined) csrfToken = status.csrfToken;
    },
    mayHaveSession: () => true,
    clear: () => {
      csrfToken = undefined;
    },
  };
}
