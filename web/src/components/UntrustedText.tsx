import type { UntrustedBlock } from "@/api/types";

/**
 * App-supplied text (logs, build output): rendered only as a text node with
 * its source, never as markup, a link or a command (SEC-REQ-012, final/05 §8).
 */
export function UntrustedText({ block }: { block: UntrustedBlock }) {
  return (
    <span className="font-mono [overflow-wrap:anywhere] whitespace-pre-wrap" data-source={block.source}>
      {block.text}
      {block.truncated ? <span className="text-muted-foreground"> …</span> : null}
    </span>
  );
}
