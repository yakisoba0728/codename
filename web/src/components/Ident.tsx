/** Long identifiers (UIDs, digests, origins) stay whole in the DOM; CSS shortens them visually only. */
export function Ident({ value }: { value: string | undefined }) {
  return (
    <code className="ident" title={value ?? ""}>
      {value ?? "—"}
    </code>
  );
}
