// Sign-in, session confirmation and sign-out. These are the only places that
// hand login material to the session transport; screens never see it.
import type { ApiClient } from "../api/client";
import { ApiError } from "../api/errors";
import { collectPages, type Collected } from "../api/paging";
import type { AccessStatus, LoginInput, MFAChallenge, MFAInput, Organization, Schemas, SessionIssued, SessionStatus } from "../api/types";
import type { Session } from "../session/types";
import { takeOIDCReturn } from "../session/oidc";

/** Everything the shell needs once a session is confirmed. */
export interface SignedIn {
  session: SessionStatus;
  access: AccessStatus;
  orgs: Collected<Organization>;
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401;
}

/**
 * Confirms the session with getSession, then loads the shell's context. On a
 * cookie session the reply also restores the CSRF token after a reload.
 */
export async function loadSignedIn(client: ApiClient, session: Session, signal: AbortSignal): Promise<SignedIn> {
  const status = await client.get("/api/v1/auth/session", { signal });
  // A callback never switches an already authenticated user.
  takeOIDCReturn();
  session.confirm(status);
  const [access, orgs] = await Promise.all([
    client.get("/api/v1/access", { signal }),
    collectPages((pageToken) => client.get("/api/v1/organizations", { query: { pageSize: 100, pageToken }, signal })),
  ]);
  return { session: status, access, orgs };
}

export function startLogin(client: ApiClient, input: LoginInput): Promise<MFAChallenge> {
  return client.post("/api/v1/auth/login", { body: input });
}

export async function finishOIDCLogin(client: ApiClient, session: Session, input: Schemas["OIDCVerifyInput"]): Promise<void> {
  if (session.kind !== "cookie") throw new ApiError("protocol", 0, "OIDC requires a web session");
  const reply = await client.post("/api/v1/auth/oidc/verify", { body: input });
  if (!reply?.csrfToken || reply.sessionToken) throw new ApiError("protocol", 200, "Invalid web session");
  session.accept(reply);
}

/**
 * Finishes the MFA step and hands the reply to the session transport. The
 * transport, not the caller, picks `sessionTransport`: the shipped cookie
 * session asks for `cookie` (ruling R-1), the development bearer leaves the
 * default.
 */
export async function finishLogin(client: ApiClient, session: Session, input: MFAInput): Promise<void> {
  const body: MFAInput = { ...input, ...session.finishLoginFields() };
  const reply: SessionIssued = await client.post("/api/v1/auth/login/verify", { body });
  session.accept(reply);
}

/**
 * Ends the session on the server (a state change: the cookie transport sends
 * the CSRF token) and forgets it locally. A cookie session ends only when the
 * server says so, with 204 or with 401 (no session left): on any other failure
 * the HttpOnly cookie and the server session are still alive, so this rejects
 * and keeps the CSRF token for a retry. A development bearer token is
 * forgotten either way.
 */
export async function signOut(client: ApiClient, session: Session): Promise<void> {
  try {
    await client.post("/api/v1/auth/logout", { body: {} });
  } catch (error) {
    if (session.kind === "cookie" && !isUnauthorized(error)) throw error;
  }
  session.clear();
}
