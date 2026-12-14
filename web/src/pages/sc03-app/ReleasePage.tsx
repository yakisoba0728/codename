// SC-03 release (docs/design/05-ux.md §9, §5.4, §8.1): one release with its
// revision, per-placement and per-target state, timing and how to roll back.
// Read-only: the rollback is shown as the CLI commands, never as a button.
import { ChevronRight, Layers, Package, RefreshCw, RotateCcw, Server, TriangleAlert } from "lucide-react";
import { useId, type ReactNode } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Command } from "@/components/Command";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cn } from "@/lib/utils";
import { Link } from "@/router/Link";
import { loadReleaseDetail, placementNames, rollbackCandidates, type ReleaseDetail } from "./app";
import { ConditionList, RevisionRef, Untrusted } from "./parts";

export function ReleasePage({ params }: PageProps<"release">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const detail = useApi(
    (signal) => loadReleaseDetail(client, params, signal),
    [client, params.org, params.project, params.env, params.app, params.release],
  );
  const appParams = { org: params.org, project: params.project, env: params.env, app: params.app };
  const name = detail.status === "ready" ? detail.data.release.metadata.name : undefined;

  return (
    <>
      <PageHeader
        title={name ?? t("screen.release")}
        screen="SC-03"
        icon={Package}
        description={t("release.description")}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={detail.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <div className="flex flex-wrap gap-2">
        <Button asChild variant="outline" size="sm">
          <Link to={{ name: "app", params: appParams }}>{t("release.openApp")}</Link>
        </Button>
      </div>
      <AsyncContent state={detail}>{(data) => <ReleaseBody detail={data} params={params} />}</AsyncContent>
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
  icon: typeof Layers;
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

function ReleaseBody({ detail, params }: { detail: ReleaseDetail; params: PageProps<"release">["params"] }) {
  const { t } = useI18n();
  const { release, app, revision } = detail;
  const specPlacements = app?.spec.placements ?? [];
  const placementLabels = placementNames(release.spec.placementRefs, detail.assignments?.items ?? [], specPlacements);
  // revisionNames lists every revision of the app, so placements that run an older revision resolve too.
  const names = detail.revisionNames;
  const candidates = rollbackCandidates(release);

  return (
    <>
      <Section icon={Package} title={t("release.summaryTitle")}>
        <CardContent className="flex flex-col gap-4">
          <Facts
            items={[
              [t("release.phase"), <PhaseBadge phase={release.status.phase} />],
              [
                t("release.app"),
                app ? (
                  <Link to={{ name: "app", params: { org: params.org, project: params.project, env: params.env, app: params.app } }} className="underline-offset-4 hover:underline">
                    <Untrusted text={app.metadata.name} source="app" />
                  </Link>
                ) : (
                  <Ident value={params.app} />
                ),
              ],
              [t("release.revision"), <RevisionRef uid={release.spec.revisionRef} names={names} />],
              [t("release.sourceSha"), revision?.spec.sourceSha ? <Ident value={revision.spec.sourceSha} /> : undefined],
              [t("release.specDigest"), revision ? <Ident value={revision.spec.specDigest} /> : undefined],
              [
                t("release.artifacts"),
                revision ? (
                  <span className="flex flex-wrap gap-x-2">
                    {revision.spec.artifactRefs.map((a) => (
                      <Ident key={a} value={a} />
                    ))}
                  </span>
                ) : undefined,
              ],
              [t("release.createdAt"), <Time value={release.metadata.createdAt} />],
              [t("release.updatedAt"), <Time value={release.metadata.updatedAt} />],
              [
                t("release.generation"),
                <span className="tabular-nums">
                  {release.status.observedGeneration} / {release.metadata.generation}
                </span>,
              ],
              [t("release.placementCount"), <span className="tabular-nums">{release.spec.placementRefs.length}</span>],
            ]}
          />
          {app === undefined ? <p className="text-xs text-muted-foreground">{t("release.detailUnavailable")}</p> : null}
        </CardContent>
      </Section>

      {release.status.conditions.length > 0 ? (
        <Section icon={TriangleAlert} title={t("release.conditionsTitle")}>
          <CardContent>
            <ConditionList conditions={release.status.conditions} />
          </CardContent>
        </Section>
      ) : null}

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
    <Section icon={Layers} title={t("release.placementsTitle")} hint={t("release.placementsHint")}>
      {states.length === 0 ? (
        <CardContent>
          <EmptyState icon={Layers}>{t("release.placementsEmpty")}</EmptyState>
        </CardContent>
      ) : (
        <Table className="min-w-[40rem]">
          <TableCaption className="sr-only">{t("release.placementsTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className="pl-6 text-muted-foreground">{t("release.colPlacement")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("release.colActive")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("release.colHealthy")}</TableHead>
              <TableHead scope="col" className="pr-6 text-muted-foreground">{t("release.colNote")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {states.map((state) => {
              const label = labels.get(state.placementRef);
              const differs = state.lastHealthyRevision !== undefined && state.lastHealthyRevision !== state.activeRevision;
              return (
                <TableRow key={state.placementRef}>
                  <TableCell className="py-3 pl-6 whitespace-normal">
                    <span className="flex flex-col gap-0.5">
                      <span className="font-medium">
                        {label !== undefined ? <Untrusted text={label} source="placement" /> : t("release.unnamedPlacement")}
                      </span>
                      <Ident value={state.placementRef} className="text-xs text-muted-foreground" />
                    </span>
                  </TableCell>
                  <TableCell><RevisionRef uid={state.activeRevision} names={detail.revisionNames} /></TableCell>
                  <TableCell><RevisionRef uid={state.lastHealthyRevision} names={detail.revisionNames} /></TableCell>
                  <TableCell className="pr-6 whitespace-normal">
                    <span className={cn("text-xs", differs ? "text-warning" : "text-muted-foreground")}>
                      {differs ? t("release.differs") : t("release.same")}
                    </span>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </Section>
  );
}

function TargetsSection({ detail, params }: { detail: ReleaseDetail; params: PageProps<"release">["params"] }) {
  const { t, formatNumber } = useI18n();
  const endpoints = detail.release.status.targets ?? [];
  return (
    <Section
      icon={Server}
      title={t("release.targetsTitle")}
      hint={t("release.targetsHint")}
      badge={
        <Badge variant="secondary" className="tabular-nums">
          {formatNumber(endpoints.length)}
        </Badge>
      }
    >
      {endpoints.length === 0 ? (
        <CardContent>
          <EmptyState icon={Server}>{t("release.targetsEmpty")}</EmptyState>
        </CardContent>
      ) : (
        <Table className="min-w-[40rem]">
          <TableCaption className="sr-only">{t("release.targetsTitle")}</TableCaption>
          <TableHeader className="bg-muted/40">
            <TableRow className="hover:bg-transparent">
              <TableHead scope="col" className="pl-6 text-muted-foreground">{t("release.colTarget")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("release.colEndpointPhase")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("release.colReady")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("release.colServing")}</TableHead>
              <TableHead scope="col" className="text-muted-foreground">{t("release.colEndpointRevision")}</TableHead>
              <TableHead scope="col" className="pr-6 text-muted-foreground">{t("release.colObserved")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {endpoints.map((endpoint) => {
              const target = detail.targets.get(endpoint.targetRef);
              const serverRef = target?.spec.serverRef;
              const clusterRef = target?.spec.clusterRef;
              return (
                <TableRow key={endpoint.targetRef}>
                  <TableCell className="py-3 pl-6 whitespace-normal">
                    <span className="flex flex-col gap-0.5">
                      {serverRef !== undefined ? (
                        <Link to={{ name: "server", params: { org: params.org, server: serverRef } }} className="underline-offset-4 hover:underline">
                          {t("release.kindServer")} <Ident value={serverRef} />
                        </Link>
                      ) : clusterRef !== undefined ? (
                        <Link to={{ name: "cluster", params: { org: params.org, cluster: clusterRef } }} className="underline-offset-4 hover:underline">
                          {t("release.kindCluster")} <Ident value={clusterRef} />
                        </Link>
                      ) : (
                        <span className="text-xs text-muted-foreground">{t("release.targetUnresolved")}</span>
                      )}
                      <Ident value={endpoint.targetRef} className="text-xs text-muted-foreground" />
                    </span>
                  </TableCell>
                  <TableCell>{endpoint.phase ? <PhaseBadge phase={endpoint.phase} /> : "—"}</TableCell>
                  <TableCell>
                    <span className={cn("text-xs", endpoint.ready ? "text-success" : "text-warning")}>
                      {endpoint.ready ? t("release.ready") : t("release.notReady")}
                    </span>
                  </TableCell>
                  <TableCell>
                    {endpoint.serving === undefined ? (
                      "—"
                    ) : (
                      <span className={cn("text-xs", endpoint.serving ? "text-success" : "text-muted-foreground")}>
                        {endpoint.serving ? t("release.serving") : t("release.notServing")}
                      </span>
                    )}
                  </TableCell>
                  <TableCell><RevisionRef uid={endpoint.revisionRef} names={detail.revisionNames} /></TableCell>
                  <TableCell className="pr-6 text-muted-foreground tabular-nums"><Time value={endpoint.observedAt} /></TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </Section>
  );
}

function RollbackSection({ candidates, params }: { candidates: readonly string[]; params: PageProps<"release">["params"] }) {
  const { t, formatNumber } = useI18n();
  return (
    <Section icon={RotateCcw} title={t("release.rollbackTitle")} hint={t("release.rollbackHint")}>
      <CardContent className="flex flex-col gap-4">
        <Alert role="note" className="border-info/30 bg-info/5">
          <AlertDescription className="text-foreground">
            {candidates.length > 0
              ? t("release.rollbackCandidates", { count: formatNumber(candidates.length) })
              : t("release.rollbackNoCandidates")}
          </AlertDescription>
        </Alert>
        <ol className="flex min-w-0 flex-col gap-3 text-sm">
          <li className="flex min-w-0 flex-col items-start gap-2">
            {t("release.rollbackStep1")}
            <Command>codename release rollback &lt;placement&gt; --dry-run</Command>
          </li>
          <li className="flex min-w-0 flex-col items-start gap-2">
            {t("release.rollbackStep2")}
            <Command>codename plan apply</Command>
          </li>
        </ol>
        <p className="text-xs text-muted-foreground">{t("release.rollbackPlaceholder")}</p>
        <Facts
          className="sm:grid-cols-2 lg:grid-cols-2"
          items={[
            [t("release.rollbackImpact"), <span className="flex flex-col gap-0.5"><code className="font-mono">rolling</code><span className="text-xs font-normal text-muted-foreground">{t("release.rollbackImpactText")}</span></span>],
            [t("release.rollbackRisk"), <span className="flex flex-col gap-0.5"><code className="font-mono">safe</code><span className="text-xs font-normal text-muted-foreground">{t("release.rollbackRiskText")}</span></span>],
          ]}
        />
        <p className="text-sm text-muted-foreground">{t("release.rollbackData")}</p>
        <p className="text-sm text-muted-foreground">{t("release.rollbackBlocked")}</p>
        <div>
          <Button asChild variant="ghost" size="sm" className="-ml-2.5">
            <Link to={{ name: "operations", query: { org: params.org, app: params.app } }}>
              {t("release.openOperations")}
              <ChevronRight />
            </Link>
          </Button>
        </div>
      </CardContent>
    </Section>
  );
}
