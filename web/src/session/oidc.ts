import type { Schemas } from "@/api/types";

// Only the opaque code and anti-CSRF state are carried across the initial
// session check. Nothing from the provider becomes router state or markup.
let pending: Schemas["OIDCCallbackInput"] | "invalid" | undefined;
let expiry: ReturnType<typeof setTimeout> | undefined;
let deadline = 0;
const random = /^[A-Za-z0-9_-]{43}$/;

function clearReturn() {
  clearTimeout(expiry);
  expiry = undefined;
  pending = undefined;
  deadline = 0;
}

export function captureOIDCReturn(location: Pick<Location, "search" | "pathname">, history: Pick<History, "replaceState">) {
  if (location.pathname !== "/") return;
  const params = new URLSearchParams(location.search);
  if (!params.has("code") && !params.has("error") && !params.has("state")) return;
  history.replaceState(null, "", "/#/login");
  clearReturn();
  // A user may leave the page open without continuing. Also check the clock
  // when consuming the result because background timers can be suspended.
  const lifetime = 5 * 60_000;
  deadline = Date.now() + lifetime;
  expiry = setTimeout(clearReturn, lifetime);
  const code = params.get("code");
  const state = params.get("state");
  const issuer = params.get("iss");
  pending = "invalid";
  if (
    params.has("error") || !code || code.length > 4096 || !state || !random.test(state) ||
    (issuer !== null && (!issuer || issuer.length > 1024)) ||
    ["state", "code", "iss"].some((name) => params.getAll(name).length > 1)
  ) return;
  pending = { code, state, ...(issuer === null ? {} : { issuer }) };
}

export function hasOIDCReturn() {
  if (pending !== undefined && Date.now() >= deadline) clearReturn();
  return pending !== undefined;
}

export function takeOIDCReturn() {
  const input = hasOIDCReturn() ? pending : undefined;
  clearReturn();
  return input === "invalid" ? undefined : input;
}

// A server-supplied address must point to the configured issuer's HTTPS
// origin and return to this exact console. The callback never picks a target.
export function authorizationAddress(redirect: Schemas["OIDCRedirect"], origin: string): string {
  const issuer = new URL(redirect.issuer);
  const address = new URL(redirect.authorizationUrl);
  const q = address.searchParams;
  if (
    issuer.protocol !== "https:" || issuer.username || issuer.password || issuer.search || issuer.hash ||
    address.origin !== issuer.origin || address.username || address.password || address.hash ||
    q.get("redirect_uri") !== origin + "/" || q.get("response_type") !== "code" || q.get("scope") !== "openid" ||
    q.get("code_challenge_method") !== "S256" || q.has("code_verifier") || q.has("client_secret") ||
    ["state", "nonce", "code_challenge"].some((name) => !random.test(q.get(name) ?? "")) ||
    [...q.keys()].some((name) => q.getAll(name).length !== 1)
  ) throw new Error("Invalid OIDC authorization address");
  return address.toString();
}
