import { TriangleAlert } from "lucide-react";
import type { AccessStatus } from "@/api/types";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { useI18n } from "@/i18n/I18nProvider";

/** Instance-wide alerts go in a banner under the top bar (final/05 §8.2). */
export function InstanceAlerts({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  const alerts: string[] = [];
  if (access.writeLockReason) alerts.push(t("alert.writeLock", { reason: access.writeLockReason }));
  if (access.recovery) alerts.push(t("alert.recovery", { cause: access.recovery.cause, stage: access.recovery.stage }));
  if (access.isolationProfile === "evaluation") alerts.push(t("alert.evaluation"));
  if (access.availableVersion && access.minSafeVersion) {
    alerts.push(t("alert.upgrade", { version: access.availableVersion, minSafe: access.minSafeVersion }));
  }
  if (alerts.length === 0) return null;
  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-2 px-4 pt-4 md:px-6 lg:px-8">
      {alerts.map((text) => (
        <Alert key={text} role="note" className="border-warning/40 bg-warning/10 [&>svg]:text-warning">
          <TriangleAlert />
          <AlertDescription className="text-foreground">{text}</AlertDescription>
        </Alert>
      ))}
    </div>
  );
}
