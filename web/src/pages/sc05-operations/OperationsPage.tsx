// SC-05 operation list (docs/design/05-ux.md §9): every operation with its
// phase, kind, target and timing. `?org=` and `?app=` narrow it; the phase
// group chips are links that set `?phase=`. Each row opens the operation.
import { ChevronRight, ListChecks, RefreshCw, X } from "lucide-react";
import { useId } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import {
  elapsedMs,
  filterQuery,
  formatDuration,
  isTerminal,
  loadOperations,
  parseFilters,
  PHASE_GROUP_ORDER,
  type Operation,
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
        actions={
          <Button type="button" variant="outline" size="sm" onClick={list.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <FilterBar filters={filters} orgName={orgName} />
      <AsyncContent
        state={list}
        isEmpty={(data) => data.items.length === 0}
        empty={
          <EmptyState icon={ListChecks} command={filters.group === "all" ? "codename app deploy" : undefined}>
            {filters.group === "all" && !filters.app ? t("operations.empty") : t("operations.emptyFiltered")}
          </EmptyState>
        }
      >
        {(data) => (
          <>
            <OperationTable items={data.items} />
            {data.complete ? null : (
              <p className="text-sm text-muted-foreground">
                {t("operations.partial", { count: formatNumber(data.items.length) })}
              </p>
            )}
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
  const { t, formatNumber } = useI18n();
  const now = Date.now();
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <CardHeader className="border-b px-5 py-4 [.border-b]:pb-4">
        <CardTitle>{t("operations.tableTitle")}</CardTitle>
        <CardDescription>{t("operations.tableHint")}</CardDescription>
        <CardAction>
          <Badge variant="secondary" className="tabular-nums">
            {formatNumber(items.length)}
          </Badge>
        </CardAction>
      </CardHeader>
      <Table>
        <TableCaption className="sr-only">{t("operations.tableTitle")}</TableCaption>
        <TableHeader className="bg-muted/40">
          <TableRow className="hover:bg-transparent">
            <TableHead scope="col" className="pl-5 text-muted-foreground">
              {t("operations.colName")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("operations.colPhase")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("operations.colKind")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("operations.colTarget")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("operations.colStarted")}
            </TableHead>
            <TableHead scope="col" className="text-muted-foreground">
              {t("operations.colElapsed")}
            </TableHead>
            <TableHead scope="col" className="pr-5 text-right text-muted-foreground">
              <span className="sr-only">{t("operations.colOpen")}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((op) => (
            <OperationRow key={op.metadata.uid} op={op} now={now} />
          ))}
        </TableBody>
      </Table>
    </Card>
  );
}

function OperationRow({ op, now }: { op: Operation; now: number }) {
  const { t } = useI18n();
  const { org, project, environment } = op.metadata;
  const subject = op.spec.subjectRef;
  const running = !isTerminal(op.status.phase);
  const units = { d: t("operation.unitDay"), h: t("operation.unitHour"), m: t("operation.unitMinute"), s: t("operation.unitSecond") };
  return (
    <TableRow>
      <TableCell className="py-3 pl-5 font-medium">
        <Link
          to={{ name: "operation", params: { operation: op.metadata.uid } }}
          className="underline-offset-4 hover:underline"
        >
          <UntrustedText block={{ untrusted: true, source: "operation", text: op.metadata.name, truncated: false }} />
        </Link>
      </TableCell>
      <TableCell>
        <span className="flex flex-col items-start gap-1">
          <PhaseBadge phase={op.status.phase} />
          {running ? <span className="text-xs text-muted-foreground">{t("operations.running")}</span> : null}
        </span>
      </TableCell>
      <TableCell>
        <code className="font-mono text-xs">{op.spec.type}</code>
      </TableCell>
      <TableCell>
        <span className="flex min-w-0 flex-col gap-0.5">
          <span className="text-xs text-muted-foreground">{subject.kind}</span>
          {subject.kind === "Application" && org && project && environment ? (
            <Link
              to={{ name: "app", params: { org, project, env: environment, app: subject.uid } }}
              className="underline-offset-4 hover:underline"
            >
              <Ident value={subject.uid} />
            </Link>
          ) : (
            <Ident value={subject.uid} />
          )}
        </span>
      </TableCell>
      <TableCell className="text-muted-foreground tabular-nums">
        <Time value={op.metadata.createdAt} />
      </TableCell>
      <TableCell className="text-muted-foreground tabular-nums">{formatDuration(elapsedMs(op, now), units)}</TableCell>
      <TableCell className="pr-5 text-right">
        <Button asChild variant="ghost" size="sm">
          <Link to={{ name: "operation", params: { operation: op.metadata.uid } }}>
            {t("operations.open")}
            <ChevronRight />
          </Link>
        </Button>
      </TableCell>
    </TableRow>
  );
}
