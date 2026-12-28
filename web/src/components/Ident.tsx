import { cn } from "@/lib/utils";

/**
 * UIDs and digests often share a long prefix. Reserve the final six ASCII
 * characters so compact cells can still distinguish them. The two pieces
 * stay contiguous for selection, assistive technology and find-in-page.
 */
export function Ident({ value, className }: { value: string | undefined; className?: string }) {
  const keepSuffix = value && value.length > 12 && /[a-z0-9]{6}$/i.test(value);
  return (
    <code
      data-slot="ident"
      className={cn("min-w-0 max-w-[min(100%,28ch)] font-mono text-[0.8125rem] select-all", className)}
      title={value}
    >
      {keepSuffix ? (
        <>
          <span>{value.slice(0, -6)}</span>
          {value.slice(-6)}
        </>
      ) : (value ?? "—")}
    </code>
  );
}
