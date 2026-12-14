import { Layers } from "lucide-react";
import { cn } from "@/lib/utils";

/** The product mark: a lucide glyph on a filled tile (no custom artwork). */
export function BrandMark({ className }: { className?: string }) {
  return (
    <span
      className={cn(
        "flex aspect-square size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground",
        className,
      )}
    >
      <Layers className="size-4" />
    </span>
  );
}
