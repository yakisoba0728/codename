import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-03): implement from docs/design/05-ux.md §9 SC-03. Current revision, release, replicas and health, plus the placement review.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getApp, listRelease, listAssignment.
export function AppPage(_props: PageProps<"app">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.app")}
      screen="SC-03"
      spec="docs/design/05-ux.md §9 SC-03"
      operations={["getApp", "listRelease", "listAssignment"]}
    />
  );
}
