import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/i18n/I18nProvider";

interface Props {
  label?: string;
  /** Also draw placeholder blocks in the shape of a dashboard page. */
  skeleton?: boolean;
}

/** The loading state: a spinner with text in a status region, optionally with skeleton blocks. */
export function Loading({ label, skeleton = false }: Props) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-4">
      <p role="status" aria-live="polite" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Spinner />
        {label ?? t("app.loading")}
      </p>
      {skeleton ? (
        <div aria-hidden="true" className="flex flex-col gap-4">
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <Skeleton className="h-28 rounded-xl" />
            <Skeleton className="h-28 rounded-xl" />
            <Skeleton className="h-28 rounded-xl" />
            <Skeleton className="h-28 rounded-xl" />
          </div>
          <Skeleton className="h-40 rounded-xl" />
        </div>
      ) : null}
    </div>
  );
}
