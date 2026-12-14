// SC-04 cluster detail (docs/design/05-ux.md §9): nodes, capabilities and
// conditions, with links to the member servers that are in the inventory too.
import { Boxes, Info, Waypoints } from "lucide-react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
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
import { CapabilitiesTable, ExclusionsList, NextSteps } from "./parts";
import { clusterExclusionReasons, clusterNextSteps, clusterRuntime, loadCluster } from "./servers";

export function ClusterPage({ params }: PageProps<"cluster">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const { org, cluster: clusterId } = params;
  const detail = useApi((signal) => loadCluster(client, org, clusterId, signal), [client, org, clusterId]);
  const loaded = detail.status === "ready" ? detail.data.cluster : undefined;

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.metadata.name} source="cluster" /> : t("screen.cluster")}
        badges={loaded ? <PhaseBadge phase={loaded.status.phase} /> : null}
        screen="SC-04"
        icon={Boxes}
        description={t("cluster.description")}
        back={{ to: { name: "servers", params: { org } }, label: t("screen.servers") }}
        actions={<RefreshButton onClick={detail.reload} />}
      />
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

              <Section icon={Info} title={t("cluster.overviewTitle")}>
                <Facts
                  items={[
                    [t("cluster.runtime"), <Code key="runtime">{clusterRuntime(cluster)}</Code>],
                    [t("cluster.distribution"), <Code key="distribution">{spec.distribution}</Code>],
                    [t("cluster.nodeCount"), <span key="nodes" className="tabular-nums">{formatNumber(nodes.length)}</span>],
                    [t("cluster.uid"), <Ident key="uid" value={metadata.uid} />],
                    [t("cluster.createdAt"), <Time key="created" value={metadata.createdAt} mode="both" />],
                    [
                      t("cluster.generation"),
                      <span key="generation" className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>,
                    ],
                  ]}
                />
              </Section>

              <Section icon={Waypoints} title={t("cluster.nodesTitle")} description={t("cluster.nodesHint")} count={nodes.length} flush>
                {nodes.length === 0 ? (
                  <SectionBody>
                    <SectionNote>{t("cluster.nodesNone")}</SectionNote>
                  </SectionBody>
                ) : (
                  <DataTable
                    caption={t("cluster.nodesTitle")}
                    minWidth="min-w-[36rem]"
                    columns={[
                      { label: t("cluster.colServer") },
                      { label: t("cluster.colServerPhase") },
                      { label: t("cluster.colNode") },
                      { label: t("cluster.openServer"), hidden: true },
                    ]}
                  >
                    {nodes.map((node) => {
                      const member = servers.get(node);
                      const to = member ? ({ name: "server", params: { org, server: member.metadata.uid } } as const) : undefined;
                      return (
                        <TableRow key={node}>
                          <TableCell>
                            {member && to ? (
                              <TextLink to={to} className="font-medium">
                                <UntrustedText text={member.metadata.name} source="server" />
                              </TextLink>
                            ) : (
                              <span className="text-muted-foreground">{t("cluster.notInventory")}</span>
                            )}
                          </TableCell>
                          <TableCell>{member ? <PhaseBadge phase={member.status.phase} /> : <Dash />}</TableCell>
                          <TableCell>
                            <Ident value={node} />
                          </TableCell>
                          <TableCell className="text-right">
                            {to ? <RowLink to={to}>{t("cluster.openServer")}</RowLink> : null}
                          </TableCell>
                        </TableRow>
                      );
                    })}
                  </DataTable>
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

              <ConditionsSection
                conditions={status.conditions}
                title={t("cluster.conditionsTitle")}
                none={t("server.conditionsNone")}
              />
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}
