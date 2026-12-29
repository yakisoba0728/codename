import { KeyRound, ShieldCheck, TerminalSquare } from "lucide-react";
import { useState } from "react";
import { validId } from "@/api/changes";
import type { SecretRef, SubjectRef } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Command } from "@/components/Command";
import { CopyButton } from "@/components/CopyButton";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import { bindBody, cli, isUuid, revokeBody, secretCli } from "@/lib/cli";
import { cn } from "@/lib/utils";
import { SecretActions, SetSecret } from "./SecretActions";
import { secretMessages } from "./messages";
import {
  loadSecrets,
  runtimeSetExample,
  scopeOf,
  sortSecrets,
  summarize,
  usedByOf,
  versionOf,
  type SecretsData,
} from "./secrets";

export function SecretsPage({ params }: PageProps<"secrets">) {
  const { client } = useAppContext();
  const { t, formatNumber, locale } = useI18n();
  const org = params.org;
  const data = useApi((signal) => loadSecrets(client, org, signal), [client, org]);

  return (
    <>
      <PageHeader
        title={t("screen.secrets")}
        icon={KeyRound}
        description={t("secrets.description")}
        actions={<><SetSecret orgId={org} /><RefreshButton onClick={data.reload} /></>}
      />
      <AsyncContent state={data}>
        {(d) => (
          <>
            <ValueNote />
            {d.secrets.complete ? null : (
              <>
                <PartialNote>{t("secrets.partialNote", { count: formatNumber(d.secrets.items.length) })}</PartialNote>
                <NextStep command={secretCli.list(org)}>{secretMessages[locale].partial}</NextStep>
              </>
            )}
            {d.secrets.items.length > 0 ? (
              <SecretsTable org={org} data={d} />
            ) : d.secrets.complete ? (
              <EmptyState icon={KeyRound}>{t("secrets.empty")}</EmptyState>
            ) : null}
            <ChangeSteps org={org} hasReferences={d.secrets.items.length > 0} />
          </>
        )}
      </AsyncContent>
    </>
  );
}

function ValueNote() {
  const { t } = useI18n();
  return (
    <p role="note" className="flex items-start gap-2 text-sm text-muted-foreground">
      <ShieldCheck className="mt-0.5 size-4 shrink-0" />
      <span>{t("secrets.valueNote")}</span>
    </p>
  );
}

function SecretsTable({ org, data }: { org: string; data: SecretsData }) {
  const { t, formatNumber, locale } = useI18n();
  const rows = sortSecrets(data.secrets.items);
  const summary = summarize(rows);
  return (
    <Section
      icon={KeyRound}
      title={t("secrets.listTitle")}
      description={t("secrets.listHint")}
      count={rows.length}
      flush
    >
      <SectionBody className="border-b">
        <Facts
          label={t("secrets.summaryLabel")}
          items={[
            [t("secrets.summaryTotal"), formatNumber(summary.total)],
            [t("secrets.summaryAttention"), formatNumber(summary.needsAttention)],
            [t("secrets.summaryUnused"), formatNumber(summary.unused)],
          ]}
        />
        <SectionNote>{secretMessages[locale].usage}</SectionNote>
      </SectionBody>
      <DataTable
        caption={t("secrets.listTitle")}
        minWidth="min-w-[64rem]"
        columns={[
          { label: t("secrets.colName") },
          { label: t("secrets.colScope") },
          { label: t("secrets.colVersion"), align: "right" },
          { label: t("secrets.colUsedBy") },
          { label: t("secrets.colCreated") },
          { label: t("secrets.colChanged") },
          { label: t("secrets.colState") },
        ]}
      >
        {rows.map((secret) => (
          <TableRow key={secret.metadata.uid} className={cn(secret.status.phase === "Decommissioned" && "opacity-70")}>
            <TableCell className="max-w-[18rem]">
              <div className="flex min-w-0 flex-col gap-0.5">
                <UntrustedText text={secret.metadata.name} source="secret" className="font-medium" />
                <UntrustedText text={secret.spec.key} source="secret-key" mono className="text-xs text-muted-foreground" />
              </div>
            </TableCell>
            <TableCell>
              <ScopeCell org={org} secret={secret} data={data} />
            </TableCell>
            <TableCell className="text-right tabular-nums">
              <Version secret={secret} />
            </TableCell>
            <TableCell>
              <UsedBy org={org} secret={secret} data={data} />
            </TableCell>
            <TableCell className="text-muted-foreground">
              <Time value={secret.metadata.createdAt} mode="relative" />
            </TableCell>
            <TableCell className="text-muted-foreground">
              <Time value={secret.metadata.updatedAt} mode="relative" />
            </TableCell>
            <TableCell>
              <div className="flex flex-wrap items-center gap-1.5">
                <PhaseBadge phase={secret.status.phase} />
                {secret.status.needsReview === true ? <ToneBadge tone="warn">{t("secrets.needsReview")}</ToneBadge> : null}
              </div>
              <ReferenceCommands secret={secret} org={org} />
            </TableCell>
          </TableRow>
        ))}
      </DataTable>
    </Section>
  );
}

function ReferenceCommands({ secret, org }: { secret: SecretRef; org: string }) {
  const { t, locale } = useI18n();
  const copy = secretMessages[locale];
  const [open, setOpen] = useState(false);
  const held = secret.status.needsReview === true;
  const { uid, generation } = secret.metadata;
  const review = secretCli.reviewRevoke(secret, org);
  const example = open && !held ? runtimeSetExample(secret, org) : undefined;
  return (
    <details className="mt-2 max-w-sm text-sm whitespace-normal" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer font-medium">{held ? t("secrets.reviewTitle") : copy.inspect}</summary>
      {open || held ? (
        <div className="mt-2 flex min-w-64 flex-col items-start gap-2">
          <span className="inline-flex max-w-full items-center gap-1">
            <Code className="select-all [overflow-wrap:anywhere]">{uid}</Code>
            {isUuid(uid) ? <CopyButton text={uid} /> : null}
          </span>
          <span>{copy.generation} <Code>{generation}</Code></span>
          {secret.status.platformGenerated ? <p>{locale === "ko" ? "플랫폼 관리 키" : "Platform-managed key"}</p> : null}
          {!held && !secret.status.platformGenerated && validId(secret.status.versionRef) ? (
            <span className="flex max-w-full flex-wrap items-center gap-1">
              {locale === "ko" ? "버전 ID" : "Version ID"} · {secret.status.purpose}
              <Code className="select-all [overflow-wrap:anywhere]">{secret.status.versionRef}</Code>
              <CopyButton text={secret.status.versionRef} />
            </span>
          ) : null}
          <p className="text-muted-foreground">{held ? t("secrets.reviewCheck") : copy.check}</p>
          <SecretActions secret={secret} orgId={org} />
          <Command>{secretCli.show(uid, org)}</Command>
          {held ? <p className="text-warning">{copy.blocked}</p> : null}
          {review ? (
            <>
              <p className="text-muted-foreground">{t("secrets.reviewRevoke")}</p>
              <Command>{review}</Command>
            </>
          ) : null}
          {example ? (
            <>
              <p className="text-muted-foreground">{copy.runtime}</p>
              <Command>{example}</Command>
            </>
          ) : null}
          <p className="text-muted-foreground">{copy.changed}</p>
        </div>
      ) : null}
    </details>
  );
}

function Version({ secret }: { secret: SecretRef }) {
  const { t } = useI18n();
  const version = versionOf(secret);
  return version === undefined ? <Dash /> : <>{t("secrets.versionValue", { version })}</>;
}

/** The narrowest scope of the secret, with the project and environment names when they could be read. */
function ScopeCell({ org, secret, data }: { org: string; secret: SecretRef; data: SecretsData }) {
  const { t } = useI18n();
  const scope = scopeOf(secret);
  const { project, environment } = secret.metadata;
  const projectName = project === undefined ? undefined : data.projects.get(project);
  const envName = environment === undefined ? undefined : data.environments.get(environment);
  const label = { org: t("secrets.scopeOrg"), project: t("secrets.scopeProject"), environment: t("secrets.scopeEnvironment") }[scope];
  const projectNode =
    project === undefined ? null : projectName === undefined ? <Ident value={project} /> : <UntrustedText text={projectName} source="project" />;
  const envNode =
    environment === undefined ? null : envName === undefined ? (
      <Ident value={environment} />
    ) : (
      <UntrustedText text={envName} source="environment" />
    );
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <span>{label}</span>
      {scope === "org" ? null : (
        <span className="text-xs text-muted-foreground">
          {projectNode}
          {envNode === null ? null : (
            <>
              {projectNode === null ? null : " / "}
              {project !== undefined && environment !== undefined ? (
                <TextLink to={{ name: "environment", params: { org, project, env: environment } }}>{envNode}</TextLink>
              ) : (
                envNode
              )}
            </>
          )}
        </span>
      )}
    </div>
  );
}

function UsedBy({ org, secret, data }: { org: string; secret: SecretRef; data: SecretsData }) {
  const { t } = useI18n();
  const users = usedByOf(secret);
  if (users.length === 0) return <span className="text-muted-foreground">{t("secrets.unused")}</span>;
  return (
    <ul className="flex min-w-0 flex-col gap-0.5">
      {users.map((subject) => (
        <li key={`${subject.kind}:${subject.uid}`} className="min-w-0">
          <Subject org={org} subject={subject} data={data} />
        </li>
      ))}
    </ul>
  );
}

function Subject({ org, subject, data }: { org: string; subject: SubjectRef; data: SecretsData }) {
  const app = subject.kind === "Application" ? data.apps.get(subject.uid) : undefined;
  if (app !== undefined) {
    return (
      <TextLink to={{ name: "app", params: { org, project: app.project, env: app.env, app: subject.uid } }}>
        <UntrustedText text={app.name} source="application" />
      </TextLink>
    );
  }
  return (
    <span className="inline-flex min-w-0 items-baseline gap-1.5">
      <Code muted>{subject.kind}</Code>
      {subject.kind === "Server" ? (
        <TextLink to={{ name: "server", params: { org, server: subject.uid } }}>
          <Ident value={subject.uid} />
        </TextLink>
      ) : (
        <Ident value={subject.uid} />
      )}
    </span>
  );
}

/** A JSON request body for a plan command: text to write into the file, not a command to run. */
function JsonBody({ children }: { children: string }) {
  return (
    <div className="inline-flex min-w-0 items-start gap-1 rounded-md border bg-muted/50 px-3 py-1.5">
      <code className="min-w-0 font-mono text-sm text-foreground [overflow-wrap:anywhere] select-all">{children}</code>
      <CopyButton text={children} />
    </div>
  );
}

/** The write-only flows as CLI commands (the web UI is read-only). */
function ChangeSteps({ org, hasReferences }: { org: string; hasReferences: boolean }) {
  const { t, locale } = useI18n();
  const copy = secretMessages[locale];
  return (
    <Section icon={TerminalSquare} title={t("secrets.changeTitle")} description={t("secrets.changeHint")}>
      <SectionNote>{t("app.exampleNote")}</SectionNote>
      <NextSteps label={t("secrets.changeTitle")}>
        <NextStep command={secretCli.set({ org })}>
          {t("secrets.nextSet")} {copy.newKey}
        </NextStep>
        <SectionNote>{copy.stdin}</SectionNote>
        {hasReferences ? (
          <>
            <NextStep command={secretCli.bind(undefined, { org })}>{t("secrets.nextBind")} {copy.bind}</NextStep>
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              {t("secrets.bodyBind")}
              <JsonBody>{bindBody()}</JsonBody>
            </div>
            <NextStep command={secretCli.revoke(undefined, { org })}>{t("secrets.nextRevoke")} {copy.revoke}</NextStep>
            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              {t("secrets.bodyRevoke")}
              <JsonBody>{revokeBody()}</JsonBody>
            </div>
          </>
        ) : null}
        <NextStep command={cli.planShow()}>
          {copy.review} <TextLink to={{ name: "approvals", params: { org } }}>{t("screen.approvals")}</TextLink>
        </NextStep>
        <NextStep command={cli.planApply()}>{t("secrets.nextApply")} {copy.apply}</NextStep>
      </NextSteps>
    </Section>
  );
}

