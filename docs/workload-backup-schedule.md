# Docker 노드에서 앱 데이터 백업 예약

[English](en/workload-backup-schedule.md) · [수동 백업과 복원](data-workloads.md) · [노드 설치](node-install.md)

**컨트롤 플레인 백업 정책은 앱의 DB와 볼륨을 보호하지 않습니다.** 노드 소유자가 쓰기 앱과 볼륨별로 일일 백업 작업 하나를 승인할 수 있습니다. 서명하고 암호화한 보관본을 로컬에 저장하고, 선택하면 S3에도 전송합니다. SC-13의 **노드 명령 안내**에서 ID를 선택하고 명령을 준비하세요. 콘솔에서는 노드의 예약 상태, 복구 키나 실행 결과를 조회할 수 없습니다.

- **PostgreSQL**은 관리형 DB 하나를 `pg_dump`로 백업합니다. 기본 DB는 `postgres`입니다. 다른 DB, 역할, 권한과 WAL은 포함하지 않으며 시점 복구에는 쓸 수 없습니다.
- **일반 파일 볼륨**은 쓰기 컨테이너를 잠시 중단했다가 다시 시작하는지 확인합니다. 중단 가능한 시각을 고르세요. 운영 DB나 앱 자체의 일관성 확인이 필요한 파일에는 사용하지 마세요.

## 1. 쓰기 앱 확인과 경로 준비

관리 호스트에서 환경을 선택한 뒤 대상에 맞는 명령으로 조회합니다. 콘솔에서 직접 선택해도 됩니다.

```bash
codename data-service status main -o json
codename app status shop-files -o json
codename volume-claim list -o json
```

환경 UUID를 `ENV_ID`로 사용합니다. DB는 상태의 `applicationRef`와 `volumeClaimRef`를 `APP_ID`와 `CLAIM_ID`로 사용합니다. 일반 파일은 쓰기 앱의 `metadata.uid`와 실제 쓰기 마운트의 `claimRef`를 확인합니다. 볼륨의 `serverRef`가 등록한 워크로드 호스트와 일치해야 합니다. 실행 중인 세대는 계획 검토 때 다시 확인합니다.

아래 Bash 예시는 노드 설치 문서의 전용 계정과 경로를 사용합니다. 이 계정은 호스트를 제어할 수 있는 Docker 소켓에 접근해야 합니다. 해당 릴리스에서 검증한 Linux 배포본 경로를 `BUNDLE`로 지정합니다. 오류가 나면 멈추세요. `pg-main` 대신 `shop-files`처럼 새 작업 이름을 정했다면 모든 예시에서 같은 이름을 쓰세요. 이름은 영문 소문자로 시작하며 소문자, 숫자, 하이픈 1~32자를 사용합니다.

**노드 관리자**가 상위 경로를 확인합니다. 기존 경로라면 root 소유이고 노드 계정이 접근 가능한 신뢰 경로인지 먼저 확인하세요. 새 작업 디렉터리를 만듭니다. 기존 작업의 소유권은 바꾸지 마세요.

```bash
BASE=/var/lib/codename-workload-backups
NAME=pg-main
ROOT=$BASE/job-$NAME
if [ ! -e "$BASE" ] && [ ! -L "$BASE" ]; then
  sudo install -d -m 0750 -o root -g codename-node "$BASE"
fi
sudo mkdir -m 0700 -- "$ROOT" &&
  sudo chown codename-node:codename-node "$ROOT"
```

S3를 쓰는 노드 전용 설치에는 같은 버전의 전송 프로그램도 필요합니다. 이미 설치돼 있다면 출처와 버전을 확인하세요. 아래 명령은 경로가 비어 있을 때만 설치합니다. 제어면 역할을 기동할 필요는 없습니다.

```bash
tool=/usr/local/bin/codename-server
test ! -e "$tool" && test ! -L "$tool" &&
  sudo install -o root -g root -m 0755 "$BUNDLE/linux-amd64/codename-server" "$tool"
```

**노드 소유자**가 별도 셸에서 아래 변수를 설정하고 등록된 Docker 워크로드 노드인지 확인합니다. `RECOVERY_FILE`은 작업 경로와 에이전트 상태 경로 밖의 별도 `0700` 디렉터리 안에 만들 새 파일의 절대 경로입니다.

```bash
umask 077
NAME=pg-main
ROOT=/var/lib/codename-workload-backups/job-$NAME
NODE=/var/lib/codename-node
JOB=$ROOT/schedule
STORE=$ROOT/store
KEYS=$ROOT/keys
S3_FILE=$ROOT/s3/credentials.json
codename-agent backup --help
codename-agent status --state-dir "$NODE" --json
```

새 작업에서 **한 번만** 초기화하세요. 복구 키를 즉시 오프라인으로 옮기고 `signing.pub`와 `recipient`의 사본을 복구 절차와 함께 따로 보관합니다. `signing.seed`는 원본 노드에서 비공개로 유지합니다. 타이머에는 복구 키가 필요 없습니다.

```bash
mkdir -m 0700 -- "$JOB" "$STORE" "$KEYS" "$ROOT/s3" &&
  codename-agent backup init --key-dir "$KEYS" --recovery-file "$RECOVERY_FILE"
```

## 2. 고정 계획 승인

아래 쓰기 앱 배열 중 **하나**를 선택합니다. 관리형 `postgres` DB는 첫 번째 배열을 사용합니다. 다른 단일 DB를 백업한다면 예약 시에만 배열에 `--database NAME`을 추가하세요.

```bash
writer=(--kind postgresql --environment-id "$ENV_ID" --application-id "$APP_ID" --claim-id "$CLAIM_ID")
```

일반 파일은 아래 배열을 대신 사용합니다.

```bash
writer=(--kind volume --environment-id "$ENV_ID" --application-id "$APP_ID" --claim-id "$CLAIM_ID")
```

우선 로컬 계획을 확인합니다. 시각은 매일 백업을 시작할 수 있는 가장 이른 UTC 시각입니다. 암호문 한도는 기본 32 GiB, 최대 1 TiB입니다. 변경하려면 계획에 `--max-bytes N`을 포함하고 이후 검증·전송·복원에도 같은 바이트 한도를 지정합니다.

```bash
plan=(--job-dir "$JOB" --at 02:30 --state-dir "$NODE" --directory "$STORE" --key-dir "$KEYS" "${writer[@]}")
storage=(--local-only)
codename-agent backup schedule "${plan[@]}" "${storage[@]}" --dry-run
```

로컬 전용이라면 `storage`를 그대로 두고 승인 단계로 진행하세요. 로컬 사본만 있는 경우 호스트를 잃으면 복구할 수 없습니다.

**S3 보관을 선택한 경우** 검토한 `schedule.capture.Applied.Installation`과 `Organization`을 사용합니다. `S3_FILE`에 [자격 파일](data-workloads.md#암호문을-s3에-보관)을 `0400` 또는 `0600` 권한으로 준비합니다. HTTPS 주소와 전용 버킷 접두사를 사용하고 `prefix/workloads-v1/archives/` 아래 읽기와 조건부 쓰기를 허용합니다. 자격 값은 명령 인자·유닛 파일·로그·콘솔에 남기지 마세요. 별도 전송 도구가 파일을 읽고 에이전트에는 경로와 확인한 목적지만 전달합니다.

```bash
storage=(--credential-file "$S3_FILE")
remote=("${storage[@]}" --verification-key-file "$KEYS/signing.pub")
codename-server workload-archive --help
codename-server workload-archive inspect --directory "$STORE" "${remote[@]}"
codename-agent backup schedule "${plan[@]}" "${storage[@]}" --dry-run
```

`inspect`는 로컬 설정만 검사합니다. **마지막** 계획에서 UTC 시각, 경로, 에이전트, 등록·신뢰 세대, 설치, 조직, 실행 대상, 앱, 리비전, 볼륨, 세대, 펜스, 인스턴스, 이미지 다이제스트, DB와 키 지문을 확인합니다. S3라면 주소·리전·버킷·접두사·검증 키도 대조합니다. 해당 계획의 `confirmPlan`을 `SCHEDULE_PLAN`으로 지정합니다.

```bash
codename-agent backup schedule "${plan[@]}" "${storage[@]}" --confirm-plan "$SCHEDULE_PLAN"
codename-agent backup status --job-dir "$JOB"
```

승인하면 `JOB`에 서명된 `schedule.json`을 새로 만듭니다. 기존 작업을 덮어쓰지 않으며 타이머는 별도 등록합니다. 작업 ID와 목적지 다이제스트, 성공한 보관본 ID는 호스트 밖에도 기록하세요. 같은 비공개 파일에서 자격 값을 교체할 수 있습니다. 목적지 또는 검증 키를 바꾸면 새 승인이 필요합니다.

## 3. 타이머 또는 기존 예약기에서 실행

**노드 관리자**가 호스트당 한 번만 두 템플릿을 설치합니다. 이미 있다면 검증한 배포본과 대조한 뒤 재사용하세요. 템플릿은 `codename-node` 계정과 `/var/lib/codename-node`, `/usr/local/bin` 및 위 작업 경로를 사용합니다. 다른 설치 경로라면 계정, 실행 파일과 쓰기 허용 경로를 함께 검토한 뒤 활성화합니다.

```bash
NAME=pg-main
UNIT=codename-workload-backup@$NAME
install_workload_template() {
  local file=codename-workload-backup@.$1
  local target=/etc/systemd/system/$file
  test ! -e "$target" && test ! -L "$target" &&
    sudo install -o root -g root -m 0644 "$BUNDLE/deploy/systemd/$file" "$target"
}
install_workload_template service &&
  install_workload_template timer &&
  sudo systemctl daemon-reload
```

승인한 인스턴스만 켭니다. 같은 쓰기 앱과 볼륨에 타이머를 두 개 켜지 마세요.

```bash
sudo systemctl enable --now "$UNIT.timer"
systemctl status "$UNIT.timer"
```

매 15분과 UTC 23:59에 확인하며 승인한 시작 시각 이후 첫 확인에서 해당 UTC 날짜의 백업을 만듭니다. 늦게 깨어나면 오늘치부터 실행할 수 있습니다. 놓친 과거 날짜는 소급하지 않습니다. 실행 한도는 8시간이며 서비스가 종료되는 시간은 별도입니다.

**노드 소유자**는 아래 비대화형 명령으로 직접 재시도하거나 기존 예약기에 `run`만 등록할 수 있습니다. 재시도할 때 오늘치 백업 시각이 지났다면 새 백업도 만들 수 있습니다. 파일의 경우 쓰기 중단이 생깁니다.

```bash
codename-agent backup run --job-dir "$JOB"
codename-agent backup status --job-dir "$JOB" --pending
```

`run`은 서명한 작업과 노드 등록 정보를 실제 쓰기 상태와 대조합니다. 작업 잠금을 잡고 백업 중에는 배포와 같은 쓰기 잠금을 사용합니다. 같은 캡처 계획·저장소·키로 실행한 `backup create --if-due`와 일일 영수증을 공유합니다. 영수증은 암호문 두 개와 대조한 뒤 재사용합니다. 계획이나 저장소를 바꾸면 별도 일일 기록이 시작됩니다.

## 4. 상태 확인과 실패 복구

`status`는 서명한 기록을 오프라인으로 확인합니다. 타이머 활성 상태는 따로 확인하세요. 종료 코드가 0이 아닌 실행, `lastSuccess.createdAt` 이후 경과 시간, `pendingCount`와 로컬 여유 공간을 점검합니다. 자동 삭제는 없습니다.

| 항목 | 확인할 내용 |
| --- | --- |
| `lastCapture` | 가장 최근 로컬 백업입니다. `lastSuccess`는 선택한 위치까지 완료한 최신 백업입니다. S3는 원격 재검증까지 마쳐야 성공합니다. 실제 복원 리허설은 따로 해야 합니다. |
| `not-due` 결과 | 지금 새로 백업하거나 전송할 항목이 없습니다. `lastSuccess`를 별도로 확인하세요. |
| `upload-failed` 또는 `upload-pending` | 로컬 저장소를 그대로 두고 도구 버전·연결·권한·자격 파일·목적지 다이제스트를 확인한 다음 같은 작업을 `run`으로 재시도합니다. 기존 ID를 재사용하고 이미 올라간 조각을 대조하며 충돌하는 객체는 바꾸지 않습니다. |
| `capture-failed` 또는 `capture-and-upload-failed` | 쓰기 상태, 여유 공간과 크기 한도를 확인하세요. 새 덤프가 실패했어도 전송 대기 목록을 확인합니다. |
| `review-required` | 호스트, 시계, 등록, Docker 접근과 실행 상태를 확인하세요. 세대·펜스·대상·리비전·키가 바뀌었다면 새 디렉터리에서 새 계획을 검토합니다. |
| `attention` 또는 중단된 `capturing` | 쓰기 컨테이너 상태를 먼저 확인하세요. 유효한 영수증이 있으면 날짜가 바뀌어도 다음 실행에서 복구합니다. 영수증이 없다면 아래 절차를 따르세요. |

원격 장애 중에도 로컬 백업을 계속할 수 있습니다. 실행마다 최신 대기 항목과 이전 항목 최대 세 개를 순환해 전송합니다. 대기가 4,096개에 이르면 먼저 전송을 완료해야 새로 저장할 수 있습니다. 실행 중인 작업은 중복 실행을 거부합니다. 서명한 작업을 읽을 수 없거나 검증이 실패하면 원인을 확인하기 전에 교체하지 마세요.

**작업 중단이나 복구 전** 관리자가 타이머를 끄고 서비스가 끝날 때까지 기다립니다. 모든 원본 파일을 보존하세요. 정상 종료한 일회성 서비스도 비활성으로 표시될 수 있습니다.

```bash
sudo systemctl disable --now "$UNIT.timer"
systemctl status "$UNIT.service"
```

이전 작업의 `status --pending`에서 남은 각 `id`를 확인합니다. 노드 소유자가 원래 `remote` 배열을 사용해 `ARCHIVE_ID`에 ID 하나를, `DESTINATION_DIGEST`에 승인한 `destinationDigest`를 넣습니다. 각 항목을 전송하고 검증 결과를 보관하세요. 수동 전송은 기존 작업 기록을 변경하지 않습니다.

```bash
pin=(--destination-digest "$DESTINATION_DIGEST")
codename-server workload-archive upload --directory "$STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
codename-server workload-archive verify --directory "$STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
```

백업이 중단됐다면 `captureStartedAt`과 `incompleteId`를 확인합니다. 점검하는 동안에만 오프라인 복구 파일에 접근할 수 있게 하세요. 먼저 보관본을 식별한 후 검증합니다.

```bash
local_read=(--state-dir "$NODE" --key-dir "$KEYS" --directory "$STORE" --recovery-file "$RECOVERY_FILE")
codename-agent backup list "${local_read[@]}"
codename-agent backup verify "${local_read[@]}" --id "$ARCHIVE_ID"
```

정상적인 로컬 백업에 전송 서명만 없는 경우에 한해 기존 서명 키로 한 번 준비합니다. 필요하면 위의 고정 목적지로 전송합니다.

```bash
codename-agent backup prepare-upload "${local_read[@]}" --id "$ARCHIVE_ID"
```

쓰기 앱을 점검하고 보관본을 보존한 뒤 **영수증이 없는** 날짜의 자동 재시도를 명시적으로 포기할 수 있습니다. `captureStartedAt`의 UTC 날짜를 `YYYY-MM-DD` 형식으로 `INCOMPLETE_DAY`에 지정합니다. 손상된 영수증은 건너뛸 수 없으며 유효한 영수증이 있으면 이를 우선합니다. 건너뛰어도 데이터 삭제나 성공 처리는 하지 않습니다. 다음 날 백업 시각이 이미 지났다면 곧바로 새 백업이 시작될 수 있습니다.

```bash
codename-agent backup run --job-dir "$JOB" --skip-incomplete "$INCOMPLETE_DAY"
```

## 5. 검증과 새 대상 복원

`lastSuccess.id` 또는 따로 기록한 64자리 소문자 16진수 ID를 `ARCHIVE_ID`로 사용합니다. 제어면 백업 UUID는 쓸 수 없습니다. 같은 설치·조직·환경의 등록된 복원 호스트에서 `NODE`, `KEYS`, `RECOVERY_FILE`을 설정합니다. 비공개 키 디렉터리에 원래 공개 키와 수신자 파일을 준비하세요. 복원에는 서명 시드가 필요하지 않습니다.

로컬 보관본은 `READ_STORE=$STORE`로 설정합니다. S3라면 임시 파일과 최종 암호문을 모두 담을 수 있는 새 빈 `0700` 디렉터리를 `FRESH_STORE`로 사용합니다. 승인한 목적지의 읽기 전용 자격 파일과 따로 보관한 다이제스트를 준비합니다.

```bash
remote=(--credential-file "$S3_FILE" --verification-key-file "$KEYS/signing.pub")
pin=(--destination-digest "$DESTINATION_DIGEST")
codename-server workload-archive verify --directory "$FRESH_STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
codename-server workload-archive download --directory "$FRESH_STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
READ_STORE=$FRESH_STORE
```

복원 계획을 검토하기 전에 복호화와 내용을 검증합니다.

```bash
read_args=(--state-dir "$NODE" --directory "$READ_STORE" --key-dir "$KEYS" --recovery-file "$RECOVERY_FILE")
codename-agent backup verify "${read_args[@]}" --id "$ARCHIVE_ID"
```

2단계에서 **대상 호스트의 현재 쓰기 앱**과 기존 볼륨으로 같은 환경의 `writer` 배열을 다시 구성하세요. 복원할 때는 `--database`를 제외합니다. PostgreSQL은 같은 카탈로그 이미지 다이제스트가 필요합니다. `postgres`나 원본 DB 이름과 다른 새 이름을 `NEW_DATABASE`에 지정합니다.

```bash
target=(--new-database "$NEW_DATABASE")
```

일반 파일은 대상 서버에 [새 미사용 볼륨을 선언](data-workloads.md#새-대상으로만-복원)합니다. 해당 UUID를 `NEW_CLAIM_ID`로 사용합니다.

```bash
target=(--new-claim-id "$NEW_CLAIM_ID")
```

새 계획에서 원본과 복원 대상을 확인합니다. PostgreSQL은 대상의 `pg_restore`로 전체 덤프도 검사합니다.

```bash
restore=("${read_args[@]}" --id "$ARCHIVE_ID" "${writer[@]}" "${target[@]}")
codename-agent backup restore "${restore[@]}" --dry-run
```

이번 복원 계획의 `confirmPlan`을 `RESTORE_PLAN`에 지정합니다. `restored`를 확인한 뒤 복구한 데이터와 앱 동작을 검사하고 참조 또는 마운트 변경을 별도 승인하세요. 쓰기는 한 대상에만 허용하고 복구 키는 다시 오프라인으로 옮깁니다.

```bash
codename-agent backup restore "${restore[@]}" --confirm-plan "$RESTORE_PLAN"
```
