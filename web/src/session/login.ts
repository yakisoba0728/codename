// Keep validation independent of React. Only the error key goes into view
// state, never a password, TOTP, recovery code or copy of a request body.
export function passwordIssue(account: string, password: string): "account" | "password" | undefined {
  const name = account.trim();
  if (!name || Array.from(name).length > 254) return "account";
  // Whitespace is significant in a password.
  if (!password || Array.from(password).length > 1024) return "password";
  return undefined;
}

type FactorResult =
  | { issue: "both" | "missing" | "totp" | "recovery" }
  | { factor: { totp: string } | { recoveryCode: string } };

export function readFactor(totp: string, recoveryCode: string): FactorResult {
  const code = totp.replace(/\s/g, "");
  const recovery = recoveryCode.trim();
  if (code && recovery) return { issue: "both" };
  if (!code && !recovery) return { issue: "missing" };
  if (code) {
    if (!/^[0-9]{6}$/.test(code)) return { issue: "totp" };
    return { factor: { totp: code } };
  }
  const length = Array.from(recovery).length;
  if (length < 16 || length > 128) return { issue: "recovery" };
  return { factor: { recoveryCode: recovery } };
}

// The server issues a five-minute challenge. If the device clock disagrees
// at receipt, don't lock the user out or retain the challenge indefinitely.
// The server remains authoritative for expiry.
export function challengeWindow(expiresAt: string, receivedAt: number) {
  const expiry = Date.parse(expiresAt);
  const limit = receivedAt + 5 * 60_000;
  const clockMismatch = !Number.isFinite(expiry) || expiry <= receivedAt || expiry > limit + 1000;
  return { deadline: clockMismatch ? limit : Math.min(expiry, limit), clockMismatch };
}
