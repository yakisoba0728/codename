import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-04): implement from docs/design/05-ux.md §9 SC-04. Server and cluster lists with phase, roles and last observation.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: listServer, listCluster.
export function ServersPage(_props: PageProps<"servers">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.servers")}
      screen="SC-04"
      spec="docs/design/05-ux.md §9 SC-04"
      operations={["listServer", "listCluster"]}
    />
  );
}
