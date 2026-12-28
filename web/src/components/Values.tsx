// Small renderers for values inside facts and table cells, so the same kind
// of value looks the same on every screen.
import { CircleCheck, CircleMinus } from "lucide-react";
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";

/** A machine value shown as the API returns it: kind, role, runtime, reason, capability key, exit code. */
export function Code({ children, muted = false, className }: { children: ReactNode; muted?: boolean; className?: string }) {
  return (
    <code data-slot="machine-value" className={cn("font-mono text-[0.8125rem]", muted && "text-muted-foreground", className)}>
      {children}
    </code>
  );
}

/** A value that is absent. */
export function Dash() {
  return <span className="text-muted-foreground">—</span>;
}

/** A value the platform has not observed (not the same as a value that is empty or false). */
export function NotObserved() {
  const { t } = useI18n();
  return <span className="text-muted-foreground">{t("app.notObserved")}</span>;
}

/** A yes/no value with an icon, so the answer does not rely on color. Undefined is shown as absent. */
export function YesNo({ value, yes, no }: { value: boolean | undefined; yes?: string; no?: string }) {
  const { t } = useI18n();
  if (value === undefined) return <Dash />;
  const Icon = value ? CircleCheck : CircleMinus;
  return (
    <span className={cn("inline-flex items-center gap-1.5", value ? "text-success" : "text-warning")}>
      <Icon className="size-4 shrink-0" />
      {value ? (yes ?? t("app.yes")) : (no ?? t("app.no"))}
    </span>
  );
}
