// SC-03 release (docs/design/05-ux.md §9, §5.4, §8.1): one release with its
// revision, per-placement and per-target state, timing and how to roll back.
// The app generation and placement's exact recovery revision bind the plan.
import { Info, Layers, Package, RotateCcw, Server } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { writesLocked } from "@/api/changes";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NamedRef, PlacementRef } from "@/components/NamedRef";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Dash, NotObserved, YesNo } from "@/components/Values";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import type { RollbackTarget } from "@/lib/cli";
import { endpointSummary, loadReleaseDetail, placementNames, rollbackCandidates, servingOther, type ReleaseDetail } from "./app";
import { useAppLabels } from "./labels";
import { RevisionRef, VersionNotes, VersionStamp } from "./parts";
import { applicationIssue, planPlacements } from "./plan";
import { ResultList } from "./ResultList";
import { RollbackForm } from "./RollbackForm";
import { inEnvironment, matchesApplication, revisionFields, validRef } from "./versions";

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
      <AsyncContent state={detail}>{(data) => <ReleaseBody detail={data} params={params} reload={detail.reload} />}</AsyncContent>
    </>
  );
}

function ReleaseBody({ detail, params, reload }: { detail: ReleaseDetail; params: ReleaseParams; reload: () => void }) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const { release, app, versions } = detail;
  const revision = versions.revisions.get(release.spec.revisionRef);
  const matches = release.kind === "Release" && release.metadata.uid === params.release &&
    validRef(params.app) && inEnvironment(release, params) && (!app || matchesApplication(app, params));
  const candidates = matches && app ? rollbackCandidates(release, app) : [];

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
            [t("release.revision"), <RevisionRef key="revision" uid={release.spec.revisionRef} names={versions.names} />],
            [t("release.placementCount"), <span key="placements" className="tabular-nums">{formatNumber(release.spec.placementRefs.length)}</span>],
            [t("release.sourceSha"), revision?.spec.sourceSha ? <Ident key="sha" value={revision.spec.sourceSha} /> : undefined],
            [t("release.specDigest"), revision ? <Ident key="digest" value={revision.spec.specDigest} /> : undefined],
            [
              t("release.artifacts"),
              revision?.spec.artifactRefs.length ? (
                <span key="artifacts" className="flex flex-wrap gap-x-2">
                  {revision.spec.artifactRefs.map((uid) => {
                    const artifact = versions.artifacts.get(uid);
                    return (
                      <span key={uid} className="flex min-w-0 flex-col gap-1">
                        <Ident value={uid} />
                        {artifact ? (
                          <>
                            <span className="text-xs text-muted-foreground">{t("planBox.digest")} · {artifact.spec.platforms.join(", ")}</span>
                            <code className="select-all font-mono text-xs [overflow-wrap:anywhere]">{artifact.spec.digest}</code>
                          </>
                        ) : null}
                      </span>
                    );
                  })}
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
        {release.status.observedGeneration < release.metadata.generation ? <PartialNote>{labels.stale}</PartialNote> : null}
        {!revision && versions.revisionCoverage === "complete" ? <PartialNote>{labels.missingRevision}</PartialNote> : null}
        <VersionNotes versions={versions} />
      </Section>

      <ConditionsSection conditions={release.status.conditions} title={t("release.conditionsTitle")} />
      <PlacementsSection detail={detail} candidates={candidates} />
      <TargetsSection detail={detail} params={params} />
      <RollbackSection detail={detail} candidates={candidates} params={params} matches={matches} reload={reload} />
    </>
  );
}

function PlacementsSection({ detail, candidates }: { detail: ReleaseDetail; candidates: readonly RollbackTarget[] }) {
  const { t } = useI18n();
  const states = detail.release.status.placements ?? [];
  const names = placementNames(detail.app);
  const destinations = new Map(candidates.map((target) => [target.placement, target.revision]));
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
            { label: t("release.colRollback") },
          ]}
        >
          {states.map((state) => {
            const comparable = state.activeRevision !== undefined && state.lastHealthyRevision !== undefined;
            return (
              <TableRow key={state.placementRef}>
                <TableCell>
                  <PlacementRef uid={state.placementRef} name={names.get(state.placementRef)} />
                </TableCell>
                <TableCell>
                  {!comparable ? <NotObserved /> : state.lastHealthyRevision !== state.activeRevision ? (
                    <ToneBadge tone="warn">{t("release.differs")}</ToneBadge>
                  ) : (
                    <ToneBadge tone="neutral">{t("release.same")}</ToneBadge>
                  )}
                </TableCell>
                <TableCell>
                  <VersionStamp uid={state.activeRevision} versions={detail.versions} />
                </TableCell>
                <TableCell>
                  <RevisionRef uid={state.lastHealthyRevision} names={detail.versions.names} />
                </TableCell>
                <TableCell>
                  <VersionStamp uid={destinations.get(state.placementRef)} versions={detail.versions} />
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
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const endpoints = detail.release.status.targets ?? [];
  const totals = endpointSummary(detail.release);
  const desired = detail.release.spec.revisionRef;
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
        <>
          <div className="flex flex-wrap items-center gap-2 border-b px-5 py-3">
            <ToneBadge tone={endpoints.length === totals.ready ? "ok" : "warn"}>
              {labels.readyCount(formatNumber(totals.ready), formatNumber(endpoints.length))}
            </ToneBadge>
            {totals.unknown < endpoints.length ? <ToneBadge tone="neutral">{labels.servingCount(formatNumber(totals.serving))}</ToneBadge> : null}
            {totals.unknown ? <ToneBadge tone="neutral">{labels.unknownTraffic(formatNumber(totals.unknown))}</ToneBadge> : null}
            {totals.other ? <span className="text-sm text-warning">{labels.servingOther(formatNumber(totals.other))}</span> : null}
          </div>
          <ResultList
            rows={endpoints}
            searchLabel={labels.searchTargets}
            fields={(e) => {
              const target = detail.targets.get(e.targetRef);
              return [
                e.targetRef, e.phase, target?.metadata.name, target?.spec.serverRef, target?.spec.clusterRef,
                ...(e.revisionRef ? revisionFields(detail.versions, e.revisionRef) : []),
              ];
            }}
            filters={[
              { key: "not-ready", label: t("release.notReady"), matches: (e) => !e.ready },
              { key: "failed", label: labels.failed, matches: (e) => e.phase === "Failed" },
              { key: "not-serving", label: t("release.notServing"), matches: (e) => e.serving === false },
              { key: "unknown", label: labels.noTrafficInfo, matches: (e) => e.serving === undefined },
              { key: "other", label: labels.otherRevision, matches: (e) => servingOther(e, desired) },
            ]}
          >
            {(shown) => (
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
                {shown.map((endpoint, index) => {
                  const target = detail.targets.get(endpoint.targetRef);
                  const serverRef = target?.spec.serverRef;
                  const clusterRef = target?.spec.clusterRef;
                  return (
                    <TableRow key={`${endpoint.targetRef}/${index}`}>
                      <TableCell className="whitespace-normal">
                        <span className="flex flex-col gap-1">
                          {serverRef !== undefined ? (
                            <span className="flex items-start gap-1.5">
                              <span className="pt-px text-xs text-muted-foreground">{t("release.kindServer")}</span>
                              <NamedRef
                                uid={serverRef}
                                name={target?.metadata.name}
                                source="server"
                                to={{ name: "server", params: { org: params.org, server: serverRef } }}
                              />
                            </span>
                          ) : clusterRef !== undefined ? (
                            <span className="flex items-start gap-1.5">
                              <span className="pt-px text-xs text-muted-foreground">{t("release.kindCluster")}</span>
                              <NamedRef
                                uid={clusterRef}
                                name={target?.metadata.name}
                                source="cluster"
                                to={{ name: "cluster", params: { org: params.org, cluster: clusterRef } }}
                              />
                            </span>
                          ) : (
                            <>
                              <span className="text-xs text-muted-foreground">{t("release.targetUnresolved")}</span>
                              <Ident value={endpoint.targetRef} className="text-xs text-muted-foreground" />
                            </>
                          )}
                        </span>
                      </TableCell>
                      <TableCell>{endpoint.phase ? <PhaseBadge phase={endpoint.phase} /> : <Dash />}</TableCell>
                      <TableCell>
                        <YesNo value={endpoint.ready} yes={t("release.ready")} no={t("release.notReady")} />
                      </TableCell>
                      <TableCell>
                        {endpoint.serving === undefined ? <NotObserved /> : (
                          <YesNo value={endpoint.serving} yes={t("release.serving")} no={t("release.notServing")} />
                        )}
                      </TableCell>
                      <TableCell>
                        <VersionStamp uid={endpoint.revisionRef} versions={detail.versions} />
                        {servingOther(endpoint, desired) ? <span className="text-xs text-warning">{labels.otherRevision}</span> : null}
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        <Time value={endpoint.observedAt} mode="relative" />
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

function RollbackSection({ detail, candidates, params, matches, reload }: {
  detail: ReleaseDetail;
  candidates: readonly RollbackTarget[];
  params: ReleaseParams;
  matches: boolean;
  reload: () => void;
}) {
  const { t, formatNumber } = useI18n();
  const labels = useAppLabels();
  const [open, setOpen] = useState(true);
  const reopen = useRef<HTMLButtonElement>(null);
  const form = useRef<HTMLDivElement>(null);
  const moved = useRef(false);
  useLayoutEffect(() => {
    if (!moved.current) return;
    if (open) form.current?.querySelector<HTMLElement>('select, button[type="submit"]:enabled')?.focus();
    else reopen.current?.focus();
  }, [open]);
  const { app, versions, release } = detail;
  const { access } = useAppContext();
  const issue = app && applicationIssue(app, params);
  const placements = app && planPlacements(app, []);
  const reason = writesLocked(access) ? t("planBox.locked") :
    !matches ? labels.scopeMismatch : !app ? t("release.detailUnavailable") :
    issue ? labels[issue] : !placements ? labels.invalidPlacements : undefined;
  const destinations = candidates.flatMap((candidate) => {
    const declared = placements?.find((p) => p.ref === candidate.placement);
    const active = release.status.placements?.find((p) => p.placementRef === candidate.placement)?.activeRevision;
    return declared?.replicas ? [{ ...candidate, active }] : [];
  });
  return (
    <Section icon={RotateCcw} title={t("release.rollbackTitle")} description={t("release.rollbackHint")}>
      <Alert role="note" className="border-info/30 bg-info/5">
        <Info />
        <AlertDescription className="text-foreground">
          {reason ?? (destinations.length
            ? t("release.rollbackCandidates", { count: formatNumber(destinations.length) })
            : t("release.rollbackNoCandidates"))}
        </AlertDescription>
      </Alert>
      {!reason && app && destinations.length ? (
        open ? (
          <div ref={form} className="min-w-0">
            <RollbackForm scope={params} app={app} versions={versions} destinations={destinations}
              reload={reload} onCancel={() => { moved.current = true; setOpen(false); }} />
          </div>
        ) : (
          <div>
            <Button ref={reopen} type="button" variant="outline" onClick={() => setOpen(true)}>{t("planBox.rollback")}</Button>
          </div>
        )
      ) : null}
      <Facts
        className="sm:grid-cols-2 lg:grid-cols-2"
        items={[
          [t("release.rollbackImpact"), t("release.rollbackImpactText")],
          [t("release.rollbackRisk"), t("release.rollbackRiskText")],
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
