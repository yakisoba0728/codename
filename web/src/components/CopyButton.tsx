import { Check, Copy } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { useCopy } from "./useCopy";

/** An icon button that copies `text` and says so for a moment. */
export function CopyButton({ text, className }: { text: string; className?: string }) {
  const { t } = useI18n();
  const { copied, copy } = useCopy();
  return (
    <Button type="button" variant="ghost" size="icon-xs" onClick={() => copy(text)} title={t("app.copy")} className={cn("shrink-0", className)}>
      {copied ? <Check /> : <Copy />}
      <span className="sr-only">{copied ? t("app.copied") : t("app.copy")}</span>
    </Button>
  );
}
