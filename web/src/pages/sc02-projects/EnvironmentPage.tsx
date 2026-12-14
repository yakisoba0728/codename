// SC-02 environment (docs/design/05-ux.md §9): the apps and services of one
// environment with their phase and current release. An empty environment
// points at connecting a server and deploying with the CLI (final/05 §5.2–§5.3).
import { ArrowLeft, Boxes, ChevronRight, Layers, PackageOpen, RefreshCw, TriangleAlert } from "lucide-react";
import { useId } from "react";
import type { Condition } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { Link } from "@/router/Link";
import { ProductionBadge, ProtectedBadge } from "./badges";
import type { Application } from "./types";
import { countApps, loadEnvironment, serviceLines, type EnvironmentView, type ReleaseInfo } from "./environment";
import { isProduction } from "./projects";

export function EnvironmentPage({ params }: PageProps<"environment">) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const { org, project, env } = params;
  const view = useApi((signal) => loadEnvironment(client, { org, project, env }, signal), [client, org, project, env]);

  return (
    <>
      <Button asChild variant="ghost" size="sm" className="-mb-2 -ml-2 self-start">
        <Link to={{ name: "projects", params: { org } }}>
          <ArrowLeft />
          {t("environment.back")}
        </Link>
      </Button>
      <PageHeader
        title={t("screen.environment")}
        screen="SC-02"
        icon={Layers}
        description={t("environment.description")}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={view.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <AsyncContent state={view}>
        {(data) => (
          <>
            <EnvironmentInfo org={org} view={data} />
            <AppsSection org={org} project={project} env={env} view={data} />
          </>
        )}
      </AsyncContent>
    </>
  );
}

function EnvironmentInfo({ org, view }: { org: string; view: EnvironmentView }) {
  const { t } = useI18n();
  const id = useId();
  const { environment, project } = view;
  const production = isProduction(environment);
  // Conditions that are not simply healthy are the reason for a non-Ready phase.
  const open = environment.status.conditions.filter((c) => c.status !== "True");

  return (
    <section aria-labelledby={id}>
      <Card className="gap-5">
        <CardHeader>
          <CardTitle className="flex flex-wrap items-center gap-2">
            <Layers className="size-4 text-muted-foreground" />
            <h2 id={id}>{environment.metadata.name}</h2>
            <PhaseBadge phase={environment.status.phase} />
            {production ? <ProductionBadge /> : null}
          </CardTitle>
          <CardDescription>{t("environment.infoTitle")}</CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-5">
          <Facts
            items={[
              [
                t("environment.project"),
                <Link
                  key="project"
                  to={{ name: "projects", params: { org } }}
                  className="underline-offset-4 hover:underline"
                >
                  {project.metadata.name}
                </Link>,
              ],
              [
                t("environment.aiPolicy"),
                environment.spec.aiPolicy.protected ? (
                  <ProtectedBadge key="ai" />
                ) : (
                  t("environment.aiUnprotected")
                ),
              ],
              [t("environment.created"), <Time key="created" value={environment.metadata.createdAt} />],
              [t("environment.updated"), <Time key="updated" value={environment.metadata.updatedAt} />],
              [t("environment.id"), <Ident key="id" value={environment.metadata.uid} />],
            ]}
          />
          {open.length > 0 ? <ConditionList conditions={open} /> : null}
        </CardContent>
      </Card>
    </section>
  );
}

/** Condition messages come from the control plane's observations; show them as text only. */
function ConditionList({ conditions }: { conditions: readonly Condition[] }) {
  const { t } = useI18n();
  return (
    <ul aria-label={t("environment.conditions")} className="flex flex-col gap-2 text-sm">
      {conditions.map((c) => (
        <li key={c.type} className="flex flex-wrap items-baseline gap-x-2">
          <TriangleAlert className="size-4 shrink-0 self-center text-warning" />
          <code className="font-mono text-xs text-muted-foreground">{c.type}</code>
          <UntrustedText block={{ untrusted: true, source: "condition", text: c.message ?? c.reason, truncated: false }} />
        </li>
      ))}
    </ul>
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
  const id = useId();
  const apps = view.apps.items;
  const counts = countApps(apps);

  return (
    <section aria-labelledby={id} className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2 pt-2">
        <Boxes className="size-4 text-muted-foreground" />
        <h2 id={id} className="text-lg font-semibold tracking-tight">
          {t("environment.appsTitle")}
        </h2>
        <Badge variant="secondary" className="tabular-nums">
          {t("environment.appCount", { count: formatNumber(counts.total) })}
        </Badge>
        {counts.attention > 0 ? (
          <Badge variant="outline" className="border-warning/40 bg-warning/10 text-warning">
            <TriangleAlert />
            {t("environment.summaryAttention")} {formatNumber(counts.attention)}
          </Badge>
        ) : null}
      </div>
      <p className="text-sm text-muted-foreground">{t("environment.appsDescription")}</p>
      {apps.length === 0 ? (
        <>
          <EmptyState icon={PackageOpen} command="codename app deploy --dry-run">
            {t("environment.emptyApps")}
          </EmptyState>
          <NextStep command="codename server add">{t("environment.nextServer")}</NextStep>
        </>
      ) : (
        <>
          {view.apps.complete ? null : (
            <p className="text-sm text-muted-foreground">
              {t("environment.partialApps", { count: formatNumber(apps.length) })}
            </p>
          )}
          <AppsTable org={org} project={project} env={env} apps={apps} releases={view.releases} />
        </>
      )}
    </section>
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
  const head = "text-muted-foreground";
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <Table>
        <TableCaption className="sr-only">{t("environment.appsTitle")}</TableCaption>
        <TableHeader className="bg-muted/40">
          <TableRow className="hover:bg-transparent">
            <TableHead scope="col" className={`pl-5 ${head}`}>
              {t("environment.colApp")}
            </TableHead>
            <TableHead scope="col" className={head}>
              {t("environment.colPhase")}
            </TableHead>
            <TableHead scope="col" className={head}>
              {t("environment.colServices")}
            </TableHead>
            <TableHead scope="col" className={head}>
              {t("environment.colRelease")}
            </TableHead>
            <TableHead scope="col" className={head}>
              {t("environment.colUpdated")}
            </TableHead>
            <TableHead scope="col" className={`pr-5 text-right ${head}`}>
              <span className="sr-only">{t("environment.openApp")}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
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
        </TableBody>
      </Table>
    </Card>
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
  const lines = serviceLines(app);
  return (
    <TableRow>
      <TableCell className="py-3 pl-5">
        <Link
          to={{ name: "app", params: { org, project, env, app: appId } }}
          className="font-medium underline-offset-4 hover:underline"
        >
          {app.metadata.name}
        </Link>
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
                <span className="font-medium">{line.name}</span>
                <code className="font-mono text-xs text-muted-foreground">{line.type}</code>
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
      <TableCell className="text-muted-foreground tabular-nums">
        <Time value={app.metadata.updatedAt} />
      </TableCell>
      <TableCell className="pr-5 text-right">
        <Button asChild variant="ghost" size="sm">
          <Link to={{ name: "app", params: { org, project, env, app: appId } }}>
            {t("environment.openApp")}
            <ChevronRight />
          </Link>
        </Button>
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
    return <span className="text-warning">{t("environment.releaseUnavailable")}</span>;
  }
  const { release } = info;
  return (
    <span className="flex min-w-40 flex-col gap-1" title={t("environment.releaseHint", { revision: release.spec.revisionRef })}>
      <span className="flex flex-wrap items-center gap-2">
        <Link
          to={{ name: "release", params: { org, project, env, app, release: release.metadata.uid } }}
          className="font-mono text-[0.8125rem] underline-offset-4 hover:underline"
          aria-label={t("environment.openRelease", { name: release.metadata.name })}
        >
          {release.metadata.name}
        </Link>
        <PhaseBadge phase={release.status.phase} />
      </span>
      <span className="text-xs text-muted-foreground">
        <Time value={release.metadata.createdAt} />
      </span>
    </span>
  );
}
