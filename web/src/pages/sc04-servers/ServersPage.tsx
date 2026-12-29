// SC-04 server and cluster lists (docs/design/05-ux.md §9): phase, roles,
// runtime and last observation of every server and cluster of the
// organization, with links to the detail pages.
import { useMemo, useState } from "react";
import { ConnectCluster, CreateGroup, ServerPlanButton } from "./FleetActions";
import { Boxes, Server, ServerOff } from "lucide-react";
import type { Cluster, Server as ServerResource } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { Loading } from "@/components/Loading";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, NotObserved } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, serverAddBody } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { RoleBadges, useInventoryRows } from "./parts";
import { EnrollmentPanel } from "./EnrollmentPanel";
import { inventoryText } from "./inventoryText";
import {
  clusterRuntime, filterInventory, formatBytes, formatMillicores, initialInventoryFilters, inventoryIndex,
  loadClusters, loadServers, serverRuntime, type InventoryFilters,
} from "./servers";

const selectClass = "h-9 min-w-0 rounded-md border border-input bg-background px-2.5 text-sm focus-visible:ring-2 focus-visible:ring-ring";
const example = { file: "server.json", body: serverAddBody() };

export function ServersPage({ params: { org } }: PageProps<"servers">) {
  const { client } = useAppContext();
  const { t, formatNumber, locale } = useI18n();
  const copy = inventoryText[locale];
  const servers = useApi((signal) => loadServers(client, org, signal), [client, org]);
  const clusters = useApi((signal) => loadClusters(client, org, signal), [client, org]);
  const [filters, setFilters] = useState(initialInventoryFilters);
  const serverList = servers.status === "ready" ? servers.data : undefined;
  const clusterList = clusters.status === "ready" ? clusters.data : undefined;
  const empty = serverList?.complete && clusterList?.complete && !serverList.items.length && !clusterList.items.length;
  const partial = serverList?.complete === false || clusterList?.complete === false;
  const total = (serverList?.items.length ?? 0) + (clusterList?.items.length ?? 0);
  const history = serverList?.items.some((s) => s.status.phase === "Decommissioned")
    || clusterList?.items.some((c) => c.status.phase === "Decommissioned");
  return (
    <>
      <PageHeader
        title={t("screen.servers")}
        screen="SC-04"
        icon={Server}
        description={t("servers.description")}
        actions={<>
          <ServerPlanButton orgId={org} />
          <ConnectCluster orgId={org} />
          {total > 0 ? <CreateGroup orgId={org} servers={serverList?.items ?? []} clusters={clusterList?.items ?? []} /> : null}
          <RefreshButton onClick={() => { servers.reload(); clusters.reload(); }} />
        </>}
      />
      {empty ? (
        <EmptyState icon={ServerOff} command={cli.serverAdd({ org })} example={example}>
          {t("servers.emptyAll")}
        </EmptyState>
      ) : (
        <>
          <NextStep command={cli.serverAdd({ org })} example={example}>{t("servers.nextAdd")}</NextStep>
          {partial ? <PartialNote>{t("app.partialCount", { count: formatNumber(total) })}</PartialNote> : null}
          {total > 0 ? (
            <div className="flex flex-wrap gap-2" role="search" aria-label={copy.search}>
              <Input className="min-w-0 basis-64 flex-1" type="search" autoComplete="off" aria-label={copy.search}
                placeholder={copy.searchHint} value={filters.search} onChange={(e) => setFilters({ ...filters, search: e.currentTarget.value })} />
              <select className={selectClass} aria-label={t("servers.colPhase")} value={filters.phase}
                onChange={(e) => setFilters({ ...filters, phase: e.currentTarget.value })}>
                <option value="">{copy.allPhases}</option>
                <option value="attention">{copy.attention}</option>
                <option value="missing">{copy.missing}</option>
                {["Lost", "Degraded", "Diverged", "Unknown", "Pending", "Progressing", "Reconciled", "Ready", "Decommissioned"].map((phase) =>
                  <option key={phase} value={phase}>{phase}</option>)}
              </select>
              <select className={selectClass} aria-label={t("servers.colRoles")} value={filters.role}
                onChange={(e) => setFilters({ ...filters, role: e.currentTarget.value })}>
                <option value="">{copy.allRoles}</option>
                {["workload", "edge", "builder", "cluster-connector"].map((role) => <option key={role}>{role}</option>)}
              </select>
              <select className={selectClass} aria-label={copy.sort} value={filters.sort}
                onChange={(e) => setFilters({ ...filters, sort: e.currentTarget.value as InventoryFilters["sort"] })}>
                <option value="phase">{copy.priority}</option>
                <option value="name">{t("servers.colName")}</option>
                <option value="oldest">{copy.oldest}</option>
                <option value="cpuMillicores">{copy.cpu}</option>
                <option value="memoryBytes">{copy.memory}</option>
                <option value="diskBytes">{copy.disk}</option>
              </select>
              <Button variant="outline" type="button" onClick={() => setFilters(initialInventoryFilters)}>{copy.reset}</Button>
            </div>
          ) : null}
          {servers.status === "loading" ? <Loading /> : servers.status === "error" ? (
            <Section title={t("servers.serversTitle")} icon={Server}>
              <ProblemCard error={servers.error} onRetry={servers.reload} headingLevel={3} />
            </Section>
          ) : <ServersTable org={org} servers={servers.data.items} filters={filters} />}
          {clusters.status === "loading" ? (servers.status === "loading" ? null : <Loading />) : clusters.status === "error" ? (
            <Section title={t("servers.clustersTitle")} icon={Boxes}>
              <ProblemCard error={clusters.error} onRetry={clusters.reload} headingLevel={3} />
            </Section>
          ) : !filters.role && filters.phase !== "missing" ? (
            <ClustersTable org={org} clusters={clusters.data.items} filters={filters} />
          ) : null}
          {history ? <SectionNote className="text-xs">{t("servers.history")}</SectionNote> : null}
        </>
      )}
      <EnrollmentPanel org={org} servers={serverList?.items ?? []} clusters={clusterList?.items ?? []} />
    </>
  );
}

function ServersTable({ org, servers, filters }: { org: string; servers: readonly ServerResource[]; filters: InventoryFilters }) {
  const { t, locale } = useI18n();
  const copy = inventoryText[locale];
  const indexed = useMemo(() => inventoryIndex(servers), [servers]);
  const rows = useMemo(() => filterInventory(indexed, filters), [indexed, filters]);
  const { visible, more } = useInventoryRows(rows, filters);
  return (
    <Section
      icon={Server}
      title={t("servers.serversTitle")}
      description={t("servers.serversHint")}
      count={rows.length}
      flush
    >
      {rows.length === 0 ? (
        <SectionBody>
          <SectionNote>{servers.length ? copy.noResults : t("servers.emptyServers")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("servers.serversTitle")}
          minWidth="min-w-[52rem]"
          columns={[
            { label: t("servers.colName") },
            { label: t("servers.colPhase") },
            { label: t("servers.colRoles") },
            { label: t("servers.colRuntime") },
            { label: t("servers.colAddress") },
            { label: copy.reports },
            { label: t("servers.colLastSeen") },
            { label: t("servers.openServer"), hidden: true },
          ]}
        >
          {visible.map(({ resource: server }) => {
            const metrics = server.status.metrics;
            const runtime = serverRuntime(server);
            const to = { name: "server", params: { org, server: server.metadata.uid } } as const;
            return (
              <TableRow key={server.metadata.uid} className={cn(server.status.phase === "Decommissioned" && "opacity-70")}>
                <TableCell>
                  <TextLink to={to} className="font-medium">
                    <UntrustedText text={server.metadata.name} source="server" />
                  </TextLink>
                </TableCell>
                <TableCell>
                  <div className="flex flex-col items-start gap-1">
                    <PhaseBadge phase={server.status.phase} />
                    {server.status.dataReachable === false ? <ToneBadge tone="bad">{copy.unreachable}</ToneBadge> : null}
                    {server.status.conditions.some((c) => c.type === "Schedulable" && c.status === "False")
                      ? <ToneBadge tone="warn">{copy.blocked}</ToneBadge> : null}
                  </div>
                </TableCell>
                <TableCell>
                  <RoleBadges roles={server.spec.roles} />
                </TableCell>
                <TableCell>
                  {runtime ? <Code>{runtime}</Code> : <Dash />}
                </TableCell>
                <TableCell>
                  <Ident value={server.spec.network.privateAddress} />
                </TableCell>
                <TableCell className="tabular-nums">
                  {metrics ? (
                    <>
                      <Code>{[
                        metrics.cpuMillicores === undefined ? "—" : formatMillicores(metrics.cpuMillicores),
                        metrics.memoryBytes === undefined ? "—" : formatBytes(metrics.memoryBytes),
                        metrics.diskBytes === undefined ? "—" : formatBytes(metrics.diskBytes),
                      ].join(" · ")}</Code>
                      <div className="text-xs text-muted-foreground">
                        {t("server.observedAt")} <Time value={metrics.observedAt} mode="relative" />
                      </div>
                    </>
                  ) : <NotObserved />}
                </TableCell>
                <TableCell className="text-muted-foreground">
                  <Time value={server.status.lastSeenAt} mode="relative" />
                </TableCell>
                <TableCell className="text-right">
                  <RowLink to={to}>{t("servers.openServer")}</RowLink>
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
      {more}
    </Section>
  );
}

function ClustersTable({ org, clusters, filters }: { org: string; clusters: readonly Cluster[]; filters: InventoryFilters }) {
  const { t, formatNumber, locale } = useI18n();
  const indexed = useMemo(() => inventoryIndex(clusters), [clusters]);
  const rows = useMemo(() => filterInventory(indexed, filters), [indexed, filters]);
  const { visible, more } = useInventoryRows(rows, filters);
  return (
    <Section
      icon={Boxes}
      title={t("servers.clustersTitle")}
      description={t("servers.clustersHint")}
      count={rows.length}
      flush
    >
      {rows.length === 0 ? (
        <SectionBody>
          <SectionNote>{clusters.length ? inventoryText[locale].noResults : t("servers.emptyClusters")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("servers.clustersTitle")}
          minWidth="min-w-[52rem]"
          columns={[
            { label: t("servers.colName") },
            { label: t("servers.colPhase") },
            { label: t("servers.colRuntime") },
            { label: t("servers.colNodes"), align: "right" },
            { label: t("servers.colCondition") },
            { label: t("servers.colChanged") },
            { label: t("servers.openCluster"), hidden: true },
          ]}
        >
          {visible.map(({ resource: cluster, condition }) => {
            const to = { name: "cluster", params: { org, cluster: cluster.metadata.uid } } as const;
            return (
              <TableRow key={cluster.metadata.uid} className={cn(cluster.status.phase === "Decommissioned" && "opacity-70")}>
                <TableCell>
                  <TextLink to={to} className="font-medium">
                    <UntrustedText text={cluster.metadata.name} source="cluster" />
                  </TextLink>
                </TableCell>
                <TableCell>
                  <PhaseBadge phase={cluster.status.phase} />
                </TableCell>
                <TableCell>
                  <Code>{clusterRuntime(cluster)}</Code>
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {cluster.status.nodes?.length ? formatNumber(cluster.status.nodes.length) : <NotObserved />}
                </TableCell>
                <TableCell>{condition ? <Code muted>{`${condition.type}=${condition.status}`}</Code> : <Dash />}</TableCell>
                <TableCell className="text-muted-foreground">
                  <Time value={condition?.lastTransitionTime} mode="relative" />
                </TableCell>
                <TableCell className="text-right">
                  <RowLink to={to}>{t("servers.openCluster")}</RowLink>
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
      {more}
    </Section>
  );
}
