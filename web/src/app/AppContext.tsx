import { createContext, useContext } from "react";
import type { ApiClient } from "../api/client";
import type { AccessStatus, Organization, SessionStatus } from "../api/types";

/** What every signed-in screen can read. Use useAppContext(). */
export interface AppContextValue {
  client: ApiClient;
  session: SessionStatus;
  /** getAccess, refreshed on every navigation (SEC-REQ-028 indicator). */
  access: AccessStatus;
  orgs: readonly Organization[];
  /** Kept out of the admin overview, organization switcher and command palette. */
  sharedOrgs?: readonly Organization[];
  /** False when the organization list was longer than the shell reads. */
  orgsComplete: boolean;
  /** The route's organization if visible. Unscoped pages use the last visited or first. */
  currentOrg: Organization | undefined;
  signOut: () => void;
  /** The server already invalidated all of this user's sessions. */
  sessionInvalidated: () => void;
  signingOut?: boolean;
  /** Why the last sign-out failed; the session is still live. Undefined when it did not fail. */
  signOutError?: unknown;
}

export const AppContext = createContext<AppContextValue | null>(null);

export function useAppContext(): AppContextValue {
  const value = useContext(AppContext);
  if (value === null) throw new Error("useAppContext outside a signed-in shell");
  return value;
}
