// SC-03 app detail (docs/design/05-ux.md §9): current revision and release,
// replicas and health, the declarations the platform supports and the
// placement review. Read-only: changes are CLI commands (05 §5.3, §5.4).
import { ChevronRight, CircleCheck, FileText, Layers, ListChecks, Package, RefreshCw, ScrollText, TriangleAlert } from "lucide-react";
import { useId, type ReactNode } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Ident } from "@/components/Ident";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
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
import { ConditionList, RevisionRef, Untrusted } from "./parts";

const RELEASES_SHOWN = 10;

export function AppPage({ params }: PageProps<"app">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const detail = useApi(
    (signal) => loadAppDetail(client, params, signal),
    [client, params.org, params.project, params.env, params.app],
  );
  const name = detail.status === "ready" ? detail.data.app.metadata.name : undefined;

  return (
    <>
      <PageHeader
        title={name ?? t("screen.app")}
        screen="SC-03"
        icon={Package}
        description={t("appDetail.description")}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={detail.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <div className="flex flex-wrap gap-2">
        <Button asChild variant="outline" size="sm">
          <Link to={{ name: "logs", params }}>
            <ScrollText />
            {t("appDetail.openLogs")}
          </Link>
        </Button>
        <Button asChild variant="outline" size="sm">
          <Link to={{ name: "operations", query: { org: params.org, app: params.app } }}>
            <ListChecks />
            {t("appDetail.openOperations")}
          </Link>
        </Button>
      </div>
      <AsyncContent state={detail}>{(data) => <AppBody detail={data} params={params} />}</AsyncContent>
    </>
  );
}

function AppBody({ detail, params }: { detail: AppDetail; params: PageProps<"app">["params"] }) {
  const { t, formatNumber } = useI18n();
  const { app, releases, revisions, assignments } = detail;
  const release = currentRelease(releases.items);
  const names = new Map((revisions?.items ?? []).map((r) => [r.metadata.uid, r.metadata.name]));
  const services = serviceHealth(app);
  const rows = placementReview(app, releases.items, assignments?.items ?? []);
  const never = releases.items.length === 0 && app.status.phase === "Pending";

  return (
    <>
      <Summary detail={detail} names={names} services={services} params={params} />
      {app.status.conditions.length > 0 ? (
        <Section icon={TriangleAlert} title={t("appDetail.conditionsTitle")} hint={t("appDetail.conditionsHint")}>
          <CardContent>
            <ConditionList conditions={app.status.conditions} />
          </CardContent>
        </Section>
      ) : null}
      <div className="min-w-0 [&_[role=note]]:grid-cols-[1rem_minmax(0,1fr)]!">
        {never ? (
          <NextStep command="codename app deploy">{t("appDetail.nextFirstDeploy")}</NextStep>
        ) : release ? (
          <NextStep command="codename release rollback <placement> --dry-run">{t("appDetail.nextRollback")}</NextStep>
        ) : (
          <NextStep>{t("appDetail.nextChange")}</NextStep>
        )}
      </div>
      <ServicesSection services={services} />
      <DeclarationsSection app={app} />
      <ReviewSection rows={rows} names={names} params={params} assignmentsLoaded={assignments !== undefined} />
      <ReleasesSection detail={detail} names={names} params={params} />
      {revisions === undefined ? <p className="text-sm text-muted-foreground">{t("appDetail.revisionsUnavailable")}</p> : null}
      {!releases.complete ? (
        <p className="text-sm text-muted-foreground">{t("appDetail.releasesPartial", { count: formatNumber(releases.items.length) })}</p>
      ) : null}
    </>
  );
}

function Section({
  icon: Icon,
  title,
  hint,
  badge,
  children,
}: {
  icon: typeof FileText;
  title: string;
  hint?: string;
  badge?: ReactNode;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Card className="gap-4 overflow-hidden">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Icon className="size-4 text-muted-foreground" />
            <h2 id={id}>{title}</h2>
          </CardTitle>
          {hint ? <CardDescription>{hint}</CardDescription> : null}
          {badge ? <CardAction>{badge}</CardAction> : null}
        </CardHeader>
        {children}
      </Card>
    </section>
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
  params: PageProps<"app">["params"];
}) {
  const { t, formatNumber } = useI18n();
  const { app, releases } = detail;
  const release = currentRelease(releases.items);
  const current = currentRevisions(release);
  const totals = replicaTotals(services);
  const source = app.spec.source;

  return (
    <Section icon={Layers} title={t("appDetail.summaryTitle")} hint={t("appDetail.summaryHint")}>
      <CardContent className="flex flex-col gap-4">
        <Facts
          items={[
            [t("appDetail.phase"), <PhaseBadge phase={app.status.phase} />],
            [
              t("appDetail.currentRevision"),
              current.active.length === 0 ? (
                <span className="text-muted-foreground">{t("appDetail.noRevision")}</span>
              ) : (
                <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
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
                  <Link
                    to={{ name: "release", params: { ...params, release: release.metadata.uid } }}
                    className="underline-offset-4 hover:underline"
                  >
                    <Untrusted text={release.metadata.name} source="release" />
                  </Link>
                  <PhaseBadge phase={release.status.phase} />
                </span>
              ) : (
                <span className="text-muted-foreground">{t("appDetail.noRelease")}</span>
              ),
            ],
            [
              t("appDetail.replicas"),
              <span className="tabular-nums">
                {formatNumber(totals.ready)} / {formatNumber(totals.desired)}
              </span>,
            ],
            [t("appDetail.generation"), <span className="tabular-nums">{app.status.observedGeneration} / {app.metadata.generation}</span>],
            [t("appDetail.updatedAt"), <Time value={app.metadata.updatedAt} />],
            [
              t("appDetail.source"),
              source?.git ? (
                <span className="flex flex-col gap-0.5">
                  <span>{t("appDetail.sourceGit", { ref: source.git.ref, context: source.git.context })}</span>
                  <Untrusted text={source.git.url} source="source" mono />
                </span>
              ) : source?.image ? (
                <span className="flex flex-col gap-0.5">
                  <span>{t("appDetail.sourceImage")}</span>
                  <Untrusted text={source.image} source="source" mono />
                </span>
              ) : (
                <span className="text-muted-foreground">{t("appDetail.sourceNone")}</span>
              ),
            ],
          ]}
        />
        {totals.observed ? null : <p className="text-xs text-muted-foreground">{t("appDetail.replicasPartial")}</p>}
        <div>
          <Button asChild variant="ghost" size="sm" className="-ml-2.5">
            <Link to={{ name: "environment", params: { org: params.org, project: params.project, env: params.env } }}>
              {t("appDetail.openEnvironment")}
              <ChevronRight />
            </Link>
          </Button>
        </div>
      </CardContent>
    </Section>
  );
}

const HEALTH_KEYS = {
  ok: "appDetail.healthOk",
  partial: "appDetail.healthPartial",
  none: "appDetail.healthNone",
  unobserved: "appDetail.healthUnobserved",
} as const;

const HEALTH_PHASE = { ok: "Ready", partial: "Degraded", none: "Failed", unobserved: "Unknown" } as const;

function ServicesSection({ services }: { services: readonly ServiceHealth[] }) {
  const { t, formatNumber } = useI18n();
  if (services.length === 0) {
    return (
      <Section icon={CircleCheck} title={t("appDetail.servicesTitle")}>
        <CardContent>
          <EmptyState>{t("appDetail.noServices")}</EmptyState>
        </CardContent>
      </Section>
    );
  }
  const pods = services.flatMap((s) => (s.observation?.pods ?? []).map((pod) => ({ service: s.name, pod })));
  return (
    <Section icon={CircleCheck} title={t("appDetail.servicesTitle")} hint={t("appDetail.servicesHint")}>
      <Table className="min-w-[48rem]">
        <TableCaption className="sr-only">{t("appDetail.servicesTitle")}</TableCaption>
        <TableHeader className="bg-muted/40">
          <TableRow className="hover:bg-transparent">
            <TableHead scope="col" className="pl-6 text-muted-foreground">{t("appDetail.colService")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colReplicas")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colHealth")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colRestarts")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colLastExit")}</TableHead>
            <TableHead scope="col" className="pr-6 text-muted-foreground">{t("appDetail.colObserved")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {services.map((s) => (
            <TableRow key={s.name}>
              <TableCell className="py-3 pl-6">
                <span className="flex flex-col gap-0.5">
                  <span className="font-medium"><Untrusted text={s.name} source="service" /></span>
                  <span className="text-xs text-muted-foreground">
                    {s.type} · {s.availability}
                  </span>
                </span>
              </TableCell>
              <TableCell className="tabular-nums">
                {s.ready === undefined ? "—" : formatNumber(s.ready)} / {formatNumber(s.desired)}
              </TableCell>
              <TableCell className="whitespace-normal">
                <span className="flex flex-col items-start gap-1">
                  <span className="flex items-center gap-2">
                    <PhaseBadge phase={HEALTH_PHASE[s.state]} />
                    <span className="text-xs text-muted-foreground">{t(HEALTH_KEYS[s.state])}</span>
                  </span>
                  {s.explicitReadiness ? null : <span className="text-xs text-warning">{t("appDetail.weakHealth")}</span>}
                </span>
              </TableCell>
              <TableCell className="tabular-nums">{s.observation?.restarts ?? "—"}</TableCell>
              <TableCell className="whitespace-normal">
                {s.observation?.oomKilled ? (
                  <Badge variant="outline" className="border-destructive/30 bg-destructive/10 text-destructive">
                    {t("appDetail.oomKilled")}
                  </Badge>
                ) : null}
                {s.observation?.lastExitCode !== undefined ? (
                  <span className="text-xs text-muted-foreground"> {t("appDetail.exitCode", { code: s.observation.lastExitCode })}</span>
                ) : s.observation?.oomKilled ? null : (
                  "—"
                )}
              </TableCell>
              <TableCell className="pr-6 text-muted-foreground tabular-nums">
                <Time value={s.observation?.observedAt} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {pods.length > 0 ? (
        <div className="flex flex-col gap-2 border-t pt-4">
          <h3 className="px-6 text-sm font-medium">{t("appDetail.podsTitle")}</h3>
          <Table className="min-w-[52rem]">
            <TableCaption className="sr-only">{t("appDetail.podsTitle")}</TableCaption>
            <TableHeader className="bg-muted/40">
              <TableRow className="hover:bg-transparent">
                <TableHead scope="col" className="pl-6 text-muted-foreground">{t("appDetail.colPod")}</TableHead>
                <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colService")}</TableHead>
                <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colNode")}</TableHead>
                <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colPodPhase")}</TableHead>
                <TableHead scope="col" className="pr-6 text-muted-foreground">{t("appDetail.colHealth")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {pods.map(({ service, pod }) => (
                <TableRow key={pod.id}>
                  <TableCell className="py-3 pl-6"><Ident value={pod.id} /></TableCell>
                  <TableCell><Untrusted text={service} source="service" /></TableCell>
                  <TableCell><Ident value={pod.nodeRef} /></TableCell>
                  <TableCell><PhaseBadge phase={pod.phase} /></TableCell>
                  <TableCell className="pr-6 whitespace-normal">
                    <span className="flex flex-col gap-0.5">
                      <span className={cn("text-xs", pod.ready ? "text-success" : "text-warning")}>
                        {pod.ready ? t("appDetail.ready") : t("appDetail.notReady")}
                      </span>
                      {pod.diagnostic ? <span className="text-xs"><Untrusted text={pod.diagnostic.text} source={pod.diagnostic.source} /></span> : null}
                    </span>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      ) : null}
    </Section>
  );
}

function DeclarationsSection({ app }: { app: AppDetail["app"] }) {
  const { t } = useI18n();
  const build = app.spec.build;
  const command = app.spec.release?.command;
  return (
    <Section icon={FileText} title={t("appDetail.declTitle")} hint={t("appDetail.declHint")}>
      <CardContent className="flex flex-col gap-5">
        <Facts
          items={[
            [
              t("appDetail.declBuild"),
              build ? (
                <Untrusted text={t("appDetail.declBuildDockerfile", { path: build.dockerfile })} source="build" />
              ) : (
                <span className="text-muted-foreground">{t("appDetail.declNoBuild")}</span>
              ),
            ],
            command ? [t("appDetail.declReleaseCommand"), <Untrusted text={command.join(" ")} source="release-command" mono />] : ["", undefined],
          ]}
        />
        <ul className="grid gap-4 lg:grid-cols-2">
          {Object.entries(app.spec.services).map(([name, service]) => {
            const env = envSummary(service.env);
            return (
              <li key={name} className="rounded-lg border bg-muted/20 p-4">
                <h3 className="mb-3 text-sm font-semibold">
                  <Untrusted text={name} source="service" />
                </h3>
                <Facts
                  className="sm:grid-cols-2 lg:grid-cols-2"
                  items={[
                    [t("appDetail.declServiceType"), `${service.type} · ${service.availability}`],
                    [
                      t("appDetail.declPorts"),
                      service.ports && service.ports.length > 0 ? (
                        <span className="font-mono text-[0.8125rem]">{service.ports.map((p) => `${p.name}:${p.port}/${p.protocol}`).join(", ")}</span>
                      ) : (
                        <span className="text-muted-foreground">{t("appDetail.declNoPorts")}</span>
                      ),
                    ],
                    [
                      t("appDetail.colHealth"),
                      service.probes?.readiness ? (
                        <span className="font-mono text-[0.8125rem]">
                          {t("appDetail.readinessProbe", { path: service.probes.readiness.httpGet?.path ?? "tcp" })}
                        </span>
                      ) : (
                        <span className="text-warning">{t("appDetail.weakHealth")}</span>
                      ),
                    ],
                    [
                      t("appDetail.declResources"),
                      <span className="font-mono text-[0.8125rem]">
                        {`${service.resources?.requests?.cpu ?? "—"} · ${service.resources?.requests?.memory ?? "—"} / ${service.resources?.limits?.cpu ?? "—"} · ${service.resources?.limits?.memory ?? "—"}`}
                      </span>,
                    ],
                    [
                      t("appDetail.declEnv"),
                      <span className="flex flex-col gap-0.5" title={t("appDetail.declEnvKeys")}>
                        <span>{t("appDetail.declEnvCounts", { values: env.values.length, secrets: env.secrets.length })}</span>
                        {env.values.length + env.secrets.length > 0 ? (
                          <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                            {[...env.values, ...env.secrets].map((k, i) => (
                              <span key={k}>
                                {i > 0 ? ", " : ""}
                                <Untrusted text={k} source="env-key" />
                              </span>
                            ))}
                          </span>
                        ) : null}
                      </span>,
                    ],
                    [
                      t("appDetail.declVolumes"),
                      service.volumes && service.volumes.length > 0 ? (
                        <span className="font-mono text-[0.8125rem]">{service.volumes.map((v) => v.mountPath).join(", ")}</span>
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
      </CardContent>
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
  params: PageProps<"app">["params"];
  assignmentsLoaded: boolean;
}) {
  const { t, formatNumber } = useI18n();
  return (
    <Section icon={Layers} title={t("appDetail.reviewTitle")} hint={t("appDetail.reviewHint")}>
      <Table className="min-w-[62rem]">
        <TableCaption className="sr-only">{t("appDetail.reviewTitle")}</TableCaption>
        <TableHeader className="bg-muted/40">
          <TableRow className="hover:bg-transparent">
            <TableHead scope="col" className="pl-6 text-muted-foreground">{t("appDetail.colPlacement")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colGroup")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colPlaced")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colServers")}</TableHead>
            <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colActive")}</TableHead>
            <TableHead scope="col" className="pr-6 text-muted-foreground">{t("appDetail.colHealthy")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow key={row.spec?.name ?? row.ref}>
              <TableCell className="py-3 pl-6 whitespace-normal">
                <span className="flex flex-col gap-0.5">
                  <span className="font-medium">
                    {row.spec ? <Untrusted text={row.spec.name} source="placement" /> : t("appDetail.placementUnnamed")}
                  </span>
                  {row.spec ? (
                    <span className="text-xs text-muted-foreground">
                      <Untrusted text={row.spec.service} source="service" />
                      {" · "}
                      {t("appDetail.spread", { max: row.spec.scheduling?.maxPerServer ?? 1 })}
                    </span>
                  ) : (
                    <Ident value={row.ref} />
                  )}
                  {row.spec?.rollout ? <span className="text-xs text-muted-foreground">{t("appDetail.rollout", { mode: row.spec.rollout.mode })}</span> : null}
                  {row.spec?.scheduling?.require ? (
                    <span className="text-xs text-muted-foreground">
                      {t("appDetail.requires", { labels: Object.entries(row.spec.scheduling.require).map(([k, v]) => `${k}=${v}`).join(", ") })}
                    </span>
                  ) : null}
                  {row.spec?.scheduling?.serverRef ? <span className="text-xs text-muted-foreground">{t("appDetail.pinnedServer")}</span> : null}
                </span>
              </TableCell>
              <TableCell>{row.spec ? <Ident value={row.spec.groupRef} /> : "—"}</TableCell>
              <TableCell className="tabular-nums">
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
                        <Link
                          to={{ name: "server", params: { org: params.org, server: a.spec.serverRef } }}
                          className="font-mono text-[0.8125rem] underline-offset-4 hover:underline"
                        >
                          <Ident value={a.spec.serverRef} />
                        </Link>
                        <span className="text-xs text-muted-foreground">{t("appDetail.slot", { slot: a.spec.slot })}</span>
                        <PhaseBadge phase={a.status.phase} />
                      </li>
                    ))}
                  </ul>
                )}
              </TableCell>
              <TableCell><RevisionRef uid={row.activeRevision} names={names} /></TableCell>
              <TableCell className="pr-6"><RevisionRef uid={row.lastHealthyRevision} names={names} /></TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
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
  params: PageProps<"app">["params"];
}) {
  const { t, formatNumber } = useI18n();
  const shown = detail.releases.items.slice(0, RELEASES_SHOWN);
  return (
    <Section
      icon={Package}
      title={t("appDetail.releasesTitle")}
      hint={t("appDetail.releasesHint")}
      badge={
        <Badge variant="secondary" className="tabular-nums">
          {formatNumber(detail.releases.items.length)}
        </Badge>
      }
    >
      {shown.length === 0 ? (
        <CardContent>
          <EmptyState icon={Package} command="codename app deploy">
            {t("appDetail.releasesEmpty")}
          </EmptyState>
        </CardContent>
      ) : (
        <Table className="min-w-[36rem]">
          <TableCaption className="sr-only">{t("appDetail.releasesTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className="pl-6 text-muted-foreground">{t("appDetail.colRelease")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colRevision")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colPhase")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("appDetail.colCreated")}</TableHead>
              <TableHead scope="col" className="pr-6 text-right text-muted-foreground">{t("appDetail.colOpen")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {shown.map((release) => (
              <TableRow key={release.metadata.uid}>
                <TableCell className="py-3 pl-6 font-medium"><Untrusted text={release.metadata.name} source="release" /></TableCell>
                <TableCell><RevisionRef uid={release.spec.revisionRef} names={names} /></TableCell>
                <TableCell><PhaseBadge phase={release.status.phase} /></TableCell>
                <TableCell className="text-muted-foreground tabular-nums"><Time value={release.metadata.createdAt} /></TableCell>
                <TableCell className="pr-6 text-right">
                  <Button asChild variant="ghost" size="sm">
                    <Link to={{ name: "release", params: { ...params, release: release.metadata.uid } }}>
                      {t("appDetail.openRelease")}
                      <ChevronRight />
                    </Link>
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Section>
  );
}
