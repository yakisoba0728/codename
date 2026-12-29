// Match the literal HTTPS input accepted by the CLI. The server still owns
// destination approval and all network policy decisions.
export function validDestination(raw: string, originOnly = false): boolean {
  if (!raw.startsWith("https://") || raw.length > 2048 || /[\s\\%?#]/.test(raw)) return false;
  const rest = raw.slice(8);
  const authority = rest.split("/")[0];
  const path = rest.slice(authority?.length ?? 0);
  if (!authority || authority.includes("@") || authority.endsWith(":") || (originOnly && path)) return false;
  if (path.includes("//") || path.split("/").some((part) => part === "." || part === "..")) return false;
  try {
    const url = new URL(raw);
    return Boolean(url.hostname) && !url.username && !url.password && url.port !== "0";
  } catch {
    return false;
  }
}
