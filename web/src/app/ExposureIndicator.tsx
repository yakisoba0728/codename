import type { AccessStatus } from "../api/types";
import { useI18n } from "../i18n/I18nProvider";

/**
 * Public-exposure indicator in the common frame (SEC-REQ-028, final/05 §9
 * SC-07 note for v0.2). It shows exactly getAccess().publicExposure and the
 * access profile, as text and not by color alone.
 */
export function ExposureIndicator({ access }: { access: AccessStatus }) {
  const { t } = useI18n();
  const exposed = access.publicExposure;
  return (
    <p className={`exposure ${exposed ? "exposure--public" : "exposure--private"}`} data-public={exposed}>
      <span className="exposure__dot" aria-hidden="true" />
      <span className="visually-hidden">{t("exposure.label")}: </span>
      <strong>{exposed ? t("exposure.public") : t("exposure.private")}</strong> <code>{access.accessProfile}</code>
    </p>
  );
}
