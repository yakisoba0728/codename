import type { AccessStatus } from "../api/types";
import { Icon } from "../components/Icon";
import { useI18n } from "../i18n/I18nProvider";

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
    <ul className="instance-alerts">
      {alerts.map((text) => (
        <li key={text}>
          <Icon name="alert" />
          {text}
        </li>
      ))}
    </ul>
  );
}
