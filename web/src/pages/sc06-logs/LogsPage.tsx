import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-06): implement from docs/design/05-ux.md §9 SC-06. Service and time range, follow, truncation and gaps; app text only through <UntrustedText>.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getAppLogs.
export function LogsPage(_props: PageProps<"logs">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.logs")}
      screen="SC-06"
      spec="docs/design/05-ux.md §9 SC-06"
      operations={["getAppLogs"]}
    />
  );
}
