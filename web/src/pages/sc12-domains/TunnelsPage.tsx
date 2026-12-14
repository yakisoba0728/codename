import type { PageProps } from "@/app/page";
import { PageHeader } from "@/components/PageHeader";
import { useI18n } from "@/i18n/I18nProvider";

// Placeholder: routed, not built yet. Replace with the screen (web/README.md 「화면 추가 규칙」).
export function TunnelsPage(_props: PageProps<"tunnels">) {
  const { t } = useI18n();
  return <PageHeader title={t("screen.tunnels")} screen="SC-12" />;
}
