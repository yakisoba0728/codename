// SC-05 operation list (docs/design/05-ux.md §9): every operation with its
// phase, kind, target and timing. `?org=` and `?app=` narrow it; the phase
// group chips are links that set `?phase=`. Each row opens the operation.
import { ListChecks, X } from "lucide-react";
import { useId } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { RefreshButton } from "@/components/RefreshButton";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import {
  filterQuery,
  loadOperations,
  parseFilters,
  PHASE_GROUP_ORDER,
  type OperationFilters,
  type PhaseGroup,
} from "./operations";
import { OperationTable } from "./OperationTable";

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
            <OperationTable
              items={data.items}
              title={t("operations.tableTitle")}
              description={t("operations.tableHint")}
            />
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
