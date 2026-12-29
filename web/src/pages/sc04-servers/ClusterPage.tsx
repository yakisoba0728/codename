// SC-04 cluster detail (docs/design/05-ux.md §9): nodes, capabilities and
// conditions. Nodes are shown as the values the cluster reports; they are not
// linked to inventory servers (the design keeps Kubernetes nodes apart from
// servers, and the real server leaves Cluster.status.nodes empty).
import { Boxes, Info, Waypoints } from "lucide-react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { RetireTarget } from "./FleetActions";
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { VerificationAction } from "@/components/VerificationAction";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, NotObserved } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { inventoryText } from "./inventoryText";
import { CapabilitiesTable, ExclusionsList, NextSteps } from "./parts";
import { clusterExclusionReasons, clusterNextSteps, clusterRuntime, loadCluster } from "./servers";

export function ClusterPage({ params }: PageProps<"cluster">) {
  const { client } = useAppContext();
  const { t, formatNumber, locale } = useI18n();
  const { org, cluster: clusterId } = params;
  const detail = useApi((signal) => loadCluster(client, org, clusterId, signal), [client, org, clusterId]);
  const loaded = detail.status === "ready" ? detail.data : undefined;

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.metadata.name} source="cluster" /> : t("screen.cluster")}
        badges={loaded ? <PhaseBadge phase={loaded.status.phase} /> : null}
        screen="SC-04"
        icon={Boxes}
        description={t("cluster.description")}
        back={{ to: { name: "servers", params: { org } }, label: t("screen.servers") }}
        actions={<>
          {loaded && loaded.metadata.uid === clusterId && loaded.metadata.org === org && loaded.status.phase !== "Decommissioned" ?
            <VerificationAction target={clusterId + ":" + loaded.metadata.generation} label={locale === "ko" ? "연결 검증" : "Check connection"}
              check={(api, signal) => api.post("/api/v1/organizations/{orgId}/clusters/{clusterId}/verify", {
                path: { orgId: org, clusterId }, body: {}, signal,
              })} /> : null}
          {loaded && loaded.metadata.uid === clusterId && loaded.metadata.org === org ? <RetireTarget target={loaded} /> : null}
          <RefreshButton onClick={detail.reload} />
        </>}
      />
      <AsyncContent state={detail}>
        {(cluster) => {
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
                {status.observedGeneration > 0 && status.observedGeneration < metadata.generation ? (
                  <SectionNote className="text-warning">{inventoryText[locale].lag}</SectionNote>
                ) : null}
                <Facts
                  items={[
                    [t("cluster.runtime"), <Code key="runtime">{clusterRuntime(cluster)}</Code>],
                    [t("cluster.distribution"), <Code key="distribution">{spec.distribution}</Code>],
                    [
                      t("cluster.nodeCount"),
                      nodes.length > 0 ? <span key="nodes" className="tabular-nums">{formatNumber(nodes.length)}</span> : <NotObserved key="nodes" />,
                    ],
                    [t("cluster.uid"), <Ident key="uid" value={metadata.uid} />],
                    [t("cluster.createdAt"), <Time key="created" value={metadata.createdAt} mode="both" />],
                    [
                      t("cluster.generation"),
                      <span key="generation" className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>,
                    ],
                  ]}
                />
              </Section>

              <Section
                icon={Waypoints}
                title={t("cluster.nodesTitle")}
                description={t("cluster.nodesHint")}
                count={nodes.length > 0 ? nodes.length : undefined}
                flush
              >
                {nodes.length === 0 ? (
                  <SectionBody>
                    <SectionNote>{t("cluster.nodesNone")}</SectionNote>
                  </SectionBody>
                ) : (
                  <DataTable caption={t("cluster.nodesTitle")} minWidth="min-w-[20rem]" columns={[{ label: t("cluster.colNode") }]}>
                    {nodes.map((node) => (
                      <TableRow key={node}>
                        <TableCell>
                          <Ident value={node} />
                        </TableCell>
                      </TableRow>
                    ))}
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
                noneText={Object.keys(status.capabilities ?? {}).length ? t("server.exclusionsNone") : t("server.supportNone")}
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
