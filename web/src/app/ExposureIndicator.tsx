import { ShieldAlert, ShieldCheck } from "lucide-react";
import type { AccessStatus } from "@/api/types";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";

/**
 * Public-exposure indicator in the common frame (SEC-REQ-028, final/05 §9
 * SC-07 note for v0.2). It shows exactly getAccess().publicExposure and the
 * access profile, as text and not by color alone. Keep the `exposure` class
 * and data-public: tests and the R-6 6 browser check find it by them.
 */
export function ExposureIndicator({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  const exposed = access.publicExposure;
  const Icon = exposed ? ShieldAlert : ShieldCheck;
  return (
    <p
      className={cn(
        "exposure inline-flex h-7 shrink-0 items-center gap-1.5 rounded-full border px-2.5 text-xs whitespace-nowrap",
        exposed ? "border-warning/40 bg-warning/10 text-warning" : "border-success/30 bg-success/10 text-success",
      )}
      data-public={exposed}
    >
      <Icon className="size-3.5" />
      <span className="sr-only">{t("exposure.label")}: </span>
      <strong className="font-semibold">{exposed ? t("exposure.public") : t("exposure.private")}</strong>{" "}
      <code className="hidden font-mono text-[0.6875rem] opacity-80 sm:inline">{access.accessProfile}</code>
    </p>
  );
}
