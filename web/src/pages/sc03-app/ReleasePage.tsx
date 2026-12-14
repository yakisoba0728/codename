import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-03): implement from docs/design/05-ux.md §9 SC-03. One release: its targets and per-placement state.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getRelease.
export function ReleasePage(_props: PageProps<"release">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.release")}
      screen="SC-03"
      spec="docs/design/05-ux.md §9 SC-03"
      operations={["getRelease"]}
    />
  );
}
