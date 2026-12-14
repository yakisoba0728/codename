// SC-12 domains (docs/design/05-ux.md §9, §6.3–§6.4): the routes of one
// environment with exposure and DNS mode, host ownership, certificate, TLS
// termination (the matching row of the §6.4 table) and the external check.
// The web UI changes nothing; route set and verify are CLI commands.
import { Activity, BadgeCheck, Globe, Info, Lock, Network, ShieldCheck } from "lucide-react";
import type { Application, Route } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { HeaderLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli, routeScope } from "@/lib/cli";
import { domainCli } from "./commands";
import {
  certificateOf,
  dnsSummaryOf,
  loadDomains,
  ownershipOf,
  recordDiffers,
  selectRoute,
  sortRoutes,
  tlsRowOf,
  type DomainsView,
  type EnvParams,
  type TlsRowKey,
} from "./domains";
import { CertificateBadge, CERT_TEXT, DnsSummaryBadge, OwnershipBadge } from "./parts";

export function DomainsPage({ params, query }: PageProps<"domains">) {
  const { client } = useAppContext();
  const { t, formatNumber } = useI18n();
  const { org, project, env } = params;
  const view = useApi((signal) => loadDomains(client, { org, project, env }, signal), [client, org, project, env]);
  const scope = routeScope(params);

  return (
    <>
      <PageHeader
        title={t("screen.domains")}
        screen="SC-12"
        icon={Globe}
        description={t("domains.description")}
        back={{ to: { name: "environment", params: { org, project, env } }, label: t("domains.backEnv") }}
        actions={
          <>
            <HeaderLink to={{ name: "tunnels", params: { org } }}>{t("domains.linkTunnels")}</HeaderLink>
            <RefreshButton onClick={view.reload} />
          </>
        }
      />
      <AsyncContent
        state={view}
        isEmpty={(data) => data.routes.items.length === 0}
        empty={
          <EmptyState icon={Globe} command={domainCli.routeSet(scope)}>
            {t("domains.empty")}
          </EmptyState>
        }
      >
        {(data) => {
          const now = Date.now();
          const sorted = sortRoutes(data.routes.items, now);
          const selected = selectRoute(sorted, query.route);
          return (
            <>
              <NextSteps label={t("domains.nextTitle")}>
                <NextStep command={domainCli.routeSet(scope)}>{t("domains.nextSet")}</NextStep>
                <NextStep command={cli.planApply()}>{t("domains.nextApply")}</NextStep>
                {selected ? (
                  <NextStep command={domainCli.routeVerify(selected.metadata.uid, scope)}>{t("domains.nextVerify")}</NextStep>
                ) : null}
              </NextSteps>
              {data.routes.complete ? null : (
                <PartialNote>{t("app.partialCount", { count: formatNumber(data.routes.items.length) })}</PartialNote>
              )}
              <RoutesTable params={params} view={data} routes={sorted} selected={selected} now={now} />
              {selected ? <RouteDetail params={params} view={data} route={selected} now={now} /> : null}
            </>
          );
        }}
      </AsyncContent>
    </>
  );
}

function appName(apps: ReadonlyMap<string, Application>, ref: string) {
  const app = apps.get(ref);
  return app ? <UntrustedText text={app.metadata.name} source="application" /> : <Ident value={ref} />;
}

function RoutesTable({
  params,
  view,
  routes,
  selected,
  now,
}: {
  params: EnvParams;
  view: DomainsView;
  routes: readonly Route[];
  selected: Route | undefined;
  now: number;
}) {
  const { t, formatNumber } = useI18n();
  return (
    <Section
      icon={Globe}
      title={t("domains.routesTitle")}
      description={t("domains.routesHint")}
      count={routes.length}
      countLabel={t("domains.count", { count: formatNumber(routes.length) })}
      flush
    >
      <DataTable
        caption={t("domains.routesTitle")}
        minWidth="min-w-[64rem]"
        columns={[
          { label: t("domains.colHost") },
          { label: t("domains.colApp") },
          { label: t("domains.colExposure") },
          { label: t("domains.colOwnership") },
          { label: t("domains.colCertificate") },
          { label: t("domains.colPhase") },
          { label: t("domains.colProbe") },
          { label: t("domains.openRoute"), hidden: true },
        ]}
      >
        {routes.map((route) => {
          const isSelected = route.metadata.uid === selected?.metadata.uid;
          const to = { name: "domains", params, query: { route: route.metadata.uid } } as const;
          return (
            <TableRow key={route.metadata.uid} data-state={isSelected ? "selected" : undefined}>
              <TableCell>
                <TextLink to={to} className="font-medium">
                  <UntrustedText text={route.spec.host} source="route" mono />
                </TextLink>
                {isSelected ? (
                  <ToneBadge tone="neutral" className="ml-2 align-middle">
                    {t("domains.selected")}
                  </ToneBadge>
                ) : null}
              </TableCell>
              <TableCell>{appName(view.apps, route.spec.applicationRef)}</TableCell>
              <TableCell>
                <Code>{`${route.spec.exposure.mode} · ${route.spec.dns.mode}`}</Code>
              </TableCell>
              <TableCell>
                <OwnershipBadge state={ownershipOf(route).state} />
              </TableCell>
              <TableCell>
                <CertificateBadge certificate={certificateOf(route, now)} />
              </TableCell>
              <TableCell>
                <PhaseBadge phase={route.status.phase} />
              </TableCell>
              <TableCell className="text-muted-foreground">
                <Time value={route.status.lastProbeAt} mode="relative" />
              </TableCell>
              <TableCell className="text-right">
                <TextLink to={to}>{t("domains.openRoute")}</TextLink>
              </TableCell>
            </TableRow>
          );
        })}
      </DataTable>
    </Section>
  );
}

const TLS_KEYS: Readonly<
  Record<TlsRowKey, { name: MessageKey; terminator: MessageKey; certificate: MessageKey; note: MessageKey; acme: boolean }>
> = {
  edge: {
    name: "domains.tls.edge.name",
    terminator: "domains.tls.edge.terminator",
    certificate: "domains.tls.edge.certificate",
    note: "domains.tls.edge.note",
    acme: true,
  },
  edgeCloudflare: {
    name: "domains.tls.edgeCloudflare.name",
    terminator: "domains.tls.edgeCloudflare.terminator",
    certificate: "domains.tls.edgeCloudflare.certificate",
    note: "domains.tls.edgeCloudflare.note",
    acme: true,
  },
  tunnel: {
    name: "domains.tls.tunnel.name",
    terminator: "domains.tls.tunnel.terminator",
    certificate: "domains.tls.tunnel.certificate",
    note: "domains.tls.tunnel.note",
    acme: false,
  },
};

function RouteDetail({ params, view, route, now }: { params: EnvParams; view: DomainsView; route: Route; now: number }) {
  const { t, formatNumber } = useI18n();
  const { spec, status, metadata } = route;
  const ownership = ownershipOf(route);
  const certificate = certificateOf(route, now);
  const tls = TLS_KEYS[tlsRowOf(route)];
  const records = status.dnsRecords ?? [];
  const tunnelRef = spec.exposure.tunnelRef;
  const tunnel = tunnelRef ? view.tunnels.get(tunnelRef) : undefined;
  const dnsSummary = dnsSummaryOf(route);
  const host = <UntrustedText text={spec.host} source="route" mono />;

  return (
    <>
      <Section
        icon={Info}
        title={host}
        description={t("domains.infoHint")}
        aside={<PhaseBadge phase={status.phase} />}
      >
        <Facts
          items={[
            [t("domains.app"), <TextLink key="app" to={{ name: "app", params: { ...params, app: spec.applicationRef } }}>{appName(view.apps, spec.applicationRef)}</TextLink>],
            [
              t("domains.service"),
              <span key="service">
                <UntrustedText text={spec.service} source="route" mono />
                <span className="text-muted-foreground">:</span>
                <UntrustedText text={spec.port} source="route" mono />
              </span>,
            ],
            [t("domains.exposure"), <Code key="exposure">{spec.exposure.mode}</Code>],
            [
              t("domains.tunnel"),
              tunnelRef ? (
                <TextLink key="tunnel" to={{ name: "tunnel", params: { org: params.org, tunnel: tunnelRef } }}>
                  {tunnel ? <UntrustedText text={tunnel.metadata.name} source="tunnel" /> : <Ident value={tunnelRef} />}
                </TextLink>
              ) : undefined,
            ],
            [t("domains.dnsMode"), <Code key="dns">{spec.dns.mode}</Code>],
            [
              t("domains.dnsAccount"),
              spec.dns.providerAccountRef ? <Ident key="account" value={spec.dns.providerAccountRef} /> : undefined,
            ],
            [t("domains.routing"), <Code key="routing">{spec.routing.mode}</Code>],
            [
              t("domains.groups"),
              spec.routing.groupRefs.length > 0 ? (
                <span key="groups" className="flex flex-wrap gap-x-2 gap-y-1">
                  {spec.routing.groupRefs.map((g) => (
                    <Ident key={g} value={g} />
                  ))}
                </span>
              ) : (
                <Dash key="groups" />
              ),
            ],
            [t("domains.pendingChange"), status.pendingChange ? <Code key="pending">{status.pendingChange}</Code> : undefined],
            [t("domains.pendingExposure"), status.pendingExposure ? <Code key="pexp">{status.pendingExposure.mode}</Code> : undefined],
            [
              t("domains.pendingOperation"),
              status.pendingOperationRef ? (
                <TextLink key="pop" to={{ name: "operation", params: { operation: status.pendingOperationRef } }}>
                  {t("domains.openOperation")}
                </TextLink>
              ) : undefined,
            ],
            [t("domains.routeId"), <Ident key="uid" value={metadata.uid} />],
            [
              t("domains.generation"),
              <span key="gen" className="tabular-nums">{`${status.observedGeneration} / ${metadata.generation}`}</span>,
            ],
          ]}
        />
      </Section>

      <Section
        icon={ShieldCheck}
        title={t("domains.ownershipTitle")}
        description={t("domains.ownershipHint")}
        aside={<OwnershipBadge state={ownership.state} />}
      >
        <SectionNote>{t(OWNERSHIP_NOTE[ownership.state])}</SectionNote>
        {ownership.reason || ownership.challenge ? (
          <Facts
            items={[
              [t("domains.reason"), ownership.reason ? <Code key="reason">{ownership.reason}</Code> : undefined],
              [
                t("domains.txtName"),
                ownership.challenge ? <UntrustedText key="txtn" text={ownership.challenge.txtName} source="route" mono /> : undefined,
              ],
              [
                t("domains.txtValue"),
                ownership.challenge ? <UntrustedText key="txtv" text={ownership.challenge.txtValue} source="route" mono /> : undefined,
              ],
              [
                t("domains.txtExpires"),
                ownership.challenge ? <Time key="txte" value={ownership.challenge.expiresAt} mode="both" /> : undefined,
              ],
            ]}
          />
        ) : null}
      </Section>

      <Section
        icon={BadgeCheck}
        title={t("domains.certTitle")}
        description={t("domains.certHint")}
        aside={<CertificateBadge certificate={certificate} />}
      >
        <Facts
          items={[
            [t("domains.certState"), t(CERT_TEXT[certificate.kind])],
            [t("domains.certExpires"), certificate.expiresAt ? <Time key="exp" value={certificate.expiresAt} mode="both" /> : undefined],
            [t("domains.reason"), certificate.reason ? <Code key="reason">{certificate.reason}</Code> : undefined],
          ]}
        />
        {certificate.days !== undefined ? (
          <SectionNote>
            {certificate.days >= 0
              ? t("domains.certDaysLeft", { count: formatNumber(certificate.days) })
              : t("domains.certDaysAgo", { count: formatNumber(-certificate.days) })}
          </SectionNote>
        ) : null}
        {certificate.kind === "managed" ? <SectionNote>{t("domains.certManagedNote")}</SectionNote> : null}
        {certificate.kind === "unknown" ? <SectionNote>{t("domains.certUnknownNote")}</SectionNote> : null}
      </Section>

      <Section icon={Lock} title={t("domains.tlsTitle")} description={t("domains.tlsHint")}>
        <Facts
          items={[
            [t("domains.tlsPath"), <Code key="path">{t(tls.name)}</Code>],
            [t("domains.tlsTerminator"), t(tls.terminator)],
            [t("domains.tlsCertificate"), t(tls.certificate)],
            [t("domains.tlsAcme"), <YesNo key="acme" value={tls.acme} yes={t("domains.tlsAcmeYes")} no={t("domains.tlsAcmeNo")} />],
          ]}
        />
        <SectionNote className="text-foreground/80">
          {t("domains.tlsNote")}: {t(tls.note)}
        </SectionNote>
      </Section>

      <Section icon={Network} title={t("domains.dnsTitle")} description={t("domains.dnsHint")} count={records.length} flush>
        {records.length === 0 ? (
          <SectionBody>
            <SectionNote>{t("domains.dnsNone")}</SectionNote>
          </SectionBody>
        ) : (
          <DataTable
            caption={t("domains.dnsTitle")}
            minWidth="min-w-[44rem]"
            columns={[
              { label: t("domains.dnsColPhase") },
              { label: t("domains.dnsColManaged") },
              { label: t("domains.dnsColObserved") },
              { label: t("domains.dnsColOrigin") },
            ]}
          >
            {records.map((record, index) => (
              <TableRow key={`${record.managedValue ?? ""}-${record.observedValue ?? ""}-${index}`}>
                <TableCell>
                  <PhaseBadge phase={record.phase} />
                </TableCell>
                <TableCell>
                  {record.managedValue ? <UntrustedText text={record.managedValue} source="route" mono /> : <Dash />}
                </TableCell>
                <TableCell>
                  {record.observedValue ? <UntrustedText text={record.observedValue} source="route" mono /> : <Dash />}
                  {recordDiffers(record) ? (
                    <ToneBadge tone="warn" className="ml-2 align-middle">
                      {t("domains.dnsDiffers")}
                    </ToneBadge>
                  ) : null}
                </TableCell>
                <TableCell>
                  {record.approvedOriginAddress ? <Ident value={record.approvedOriginAddress} /> : <Dash />}
                </TableCell>
              </TableRow>
            ))}
          </DataTable>
        )}
      </Section>

      <Section
        icon={Activity}
        title={t("domains.probeTitle")}
        description={t("domains.probeHint")}
        aside={<DnsSummaryBadge summary={dnsSummary} />}
      >
        {status.lastProbeAt ? (
          <Facts items={[[t("domains.probeAt"), <Time key="probe" value={status.lastProbeAt} mode="both" />]]} />
        ) : (
          <SectionNote>{t("domains.probeNone")}</SectionNote>
        )}
      </Section>

      <ConditionsSection conditions={status.conditions} title={t("domains.conditions")} />
    </>
  );
}

const OWNERSHIP_NOTE: Readonly<Record<"verified" | "pending" | "failed" | "unknown", MessageKey>> = {
  verified: "domains.ownershipVerified",
  pending: "domains.ownershipPending",
  failed: "domains.ownershipFailed",
  unknown: "domains.ownershipUnknown",
};
