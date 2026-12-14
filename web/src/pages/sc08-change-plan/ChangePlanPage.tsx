import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-08): implement from docs/design/05-ux.md §9 SC-08. Targets, before and after, impact, risk, expiry and digest; read-only in v0.2.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getChangePlan.
export function ChangePlanPage(_props: PageProps<"changePlan">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.changePlan")}
      screen="SC-08"
      spec="docs/design/05-ux.md §9 SC-08"
      operations={["getChangePlan"]}
    />
  );
}
