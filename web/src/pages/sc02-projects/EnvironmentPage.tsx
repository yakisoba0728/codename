// SC-02 environment (docs/design/05-ux.md §9): the apps and services of one
// environment with their phase and current release. An empty environment
// points at connecting a server and deploying with the CLI (final/05 §5.2–§5.3).
import { Boxes, Globe, Info, Layers, PackageOpen } from "lucide-react";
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
import { Section, SectionBody } from "@/components/Section";
import { HeaderLink, RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, routeScope, specApplyBody } from "@/lib/cli";
import { ProductionBadge, ProtectedBadge } from "./badges";
import { countApps, loadEnvironment, serviceLines, type EnvironmentView, type ReleaseInfo } from "./environment";
import { isProduction } from "./projects";
import { NewApplication } from "./NewApplication";

export function EnvironmentPage({ params }: PageProps<"environment">) {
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
            <ConditionsSection
              conditions={data.environment.status.conditions}
              title={t("environment.conditions")}
            />
            {data.apps.items.length ? <AppsSection org={org} project={project} env={env} view={data} /> : null}
            <NewApplication key={env} path={params} view={data} />
            {data.apps.items.length ? null : <AppsSection org={org} project={project} env={env} view={data} />}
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

function AppsSection({
  org,
  project,
  env,
  view,
}: {
  org: string;
  project: string;
  env: string;
  view: EnvironmentView;
}) {
  const { t, formatNumber } = useI18n();
  const apps = view.apps.items;
  const counts = countApps(apps);

  return (
    <Section
      icon={Boxes}
      title={t("environment.appsTitle")}
      description={t("environment.appsDescription")}
      count={counts.total}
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
      {apps.length === 0 ? (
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
      ) : (
        <>
          {view.apps.complete ? null : (
            <SectionBody className="border-b py-3">
              <PartialNote>{t("environment.partialApps", { count: formatNumber(apps.length) })}</PartialNote>
            </SectionBody>
          )}
          <AppsTable org={org} project={project} env={env} apps={apps} releases={view.releases} />
        </>
      )}
    </Section>
  );
}

function AppsTable({
  org,
  project,
  env,
  apps,
  releases,
}: {
  org: string;
  project: string;
  env: string;
  apps: readonly Application[];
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
      {apps.map((app) => (
        <AppRow
          key={app.metadata.uid}
          org={org}
          project={project}
          env={env}
          app={app}
          release={releases.get(app.metadata.uid)}
        />
      ))}
    </DataTable>
  );
}

function AppRow({
  org,
  project,
  env,
  app,
  release,
}: {
  org: string;
  project: string;
  env: string;
  app: Application;
  release: ReleaseInfo | undefined;
}) {
  const { t } = useI18n();
  const appId = app.metadata.uid;
  const to = { name: "app", params: { org, project, env, app: appId } } as const;
  const lines = serviceLines(app);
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
          <ul className="flex min-w-40 flex-col gap-1">
            {lines.map((line) => (
              <li key={line.name} className="flex flex-wrap items-baseline gap-x-2">
                <UntrustedText text={line.name} source="service" className="font-medium" />
                <Code muted className="text-xs">
                  {line.type}
                </Code>
                <span className="text-xs text-muted-foreground tabular-nums">
                  {line.ready === undefined
                    ? t("environment.replicasUnknown", { desired: line.desired })
                    : t("environment.replicas", { ready: line.ready, desired: line.desired })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </TableCell>
      <TableCell className="whitespace-normal">
        <ReleaseCell org={org} project={project} env={env} app={appId} info={release} />
      </TableCell>
      <TableCell className="text-muted-foreground">
        <Time value={app.metadata.updatedAt} mode="relative" />
      </TableCell>
      <TableCell className="text-right">
        <RowLink to={to}>{t("environment.openApp")}</RowLink>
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
  if (info === undefined || info.status === "none") {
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
