// SC-04 cluster detail (docs/design/05-ux.md §9): nodes, capabilities and
// conditions, with links to the member servers that are in the inventory too.
import { ArrowLeft, Boxes, ChevronRight, RefreshCw, Waypoints } from "lucide-react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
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
import { CapabilitiesTable, ConditionsTable, ExclusionsList, NextSteps, Note, Section } from "./parts";
import { clusterExclusionReasons, clusterNextSteps, clusterRuntime, loadCluster } from "./servers";

const HEAD = "text-muted-foreground";

export function ClusterPage({ params }: PageProps<"cluster">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const { org, cluster: clusterId } = params;
  const detail = useApi((signal) => loadCluster(client, org, clusterId, signal), [client, org, clusterId]);

  return (
    <>
      <PageHeader
        title={detail.status === "ready" ? detail.data.cluster.metadata.name : t("screen.cluster")}
        screen="SC-04"
        icon={Boxes}
        description={t("cluster.description")}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={detail.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <Button asChild variant="ghost" size="sm" className="-mt-2 self-start">
        <Link to={{ name: "servers", params: { org } }}>
          <ArrowLeft />
          {t("cluster.back")}
        </Link>
      </Button>
      <AsyncContent state={detail}>
        {({ cluster, servers }) => {
          const { status, spec, metadata } = cluster;
          const nodes = status.nodes ?? [];
          const steps = clusterNextSteps(cluster);
          return (
            <>
              <NextSteps
                label={t("cluster.nextVerify")}
                steps={steps.map((step) => ({ command: step.command, text: t("cluster.nextVerify") }))}
              />

              <Section icon={Boxes} title={t("cluster.overviewTitle")}>
                <Facts
                  items={[
                    [t("cluster.phase"), <PhaseBadge phase={status.phase} />],
                    [t("cluster.runtime"), <code className="font-mono">{clusterRuntime(cluster)}</code>],
                    [t("cluster.distribution"), <code className="font-mono">{spec.distribution}</code>],
                    [t("cluster.nodeCount"), <span className="tabular-nums">{formatNumber(nodes.length)}</span>],
                    [t("cluster.uid"), <Ident value={metadata.uid} />],
                    [t("cluster.createdAt"), <Time value={metadata.createdAt} />],
                    [t("cluster.generation"), <span className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>],
                  ]}
                />
              </Section>

              <Section icon={Waypoints} title={t("cluster.nodesTitle")} description={t("cluster.nodesHint")} count={nodes.length} flush>
                {nodes.length === 0 ? (
                  <Note flush>{t("cluster.nodesNone")}</Note>
                ) : (
                  <Table>
                    <TableCaption className="sr-only">{t("cluster.nodesTitle")}</TableCaption>
                    <TableHeader className="bg-muted/40">
                      <TableRow className="hover:bg-transparent">
                        <TableHead scope="col" className={cn("pl-5", HEAD)}>
                          {t("cluster.colNode")}
                        </TableHead>
                        <TableHead scope="col" className={HEAD}>
                          {t("cluster.colServer")}
                        </TableHead>
                        <TableHead scope="col" className={cn("pr-5", HEAD)}>
                          {t("cluster.colServerPhase")}
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {nodes.map((node) => {
                        const member = servers.get(node);
                        return (
                          <TableRow key={node}>
                            <TableCell className="py-3 pl-5">
                              <Ident value={node} />
                            </TableCell>
                            <TableCell>
                              {member ? (
                                <Button asChild variant="link" size="sm" className="h-auto p-0">
                                  <Link to={{ name: "server", params: { org, server: member.metadata.uid } }}>
                                    {member.metadata.name}
                                    <ChevronRight />
                                    <span className="sr-only">{t("cluster.openServer")}</span>
                                  </Link>
                                </Button>
                              ) : (
                                <span className="text-muted-foreground">{t("cluster.notInventory")}</span>
                              )}
                            </TableCell>
                            <TableCell className="pr-5">
                              {member ? <PhaseBadge phase={member.status.phase} /> : <span className="text-muted-foreground">—</span>}
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                )}
              </Section>

              <CapabilitiesTable
                capabilities={status.capabilities}
                title={t("cluster.supportTitle")}
                description={t("cluster.supportHint")}
                noneText={t("server.supportNone")}
              />

              <ExclusionsList
                reasons={clusterExclusionReasons(cluster)}
                title={t("cluster.exclusionsTitle")}
                description={t("cluster.exclusionsHint")}
                noneText={t("server.exclusionsNone")}
              />

              <ConditionsTable
                conditions={status.conditions}
                title={t("cluster.conditionsTitle")}
                noneText={t("server.conditionsNone")}
              />
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}
