import { CircleCheck, CircleDashed, CircleMinus, CircleX, TriangleAlert, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { toneOf, type Tone } from "@/lib/phase";
import { cn } from "@/lib/utils";

export const TONE_CLASSES: Readonly<Record<Tone, string>> = {
  ok: "border-success/30 bg-success/10 text-success",
  progress: "border-info/30 bg-info/10 text-info",
  warn: "border-warning/30 bg-warning/10 text-warning",
  bad: "border-destructive/30 bg-destructive/10 text-destructive",
  neutral: "text-muted-foreground",
};

/** A shape per tone, so the state does not rest on color (final/05 §10). */
const TONE_ICONS: Readonly<Record<Tone, LucideIcon>> = {
  ok: CircleCheck,
  progress: CircleDashed,
  warn: TriangleAlert,
  bad: CircleX,
  neutral: CircleMinus,
};

/**
 * A state badge with a tone. Use PhaseBadge for an API phase; use this
 * directly for a state the screen derives (service health, stream status).
 */
export function ToneBadge({ tone, children, className }: { tone: Tone; children: ReactNode; className?: string }) {
  const Icon = TONE_ICONS[tone];
  return (
    <Badge variant="outline" data-tone={tone} className={cn("gap-1 font-medium", TONE_CLASSES[tone], className)}>
      <Icon aria-hidden="true" />
      {children}
    </Badge>
  );
}

/** The API phase as text, colored by tone. The text is the machine value and is not translated. */
export function PhaseBadge({ phase }: { phase: string }) {
  return <ToneBadge tone={toneOf(phase)}>{phase}</ToneBadge>;
}
