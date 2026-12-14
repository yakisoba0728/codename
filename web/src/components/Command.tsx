/** A CLI command the operator can read and copy, e.g. `codename server add`. */
export function Command({ children }: { children: string }) {
  return <code className="command">{children}</code>;
}
