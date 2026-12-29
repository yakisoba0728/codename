// SC-02 projects and environments (docs/design/05-ux.md §9): the projects of
// the organization, each with its environments; the production environment is
// marked and every environment links to its apps.
import { FolderKanban, FolderOpen, Server } from "lucide-react";
import { useMemo, useState } from "react";
import type { Environment } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { BuildConnections } from "./BuildConnections";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { HeaderLink, RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, envCreateBody, projectCreateBody } from "@/lib/cli";
import { ATTENTION_PHASES } from "@/lib/phase";
import { latestCondition } from "../sc04-servers/servers";
import { projectCopy } from "./copy";
import { ListFilters, MoreRows, ROW_BATCH } from "./ListFilters";
import { ProductionBadge, ProtectedBadge } from "./badges";
import {
  countEnvironments, filterProjects, isComplete, isProduction, loadProjects, projectCounts,
  type ProjectFilter, type ProjectMatch, type ProjectsView,
} from "./projects";
import { CreateEnvironment, CreateProject } from "./ProjectActions";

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
          <>
            {orgName ? <CreateProject orgId={orgId} name={orgName} /> : null}
            <HeaderLink to={{ name: "servers", params: { org: orgId } }} icon={Server}>{t("screen.servers")}</HeaderLink>
            <RefreshButton onClick={view.reload} />
          </>
        }
      />
      {orgName ? <BuildConnections key={orgId} orgId={orgId} /> : null}
      <AsyncContent
        state={view}
        isEmpty={(data) => data.projects.complete && data.entries.length === 0}
        empty={
          <EmptyState
            icon={FolderOpen}
            command={cli.projectCreate({ org: orgId })}
            example={{ file: "project.json", body: projectCreateBody() }}
          >
            {t("projects.emptyProjects")}
          </EmptyState>
        }
      >
        {(data) => <ProjectList data={data} orgId={orgId} orgName={orgName} retry={view.reload} />}
      </AsyncContent>
    </>
  );
}

function ProjectList({ data, orgId, orgName, retry }: {
  data: ProjectsView;
  orgId: string;
  orgName?: string;
  retry: () => void;
}) {
  const { t, locale, formatNumber } = useI18n();
  const copy = projectCopy[locale];
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<ProjectFilter>("all");
  const [shown, setShown] = useState(ROW_BATCH);
  const counts = useMemo(() => projectCounts(data.entries), [data]);
  const matches = useMemo(() => filterProjects(data.entries, query, filter), [data, query, filter]);
  const active = !!query.trim() || filter !== "all";
  const loaded = countEnvironments(data);
  const failed = data.projects.failure || data.entries.some((entry) => entry.environments.failure);
  const totals = (projects: number, envs: number) =>
    `${t("projects.projectCount", { count: formatNumber(projects) })} · ${t("projects.envCount", { count: formatNumber(envs) })}`;
  return (
    <>
      <div className="flex min-w-0 flex-col gap-3">
        <p className="text-sm text-muted-foreground">
          {orgName ? `${t("projects.projectsOf", { name: orgName })} · ` : ""}
          {totals(data.entries.length, loaded)}
        </p>
        {isComplete(data) ? null : (
          <PartialNote>
            {failed ? copy.partial : t("projects.partial", { projects: formatNumber(data.entries.length), envs: formatNumber(loaded) })}
          </PartialNote>
        )}
        {data.projects.failure ? <ProblemCard error={data.projects.failure.error} onRetry={retry} /> : null}
        <ListFilters<ProjectFilter>
          label={copy.projectSearch}
          query={query}
          onQuery={(value) => { setQuery(value); setShown(ROW_BATCH); }}
          filter={filter}
          onFilter={(value) => { setFilter(value); setShown(ROW_BATCH); }}
          options={[
            { value: "all", label: t("operations.groupAll") },
            { value: "attention", label: copy.projectIssues(formatNumber(counts.projects), formatNumber(counts.environments)) },
            { value: "production", label: t("projects.production"), count: counts.production },
            { value: "protected", label: t("projects.protected"), count: counts.protectedEnvs },
            ...(counts.incomplete ? [{ value: "incomplete" as const, label: copy.incomplete, count: counts.incomplete }] : []),
          ]}
          results={!matches.length ? copy.noResults : active
            ? `${copy.results} · ${totals(matches.length, matches.reduce((n, m) => n + m.visible.length, 0))}` : ""}
        />
      </div>
      {matches.slice(0, shown).map((match) => (
        <ProjectSection key={match.entry.project.metadata.uid} orgId={orgId} match={match} retry={retry} />
      ))}
      <MoreRows shown={shown} total={matches.length} onMore={() => setShown(shown + ROW_BATCH)} />
    </>
  );
}

function ProjectSection({ orgId, match, retry }: { orgId: string; match: ProjectMatch; retry: () => void }) {
  const { t, locale, formatNumber } = useI18n();
  const copy = projectCopy[locale];
  const { entry: { project, environments }, visible } = match;
  const projectId = project.metadata.uid;
  const [shown, setShown] = useState(ROW_BATCH);
  const condition = ATTENTION_PHASES.has(project.status.phase) ? latestCondition(project.status.conditions) : undefined;
  const count = !environments.complete && !environments.items.length ? undefined : visible.length;
  return (
    <Section
      icon={FolderKanban}
      title={<UntrustedText text={project.metadata.name} source="project" />}
      description={<Ident value={projectId} className="text-xs" />}
      aside={
        <div className="flex flex-wrap items-center gap-2">
          <PhaseBadge phase={project.status.phase} />
          <CreateEnvironment orgId={orgId} projectId={projectId} name={project.metadata.name} />
        </div>
      }
      count={count}
      countLabel={t("projects.envCount", { count: formatNumber(visible.length) })}
      flush
    >
      {condition ? (
        <SectionBody className="border-b py-3">
          <SectionNote>
            {copy.envIssue} · <UntrustedText text={condition.message || condition.reason} source="condition" />
          </SectionNote>
        </SectionBody>
      ) : null}
      {environments.complete ? null : (
        <SectionBody className="border-b py-3">
          <PartialNote>{copy.partialEnvs} · {t("projects.envCount", { count: formatNumber(environments.items.length) })}</PartialNote>
          {environments.failure ? <ProblemCard headingLevel={3} error={environments.failure.error} onRetry={retry} /> : null}
        </SectionBody>
      )}
      {visible.length ? (
        <>
          <EnvironmentTable orgId={orgId} projectId={projectId} projectName={project.metadata.name} environments={visible.slice(0, shown)} />
          <MoreRows shown={shown} total={visible.length} onMore={() => setShown(shown + ROW_BATCH)} />
        </>
      ) : environments.items.length ? (
        <SectionBody><SectionNote>{copy.noEnvironments}</SectionNote></SectionBody>
      ) : environments.complete ? (
        <SectionBody>
          <NextStep
            command={cli.envCreate({ org: orgId, project: projectId })}
            example={{ file: "env.json", body: envCreateBody() }}
          >
            {t("projects.emptyEnvs")}
          </NextStep>
        </SectionBody>
      ) : null}
    </Section>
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
    <DataTable
      caption={t("projects.envsOf", { name: projectName })}
      minWidth="min-w-[36rem]"
      columns={[
        { label: t("projects.colEnv") },
        { label: t("projects.colPhase") },
        { label: t("projects.colCreated") },
        { label: t("projects.openEnv"), hidden: true },
      ]}
    >
      {environments.map((env) => {
        const to = { name: "environment", params: { org: orgId, project: projectId, env: env.metadata.uid } } as const;
        const condition = ATTENTION_PHASES.has(env.status.phase) ? latestCondition(env.status.conditions) : undefined;
        return (
          <TableRow key={env.metadata.uid}>
            <TableCell>
              <span className="flex flex-wrap items-center gap-2">
                <TextLink to={to} className="font-medium">
                  <UntrustedText text={env.metadata.name} source="environment" />
                </TextLink>
                {isProduction(env) ? <ProductionBadge /> : null}
                {env.spec.aiPolicy.protected ? <ProtectedBadge /> : null}
              </span>
            </TableCell>
            <TableCell>
              <PhaseBadge phase={env.status.phase} />
              {condition ? (
                <span className="mt-1 block max-w-60 text-xs text-muted-foreground">
                  <UntrustedText source="condition" text={condition.reason} />
                </span>
              ) : null}
            </TableCell>
            <TableCell className="text-muted-foreground">
              <Time value={env.metadata.createdAt} mode="relative" />
            </TableCell>
            <TableCell className="text-right">
              <TextLink to={{ name: "domains", params: to.params }} className="mr-3 text-xs">{t("screen.domains")}</TextLink>
              <RowLink to={to}>{t("projects.openEnv")}</RowLink>
            </TableCell>
          </TableRow>
        );
      })}
    </DataTable>
  );
}
