import type { UntrustedBlock } from "@/api/types";
import { cn } from "@/lib/utils";

type Content = { block: UntrustedBlock } | { text: string; source: string; truncated?: boolean };

type Props = Content & {
  /**
   * Monospace for machine-like text: log lines, values, hosts, URLs, commands
   * an app declared. The default UI font suits names and messages (condition
   * messages, evidence text), which are often Korean prose.
   */
  mono?: boolean;
  /** Keep to one line and cut with an ellipsis; the whole text stays in the DOM and in the tooltip. */
  truncate?: boolean;
  className?: string;
};

/**
 * Text that an app, a user or the runtime controls (logs, build output,
 * names, condition messages): rendered only as a text node with its source,
 * never as markup, a link or a command (SEC-REQ-012, final/05 §8). Pass an
 * UntrustedBlock from the API, or `text` and `source` for a plain field.
 */
export function UntrustedText(props: Props) {
  const { mono = false, truncate = false, className } = props;
  const block: UntrustedBlock =
    "block" in props
      ? props.block
      : { untrusted: true, source: props.source, text: props.text, truncated: props.truncated ?? false };
  return (
    <span
      className={cn(
        "min-w-0 [unicode-bidi:isolate]",
        mono ? "font-mono" : "font-sans",
        truncate
          ? "inline-block max-w-full truncate align-bottom"
          : "[overflow-wrap:anywhere] whitespace-pre-wrap",
        className,
      )}
      data-source={block.source}
      title={truncate ? block.text : undefined}
    >
      {block.text}
      {block.truncated ? <span className="text-muted-foreground"> …</span> : null}
    </span>
  );
}
