// SC-12 tunnel detail (docs/design/05-ux.md §9, §6.3): provider, connector
// state, the routes the tunnel carries, token rotation and conditions. The
// web UI changes nothing; rotation is a CLI plan.
import { Cable, Info, Plug, RefreshCw, Route as RouteIcon } from "lucide-react";
import type { PageProps } from "@/app/page";
import { useAppContext } from "@/app/AppContext";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import type { Tone } from "@/lib/phase";
import { cli } from "@/lib/cli";
import { domainCli } from "./commands";
import { providerName } from "./parts";
import { canRotate, connectorState, isRotating, loadTunnel, MAX_ENVIRONMENTS, type ConnectorState } from "./tunnels";

const CONNECTOR_TEXT: Readonly<Record<ConnectorState, MessageKey>> = {
  connected: "tunnel.connector.connected",
  none: "tunnel.connector.none",
  partial: "tunnel.connector.partial",
  waiting: "tunnel.connector.waiting",
  stopped: "tunnel.connector.stopped",
};
const CONNECTOR_TONE: Readonly<Record<ConnectorState, Tone>> = {
  connected: "ok",
  none: "bad",
  partial: "warn",
  waiting: "progress",
  stopped: "neutral",
};

export function TunnelPage({ params }: PageProps<"tunnel">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const { org, tunnel: tunnelId } = params;
  const detail = useApi((signal) => loadTunnel(client, org, tunnelId, signal), [client, org, tunnelId]);
  const loaded = detail.status === "ready" ? detail.data.tunnel : undefined;

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.metadata.name} source="tunnel" /> : t("screen.tunnel")}
        badges={loaded ? <PhaseBadge phase={loaded.status.phase} /> : null}
        screen="SC-12"
        icon={Cable}
        description={t("tunnel.description")}
        back={{ to: { name: "tunnels", params: { org } }, label: t("tunnel.back") }}
        actions={<RefreshButton onClick={detail.reload} />}
      />
      <AsyncContent state={detail}>
        {({ tunnel, account, carried }) => {
          const { status, spec, metadata } = tunnel;
          const connector = connectorState(tunnel);
          return (
            <>
              {canRotate(tunnel) ? (
                <NextSteps label={t("tunnel.nextTitle")}>
                  <NextStep command={domainCli.tunnelRotate(metadata.uid, org, metadata.generation)}>{t("tunnel.nextRotate")}</NextStep>
                  <NextStep command={domainCli.tunnelRotate(metadata.uid, org, metadata.generation, true)}>
                    {t("tunnel.nextCompromised")}
                  </NextStep>
                  <NextStep command={cli.planApply()}>{t("tunnel.nextApply")}</NextStep>
                  <NextStep command={domainCli.tunnelShow(metadata.uid, org)}>{t("tunnel.nextShow")}</NextStep>
                </NextSteps>
              ) : null}

              <Section icon={Info} title={t("tunnel.overviewTitle")} description={t("tunnel.overviewHint")}>
                <Facts
                  items={[
                    [
                      t("tunnel.provider"),
                      account ? providerName(account.spec.type) : <span key="p" className="text-muted-foreground">{t("tunnel.accountUnknown")}</span>,
                    ],
                    [t("tunnel.account"), account ? <Code key="acc">{account.spec.accountId}</Code> : <Ident key="acc" value={spec.providerAccountRef} />],
                    [t("tunnel.accountPhase"), account ? <PhaseBadge key="ap" phase={account.status.phase} /> : undefined],
                    [t("tunnel.group"), <Ident key="group" value={spec.groupRef} />],
                    [t("tunnel.providerTunnelId"), status.providerTunnelId ? <Ident key="ptid" value={status.providerTunnelId} /> : <Dash key="ptid" />],
                    [t("tunnel.uid"), <Ident key="uid" value={metadata.uid} />],
                    [t("tunnel.createdAt"), <Time key="created" value={metadata.createdAt} mode="both" />],
                    [
                      t("tunnel.generation"),
                      <span key="gen" className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>,
                    ],
                  ]}
                />
              </Section>

              <Section
                icon={Plug}
                title={t("tunnel.connectorTitle")}
                description={t("tunnel.connectorHint")}
                aside={<ToneBadge tone={CONNECTOR_TONE[connector]}>{t(`tunnel.connector.${connector}`)}</ToneBadge>}
              >
                <Facts
                  items={[
                    [
                      t("tunnel.connectors"),
                      <span key="count" className="tabular-nums">
                        {status.connectorCount === undefined ? "—" : formatNumber(status.connectorCount)}
                      </span>,
                    ],
                    [t("tunnel.lastChecked"), <Time key="checked" value={status.lastCheckedAt} mode="both" />],
                  ]}
                />
                <SectionNote>{t(CONNECTOR_TEXT[connector])}</SectionNote>
              </Section>

              <Section
                icon={RefreshCw}
                title={t("tunnel.rotationTitle")}
                description={t("tunnel.rotationHint")}
                aside={isRotating(tunnel) ? <PhaseBadge phase="Rotating" /> : undefined}
              >
                <SectionNote>{isRotating(tunnel) ? t("tunnel.rotationRunning") : t("tunnel.rotationIdle")}</SectionNote>
                {status.deleteOperationRef ? (
                  <Facts
                    items={[
                      [
                        t("tunnel.deleteOperation"),
                        <TextLink key="del" to={{ name: "operation", params: { operation: status.deleteOperationRef } }}>
                          {t("tunnel.openOperation")}
                        </TextLink>,
                      ],
                    ]}
                  />
                ) : null}
              </Section>

              <Section
                icon={RouteIcon}
                title={t("tunnel.routesTitle")}
                description={t("tunnel.routesHint")}
                count={carried?.items.length}
                flush
              >
                {carried === undefined ? (
                  <SectionBody>
                    <SectionNote>{t("tunnel.routesFailed")}</SectionNote>
                  </SectionBody>
                ) : (
                  <>
                    {carried.complete ? null : (
                      <SectionBody className="pb-0">
                        <PartialNote>{t("tunnel.routesPartial", { count: formatNumber(MAX_ENVIRONMENTS) })}</PartialNote>
                      </SectionBody>
                    )}
                    {carried.items.length === 0 ? (
                      <SectionBody>
                        <SectionNote>{t("tunnel.routesNone")}</SectionNote>
                      </SectionBody>
                    ) : (
                      <DataTable
                        caption={t("tunnel.routesTitle")}
                        minWidth="min-w-[44rem]"
                        columns={[
                          { label: t("tunnel.colHost") },
                          { label: t("tunnel.colEnv") },
                          { label: t("tunnel.colPhase") },
                          { label: t("tunnel.colDns") },
                          { label: t("tunnel.openDomains"), hidden: true },
                        ]}
                      >
                        {carried.items.map(({ route, project, environment }) => {
                          const to = {
                            name: "domains",
                            params: { org, project: project.metadata.uid, env: environment.metadata.uid },
                            query: { route: route.metadata.uid },
                          } as const;
                          return (
                            <TableRow key={route.metadata.uid}>
                              <TableCell>
                                <TextLink to={to} className="font-medium">
                                  <UntrustedText text={route.spec.host} source="route" mono />
                                </TextLink>
                              </TableCell>
                              <TableCell>
                                <UntrustedText text={project.metadata.name} source="project" />
                                <span className="text-muted-foreground"> · </span>
                                <UntrustedText text={environment.metadata.name} source="environment" />
                              </TableCell>
                              <TableCell>
                                <PhaseBadge phase={route.status.phase} />
                              </TableCell>
                              <TableCell>
                                <Code>{route.spec.dns.mode}</Code>
                              </TableCell>
                              <TableCell className="text-right">
                                <RowLink to={to}>{t("tunnel.openDomains")}</RowLink>
                              </TableCell>
                            </TableRow>
                          );
                        })}
                      </DataTable>
                    )}
                  </>
                )}
              </Section>

              <ConditionsSection conditions={status.conditions} title={t("tunnel.conditions")} />
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}
