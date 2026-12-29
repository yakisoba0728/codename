import { ApiError } from "../api/errors";
import type { Session } from "./types";

// Development-proxy only (ruling web-ui-v02 R-1, R-6 3): the human session
// token lives in this tab's memory and travels as a bearer credential through
// the Vite dev proxy. Production builds must not contain this module; the
// bundle guard in vite.config.ts and scripts/check-dist.mjs enforce it.
export function createDevBearerSession(): Session {
  let token: string | undefined;
  return {
    kind: "dev-bearer",
    requestHeaders: (): Record<string, string> => (token === undefined ? {} : { Authorization: `Bearer ${token}` }),
    finishLoginFields: () => ({}),
    accept: (issued) => {
      // A missing bearer would make the shell silently loop back to sign-in.
      token = undefined;
      if (typeof issued?.sessionToken !== "string" || !issued.sessionToken.trim()) {
        throw new ApiError("protocol", 200, "Missing development session credential");
      }
      token = issued.sessionToken;
    },
    confirm: () => undefined,
    mayHaveSession: () => token !== undefined,
    clear: () => {
      token = undefined;
    },
  };
}
