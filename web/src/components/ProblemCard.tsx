import { CircleAlert, RotateCw } from "lucide-react";
import { useId } from "react";
import { ApiError } from "@/api/errors";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import { Facts } from "./Facts";
import { Ident } from "./Ident";

interface Props {
  error: unknown;
  /** Shows a retry button; pass the reload() of the failed request. */
  onRetry?: () => void;
}

function headline(error: unknown, t: Translate): string {
  if (error instanceof ApiError) {
    switch (error.kind) {
      case "problem":
        return error.problem?.title ?? t("problem.unknown");
      case "network":
        return t("problem.network");
      case "protocol":
        return t("problem.protocol");
      case "request":
        return t("problem.request");
      case "http":
        return t("problem.http", { status: error.status });
    }
  }
  return t("problem.unknown");
}

/**
 * Error card (final/05 §8.2): title, detail, the stable code, HTTP status,
 * request ID and the server's remedies. Problem text comes from the server
 * and is rendered as plain text.
 */
export function ProblemCard({ error, onRetry }: Props) {
  const { t } = useI18n();
  const titleId = useId();
  const problem = error instanceof ApiError ? error.problem : undefined;
  return (
    <Alert variant="destructive" aria-labelledby={titleId} className="w-full border-destructive/40 px-5 py-4">
      <CircleAlert />
      <AlertTitle className="line-clamp-none">
        <h2 id={titleId}>{headline(error, t)}</h2>
      </AlertTitle>
      {problem?.detail ? (
        <AlertDescription>
          <p>{problem.detail}</p>
        </AlertDescription>
      ) : null}
      <div className="col-start-2 mt-3 flex flex-col gap-4 text-foreground">
        {problem ? (
          <Facts
            className="lg:grid-cols-4"
            items={[
              [t("problem.code"), <code className="font-mono">{problem.code}</code>],
              [t("problem.status"), String(problem.status)],
              [t("problem.requestId"), <Ident value={problem.requestId} />],
              [t("problem.retryable"), problem.retryable ? t("app.yes") : t("app.no")],
            ]}
          />
        ) : null}
        {problem?.errors?.length ? (
          <div className="flex flex-col gap-1.5">
            <h3 className="text-xs text-muted-foreground">{t("problem.fields")}</h3>
            <ul className="flex flex-col gap-1 text-sm">
              {problem.errors.map((issue, i) => (
                <li key={i}>
                  <code className="font-mono">{issue.path}</code> <code className="font-mono">{issue.code}</code>
                  {issue.detail ? ` — ${issue.detail}` : null}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {problem?.remedies?.length ? (
          <div className="flex flex-col gap-1.5">
            <h3 className="text-xs text-muted-foreground">{t("problem.remedies")}</h3>
            <ul className="flex flex-col gap-1 text-sm">
              {problem.remedies.map((remedy, i) => (
                <li key={i}>
                  <code className="font-mono">{remedy.action}</code>
                  {remedy.resourceRef ? (
                    <>
                      {" "}
                      <Ident value={remedy.resourceRef} />
                    </>
                  ) : null}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {onRetry ? (
          <div>
            <Button type="button" variant="outline" size="sm" onClick={onRetry}>
              <RotateCw />
              {t("app.retry")}
            </Button>
          </div>
        ) : null}
      </div>
    </Alert>
  );
}
