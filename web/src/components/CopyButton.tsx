import { Check, ClipboardCopy, Copy, CopyX } from "lucide-react";
import { useId } from "react";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/i18n/I18nProvider";
import type { Locale } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import { useCopy } from "./useCopy";

const manualCopy: Record<Locale, string> = {
  ko: "자동으로 복사하지 못했습니다. 아래 내용을 선택해 직접 복사합니다.",
  en: "Couldn’t copy automatically. Select the text below and copy it manually.",
};

interface Props {
  text: string;
  /** Accessible name for the particular value being copied. */
  label?: string;
  showLabel?: boolean;
  describedBy?: string;
  className?: string;
}

/** Keep focus on the button. If clipboard access fails, offer a keyboard-selectable copy. */
export function CopyButton({ text, label, showLabel = false, describedBy, className }: Props) {
  const { t, locale } = useI18n();
  const { status, copy } = useCopy(text);
  const feedbackId = useId();
  const action = label ?? t("app.copy");
  const copied = status === "copied";
  const failed = status === "failed";
  const Icon = copied ? Check : failed ? CopyX : showLabel ? ClipboardCopy : Copy;
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        size={showLabel ? "sm" : "icon-xs"}
        onClick={copy}
        aria-busy={status === "pending"}
        aria-describedby={describedBy}
        title={copied ? t("app.copied") : action}
        className={cn(
          "shrink-0",
          showLabel && "h-auto min-h-8 max-w-full py-1 whitespace-normal",
          copied && "text-success",
          failed && "text-destructive",
          className,
        )}
      >
        {status === "pending" ? <Spinner /> : <Icon aria-hidden="true" />}
        <span className={showLabel ? undefined : "sr-only"}>{showLabel && copied ? t("app.copied") : action}</span>
      </Button>
      <span
        id={feedbackId}
        aria-live="polite"
        aria-atomic="true"
        className={failed ? "col-span-full mt-1 min-w-0 basis-full font-sans text-xs whitespace-normal text-destructive" : "sr-only"}
      >
        {failed ? manualCopy[locale] : copied ? t("app.copied") : null}
      </span>
      {failed ? (
        <textarea
          data-slot="copy-fallback"
          readOnly
          aria-label={action}
          aria-describedby={feedbackId}
          value={text}
          rows={3}
          spellCheck={false}
          onFocus={(event) => event.currentTarget.select()}
          className="col-span-full w-full min-w-0 basis-full rounded-md border bg-background p-2 font-mono text-xs text-foreground"
        />
      ) : null}
    </>
  );
}
