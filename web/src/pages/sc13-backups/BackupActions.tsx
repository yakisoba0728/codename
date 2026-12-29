import { Archive, CalendarPlus, DatabaseBackup, Pencil, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { validId } from "@/api/changes";
import type { Backup, BackupDestinationSummary, BackupPolicy } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { SelectField, TextField } from "@/components/ActionFields";
import { CredentialFields } from "@/components/CredentialFields";
import { IdField, NameField, PlanDialog } from "@/components/PlanDialog";
import { VerificationAction } from "@/components/VerificationAction";
import { useI18n } from "@/i18n/I18nProvider";
import { validDestination } from "@/lib/destination";
import { canVerify, destinationState, policyScope, recoveryInProgress } from "./backups";

type Destination = BackupDestinationSummary;

function OwnerCredential({ owner }: { owner?: string }) {
  const { orgs } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [selected, setSelected] = useState(owner ?? (orgs.length === 1 ? orgs[0]?.metadata.uid : "") ?? "");
  const label = ko ? "백업 인증 정보" : "Backup credential";
  if (!owner && !orgs.length) return <IdField label={ko ? "백업 시크릿 버전 ID" : "Backup secret version ID"} name="credential" />;
  return (
    <>
      {!owner ? (
        <SelectField name="organization" label={ko ? "설치 소유 조직" : "Installation owner"} value={selected} required
          onChange={(e) => setSelected(e.target.value)}>
          <option value="">{ko ? "소유 조직 선택" : "Select owner"}</option>
          {orgs.map((org) => <option key={org.metadata.uid} value={org.metadata.uid}>{org.metadata.name}</option>)}
        </SelectField>
      ) : null}
      {selected ? <CredentialFields key={selected} orgId={selected}
        fields={[{ label, name: "credential", purpose: "backup" }]} /> : null}
    </>
  );
}

export function DestinationPlan({ destination }: { destination?: Destination }) {
  const { access } = useAppContext();
  const ko = useI18n().locale === "ko";
  if (recoveryInProgress(access) || (destination && (!destination.generation || destination.generation < 1 || !validId(destination.uid)))) return null;
  return (
    <PlanDialog primary={!destination} icon={destination ? Pencil : Archive} sensitive
      target={destination ? destination.uid + ":" + destination.generation : "new"}
      title={destination ? (ko ? "백업 위치 편집" : "Edit destination") : (ko ? "백업 위치 추가" : "Add destination")}
      description={ko ? "설치 소유 조직의 S3 호환 저장소를 지정합니다. 주소와 인증 정보는 매번 지정하며 적용 후 읽기·쓰기 권한을 확인합니다." :
        "Use S3-compatible storage for the installation owner. Supply the endpoint and credential on each edit. Check read and write access after applying."}
      validate={(input) => {
        if (!validDestination(input.raw("endpoint"))) return ko ? "저장소의 HTTPS 주소를 확인합니다." : "Check the HTTPS storage endpoint.";
        const prefix = input.get("prefix");
        if (prefix && prefix.split("/").some((part) => !/^[A-Za-z0-9_-]+$/.test(part))) {
          return ko ? "경로는 영문·숫자·밑줄·하이픈을 사용하고 /로 구분합니다." : "Use path segments of letters, digits, underscores and hyphens separated by /.";
        }
        return undefined;
      }}
      create={(client, input, options) => client.post("/api/v1/backup-destinations/plan", {
        body: {
          baseGeneration: destination?.generation ?? 0, name: destination?.name ?? input.get("name"),
          endpoint: input.get("endpoint"), bucket: input.get("bucket"), prefix: input.get("prefix") || undefined,
          credentialRef: input.get("credential"),
        }, ...options,
      })}>
      <NameField defaultValue={destination?.name} readOnly={Boolean(destination)} placeholder="daily-archive" />
      <TextField label={ko ? "S3 주소" : "S3 endpoint"} type="url" name="endpoint" maxLength={2048}
        required placeholder="https://s3.example.org" data-private />
      <TextField label={ko ? "버킷" : "Bucket"} name="bucket" defaultValue={destination?.bucket} required minLength={3}
        maxLength={63} pattern="[a-z0-9][a-z0-9\\-]{1,61}[a-z0-9]" />
      <TextField label={ko ? "경로 접두사 (선택)" : "Prefix (optional)"} name="prefix" defaultValue={destination?.prefix}
        maxLength={128} placeholder="production/cp" />
      <OwnerCredential owner={destination?.organizationRef} />
    </PlanDialog>
  );
}

export function CheckDestination({ destination, reload }: { destination: Destination; reload: () => void }) {
  const { access } = useAppContext();
  const ko = useI18n().locale === "ko";
  if (recoveryInProgress(access) || !validId(destination.uid)) return null;
  return (
    <VerificationAction target={destination.uid + ":" + destination.generation} requiredCondition="StorageAccess"
      label={ko ? "읽기·쓰기 검증" : "Check read and write access"}
      check={(client, signal) => client.post("/api/v1/backup-destinations/{targetId}/verify", {
        path: { targetId: destination.uid }, body: {}, signal,
      })} onVerified={reload} />
  );
}

function PolicyFields({ destinations, policy }: { destinations: readonly Destination[]; policy?: BackupPolicy }) {
  const ko = useI18n().locale === "ko";
  const { access } = useAppContext();
  const [ref, setRef] = useState(policy?.spec.destinationRef ?? "");
  const selected = destinations.find((d) => d.uid === ref);
  const installation = policy?.spec.targetRef ?? selected?.installationRef;
  return (
    <>
      <NameField defaultValue={policy?.metadata.name} readOnly={Boolean(policy)} placeholder="daily-cp" />
      <SelectField name="destination" label={ko ? "백업 위치" : "Destination"} value={selected?.uid ?? ""} required
        onChange={(e) => setRef(e.target.value)}
        hint={access.isolationProfile === "standard" ? (ko ? "표준 설치에서는 복구 체크포인트 설정과 최신 저장소 검증이 필요합니다." :
          "Standard installations require recovery checkpoint configuration and a current storage check.") : undefined}>
        <option value="">{ko ? "백업 위치 선택" : "Select destination"}</option>
        {destinations.map((item) => (
          <option key={item.uid} value={item.uid}>
            {item.name} · {item.bucket} {destinationState(item, Date.now()) === "verified" ? "✓" : (ko ? "· 검증 필요" : "· Check access")}
          </option>
        ))}
      </SelectField>
      {selected ? <IdField key={selected.uid} name="installation" label={ko ? "백업 대상 설치 ID" : "Target installation ID"}
        defaultValue={installation} readOnly={Boolean(installation)} /> : null}
      <TextField name="retention" type="number" label={ko ? "보관 일수" : "Retention in days"} min={1} max={365}
        required defaultValue={policy?.spec.retentionDays ?? 7} />
    </>
  );
}

export function PolicyPlan({ destinations, policy }: { destinations: readonly Destination[]; policy?: BackupPolicy }) {
  const { access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const choices = destinations.filter((d) => validId(d.uid) && (!d.installationRef || validId(d.installationRef)) &&
    (!policy || !d.installationRef || d.installationRef === policy.spec.targetRef));
  if (!choices.length || recoveryInProgress(access) || (policy && (policyScope(policy) !== "cp" ||
    policy.spec.recoveryCheckpoint || !validId(policy.spec.targetRef) || !policy.metadata.generation))) return null;
  return (
    <PlanDialog title={policy ? (ko ? "정책 편집" : "Edit policy") : (ko ? "일일 백업 정책 추가" : "Add daily policy")}
      icon={policy ? Pencil : CalendarPlus} target={policy ? policy.metadata.uid + ":" + policy.metadata.generation : "daily"}
      description={ko ? "컨트롤 플레인만 매일 백업합니다. 앱 데이터는 각 노드에서 별도로 관리합니다." :
        "Schedule a daily control plane backup. Manage application data separately on its node."}
      create={(client, input, options) => client.post("/api/v1/backup-policies/plan", {
        body: {
          name: policy?.metadata.name ?? input.get("name"), baseGeneration: policy?.metadata.generation ?? 0,
          spec: {
            targetRef: policy?.spec.targetRef ?? choices.find((d) => d.uid === input.get("destination"))?.installationRef ?? input.get("installation"),
            schedule: "daily", destinationRef: input.get("destination"), retentionDays: input.number("retention"),
          },
        }, ...options,
      })}>
      <PolicyFields destinations={choices} policy={policy} />
    </PlanDialog>
  );
}

export function RunBackup({ policy }: { policy: BackupPolicy }) {
  const { access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const { uid, generation, name } = policy.metadata;
  if (recoveryInProgress(access) || policyScope(policy) !== "cp" || !validId(uid) || generation < 1) return null;
  return (
    <PlanDialog title={ko ? "지금 백업" : "Back up now"} icon={DatabaseBackup} target={uid + ":" + generation}
      description={ko ? name + " 정책으로 컨트롤 플레인을 한 번 백업합니다. 일일 일정은 유지됩니다." :
        "Run one control plane backup with " + name + ". The daily schedule stays in place."}
      create={(client, _, options) => client.post("/api/v1/backups/plan", {
        body: { policyRef: uid, baseGeneration: generation }, ...options,
      })} />
  );
}

export function VerifyBackup({ backup }: { backup: Backup }) {
  const { access } = useAppContext();
  const ko = useI18n().locale === "ko";
  const { uid, generation, name } = backup.metadata;
  if (!canVerify(backup) || recoveryInProgress(access)) return null;
  return (
    <PlanDialog title={ko ? "백업 파일 검증" : "Verify archive"} icon={ShieldCheck} target={uid + ":" + generation}
      description={<>{name} · {backup.status.artifactDigest}</>}
      create={(client, _, options) => client.post("/api/v1/backups/{backupId}/verify/plan", {
        path: { backupId: uid }, body: { baseGeneration: generation }, ...options,
      })} />
  );
}
