import { toneOf } from "../lib/phase";

/** The API phase as text, colored by tone. The text is the machine value and is not translated. */
export function PhaseBadge({ phase }: { phase: string }) {
  return <span className={`badge badge--${toneOf(phase)}`}>{phase}</span>;
}
