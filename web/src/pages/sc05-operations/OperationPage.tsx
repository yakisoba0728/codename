import type { PageProps } from "../../app/page";
import { StubPage } from "../../components/StubPage";
import { useI18n } from "../../i18n/I18nProvider";

// TODO(SC-05): implement from docs/design/05-ux.md §9 SC-05. Steps, targets, current traffic, confirmed URL, failure evidence; follow progress with client.stream.
// Follow src/pages/sc01-overview: load with useApi, render with
// <AsyncContent>, add a test next to the page. Operations: getOperation, streamOperation.
export function OperationPage(_props: PageProps<"operation">) {
  const { t } = useI18n();
  return (
    <StubPage
      title={t("screen.operation")}
      screen="SC-05"
      spec="docs/design/05-ux.md §9 SC-05"
      operations={["getOperation", "streamOperation"]}
    />
  );
}
