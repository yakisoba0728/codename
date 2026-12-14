// SC-04 server and cluster lists (docs/design/05-ux.md §9): phase, roles,
// runtime and last observation of every server and cluster of the
// organization, with links to the detail pages.
import { Boxes, Server, ServerOff } from "lucide-react";
import type { Cluster, Server as ServerResource } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, serverAddBody } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { RoleBadges } from "./parts";
import { clusterRuntime, latestCondition, loadInventory, serverRuntime, sortByPhase } from "./servers";


export function ServersPage({ params }: PageProps<"servers">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const org = params.org;
  const inventory = useApi((signal) => loadInventory(client, org, signal), [client, org]);

  return (
    <>
      <PageHeader
        title={t("screen.servers")}
        screen="SC-04"
        icon={Server}
        description={t("servers.description")}
        actions={<RefreshButton onClick={inventory.reload} />}
      />
      <AsyncContent
        state={inventory}
        isEmpty={(data) => data.servers.items.length === 0 && data.clusters.items.length === 0}
        empty={
          <EmptyState icon={ServerOff} command={cli.serverAdd({ org })} example={{ file: "server.json", body: serverAddBody() }}>
            {t("servers.emptyAll")}
          </EmptyState>
        }
      >
        {(data) => (
          <>
            <NextStep command={cli.serverAdd({ org })}>{t("servers.nextAdd")}</NextStep>
            {data.servers.complete && data.clusters.complete ? null : (
              <PartialNote>
                {t("app.partialCount", { count: formatNumber(data.servers.items.length + data.clusters.items.length) })}
              </PartialNote>
            )}
            <ServersTable org={org} servers={data.servers.items} />
            <ClustersTable org={org} clusters={data.clusters.items} />
            {[...data.servers.items, ...data.clusters.items].some((r) => r.status.phase === "Decommissioned") ? (
              <SectionNote className="text-xs">{t("servers.history")}</SectionNote>
            ) : null}
          </>
        )}
      </AsyncContent>
    </>
  );
}

function ServersTable({ org, servers }: { org: string; servers: readonly ServerResource[] }) {
  const { t } = useI18n();
  const rows = sortByPhase(servers);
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
          <SectionNote>{t("servers.emptyServers")}</SectionNote>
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
            { label: t("servers.colLastSeen") },
            { label: t("servers.openServer"), hidden: true },
          ]}
        >
          {rows.map((server) => {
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
                  <PhaseBadge phase={server.status.phase} />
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
    </Section>
  );
}

function ClustersTable({ org, clusters }: { org: string; clusters: readonly Cluster[] }) {
  const { t, formatNumber } = useI18n();
  const rows = sortByPhase(clusters);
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
          <SectionNote>{t("servers.emptyClusters")}</SectionNote>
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
          {rows.map((cluster) => {
            const condition = latestCondition(cluster.status.conditions);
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
                  {formatNumber((cluster.status.nodes ?? []).length)}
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
    </Section>
  );
}
