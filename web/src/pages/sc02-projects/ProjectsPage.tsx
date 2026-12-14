// SC-02 projects and environments (docs/design/05-ux.md §9): the projects of
// the organization, each with its environments; the production environment is
// marked and every environment links to its apps.
import { FolderKanban, FolderOpen } from "lucide-react";
import type { Environment } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Ident } from "@/components/Ident";
import { NextStep } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { cli, envCreateBody, projectCreateBody } from "@/lib/cli";
import { ProductionBadge, ProtectedBadge } from "./badges";
import { countEnvironments, isComplete, isProduction, loadProjects, type ProjectEntry } from "./projects";

export function ProjectsPage({ params }: PageProps<"projects">) {
  const { client, orgs } = useAppContext();
  const { t, formatNumber } = useI18n();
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
        actions={<RefreshButton onClick={view.reload} />}
      />
      <AsyncContent
        state={view}
        isEmpty={(data) => data.entries.length === 0}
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
        {(data) => (
          <>
            <p className="text-sm text-muted-foreground">
              {orgName ? `${t("projects.projectsOf", { name: orgName })} · ` : ""}
              {t("projects.projectCount", { count: formatNumber(data.entries.length) })} ·{" "}
              {t("projects.envCount", { count: formatNumber(countEnvironments(data)) })}
            </p>
            {isComplete(data) ? null : (
              <PartialNote>
                {t("projects.partial", { projects: data.entries.length, envs: countEnvironments(data) })}
              </PartialNote>
            )}
            {data.entries.map((entry) => (
              <ProjectSection key={entry.project.metadata.uid} orgId={orgId} entry={entry} />
            ))}
          </>
        )}
      </AsyncContent>
    </>
  );
}

function ProjectSection({ orgId, entry }: { orgId: string; entry: ProjectEntry }) {
  const { t, formatNumber } = useI18n();
  const { project, environments } = entry;
  const projectId = project.metadata.uid;

  return (
    <Section
      icon={FolderKanban}
      title={<UntrustedText text={project.metadata.name} source="project" />}
      description={<Ident value={projectId} className="text-xs" />}
      aside={<PhaseBadge phase={project.status.phase} />}
      count={environments.items.length}
      countLabel={t("projects.envCount", { count: formatNumber(environments.items.length) })}
      flush
    >
      {environments.items.length === 0 ? (
        <SectionBody>
          <NextStep
            command={cli.envCreate({ org: orgId, project: projectId })}
            example={{ file: "env.json", body: envCreateBody() }}
          >
            {t("projects.emptyEnvs")}
          </NextStep>
        </SectionBody>
      ) : (
        <EnvironmentTable orgId={orgId} projectId={projectId} projectName={project.metadata.name} environments={environments.items} />
      )}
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
            </TableCell>
            <TableCell className="text-muted-foreground">
              <Time value={env.metadata.createdAt} mode="relative" />
            </TableCell>
            <TableCell className="text-right">
              <RowLink to={to}>{t("projects.openEnv")}</RowLink>
            </TableCell>
          </TableRow>
        );
      })}
    </DataTable>
  );
}
