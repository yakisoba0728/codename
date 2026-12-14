import { RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";

/** The page action that loads the screen's data again (pass the reload() of its request). */
export function RefreshButton({ onClick }: { onClick: () => void }) {
  const { t } = useI18n();
  return (
    <Button type="button" variant="outline" size="sm" onClick={onClick}>
      <RefreshCw />
      {t("app.refresh")}
    </Button>
  );
}
