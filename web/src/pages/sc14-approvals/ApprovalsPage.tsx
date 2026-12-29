// SC-14 approval inbox (docs/design/05-ux.md §9, §4.4–§4.5): the approval
// requests of an organization with the plan each is bound to (target,
// differences, risk, required approvals), their state and expiry. Read-only:
// approving and denying are CLI actions, so the page shows the command on the
// request's own screen. An approval is never shown as "executed"; the
// operation of the applied plan is linked instead (D-044, D-046).
import { ClipboardCheck, Inbox } from "lucide-react";
import { useId } from "react";
import type { PageProps } from "@/app/page";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash } from "@/components/Values";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import {
  countByState,
  expiryInstants,
  FILTER_ORDER,
  filterQuery,
  isSettled,
  loadApprovals,
  matchesFilter,
  parseFilter,
  planExpiresFirst,
  sortEntries,
  stateOf,
  type ApprovalEntry,
  type StateFilter,
} from "./approvals";
import { DiffCounts, RequiredKinds, RiskBadge, Target } from "./parts";
import { approvalCli } from "@/lib/cli";
import { useExpiryClock } from "@/hooks/useExpiryClock";

export function ApprovalsPage({ params, query }: PageProps<"approvals">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const org = params.org;
  const filter = parseFilter(query);
  const list = useApi((signal) => loadApprovals(client, org, signal), [client, org]);
  const now = useExpiryClock(list.status === "ready" ? expiryInstants(list.data.items) : []);

  return (
    <>
      <PageHeader
        title={t("screen.approvals")}
        screen="SC-14"
        icon={ClipboardCheck}
        description={t("approvals.description")}
        actions={<RefreshButton onClick={list.reload} />}
      />
      <AsyncContent
        state={list}
        isEmpty={(data) => data.complete && data.items.length === 0}
        empty={
          <EmptyState icon={Inbox} command={approvalCli.list(org)}>
            {t("approvals.empty")}
          </EmptyState>
        }
      >
        {(data) => {
          const rows = sortEntries(data.items, now).filter((e) => matchesFilter(stateOf(e.approval, e.plan, now), filter));
          return (
            <>
              <NextStep command={approvalCli.list(org)}>{t("approvals.nextList")}</NextStep>
              {data.complete ? null : (
                <PartialNote>{t("approvals.partial", { count: formatNumber(data.items.length) })}</PartialNote>
              )}
              <FilterBar org={org} entries={data.items} filter={filter} now={now} />
              <ApprovalTable org={org} rows={rows} filter={filter} now={now} complete={data.complete} />
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}

function FilterBar({ org, entries, filter, now }: { org: string; entries: readonly ApprovalEntry[]; filter: StateFilter; now: number }) {
  const { t, formatNumber } = useI18n();
  const labelId = useId();
  const counts = countByState(entries, now);
  return (
    <nav aria-labelledby={labelId} className="flex flex-wrap items-center gap-2">
      <span id={labelId} className="text-sm text-muted-foreground">
        {t("approvals.filterLabel")}
      </span>
      {FILTER_ORDER.map((value) => {
        const current = filter === value;
        const state = value === "all" ? undefined : STATE_BY_FILTER[value];
        const count = state ? counts[state] : entries.length;
        return (
          <Button key={value} asChild size="sm" variant={current ? "default" : "outline"} className={cn(current && "pointer-events-none")}>
            <Link to={{ name: "approvals", params: { org }, query: filterQuery(value) }} aria-current={current ? "true" : undefined}>
              {state ? t(`approvals.state.${state}`) : t("approvals.filterAll")}
              <Badge variant="secondary" className="ml-1 tabular-nums">
                {formatNumber(count)}
              </Badge>
            </Link>
          </Button>
        );
      })}
    </nav>
  );
}

const STATE_BY_FILTER = {
  pending: "Pending",
  approved: "Approved",
  denied: "Denied",
  superseded: "Superseded",
  outdated: "Outdated",
  expired: "Expired",
  consumed: "Consumed",
} as const;

function ApprovalTable({ org, rows, filter, now, complete }: {
  org: string; rows: readonly ApprovalEntry[]; filter: StateFilter; now: number; complete: boolean;
}) {
  const { t, locale } = useI18n();
  if (rows.length === 0) {
    return (
      <EmptyState icon={Inbox}>
        {complete
          ? t("approvals.emptyFiltered")
          : locale === "ko" ? "불러온 요청 중에는 이 상태가 없습니다." : "No loaded requests match this state."}
        {filter !== "all" ? (
          <> <TextLink to={{ name: "approvals", params: { org } }}>{t("approvals.filterAll")}</TextLink></>
        ) : null}
      </EmptyState>
    );
  }
  return (
    <Section icon={ClipboardCheck} title={t("approvals.tableTitle")} description={t("approvals.tableHint")} count={rows.length} flush>
      <DataTable
        caption={t("approvals.tableTitle")}
        minWidth="min-w-[64rem]"
        columns={[
          { label: t("approvals.colRequest") },
          { label: t("approvals.colState") },
          { label: t("approvals.colTarget") },
          { label: t("approvals.colDiff") },
          { label: t("approvals.colRisk") },
          { label: t("approvals.colMfa") },
          { label: t("approvals.colExpires") },
          { label: t("approvals.open"), hidden: true },
        ]}
      >
        {rows.map((entry) => (
          <ApprovalRow key={entry.approval.metadata.uid} org={org} entry={entry} now={now} filter={filter} />
        ))}
      </DataTable>
    </Section>
  );
}

function ApprovalRow({ org, entry, now, filter }: { org: string; entry: ApprovalEntry; now: number; filter: StateFilter }) {
  const { t } = useI18n();
  const { approval, plan } = entry;
  const state = stateOf(approval, plan, now);
  const to = { name: "approval", params: { org, approval: approval.metadata.uid }, query: filterQuery(filter) } as const;
  const planDeadline = plan && (state === "Outdated" || !isSettled(state)) && planExpiresFirst(entry)
    ? plan.status.expiresAt
    : undefined;
  return (
    <TableRow className={cn(isSettled(state) && "opacity-80")}>
      <TableCell className="whitespace-normal">
        <span className="flex flex-col items-start gap-1">
          <TextLink to={to} className="font-medium">
            <UntrustedText text={plan ? plan.metadata.name : approval.metadata.name} source="approval" />
          </TextLink>
          <span className="text-xs text-muted-foreground">
            {t("approval.id")} <Ident value={approval.metadata.uid} className="text-xs" />
          </span>
          <span className="text-xs text-muted-foreground">
            {t("changePlan.id")} <Ident value={approval.spec.planRef} className="text-xs" />
          </span>
        </span>
      </TableCell>
      <TableCell>
        <PhaseBadge phase={state} />
      </TableCell>
      <TableCell className="whitespace-normal">{plan ? <Target plan={plan} /> : <MissingPlan />}</TableCell>
      <TableCell>{plan ? <DiffCounts plan={plan} /> : <Dash />}</TableCell>
      <TableCell>{plan ? <RiskBadge risk={plan.status.risk} /> : <Dash />}</TableCell>
      <TableCell className="whitespace-normal">{plan ? <RequiredKinds requirements={plan.status.requiredApprovals} /> : <Dash />}</TableCell>
      <TableCell>
        {planDeadline ? <span className="mr-1 text-muted-foreground">{t("approval.plan")}</span> : null}
        <Time value={planDeadline ?? approval.status.expiresAt} mode="relative" />
      </TableCell>
      <TableCell className="text-right">
        <RowLink to={to}>{t("approvals.open")}</RowLink>
      </TableCell>
    </TableRow>
  );
}

function MissingPlan() {
  const { t } = useI18n();
  return <span className="text-muted-foreground">{t("approvals.planMissing")}</span>;
}

