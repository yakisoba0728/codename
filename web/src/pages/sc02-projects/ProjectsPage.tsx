import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-02): implement from docs/design/05-ux.md §9 SC-02. Projects of the organization and their environments, with the production environment marked.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: listProject, listEnv.
export function ProjectsPage(_props: PageProps<"projects">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.projects")}
      screen="SC-02"
      spec="docs/design/05-ux.md §9 SC-02"
      operations={["listProject", "listEnv"]}
    />
  );
}
