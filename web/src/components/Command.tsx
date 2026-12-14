import { Check, Copy } from "lucide-react";
import { Fragment, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";

/**
 * A CLI command the operator can read and copy, e.g. `codename server add`.
 * The text is always ours (a literal in the page or built from API IDs),
 * never free API text. A long command (scope flags, UUIDs) wraps inside the
 * box instead of being cut, and the copy button stays at its end. It wraps
 * between words, never after the hyphen of `--project` or `<org-id>`; only a
 * word longer than the box breaks inside.
 */
export function Command({ children, className }: { children: string; className?: string }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 1500);
    return () => clearTimeout(timer);
  }, [copied]);
  const copy = () => {
    navigator.clipboard?.writeText(children).then(
      () => setCopied(true),
      () => undefined,
    );
  };
  return (
    <div
      className={cn(
        "inline-flex max-w-full min-w-0 items-start gap-1 rounded-md border bg-muted/50 py-1 pr-1 pl-3 font-mono text-sm",
        className,
      )}
    >
      <span aria-hidden="true" className="py-0.5 text-muted-foreground select-none">
        $
      </span>
      <code className="min-w-0 py-0.5 whitespace-pre-wrap select-all">
        {children.split(" ").map((word, index) => (
          <Fragment key={index}>
            {index > 0 ? " " : null}
            <span className="inline-block max-w-full [overflow-wrap:anywhere]">{word}</span>
          </Fragment>
        ))}
      </code>
      <Button type="button" variant="ghost" size="icon-xs" onClick={copy} title={t("app.copy")} className="ml-1 shrink-0">
        {copied ? <Check /> : <Copy />}
        <span className="sr-only">{copied ? t("app.copied") : t("app.copy")}</span>
      </Button>
    </div>
  );
}
