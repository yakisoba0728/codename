// SC-03 app detail (docs/design/05-ux.md §9): current revision and release,
// replicas and health, the declarations the platform supports and the
// placement review. Read-only: changes are CLI commands (05 §5.3, §5.4).
import { Activity, FileText, Layers, ListChecks, Package, ScrollText, Workflow } from "lucide-react";
import type { Application } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { HeaderLink, RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, routeScope } from "@/lib/cli";
import type { Tone } from "@/lib/phase";
import {
  currentRelease,
  currentRevisions,
  envSummary,
  loadAppDetail,
  placementReview,
  replicaTotals,
  serviceHealth,
  type AppDetail,
  type PlacementRow,
  type ServiceHealth,
} from "./app";
import { RevisionRef } from "./parts";

const RELEASES_SHOWN = 10;

type AppParams = PageProps<"app">["params"];

export function AppPage({ params }: PageProps<"app">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const detail = useApi(
    (signal) => loadAppDetail(client, params, signal),
    [client, params.org, params.project, params.env, params.app],
  );
  const app = detail.status === "ready" ? detail.data.app : undefined;

  return (
    <>
      <PageHeader
        title={app ? <UntrustedText text={app.metadata.name} source="application" /> : t("screen.app")}
        badges={app ? <PhaseBadge phase={app.status.phase} /> : null}
        screen="SC-03"
        icon={Package}
        description={t("appDetail.description")}
        back={{
          to: { name: "environment", params: { org: params.org, project: params.project, env: params.env } },
          label: t("screen.environment"),
        }}
        actions={
          <>
            <HeaderLink to={{ name: "logs", params }} icon={ScrollText}>
              {t("appDetail.openLogs")}
            </HeaderLink>
            <HeaderLink to={{ name: "operations", query: { org: params.org, app: params.app } }} icon={ListChecks}>
              {t("appDetail.openOperations")}
            </HeaderLink>
            <RefreshButton onClick={detail.reload} />
          </>
        }
      />
      <AsyncContent state={detail}>{(data) => <AppBody detail={data} params={params} />}</AsyncContent>
    </>
  );
}

function AppBody({ detail, params }: { detail: AppDetail; params: AppParams }) {
  const { t } = useI18n();
  const { app, releases, revisions, assignments } = detail;
  const release = currentRelease(releases.items);
  const names = new Map((revisions?.items ?? []).map((r) => [r.metadata.uid, r.metadata.name]));
  const services = serviceHealth(app);
  const rows = placementReview(app, releases.items, assignments?.items ?? []);
  const never = releases.items.length === 0 && app.status.phase === "Pending";

  return (
    <>
      <Summary detail={detail} names={names} services={services} params={params} />
      {never ? (
        <NextStep command={cli.appDeploy(params.app, routeScope(params))}>{t("appDetail.nextFirstDeploy")}</NextStep>
      ) : release ? (
        <NextStep command={cli.releaseRollback(params.app, routeScope(params))}>{t("appDetail.nextRollback")}</NextStep>
      ) : (
        <NextStep>{t("appDetail.nextChange")}</NextStep>
      )}
      <ConditionsSection
        conditions={app.status.conditions}
        title={t("appDetail.conditionsTitle")}
        description={t("appDetail.conditionsHint")}
      />
      <ServicesSection services={services} />
      <ReviewSection rows={rows} names={names} params={params} assignmentsLoaded={assignments !== undefined} />
      <ReleasesSection detail={detail} names={names} params={params} />
      <DeclarationsSection app={app} />
    </>
  );
}

function Summary({
  detail,
  names,
  services,
  params,
}: {
  detail: AppDetail;
  names: ReadonlyMap<string, string>;
  services: readonly ServiceHealth[];
  params: AppParams;
}) {
  const { t, formatNumber } = useI18n();
  const { app, releases, revisions } = detail;
  const release = currentRelease(releases.items);
  const current = currentRevisions(release);
  const totals = replicaTotals(services);
  const source = app.spec.source;

  return (
    <Section icon={Activity} title={t("appDetail.summaryTitle")} description={t("appDetail.summaryHint")}>
      <Facts
        items={[
          [
            t("appDetail.currentRevision"),
            current.active.length === 0 ? (
              <span className="text-muted-foreground">{t("appDetail.noRevision")}</span>
            ) : (
              <span className="flex flex-wrap items-center gap-x-2 gap-y-1" title={current.mixed ? t("appDetail.mixedRevisions") : undefined}>
                {current.active.map((uid) => (
                  <RevisionRef key={uid} uid={uid} names={names} />
                ))}
                {current.mixed ? <PhaseBadge phase="Mixed" /> : null}
              </span>
            ),
          ],
          [
            t("appDetail.currentRelease"),
            release ? (
              <span className="flex flex-wrap items-center gap-2">
                <TextLink to={{ name: "release", params: { ...params, release: release.metadata.uid } }}>
                  <UntrustedText text={release.metadata.name} source="release" />
                </TextLink>
                <PhaseBadge phase={release.status.phase} />
              </span>
            ) : (
              <span className="text-muted-foreground">{t("appDetail.noRelease")}</span>
            ),
          ],
          [
            t("appDetail.replicas"),
            <span key="replicas" className="tabular-nums">
              {formatNumber(totals.ready)} / {formatNumber(totals.desired)}
            </span>,
          ],
          [
            t("appDetail.source"),
            source?.git ? (
              <span className="flex flex-col gap-0.5">
                <span>{t("appDetail.sourceGit", { ref: source.git.ref, context: source.git.context })}</span>
                <UntrustedText text={source.git.url} source="source" mono className="text-[0.8125rem] font-normal text-muted-foreground" />
              </span>
            ) : source?.image ? (
              <span className="flex flex-col gap-0.5">
                <span>{t("appDetail.sourceImage")}</span>
                <UntrustedText text={source.image} source="source" mono className="text-[0.8125rem] font-normal text-muted-foreground" />
              </span>
            ) : (
              <span className="text-muted-foreground">{t("appDetail.sourceNone")}</span>
            ),
          ],
          [
            t("appDetail.generation"),
            <span key="generation" className="tabular-nums">
              {app.status.observedGeneration} / {app.metadata.generation}
            </span>,
          ],
          [t("appDetail.updatedAt"), <Time key="updated" value={app.metadata.updatedAt} mode="both" />],
        ]}
      />
      {totals.observed ? null : <PartialNote>{t("appDetail.replicasPartial")}</PartialNote>}
      {revisions === undefined ? <PartialNote>{t("appDetail.revisionsUnavailable")}</PartialNote> : null}
    </Section>
  );
}

/** Service health is derived by the screen, not an API phase, so it gets a tone and words of its own. */
const HEALTH = {
  ok: { tone: "ok", key: "appDetail.healthOk" },
  partial: { tone: "warn", key: "appDetail.healthPartial" },
  none: { tone: "bad", key: "appDetail.healthNone" },
  unobserved: { tone: "neutral", key: "appDetail.healthUnobserved" },
} as const satisfies Record<ServiceHealth["state"], { tone: Tone; key: string }>;

function ServicesSection({ services }: { services: readonly ServiceHealth[] }) {
  const { t, formatNumber } = useI18n();
  const pods = services.flatMap((s) => (s.observation?.pods ?? []).map((pod) => ({ service: s.name, pod })));
  return (
    <Section
      icon={Activity}
      title={t("appDetail.servicesTitle")}
      description={services.length > 0 ? t("appDetail.servicesHint") : undefined}
      count={services.length}
      flush
    >
      {services.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("appDetail.noServices")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("appDetail.servicesTitle")}
          minWidth="min-w-[48rem]"
          columns={[
            { label: t("appDetail.colService") },
            { label: t("appDetail.colHealth") },
            { label: t("appDetail.colReplicas"), align: "right" },
            { label: t("appDetail.colRestarts"), align: "right" },
            { label: t("appDetail.colLastExit") },
            { label: t("appDetail.colObserved") },
          ]}
        >
          {services.map((s) => {
            const health = HEALTH[s.state];
            return (
              <TableRow key={s.name}>
                <TableCell>
                  <span className="flex flex-col gap-0.5">
                    <UntrustedText text={s.name} source="service" className="font-medium" />
                    <Code muted className="text-xs">
                      {s.type} · {s.availability}
                    </Code>
                  </span>
                </TableCell>
                <TableCell className="whitespace-normal">
                  <span className="flex flex-col items-start gap-1">
                    <ToneBadge tone={health.tone}>{t(health.key)}</ToneBadge>
                    {s.explicitReadiness ? null : <span className="text-xs text-warning">{t("appDetail.weakHealth")}</span>}
                  </span>
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {s.ready === undefined ? "—" : formatNumber(s.ready)} / {formatNumber(s.desired)}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {s.observation?.restarts === undefined ? <Dash /> : formatNumber(s.observation.restarts)}
                </TableCell>
                <TableCell className="whitespace-normal">
                  <span className="flex flex-wrap items-center gap-2">
                    {s.observation?.oomKilled ? <ToneBadge tone="bad">{t("appDetail.oomKilled")}</ToneBadge> : null}
                    {s.observation?.lastExitCode !== undefined ? (
                      <Code muted>{t("appDetail.exitCode", { code: s.observation.lastExitCode })}</Code>
                    ) : s.observation?.oomKilled ? null : (
                      <Dash />
                    )}
                  </span>
                </TableCell>
                <TableCell className="text-muted-foreground">
                  <Time value={s.observation?.observedAt} mode="relative" />
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
      {pods.length > 0 ? (
        <div className="border-t">
          <h3 className="px-5 pt-4 pb-2 text-sm font-medium">{t("appDetail.podsTitle")}</h3>
          <DataTable
            caption={t("appDetail.podsTitle")}
            minWidth="min-w-[48rem]"
            columns={[
              { label: t("appDetail.colPod") },
              { label: t("appDetail.colPodPhase") },
              { label: t("appDetail.colHealth") },
              { label: t("appDetail.colService") },
              { label: t("appDetail.colNode") },
            ]}
          >
            {pods.map(({ service, pod }) => (
              <TableRow key={pod.id}>
                <TableCell>
                  <Ident value={pod.id} />
                </TableCell>
                <TableCell>
                  <PhaseBadge phase={pod.phase} />
                </TableCell>
                <TableCell className="whitespace-normal">
                  <span className="flex flex-col gap-0.5">
                    <YesNo value={pod.ready} yes={t("appDetail.ready")} no={t("appDetail.notReady")} />
                    {pod.diagnostic ? (
                      <UntrustedText text={pod.diagnostic.text} source={pod.diagnostic.source} className="text-xs text-muted-foreground" />
                    ) : null}
                  </span>
                </TableCell>
                <TableCell>
                  <UntrustedText text={service} source="service" />
                </TableCell>
                <TableCell>
                  <Ident value={pod.nodeRef} />
                </TableCell>
              </TableRow>
            ))}
          </DataTable>
        </div>
      ) : null}
    </Section>
  );
}

function DeclarationsSection({ app }: { app: Application }) {
  const { t } = useI18n();
  const build = app.spec.build;
  const command = app.spec.release?.command;
  return (
    <Section icon={FileText} title={t("appDetail.declTitle")} description={t("appDetail.declHint")}>
      <Facts
        items={[
          [
            t("appDetail.declBuild"),
            build ? (
              <UntrustedText text={t("appDetail.declBuildDockerfile", { path: build.dockerfile })} source="build" />
            ) : (
              <span className="text-muted-foreground">{t("appDetail.declNoBuild")}</span>
            ),
          ],
          command
            ? [
                t("appDetail.declReleaseCommand"),
                <UntrustedText key="command" text={command.join(" ")} source="release-command" mono className="text-[0.8125rem]" />,
              ]
            : ["", undefined],
        ]}
      />
      <ul className="grid gap-4 lg:grid-cols-2">
        {Object.entries(app.spec.services).map(([name, service]) => {
          const env = envSummary(service.env);
          return (
            <li key={name} className="min-w-0 rounded-lg border bg-muted/20 p-4">
              <h3 className="mb-3 text-sm font-semibold">
                <UntrustedText text={name} source="service" />
              </h3>
              <Facts
                className="sm:grid-cols-2 lg:grid-cols-2"
                items={[
                  [t("appDetail.declServiceType"), <Code key="type">{`${service.type} · ${service.availability}`}</Code>],
                  [
                    t("appDetail.declPorts"),
                    service.ports && service.ports.length > 0 ? (
                      <Code key="ports">{service.ports.map((p) => `${p.name}:${p.port}/${p.protocol}`).join(", ")}</Code>
                    ) : (
                      <span className="text-muted-foreground">{t("appDetail.declNoPorts")}</span>
                    ),
                  ],
                  [
                    t("appDetail.colHealth"),
                    service.probes?.readiness ? (
                      <Code key="probe">{t("appDetail.readinessProbe", { path: service.probes.readiness.httpGet?.path ?? "tcp" })}</Code>
                    ) : (
                      <span className="text-warning">{t("appDetail.weakHealth")}</span>
                    ),
                  ],
                  [
                    t("appDetail.declResources"),
                    <Code key="resources">
                      {`${service.resources?.requests?.cpu ?? "—"} · ${service.resources?.requests?.memory ?? "—"} / ${service.resources?.limits?.cpu ?? "—"} · ${service.resources?.limits?.memory ?? "—"}`}
                    </Code>,
                  ],
                  [
                    t("appDetail.declEnv"),
                    <span key="env" className="flex flex-col gap-0.5" title={t("appDetail.declEnvKeys")}>
                      <span>{t("appDetail.declEnvCounts", { values: env.values.length, secrets: env.secrets.length })}</span>
                      {env.values.length + env.secrets.length > 0 ? (
                        <span className="text-xs font-normal text-muted-foreground [overflow-wrap:anywhere]">
                          {[...env.values, ...env.secrets].map((k, i) => (
                            <span key={k}>
                              {i > 0 ? ", " : ""}
                              <UntrustedText text={k} source="env-key" mono />
                            </span>
                          ))}
                        </span>
                      ) : null}
                    </span>,
                  ],
                  [
                    t("appDetail.declVolumes"),
                    service.volumes && service.volumes.length > 0 ? (
                      <Code key="volumes">{service.volumes.map((v) => v.mountPath).join(", ")}</Code>
                    ) : (
                      <span className="text-muted-foreground">{t("appDetail.declNone")}</span>
                    ),
                  ],
                ]}
              />
            </li>
          );
        })}
      </ul>
    </Section>
  );
}

function ReviewSection({
  rows,
  names,
  params,
  assignmentsLoaded,
}: {
  rows: readonly PlacementRow[];
  names: ReadonlyMap<string, string>;
  params: AppParams;
  assignmentsLoaded: boolean;
}) {
  const { t, formatNumber } = useI18n();
  return (
    <Section icon={Layers} title={t("appDetail.reviewTitle")} description={t("appDetail.reviewHint")} count={rows.length} flush>
      <DataTable
        caption={t("appDetail.reviewTitle")}
        minWidth="min-w-[62rem]"
        columns={[
          { label: t("appDetail.colPlacement") },
          { label: t("appDetail.colPlaced"), align: "right" },
          { label: t("appDetail.colServers") },
          { label: t("appDetail.colActive") },
          { label: t("appDetail.colHealthy") },
          { label: t("appDetail.colGroup") },
        ]}
      >
        {rows.map((row) => (
          <TableRow key={row.spec?.name ?? row.ref}>
            <TableCell className="whitespace-normal">
              <span className="flex flex-col gap-0.5">
                <span className="font-medium">
                  {row.spec ? <UntrustedText text={row.spec.name} source="placement" /> : t("appDetail.placementUnnamed")}
                </span>
                {row.spec ? (
                  <span className="text-xs text-muted-foreground">
                    <UntrustedText text={row.spec.service} source="service" />
                    {" · "}
                    {t("appDetail.spread", { max: row.spec.scheduling?.maxPerServer ?? 1 })}
                  </span>
                ) : (
                  <Ident value={row.ref} className="text-xs text-muted-foreground" />
                )}
                {row.spec?.rollout ? (
                  <span className="text-xs text-muted-foreground">{t("appDetail.rollout", { mode: row.spec.rollout.mode })}</span>
                ) : null}
                {row.spec?.scheduling?.require ? (
                  <span className="text-xs text-muted-foreground">
                    {t("appDetail.requires", {
                      labels: Object.entries(row.spec.scheduling.require)
                        .map(([k, v]) => `${k}=${v}`)
                        .join(", "),
                    })}
                  </span>
                ) : null}
                {row.spec?.scheduling?.serverRef ? (
                  <span className="text-xs text-muted-foreground">{t("appDetail.pinnedServer")}</span>
                ) : null}
              </span>
            </TableCell>
            <TableCell className="text-right tabular-nums">
              {formatNumber(row.assignments.length)} / {row.spec ? formatNumber(row.spec.replicas) : "—"}
            </TableCell>
            <TableCell className="whitespace-normal">
              {row.ref === undefined ? (
                <span className="text-xs text-muted-foreground">{t("appDetail.placementNoRef")}</span>
              ) : !assignmentsLoaded ? (
                <span className="text-xs text-muted-foreground">{t("appDetail.reviewUnavailable")}</span>
              ) : row.assignments.length === 0 ? (
                <span className="text-xs text-muted-foreground">{t("appDetail.reviewNoServers")}</span>
              ) : (
                <ul className="flex flex-col gap-1">
                  {row.assignments.map((a) => (
                    <li key={a.metadata.uid} className="flex flex-wrap items-center gap-2">
                      <TextLink to={{ name: "server", params: { org: params.org, server: a.spec.serverRef } }}>
                        <Ident value={a.spec.serverRef} />
                      </TextLink>
                      <span className="text-xs text-muted-foreground">{t("appDetail.slot", { slot: a.spec.slot })}</span>
                      <PhaseBadge phase={a.status.phase} />
                    </li>
                  ))}
                </ul>
              )}
            </TableCell>
            <TableCell>
              <RevisionRef uid={row.activeRevision} names={names} />
            </TableCell>
            <TableCell>
              <RevisionRef uid={row.lastHealthyRevision} names={names} />
            </TableCell>
            <TableCell>{row.spec ? <Ident value={row.spec.groupRef} /> : <Dash />}</TableCell>
          </TableRow>
        ))}
      </DataTable>
    </Section>
  );
}

function ReleasesSection({
  detail,
  names,
  params,
}: {
  detail: AppDetail;
  names: ReadonlyMap<string, string>;
  params: AppParams;
}) {
  const { t, formatNumber } = useI18n();
  const { releases } = detail;
  const shown = releases.items.slice(0, RELEASES_SHOWN);
  return (
    <Section
      icon={Workflow}
      title={t("appDetail.releasesTitle")}
      description={t("appDetail.releasesHint")}
      count={releases.items.length}
      flush
    >
      {shown.length === 0 ? (
        <SectionBody>
          <EmptyState compact icon={Package} command={cli.appDeploy(params.app, routeScope(params))}>
            {t("appDetail.releasesEmpty")}
          </EmptyState>
        </SectionBody>
      ) : (
        <>
          {releases.complete ? null : (
            <SectionBody className="border-b py-3">
              <PartialNote>{t("appDetail.releasesPartial", { count: formatNumber(releases.items.length) })}</PartialNote>
            </SectionBody>
          )}
          <DataTable
            caption={t("appDetail.releasesTitle")}
            minWidth="min-w-[40rem]"
            columns={[
              { label: t("appDetail.colRelease") },
              { label: t("appDetail.colPhase") },
              { label: t("appDetail.colRevision") },
              { label: t("appDetail.colCreated") },
              { label: t("appDetail.openRelease"), hidden: true },
            ]}
          >
            {shown.map((release) => {
              const to = { name: "release", params: { ...params, release: release.metadata.uid } } as const;
              return (
                <TableRow key={release.metadata.uid}>
                  <TableCell>
                    <TextLink to={to} className="font-medium">
                      <UntrustedText text={release.metadata.name} source="release" />
                    </TextLink>
                  </TableCell>
                  <TableCell>
                    <PhaseBadge phase={release.status.phase} />
                  </TableCell>
                  <TableCell>
                    <RevisionRef uid={release.spec.revisionRef} names={names} />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    <Time value={release.metadata.createdAt} mode="relative" />
                  </TableCell>
                  <TableCell className="text-right">
                    <RowLink to={to}>{t("appDetail.openRelease")}</RowLink>
                  </TableCell>
                </TableRow>
              );
            })}
          </DataTable>
        </>
      )}
    </Section>
  );
}
