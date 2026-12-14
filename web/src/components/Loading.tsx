import { useI18n } from "../i18n/I18nProvider";

export function Loading({ label }: { label?: string }) {
  const { t } = useI18n();
  return (
    <p className="loading" role="status" aria-live="polite">
      {label ?? t("app.loading")}
    </p>
  );
}
