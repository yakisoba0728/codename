// SC-12 domains (docs/design/05-ux.md §9, §6.3–§6.4): the routes of one
// environment with exposure and DNS mode, host ownership, certificate, TLS
// termination (the matching row of the §6.4 table) and the external check.
// The web UI changes nothing; route set and verify are CLI commands.
import { useEffect, useMemo, useState } from "react";
import { Activity, BadgeCheck, Globe, Info, Lock, Network, ShieldCheck } from "lucide-react";
import type { Collected } from "@/api/paging";
import type { Application, Route } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { CopyButton } from "@/components/CopyButton";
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
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { MessageKey } from "@/i18n/messages";
import { cli, domainCli, routeScope } from "@/lib/cli";
import {
  indexRoutes,
  loadDomains,
  loadRouteNames,
  recordDiffers,
  routeExample,
  routeFilters,
  routeQuery,
  selectRoute,
  tlsRowOf,
  visibleRoutes,
  type RouteFilters,
  type RouteNames,
  type RouteRow,
  type EnvParams,
  type TlsRowKey,
} from "./domains";
import { domainText } from "./domainText";
import { ListSelect, ListTools, useTablePage } from "./ListTools";
import { CertificateBadge, CERT_TEXT, DnsSummaryBadge, OwnershipBadge } from "./parts";
import { RouteActions, RoutePlan } from "./RouteActions";

export function DomainsPage({ params, query }: PageProps<"domains">) {
  const { client } = useAppContext();
  const { t, locale } = useI18n();
  const { org, project, env } = params;
  const [filters, setFilters] = useState(() => routeFilters(query));
  const view = useApi((signal) => loadDomains(client, params, signal, query.route), [client, org, project, env, query.route]);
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
            <RoutePlan params={params} />
            <HeaderLink to={{ name: "tunnels", params: { org } }}>{t("domains.linkTunnels")}</HeaderLink>
            <RefreshButton onClick={view.reload} />
          </>
        }
      />
      <AsyncContent
        state={view}
        isEmpty={(data) => data.complete && data.items.length === 0}
        empty={
          <EmptyState icon={Globe} command={domainCli.routeSet(scope)} example={routeExample}>
            {query.route ? domainText[locale].missingRoute : t("domains.empty")}
          </EmptyState>
        }
      >
        {(data) => <RouteList params={params} data={data} wanted={query.route} filters={filters} onFilter={setFilters} />}
      </AsyncContent>
    </>
  );
}

function appName(apps: ReadonlyMap<string, Application>, ref: string) {
  const app = apps.get(ref);
  return app ? <UntrustedText text={app.metadata.name} source="application" /> : <Ident value={ref} />;
}

const noNames: RouteNames = { apps: new Map(), tunnels: new Map(), incomplete: false };

function RouteList({ params, data, wanted, filters, onFilter }: {
  params: EnvParams;
  data: Collected<Route>;
  wanted: string | undefined;
  filters: RouteFilters;
  onFilter: (filters: RouteFilters) => void;
}) {
  const { client } = useAppContext();
  const { t, locale, formatNumber } = useI18n();
  const copy = domainText[locale];
  const scope = routeScope(params);
  const names = useApi((signal) => loadRouteNames(client, params, data.items, signal), [client, params.org, params.project, params.env, data]);
  const view = names.status === "ready" ? names.data : noNames;
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const tick = () => { if (!document.hidden) setNow(Date.now()); };
    const timer = window.setInterval(tick, 60_000);
    document.addEventListener("visibilitychange", tick);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
    };
  }, []);
  const index = useMemo(() => indexRoutes(data.items, now, view), [data, now, view]);
  const rows = useMemo(() => visibleRoutes(index, filters), [index, filters]);
  const requestedRow = selectRoute(rows, wanted);
  const selectedIndex = requestedRow ? rows.indexOf(requestedRow) : 0;
  const page = useTablePage(rows, filters, selectedIndex);
  const selectedRow = wanted === undefined ? page.items[0] : requestedRow;
  const selected = selectedRow?.route;
  const missing = wanted !== undefined && !data.items.some((r) => r.metadata.uid === wanted);
  return (
    <>
      {!data.complete ? <PartialNote>{t("app.partialCount", { count: formatNumber(data.items.length) })}</PartialNote> : null}
      {view.incomplete || names.status === "error" ? (
        <div className="flex flex-wrap items-center gap-2">
          <PartialNote>{copy.partialNames}</PartialNote>
          <Button type="button" variant="outline" size="sm" onClick={names.reload}>{t("app.retry")}</Button>
        </div>
      ) : null}
      <Section
        icon={Globe}
        title={t("domains.routesTitle")}
        description={filters.sort === "priority" ? t("domains.routesHint") : undefined}
        count={rows.length}
        countLabel={t("domains.count", { count: formatNumber(rows.length) })}
        flush
      >
        <ListTools label={copy.searchDomains} hint={copy.searchDomainHint} value={filters.search}
          onSearch={(search) => onFilter({ ...filters, search })} onReset={() => onFilter(routeFilters({}))}>
          <ListSelect<RouteFilters["status"]> label={t("domains.colPhase")} value={filters.status} onChange={(status) => onFilter({ ...filters, status })}
            options={[
              ["all", copy.all], ["attention", copy.attention], ["certificate", copy.certificate],
              ["expired", t("domains.cert.expired")], ["expiring", t("domains.cert.expiring")],
              ["failed", t("domains.cert.failed")], ["unknown", copy.unknown], ["ownership", copy.ownership],
              ["dns", copy.dns], ["mismatch", copy.mismatch], ["pending", copy.pending], ["unprobed", copy.unprobed],
              ["tunnelIssue", copy.tunnelIssue],
            ]} />
          <ListSelect<RouteFilters["mode"]> label={t("domains.colExposure")} value={filters.mode} onChange={(mode) => onFilter({ ...filters, mode })}
            options={[["all", copy.allModes], ["edge", "edge"], ["tunnel", "tunnel"], ["manual", "manual"], ["managed", "managed"]]} />
          <ListSelect<RouteFilters["sort"]> label={copy.sort} value={filters.sort} onChange={(sort) => onFilter({ ...filters, sort })}
            options={[["priority", copy.priority], ["host", t("domains.colHost")], ["expiry", copy.expiry], ["probe", copy.probe]]} />
        </ListTools>
        {wanted !== undefined && !selected ? (
          <SectionBody><SectionNote className="text-warning">{missing ? copy.missingRoute : copy.hiddenRoute}</SectionNote></SectionBody>
        ) : null}
        {rows.length === 0 ? <SectionBody><SectionNote>{copy.noResults}</SectionNote></SectionBody> : (
          <DataTable
            caption={t("domains.routesTitle")}
            minWidth="min-w-[64rem]"
            columns={[
              { label: t("domains.colHost") },
              { label: t("domains.colApp") },
              { label: t("domains.colExposure") },
              { label: t("domains.colOwnership") },
              { label: t("domains.colCertificate") },
              { label: t("domains.dnsTitle") },
              { label: t("domains.colPhase") },
              { label: t("domains.colProbe") },
              { label: t("domains.openRoute"), hidden: true },
            ]}
          >
            {page.items.map(({ route, ownership, certificate, dns, mismatch, challengeExpired, tunnelIssue }) => {
              const isSelected = route.metadata.uid === selected?.metadata.uid;
              const to = { name: "domains", params, query: routeQuery(route.metadata.uid, filters) } as const;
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
                    {tunnelIssue ? <div><ToneBadge tone="bad">{copy.tunnelIssue}</ToneBadge></div> : null}
                  </TableCell>
                  <TableCell>
                    <OwnershipBadge state={ownership.state} />
                    {challengeExpired ? <div className="text-xs text-destructive">{t("domains.txtExpires")} · {t("domains.cert.expired")}</div> : null}
                  </TableCell>
                  <TableCell>
                    <CertificateBadge certificate={certificate} />
                    {certificate.expiresAt ? (
                      <div className="text-xs text-muted-foreground"><Time value={certificate.expiresAt} mode="relative" /></div>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    {mismatch ? <ToneBadge tone="warn">{copy.mismatch}</ToneBadge> : <DnsSummaryBadge summary={dns} />}
                  </TableCell>
                  <TableCell>
                    <PhaseBadge phase={route.status.phase} />
                    {route.status.pendingChange ? <div><Code muted>{route.status.pendingChange}</Code></div> : null}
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
        )}
        {page.controls}
      </Section>
      {selectedRow ? <RouteDetail params={params} view={view} row={selectedRow} now={now} /> : null}
      <NextSteps label={t("domains.nextTitle")}>
        {selected ? <NextStep command={domainCli.routeShow(selected.metadata.uid, scope)}>{copy.routeShow}</NextStep> : null}
        {selected && !selectedRow?.challengeExpired ? (
          <NextStep command={domainCli.routeVerify(selected.metadata.uid, scope)}>{t("domains.nextVerify")}</NextStep>
        ) : null}
        <NextStep command={domainCli.routeSet(scope)} example={routeExample}>{t("domains.nextSet")}</NextStep>
        <NextStep command={cli.planApply()}>{t("domains.nextApply")}</NextStep>
      </NextSteps>
    </>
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

function RouteDetail({ params, view, row, now }: { params: EnvParams; view: RouteNames; row: RouteRow; now: number }) {
  const { t, locale, formatNumber } = useI18n();
  const copy = domainText[locale];
  const { route, ownership, certificate, challengeExpired, dns, mismatch } = row;
  const { spec, status, metadata } = route;
  const tls = TLS_KEYS[tlsRowOf(route)];
  const records = status.dnsRecords ?? [];
  const tunnelRef = spec.exposure.tunnelRef;
  const tunnel = tunnelRef ? view.tunnels.get(tunnelRef) : undefined;
  const pendingTunnel = status.pendingExposure?.tunnelRef;
  const host = <UntrustedText text={spec.host} source="route" mono />;

  return (
    <>
      <Section
        icon={Info}
        title={host}
        description={t("domains.infoHint")}
        aside={<PhaseBadge phase={status.phase} />}
      >
        <RouteActions params={params} route={route} />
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
                <span key="tunnel" className="flex flex-wrap items-center gap-1.5">
                  <TextLink to={{ name: "tunnel", params: { org: params.org, tunnel: tunnelRef } }}>
                    {tunnel ? <UntrustedText text={tunnel.metadata.name} source="tunnel" /> : <Ident value={tunnelRef} />}
                  </TextLink>
                  {tunnel ? <PhaseBadge phase={tunnel.status.phase} /> : null}
                  {row.tunnelIssue ? <ToneBadge tone="bad">{copy.tunnelIssue}</ToneBadge> : null}
                </span>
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
              copy.pendingTunnel,
              pendingTunnel ? (
                <TextLink key="pt" to={{ name: "tunnel", params: { org: params.org, tunnel: pendingTunnel } }}>
                  <Ident value={pendingTunnel} />
                </TextLink>
              ) : undefined,
            ],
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
        <SectionNote className={challengeExpired ? "text-warning" : undefined}>
          {challengeExpired ? copy.expiredChallenge : t(OWNERSHIP_NOTE[ownership.state])}
        </SectionNote>
        {ownership.reason || ownership.challenge ? (
          <Facts
            items={[
              [t("domains.reason"), ownership.reason ? <Code key="reason">{ownership.reason}</Code> : undefined],
              [
                t("domains.txtName"),
                ownership.challenge ? <TxtField key="txtn" label={t("domains.txtName")} value={ownership.challenge.txtName} active={!challengeExpired} /> : undefined,
              ],
              [
                t("domains.txtValue"),
                ownership.challenge ? <TxtField key="txtv" label={t("domains.txtValue")} value={ownership.challenge.txtValue} active={!challengeExpired} /> : undefined,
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
            {certificate.days === 0
              ? (row.expiry <= now ? copy.justExpired : copy.certToday)
              : certificate.days > 0
                ? t("domains.certDaysLeft", { count: formatNumber(certificate.days) })
                : t("domains.certDaysAgo", { count: formatNumber(-certificate.days) })}
          </SectionNote>
        ) : null}
        {certificate.kind === "failed" || certificate.kind === "expired" ? (
          <SectionNote className="text-warning">{spec.exposure.mode === "tunnel" ? copy.tunnelCertHelp : copy.certHelp}</SectionNote>
        ) : certificate.kind === "expiring" ? <SectionNote className="text-warning">{copy.certSoon}</SectionNote> : null}
        {certificate.kind === "managed" ? <SectionNote>{t("domains.certManagedNote")}</SectionNote> : null}
        {certificate.kind === "unknown" ? <SectionNote>{t("domains.certUnknownNote")}</SectionNote> : null}
      </Section>

      <Section icon={Lock} title={t("domains.tlsTitle")} description={t("domains.tlsHint")}>
        {!status.tlsTermination ? <SectionNote>{copy.expectedTls}</SectionNote> : null}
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
        {mismatch || dns === "failed" ? (
          <SectionBody><SectionNote className="text-warning">{copy.dnsHelp}</SectionNote></SectionBody>
        ) : null}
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
        aside={!status.lastProbeAt ? <DnsSummaryBadge summary="unknown" /> : undefined}
      >
        {status.lastProbeAt ? (
          <>
            <Facts items={[[t("domains.probeAt"), <Time key="probe" value={status.lastProbeAt} mode="both" />]]} />
            <SectionNote>{copy.externalUnknown}</SectionNote>
          </>
        ) : (
          <SectionNote>{t("domains.probeNone")}</SectionNote>
        )}
      </Section>

      <ConditionsSection conditions={status.conditions} title={t("domains.conditions")} />
    </>
  );
}

function TxtField({ value, label, active }: { value: string; label: string; active: boolean }) {
  const { t } = useI18n();
  return (
    <span className="flex flex-wrap items-start gap-1">
      <UntrustedText text={value} source="route" mono />
      {active ? <CopyButton text={value} label={`${label} · ${t("app.copy")}`} /> : null}
    </span>
  );
}

const OWNERSHIP_NOTE: Readonly<Record<"verified" | "pending" | "failed" | "unknown", MessageKey>> = {
  verified: "domains.ownershipVerified",
  pending: "domains.ownershipPending",
  failed: "domains.ownershipFailed",
  unknown: "domains.ownershipUnknown",
};
