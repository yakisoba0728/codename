import { ListChecks, TriangleAlert } from "lucide-react";
import type { Operation } from "@/api/types";
import { Loading } from "@/components/Loading";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { Section } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { filterQuery } from "../sc05-operations/operations";
import { OperationTable } from "../sc05-operations/OperationTable";
import { overviewCopy } from "./copy";
import { operationTarget, type ActivityReader } from "./inventory";

/** The two operation lists can succeed independently of each other and the inventory. */
export function RecentOperations({ orgId, read }: { orgId: string; read: ActivityReader }) {
  const { t, locale, formatNumber } = useI18n();
  const copy = overviewCopy[locale];
  const activity = useApi((signal) => read(orgId, signal), [read, orgId]);
  const all = (
    <TextLink to={{ name: "operations", query: { org: orgId } }} className="text-sm">
      {t("overview.allOperations")}
    </TextLink>
  );
  if (activity.status === "loading") return <Loading />;
  if (activity.status === "error") {
    return (
      <Section icon={ListChecks} title={t("overview.recentTitle")} level={3} aside={all}>
        <ProblemCard error={activity.error} headingLevel={3} onRetry={activity.reload} />
      </Section>
    );
  }
  const { recent, recentRead, recentSample, recentFailure, failing, failingMore, failingFailure, focus } = activity.data;
  const attention = { name: "operations", query: filterQuery({ org: orgId, app: undefined, group: "attention" }) } as const;
  const sample = copy.sample(formatNumber(recentRead));
  return (
    <>
      {failingFailure ? (
        <Section icon={TriangleAlert} title={copy.focus} level={3} aside={<TextLink to={attention}>{t("operations.groupAttention")}</TextLink>}>
          <ProblemCard error={failingFailure.error} headingLevel={3} onRetry={activity.reload} />
        </Section>
      ) : failing > 0 ? (
        <Section
          icon={TriangleAlert}
          title={copy.focus}
          description={copy.focusHint}
          level={3}
          aside={
            <Link to={attention}>
              <ToneBadge tone="bad">{t("overview.failingCount", { count: formatNumber(failing) + (failingMore ? "+" : "") })}</ToneBadge>
            </Link>
          }
        >
          <ul className="divide-y">
            {focus.map(({ op, count }) => <OperationItem key={op.metadata.uid} org={orgId} op={op} count={count} />)}
          </ul>
          {failingMore ? <PartialNote><TextLink to={attention}>{copy.moreFailures}</TextLink></PartialNote> : null}
        </Section>
      ) : failingMore ? (
        <PartialNote><TextLink to={attention}>{copy.moreFailures}</TextLink></PartialNote>
      ) : null}
      {recentFailure ? (
        <Section icon={ListChecks} title={t("overview.recentTitle")} level={3} aside={all}>
          <ProblemCard error={recentFailure.error} headingLevel={3} onRetry={activity.reload} />
        </Section>
      ) : recent.length ? (
        <OperationTable
          compact
          items={recent}
          title={recentSample ? copy.sampleTitle : t("overview.recentTitle")}
          description={recentSample ? sample : t("overview.recentHint")}
          aside={all}
        />
      ) : (
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          <ListChecks className="size-4" />
          {recentSample ? <PartialNote>{sample}</PartialNote> : failing || failingMore ? null : t("overview.noRecent")}
          {all}
        </div>
      )}
    </>
  );
}

function OperationItem({ org, op, count }: { org: string; op: Operation; count: number }) {
  const { t, formatNumber } = useI18n();
  const target = operationTarget(op, org);
  const reason = op.status.problem?.code ?? op.status.reason ?? op.status.failureClass;
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3 text-sm first:pt-0 last:pb-0">
      <span className="flex items-center gap-1.5"><PhaseBadge phase={op.status.phase} /><span className="tabular-nums">{formatNumber(count)}</span></span>
      <TextLink
        to={{ name: "operation", params: { operation: op.metadata.uid }, query: { org, phase: "attention" } }}
        className="min-w-0 font-medium"
      >
        <UntrustedText text={op.metadata.name} source="operation" />
      </TextLink>
      {reason ? <Code muted className="[overflow-wrap:anywhere]">{reason}</Code> : null}
      <Time value={op.metadata.createdAt} mode="relative" className="text-xs text-muted-foreground" />
      {target ? (
        <span className="ml-auto flex flex-wrap gap-x-3 gap-y-1">
          <TextLink to={target}>
            {target.name === "server" ? t("overview.openServer") : target.name === "cluster" ? t("overview.openCluster") :
              target.name === "environment" ? t("projects.openEnv") : t("environment.openApp")}
          </TextLink>
          {target.name === "app" ? <TextLink to={{ name: "logs", params: target.params }}>{t("operation.openLogs")}</TextLink> : null}
        </span>
      ) : null}
    </li>
  );
}
