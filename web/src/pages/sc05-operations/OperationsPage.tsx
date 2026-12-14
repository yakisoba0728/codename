// SC-05 operation list (docs/design/05-ux.md §9): every operation with its
// phase, kind, target and timing. `?org=` and `?app=` narrow it; the phase
// group chips are links that set `?phase=`. Each row opens the operation.
import { ListChecks, X } from "lucide-react";
import { useId } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import type { Operation } from "@/api/types";
import {
  elapsedMs,
  filterQuery,
  formatDuration,
  isTerminal,
  loadOperations,
  parseFilters,
  PHASE_GROUP_ORDER,
  type OperationFilters,
  type PhaseGroup,
} from "./operations";

const GROUP_LABEL: Readonly<Record<PhaseGroup, MessageKey>> = {
  all: "operations.groupAll",
  active: "operations.groupActive",
  attention: "operations.groupAttention",
  succeeded: "operations.groupSucceeded",
  cancelled: "operations.groupCancelled",
};

export function OperationsPage({ query }: PageProps<"operations">) {
  const { client, orgs } = useAppContext();
  const { t, formatNumber } = useI18n();
  const filters = parseFilters(query);
  const unfiltered = filters.group === "all" && !filters.app;
  const list = useApi(
    (signal) => loadOperations(client, filters, signal),
    [client, filters.org, filters.app, filters.group],
  );
  const orgName = filters.org ? orgs.find((o) => o.metadata.uid === filters.org)?.metadata.name : undefined;

  return (
    <>
      <PageHeader
        title={t("screen.operations")}
        screen="SC-05"
        icon={ListChecks}
        description={t("operations.description")}
        actions={<RefreshButton onClick={list.reload} />}
      />
      <FilterBar filters={filters} orgName={orgName} />
      <AsyncContent
        state={list}
        isEmpty={(data) => data.items.length === 0}
        empty={
          <EmptyState icon={ListChecks} command={unfiltered ? cli.appDeploy(undefined, { org: filters.org }) : undefined}>
            {unfiltered ? t("operations.empty") : t("operations.emptyFiltered")}
          </EmptyState>
        }
      >
        {(data) => (
          <>
            {data.complete ? null : (
              <PartialNote>{t("operations.partial", { count: formatNumber(data.items.length) })}</PartialNote>
            )}
            <OperationTable items={data.items} />
          </>
        )}
      </AsyncContent>
    </>
  );
}

function FilterBar({ filters, orgName }: { filters: OperationFilters; orgName: string | undefined }) {
  const { t } = useI18n();
  const labelId = useId();
  return (
    <div className="flex flex-col gap-3">
      <nav aria-labelledby={labelId} className="flex flex-wrap items-center gap-2">
        <span id={labelId} className="text-sm text-muted-foreground">
          {t("operations.filterPhase")}
        </span>
        {PHASE_GROUP_ORDER.map((group) => {
          const current = filters.group === group;
          return (
            <Button
              key={group}
              asChild
              size="sm"
              variant={current ? "default" : "outline"}
              className={cn(current && "pointer-events-none")}
            >
              <Link
                to={{ name: "operations", query: filterQuery(filters, { group }) }}
                aria-current={current ? "true" : undefined}
              >
                {t(GROUP_LABEL[group])}
              </Link>
            </Button>
          );
        })}
      </nav>
      {filters.org || filters.app ? (
        <ul className="flex flex-wrap items-center gap-2" aria-label={t("operations.activeFilters")}>
          {filters.org ? (
            <li>
              <FilterChip
                label={t("operations.filterOrg")}
                value={orgName ?? filters.org}
                clear={{ name: "operations", query: filterQuery(filters, { org: undefined }) }}
              />
            </li>
          ) : null}
          {filters.app ? (
            <li>
              <FilterChip
                label={t("operations.filterApp")}
                value={filters.app}
                clear={{ name: "operations", query: filterQuery(filters, { app: undefined }) }}
              />
            </li>
          ) : null}
        </ul>
      ) : null}
    </div>
  );
}

function FilterChip({
  label,
  value,
  clear,
}: {
  label: string;
  value: string;
  clear: { name: "operations"; query: Record<string, string> };
}) {
  const { t } = useI18n();
  return (
    <Badge variant="secondary" className="gap-2 py-1 pl-2.5 pr-1 text-sm font-normal">
      <span className="text-muted-foreground">{label}</span>
      <Ident value={value} className="max-w-[20ch]" />
      <Button asChild variant="ghost" size="icon-xs" className="size-5 rounded-full">
        <Link to={clear}>
          <X />
          <span className="sr-only">{t("operations.clearFilter", { name: label })}</span>
        </Link>
      </Button>
    </Badge>
  );
}

function OperationTable({ items }: { items: readonly Operation[] }) {
  const { t } = useI18n();
  const now = Date.now();
  return (
    <Section icon={ListChecks} title={t("operations.tableTitle")} description={t("operations.tableHint")} count={items.length} flush>
      <DataTable
        caption={t("operations.tableTitle")}
        minWidth="min-w-[56rem]"
        columns={[
          { label: t("operations.colName") },
          { label: t("operations.colPhase") },
          { label: t("operations.colKind") },
          { label: t("operations.colTarget") },
          { label: t("operations.colStarted") },
          { label: t("operations.colElapsed"), align: "right" },
          { label: t("operations.open"), hidden: true },
        ]}
      >
        {items.map((op) => (
          <OperationRow key={op.metadata.uid} op={op} now={now} />
        ))}
      </DataTable>
    </Section>
  );
}

function OperationRow({ op, now }: { op: Operation; now: number }) {
  const { t } = useI18n();
  const { org, project, environment } = op.metadata;
  const subject = op.spec.subjectRef;
  const running = !isTerminal(op.status.phase);
  const units = { d: t("operation.unitDay"), h: t("operation.unitHour"), m: t("operation.unitMinute"), s: t("operation.unitSecond") };
  const to = { name: "operation", params: { operation: op.metadata.uid } } as const;
  return (
    <TableRow>
      <TableCell>
        <TextLink to={to} className="font-medium">
          <UntrustedText text={op.metadata.name} source="operation" />
        </TextLink>
      </TableCell>
      <TableCell>
        <span className="flex flex-col items-start gap-1">
          <PhaseBadge phase={op.status.phase} />
          {running ? <span className="text-xs text-muted-foreground">{t("operations.running")}</span> : null}
        </span>
      </TableCell>
      <TableCell>
        <Code>{op.spec.type}</Code>
      </TableCell>
      <TableCell>
        <span className="flex min-w-0 flex-col gap-0.5">
          <Code muted className="text-xs">
            {subject.kind}
          </Code>
          {subject.kind === "Application" && org && project && environment ? (
            <TextLink to={{ name: "app", params: { org, project, env: environment, app: subject.uid } }}>
              <Ident value={subject.uid} />
            </TextLink>
          ) : (
            <Ident value={subject.uid} />
          )}
        </span>
      </TableCell>
      <TableCell className="text-muted-foreground">
        <Time value={op.metadata.createdAt} mode="relative" />
      </TableCell>
      <TableCell className="text-right text-muted-foreground tabular-nums">{formatDuration(elapsedMs(op, now), units)}</TableCell>
      <TableCell className="text-right">
        <RowLink to={to}>{t("operations.open")}</RowLink>
      </TableCell>
    </TableRow>
  );
}
