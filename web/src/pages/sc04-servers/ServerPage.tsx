import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-04): implement from docs/design/05-ux.md §9 SC-04. Roles, resources, connection, data path, support tier and exclusion reasons.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getServer.
export function ServerPage(_props: PageProps<"server">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.server")}
      screen="SC-04"
      spec="docs/design/05-ux.md §9 SC-04"
      operations={["getServer"]}
    />
  );
}
