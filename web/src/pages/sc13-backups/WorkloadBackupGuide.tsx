import { useId, useState } from "react";
import { ChevronDown, ChevronUp, HardDrive } from "lucide-react";
import { validId, writesLocked } from "@/api/changes";
import type { Application } from "@/api/types";
import { useAppContext } from "@/app/AppContext";
import { CheckField, SelectField, TextField } from "@/components/ActionFields";
import { Ident } from "@/components/Ident";
import { ApplicationFields, ResourceField } from "@/components/ResourceFields";
import { Button } from "@/components/ui/button";
import { useI18n } from "@/i18n/I18nProvider";
import type { Claim } from "../sc02-projects/dataService";
import { recoveryInProgress } from "./backups";
import { sourceForClaim, validJobName, validUTC, writerClaims, type JobSettings, type NodeKind } from "./nodeBackups";
import { NodeInstructions, type NodeStep } from "./NodeInstructions";

export function WorkloadBackupGuide() {
  const { currentOrg, access, session } = useAppContext();
  const ko = useI18n().locale === "ko";
  const [open, setOpen] = useState(false);
  const id = useId();
  if (currentOrg?.status?.membershipRole === "member" || currentOrg?.status?.readProjectRef) return null;
  const orgId = currentOrg?.metadata.uid;
  const locked = writesLocked(access) || recoveryInProgress(access);
  const title = ko ? "노드에서 앱 데이터 백업" : "Back up app data on the node";
  return (
    <aside aria-label={title} className="grid min-w-0 gap-3 rounded-xl border bg-card p-4 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 basis-72 items-start gap-3">
          <HardDrive className="mt-0.5 size-5 shrink-0 text-muted-foreground" aria-hidden />
          <div className="space-y-1">
            <strong className="font-semibold">{title}</strong>
            <p className="text-muted-foreground">{ko
              ? "컨트롤 플레인 정책은 앱의 PostgreSQL과 볼륨을 백업하지 않습니다. 노드 소유자가 직접 예약하고 결과도 해당 노드에서 확인합니다."
              : "Control plane policies do not cover app databases or volumes. The node owner schedules these backups and checks results on the host."}</p>
          </div>
        </div>
        {locked ? <span role="status">{ko ? "쓰기 잠금 해제 후 이용하세요." : "Available after the write lock is lifted."}</span> : (
          <Button type="button" variant="outline" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
            {ko ? "노드 명령 안내" : "Node commands"}{open ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}
          </Button>
        )}
      </div>
      <div hidden={!open || locked} id={id}>
        {open && !locked ? <GuideSettings key={`${session.subjectRef}/${orgId}`} orgId={orgId} /> : null}
      </div>
    </aside>
  );
}

function GuideSettings({ orgId }: { orgId: string | undefined }) {
  const ko = useI18n().locale === "ko";
  const [kind, setKind] = useState<NodeKind>("postgresql");
  const [step, setStep] = useState<NodeStep>("schedule");
  const [name, setName] = useState("daily");
  const [at, setAt] = useState("02:30");
  const [remote, setRemote] = useState(false);
  const [lookup, setLookup] = useState(false);
  const settings = { kind, name, at: step === "schedule" ? at : "00:00", remote };
  const choose = validId(orgId) && step !== "run";
  return (
    <div className="grid min-w-0 gap-4 border-t pt-4">
      <p>{ko
        ? "이 화면은 복사할 명령만 만듭니다. 등록·실행은 노드에서 하세요. 비밀번호나 복구 키를 여기에 입력하지 마세요."
        : "This guide only prepares commands to copy. Register and run jobs on the node. Keep passwords and recovery keys out of this page."}</p>
      <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-5">
        <SelectField name="nodeStep" label={ko ? "작업" : "Task"} value={step}
          onChange={(e) => setStep(e.target.value as NodeStep)}>
          <option value="schedule">{ko ? "일일 예약" : "Daily schedule"}</option>
          <option value="run">{ko ? "상태와 재시도" : "Status and retry"}</option>
          <option value="restore">{ko ? "새 대상에 복원" : "Restore to a new target"}</option>
        </SelectField>
        {step !== "run" ? <>
          <SelectField name="nodeKind" label={ko ? "원본" : "Source"} value={kind}
            onChange={(e) => setKind(e.target.value as NodeKind)}>
            <option value="postgresql">PostgreSQL</option>
            <option value="volume">{ko ? "일반 파일 볼륨" : "File volume"}</option>
          </SelectField>
          <SelectField name="nodeStorage" label={ko ? "보관 위치" : "Storage"} value={remote ? "s3" : "local"}
            onChange={(e) => setRemote(e.target.value === "s3")}>
            <option value="local">{ko ? "노드 전용" : "Node only"}</option>
            <option value="s3">{ko ? "노드 및 S3" : "Node and S3"}</option>
          </SelectField>
        </> : null}
        <TextField name="nodeJob" label={ko ? "작업 이름" : "Job name"} value={name} maxLength={32} required
          aria-invalid={!validJobName(name)} onChange={(e) => setName(e.target.value)}
          hint={step === "schedule"
            ? ko ? "새 이름을 지정하세요. 영문 소문자로 시작, 소문자·숫자·하이픈 1~32자" : "Use a new name. Start with a lowercase letter. Use 1–32 lowercase letters, digits or hyphens."
            : ko ? "승인한 작업 이름을 사용하세요." : "Use the approved job name."} />
        {step === "schedule" ? <TextField name="nodeTime" type="time" required label={ko ? "매일 시작 시각 (UTC)" : "Daily start (UTC)"}
          value={at} onChange={(e) => setAt(e.target.value)} aria-invalid={!validUTC(at)} /> : null}
      </div>
      {choose ? <CheckField name="nodeLookup" checked={lookup} onChange={(e) => setLookup(e.target.checked)}
        label={ko ? "현재 조직에서 실행 중인 앱과 볼륨 ID 선택" : "Choose writer and volume IDs from this organization"} /> : null}
      {!validJobName(name) || !validUTC(settings.at) ? (
        <p role="alert">{ko ? "작업 이름과 UTC 시각을 확인하세요." : "Check the job name and UTC time."}</p>
      ) : choose && lookup ? (
        <div className="grid min-w-0 gap-3 sm:grid-cols-2">
          <ApplicationFields key={orgId + kind} orgId={orgId} accepts={(app) => writerClaims(app, kind).length > 0}>
            {(app) => <ClaimPicker app={app} orgId={orgId} settings={settings} step={step} />}
          </ApplicationFields>
        </div>
      ) : <NodeInstructions settings={settings} step={step} />}
    </div>
  );
}

function ClaimPicker({ app, orgId, settings, step }: { app: Application; orgId: string; settings: JobSettings; step: NodeStep }) {
  const ko = useI18n().locale === "ko";
  const { project: projectId, environment: environmentId, uid, generation } = app.metadata;
  const { kind } = settings;
  const claims = writerClaims(app, kind);
  if (!validId(projectId) || !validId(environmentId) || app.metadata.org !== orgId || claims.length === 0) return null;
  return (
    <ResourceField<Claim> name="claim" label={ko ? "현재 쓰기 볼륨" : "Current writer volume"}
      scope={`${orgId}/${projectId}/${environmentId}/${uid}/${generation}/${kind}`} initial={claims.length === 1 ? claims[0]?.id : ""}
      load={(client, pageToken, signal) => client.get("/api/v1/organizations/{orgId}/projects/{projectId}/environments/{environmentId}/volume-claims",
        { path: { orgId, projectId, environmentId }, query: { pageSize: 100, pageToken }, signal })}
      accepts={(claim) => !!sourceForClaim(app, claim, kind)}>
      {(claim) => {
        const source = sourceForClaim(app, claim, kind);
        return source ? (
          <div className="col-span-full grid min-w-0 gap-3">
            <p>{ko ? "선언된 서버 " : "Declared server "}<Ident value={claim.spec.serverRef} />
              {ko ? ` · 앱 세대 ${generation} · 노드에서 실제 실행 상태를 다시 확인합니다.`
                : ` · app generation ${generation} · the node rechecks the live writer.`}</p>
            <NodeInstructions settings={settings} step={step} source={source} />
          </div>
        ) : null;
      }}
    </ResourceField>
  );
}
