// SC-04 server and cluster lists (docs/design/05-ux.md §9): phase, roles,
// runtime and last observation of every server and cluster of the
// organization, with links to the detail pages.
import { Boxes, ChevronRight, RefreshCw, Server, ServerOff } from "lucide-react";
import type { Cluster, Server as ServerResource } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import { Note, RoleBadges, Section } from "./parts";
import { clusterRuntime, latestCondition, loadInventory, serverRuntimes, sortByPhase } from "./servers";

const HEAD = "text-muted-foreground";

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
        actions={
          <Button type="button" variant="outline" size="sm" onClick={inventory.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <AsyncContent
        state={inventory}
        isEmpty={(data) => data.servers.items.length === 0 && data.clusters.items.length === 0}
        empty={
          <EmptyState icon={ServerOff} command="codename server add">
            {t("servers.emptyAll")}
          </EmptyState>
        }
      >
        {(data) => (
          <>
            <NextStep command="codename server add">{t("servers.nextAdd")}</NextStep>
            {data.servers.complete && data.clusters.complete ? null : (
              <p className="text-sm text-muted-foreground">
                {t("app.partialCount", { count: formatNumber(data.servers.items.length + data.clusters.items.length) })}
              </p>
            )}
            <ServersTable org={org} servers={data.servers.items} />
            <ClustersTable org={org} clusters={data.clusters.items} />
            {[...data.servers.items, ...data.clusters.items].some((r) => r.status.phase === "Decommissioned") ? (
              <p className="text-xs text-muted-foreground">{t("servers.history")}</p>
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
        <Note flush>{t("servers.emptyServers")}</Note>
      ) : (
        <Table>
          <TableCaption className="sr-only">{t("servers.serversTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className={cn("pl-5", HEAD)}>
                {t("servers.colName")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colPhase")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colRoles")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colRuntime")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colAddress")}
              </TableHead>
              <TableHead scope="col" className={cn("pr-5", HEAD)}>
                {t("servers.colLastSeen")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((server) => {
              const runtimes = serverRuntimes(server);
              return (
                <TableRow key={server.metadata.uid} className={cn(server.status.phase === "Decommissioned" && "opacity-70")}>
                  <TableCell className="py-3 pl-5 font-medium">
                    <Button asChild variant="link" size="sm" className="h-auto p-0">
                      <Link to={{ name: "server", params: { org, server: server.metadata.uid } }}>
                        {server.metadata.name}
                        <ChevronRight />
                      </Link>
                    </Button>
                  </TableCell>
                  <TableCell>
                    <PhaseBadge phase={server.status.phase} />
                  </TableCell>
                  <TableCell>
                    <RoleBadges roles={server.spec.roles} />
                  </TableCell>
                  <TableCell>
                    {runtimes.length > 0 ? (
                      <code className="font-mono text-[0.8125rem]">{runtimes.join(", ")}</code>
                    ) : (
                      <span className="text-muted-foreground">{t("servers.noRuntime")}</span>
                    )}
                  </TableCell>
                  <TableCell>
                    <Ident value={server.spec.network.privateAddress} />
                  </TableCell>
                  <TableCell className="pr-5 text-muted-foreground tabular-nums">
                    <Time value={server.status.lastSeenAt} />
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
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
        <Note flush>{t("servers.emptyClusters")}</Note>
      ) : (
        <Table>
          <TableCaption className="sr-only">{t("servers.clustersTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className={cn("pl-5", HEAD)}>
                {t("servers.colName")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colPhase")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colRuntime")}
              </TableHead>
              <TableHead scope="col" className={cn("text-right", HEAD)}>
                {t("servers.colNodes")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("servers.colCondition")}
              </TableHead>
              <TableHead scope="col" className={cn("pr-5", HEAD)}>
                {t("servers.colChanged")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((cluster) => {
              const condition = latestCondition(cluster.status.conditions);
              return (
                <TableRow key={cluster.metadata.uid} className={cn(cluster.status.phase === "Decommissioned" && "opacity-70")}>
                  <TableCell className="py-3 pl-5 font-medium">
                    <Button asChild variant="link" size="sm" className="h-auto p-0">
                      <Link to={{ name: "cluster", params: { org, cluster: cluster.metadata.uid } }}>
                        {cluster.metadata.name}
                        <ChevronRight />
                      </Link>
                    </Button>
                  </TableCell>
                  <TableCell>
                    <PhaseBadge phase={cluster.status.phase} />
                  </TableCell>
                  <TableCell className="font-mono text-[0.8125rem]">{clusterRuntime(cluster)}</TableCell>
                  <TableCell className="text-right tabular-nums">
                    {t("servers.nodeCount", { count: formatNumber((cluster.status.nodes ?? []).length) })}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {condition ? (
                      <code className="font-mono text-xs text-muted-foreground">{condition.type}</code>
                    ) : (
                      <span className="text-muted-foreground">—</span>
                    )}
                  </TableCell>
                  <TableCell className="pr-5 text-muted-foreground tabular-nums">
                    <Time value={condition?.lastTransitionTime} />
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </Section>
  );
}
