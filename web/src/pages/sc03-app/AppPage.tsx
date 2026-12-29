// SC-03 app detail (docs/design/05-ux.md §9): current revision and release,
// replicas and health, the declarations the platform supports and the
// placement review. All changes go through the SC-08 plan review.
import { Activity, FileText, Layers, LayoutList, ListChecks, Package, ScrollText, Workflow } from "lucide-react";
import type { Names } from "@/api/names";
import type { Application, Release } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NamedRef, PlacementRef } from "@/components/NamedRef";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { HeaderLink, RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, NotObserved, YesNo } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { appChangeCommand, cli, isHealthPath, isResourceName, portNumber, routeScope } from "@/lib/cli";
import type { Tone } from "@/lib/phase";
import {
  currentRelease,
  activeRevisions,
  envSummary,
  loadAppDetail,
  placementReview,
  replicaTotals,
  serviceHealth,
  type AppDetail,
  type PlacementRow,
  type ServiceHealth,
} from "./app";
import { GitDeployment } from "./GitDeployment";
import { PullRequestPreviews } from "./PullRequestPreviews";
import { repositoryClaim, treePath, validBranch } from "./gitSource";
import { useAppLabels } from "./labels";
import { RevisionRef, VersionStamp } from "./parts";
import { AppPlanPanel } from "./AppPlanPanel";
import { applicationIssue, dockerLifecycle, hasRuntimeState, planPlacements } from "./plan";
import { usePlanLabels } from "./planLabels";
import { ResultList } from "./ResultList";
import { editableKeys, supportedProbe, validCpu, validMemory } from "./serviceSettings";
import { declaredImage, revisionFields, revisionIssue, type Versions } from "./versions";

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
      <AsyncContent state={detail}>{(data) => <AppBody detail={data} params={params} reload={detail.reload} />}</AsyncContent>
    </>
  );
}

function AppBody({ detail, params, reload }: { detail: AppDetail; params: AppParams; reload: () => void }) {
  const { t, formatNumber } = useI18n();
  const { app, releases, versions, assignments } = detail;
  const release = currentRelease(releases.items);
  const services = serviceHealth(app);
  const rows = placementReview(app, releases.items, assignments?.items ?? []);
  const never = releases.items.length === 0 && (app.status.phase === "Pending" || app.status.observedGeneration === 0);
  const placements = planPlacements(app, rows);
  const copy = usePlanLabels();
  const picked = placements?.length === 1 && !applicationIssue(app, params) ? placements[0] : undefined;
  const lifecycle = picked && dockerLifecycle(detail, picked);
  const status = lifecycle === "retryResume" ? copy.resumeOutstanding
    : picked?.replicas === 0 && hasRuntimeState(detail)
      ? lifecycle === "resume" ? copy.stoppedVerified : lifecycle === "retryStop"
        ? copy.stopOutstanding(picked.state!.assignments.length) : copy.stopUnverified
      : undefined;
  const candidates = applicationIssue(app, params) ? [] : placements?.flatMap(({ replicas, state }) =>
    replicas > 0 && state?.rollbackRevision ? [state] : []) ?? [];
  const single = candidates.length === 1 ? candidates[0] : undefined;
  const rollback = single?.rollbackRevision && !revisionIssue(versions, single.rollbackRevision, undefined)
    ? appChangeCommand(routeScope(params), params.app, app.metadata.generation, {
      kind: "rollback", placement: single.ref, revision: single.rollbackRevision,
    }) : undefined;

  return (
    <>
      <Summary detail={detail} rows={rows} services={services} params={params} />
      {status ? (
        <NextStep>{status}{" "}
          <TextLink to={{ name: "operations", query: { org: params.org, app: params.app } }}>{t("appDetail.openOperations")}</TextLink>
        </NextStep>
      ) : never ? (
        <NextStep command={cli.appDeployHelp()}>{t("appDetail.nextFirstDeploy")}</NextStep>
      ) : release && candidates.length > 0 ? (
        <NextStep command={rollback}>
          {t("appDetail.nextRollback", { count: formatNumber(candidates.length) })}{" "}
          {single || candidates.every((row) => row.inCurrentRelease) ? (
            <TextLink to={{ name: "release", params: { ...params, release: single?.releaseRef ?? release.metadata.uid } }}>
              {t("appDetail.openRelease")}
            </TextLink>
          ) : null}
          {single ? (
            <span className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1">
              <PlacementRef uid={single.ref} name={single.name} />
              <VersionStamp uid={single.activeRevision} versions={versions} />
              <span aria-hidden="true">→</span>
              <span className="sr-only">{t("release.colRollback")}</span>
              <VersionStamp uid={single.rollbackRevision} versions={versions} />
            </span>
          ) : null}
        </NextStep>
      ) : release ? (
        <NextStep command={cli.appDeployHelp()}>{t("appDetail.nextNoRollback")}</NextStep>
      ) : (
        <NextStep>{t("appDetail.nextChange")}</NextStep>
      )}
      <AppPlanPanel key={`${app.metadata.uid}/${app.metadata.generation}/${release?.metadata.uid ?? ""}`}
        detail={detail} params={params} placements={placements} reload={reload} />
      <PullRequestPreviews app={app} scope={params} />
      <ConditionsSection
        conditions={app.status.conditions}
        title={t("appDetail.conditionsTitle")}
        description={t("appDetail.conditionsHint")}
      />
      <ServicesSection services={services} serverNames={detail.serverNames} params={params} />
      <ReviewSection
        rows={rows}
        versions={versions}
        serverNames={detail.serverNames}
        params={params}
        assignments={assignments}
      />
      <DeclaredPlacementsSection app={app} serverNames={detail.serverNames} groupNames={detail.groupNames} params={params} />
      <ReleasesSection detail={detail} params={params} />
      <DeclarationsSection app={app} />
    </>
  );
}

function displaySource(source: Application["spec"]["source"]) {
  const git = source?.git;
  const context = git?.context || ".";
  if (git && !source.image && repositoryClaim(git.url) && validBranch(git.ref) && treePath(context, true)) {
    return { git: { ref: git.ref, url: git.url, context } };
  }
  if (!git && source?.image && declaredImage(source.image)) return { image: source.image };
  return undefined;
}

function Summary({
  detail,
  rows,
  services,
  params,
}: {
  detail: AppDetail;
  rows: readonly PlacementRow[];
  services: readonly ServiceHealth[];
  params: AppParams;
}) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const { app, releases, versions } = detail;
  const release = currentRelease(releases.items);
  const current = activeRevisions(rows);
  const totals = replicaTotals(services);
  const source = displaySource(app.spec.source);

  return (
    <Section icon={Activity} title={t("appDetail.summaryTitle")} description={t("appDetail.summaryHint")}>
      <Facts
        items={[
          [
            t("appDetail.currentRevision"),
            current.active.length === 0 ? (
              release ? <NotObserved /> : <span className="text-muted-foreground">{t("appDetail.noRevision")}</span>
            ) : (
              <span className="flex flex-wrap items-center gap-x-2 gap-y-1" title={current.mixed ? t("appDetail.mixedRevisions") : undefined}>
                {current.active.map((uid) => (
                  <VersionStamp key={uid} uid={uid} versions={versions} />
                ))}
                {current.mixed ? <PhaseBadge phase="Mixed" /> : null}
              </span>
            ),
          ],
          [
            labels.requested,
            release && (current.mixed || current.active[0] !== release.spec.revisionRef) ? (
              <VersionStamp uid={release.spec.revisionRef} versions={versions} />
            ) : undefined,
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
              {services.some((service) => service.ready !== undefined) ? formatNumber(totals.ready) : "—"} / {formatNumber(totals.desired)}
            </span>,
          ],
          [
            t("appDetail.source"),
            source?.git ? (
              <span className="flex flex-col gap-0.5">
                <span>{t("appDetail.sourceGit", { ref: source.git.ref, context: source.git.context ?? "." })}</span>
                <UntrustedText text={source.git.url} source="source" mono className="text-[0.8125rem] font-normal text-muted-foreground" />
                <GitDeployment app={app} />
              </span>
            ) : source?.image ? (
              <span className="flex flex-col gap-0.5">
                <span>{t("appDetail.sourceImage")}</span>
                <UntrustedText text={source.image} source="source" mono className="text-[0.8125rem] font-normal text-muted-foreground" />
              </span>
            ) : (
              <span className="text-muted-foreground">{t(app.spec.source ? "appDetail.declHidden" : "appDetail.sourceNone")}</span>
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
      {app.status.observedGeneration < app.metadata.generation ? <PartialNote>{labels.stale}</PartialNote> : null}
    </Section>
  );
}

/** Service health is derived by the screen, not an API phase, so it gets a tone and words of its own. */
const HEALTH = {
  ok: { tone: "ok", key: "appDetail.healthOk" },
  partial: { tone: "warn", key: "appDetail.healthPartial" },
  none: { tone: "bad", key: "appDetail.healthNone" },
  zero: { tone: "neutral", key: "appDetail.healthZero" },
  unobserved: { tone: "neutral", key: "appDetail.healthUnobserved" },
} as const satisfies Record<ServiceHealth["state"], { tone: Tone; key: string }>;

function ServicesSection({
  services,
  serverNames,
  params,
}: {
  services: readonly ServiceHealth[];
  serverNames: Names;
  params: AppParams;
}) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const pods = services.flatMap((s) => (s.observation?.pods ?? []).map((pod) => ({ service: s.name, pod })));
  const readyPods = pods.filter(({ pod }) => pod.ready).length;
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
            { label: t("appDetail.openServiceLogs"), hidden: true },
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
                <TableCell className="text-right">
                  <RowLink to={{ name: "logs", params, query: { service: s.name } }}>{t("appDetail.openServiceLogs")}</RowLink>
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
      {pods.length > 0 ? (
        <div className="border-t">
          <div className="flex flex-wrap items-center gap-2 px-5 pt-4 pb-2">
            <h3 className="text-sm font-medium">{t("appDetail.podsTitle")}</h3>
            <ToneBadge tone={readyPods === pods.length ? "ok" : "warn"}>
              {labels.readyCount(formatNumber(readyPods), formatNumber(pods.length))}
            </ToneBadge>
          </div>
          <ResultList
            rows={pods}
            searchLabel={labels.searchPods}
            fields={({ service, pod }) => [service, pod.id, pod.phase, pod.nodeRef, pod.nodeRef && serverNames.get(pod.nodeRef), pod.diagnostic?.text]}
            filters={[
              { key: "not-ready", label: t("appDetail.notReady"), matches: ({ pod }) => !pod.ready },
              { key: "failed", label: labels.failed, matches: ({ pod }) => pod.phase === "Failed" },
              { key: "restarts", label: labels.restarted, matches: ({ pod }) => (pod.restarts ?? 0) > 0 },
            ]}
          >
            {(shown) => (
              <DataTable
                caption={t("appDetail.podsTitle")}
                minWidth="min-w-[48rem]"
                columns={[
                  { label: t("appDetail.colPod") },
                  { label: t("appDetail.colPodPhase") },
                  { label: t("appDetail.colHealth") },
                  { label: t("appDetail.colService") },
                  { label: t("appDetail.colNode") },
                  { label: t("appDetail.colRestarts"), align: "right" },
                  { label: t("appDetail.colObserved") },
                  { label: t("appDetail.openServiceLogs"), hidden: true },
                ]}
              >
                {shown.map(({ service, pod }) => (
                  <TableRow key={`${service}/${pod.id}`}>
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
                          <UntrustedText block={pod.diagnostic} className="text-xs text-muted-foreground" />
                        ) : null}
                      </span>
                    </TableCell>
                    <TableCell>
                      <UntrustedText text={service} source="service" />
                    </TableCell>
                    <TableCell>
                      {/* A Docker node is a server UID; a Kubernetes node is not in the server list and stays a plain value. */}
                      <NamedRef
                        uid={pod.nodeRef}
                        name={pod.nodeRef === undefined ? undefined : serverNames.get(pod.nodeRef)}
                        source="server"
                        to={pod.nodeRef !== undefined && serverNames.has(pod.nodeRef) ? { name: "server", params: { org: params.org, server: pod.nodeRef } } : undefined}
                      />
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{pod.restarts === undefined ? <Dash /> : formatNumber(pod.restarts)}</TableCell>
                    <TableCell className="text-muted-foreground"><Time value={pod.observedAt} mode="relative" /></TableCell>
                    <TableCell className="text-right">
                      <RowLink to={{ name: "logs", params, query: { service } }}>{t("appDetail.openServiceLogs")}</RowLink>
                    </TableCell>
                  </TableRow>
                ))}
              </DataTable>
            )}
          </ResultList>
        </div>
      ) : services.some((s) => s.state === "partial" || s.state === "none") ? (
        <SectionNote className="border-t px-5 py-3">{labels.noPods}</SectionNote>
      ) : null}
    </Section>
  );
}

function DeclarationsSection({ app }: { app: Application }) {
  const { t } = useI18n();
  const dockerfile = app.spec.build?.dockerfile ?? "Dockerfile";
  const build = app.spec.build?.strategy === "dockerfile" && treePath(dockerfile) ? { dockerfile } : undefined;
  const hidden = t("appDetail.declHidden");
  const quantity = (value: string | undefined, valid: (value: string) => boolean) =>
    value === undefined ? "—" : typeof value === "string" && valid(value) ? value : "…";
  return (
    <Section icon={FileText} title={t("appDetail.declTitle")} description={t("appDetail.declHint")}>
      <Facts
        items={[
          [
            t("appDetail.declBuild"),
            build ? (
              <UntrustedText text={t("appDetail.declBuildDockerfile", { path: build.dockerfile ?? "Dockerfile" })} source="build" />
            ) : (
              <span className="text-muted-foreground">{app.spec.build ? hidden : t("appDetail.declNoBuild")}</span>
            ),
          ],
          app.spec.release
            ? [
                t("appDetail.declReleaseCommand"),
                <span key="command" className="text-muted-foreground">{hidden}</span>,
              ]
            : ["", undefined],
        ]}
      />
      <ul className="grid gap-4 lg:grid-cols-2">
        {Object.entries(app.spec.services).map(([name, service]) => {
          const env = envSummary(service.env);
          const keys = editableKeys(service);
          const { limits, requests } = service.resources ?? {};
          const ports = service.ports;
          const validPorts = ports?.every((p) => isResourceName(p.name) && Number.isInteger(p.port) &&
            portNumber(String(p.port)) && (p.protocol === "http" || p.protocol === "tcp"));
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
                    ports?.length ? (
                      <Code key="ports">{validPorts ? ports.map((p) => `${p.name}:${p.port}/${p.protocol}`).join(", ") : hidden}</Code>
                    ) : (
                      <span className="text-muted-foreground">{t("appDetail.declNoPorts")}</span>
                    ),
                  ],
                  [
                    t("appDetail.colHealth"),
                    !supportedProbe(service) ? <span key="probe" className="text-muted-foreground">{hidden}</span> : service.probes?.readiness ? (
                      <Code key="probe">{t("appDetail.readinessProbe", { path: service.probes.readiness.httpGet?.path ?? "tcp" })}</Code>
                    ) : (
                      <span className="text-warning">{t("appDetail.weakHealth")}</span>
                    ),
                  ],
                  [
                    t("appDetail.declResources"),
                    <Code key="resources">
                      {quantity(requests?.cpu, validCpu)} · {quantity(requests?.memory, validMemory)} / {quantity(limits?.cpu, validCpu)} · {quantity(limits?.memory, validMemory)}
                    </Code>,
                  ],
                  [
                    t("appDetail.declEnv"),
                    <span key="env" className="flex flex-col gap-0.5" title={t("appDetail.declEnvKeys")}>
                      <span>{t("appDetail.declEnvCounts", { values: env.values.length, secrets: env.secrets.length })}</span>
                      {keys.length > 0 ? (
                        <span className="text-xs font-normal text-muted-foreground [overflow-wrap:anywhere]">
                          {keys.map((k, i) => (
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
                      <Code key="volumes">{service.volumes.map((v) => isHealthPath(v.mountPath) ? v.mountPath : "…").join(", ")}</Code>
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
  versions,
  serverNames,
  params,
  assignments,
}: {
  rows: readonly PlacementRow[];
  versions: Versions;
  serverNames: Names;
  params: AppParams;
  assignments: AppDetail["assignments"];
}) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const partial = assignments?.complete === false;
  return (
    <Section
      icon={Layers}
      title={t("appDetail.reviewTitle")}
      description={t("appDetail.reviewHint")}
      count={rows.length > 0 ? rows.length : undefined}
      flush
    >
      {partial ? (
        <SectionBody className="border-b py-3">
          <PartialNote>{labels.partialAssignments}</PartialNote>
        </SectionBody>
      ) : null}
      {rows.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("appDetail.placementNoRef")}</SectionNote>
        </SectionBody>
      ) : (
        <ResultList
          rows={rows}
          searchLabel={labels.searchPlacements}
          fields={(row) => [
            row.ref, row.name,
            ...row.assignments.flatMap((a) => [a.spec.serverRef, serverNames.get(a.spec.serverRef)]),
            ...[row.activeRevision, row.lastHealthyRevision, row.rollbackRevision].flatMap((uid) => uid ? revisionFields(versions, uid) : []),
          ]}
          filters={[
            { key: "candidate", label: labels.candidate, matches: (row) => !!row.rollbackRevision },
            { key: "old", label: t("appDetail.placementOld"), matches: (row) => !row.inCurrentRelease },
          ]}
        >
          {(shown) => (
            <DataTable
              caption={t("appDetail.reviewTitle")}
              minWidth="min-w-[48rem]"
              columns={[
                { label: t("appDetail.colPlacement") },
                { label: t("appDetail.colPlaced"), align: "right" },
                { label: t("appDetail.colServers") },
                { label: t("appDetail.colActive") },
                { label: t("appDetail.colHealthy") },
                { label: t("release.colRollback") },
              ]}
            >
              {shown.map((row) => (
                <TableRow key={row.ref}>
                  <TableCell className="whitespace-normal">
                    <span className="flex flex-col items-start gap-1">
                      <PlacementRef uid={row.ref} name={row.name} />
                      {row.inCurrentRelease ? null : <ToneBadge tone="neutral">{t("appDetail.placementOld")}</ToneBadge>}
                    </span>
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {!assignments || (partial && !row.assignments.length) ? <Dash /> : <>{partial ? "≥ " : ""}{formatNumber(row.assignments.length)}</>}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {!assignments ? (
                      <span className="text-xs text-muted-foreground">{t("appDetail.reviewUnavailable")}</span>
                    ) : partial && !row.assignments.length ? (
                      <NotObserved />
                    ) : row.assignments.length === 0 ? (
                      <span className="text-xs text-muted-foreground">{t("appDetail.reviewNoServers")}</span>
                    ) : (
                      <ul className="flex flex-col gap-2">
                        {row.assignments.map((a) => (
                          <li key={a.metadata.uid} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                            <NamedRef
                              uid={a.spec.serverRef}
                              name={serverNames.get(a.spec.serverRef)}
                              source="server"
                              to={{ name: "server", params: { org: params.org, server: a.spec.serverRef } }}
                            />
                            <span className="text-xs text-muted-foreground">{t("appDetail.slot", { slot: a.spec.slot })}</span>
                            <PhaseBadge phase={a.status.phase} />
                          </li>
                        ))}
                      </ul>
                    )}
                  </TableCell>
                  <TableCell>
                    <VersionStamp uid={row.activeRevision} versions={versions} />
                  </TableCell>
                  <TableCell>
                    <RevisionRef uid={row.lastHealthyRevision} names={versions.names} />
                  </TableCell>
                  <TableCell>
                    <VersionStamp uid={row.rollbackRevision} versions={versions} />
                  </TableCell>
                </TableRow>
              ))}
            </DataTable>
          )}
        </ResultList>
      )}
    </Section>
  );
}

/**
 * The placements the app declares (name, service, replicas, group, rules).
 * The review above names its rows with the same names
 * (ApplicationStatus.placements).
 */
function DeclaredPlacementsSection({
  app,
  serverNames,
  groupNames,
  params,
}: {
  app: Application;
  serverNames: Names;
  groupNames: Names;
  params: AppParams;
}) {
  const { t, formatNumber } = useI18n();
  const placements = app.spec.placements;
  return (
    <Section
      icon={LayoutList}
      title={t("appDetail.placementsDeclTitle")}
      description={t("appDetail.placementsDeclHint")}
      count={placements.length > 0 ? placements.length : undefined}
      flush
    >
      {placements.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("appDetail.placementsDeclNone")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("appDetail.placementsDeclTitle")}
          minWidth="min-w-[48rem]"
          columns={[
            { label: t("appDetail.colDeclName") },
            { label: t("appDetail.colService") },
            { label: t("appDetail.colDeclReplicas"), align: "right" },
            { label: t("appDetail.colGroup") },
            { label: t("appDetail.colRules") },
          ]}
        >
          {placements.map((p) => (
            <TableRow key={p.name}>
              <TableCell className="whitespace-normal font-medium">
                <UntrustedText text={p.name} source="placement" />
              </TableCell>
              <TableCell>
                <UntrustedText text={p.service} source="service" />
              </TableCell>
              <TableCell className="text-right tabular-nums">{formatNumber(p.replicas)}</TableCell>
              <TableCell className="whitespace-normal">
                <NamedRef uid={p.groupRef} name={groupNames.get(p.groupRef)} source="placement-group" />
              </TableCell>
              <TableCell className="whitespace-normal">
                <span className="flex flex-col gap-0.5 text-xs text-muted-foreground">
                  <span>{t("appDetail.spread", { max: p.scheduling?.maxPerServer ?? 1 })}</span>
                  {p.rollout ? <span>{t("appDetail.rollout", { mode: p.rollout.mode ?? "trafficGated" })}</span> : null}
                  {p.scheduling?.require ? (
                    <span>
                      {t("appDetail.requires", {
                        labels: Object.entries(p.scheduling.require)
                          .map(([k, v]) => `${k}=${v}`)
                          .join(", "),
                      })}
                    </span>
                  ) : null}
                  {p.scheduling?.serverRef ? (
                    <span className="flex flex-wrap items-baseline gap-x-1.5">
                      {t("appDetail.pinnedServer")}
                      <NamedRef
                        uid={p.scheduling.serverRef}
                        name={serverNames.get(p.scheduling.serverRef)}
                        source="server"
                        to={{ name: "server", params: { org: params.org, server: p.scheduling.serverRef } }}
                        className="text-foreground"
                      />
                    </span>
                  ) : null}
                </span>
              </TableCell>
            </TableRow>
          ))}
        </DataTable>
      )}
    </Section>
  );
}

function ReleasesSection({
  detail,
  params,
}: {
  detail: AppDetail;
  params: AppParams;
}) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const { releases, versions } = detail;
  const phases = [...new Set(releases.items.map((r) => r.status.phase))];
  return (
    <Section
      icon={Workflow}
      title={t("appDetail.releasesTitle")}
      description={t("appDetail.releasesHint")}
      count={releases.items.length}
      flush
    >
      {releases.items.length === 0 ? (
        <SectionBody>
          <EmptyState compact icon={Package} command={cli.appDeployHelp()}>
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
          <ResultList<Release>
            rows={releases.items}
            size={10}
            searchLabel={labels.searchReleases}
            fields={(r) => [r.metadata.name, r.metadata.uid, r.status.phase, ...revisionFields(versions, r.spec.revisionRef)]}
            filters={phases.map((phase) => ({
              key: phase, label: phase, matches: (r) => r.status.phase === phase,
            }))}
          >
            {(shown) => (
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
                        <VersionStamp uid={release.spec.revisionRef} versions={versions} />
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
            )}
          </ResultList>
        </>
      )}
    </Section>
  );
}
