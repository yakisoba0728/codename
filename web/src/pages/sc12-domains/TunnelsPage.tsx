// SC-12 tunnel list (docs/design/05-ux.md §9, §6.3): provider, connector state
// and last check of the organization's tunnels, with a link to each one.
import { useMemo, useState } from "react";
import { Cable, PlugZap } from "lucide-react";
import type { Collected } from "@/api/paging";
import type { Tunnel } from "@/api/types";
import type { PageProps } from "@/app/page";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { providerName } from "./parts";
import { ProviderPanel } from "./ProviderActions";
import { ConnectTunnel } from "./TunnelActions";
import { domainText } from "./domainText";
import { ListSelect, ListTools, useTablePage } from "./ListTools";
import {
  defaultTunnelFilters, isRotating, listProviderAccounts, loadTunnels, tunnelExample, tunnelIndex, visibleTunnels,
  type TunnelFilters,
} from "./tunnels";
import { domainCli } from "@/lib/cli";

export function TunnelsPage({ params }: PageProps<"tunnels">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const [filters, setFilters] = useState(defaultTunnelFilters);
  const org = params.org;
  const view = useApi((signal) => loadTunnels(client, org, signal), [client, org]);

  return (
    <>
      <PageHeader
        title={t("screen.tunnels")}
        screen="SC-12"
        icon={Cable}
        description={t("tunnels.description")}
        actions={<><ConnectTunnel orgId={org} /><RefreshButton onClick={view.reload} /></>}
      />
      <ProviderPanel orgId={org} />
      <AsyncContent
        state={view}
        isEmpty={(data) => data.complete && data.items.length === 0}
        empty={
          <EmptyState icon={PlugZap} command={domainCli.tunnelConnect(org)} example={tunnelExample}>
            {t("tunnels.empty")}
          </EmptyState>
        }
      >
        {(data) => <TunnelList org={org} data={data} filters={filters} onFilter={setFilters} />}
      </AsyncContent>
    </>
  );
}

function TunnelList({ org, data, filters, onFilter }: {
  org: string;
  data: Collected<Tunnel>;
  filters: TunnelFilters;
  onFilter: (filters: TunnelFilters) => void;
}) {
  const { client } = useAppContext();
  const { t, locale, formatNumber } = useI18n();
  const copy = domainText[locale];
  const accounts = useApi((signal) => listProviderAccounts(client, org, signal), [client, org]);
  const providers = accounts.status === "ready" ? accounts.data : undefined;
  const index = useMemo(() => tunnelIndex(data.items, new Map(providers?.items.map((a) => [a.metadata.uid, a]))), [data, providers]);
  const rows = useMemo(() => visibleTunnels(index, filters), [index, filters]);
  const page = useTablePage(rows, filters);
  return (
    <>
      <NextStep command={domainCli.tunnelConnect(org)} example={tunnelExample}>{t("tunnels.nextConnect")}</NextStep>
      {!data.complete ? <PartialNote>{t("app.partialCount", { count: formatNumber(data.items.length) })}</PartialNote> : null}
      {accounts.status === "error" || providers?.complete === false ? (
        <div className="flex flex-wrap items-center gap-2">
          <PartialNote>{copy.partialAccounts}</PartialNote>
          <Button type="button" size="sm" variant="outline" onClick={accounts.reload}>{t("app.retry")}</Button>
        </div>
      ) : null}
      <Section icon={Cable} title={t("tunnels.listTitle")} description={filters.sort === "priority" ? t("tunnels.listHint") : undefined}
        count={rows.length} flush>
        <ListTools label={copy.searchTunnel} hint={copy.searchTunnelHint} value={filters.search}
          onSearch={(search) => onFilter({ ...filters, search })} onReset={() => onFilter(defaultTunnelFilters)}>
          <ListSelect<TunnelFilters["status"]> label={t("tunnels.colPhase")} value={filters.status}
            onChange={(status) => onFilter({ ...filters, status })} options={[
              ["all", copy.all], ["active", copy.activity], ["attention", copy.attention],
              ["none", copy.noConnectors], ["unknown", copy.missingCount], ["provider", copy.providerCheck],
              ["Connected", "Connected"], ["Disconnected", "Disconnected"], ["Failed", "Failed"],
              ["Rotating", "Rotating"], ["Pending", "Pending"], ["Provisioning", "Provisioning"],
              ["Deleting", "Deleting"], ["Deleted", "Deleted"],
            ]} />
          <ListSelect<TunnelFilters["sort"]> label={copy.sort} value={filters.sort}
            onChange={(sort) => onFilter({ ...filters, sort })} options={[
              ["priority", copy.priority], ["name", t("tunnels.colName")], ["connectors", copy.connectors], ["checked", copy.checked],
            ]} />
        </ListTools>
        {rows.length === 0 ? <SectionBody><SectionNote>{copy.noResults}</SectionNote></SectionBody> : (
          <DataTable
            caption={t("tunnels.listTitle")}
            minWidth="min-w-[52rem]"
            columns={[
              { label: t("tunnels.colName") },
              { label: t("tunnels.colProvider") },
              { label: t("tunnels.colPhase") },
              { label: t("tunnels.colConnectors"), align: "right" },
              { label: t("tunnels.colGroup") },
              { label: t("tunnels.colChecked") },
              { label: t("tunnels.open"), hidden: true },
            ]}
          >
            {page.items.map(({ tunnel, account, connector, providerIssue }) => {
              const to = { name: "tunnel", params: { org, tunnel: tunnel.metadata.uid } } as const;
              return (
                <TableRow key={tunnel.metadata.uid} className={cn(tunnel.status.phase === "Deleted" && "opacity-70")}>
                  <TableCell>
                    <TextLink to={to} className="font-medium">
                      <UntrustedText text={tunnel.metadata.name} source="tunnel" />
                    </TextLink>
                  </TableCell>
                  <TableCell>
                    {account ? (
                      <>
                        {providerName(account.spec.type)}
                        <div className="text-xs text-muted-foreground">
                          <UntrustedText text={account.metadata.name} source="provider-account" />
                          {providerIssue ? <PhaseBadge phase={account.status.phase} /> : null}
                        </div>
                      </>
                    ) : (
                      <div className="text-muted-foreground">
                        {accounts.status === "loading" ? t("app.loading") : t("tunnels.providerUnknown")}
                        <div><Ident value={tunnel.spec.providerAccountRef} /></div>
                      </div>
                    )}
                  </TableCell>
                  <TableCell>
                    <span className="flex flex-wrap items-center gap-1.5">
                      <PhaseBadge phase={tunnel.status.phase} />
                      {isRotating(tunnel) ? <ToneBadge tone="progress">{t("tunnels.rotating")}</ToneBadge> : null}
                      {connector === "none" ? <ToneBadge tone="bad">{copy.noConnectors}</ToneBadge> : null}
                      {connector === "unknown" ? <ToneBadge tone="warn">{copy.missingCount}</ToneBadge> : null}
                    </span>
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {tunnel.status.connectorCount === undefined ? <Dash /> : formatNumber(tunnel.status.connectorCount)}
                  </TableCell>
                  <TableCell><Ident value={tunnel.spec.groupRef} /></TableCell>
                  <TableCell className="text-muted-foreground">
                    <Time value={tunnel.status.lastCheckedAt} mode="relative" />
                  </TableCell>
                  <TableCell className="text-right">
                    <RowLink to={to}>{t("tunnels.open")}</RowLink>
                  </TableCell>
                </TableRow>
              );
            })}
          </DataTable>
        )}
        {page.controls}
      </Section>
      {rows.some(({ tunnel }) => tunnel.status.phase === "Deleted") ? (
        <SectionNote className="text-xs">{t("tunnels.history")}</SectionNote>
      ) : null}
    </>
  );
}
