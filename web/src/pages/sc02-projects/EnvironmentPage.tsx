import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-02): implement from docs/design/05-ux.md §9 SC-02. Apps and services of one environment; the empty state points at connecting a server or deploying.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getEnv, listApp.
export function EnvironmentPage(_props: PageProps<"environment">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.environment")}
      screen="SC-02"
      spec="docs/design/05-ux.md §9 SC-02"
      operations={["getEnv", "listApp"]}
    />
  );
}
