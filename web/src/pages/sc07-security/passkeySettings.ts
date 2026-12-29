import { actionDigest, assertResponse, proveAction, validId } from "@/api/changes";
import type { ApiClient } from "@/api/client";
import { createPasskey, PasskeyError, supportsPasskeys } from "@/api/passkeys";
import type { Schemas } from "@/api/types";

export type KeyInfo = Schemas["PasskeyInfo"];
export type Registration = { input: Schemas["PasskeyRegistrationInput"]; expiresAt: string };
export type Change = { registration: Registration } | { revoke: KeyInfo };
export const keyLimit = 8;

export function validLabel(value: string): boolean {
  return typeof value === "string" && value.trim() === value && value !== "" && Array.from(value).length <= 64 &&
    !/[\p{Cc}\p{Cf}\p{Cs}\p{Zl}\p{Zp}]/u.test(value);
}

export async function listPasskeys(client: ApiClient, signal: AbortSignal) {
  const result = await client.get("/api/v1/auth/passkeys", { signal });
  assertResponse(Array.isArray(result?.items) && result.items.length <= keyLimit &&
    result.items.every((row) => validId(row?.passkeyId) && validLabel(row.label) &&
      Number.isFinite(Date.parse(row.createdAt)) &&
      (row.lastUsedAt === undefined || Number.isFinite(Date.parse(row.lastUsedAt)))) &&
    new Set(result.items.map((row) => row.passkeyId)).size === result.items.length);
  return result.items;
}

export async function prepareRegistration(client: ApiClient, label: string, signal: AbortSignal): Promise<Registration> {
  if (!supportsPasskeys()) throw new PasskeyError("unavailable");
  if (!validLabel(label)) throw new PasskeyError("invalid");
  signal.throwIfAborted();
  const challenge = await client.post("/api/v1/auth/passkeys/registration", { body: {}, signal });
  assertResponse(validId(challenge?.registrationId));
  signal.throwIfAborted();
  return { input: await createPasskey(challenge, label, signal), expiresAt: challenge.expiresAt };
}

function ensureFresh(expiresAt: string) {
  if (!(Date.parse(expiresAt) > Date.now())) throw new PasskeyError("expired");
}

// A device cannot authorize its own enrollment or removal. A separate TOTP
// proof binds the exact request and target, without an organization scope.
export async function changePasskeys(client: ApiClient, change: Change, totp: string, signal: AbortSignal) {
  signal.throwIfAborted();
  if ("registration" in change) {
    const { input, expiresAt } = change.registration;
    ensureFresh(expiresAt);
    const { attestationObject, clientDataJSON, credentialId, label, registrationId } = input;
    assertResponse(validId(registrationId) && validLabel(label));
    const body = { attestationObject, clientDataJSON, credentialId, label, registrationId };
    const proof = await proveAction(client, {
      operation: "finishPasskeyRegistration", targetRef: registrationId, requestDigest: await actionDigest(body),
    }, totp, signal);
    ensureFresh(expiresAt);
    await client.post("/api/v1/auth/passkeys/registration/verify", {
      body, signal, headers: { "Codename-Step-Up": proof },
    });
  } else {
    const { passkeyId } = change.revoke;
    assertResponse(validId(passkeyId));
    const body = { passkeyId };
    const proof = await proveAction(client, {
      operation: "revokePasskey", targetRef: passkeyId, requestDigest: await actionDigest(body),
    }, totp, signal);
    await client.post("/api/v1/auth/passkeys/revoke", { body, signal, headers: { "Codename-Step-Up": proof } });
  }
}
