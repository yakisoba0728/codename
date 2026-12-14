// Fields that ruling web-ui-v02 R-1 adds to the REST contract but that
// api/openapi/openapi.yaml does not carry yet (R-6 1). They are typed here so
// the cookie session can be written against the ruling today. Once the OpenAPI
// document gains them and schema.d.ts is regenerated, delete this file and use
// the generated types.
import type { Schemas } from "./types";

/** finishLogin input: `sessionTransport: cookie` asks for the __Host- cookie. */
export interface PendingFinishLoginFields {
  sessionTransport?: "cookie" | "bearer";
}

/**
 * finishLogin reply. With the cookie transport the body has no token and
 * carries the CSRF token bound to the session instead.
 */
export type SessionIssuedReply = Omit<Schemas["SessionIssued"], "sessionToken"> & {
  sessionToken?: string;
  csrfToken?: string;
};

/**
 * getSession reply. R-1 does not yet say how a reloaded page gets the CSRF
 * token back (the cookie survives a reload, script memory does not); the
 * cookie session accepts one here if the server adds it.
 */
export type SessionStatusReply = Schemas["SessionStatus"] & { csrfToken?: string };
