// SC-13 backups and restore (docs/design/05-ux.md §9, §5.5). Read-only: the
// control-plane (CP) and app data backups are shown apart, with their policies,
// destinations and last verification. A restore goes to a new location and
// needs local re-trust on the install host, so it is guidance and commands,
// never a button.
import { ArchiveRestore, Database, DatabaseBackup, HardDrive, ListChecks, RotateCcw, Server, ShieldCheck } from "lucide-react";
import { useAppContext } from "@/app/AppContext";
import type { PageProps } from "@/app/page";
import { AsyncContent } from "@/components/AsyncContent";
import { ConditionsSection } from "@/components/ConditionsTable";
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
import { RowLink, TextLink } from "@/components/TextLink";
import { Time } from "@/components/Time";
import { UntrustedText } from "@/components/UntrustedText";
import { Code, Dash } from "@/components/Values";
import { TableCell, TableRow } from "@/components/ui/table";
import { useApi } from "@/hooks/useApi";
import { useI18n } from "@/i18n/I18nProvider";
import {
  backupFromQuery,
  backupsOfScope,
  destinationName,
  destinationState,
  destinationUse,
  isFailedBackup,
  lastCompleted,
  lastVerified,
  loadBackups,
  policiesOfScope,
  policyName,
  problemOf,
  restoreSource,
  STALE_DAYS,
  type BackupsData,
  type Scope,
} from "./backups";
import type { Backup, BackupDestinationSummary, BackupPolicy } from "@/api/types";
import { backupCli, restoreCli } from "@/lib/cli";

/** How many backups of one group the table lists; the rest is in the CLI. */
const BACKUP_ROWS = 20;

const backupRoute = (uid: string) => ({ name: "backups", query: { backup: uid } }) as const;

export function BackupsPage({ query }: PageProps<"backups">) {
  const { client } = useAppContext();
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
        actions={<RefreshButton onClick={data.reload} />}
      />
      <AsyncContent
        state={data}
        isEmpty={(d) => d.policies.items.length === 0 && d.backups.items.length === 0 && d.destinations.items.length === 0}
        empty={
          <EmptyState icon={DatabaseBackup} command={backupCli.destinationList()}>
            {t("backups.emptyAll")}
          </EmptyState>
        }
      >
        {(d) => (
          <>
            {d.policies.complete && d.backups.complete && d.destinations.complete ? null : (
              <PartialNote>
                {t("app.partialCount", {
                  count: formatNumber(d.policies.items.length + d.backups.items.length + d.destinations.items.length),
                })}
              </PartialNote>
            )}
            {selected ? <BackupDetail id={selected} data={d} /> : null}
            <ScopeSection scope="cp" data={d} />
            <ScopeSection scope="app" data={d} />
            <DestinationsSection data={d} />
            <RestoreSection data={d} selected={selected} />
          </>
        )}
      </AsyncContent>
    </>
  );
}

// ---------------------------------------------------------------------------
// CP and app data: last verification, policies and backups of one group

function ScopeSection({ scope, data }: { scope: Scope; data: BackupsData }) {
  const { t, formatNumber } = useI18n();
  const policies = policiesOfScope(data.policies.items, scope);
  const backups = backupsOfScope(data.backups.items, data.policies.items, scope);
  const verified = lastVerified(backups);
  const completed = lastCompleted(backups);
  const failed = backups.filter(isFailedBackup);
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
        <ToneBadge tone={verified ? "ok" : "warn"}>
          {t(verified ? "backups.scopeVerified" : "backups.scopeUnverified")}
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
              <span className="text-warning">{t("backups.noneVerified")}</span>
            ),
          ],
          [
            t("backups.lastCompleted"),
            completed ? <Time value={completed.status.completedAt} mode="both" /> : <span className="text-muted-foreground">{t("backups.noneCompleted")}</span>,
          ],
          [t("backups.policyCount"), <span className="tabular-nums">{formatNumber(policies.length)}</span>],
          ...(scope === "cp"
            ? ([
                [
                  t("backups.checkpoint"),
                  checkpointIds.length === 0 ? (
                    <span className="text-warning">—</span>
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
      {scope === "cp" && checkpointIds.length === 0 ? <SectionNote className="text-warning">{t("backups.checkpointNone")}</SectionNote> : null}
      <PoliciesTable policies={policies} destinations={data.destinations.items} />
      <BackupsTable backups={backups} policies={data.policies.items} />
      {failed.length > 0 ? (
        <NextStep command={backupCli.show(failed[0]?.metadata.uid)}>{t("backups.nextFailed")}</NextStep>
      ) : null}
    </Section>
  );
}

function PoliciesTable({ policies, destinations }: { policies: readonly BackupPolicy[]; destinations: readonly BackupDestinationSummary[] }) {
  const { t } = useI18n();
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
                </TableCell>
                <TableCell>
                  <PhaseBadge phase={policy.status.phase} />
                </TableCell>
                <TableCell>
                  <Code>{policy.spec.schedule}</Code>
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

function BackupsTable({ backups, policies }: { backups: readonly Backup[]; policies: readonly BackupPolicy[] }) {
  const { t, formatNumber } = useI18n();
  const rows = backups.slice(0, BACKUP_ROWS);
  return (
    <Section icon={HardDrive} title={t("backups.backupsTitle")} count={backups.length} level={3} flush>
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
                    <PhaseBadge phase={backup.status.phase} />
                  </TableCell>
                  <TableCell>
                    {policy !== undefined ? (
                      <UntrustedText text={policy} source="backup-policy" />
                    ) : (
                      <span className="text-muted-foreground">{t("backups.unknownRef")}</span>
                    )}
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    <Time value={backup.status.completedAt} mode="relative" />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {backup.status.verifiedAt ? <Time value={backup.status.verifiedAt} mode="relative" /> : t("backups.notVerifiedYet")}
                  </TableCell>
                  <TableCell className="min-w-48 whitespace-normal">
                    {problem?.message ? <UntrustedText text={problem.message} source="condition" /> : <Dash />}
                  </TableCell>
                  <TableCell className="text-right">
                    <RowLink to={backupRoute(backup.metadata.uid)}>{t("backups.openBackup")}</RowLink>
                  </TableCell>
                </TableRow>
              );
            })}
          </DataTable>
          {backups.length > rows.length ? (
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

function DestinationsSection({ data }: { data: BackupsData }) {
  const { t } = useI18n();
  const destinations = data.destinations.items;
  const now = Date.now();
  const needsCheck = destinations.filter((d) => destinationState(d, now) !== "verified");
  return (
    <>
      <Section
        icon={ShieldCheck}
        title={t("backups.destinationsTitle")}
        description={t("backups.destinationsHint")}
        count={destinations.length}
        flush
      >
        {destinations.length === 0 ? (
          <SectionBody>
            <SectionNote>{t("backups.noDestinations")}</SectionNote>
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
                  <TableCell>
                    <DestinationBadge destination={destination} now={now} />
                  </TableCell>
                  <TableCell className="text-muted-foreground">
                    {destination.checkedAt ? <Time value={destination.checkedAt} mode="both" /> : t("backups.neverChecked")}
                  </TableCell>
                  <TableCell className="whitespace-normal">
                    {use.policies.length + use.checkpoints.length === 0 ? (
                      <span className="text-muted-foreground">{t("backups.unused")}</span>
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
      {needsCheck.length > 0 ? (
        <NextStep command={backupCli.destinationVerify(needsCheck[0]?.uid)}>{t("backups.nextVerifyDestination")}</NextStep>
      ) : null}
      {destinations.length > 0 ? <SectionNote className="text-xs">{t("backups.staleNote", { days: STALE_DAYS })}</SectionNote> : null}
    </>
  );
}

// ---------------------------------------------------------------------------
// One backup (?backup=<id>)

function BackupDetail({ id, data }: { id: string; data: BackupsData }) {
  const { client } = useAppContext();
  const { t } = useI18n();
  const state = useApi((signal) => client.get("/api/v1/backups/{backupId}", { path: { backupId: id }, signal }), [client, id]);
  return (
    <AsyncContent state={state}>
      {(backup) => {
        const scope: Scope = backupsOfScope([backup], data.policies.items, "cp").length > 0 ? "cp" : "app";
        const policy = policyName(data.policies.items, backup.spec.policyRef);
        return (
          <>
            <Section
              icon={HardDrive}
              title={<UntrustedText text={t("backups.detailTitle", { name: backup.metadata.name })} source="backup" />}
              aside={
                <>
                  <PhaseBadge phase={backup.status.phase} />
                  <TextLink to={{ name: "backups" }} className="text-sm">
                    {t("backups.detailClose")}
                  </TextLink>
                </>
              }
            >
              <Facts
                items={[
                  [t("backups.factScope"), t(scope === "cp" ? "backups.scopeCp" : "backups.scopeApp")],
                  [
                    t("backups.factPolicy"),
                    policy !== undefined ? <UntrustedText text={policy} source="backup-policy" /> : <Ident value={backup.spec.policyRef} />,
                  ],
                  [t("backups.factTarget"), <Ident value={backup.spec.targetRef} />],
                  [t("backups.factCreated"), <Time value={backup.metadata.createdAt} mode="both" />],
                  [t("backups.colCompleted"), <Time value={backup.status.completedAt} mode="both" />],
                  [t("backups.colVerified"), backup.status.verifiedAt ? <Time value={backup.status.verifiedAt} mode="both" /> : <span className="text-muted-foreground">{t("backups.notVerifiedYet")}</span>],
                  [t("backups.factDigest"), <Ident value={backup.status.artifactDigest} className="max-w-[40ch]" />],
                ]}
              />
              {backup.status.phase === "Succeeded" || backup.status.phase === "VerifyFailed" ? (
                <NextStep command={backupCli.verify(backup.metadata.uid)}>{t("backups.nextVerifyBackup")}</NextStep>
              ) : null}
            </Section>
            <ConditionsSection
              conditions={backup.status.conditions}
              title={t("backups.conditionsTitle")}
              none={t("backups.conditionsNone")}
            />
          </>
        );
      }}
    </AsyncContent>
  );
}

// ---------------------------------------------------------------------------
// Restore: guidance and commands only

function RestoreSection({ data, selected }: { data: BackupsData; selected: string | undefined }) {
  const { t } = useI18n();
  const source = restoreSource(data, selected);
  const chosen = selected ? data.backups.items.find((b) => b.metadata.uid === selected) : undefined;
  const chosenIsApp = chosen !== undefined && backupsOfScope([chosen], data.policies.items, "app").length > 0;
  return (
    <Section icon={RotateCcw} title={t("backups.restoreTitle")} description={t("backups.restoreHint")}>
      <SectionNote>{t("backups.restoreWhy")}</SectionNote>
      <h3 className="text-sm font-semibold">{t("backups.restoreCpTitle")}</h3>
      {selected && !source ? (
        <SectionNote className="text-warning">{t(chosenIsApp ? "backups.restoreCpNotSourceApp" : "backups.restoreCpNotSourceUnverified")}</SectionNote>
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
      <NextStep command={backupCli.verify(chosenIsApp ? selected : undefined)}>{t("backups.restoreAppVerify")}</NextStep>
    </Section>
  );
}
