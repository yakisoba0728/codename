import { Check, CircleAlert, ClipboardCopy, RotateCw } from "lucide-react";
import { useId } from "react";
import { ApiError } from "@/api/errors";
import type { Problem } from "@/api/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import { Facts } from "./Facts";
import { Ident } from "./Ident";
import { useCopy } from "./useCopy";

interface Props {
  error: unknown;
  /** Shows a retry button; pass the reload() of the failed request. */
  onRetry?: () => void;
  /** Heading level of the title; use 3 inside a level-3 Section. */
  headingLevel?: 2 | 3;
}

/** ISO-8601 local time with the UTC offset, e.g. 2026-12-15T03:20:01+09:00. */
function isoWithOffset(date: Date): string {
  const pad = (n: number) => String(Math.trunc(Math.abs(n))).padStart(2, "0");
  const offset = -date.getTimezoneOffset();
  const local = new Date(date.getTime() + offset * 60_000).toISOString().slice(0, 19);
  return `${local}${offset < 0 ? "-" : "+"}${pad(offset / 60)}:${pad(offset % 60)}`;
}

/** Plain text for a support ticket. Only identifiers and the title; never detail or field values. */
function supportSummary(problem: Problem): string {
  return [
    `code: ${problem.code}`,
    `status: ${problem.status}`,
    `requestId: ${problem.requestId}`,
    `title: ${problem.title}`,
    `route: ${window.location.hash}`,
    `time: ${isoWithOffset(new Date())}`,
  ].join("\n");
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
export function ProblemCard({ error, onRetry, headingLevel = 2 }: Props) {
  const { t } = useI18n();
  const { copied, copy } = useCopy();
  const Heading = headingLevel === 3 ? "h3" : "h2";
  const SubHeading = headingLevel === 3 ? "h4" : "h3";
  const titleId = useId();
  const problem = error instanceof ApiError ? error.problem : undefined;
  const retryable = error instanceof ApiError ? error.retryable : true;
  const hasActions = Boolean(problem?.errors?.length || problem?.remedies?.length);
  return (
    <Alert variant="destructive" aria-labelledby={titleId} className="w-full border-destructive/40 px-5 py-4">
      <CircleAlert />
      <AlertTitle className="line-clamp-none">
        <Heading id={titleId}>{headline(error, t)}</Heading>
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
            <SubHeading className="text-xs text-muted-foreground">{t("problem.fields")}</SubHeading>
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
            <SubHeading className="text-xs text-muted-foreground">{t("problem.remedies")}</SubHeading>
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
        {onRetry || problem ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            {onRetry ? (
              <Button type="button" variant={retryable ? "default" : "outline"} size="sm" onClick={onRetry}>
                <RotateCw />
                {retryable ? t("app.retry") : t("problem.reload")}
              </Button>
            ) : null}
            {problem ? (
              <Button type="button" variant="ghost" size="sm" onClick={() => copy(supportSummary(problem))}>
                {copied ? <Check /> : <ClipboardCopy />}
                {copied ? t("app.copied") : t("problem.copySupport")}
              </Button>
            ) : null}
            {onRetry && !retryable ? (
              <p className="basis-full text-xs text-muted-foreground">
                {hasActions ? t("problem.reloadHintActions") : t("problem.reloadHint")}
              </p>
            ) : null}
          </div>
        ) : null}
      </div>
    </Alert>
  );
}
