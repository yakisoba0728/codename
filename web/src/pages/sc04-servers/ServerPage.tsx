// SC-04 server detail (docs/design/05-ux.md §9): roles, resources, connection,
// data path, support tier, why the server is left out of placement, and its
// conditions. A server that needs attention gets the CLI commands to look
// further; the web UI changes nothing.
import { useMemo, useState } from "react";
import { Cable, Cpu, Info, Network, Server, Tags } from "lucide-react";
import type { Schemas, UntrustedBlock } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { RetireTarget, ServerPlanButton } from "./FleetActions";
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, NotObserved, YesNo } from "@/components/Values";
import { Input } from "@/components/ui/input";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli } from "@/lib/cli";
import { inventoryText } from "./inventoryText";
import { ServerHistory } from "./ServerHistory";
import { measurement } from "./metricWindow";
import { CapabilitiesTable, ExclusionsList, NextSteps, RoleBadges } from "./parts";
import {
  exclusionReasons,
  formatBytes,
  formatMillicores,
  loadServer,
  serverNextSteps,
  serverRuntime,
  type NextCommand,
} from "./servers";

const NEXT_TEXT: Readonly<Record<NextCommand["purpose"], MessageKey>> = {
  inspect: "server.nextInspect",
  doctor: "server.nextDoctor",
  enrollment: "server.nextEnrollment",
  verify: "cluster.nextVerify",
};

export function ServerPage({ params }: PageProps<"server">) {
  const { client } = useAppContext();
  const { t, locale } = useI18n();
  const copy = inventoryText[locale];
  const { org, server: serverId } = params;
  const detail = useApi((signal) => loadServer(client, org, serverId, signal), [client, org, serverId]);
  const loaded = detail.status === "ready" ? detail.data : undefined;

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.metadata.name} source="server" /> : t("screen.server")}
        badges={loaded ? <PhaseBadge phase={loaded.status.phase} /> : null}
        screen="SC-04"
        icon={Server}
        description={t("server.description")}
        back={{ to: { name: "servers", params: { org } }, label: t("screen.servers") }}
        actions={<>
          {loaded && loaded.metadata.uid === serverId && loaded.metadata.org === org ? <>
            <ServerPlanButton orgId={org} server={loaded} /><RetireTarget target={loaded} />
          </> : null}
          <RefreshButton onClick={detail.reload} />
        </>}
      />
      <AsyncContent state={detail}>
        {(server) => {
          const { status, spec, metadata } = server;
          const runtime = serverRuntime(server);
          const steps = serverNextSteps(server);
          const metrics = status.metrics;
          const history = metadata.org === org && metadata.uid === serverId && !["Decommissioned", "Pending"].includes(status.phase)
            ? status.metricsHistory : undefined;
          const labels = Object.entries(metadata.labels ?? {});
          const annotations = Object.entries(metadata.annotations ?? {});
          return (
            <>
              <NextSteps
                label={t("server.nextTitle")}
                steps={steps.map((step) => ({ command: step.command, text: t(NEXT_TEXT[step.purpose]) }))}
              />
              {status.phase === "Pending" ? (
                <NextStep command={cli.enrollmentList({ org: metadata.org })}>{copy.pending}</NextStep>
              ) : null}

              <Section icon={Info} title={t("server.overviewTitle")} description={t("server.rolesHint")}>
                {status.observedGeneration > 0 && status.observedGeneration < metadata.generation ? (
                  <SectionNote className="text-warning">{copy.lag}</SectionNote>
                ) : null}
                <Facts
                  items={[
                    [t("server.roles"), <RoleBadges key="roles" roles={spec.roles} />],
                    [t("server.runtime"), runtime ? <Code key="runtime">{runtime}</Code> : <Dash key="runtime" />],
                    [t("server.architecture"), status.architecture ? <Code key="arch">{status.architecture}</Code> : <NotObserved key="arch" />],
                    [t("server.lastSeen"), <Time key="seen" value={status.lastSeenAt} mode="both" />],
                    [t("server.uid"), <Ident key="uid" value={metadata.uid} />],
                    [t("server.createdAt"), <Time key="created" value={metadata.createdAt} mode="both" />],
                    [
                      t("server.generation"),
                      <span key="generation" className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>,
                    ],
                  ]}
                />
              </Section>

              <Section icon={Network} title={t("server.connectionTitle")} description={t("server.connectionHint")}>
                {spec.openTailnetAccepted ? <SectionNote className="text-warning">{copy.open}</SectionNote> : null}
                <Facts
                  items={[
                    [t("server.network"), <Code key="network">{spec.network.provider}</Code>],
                    [t("server.privateAddress"), <Ident key="address" value={spec.network.privateAddress} />],
                    [t("server.openTailnet"), <YesNo key="tailnet" value={spec.openTailnetAccepted ?? false} />],
                    [
                      t("server.dataReachable"),
                      status.dataReachable === undefined ? (
                        <NotObserved key="data" />
                      ) : (
                        <YesNo key="data" value={status.dataReachable} />
                      ),
                    ],
                  ]}
                />
              </Section>

              <Section icon={Cpu} title={t("server.resourcesTitle")} description={t("server.resourcesHint")}>
                {metrics && ["Lost", "Unknown", "Decommissioned"].includes(status.phase)
                  ? <SectionNote className="text-warning">{copy.stale}</SectionNote> : null}
                {metrics ? (
                  <Facts
                    items={[
                      [t("server.cpu"), <Measured key="cpu" value={metrics.cpuMillicores} format={formatMillicores} />],
                      [t("server.memory"), <Measured key="memory" value={metrics.memoryBytes} />],
                      [t("server.disk"), <Measured key="disk" value={metrics.diskBytes} />],
                      [t("server.netRx"), <Measured key="rx" value={metrics.networkRxBytes} />],
                      [t("server.netTx"), <Measured key="tx" value={metrics.networkTxBytes} />],
                      [t("server.observedAt"), <Time key="observed" value={metrics.observedAt} mode="both" />],
                    ]}
                  />
                ) : (
                  <SectionNote>{history?.lastObservedAt ? t("server.resourcesExpired") : t("server.resourcesNone")}</SectionNote>
                )}
              </Section>

              {history ? <ServerHistory key={metadata.uid} history={history} /> : null}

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
                // Without a capability report or a data-path observation, "no reason" only covers the conditions.
                noneText={
                  Object.keys(status.capabilities ?? {}).length === 0 || status.dataReachable === undefined
                    ? t("server.exclusionsNoneUnobserved")
                    : t("server.exclusionsNone")
                }
              />

              <PortsTable ports={status.ports} />

              <ConditionsSection
                conditions={status.conditions}
                title={t("server.conditionsTitle")}
                description={t("server.conditionsHint")}
                none={t("server.conditionsNone")}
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

/** A measured amount, with the exact number in the tooltip. */
function Measured({ value, format = formatBytes }: { value: number | undefined; format?: (value: number) => string }) {
  if (value === undefined || measurement(value) === undefined) return <NotObserved />;
  return (
    <span className="tabular-nums" title={format === formatBytes ? `${value} B` : undefined}>
      {format(value)}
    </span>
  );
}

function PortsTable({
  ports = [],
}: {
  /** Undefined or empty: the platform has not observed any port (an empty list is not "all ports free"). */
  ports?: readonly Schemas["PortObservation"][];
}) {
  const { t, locale } = useI18n();
  const copy = inventoryText[locale];
  const [search, setSearch] = useState("");
  const [occupied, setOccupied] = useState("");
  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return ports.filter((p) => (!occupied || String(p.occupied) === occupied)
      && [p.port, p.protocol, p.serviceRef].join(" ").toLowerCase().includes(needle))
      .sort((a, b) => a.port - b.port || a.protocol.localeCompare(b.protocol));
  }, [ports, search, occupied]);
  return (
    <Section
      icon={Cable}
      title={t("server.portsTitle")}
      description={t("server.portsHint")}
      count={ports.length > 0 ? rows.length : undefined}
      flush
    >
      {ports.length > 1 ? (
        <SectionBody className="flex-row flex-wrap gap-2">
          <Input className="basis-56 flex-1" type="search" autoComplete="off" aria-label={copy.portSearch}
            placeholder={copy.portSearch} value={search} onChange={(e) => setSearch(e.currentTarget.value)} />
          <select className="h-9 rounded-md border border-input bg-background px-2.5 text-sm" aria-label={t("server.colOccupied")}
            value={occupied} onChange={(e) => setOccupied(e.currentTarget.value)}>
            <option value="">{copy.allPorts}</option>
            <option value="true">{copy.occupied}</option>
            <option value="false">{copy.free}</option>
          </select>
        </SectionBody>
      ) : null}
      {ports.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("server.portsNone")}</SectionNote>
        </SectionBody>
      ) : rows.length === 0 ? (
        <SectionBody><SectionNote>{copy.noResults}</SectionNote></SectionBody>
      ) : (
        <DataTable
          caption={t("server.portsTitle")}
          minWidth="min-w-[32rem]"
          columns={[
            { label: t("server.colPort"), align: "right" },
            { label: t("server.colProtocol") },
            { label: t("server.colOccupied") },
            { label: t("server.colService") },
          ]}
        >
          {rows.map((port) => (
            <TableRow key={`${port.protocol}:${port.port}`}>
              <TableCell className="text-right">
                <Code>{port.port}</Code>
              </TableCell>
              <TableCell>
                <Code>{port.protocol}</Code>
              </TableCell>
              <TableCell>
                <YesNo value={port.occupied} />
              </TableCell>
              <TableCell>{port.serviceRef ? <Ident value={port.serviceRef} /> : <Dash />}</TableCell>
            </TableRow>
          ))}
        </DataTable>
      )}
    </Section>
  );
}

/** Labels and annotations are written by whoever manages the server: text only. */
function BlockList({ title, entries }: { title: string; entries: ReadonlyArray<readonly [string, UntrustedBlock]> }) {
  return (
    <Section icon={Tags} title={title} count={entries.length}>
      <Facts items={entries.map(([key, block]) => [key, <UntrustedText key={key} block={block} mono className="font-normal" />] as const)} />
    </Section>
  );
}
