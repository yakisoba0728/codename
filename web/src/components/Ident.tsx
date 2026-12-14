import { cn } from "@/lib/utils";

/** Long identifiers (UIDs, digests, origins) stay whole in the DOM; CSS shortens them visually only. */
export function Ident({ value, className }: { value: string | undefined; className?: string }) {
  return (
    <code
      className={cn("inline-block max-w-[28ch] truncate align-bottom font-mono text-[0.8125rem]", className)}
      title={value ?? ""}
    >
      {value ?? "—"}
    </code>
  );
}
