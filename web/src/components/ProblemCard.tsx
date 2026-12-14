import { useId } from "react";
import { ApiError } from "../api/errors";
import { useI18n, type Translate } from "../i18n/I18nProvider";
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
    <section className="problem" role="alert" aria-labelledby={titleId}>
      <h2 id={titleId}>{headline(error, t)}</h2>
      {problem?.detail ? <p>{problem.detail}</p> : null}
      {problem ? (
        <Facts
          items={[
            [t("problem.code"), <code>{problem.code}</code>],
            [t("problem.status"), String(problem.status)],
            [t("problem.requestId"), <Ident value={problem.requestId} />],
            [t("problem.retryable"), problem.retryable ? t("app.yes") : t("app.no")],
          ]}
        />
      ) : null}
      {problem?.errors?.length ? (
        <>
          <h3>{t("problem.fields")}</h3>
          <ul>
            {problem.errors.map((issue, i) => (
              <li key={i}>
                <code>{issue.path}</code> <code>{issue.code}</code>
                {issue.detail ? ` — ${issue.detail}` : null}
              </li>
            ))}
          </ul>
        </>
      ) : null}
      {problem?.remedies?.length ? (
        <>
          <h3>{t("problem.remedies")}</h3>
          <ul>
            {problem.remedies.map((remedy, i) => (
              <li key={i}>
                <code>{remedy.action}</code>
                {remedy.resourceRef ? (
                  <>
                    {" "}
                    <Ident value={remedy.resourceRef} />
                  </>
                ) : null}
              </li>
            ))}
          </ul>
        </>
      ) : null}
      {onRetry ? (
        <button type="button" onClick={onRetry}>
          {t("app.retry")}
        </button>
      ) : null}
    </section>
  );
}
