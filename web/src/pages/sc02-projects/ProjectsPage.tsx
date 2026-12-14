// SC-02 projects and environments (docs/design/05-ux.md §9): the projects of
// the organization, each with its environments; the production environment is
// marked and every environment links to its apps.
import { ChevronRight, FolderKanban, FolderOpen, RefreshCw } from "lucide-react";
import { useId } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { EmptyState } from "@/components/EmptyState";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PhaseBadge } from "@/components/PhaseBadge";
import { Time } from "@/components/Time";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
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
import type { Environment } from "./types";
import { countEnvironments, isComplete, isProduction, loadProjects, type ProjectEntry } from "./projects";

export function ProjectsPage({ params }: PageProps<"projects">) {
  const { client, orgs } = useAppContext();
  const { t } = useI18n();
  const orgId = params.org;
  const orgName = orgs.find((o) => o.metadata.uid === orgId)?.metadata.name;
  const view = useApi((signal) => loadProjects(client, orgId, signal), [client, orgId]);

  return (
    <>
      <PageHeader
        title={t("screen.projects")}
        screen="SC-02"
        icon={FolderKanban}
        description={t("projects.description")}
        actions={
          <Button type="button" variant="outline" size="sm" onClick={view.reload}>
            <RefreshCw />
            {t("app.refresh")}
          </Button>
        }
      />
      <AsyncContent
        state={view}
        isEmpty={(data) => data.entries.length === 0}
        empty={
          <EmptyState icon={FolderOpen} command="codename project create">
            {t("projects.emptyProjects")}
          </EmptyState>
        }
      >
        {(data) => (
          <>
            <p className="text-sm text-muted-foreground">
              {orgName ? `${t("projects.projectsOf", { name: orgName })} · ` : ""}
              <ProjectEnvCounts projects={data.entries.length} envs={countEnvironments(data)} />
            </p>
            {isComplete(data) ? null : (
              <p className="text-sm text-muted-foreground">
                {t("projects.partial", {
                  projects: data.entries.length,
                  envs: countEnvironments(data),
                })}
              </p>
            )}
            {data.entries.map((entry) => (
              <ProjectCard key={entry.project.metadata.uid} orgId={orgId} entry={entry} />
            ))}
          </>
        )}
      </AsyncContent>
    </>
  );
}

function ProjectEnvCounts({ projects, envs }: { projects: number; envs: number }) {
  const { t, formatNumber } = useI18n();
  return (
    <>
      {t("projects.projectCount", { count: formatNumber(projects) })} ·{" "}
      {t("projects.envCount", { count: formatNumber(envs) })}
    </>
  );
}

function ProjectCard({ orgId, entry }: { orgId: string; entry: ProjectEntry }) {
  const { t, formatNumber } = useI18n();
  const id = useId();
  const { project, environments } = entry;
  const projectId = project.metadata.uid;

  return (
    <section aria-labelledby={id}>
      <Card className="gap-0 overflow-hidden py-0">
        <CardHeader className="border-b px-5 py-4 [.border-b]:pb-4">
          <CardTitle className="flex flex-wrap items-center gap-2">
            <FolderKanban className="size-4 text-muted-foreground" />
            <h2 id={id}>{project.metadata.name}</h2>
            <PhaseBadge phase={project.status.phase} />
          </CardTitle>
          <CardDescription>
            <code className="font-mono text-xs">{projectId}</code>
          </CardDescription>
          <CardAction>
            <Badge variant="secondary" className="tabular-nums">
              {t("projects.envCount", { count: formatNumber(environments.items.length) })}
            </Badge>
          </CardAction>
        </CardHeader>
        {environments.items.length === 0 ? (
          <div className="p-5">
            <NextStep command="codename env create">{t("projects.emptyEnvs")}</NextStep>
          </div>
        ) : (
          <EnvironmentTable orgId={orgId} projectId={projectId} projectName={project.metadata.name} environments={environments.items} />
        )}
      </Card>
    </section>
  );
}

function EnvironmentTable({
  orgId,
  projectId,
  projectName,
  environments,
}: {
  orgId: string;
  projectId: string;
  projectName: string;
  environments: readonly Environment[];
}) {
  const { t } = useI18n();
  return (
    <Table>
      <TableCaption className="sr-only">{t("projects.envsOf", { name: projectName })}</TableCaption>
      <TableHeader className="bg-muted/40">
        <TableRow className="hover:bg-transparent">
          <TableHead scope="col" className="pl-5 text-muted-foreground">
            {t("projects.colEnv")}
          </TableHead>
          <TableHead scope="col" className="text-muted-foreground">
            {t("projects.colPhase")}
          </TableHead>
          <TableHead scope="col" className="text-muted-foreground">
            {t("projects.colCreated")}
          </TableHead>
          <TableHead scope="col" className="pr-5 text-right text-muted-foreground">
            {t("projects.colOpen")}
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {environments.map((env) => {
          const envId = env.metadata.uid;
          return (
            <TableRow key={envId}>
              <TableCell className="py-3 pl-5">
                <span className="flex flex-wrap items-center gap-2">
                  <Link
                    to={{ name: "environment", params: { org: orgId, project: projectId, env: envId } }}
                    className="font-medium underline-offset-4 hover:underline"
                  >
                    {env.metadata.name}
                  </Link>
                  {isProduction(env) ? <ProductionBadge /> : null}
                  {env.spec.aiPolicy.protected ? <ProtectedBadge /> : null}
                </span>
              </TableCell>
              <TableCell>
                <PhaseBadge phase={env.status.phase} />
              </TableCell>
              <TableCell className="text-muted-foreground tabular-nums">
                <Time value={env.metadata.createdAt} />
              </TableCell>
              <TableCell className="pr-5 text-right">
                <Button asChild variant="ghost" size="sm">
                  <Link to={{ name: "environment", params: { org: orgId, project: projectId, env: envId } }}>
                    {t("projects.openEnv")}
                    <ChevronRight />
                  </Link>
                </Button>
              </TableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}
