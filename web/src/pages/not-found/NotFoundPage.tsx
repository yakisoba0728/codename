import { House, SearchX } from "lucide-react";
import { PageHeader } from "@/components/PageHeader";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia } from "@/components/ui/empty";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";

export function NotFoundPage() {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={t("screen.notFound")} icon={SearchX} />
      <Empty className="border bg-card/40 md:p-10">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <SearchX />
          </EmptyMedia>
          <EmptyDescription>{t("notFound.body")}</EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <Button asChild variant="outline" size="sm">
            <Link to={{ name: "overview" }}>
              <House />
              {t("notFound.home")}
            </Link>
          </Button>
        </EmptyContent>
      </Empty>
    </>
  );
}
