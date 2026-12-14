// Sign-in, session confirmation and sign-out. These are the only places that
// hand login material to the session transport; screens never see it.
import type { ApiClient } from "../api/client";
import { ApiError } from "../api/errors";
import { collectPages, type Collected } from "../api/paging";
import type { PendingFinishLoginFields, SessionIssuedReply, SessionStatusReply } from "../api/pending-contract";
import type { AccessStatus, Organization, Schemas, SessionStatus } from "../api/types";
import type { Session } from "../session/types";

/** Everything the shell needs once a session is confirmed. */
export interface SignedIn {
  session: SessionStatus;
  access: AccessStatus;
  orgs: Collected<Organization>;
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401;
}

/** Confirms the session with getSession, then loads the shell's context. */
export async function loadSignedIn(client: ApiClient, session: Session, signal: AbortSignal): Promise<SignedIn> {
  const status: SessionStatusReply = await client.get("/api/v1/auth/session", { signal });
  session.confirm(status);
  const [access, orgs] = await Promise.all([
    client.get("/api/v1/access", { signal }),
    collectPages((pageToken) => client.get("/api/v1/organizations", { query: { pageSize: 100, pageToken }, signal })),
  ]);
  return { session: status, access, orgs };
}

export function startLogin(client: ApiClient, input: Schemas["LoginInput"]): Promise<Schemas["MFAChallenge"]> {
  return client.post("/api/v1/auth/login", { body: input });
}

/**
 * Finishes the MFA step and hands the reply to the session transport. The
 * cookie transport adds `sessionTransport: cookie` (ruling R-1), a field the
 * OpenAPI document does not have yet (src/api/pending-contract.ts).
 */
export async function finishLogin(client: ApiClient, session: Session, input: Schemas["MFAInput"]): Promise<void> {
  const body: Schemas["MFAInput"] & PendingFinishLoginFields = { ...input, ...session.finishLoginFields() };
  const reply: SessionIssuedReply = await client.post("/api/v1/auth/login/verify", { body });
  session.accept(reply);
}

/** Ends the session on the server (a state change: the cookie transport sends the CSRF token) and forgets it locally. */
export async function signOut(client: ApiClient, session: Session): Promise<void> {
  try {
    await client.post("/api/v1/auth/logout", { body: {} });
  } finally {
    session.clear();
  }
}
