import { onTestFinished, vi } from "vitest";
import { createClient } from "@/api/client";
import { createCookieSession } from "@/session/cookie";
import { fakeFetch, type Reply } from "./fake-fetch";
import { sessionStatus, TARGET_ID } from "./fixtures";

export const expiresAt = "2999-01-01T00:00:00Z";
export const proof = "b".repeat(43);
export const challengeId = "00000000-0000-4000-8000-000000000999";
export const assertionOptions = {
  rpId: "manage.codename.example", challenge: "A".repeat(43),
  userVerification: "required" as const, timeoutMs: 120000, allowCredentialIds: ["AQID"],
};
export const registrationOptions = {
  rpId: assertionOptions.rpId, challenge: assertionOptions.challenge,
  registrationId: TARGET_ID, expiresAt, userName: "admin", userHandle: "B".repeat(42) + "A",
  userVerification: "required" as const, timeoutMs: 120000, excludeCredentialIds: ["CQoL"], algorithms: [-7, -8, -257],
};

export function cookieClient(routes: Record<string, Reply>) {
  const session = { ...sessionStatus(), expiresAt, csrfToken: "c".repeat(43) };
  const cookie = createCookieSession();
  cookie.confirm(session);
  const fake = fakeFetch(routes);
  const client = createClient({ session: cookie, fetch: fake.fetch });
  return { context: { client, session }, calls: fake.calls };
}

// Deliberately inert happy-dom inputs. Real signatures are covered by Go's
// software authenticator against the production WebAuthn verifier.
export function softwareDevice() {
  const bytes = (...value: number[]) => Uint8Array.from(value).buffer;
  const key = { id: "AQID", type: "public-key", rawId: bytes(1, 2, 3) };
  const create = vi.fn(async (_: CredentialCreationOptions) => ({
    ...key, response: { attestationObject: bytes(4, 5, 6), clientDataJSON: bytes(7, 8, 9) },
  }));
  const get = vi.fn(async (_: CredentialRequestOptions) => ({
    ...key, response: {
      clientDataJSON: bytes(7, 8, 9), authenticatorData: bytes(10, 11, 12), signature: bytes(13, 14, 15), userHandle: null,
    },
  }));
  const previous = Object.getOwnPropertyDescriptor(navigator, "credentials");
  Object.defineProperty(navigator, "credentials", { configurable: true, value: { create, get } });
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("PublicKeyCredential", class {});
  onTestFinished(() => {
    vi.unstubAllGlobals();
    if (previous) Object.defineProperty(navigator, "credentials", previous);
    else Reflect.deleteProperty(navigator, "credentials");
  });
  return { create, get };
}
