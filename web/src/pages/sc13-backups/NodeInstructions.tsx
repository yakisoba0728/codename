import { Command } from "@/components/Command";
import { NextStep, NextSteps } from "@/components/NextStep";
import { useI18n } from "@/i18n/I18nProvider";
import { nodeCommands, type JobSettings, type NodeSource } from "./nodeBackups";

export type NodeStep = "schedule" | "run" | "restore";
type Commands = NonNullable<ReturnType<typeof nodeCommands>>;

export function NodeInstructions({ settings, step, source }: { settings: JobSettings; step: NodeStep; source?: NodeSource }) {
  const ko = useI18n().locale === "ko";
  const commands = nodeCommands(settings, source);
  if (!commands) return null;
  return (
    <div className="grid min-w-0 gap-3">
      <p className="text-muted-foreground">{ko
        ? "등록된 Docker 노드에서 codename-node 계정으로 실행합니다. 검증한 Linux 배포본과 같은 버전의 도구를 사용하세요. 설치와 복구 절차는 배포본의 "
        : "Run as codename-node on the enrolled Docker host. Use matching tools from the verified Linux bundle. For setup and recovery see "}
        <code className="break-all">{ko ? "docs/workload-backup-schedule.md" : "docs/en/workload-backup-schedule.md"}</code>{ko ? "를 참고하세요." : "."}
      </p>
      {step !== "run" && !source ? <p>{ko
        ? "ENV_ID, APP_ID, CLAIM_ID에 실행 중인 쓰기 앱의 환경·앱·현재 볼륨 UUID를 지정하세요. 복원 시에는 대상 서버에 있는 쓰기 앱의 ID를 사용합니다."
        : "Set ENV_ID, APP_ID and CLAIM_ID to the live writer’s environment, app and current volume UUIDs. For restore, use the writer on the target host."}</p> : null}
      {step === "schedule" ? <Schedule commands={commands} settings={settings} />
        : step === "run" ? <Retry commands={commands} /> : <Restore commands={commands} settings={settings} />}
    </div>
  );
}

function Schedule({ commands, settings }: { commands: Commands; settings: JobSettings }) {
  const ko = useI18n().locale === "ko";
  return (
    <NextSteps label={ko ? "일일 백업 설정" : "Configure daily backups"}>
      <div className="grid min-w-0 justify-items-start gap-2">
        <Command>codename-agent backup --help</Command>
        {settings.remote ? <Command>codename-server workload-archive --help</Command> : null}
      </div>
      <p>{settings.kind === "postgresql"
        ? ko ? "관리형 PostgreSQL의 postgres DB 하나를 pg_dump로 저장합니다. 다른 DB와 역할, WAL은 포함하지 않습니다."
          : "pg_dump captures the managed PostgreSQL database named postgres. Other databases, roles and WAL are excluded."
        : ko ? "백업 중 쓰기 컨테이너가 일시 정지됩니다. 중단이 가능한 일반 파일에만 사용하세요. 운영 DB 파일에는 사용하지 마세요."
          : "Capture pauses the writer. Use this only for ordinary files that can tolerate a pause. Never use it for live database files."}</p>
      <NextStep command={commands.init}>{ko
        ? "새 작업마다 schedule·store·keys를 별도 0700 디렉터리로 준비합니다. 다른 0700 경로의 새 파일을 RECOVERY_FILE로 지정하고 한 번만 초기화하세요. 복구 키는 오프라인에 보관하고 signing.pub와 recipient도 따로 보존하세요."
        : "Prepare separate 0700 schedule, store and keys directories per job. Set RECOVERY_FILE to a new file in a separate 0700 directory. Initialize once. Move the recovery key offline and preserve signing.pub and recipient separately."}</NextStep>
      {settings.remote ? <NextStep command={commands.inspect}>{ko
        ? "노드 전용 설치에는 전송 도구가 없습니다. /usr/local/bin/codename-server와 별도 0700 디렉터리에 0400 또는 0600 S3 파일을 준비합니다. 아래 검사는 로컬 설정만 확인합니다."
        : "A node-only install needs /usr/local/bin/codename-server for transfers. Prepare a 0400 or 0600 S3 file in a separate 0700 directory. This check inspects only the local configuration."}</NextStep> : null}
      <NextStep command={commands.review}>{ko
        ? "노드·앱·볼륨·실행 세대·리비전과 UTC 시각, 보관 위치를 검토하세요. S3를 쓴다면 버킷과 경로, 조직도 확인합니다."
        : "Check the node, app, volume, live generation, revision, UTC start and storage. For S3, also check the bucket, prefix and organization."}</NextStep>
      <NextStep command={commands.approve}>{ko
        ? "확인한 confirmPlan을 SCHEDULE_PLAN에 지정합니다. 승인하면 서명된 일정을 저장합니다. 타이머는 별도로 등록해야 합니다."
        : "Set SCHEDULE_PLAN to the reviewed confirmPlan. Approval saves the signed schedule. The timer needs separate activation."}</NextStep>
      <NextStep command={commands.enable}>{ko
        ? "시스템 관리자가 배포본의 deploy/systemd에서 서비스와 타이머 템플릿을 설치하고 daemon-reload 후 켭니다. 매 15분과 23:59 UTC에 확인하고 시작 시각 이후 하루 한 번 저장합니다."
        : "Have the administrator install both templates from deploy/systemd, reload systemd and enable the timer. It checks every 15 minutes and at 23:59 UTC. Capture runs once a day at or after the chosen time."}</NextStep>
    </NextSteps>
  );
}

function Retry({ commands }: { commands: Commands }) {
  const ko = useI18n().locale === "ko";
  return (
    <NextSteps label={ko ? "백업 확인과 재시도" : "Check and retry a backup"}>
      <NextStep command={commands.status}>{ko
        ? "lastCapture는 로컬 저장, lastSuccess는 선택한 위치의 최근 성공입니다. S3를 쓰면 원격 재확인까지 끝나야 성공합니다. pendingCount와 reason도 확인하세요."
        : "lastCapture records local capture. lastSuccess records completion at the chosen destination, including remote readback for S3. Check pendingCount and reason too."}</NextStep>
      <NextStep command={commands.timer}>{ko
        ? "타이머가 활성 상태인지 별도로 확인하세요. 중단된 동안 놓친 지난 날짜를 소급해 백업하지 않습니다."
        : "Check timer activation separately. Days missed during downtime are not backfilled."}</NextStep>
      <NextStep command={commands.run}>{ko
        ? "전송 실패 시 연결·파일 권한·여유 공간을 확인한 뒤 다시 실행합니다. 대기 중인 ID를 재사용하며 오늘 백업이 아직 없고 시작 시각이 지났다면 새 백업도 만듭니다."
        : "After a transfer failure, check connectivity, file permissions and space, then retry. This reuses queued IDs and can also capture today’s data if due."}</NextStep>
      <NextStep command={commands.pending}>{ko
        ? "review-required이면 타이머를 멈추고 대기 목록을 보존한 뒤 새 계획을 검토하세요. attention이면 쓰기 컨테이너와 저장된 영수증부터 점검하세요. 불완전한 날짜를 건너뛰기 전에 복구 절차를 따르세요."
        : "For review-required, stop the timer, preserve the queue and review a new plan. For attention, inspect the writer and saved receipts first. Follow the recovery procedure before skipping an incomplete day."}</NextStep>
    </NextSteps>
  );
}

function Restore({ commands, settings }: { commands: Commands; settings: JobSettings }) {
  const ko = useI18n().locale === "ko";
  return (
    <NextSteps label={ko ? "새 대상 복원" : "Restore to a new target"}>
      <NextStep command={commands.status}>{ko
        ? "원본 노드에서 lastSuccess.id를 확인하고 복원할 보관본의 64자리 ID를 ARCHIVE_ID에 지정하세요. 제어면 백업 UUID는 쓸 수 없습니다."
        : "Check lastSuccess.id on the source node. Set ARCHIVE_ID to the 64-character archive ID you want. A control plane backup UUID cannot be used."}</NextStep>
      {settings.remote ? <>
        <NextStep command={commands.verifyRemote}>{ko
          ? "검토한 destinationDigest를 DESTINATION_DIGEST로 지정해 원격 서명과 암호문을 확인합니다."
          : "Set DESTINATION_DIGEST to the reviewed destinationDigest. Verify the remote signature and ciphertext."}</NextStep>
        <NextStep command={commands.download}>{ko
          ? "복원 노드의 빈 새 0700 디렉터리를 FRESH_STORE로 지정하세요. 동일한 서명 공개 키와 검토한 목적지가 필요합니다."
          : "Set FRESH_STORE to a new, empty 0700 directory on the restore node. Use the same signing public key and reviewed destination."}</NextStep>
      </> : null}
      <NextStep command={commands.verify}>{ko
        ? "대상 노드에서 RECOVERY_FILE에 오프라인 복구 키 파일의 경로를 지정하고 복호화와 내용을 검증하세요."
        : "On the target host, set RECOVERY_FILE to the path of the offline recovery key, then verify decryption and contents."}</NextStep>
      <NextStep command={commands.restoreReview}>{settings.kind === "postgresql"
        ? ko ? "같은 카탈로그 이미지에서 아직 없는 DB 이름을 NEW_DATABASE로 지정하세요. postgres는 사용할 수 없습니다."
          : "Use the same catalog image and set NEW_DATABASE to an unused database name other than postgres."
        : ko ? "대상 서버에 미사용 볼륨을 새로 선언하고 그 UUID를 NEW_CLAIM_ID로 지정하세요. 현재 쓰는 볼륨은 덮어쓸 수 없습니다."
          : "Declare a new, unused claim on the target host. Set NEW_CLAIM_ID to its UUID. The current volume cannot be overwritten."}</NextStep>
      <NextStep command={commands.restore}>{ko
        ? "같은 설치·조직·환경과 새 대상을 검토한 후 이번 복원 계획의 confirmPlan을 RESTORE_PLAN에 지정합니다. 복원 후 데이터를 확인하고 참조 변경은 별도 승인하세요. 두 대상에 동시에 쓰지 마세요."
        : "Check the installation, organization, environment and new target. Set RESTORE_PLAN to this restore plan’s confirmPlan. Test the restored data and approve any reference change separately. Keep writes on one target only."}</NextStep>
    </NextSteps>
  );
}
