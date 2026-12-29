// SC-12 tunnel detail (docs/design/05-ux.md §9, §6.3): provider, connector
// state, the routes the tunnel carries, token rotation and conditions. The
// web UI changes nothing; rotation is a CLI plan.
import { useMemo, useState } from "react";
import { Cable, Info, Plug, RefreshCw, Route as RouteIcon } from "lucide-react";
import { ApiError } from "@/api/errors";
import type { Tunnel } from "@/api/types";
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
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { TunnelActions } from "./TunnelActions";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, domainCli } from "@/lib/cli";
import { providerName } from "./parts";
import { domainText } from "./domainText";
import { ListTools, useTablePage } from "./ListTools";
import { canRotate, connectorState, isRotating, loadAccount, loadCarriedRoutes, loadTunnel, MAX_ENVIRONMENTS } from "./tunnels";

export function TunnelPage({ params }: PageProps<"tunnel">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const { org, tunnel: tunnelId } = params;
  const detail = useApi((signal) => loadTunnel(client, org, tunnelId, signal), [client, org, tunnelId]);
  const loaded = detail.status === "ready" ? detail.data : undefined;

  return (
    <>
      <PageHeader
        title={loaded ? <UntrustedText text={loaded.metadata.name} source="tunnel" /> : t("screen.tunnel")}
        badges={loaded ? <PhaseBadge phase={loaded.status.phase} /> : null}
        screen="SC-12"
        icon={Cable}
        description={t("tunnel.description")}
        back={{ to: { name: "tunnels", params: { org } }, label: t("tunnel.back") }}
        actions={<>
          {loaded && loaded.metadata.uid === tunnelId ? <TunnelActions orgId={org} tunnel={loaded} /> : null}
          <RefreshButton onClick={detail.reload} />
        </>}
      />
      <AsyncContent state={detail}>
        {(tunnel) => <TunnelDetail org={org} tunnel={tunnel} />}
      </AsyncContent>
    </>
  );
}

function TunnelDetail({ org, tunnel }: { org: string; tunnel: Tunnel }) {
  const { client } = useAppContext();
  const { t, locale, formatNumber } = useI18n();
  const copy = domainText[locale];
  const { metadata, status, spec } = tunnel;
  const connector = connectorState(tunnel);
  const provider = useApi((signal) => loadAccount(client, org, spec.providerAccountRef, signal), [client, org, spec.providerAccountRef]);
  const account = provider.status === "ready" ? provider.data : undefined;
  return (
    <>
      <Section icon={Info} title={t("tunnel.overviewTitle")} description={t("tunnel.overviewHint")}>
        <Facts
          items={[
            [
              t("tunnel.provider"),
              account ? providerName(account.spec.type) : provider.status === "loading" ? t("app.loading") : (
                <span key="p" className="flex flex-wrap items-center gap-2 text-muted-foreground">
                  {t("tunnel.accountUnknown")}
                  {provider.status === "error" && provider.error instanceof ApiError ? <Code>{provider.error.code}</Code> : null}
                  <Button type="button" size="sm" variant="outline" onClick={provider.reload}>{t("app.retry")}</Button>
                </span>
              ),
            ],
            [t("tunnel.account"), account ? <UntrustedText key="acc" text={account.spec.accountId} source="provider-account" mono /> : <Ident key="acc" value={spec.providerAccountRef} />],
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

      <Section icon={Plug} title={t("tunnel.connectorTitle")} description={t("tunnel.connectorHint")}>
        <Facts items={[
          [t("tunnel.connectors"), <span key="count" className="tabular-nums">
            {status.connectorCount === undefined ? t("app.notObserved") : formatNumber(status.connectorCount)}
          </span>],
          [t("tunnel.lastChecked"), <Time key="checked" value={status.lastCheckedAt} mode="both" />],
        ]} />
        <SectionNote className={connector === "none" || connector === "unknown" || connector === "partial" ? "text-warning" : undefined}>
          {connector === "unknown" ? copy.unknownCount : t(`tunnel.connector.${connector}`)}
        </SectionNote>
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

      <CarriedDomains org={org} tunnel={tunnel} />
      <ConditionsSection conditions={status.conditions} title={t("tunnel.conditions")} />
      <NextSteps label={t("tunnel.nextTitle")}>
        <NextStep command={domainCli.tunnelShow(metadata.uid, org)}>{t("tunnel.nextShow")}</NextStep>
        {canRotate(tunnel) ? (
          <>
            <NextStep command={domainCli.tunnelRotate(metadata.uid, org, metadata.generation)}>{t("tunnel.nextRotate")}</NextStep>
            <NextStep command={domainCli.tunnelRotate(metadata.uid, org, metadata.generation, true)}>
              {t("tunnel.nextCompromised")} {copy.outage}
            </NextStep>
            <NextStep command={cli.planApply()}>{t("tunnel.nextApply")}</NextStep>
          </>
        ) : status.phase !== "Deleted" && status.phase !== "Deleting" ? (
          <SectionNote>{copy.rotationBlocked}</SectionNote>
        ) : null}
      </NextSteps>
    </>
  );
}

/** The cross-project scan can take many requests. Keep it separate from the tunnel and provider read. */
function CarriedDomains({ org, tunnel }: { org: string; tunnel: Tunnel }) {
  const { client } = useAppContext();
  const { t, locale, formatNumber } = useI18n();
  const copy = domainText[locale];
  const [search, setSearch] = useState("");
  const uid = tunnel.metadata.uid;
  const group = tunnel.spec.groupRef;
  const scan = useApi((signal) => loadCarriedRoutes(client, org, uid, signal, group), [client, org, uid, group]);
  const carried = scan.status === "ready" ? scan.data : undefined;
  const rows = useMemo(() => {
    const terms = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (!terms.length) return carried?.items ?? [];
    return (carried?.items ?? []).filter(({ route, project, environment }) => {
      const text = [route.spec.host, project.metadata.name, environment.metadata.name, route.metadata.uid,
        project.metadata.uid, environment.metadata.uid].join(" ").toLowerCase();
      return terms.every((term) => text.includes(term));
    });
  }, [carried, search]);
  const page = useTablePage(rows, search);
  return (
    <Section icon={RouteIcon} title={t("tunnel.routesTitle")} description={t("tunnel.routesHint")}
      count={carried && (carried.complete || carried.items.length) ? rows.length : undefined}
      aside={<RefreshButton onClick={scan.reload} />} flush>
      {scan.status === "loading" ? (
        <SectionBody><SectionNote><span role="status">{t("app.loading")}</span></SectionNote></SectionBody>
      ) : !carried || (carried.failed && !carried.items.length) ? (
        <SectionBody>
          <SectionNote>{t("tunnel.routesFailed")}</SectionNote>
          <SectionNote>{copy.scanFailed}</SectionNote>
        </SectionBody>
      ) : (
        <>
          {!carried.complete ? (
            <SectionBody className="pb-2">
              <PartialNote>
                {carried.failed ? copy.scanFailed : carried.environmentLimit
                  ? t("tunnel.routesPartial", { count: formatNumber(MAX_ENVIRONMENTS) }) : copy.scanOmitted}
              </PartialNote>
            </SectionBody>
          ) : null}
          {carried.items.length > 1 || search ? (
            <ListTools label={copy.searchRoutes} value={search} onSearch={setSearch} onReset={() => setSearch("")} />
          ) : null}
          {rows.length === 0 ? (
            <SectionBody>
              <SectionNote>{search ? copy.noResults : carried.complete ? t("tunnel.routesNone") : copy.partialEmpty}</SectionNote>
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
              {page.items.map(({ route, project, environment }) => {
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
          {page.controls}
        </>
      )}
    </Section>
  );
}
