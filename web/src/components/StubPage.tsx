import {
  Activity,
  Construction,
  FileDiff,
  FolderKanban,
  LayoutGrid,
  ScrollText,
  Server,
  type LucideIcon,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { useI18n } from "@/i18n/I18nProvider";
import { Facts } from "./Facts";
import { PageHeader } from "./PageHeader";

const SCREEN_ICONS: Readonly<Record<string, LucideIcon>> = {
  "SC-02": FolderKanban,
  "SC-03": LayoutGrid,
  "SC-04": Server,
  "SC-05": Activity,
  "SC-06": ScrollText,
  "SC-08": FileDiff,
};

interface Props {
  title: string;
  screen: string;
  /** Where the screen is specified, e.g. "docs/design/05-ux.md §9 SC-04". */
  spec: string;
  /** operationIds the screen will call. */
  operations: readonly string[];
  icon?: LucideIcon;
}

/**
 * Placeholder for a v0.2 screen that is routed but not built yet. Replace the
 * page that renders it by following src/pages/sc01-overview (README: 화면 추가 규칙).
 */
export function StubPage({ title, screen, spec, operations, icon = SCREEN_ICONS[screen] ?? LayoutGrid }: Props) {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={title} screen={screen} icon={icon} />
      <Card aria-label={t("stub.title")} className="border-dashed">
        <CardHeader className="flex items-start gap-4">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
            <Construction className="size-5" />
          </span>
          <div className="flex flex-col gap-1.5">
            <CardTitle>
              <h2>{t("stub.title")}</h2>
            </CardTitle>
            <CardDescription>{t("stub.notImplemented")}</CardDescription>
          </div>
        </CardHeader>
        <CardContent>
          <Facts
            className="sm:grid-cols-1 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]"
            items={[
              [t("stub.spec"), <code className="font-mono font-normal">{spec}</code>],
              [
                t("stub.operations"),
                <ul className="flex flex-wrap gap-1.5">
                  {operations.map((op) => (
                    <li key={op}>
                      <Badge variant="secondary" className="font-mono font-normal">
                        {op}
                      </Badge>
                    </li>
                  ))}
                </ul>,
              ],
            ]}
          />
        </CardContent>
      </Card>
    </>
  );
}
