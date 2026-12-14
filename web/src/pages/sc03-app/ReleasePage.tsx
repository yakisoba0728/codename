// SC-03 release (docs/design/05-ux.md §9, §5.4, §8.1): one release with its
// revision, per-placement and per-target state, timing and how to roll back.
// Read-only: the rollback is shown as the CLI commands, never as a button.
import { Info, Layers, Package, RotateCcw, Server } from "lucide-react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Command } from "@/components/Command";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash, YesNo } from "@/components/Values";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, rollbackBody, routeScope } from "@/lib/cli";
import { loadReleaseDetail, placementNames, rollbackCandidates, type ReleaseDetail } from "./app";
import { RevisionRef } from "./parts";

type ReleaseParams = PageProps<"release">["params"];

export function ReleasePage({ params }: PageProps<"release">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const detail = useApi(
    (signal) => loadReleaseDetail(client, params, signal),
    [client, params.org, params.project, params.env, params.app, params.release],
  );
  const appParams = { org: params.org, project: params.project, env: params.env, app: params.app };
  const release = detail.status === "ready" ? detail.data.release : undefined;

  return (
    <>
      <PageHeader
        title={release ? <UntrustedText text={release.metadata.name} source="release" /> : t("screen.release")}
        badges={release ? <PhaseBadge phase={release.status.phase} /> : null}
        screen="SC-03"
        icon={Package}
        description={t("release.description")}
        back={{ to: { name: "app", params: appParams }, label: t("screen.app") }}
        actions={<RefreshButton onClick={detail.reload} />}
      />
      <AsyncContent state={detail}>{(data) => <ReleaseBody detail={data} params={params} />}</AsyncContent>
    </>
  );
}

function ReleaseBody({ detail, params }: { detail: ReleaseDetail; params: ReleaseParams }) {
  const { t, formatNumber } = useI18n();
  const { release, app, revision } = detail;
  const specPlacements = app?.spec.placements ?? [];
  const placementLabels = placementNames(release.spec.placementRefs, detail.assignments?.items ?? [], specPlacements);
  // revisionNames lists every revision of the app, so placements that run an older revision resolve too.
  const names = detail.revisionNames;
  const candidates = rollbackCandidates(release);

  return (
    <>
      <Section icon={Info} title={t("release.summaryTitle")}>
        <Facts
          items={[
            [
              t("release.app"),
              app ? (
                <TextLink
                  key="app"
                  to={{ name: "app", params: { org: params.org, project: params.project, env: params.env, app: params.app } }}
                >
                  <UntrustedText text={app.metadata.name} source="application" />
                </TextLink>
              ) : (
                <Ident key="app" value={params.app} />
              ),
            ],
            [t("release.revision"), <RevisionRef key="revision" uid={release.spec.revisionRef} names={names} />],
            [t("release.placementCount"), <span key="placements" className="tabular-nums">{formatNumber(release.spec.placementRefs.length)}</span>],
            [t("release.sourceSha"), revision?.spec.sourceSha ? <Ident key="sha" value={revision.spec.sourceSha} /> : undefined],
            [t("release.specDigest"), revision ? <Ident key="digest" value={revision.spec.specDigest} /> : undefined],
            [
              t("release.artifacts"),
              revision ? (
                <span key="artifacts" className="flex flex-wrap gap-x-2">
                  {revision.spec.artifactRefs.map((a) => (
                    <Ident key={a} value={a} />
                  ))}
                </span>
              ) : undefined,
            ],
            [
              t("release.generation"),
              <span key="generation" className="tabular-nums">
                {release.status.observedGeneration} / {release.metadata.generation}
              </span>,
            ],
            [t("release.createdAt"), <Time key="created" value={release.metadata.createdAt} mode="both" />],
            [t("release.updatedAt"), <Time key="updated" value={release.metadata.updatedAt} mode="both" />],
          ]}
        />
        {app === undefined ? <PartialNote>{t("release.detailUnavailable")}</PartialNote> : null}
      </Section>

      <ConditionsSection conditions={release.status.conditions} title={t("release.conditionsTitle")} />
      <PlacementsSection detail={detail} labels={placementLabels} />
      <TargetsSection detail={detail} params={params} />
      <RollbackSection candidates={candidates} params={params} />
    </>
  );
}

function PlacementsSection({ detail, labels }: { detail: ReleaseDetail; labels: ReadonlyMap<string, string> }) {
  const { t } = useI18n();
  const states = detail.release.status.placements ?? [];
  return (
    <Section
      icon={Layers}
      title={t("release.placementsTitle")}
      description={t("release.placementsHint")}
      count={states.length}
      flush
    >
      {states.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("release.placementsEmpty")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("release.placementsTitle")}
          minWidth="min-w-[40rem]"
          columns={[
            { label: t("release.colPlacement") },
            { label: t("release.colNote") },
            { label: t("release.colActive") },
            { label: t("release.colHealthy") },
          ]}
        >
          {states.map((state) => {
            const label = labels.get(state.placementRef);
            const differs = state.lastHealthyRevision !== undefined && state.lastHealthyRevision !== state.activeRevision;
            return (
              <TableRow key={state.placementRef}>
                <TableCell className="whitespace-normal">
                  <span className="flex flex-col gap-0.5">
                    <span className="font-medium">
                      {label !== undefined ? (
                        <UntrustedText text={label} source="placement" />
                      ) : (
                        t("release.unnamedPlacement")
                      )}
                    </span>
                    <Ident value={state.placementRef} className="text-xs text-muted-foreground" />
                  </span>
                </TableCell>
                <TableCell>
                  {differs ? (
                    <ToneBadge tone="warn">{t("release.differs")}</ToneBadge>
                  ) : (
                    <ToneBadge tone="neutral">{t("release.same")}</ToneBadge>
                  )}
                </TableCell>
                <TableCell>
                  <RevisionRef uid={state.activeRevision} names={detail.revisionNames} />
                </TableCell>
                <TableCell>
                  <RevisionRef uid={state.lastHealthyRevision} names={detail.revisionNames} />
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
    </Section>
  );
}

function TargetsSection({ detail, params }: { detail: ReleaseDetail; params: ReleaseParams }) {
  const { t } = useI18n();
  const endpoints = detail.release.status.targets ?? [];
  return (
    <Section
      icon={Server}
      title={t("release.targetsTitle")}
      description={t("release.targetsHint")}
      count={endpoints.length}
      flush
    >
      {endpoints.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("release.targetsEmpty")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("release.targetsTitle")}
          minWidth="min-w-[48rem]"
          columns={[
            { label: t("release.colTarget") },
            { label: t("release.colEndpointPhase") },
            { label: t("release.colReady") },
            { label: t("release.colServing") },
            { label: t("release.colEndpointRevision") },
            { label: t("release.colObserved") },
          ]}
        >
          {endpoints.map((endpoint) => {
            const target = detail.targets.get(endpoint.targetRef);
            const serverRef = target?.spec.serverRef;
            const clusterRef = target?.spec.clusterRef;
            return (
              <TableRow key={endpoint.targetRef}>
                <TableCell className="whitespace-normal">
                  <span className="flex flex-col gap-0.5">
                    {serverRef !== undefined ? (
                      <span className="flex items-baseline gap-1.5">
                        <span className="text-xs text-muted-foreground">{t("release.kindServer")}</span>
                        <TextLink to={{ name: "server", params: { org: params.org, server: serverRef } }}>
                          <Ident value={serverRef} />
                        </TextLink>
                      </span>
                    ) : clusterRef !== undefined ? (
                      <span className="flex items-baseline gap-1.5">
                        <span className="text-xs text-muted-foreground">{t("release.kindCluster")}</span>
                        <TextLink to={{ name: "cluster", params: { org: params.org, cluster: clusterRef } }}>
                          <Ident value={clusterRef} />
                        </TextLink>
                      </span>
                    ) : (
                      <span className="text-xs text-muted-foreground">{t("release.targetUnresolved")}</span>
                    )}
                    <Ident value={endpoint.targetRef} className="text-xs text-muted-foreground" />
                  </span>
                </TableCell>
                <TableCell>{endpoint.phase ? <PhaseBadge phase={endpoint.phase} /> : <Dash />}</TableCell>
                <TableCell>
                  <YesNo value={endpoint.ready} yes={t("release.ready")} no={t("release.notReady")} />
                </TableCell>
                <TableCell>
                  <YesNo value={endpoint.serving} yes={t("release.serving")} no={t("release.notServing")} />
                </TableCell>
                <TableCell>
                  <RevisionRef uid={endpoint.revisionRef} names={detail.revisionNames} />
                </TableCell>
                <TableCell className="text-muted-foreground">
                  <Time value={endpoint.observedAt} mode="relative" />
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
    </Section>
  );
}

function RollbackSection({ candidates, params }: { candidates: readonly string[]; params: ReleaseParams }) {
  const { t, formatNumber } = useI18n();
  return (
    <Section icon={RotateCcw} title={t("release.rollbackTitle")} description={t("release.rollbackHint")}>
      <Alert role="note" className="border-info/30 bg-info/5">
        <Info />
        <AlertDescription className="text-foreground">
          {candidates.length > 0
            ? t("release.rollbackCandidates", { count: formatNumber(candidates.length) })
            : t("release.rollbackNoCandidates")}
        </AlertDescription>
      </Alert>
      <ol className="flex min-w-0 flex-col gap-4 text-sm">
        <li className="flex min-w-0 flex-col items-start gap-2">
          {t("release.rollbackStep1")}
          <Command>{cli.releaseRollback(params.app, routeScope(params))}</Command>
          <span className="text-xs text-muted-foreground">{t("release.rollbackPlaceholder")}</span>
          <Code className="text-xs [overflow-wrap:anywhere]">{rollbackBody(candidates.length === 1 ? candidates[0] : undefined)}</Code>
        </li>
        <li className="flex min-w-0 flex-col items-start gap-2">
          {t("release.rollbackStep2")}
          <Command>{cli.planApply()}</Command>
        </li>
      </ol>
      <Facts
        className="sm:grid-cols-2 lg:grid-cols-2"
        items={[
          [
            t("release.rollbackImpact"),
            <span key="impact" className="flex flex-col gap-0.5">
              <Code>rolling</Code>
              <span className="text-xs font-normal text-muted-foreground">{t("release.rollbackImpactText")}</span>
            </span>,
          ],
          [
            t("release.rollbackRisk"),
            <span key="risk" className="flex flex-col gap-0.5">
              <Code>safe</Code>
              <span className="text-xs font-normal text-muted-foreground">{t("release.rollbackRiskText")}</span>
            </span>,
          ],
        ]}
      />
      <SectionNote>{t("release.rollbackData")}</SectionNote>
      <SectionNote>
        {t("release.rollbackBlocked")}{" "}
        <TextLink to={{ name: "operations", query: { org: params.org, app: params.app } }} className="text-foreground">
          {t("release.openOperations")}
        </TextLink>
      </SectionNote>
    </Section>
  );
}
