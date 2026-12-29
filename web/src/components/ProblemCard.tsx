import { CircleAlert, RotateCw } from "lucide-react";
import { useId, useMemo } from "react";
import { ApiError } from "@/api/errors";
import type { Problem } from "@/api/types";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useI18n, type Translate } from "@/i18n/I18nProvider";
import { isUuid } from "@/lib/cli";
import { CopyButton } from "./CopyButton";
import { Facts } from "./Facts";
import { Ident } from "./Ident";
import { TextLink } from "./TextLink";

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

/** Keep field values, query filters and detailed diagnostics out of a support ticket. */
function supportSummary(problem: Problem): string {
  return [
    `code: ${problem.code}`,
    `status: ${problem.status}`,
    `requestId: ${typeof problem.requestId === "string" ? problem.requestId : "—"}`,
    ...(isUuid(problem.operationRef) ? [`operationRef: ${problem.operationRef}`] : []),
    `title: ${problem.title}`,
    `route: ${window.location.hash.split("?", 1)[0]}`,
    `time: ${isoWithOffset(new Date())}`,
  ].join("\n");
}

function headline(error: unknown, t: Translate): string {
  if (error instanceof ApiError) {
    switch (error.kind) {
      case "problem":
        return error.problem?.title || t("problem.unknown");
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
  const Heading = headingLevel === 3 ? "h3" : "h2";
  const SubHeading = headingLevel === 3 ? "h4" : "h3";
  const titleId = useId();
  const hintId = useId();
  const requestValueId = useId();
  const problem = error instanceof ApiError ? error.problem : undefined;
  // Capture the failing route and time when the error appears, even if copied much later.
  const summary = useMemo(() => problem && supportSummary(problem), [problem]);
  const retryable = error instanceof ApiError ? error.retryable : true;
  // A malformed optional field in a problem response must not hide the
  // original error code or prevent the operator from retrying.
  const fields = Array.isArray(problem?.errors)
    ? problem.errors.filter((issue) => typeof issue?.path === "string" && typeof issue?.code === "string")
    : [];
  const remedies = Array.isArray(problem?.remedies)
    ? problem.remedies.filter((remedy) => typeof remedy?.action === "string")
    : [];
  const hasActions = fields.length > 0 || remedies.length > 0;
  return (
    <Alert variant="destructive" aria-labelledby={titleId} aria-atomic="false" className="w-full min-w-0 border-destructive/40 px-4 py-4 sm:px-5">
      <CircleAlert />
      <AlertTitle className="line-clamp-none min-w-0">
        <Heading id={titleId}>{headline(error, t)}</Heading>
      </AlertTitle>
      {typeof problem?.detail === "string" && problem.detail ? (
        <AlertDescription className="min-w-0">
          <p className="min-w-0 whitespace-pre-wrap">{problem.detail}</p>
        </AlertDescription>
      ) : null}
      <div className="col-span-full mt-3 flex min-w-0 flex-col gap-4 text-foreground sm:col-start-2">
        {problem ? (
          <Facts
            className="grid-cols-[repeat(auto-fit,minmax(min(100%,12rem),1fr))]"
            items={[
              [t("problem.code"), <code className="font-mono">{problem.code}</code>],
              [t("problem.status"), String(problem.status)],
              [
                t("problem.requestId"),
                <span className="flex min-w-0 flex-wrap items-start gap-1">
                  <span id={requestValueId} className="min-w-0 flex-1">
                    <Ident value={typeof problem.requestId === "string" ? problem.requestId : undefined} />
                  </span>
                  {isUuid(problem.requestId) ? <CopyButton text={problem.requestId} describedBy={requestValueId} /> : null}
                </span>,
              ],
              [t("problem.retryable"), problem.retryable ? t("app.yes") : t("app.no")],
              [
                t("screen.operation"),
                isUuid(problem.operationRef) ? (
                  <TextLink to={{ name: "operation", params: { operation: problem.operationRef } }}>
                    <Ident value={problem.operationRef} />
                  </TextLink>
                ) : undefined,
              ],
            ]}
          />
        ) : null}
        {fields.length > 0 ? (
          <div className="flex flex-col gap-1.5">
            <SubHeading className="text-xs text-muted-foreground">{t("problem.fields")}</SubHeading>
            <ul className="flex flex-col gap-1 text-sm">
              {fields.map((issue, i) => (
                <li key={i}>
                  <code className="font-mono">{issue.path}</code> <code className="font-mono">{issue.code}</code>
                  {typeof issue.detail === "string" && issue.detail ? ` — ${issue.detail}` : null}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {remedies.length > 0 ? (
          <div className="flex flex-col gap-1.5">
            <SubHeading className="text-xs text-muted-foreground">{t("problem.remedies")}</SubHeading>
            <ul className="flex flex-col gap-1 text-sm">
              {remedies.map((remedy, i) => (
                <li key={i}>
                  <code className="font-mono">{remedy.action}</code>
                  {typeof remedy.resourceRef === "string" && remedy.resourceRef ? (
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
              <Button
                type="button"
                variant={retryable ? "default" : "outline"}
                size="sm"
                aria-describedby={retryable ? undefined : hintId}
                onClick={onRetry}
              >
                <RotateCw />
                {retryable ? t("app.retry") : t("problem.reload")}
              </Button>
            ) : null}
            {summary ? <CopyButton text={summary} label={t("problem.copySupport")} showLabel /> : null}
            {onRetry && !retryable ? (
              <p id={hintId} className="basis-full text-xs text-muted-foreground">
                {hasActions ? t("problem.reloadHintActions") : t("problem.reloadHint")}
              </p>
            ) : null}
          </div>
        ) : null}
      </div>
    </Alert>
  );
}
