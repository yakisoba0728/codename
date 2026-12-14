import { ShieldCheck, Star } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { useI18n } from "@/i18n/I18nProvider";

/** Marks the environment named production (see isProduction). Icon and text, not color alone. */
export function ProductionBadge() {
  const { t } = useI18n();
  return (
    <Badge variant="outline" title={t("projects.productionHint")} className="border-primary/40 bg-primary/10 text-primary">
      <Star />
      {t("projects.production")}
    </Badge>
  );
}

/** EnvironmentSpec.aiPolicy.protected: changes by AI need a human's confirmation. */
export function ProtectedBadge() {
  const { t } = useI18n();
  return (
    <Badge variant="outline" title={t("projects.protectedHint")} className="text-muted-foreground">
      <ShieldCheck />
      {t("projects.protected")}
    </Badge>
  );
}
