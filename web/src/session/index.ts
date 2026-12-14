import { createCookieSession } from "./cookie";
import { createDevBearerSession } from "./dev-bearer";
import type { Session } from "./types";

export type { Session } from "./types";

/**
 * Vite replaces import.meta.env.DEV with false in production builds, so the
 * bearer branch and the dev-bearer module drop out of dist/.
 */
export function createSession(): Session {
  if (import.meta.env.DEV) return createDevBearerSession();
  return createCookieSession();
}
