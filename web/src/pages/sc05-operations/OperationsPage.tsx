import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-05): implement from docs/design/05-ux.md §9 SC-05. Operation list; the org and app query values filter it.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: listOperations.
export function OperationsPage(_props: PageProps<"operations">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.operations")}
      screen="SC-05"
      spec="docs/design/05-ux.md §9 SC-05"
      operations={["listOperations"]}
    />
  );
}
