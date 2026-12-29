import type { Schemas } from "./types";

// Keep the factor choice distinct from any code typed into a text field.
// Neither a device response nor a proof is stored on the session or client.
export const passkeyFactor = Symbol("passkey");
export type ActionFactor = string | typeof passkeyFactor;
export const validFactor = (value: ActionFactor) =>
  value === passkeyFactor || /^[0-9]{6}$/.test(value);

export class PasskeyError extends Error {
  constructor(readonly reason: "unavailable" | "cancelled" | "invalid" | "expired" | "duplicate") {
    super("Passkey ceremony did not complete");
  }
}

export function isPasskeyOrigin(origin: string): boolean {
  return typeof window !== "undefined" && window.isSecureContext && window.location.protocol === "https:" &&
    origin === window.location.origin && !/^[\d.]+$|:|\.$/.test(window.location.hostname);
}

export function supportsPasskeys(): boolean {
  return typeof window !== "undefined" && isPasskeyOrigin(window.location.origin) &&
    typeof window.PublicKeyCredential === "function" &&
    typeof navigator.credentials?.get === "function" && typeof navigator.credentials?.create === "function";
}

type Creation = Schemas["PasskeyRegistrationChallenge"];
type Request = Schemas["PasskeyRequestOptions"];

function check(valid: boolean): asserts valid {
  if (!valid) throw new PasskeyError("invalid");
}

function encode(value: ArrayBuffer, limit: number) {
  check(value instanceof ArrayBuffer && value.byteLength > 0 && value.byteLength <= limit);
  let bytes = "";
  for (const n of new Uint8Array(value)) bytes += String.fromCharCode(n);
  return btoa(bytes).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
}

function decode(value: string, limit: number, exact?: number): ArrayBuffer {
  check(typeof value === "string" && value.length <= Math.ceil(limit * 4 / 3) && /^[A-Za-z0-9_-]+$/.test(value));
  let raw: string;
  try {
    raw = atob(value.replaceAll("-", "+").replaceAll("_", "/"));
  } catch {
    throw new PasskeyError("invalid");
  }
  const bytes = Uint8Array.from(raw, (c) => c.charCodeAt(0));
  check(encode(bytes.buffer, limit) === value && (exact === undefined || bytes.length === exact));
  return bytes.buffer;
}

function descriptors(ids: readonly string[]): PublicKeyCredentialDescriptor[] {
  check(Array.isArray(ids) && ids.length <= 8 && new Set(ids).size === ids.length);
  return ids.map((id) => ({ type: "public-key", id: decode(id, 1023) }));
}

function optionsFor(options: Creation | Request, expiresAt: string) {
  if (!supportsPasskeys()) throw new PasskeyError("unavailable");
  check(options?.rpId === window.location.hostname && options.userVerification === "required" &&
    Number.isSafeInteger(options.timeoutMs) && options.timeoutMs > 0 && options.timeoutMs <= 120000);
  const remaining = Date.parse(expiresAt) - Date.now();
  if (!(remaining > 0)) throw new PasskeyError("expired");
  return { challenge: decode(options.challenge, 32, 32), timeout: Math.min(remaining, options.timeoutMs) };
}

async function promptForKey(run: () => Promise<Credential | null>, expiresAt: string, signal: AbortSignal) {
  signal.throwIfAborted();
  let credential: Credential | null;
  try {
    credential = await run();
  } catch (error) {
    signal.throwIfAborted();
    const name = error instanceof DOMException ? error.name : "";
    if (name === "InvalidStateError") throw new PasskeyError("duplicate");
    if (name === "NotAllowedError" || name === "AbortError") throw new PasskeyError("cancelled");
    throw new PasskeyError("unavailable");
  }
  signal.throwIfAborted();
  if (!(Date.parse(expiresAt) > Date.now())) throw new PasskeyError("expired");
  if (credential === null) throw new PasskeyError("cancelled");
  check(credential.type === "public-key" && "response" in credential && "rawId" in credential);
  const key = credential as PublicKeyCredential;
  check(encode(key.rawId, 1023) === key.id && Boolean(key.response));
  return key;
}

export async function createPasskey(options: Creation, label: string, signal: AbortSignal):
Promise<Schemas["PasskeyRegistrationInput"]> {
  const base = optionsFor(options, options.expiresAt);
  check(Array.isArray(options.algorithms) && options.algorithms.length > 0 && options.algorithms.length <= 3 &&
    options.algorithms.every((alg) => [-8, -7, -257].includes(alg)) &&
    typeof options.userName === "string" && options.userName.length > 0);
  const publicKey: PublicKeyCredentialCreationOptions = {
    ...base,
    rp: { id: options.rpId, name: "Codename" },
    user: { id: decode(options.userHandle, 32, 32), name: options.userName, displayName: options.userName },
    pubKeyCredParams: options.algorithms.map((alg) => ({ type: "public-key", alg })),
    authenticatorSelection: { userVerification: "required", residentKey: "preferred" },
    attestation: "none",
    excludeCredentials: descriptors(options.excludeCredentialIds),
  };
  const key = await promptForKey(() => navigator.credentials.create({ publicKey, signal }), options.expiresAt, signal);
  check(!options.excludeCredentialIds.includes(key.id));
  const response = key.response as AuthenticatorAttestationResponse;
  // Lexical order matches the server's RFC 8785 registration digest.
  return {
    attestationObject: encode(response.attestationObject, 24576),
    clientDataJSON: encode(response.clientDataJSON, 6144),
    credentialId: key.id,
    label,
    registrationId: options.registrationId,
  };
}

export async function requestPasskey(options: Request, expiresAt: string, signal: AbortSignal):
Promise<Schemas["PasskeyAssertion"]> {
  const publicKey: PublicKeyCredentialRequestOptions = {
    ...optionsFor(options, expiresAt), rpId: options.rpId, userVerification: "required",
    allowCredentials: descriptors(options.allowCredentialIds),
  };
  check(options.allowCredentialIds.length > 0);
  const key = await promptForKey(() => navigator.credentials.get({ publicKey, signal }), expiresAt, signal);
  check(options.allowCredentialIds.includes(key.id));
  const response = key.response as AuthenticatorAssertionResponse;
  const userHandle = response.userHandle == null ? undefined : encode(response.userHandle, 32);
  check(userHandle === undefined || userHandle.length === 43);
  return {
    credentialId: key.id,
    clientDataJSON: encode(response.clientDataJSON, 6144),
    authenticatorData: encode(response.authenticatorData, 3072),
    signature: encode(response.signature, 1536),
    ...(userHandle ? { userHandle } : {}),
  };
}
