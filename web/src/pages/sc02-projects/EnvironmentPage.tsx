// SC-02 environment (docs/design/05-ux.md §9): the apps and services of one
// environment with their phase and current release, plus new app plans.
import { Boxes, Globe, Info, Layers, PackageOpen, RotateCw, Server } from "lucide-react";
import { useMemo, useState } from "react";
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
import { EnvironmentDeclarations } from "./EnvironmentDeclarations";
import { TemplateSetup } from "./TemplateSetup";
import { DataServices } from "./DataServices";
import { EnvironmentActions } from "./EnvironmentActions";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody } from "@/components/Section";
import { HeaderLink, RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { Button } from "@/components/ui/button";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, routeScope, specApplyBody } from "@/lib/cli";
import { ProductionBadge, ProtectedBadge } from "./badges";
import {
  appRows, belowTarget, countApps, filterApps, loadEnvironment, loadReleases,
  type AppFilter, type AppRowData, type EnvironmentPath, type EnvironmentView, type ReleaseInfo,
} from "./environment";
import { projectCopy } from "./copy";
import { ListFilters, MoreRows, ROW_BATCH } from "./ListFilters";
import { isProduction } from "./projects";
import { NewApplication } from "./NewApplication";

export function EnvironmentPage({ params, query }: PageProps<"environment">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const { org, project, env } = params;
  const view = useApi((signal) => loadEnvironment(client, { org, project, env }, signal), [client, org, project, env]);
  const environment = view.status === "ready" ? view.data.environment : undefined;

  return (
    <>
      <PageHeader
        title={environment ? <UntrustedText text={environment.metadata.name} source="environment" /> : t("screen.environment")}
        badges={
          environment ? (
            <>
              <PhaseBadge phase={environment.status.phase} />
              {isProduction(environment) ? <ProductionBadge /> : null}
            </>
          ) : null
        }
        screen="SC-02"
        icon={Layers}
        description={t("environment.description")}
        back={{ to: { name: "projects", params: { org } }, label: t("screen.projects") }}
        actions={
          <>
            <HeaderLink to={{ name: "servers", params: { org } }} icon={Server}>
              {t("screen.servers")}
            </HeaderLink>
            <HeaderLink to={{ name: "domains", params: { org, project, env } }} icon={Globe}>
              {t("screen.domains")}
            </HeaderLink>
            <RefreshButton onClick={view.reload} />
          </>
        }
      />
      <AsyncContent state={view}>
        {(data) => (
          <>
            <EnvironmentInfo org={org} view={data} />
            <EnvironmentActions path={{ orgId: org, projectId: project, environmentId: env }} environment={data.environment} />
            {data.environment.status.phase !== "Decommissioned" && data.environment.metadata.org === org &&
              data.environment.metadata.project === project && data.environment.metadata.uid === env ? (
                <>
                  <DataServices apps={data.apps} key={"data-" + env} path={{ orgId: org, projectId: project, environmentId: env }} />
                  <TemplateSetup key={"templates-" + env} path={{ orgId: org, projectId: project, environmentId: env }} />
                  <EnvironmentDeclarations key={"spec-" + env} path={{ orgId: org, projectId: project, environmentId: env }} />
                </>
              ) : null}
            {data.apps.items.length ? <AppsSection path={params} view={data} retry={view.reload} /> : null}
            <ConditionsSection
              conditions={data.environment.status.conditions}
              title={t("environment.conditions")}
            />
            <NewApplication key={env} path={params} view={data} initiallyOpen={query.newApp === "1"} reloadEnvironment={view.reload} />
            {data.apps.items.length ? null : <AppsSection path={params} view={data} retry={view.reload} />}
          </>
        )}
      </AsyncContent>
    </>
  );
}

function EnvironmentInfo({ org, view }: { org: string; view: EnvironmentView }) {
  const { t } = useI18n();
  const { environment, project } = view;

  return (
    <Section icon={Info} title={t("environment.infoTitle")}>
      <Facts
        items={[
          [
            t("environment.project"),
            <TextLink key="project" to={{ name: "projects", params: { org } }}>
              <UntrustedText text={project.metadata.name} source="project" />
            </TextLink>,
          ],
          [
            t("environment.aiPolicy"),
            environment.spec.aiPolicy.protected ? <ProtectedBadge key="ai" /> : t("environment.aiUnprotected"),
          ],
          [t("environment.id"), <Ident key="id" value={environment.metadata.uid} />],
          [t("environment.created"), <Time key="created" value={environment.metadata.createdAt} mode="both" />],
          [t("environment.updated"), <Time key="updated" value={environment.metadata.updatedAt} mode="both" />],
        ]}
      />
    </Section>
  );
}

function AppsSection({ path, view, retry }: { path: EnvironmentPath; view: EnvironmentView; retry: () => void }) {
  const { t, locale, formatNumber } = useI18n();
  const { org, project, env } = path;
  const copy = projectCopy[locale];
  const apps = view.apps.items;
  const counts = countApps(apps);
  return (
    <Section
      icon={Boxes}
      title={t("environment.appsTitle")}
      description={t("environment.appsDescription")}
      count={view.apps.complete || counts.total ? counts.total : undefined}
      countLabel={t("environment.appCount", { count: formatNumber(counts.total) })}
      aside={
        counts.attention > 0 ? (
          <ToneBadge tone="warn">
            {t("environment.summaryAttention")} {formatNumber(counts.attention)}
          </ToneBadge>
        ) : null
      }
      flush
    >
      {view.apps.complete ? null : (
        <SectionBody className="border-b py-3">
          <PartialNote>
            {view.apps.failure ? copy.partial : t("environment.partialApps", { count: formatNumber(apps.length) })}
          </PartialNote>
          {view.apps.failure ? <ProblemCard headingLevel={3} error={view.apps.failure.error} onRetry={retry} /> : null}
        </SectionBody>
      )}
      {apps.length ? (
        <AppList path={path} view={view} />
      ) : view.apps.complete ? (
        <SectionBody>
          <EmptyState
            compact
            icon={PackageOpen}
            command={cli.specApply(routeScope({ org, project, env }))}
            example={{ file: "spec-plan.json", body: specApplyBody() }}
          >
            {t("environment.emptyApps")}
          </EmptyState>
          <NextStep command={cli.serverAdd({ org })}>{t("environment.nextServer")}</NextStep>
        </SectionBody>
      ) : null}
    </Section>
  );
}

function AppList({ path, view }: { path: EnvironmentPath; view: EnvironmentView }) {
  const { client } = useAppContext();
  const { t, locale, formatNumber } = useI18n();
  const copy = projectCopy[locale];
  const apps = view.apps.items;
  const [retained, setRetained] = useState<ReadonlyMap<string, ReleaseInfo>>(() => new Map());
  const state = useApi(
    (signal) => loadReleases(client, path, apps, signal, retained),
    [client, path.org, path.project, path.env, apps, retained],
  );
  const releases = state.status === "ready" ? state.data : retained;
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<AppFilter>("all");
  const [shown, setShown] = useState(ROW_BATCH);
  const { rows, counts } = useMemo(() => appRows(apps, releases), [apps, releases]);
  const matches = useMemo(() => filterApps(rows, query, filter), [rows, query, filter]);
  const options: { value: AppFilter; label: string; count: number }[] = [
    { value: "all", label: t("operations.groupAll"), count: counts.all },
    { value: "attention", label: copy.appIssue, count: counts.attention },
    { value: "short", label: copy.observedShort, count: counts.short },
    { value: "unobserved", label: copy.unobserved, count: counts.unobserved },
    { value: "oom", label: t("appDetail.oomKilled"), count: counts.oom },
    { value: "release", label: copy.releaseIssue, count: counts.release },
    { value: "unavailable", label: copy.releaseError, count: counts.unavailable },
  ];
  return (
    <>
      <SectionBody className="border-b py-4">
        <ListFilters<AppFilter>
          label={copy.appSearch}
          query={query}
          onQuery={(value) => { setQuery(value); setShown(ROW_BATCH); }}
          filter={filter}
          onFilter={(value) => { setFilter(value); setShown(ROW_BATCH); }}
          options={options.filter(({ value, count }) => count || filter === value)}
          results={matches.length ? `${copy.results} · ${t("environment.appCount", { count: formatNumber(matches.length) })}` : copy.noResults}
        />
        {state.status === "error" ? (
          <ProblemCard headingLevel={3} error={state.error} onRetry={state.reload} />
        ) : state.status === "loading" ? (
          <span role="status" className="text-xs text-muted-foreground">{retained.size ? copy.retrying : copy.releaseLoading}</span>
        ) : counts.unavailable ? (
          <Button type="button" size="sm" variant="outline" className="self-start" onClick={() => setRetained(state.data)}>
            <RotateCw />{copy.retryReleases}
          </Button>
        ) : null}
      </SectionBody>
      {matches.length ? (
        <AppsTable path={path} rows={matches.slice(0, shown)} releases={releases} />
      ) : null}
      <MoreRows shown={shown} total={matches.length} onMore={() => setShown(shown + ROW_BATCH)} />
    </>
  );
}

function AppsTable({ path, rows, releases }: {
  path: EnvironmentPath;
  rows: readonly AppRowData[];
  releases: ReadonlyMap<string, ReleaseInfo>;
}) {
  const { t } = useI18n();
  return (
    <DataTable
      caption={t("environment.appsTitle")}
      minWidth="min-w-[52rem]"
      columns={[
        { label: t("environment.colApp") },
        { label: t("environment.colPhase") },
        { label: t("environment.colServices") },
        { label: t("environment.colRelease") },
        { label: t("environment.colUpdated") },
        { label: t("environment.openApp"), hidden: true },
      ]}
    >
      {rows.map((row) => (
        <AppRow key={row.app.metadata.uid} path={path} row={row} release={releases.get(row.app.metadata.uid)} />
      ))}
    </DataTable>
  );
}

function AppRow({ path, row, release }: {
  path: EnvironmentPath;
  row: AppRowData;
  release: ReleaseInfo | undefined;
}) {
  const { t, formatNumber } = useI18n();
  const { app, lines } = row;
  const appId = app.metadata.uid;
  const params = { ...path, app: appId };
  const to = { name: "app", params } as const;
  return (
    <TableRow>
      <TableCell>
        <TextLink to={to} className="font-medium">
          <UntrustedText text={app.metadata.name} source="application" />
        </TextLink>
      </TableCell>
      <TableCell>
        <PhaseBadge phase={app.status.phase} />
      </TableCell>
      <TableCell className="whitespace-normal">
        {lines.length === 0 ? (
          <span className="text-muted-foreground">{t("environment.noServices")}</span>
        ) : (
          <ul className="flex min-w-40 flex-col gap-2">
            {lines.map((line) => {
              const short = belowTarget(line);
              const unknown = line.ready === undefined && line.desired > 0;
              const replicas = line.ready === undefined
                ? t("environment.replicasUnknown", { desired: formatNumber(line.desired) })
                : t("environment.replicas", { ready: formatNumber(line.ready), desired: formatNumber(line.desired) });
              return (
                <li key={line.name} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <UntrustedText text={line.name} source="service" className="font-medium" />
                  <Code muted className="text-xs">{line.type}</Code>
                  {short ? (
                    <ToneBadge tone={line.ready === 0 ? "bad" : "warn"}>{replicas}</ToneBadge>
                  ) : (
                    <span className="text-xs text-muted-foreground tabular-nums">
                      {replicas}{unknown ? ` · ${t("app.notObserved")}` : ""}
                    </span>
                  )}
                  {line.oomKilled ? (
                    <ToneBadge tone="warn">{t("appDetail.colLastExit")} · {t("appDetail.oomKilled")}</ToneBadge>
                  ) : null}
                  {short || unknown || line.oomKilled ? (
                    <TextLink className="text-xs" to={{ name: "logs", params, query: { service: line.name } }}>
                      <span className="sr-only">{line.name} </span>{t("appDetail.openServiceLogs")}
                    </TextLink>
                  ) : null}
                </li>
              );
            })}
          </ul>
        )}
      </TableCell>
      <TableCell className="whitespace-normal">
        <ReleaseCell {...params} info={release} />
      </TableCell>
      <TableCell className="text-muted-foreground">
        <Time value={app.metadata.updatedAt} mode="relative" />
      </TableCell>
      <TableCell className="text-right">
        <span className="flex flex-col items-end gap-1">
          <RowLink to={to}>{t("environment.openApp")}</RowLink>
          <span className="flex gap-3 text-xs">
            <TextLink to={{ name: "logs", params }}>{t("appDetail.openLogs")}</TextLink>
            <TextLink to={{ name: "operations", query: { org: path.org, app: appId } }}>{t("appDetail.openOperations")}</TextLink>
          </span>
        </span>
      </TableCell>
    </TableRow>
  );
}

function ReleaseCell({
  org,
  project,
  env,
  app,
  info,
}: {
  org: string;
  project: string;
  env: string;
  app: string;
  info: ReleaseInfo | undefined;
}) {
  const { t } = useI18n();
  if (info === undefined) return <span className="text-muted-foreground">{t("app.loading")}</span>;
  if (info.status === "none") {
    return <span className="text-muted-foreground">{t("environment.noRelease")}</span>;
  }
  if (info.status === "unavailable") {
    return <ToneBadge tone="warn">{t("environment.releaseUnavailable")}</ToneBadge>;
  }
  const { release } = info;
  return (
    <span className="flex min-w-40 flex-col gap-1" title={t("environment.releaseHint", { revision: release.spec.revisionRef })}>
      <span className="flex flex-wrap items-center gap-2">
        <TextLink
          to={{ name: "release", params: { org, project, env, app, release: release.metadata.uid } }}
          className="font-mono text-[0.8125rem]"
        >
          <UntrustedText text={release.metadata.name} source="release" mono />
        </TextLink>
        <PhaseBadge phase={release.status.phase} />
      </span>
      <span className="text-xs text-muted-foreground">
        <Time value={release.metadata.createdAt} mode="relative" />
      </span>
    </span>
  );
}
