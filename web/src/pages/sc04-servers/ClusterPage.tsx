import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-04): implement from docs/design/05-ux.md §9 SC-04. Cluster nodes, capabilities and conditions.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getCluster.
export function ClusterPage(_props: PageProps<"cluster">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.cluster")}
      screen="SC-04"
      spec="docs/design/05-ux.md §9 SC-04"
      operations={["getCluster"]}
    />
  );
}
