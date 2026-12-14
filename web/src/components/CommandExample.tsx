import { ChevronRight } from "lucide-react";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { CopyButton } from "./CopyButton";

/** A file the command reads from stdin, with a body the operator can copy as it is. */
export interface CommandExampleFile {
  /** The file name the command shows, e.g. `server.json`. */
  file: string;
  /** The body: literal text of ours (see the body builders in lib/cli.ts), never API text. */
  body: string;
}

/**
 * A collapsed example of the file a command reads. Native details/summary, so
 * it opens with the keyboard and needs no script. The body is ours, never API text.
 */
export function CommandExample({ file, body, className }: CommandExampleFile & { className?: string }) {
  const { t } = useI18n();
  const title = t("app.exampleOf", { file });
  return (
    <details className={cn("group w-full min-w-0 text-left", className)}>
      <summary className="inline-flex cursor-pointer items-center gap-1 rounded-sm text-sm font-medium text-foreground select-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
        <ChevronRight className="size-4 transition-transform group-open:rotate-90" aria-hidden="true" />
        {title}
      </summary>
      <div className="mt-2 flex min-w-0 flex-col gap-2">
        <p className="text-xs text-muted-foreground">{t("app.exampleNote")}</p>
        <div className="flex min-w-0 items-start gap-1 rounded-md border bg-muted/50 py-1 pr-1 pl-3 font-mono text-sm">
          <pre tabIndex={0} aria-label={title} className="min-w-0 flex-1 overflow-x-auto py-0.5">
            <code>{body}</code>
          </pre>
          <CopyButton text={body} />
        </div>
      </div>
    </details>
  );
}
