import { SAFE_METHODS, type Session } from "./types";

// Shipped transport (ruling web-ui-v02 R-1, 03 §3.5). The control plane sets
// the __Host-codename-session HttpOnly cookie, so script never sees the
// credential; the browser attaches it to same-origin requests. State-changing
// requests carry the CSRF token bound to the session. A sessionToken that a
// login reply may still contain is dropped on receipt.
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
