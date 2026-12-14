import { Badge } from "@/components/ui/badge";
import { toneOf, type Tone } from "@/lib/phase";
import { cn } from "@/lib/utils";

const TONE_CLASSES: Readonly<Record<Tone, string>> = {
  ok: "border-success/30 bg-success/10 text-success",
  progress: "border-info/30 bg-info/10 text-info",
  warn: "border-warning/30 bg-warning/10 text-warning",
  bad: "border-destructive/30 bg-destructive/10 text-destructive",
  neutral: "text-muted-foreground",
};

/** The API phase as text, colored by tone. The text is the machine value and is not translated. */
export function PhaseBadge({ phase }: { phase: string }) {
  const tone = toneOf(phase);
  return (
    <Badge variant="outline" data-tone={tone} className={cn("gap-1.5 font-medium", TONE_CLASSES[tone])}>
      <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
      {phase}
    </Badge>
  );
}
