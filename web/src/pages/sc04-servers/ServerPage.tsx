// SC-04 server detail (docs/design/05-ux.md §9): roles, resources, connection,
// data path, support tier, why the server is left out of placement, and its
// conditions. A server that needs attention gets the CLI commands to look
// further; the web UI changes nothing.
import { ArrowLeft, Cable, Cpu, Network, RefreshCw, Server, Tags } from "lucide-react";
import type { UntrustedBlock } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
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
import type { MessageKey } from "@/i18n/messages";
import { CapabilitiesTable, ConditionsTable, ExclusionsList, NextSteps, Note, RoleBadges, Section, YesNo } from "./parts";
import {
  exclusionReasons,
  formatBytes,
  formatMillicores,
  loadServer,
  serverNextSteps,
  serverRuntimes,
  type NextCommand,
} from "./servers";

const NEXT_TEXT: Readonly<Record<NextCommand["purpose"], MessageKey>> = {
  inspect: "server.nextInspect",
  doctor: "server.nextDoctor",
  readd: "server.nextReadd",
  verify: "cluster.nextVerify",
};

export function ServerPage({ params }: PageProps<"server">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const { org, server: serverId } = params;
  const detail = useApi((signal) => loadServer(client, org, serverId, signal), [client, org, serverId]);

  return (
    <>
      <PageHeader
        title={detail.status === "ready" ? detail.data.server.metadata.name : t("screen.server")}
        screen="SC-04"
        icon={Server}
        description={t("server.description")}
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
          {t("server.back")}
        </Link>
      </Button>
      <AsyncContent state={detail}>
        {({ server, cluster }) => {
          const { status, spec, metadata } = server;
          const runtimes = serverRuntimes(server);
          const steps = serverNextSteps(server);
          const metrics = status.metrics;
          const labels = Object.entries(metadata.labels ?? {});
          const annotations = Object.entries(metadata.annotations ?? {});
          return (
            <>
              <NextSteps
                label={t("server.nextTitle")}
                steps={steps.map((step) => ({ command: step.command, text: t(NEXT_TEXT[step.purpose]) }))}
              />

              <Section icon={Server} title={t("server.overviewTitle")} description={t("server.rolesHint")}>
                <Facts
                  items={[
                    [t("server.phase"), <PhaseBadge phase={status.phase} />],
                    [t("server.roles"), <RoleBadges roles={spec.roles} />],
                    [
                      t("server.runtime"),
                      runtimes.length > 0 ? (
                        <code className="font-mono">{runtimes.join(", ")}</code>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      ),
                    ],
                    [t("server.architecture"), status.architecture ? <code className="font-mono">{status.architecture}</code> : "—"],
                    [t("server.lastSeen"), <Time value={status.lastSeenAt} />],
                    [
                      t("server.cluster"),
                      cluster ? (
                        <Link
                          to={{ name: "cluster", params: { org, cluster: cluster.metadata.uid } }}
                          className="underline-offset-4 hover:underline"
                        >
                          {cluster.metadata.name}
                        </Link>
                      ) : (
                        <span className="text-muted-foreground">{t("server.noCluster")}</span>
                      ),
                    ],
                    [t("server.uid"), <Ident value={metadata.uid} />],
                    [t("server.createdAt"), <Time value={metadata.createdAt} />],
                    [t("server.generation"), <span className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>],
                  ]}
                />
              </Section>

              <Section icon={Network} title={t("server.connectionTitle")} description={t("server.connectionHint")}>
                <Facts
                  items={[
                    [t("server.network"), <code className="font-mono">{spec.network.provider}</code>],
                    [t("server.privateAddress"), <Ident value={spec.network.privateAddress} />],
                    [
                      t("server.openTailnet"),
                      <YesNo value={spec.openTailnetAccepted ?? false} yes={t("app.yes")} no={t("app.no")} />,
                    ],
                    [
                      t("server.dataReachable"),
                      status.dataReachable === undefined ? (
                        <span className="text-muted-foreground">{t("server.dataUnknown")}</span>
                      ) : (
                        <YesNo value={status.dataReachable} yes={t("app.yes")} no={t("app.no")} />
                      ),
                    ],
                  ]}
                />
              </Section>

              <Section icon={Cpu} title={t("server.resourcesTitle")} description={t("server.resourcesHint")}>
                {metrics ? (
                  <Facts
                    items={[
                      [t("server.cpu"), metrics.cpuMillicores === undefined ? "—" : <span className="font-mono">{formatMillicores(metrics.cpuMillicores)}</span>],
                      [t("server.memory"), metrics.memoryBytes === undefined ? "—" : <span title={`${metrics.memoryBytes} B`}>{formatBytes(metrics.memoryBytes)}</span>],
                      [t("server.disk"), metrics.diskBytes === undefined ? "—" : <span title={`${metrics.diskBytes} B`}>{formatBytes(metrics.diskBytes)}</span>],
                      [t("server.netRx"), metrics.networkRxBytes === undefined ? "—" : <span title={`${metrics.networkRxBytes} B`}>{formatBytes(metrics.networkRxBytes)}</span>],
                      [t("server.netTx"), metrics.networkTxBytes === undefined ? "—" : <span title={`${metrics.networkTxBytes} B`}>{formatBytes(metrics.networkTxBytes)}</span>],
                      [t("server.observedAt"), <Time value={metrics.observedAt} />],
                    ]}
                  />
                ) : (
                  <Note>{t("server.resourcesNone")}</Note>
                )}
              </Section>

              <CapabilitiesTable
                capabilities={status.capabilities}
                title={t("server.supportTitle")}
                description={t("server.supportHint")}
                noneText={t("server.supportNone")}
              />

              <ExclusionsList
                reasons={exclusionReasons(status)}
                title={t("server.exclusionsTitle")}
                description={t("server.exclusionsHint")}
                noneText={t("server.exclusionsNone")}
              />

              <PortsTable ports={status.ports ?? []} />

              <ConditionsTable
                conditions={status.conditions}
                title={t("server.conditionsTitle")}
                description={t("server.conditionsHint")}
                noneText={t("server.conditionsNone")}
              />

              {labels.length > 0 ? <BlockList title={t("server.labelsTitle")} entries={labels} /> : null}
              {annotations.length > 0 ? <BlockList title={t("server.annotationsTitle")} entries={annotations} /> : null}
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}

function PortsTable({ ports }: { ports: ReadonlyArray<{ port: number; protocol: string; occupied: boolean; serviceRef?: string | undefined }> }) {
  const { t } = useI18n();
  const HEAD = "text-muted-foreground";
  return (
    <Section icon={Cable} title={t("server.portsTitle")} description={t("server.portsHint")} count={ports.length} flush>
      {ports.length === 0 ? (
        <Note flush>{t("server.portsNone")}</Note>
      ) : (
        <Table>
          <TableCaption className="sr-only">{t("server.portsTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className={cn("pl-5", HEAD)}>
                {t("server.colPort")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.colProtocol")}
              </TableHead>
              <TableHead scope="col" className={HEAD}>
                {t("server.colOccupied")}
              </TableHead>
              <TableHead scope="col" className={cn("pr-5", HEAD)}>
                {t("server.colService")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {ports.map((port) => (
              <TableRow key={`${port.protocol}:${port.port}`}>
                <TableCell className="py-3 pl-5 font-mono tabular-nums">{port.port}</TableCell>
                <TableCell className="font-mono text-[0.8125rem]">{port.protocol}</TableCell>
                <TableCell>
                  <YesNo value={port.occupied} yes={t("app.yes")} no={t("app.no")} />
                </TableCell>
                <TableCell className="pr-5">
                  <Ident value={port.serviceRef} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Section>
  );
}

/** Labels and annotations are written by whoever manages the server: text only. */
function BlockList({ title, entries }: { title: string; entries: ReadonlyArray<readonly [string, UntrustedBlock]> }) {
  return (
    <Section icon={Tags} title={title} count={entries.length}>
      <Facts
        items={entries.map(([key, block]) => [key, <UntrustedText block={block} />] as const)}
      />
    </Section>
  );
}
