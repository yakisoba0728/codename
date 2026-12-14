import { PageHeader } from "../../components/PageHeader";
import { useI18n } from "../../i18n/I18nProvider";
import { Link } from "../../router/Link";

export function NotFoundPage() {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={t("screen.notFound")} />
      <p>{t("notFound.body")}</p>
      <p>
        <Link to={{ name: "overview" }}>{t("notFound.home")}</Link>
      </p>
    </>
  );
}
