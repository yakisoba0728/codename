// Installation backups can be planned here. Restore and re-trust stay on the installation host.
import { CheckDestination, DestinationPlan, PolicyPlan, RunBackup, VerifyBackup } from "./BackupActions";
import { WorkloadBackupGuide } from "./WorkloadBackupGuide";
import { ArchiveRestore, Database, DatabaseBackup, HardDrive, ListChecks, RotateCcw, Server, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { Command } from "@/components/Command";
import { Button } from "@/components/ui/button";
import { ConditionsSection } from "@/components/ConditionsTable";
import { DataTable } from "@/components/DataTable";
import { EmptyState } from "@/components/EmptyState";
import { Facts } from "@/components/Facts";
import { Ident } from "@/components/Ident";
import { NextStep, NextSteps } from "@/components/NextStep";
import { PageHeader } from "@/components/PageHeader";
import { PartialNote } from "@/components/PartialNote";
import { PhaseBadge, ToneBadge } from "@/components/PhaseBadge";
import { ProblemCard } from "@/components/ProblemCard";
import { RefreshButton } from "@/components/RefreshButton";
import { Section, SectionBody, SectionNote } from "@/components/Section";
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import {
  backupFromQuery,
  backupScope,
  backupsOfScope,
  canVerify,
  destinationName,
  destinationState,
  destinationUse,
  isCurrentlyVerified,
  isFailedBackup,
  lastCompleted,
  lastVerified,
  loadBackup,
  loadBackups,
  policiesOfScope,
  policyName,
  problemOf,
  recoveryInProgress,
  restoreSource,
  STALE_DAYS,
  type BackupsData,
  type Scope,
} from "./backups";
import { backupMessages } from "./backupMessages";
import type { Backup, BackupDestinationSummary, BackupPolicy } from "@/api/types";
import { backupCli, restoreCli } from "@/lib/cli";

/** Number of rows revealed at a time within the loaded history. */
const BACKUP_ROWS = 20;

const backupRoute = (uid: string) => ({ name: "backups", query: { backup: uid } }) as const;

export function BackupsPage({ query }: PageProps<"backups">) {
  const { client, access } = useAppContext();
  const { t, formatNumber } = useI18n();
  const data = useApi((signal) => loadBackups(client, signal), [client]);
  const selected = backupFromQuery(query);

  return (
    <>
      <PageHeader
        title={t("screen.backups")}
        screen="SC-13"
        icon={ArchiveRestore}
        description={t("backups.description")}
        actions={<><DestinationPlan /><RefreshButton onClick={data.reload} /></>}
      />
      {recoveryInProgress(access) ? <RecoveryProgress /> : null}
      <WorkloadBackupGuide />
      <AsyncContent
        state={data}
        isEmpty={(d) => !selected && [d.policies, d.backups, d.destinations].every((list) => list.complete && list.items.length === 0)}
        empty={
          <EmptyState icon={DatabaseBackup} command={backupCli.destinationList()}>
            {t("backups.emptyAll")}
          </EmptyState>
        }
      >
        {(d) => (
          <>
            {([["backups.policiesTitle", d.policies], ["backups.backupsTitle", d.backups],
              ["backups.destinationsTitle", d.destinations]] as const).map(([label, list]) =>
              "error" in list ? (
                <div key={label} className="flex flex-col gap-2">
                  <strong className="text-sm">{t(label)}</strong>
                  <ProblemCard error={list.error} onRetry={data.reload} />
                </div>
              ) : null,
            )}
            {[d.policies, d.backups, d.destinations].some((list) => !list.complete && !("error" in list)) ? (
              <PartialNote>
                {t("app.partialCount", {
                  count: formatNumber(d.policies.items.length + d.backups.items.length + d.destinations.items.length),
                })}
              </PartialNote>
            ) : null}
            <BackupContent key={selected} selected={selected} initial={d} reload={data.reload} />
          </>
        )}
      </AsyncContent>
    </>
  );
}

function RecoveryProgress() {
  const { access } = useAppContext();
  const { t, locale } = useI18n();
  const copy = backupMessages[locale];
  const stage = access.recovery?.stage;
  return (
    <Section icon={RotateCcw} title={t("backups.restoreTitle")} aside={<ToneBadge tone="warn">{t("security.restoreLocked")}</ToneBadge>}>
      {access.recovery?.emergency ? <SectionNote className="text-warning">{copy.emergency}</SectionNote> : null}
      {stage && stage !== "unlocked" ? (
        <SectionNote><Code>{stage}</Code> · {copy[stage]}</SectionNote>
      ) : null}
      <NextStep command={restoreCli.status()}>{copy.resume}</NextStep>
    </Section>
  );
}

function BackupContent({ initial, selected, reload }: { initial: BackupsData; selected: string | undefined; reload: () => void }) {
  const { client, access } = useAppContext();
  const { locale } = useI18n();
  const copy = backupMessages[locale];
  const detail = useApi<Backup | undefined>(
    (signal) => selected ? loadBackup(client, selected, signal) : Promise.resolve(undefined),
    [client, selected],
  );
  // Only the requested detail can populate commands. It may have changed
  // since the list was read, or fall beyond the list's page cap.
  const chosen = detail.status === "ready" ? detail.data : undefined;
  const data = chosen ? {
    ...initial,
    backups: {
      ...initial.backups,
      items: [chosen, ...initial.backups.items.filter((row) => row.metadata.uid !== chosen.metadata.uid)],
    },
  } : initial;
  const unresolved = backupsOfScope(data.backups.items, data.policies.items, undefined);
  return (
    <>
      {selected ? (
        <AsyncContent state={detail}>
          {(backup) => backup ? <BackupDetail backup={backup} data={data} /> : null}
        </AsyncContent>
      ) : null}
      {"error" in data.policies ? null : (
        <>
          <ScopeSection scope="cp" data={data} />
          <ScopeSection scope="app" data={data} />
        </>
      )}
      {unresolved.length ? (
        <Section title={copy.unclassified} description={copy.unknown} icon={HardDrive}>
          <BackupsTable backups={unresolved} policies={data.policies.items} complete={data.backups.complete} />
        </Section>
      ) : null}
      {"error" in data.destinations ? null : <DestinationsSection data={data} reload={reload} />}
      {recoveryInProgress(access) ? null : <RestoreSection data={data} selected={selected} chosen={chosen} />}
    </>
  );
}

// ---------------------------------------------------------------------------
// CP and app data: last verification, policies and backups of one group

function ScopeSection({ scope, data }: { scope: Scope; data: BackupsData }) {
  const { access } = useAppContext();
  const { t, formatNumber, locale } = useI18n();
  const copy = backupMessages[locale];
  const policies = policiesOfScope(data.policies.items, scope);
  const backups = backupsOfScope(data.backups.items, data.policies.items, scope);
  const verified = lastVerified(backups);
  const completed = lastCompleted(backups);
  const complete = data.policies.complete && data.backups.complete;
  // An empty management inventory cannot establish the health of node jobs.
  if (scope === "app" && complete && !policies.length && !backups.length) {
    return (
      <Section icon={Database} title={t("backups.appTitle")} description={t("backups.appHint")}>
        <SectionNote>{t("backups.noPolicies")}</SectionNote>
      </Section>
    );
  }
  const latest = new Map<string, Backup>();
  for (const backup of backups) {
    if (!latest.has(backup.spec.policyRef)) latest.set(backup.spec.policyRef, backup);
  }
  const latestRuns = [...latest.values()];
  const failed = latestRuns.find(isFailedBackup);
  const hasUnverified = latestRuns.some((row) => !isCurrentlyVerified(row));
  const verifiedPolicies = new Set(backups.filter(isCurrentlyVerified).map((row) => row.spec.policyRef));
  const hasScheduleIssue = policies.some((p) =>
    p.status.conditions.some((condition) => condition.type === "ScheduledBackup" && condition.status === "False"));
  const attention = !complete || hasUnverified || (verified !== undefined && verifiedPolicies.size < policies.length) ||
    (scope === "cp" && access.drEvidenceConfigured === false) ||
    policies.some((p) => problemOf(p.status.conditions) !== undefined);
  const cpPolicies = scope === "cp" ? policies : [];
  const checkpointIds = [
    ...new Set(cpPolicies.map((p) => p.spec.recoveryCheckpoint?.destinationRef).filter((v): v is string => v !== undefined)),
  ];
  const now = Date.now();

  return (
    <Section
      icon={scope === "cp" ? Server : Database}
      title={t(scope === "cp" ? "backups.cpTitle" : "backups.appTitle")}
      description={t(scope === "cp" ? "backups.cpHint" : "backups.appHint")}
      aside={
        <ToneBadge tone={verified && !attention ? "ok" : "warn"}>
          {attention ? copy.needsAttention : t(verified ? "backups.scopeVerified" : "backups.scopeUnverified")}
        </ToneBadge>
      }
    >
      <Facts
        items={[
          [
            t("backups.lastVerified"),
            verified ? (
              <span className="inline-flex flex-wrap items-baseline gap-x-2">
                <Time value={verified.status.verifiedAt} mode="both" />
                <TextLink to={backupRoute(verified.metadata.uid)}>
                  <UntrustedText text={verified.metadata.name} source="backup" />
                </TextLink>
              </span>
            ) : (
              <span className="text-warning">{complete ? t("backups.noneVerified") : t("app.notObserved")}</span>
            ),
          ],
          [
            t("backups.lastCompleted"),
            completed ? (
              <span className="inline-flex flex-wrap items-center gap-2">
                <Time value={completed.status.completedAt} mode="both" />
                <BackupPhase backup={completed} />
                <TextLink to={backupRoute(completed.metadata.uid)}>
                  <UntrustedText text={completed.metadata.name} source="backup" />
                </TextLink>
              </span>
            ) : <span className="text-muted-foreground">{complete ? t("backups.noneCompleted") : t("app.notObserved")}</span>,
          ],
          [t("backups.policyCount"), <span className="tabular-nums">{formatNumber(policies.length)}</span>],
          [copy.current, complete && policies.length ? `${formatNumber(verifiedPolicies.size)} / ${formatNumber(policies.length)}` : <Dash />],
          ...(scope === "cp"
            ? ([
                [
                  t("backups.checkpoint"),
                  checkpointIds.length === 0 ? (
                    access.drEvidenceConfigured ? <span>{t("security.drEvidenceYes")}</span> : <Dash />
                  ) : (
                    <span className="flex flex-col gap-1">
                      {checkpointIds.map((id) => {
                        const destination = data.destinations.items.find((d) => d.uid === id);
                        return (
                          <span key={id} className="inline-flex flex-wrap items-center gap-2">
                            <UntrustedText text={destination?.name ?? id} source="destination" />
                            {destination ? <DestinationBadge destination={destination} now={now} /> : null}
                          </span>
                        );
                      })}
                    </span>
                  ),
                ],
              ] as const)
            : []),
        ]}
      />
      {!complete ? <PartialNote>{copy.partial}</PartialNote> : null}
      {verified && hasUnverified ? <SectionNote className="text-warning">{copy.previousOnly}</SectionNote> : null}
      {scope === "cp" && data.policies.complete && checkpointIds.length === 0 && !access.drEvidenceConfigured ? (
        <SectionNote className="text-warning">{t("backups.checkpointNone")}</SectionNote>
      ) : null}
      {data.policies.complete || policies.length > 0 ? <PoliciesTable policies={policies} destinations={data.destinations.items} /> : null}
      {hasScheduleIssue ? <NextStep command={backupCli.policyList()}>{copy.scheduleNext}</NextStep> : null}
      {complete || backups.length > 0 ? (
        <BackupsTable backups={backups} policies={data.policies.items} complete={data.backups.complete} />
      ) : null}
      {failed ? (
        <NextStep command={backupCli.show(failed.metadata.uid)}>{t("backups.nextFailed")}</NextStep>
      ) : null}
    </Section>
  );
}

function PoliciesTable({ policies, destinations }: { policies: readonly BackupPolicy[]; destinations: readonly BackupDestinationSummary[] }) {
  const { t, locale } = useI18n();
  return (
    <Section icon={ListChecks} title={t("backups.policiesTitle")} count={policies.length} level={3} flush>
      {policies.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("backups.noPolicies")}</SectionNote>
        </SectionBody>
      ) : (
        <DataTable
          caption={t("backups.policiesCaption")}
          minWidth="min-w-[44rem]"
          columns={[
            { label: t("backups.colName") },
            { label: t("backups.colPhase") },
            { label: t("backups.colSchedule") },
            { label: backupMessages[locale].policyOutcome },
            { label: t("backups.colRetention"), align: "right" },
            { label: t("backups.colDestination") },
            { label: t("backups.colTarget") },
          ]}
        >
          {policies.map((policy) => {
            const destination = destinationName(destinations, policy.spec.destinationRef);
            return (
              <TableRow key={policy.metadata.uid}>
                <TableCell className="font-medium">
                  <UntrustedText text={policy.metadata.name} source="backup-policy" />
                  <div className="mt-2 flex flex-wrap gap-2">
                    <RunBackup policy={policy} />
                    <PolicyPlan policy={policy} destinations={destinations} />
                  </div>
                </TableCell>
                <TableCell>
                  <PhaseBadge phase={policy.status.phase} />
                </TableCell>
                <TableCell>
                  <Code>{policy.spec.schedule}</Code>
                </TableCell>
                <TableCell className="min-w-48 whitespace-normal">
                  <PolicyOutcome policy={policy} />
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {t("backups.retentionDays", { count: policy.spec.retentionDays })}
                </TableCell>
                <TableCell>
                  {destination !== undefined ? (
                    <UntrustedText text={destination} source="destination" />
                  ) : (
                    <span className="text-muted-foreground">{t("backups.unknownRef")}</span>
                  )}
                </TableCell>
                <TableCell>
                  <Ident value={policy.spec.targetRef} />
                </TableCell>
              </TableRow>
            );
          })}
        </DataTable>
      )}
    </Section>
  );
}

function PolicyOutcome({ policy }: { policy: BackupPolicy }) {
  const { locale } = useI18n();
  const copy = backupMessages[locale];
  const outcomes = policy.status.conditions.filter((row) => row.type === "BackupSucceeded" || row.status !== "True");
  if (!outcomes.length) return <Dash />;
  return (
    <div className="flex flex-col gap-2">
      {outcomes.map((row) => (
        <div key={row.type} className="flex flex-col items-start gap-1 text-xs">
          {row.status === "True" ? <span>{copy.lastSuccess}</span> : (
            <>
              <span className="font-medium text-warning">
                {row.type === "ScheduledBackup" ? copy.scheduleIssue : row.type === "RecoveryEvidence" ? copy.evidence : row.type}
              </span>
              <Code>{row.reason}</Code>
              {row.message ? <UntrustedText text={row.message} source="condition" /> : null}
            </>
          )}
          <Time value={row.lastTransitionTime} mode="relative" />
        </div>
      ))}
    </div>
  );
}

function BackupPhase({ backup }: { backup: Backup }) {
  const phase = backup.status.phase;
  if (phase === "Running") return <ToneBadge tone="progress">{phase}</ToneBadge>;
  if (phase === "Verified" && !isCurrentlyVerified(backup)) return <ToneBadge tone="warn">{phase}</ToneBadge>;
  return <PhaseBadge phase={phase} />;
}

function VerificationTime({ backup, detail = false }: { backup: Backup; detail?: boolean }) {
  const { t, locale } = useI18n();
  const copy = backupMessages[locale];
  const { phase, verifiedAt } = backup.status;
  const time = verifiedAt && Number.isFinite(Date.parse(verifiedAt))
    ? <Time value={verifiedAt} mode={detail ? "both" : "relative"} /> : undefined;
  if (isCurrentlyVerified(backup)) return time ?? <span>{t("app.notObserved")}</span>;
  if (phase === "Failed" || phase === "Running") return <Dash />;
  return (
    <span className="flex flex-col items-start gap-1 text-xs">
      <span className="text-warning">
        {phase === "VerifyFailed" ? copy.failedVerification : phase === "Succeeded" ? t("backups.notVerifiedYet") : copy.pendingVerification}
      </span>
      {time ? <span>{copy.earlier} {time}</span> : null}
    </span>
  );
}

interface BackupsTableProps {
  backups: readonly Backup[];
  policies: readonly BackupPolicy[];
  complete: boolean;
}

function BackupsTable({ backups, policies, complete }: BackupsTableProps) {
  const { t, formatNumber, locale } = useI18n();
  const copy = backupMessages[locale];
  const [onlyFailures, setOnlyFailures] = useState(false);
  const [limit, setLimit] = useState(BACKUP_ROWS);
  const failed = backups.filter(isFailedBackup);
  const filtering = onlyFailures && failed.length > 0;
  const filtered = filtering ? failed : backups;
  const rows = filtered.slice(0, limit);
  return (
    <Section icon={HardDrive} title={t("backups.backupsTitle")} count={filtered.length} level={3} flush
      aside={failed.length > 0 && failed.length < backups.length ? (
        <Button type="button" size="sm" variant={filtering ? "secondary" : "outline"} aria-pressed={filtering}
          onClick={() => { setOnlyFailures(!filtering); setLimit(BACKUP_ROWS); }}>
          {copy.failures} ({formatNumber(failed.length)})
        </Button>
      ) : null}
    >
      {rows.length === 0 ? (
        <SectionBody>
          <SectionNote>{t("backups.noBackups")}</SectionNote>
        </SectionBody>
      ) : (
        <>
          <DataTable
            caption={t("backups.backupsCaption")}
            minWidth="min-w-[52rem]"
            columns={[
              { label: t("backups.colName") },
              { label: t("backups.colPhase") },
              { label: t("backups.colPolicy") },
              { label: t("backups.colCompleted") },
              { label: t("backups.colVerified") },
              { label: t("backups.colProblem") },
              { label: t("backups.openBackup"), hidden: true },
            ]}
          >
            {rows.map((backup) => {
              const problem = problemOf(backup.status.conditions);
              const policy = policyName(policies, backup.spec.policyRef);
              return (
                <TableRow key={backup.metadata.uid}>
                  <TableCell className="font-medium">
                    <TextLink to={backupRoute(backup.metadata.uid)}>
                      <UntrustedText text={backup.metadata.name} source="backup" />
                    </TextLink>
                  </TableCell>
                  <TableCell>
                    <BackupPhase backup={backup} />
                  </TableCell>
                  <TableCell>
                    {policy !== undefined ? (
                      <UntrustedText text={policy} source="backup-policy" />
                    ) : (
                      <span className="text-muted-foreground">{t("backups.unknownRef")}</span>
                    )}
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    <Time value={backup.status.phase === "Running" ? undefined : backup.status.completedAt} mode="relative" />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    <VerificationTime backup={backup} />
                  </TableCell>
                  <TableCell className="min-w-48 whitespace-normal">
                    {problem ? <UntrustedText text={problem.message || problem.reason} source="condition" /> : <Dash />}
                  </TableCell>
                  <TableCell className="text-right">
                    <RowLink to={backupRoute(backup.metadata.uid)}>{t("backups.openBackup")}</RowLink>
                  </TableCell>
                </TableRow>
              );
            })}
          </DataTable>
          {filtered.length > rows.length ? (
            <div className="flex justify-center border-t p-3">
              <Button type="button" size="sm" variant="outline" onClick={() => setLimit((n) => n + BACKUP_ROWS)}>
                {copy.showMore} ({formatNumber(rows.length)} / {formatNumber(filtered.length)})
              </Button>
            </div>
          ) : !complete && !filtering ? (
            <SectionNote className="border-t px-5 py-3 text-xs">
              {t("backups.moreBackups", { shown: formatNumber(rows.length) })}
            </SectionNote>
          ) : null}
        </>
      )}
    </Section>
  );
}

// ---------------------------------------------------------------------------
// Destinations

function DestinationBadge({ destination, now }: { destination: BackupDestinationSummary; now: number }) {
  const { t } = useI18n();
  const state = destinationState(destination, now);
  return state === "verified" ? (
    <ToneBadge tone="ok">{t("backups.stateVerified")}</ToneBadge>
  ) : state === "stale" ? (
    <ToneBadge tone="warn">{t("backups.stateStale")}</ToneBadge>
  ) : (
    <ToneBadge tone="bad">{t("backups.stateUnverified")}</ToneBadge>
  );
}

function DestinationsSection({ data, reload }: { data: BackupsData; reload: () => void }) {
  const { t, locale } = useI18n();
  const copy = backupMessages[locale];
  const destinations = data.destinations.items;
  const now = Date.now();
  const needsCheck = destinations.some((d) => destinationState(d, now) !== "verified");
  return (
    <>
      <Section
        icon={ShieldCheck}
        title={t("backups.destinationsTitle")}
        aside={<PolicyPlan destinations={destinations} />}
        description={t("backups.destinationsHint")}
        count={destinations.length}
        flush
      >
        {destinations.length === 0 ? (
          <SectionBody>
            <SectionNote>{data.destinations.complete ? t("backups.noDestinations") : copy.partial}</SectionNote>
          </SectionBody>
        ) : (
          <DataTable
            caption={t("backups.destinationsCaption")}
            minWidth="min-w-[48rem]"
            columns={[
              { label: t("backups.colName") },
              { label: t("backups.colBucket") },
              { label: t("backups.colState") },
              { label: t("backups.colChecked") },
              { label: t("backups.colUsedBy") },
            ]}
          >
            {destinations.map((destination) => {
              const use = destinationUse(destination, data.policies.items);
              const state = destinationState(destination, now);
              return (
                <TableRow key={destination.uid}>
                  <TableCell className="font-medium">
                    <UntrustedText text={destination.name} source="destination" />
                  </TableCell>
                  <TableCell>
                    <Code>
                      <UntrustedText text={`${destination.bucket}${destination.prefix ? `/${destination.prefix}` : ""}`} source="destination" />
                    </Code>
                  </TableCell>
                  <TableCell className="max-w-80 whitespace-normal">
                    <DestinationBadge destination={destination} now={now} />
                    <div className="mt-2 flex flex-wrap gap-2">
                      <CheckDestination destination={destination} reload={reload} />
                      <DestinationPlan destination={destination} />
                    </div>
                    {state !== "verified" ? (
                      <details className="mt-1">
                        <summary className="cursor-pointer text-xs">{copy.inspectDestination}</summary>
                        <Command className="mt-2">{backupCli.destinationVerify(destination.uid)}</Command>
                      </details>
                    ) : null}
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {!destination.checkedAt ? t("backups.neverChecked") : state === "unverified"
                      ? copy.invalidCheck : <Time value={destination.checkedAt} mode="both" />}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {use.policies.length + use.checkpoints.length === 0 ? (
                      <span className="text-muted-foreground">{data.policies.complete ? t("backups.unused") : t("app.notObserved")}</span>
                    ) : (
                      <span className="flex flex-col gap-0.5">
                        {use.policies.map((p) => (
                          <span key={`p${p.metadata.uid}`}>
                            {t("backups.usedPolicy", { name: p.metadata.name })}
                          </span>
                        ))}
                        {use.checkpoints.map((p) => (
                          <span key={`c${p.metadata.uid}`}>
                            {t("backups.usedCheckpoint", { name: p.metadata.name })}
                          </span>
                        ))}
                      </span>
                    )}
                  </TableCell>
                </TableRow>
              );
            })}
          </DataTable>
        )}
      </Section>
      {needsCheck ? <SectionNote>{t("backups.nextVerifyDestination")}</SectionNote> : null}
      {destinations.length > 0 ? <SectionNote className="text-xs">{t("backups.staleNote", { days: STALE_DAYS })}</SectionNote> : null}
    </>
  );
}

// ---------------------------------------------------------------------------
// One backup (?backup=<id>)

function BackupDetail({ backup, data }: { backup: Backup; data: BackupsData }) {
  const { access } = useAppContext();
  const { t, locale } = useI18n();
  const copy = backupMessages[locale];
  const scope = backupScope(backup, data.policies.items);
  const policy = policyName(data.policies.items, backup.spec.policyRef);
  const running = backup.status.phase === "Running";
  return (
    <>
      <Section
        icon={HardDrive}
        title={<UntrustedText text={t("backups.detailTitle", { name: backup.metadata.name })} source="backup" />}
        aside={
          <>
            <BackupPhase backup={backup} />
            <TextLink to={{ name: "backups" }} className="text-sm">
              {t("backups.detailClose")}
            </TextLink>
          </>
        }
      >
        <Facts
          items={[
            [t("backups.factScope"), scope ? t(scope === "cp" ? "backups.scopeCp" : "backups.scopeApp") : t("app.notObserved")],
            [
              t("backups.factPolicy"),
              policy !== undefined ? <UntrustedText text={policy} source="backup-policy" /> : <Ident value={backup.spec.policyRef} />,
            ],
            [t("backups.factTarget"), <Ident value={backup.spec.targetRef} />],
            [t("backups.factCreated"), <Time value={backup.metadata.createdAt} mode="both" />],
            [t("backups.colCompleted"), <Time value={running ? undefined : backup.status.completedAt} mode="both" />],
            [t("backups.colVerified"), <VerificationTime backup={backup} detail />],
            [t("backups.factDigest"), <Ident value={backup.status.artifactDigest} className="max-w-[40ch]" />],
          ]}
        />
        {running ? <PartialNote>{copy.incomplete}</PartialNote> : null}
        {backupScope(backup, data.policies.items) === "cp" ? <VerifyBackup backup={backup} /> : null}
        {canVerify(backup) && !recoveryInProgress(access) ? (
          !isCurrentlyVerified(backup) ? (
            <NextStep command={backupCli.verify(backup.metadata.uid)} example={verifyExample(backup)}>
              {t("backups.nextVerifyBackup")}
            </NextStep>
          ) : null
        ) : (
          <NextStep command={backupCli.show(backup.metadata.uid)}>{copy.inspect}</NextStep>
        )}
      </Section>
      <ConditionsSection
        conditions={backup.status.conditions}
        title={t("backups.conditionsTitle")}
        none={t("backups.conditionsNone")}
      />
    </>
  );
}

function verifyExample(backup: Backup) {
  return { file: "verify.json", body: JSON.stringify({ baseGeneration: backup.metadata.generation }) };
}

// ---------------------------------------------------------------------------
// Restore: guidance and commands only

interface RestoreSectionProps {
  data: BackupsData;
  selected: string | undefined;
  chosen: Backup | undefined;
}

function RestoreSection({ data, selected, chosen }: RestoreSectionProps) {
  const { t, locale } = useI18n();
  const copy = backupMessages[locale];
  const source = chosen && restoreSource(data, chosen.metadata.uid);
  const scope = chosen && backupScope(chosen, data.policies.items);
  const app = chosen && scope === "app" && canVerify(chosen) ? chosen : undefined;
  return (
    <Section icon={RotateCcw} title={t("backups.restoreTitle")} description={t("backups.restoreHint")}>
      <SectionNote>{t("backups.restoreWhy")}</SectionNote>
      <h3 className="text-sm font-semibold">{t("backups.restoreCpTitle")}</h3>
      {selected && !source ? (
        <SectionNote className="text-warning">
          {!chosen ? copy.unavailable : !scope ? copy.unknown
            : t(scope === "app" ? "backups.restoreCpNotSourceApp" : "backups.restoreCpNotSourceUnverified")}
        </SectionNote>
      ) : null}
      <NextSteps label={t("backups.restoreCpTitle")}>
        <NextStep command={restoreCli.restore(source?.status.artifactDigest, true)}>{t("backups.restoreCpDrill")}</NextStep>
        <NextStep command={restoreCli.restore(source?.status.artifactDigest, false)}>{t("backups.restoreCpRestore")}</NextStep>
        <NextStep command={restoreCli.checkpointSet()}>{t("backups.restoreCpCheckpoint")}</NextStep>
        <NextStep command={restoreCli.checkpointVerify()}>{t("backups.restoreCpCheckpointVerify")}</NextStep>
        <NextStep command={restoreCli.trust()}>{t("backups.restoreCpTrust")}</NextStep>
        <NextStep command={restoreCli.status()}>{t("backups.restoreCpStatus")}</NextStep>
        <NextStep command={restoreCli.unlock()}>{t("backups.restoreCpUnlock")}</NextStep>
      </NextSteps>
      <SectionNote className="text-xs">{t("backups.restoreCpDigestHint")}</SectionNote>
      <h3 className="text-sm font-semibold">{t("backups.restoreAppTitle")}</h3>
      <SectionNote>{t("backups.restoreAppBody")}</SectionNote>
      {app && isCurrentlyVerified(app) ? (
        <NextStep command={backupCli.verify(app.metadata.uid)} example={verifyExample(app)}>
          {t("backups.restoreAppVerify")}
        </NextStep>
      ) : null}
    </Section>
  );
}
