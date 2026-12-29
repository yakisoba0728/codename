import type { ApiClient } from "@/api/client";
import { assertResponse, proveAction, validId } from "@/api/changes";
import type { Schemas } from "@/api/types";

export type Settings = Schemas["OIDCSettings"];
export type Change = Schemas["OIDCChange"];
export type Mapping = Schemas["OIDCBinding"];
export const mappingLimit = 64;

export async function loadSettings(client: ApiClient, signal: AbortSignal): Promise<Settings> {
  const data = await client.get("/api/v1/auth/oidc/settings", { signal });
  assertResponse(Number.isSafeInteger(data?.generation) && data.generation > 0 &&
    typeof data.currentAccount === "string" && data.currentAccount.length > 0 &&
    typeof data.issuer === "string" && typeof data.clientId === "string" &&
    typeof data.configurable === "boolean" && typeof data.available === "boolean" &&
    typeof data.passwordDisabled === "boolean" && typeof data.confidential === "boolean" &&
    Array.isArray(data.mappings) && data.mappings.length <= mappingLimit &&
    data.mappings.every((link) => validId(link?.linkId) && typeof link.account === "string" && link.account.length > 0 &&
      typeof link.active === "boolean" && typeof link.linked === "boolean") &&
    new Set(data.mappings.map((row) => row.linkId)).size === data.mappings.length);
  return data;
}

async function sha256(input: string) {
  const bytes = new TextEncoder().encode(input);
  try {
    const buffer = await crypto.subtle.digest("SHA-256", bytes);
    return Array.from(new Uint8Array(buffer), (n) => n.toString(16).padStart(2, "0")).join("");
  } finally {
    bytes.fill(0);
  }
}

// These fixed property names are ASCII and the only number is an integer.
// Sort every object by UTF-16 keys as RFC 8785 requires. Mapping order matters.
export async function settingsDigest(settings: Change) {
  const canonical = JSON.stringify(settings, (_, value: unknown) =>
    value && typeof value === "object" && !Array.isArray(value)
      ? Object.fromEntries(Object.entries(value).sort(([left], [right]) => left < right ? -1 : left > right ? 1 : 0))
      : value,
  );
  return "sha256:" + await sha256(canonical);
}

export function validMappings(mappings: Mapping[]) {
  const subjects = mappings.flatMap((m) => m.subject === undefined ? [] : [m.subject]);
  return mappings.length > 0 && mappings.length <= mappingLimit &&
    new Set(mappings.map((m) => m.account)).size === mappings.length &&
    new Set(subjects).size === subjects.length &&
    mappings.every((m) => m.account.length > 0 && !/\s/.test(m.account) &&
      (m.linkId !== undefined ? validId(m.linkId) && m.subject === undefined : /^[\x20-\x7e]{1,255}$/.test(m.subject ?? "")));
}

export function validIssuer(value: string) {
  try {
    const url = new URL(value);
    return url.protocol === "https:" && !url.username && !url.password && !url.search && !url.hash &&
      !/[?#\\]/.test(value) && (value === url.href || value === url.origin);
  } catch {
    return false;
  }
}

export async function saveSettings(
  client: ApiClient, targetRef: string, input: Change, password: string,
  replacement: string, totp: string, signal: AbortSignal,
) {
  const settings = replacement ? { ...input, clientSecretSHA256: await sha256(replacement) } : input;
  const requestDigest = await settingsDigest(settings);
  signal.throwIfAborted();
  const proof = await proveAction(client, { operation: "configureOIDC", targetRef, requestDigest }, totp, signal);
  signal.throwIfAborted();
  await client.post("/api/v1/auth/oidc/settings", {
    signal,
    headers: { "Codename-Step-Up": proof },
    body: { settings, password, ...(replacement ? { clientSecret: replacement } : {}) },
  });
}
