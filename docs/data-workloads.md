# PostgreSQL과 Compose 배포, 앱 데이터 복구

[English](en/data-workloads.md) · [설계 판정](design/rulings/data-workload-operations.md)

[첫 앱 배포](first-deployment.md)에 따라 환경과 Docker 그룹을 선택합니다. 아래 Bash 예제의 변수에는 실제 ID와 경로를 넣으세요.
**관리 CLI의 `--dry-run`과 `compose plan`은 서버에 계획을 만듭니다.** 각 단계 직후 대상·세대·중단 위험을 검토하고 필요한 승인을 받아
`codename plan apply "$PLAN" --plan-digest "$DIGEST"`를 실행합니다. 작업이 `Succeeded`일 때 다음 단계로 넘어갑니다.

## 전용 PostgreSQL 18

카탈로그의 이미지 인덱스를 다이제스트까지 그대로 보존해 운영자 저장소에 복제하세요. `PG_IMAGE`는
`registry.example.test/team/postgres@sha256:<카탈로그의 64자리 값>` 형식입니다. 레지스트리를 등록한 후 같은 저장소에
[OCI 승인 서명](oci-approval.md)을 게시합니다. 원본 카탈로그 주소를 쓰더라도 조직 레지스트리와 승인 검증을 거칩니다.

```bash
codename data-service catalog -o json
codename registry set --name pg --image "$PG_IMAGE" --dry-run
codename volume-claim create main-pg --size 20Gi --server-name node-2 --dry-run
codename data-service password main --dry-run
codename volume-claim list -o json
codename secret list -o json
codename data-service create main --version 18 --image "$PG_IMAGE" --group-name primary \
  --volume-claim-id "$CLAIM" --password-secret-id "$SECRET" --dry-run
codename data-service submit main --registry-name pg --dry-run
codename data-service deploy main --registry-name pg --dry-run
codename data-service status main -o json
```

`CLAIM`과 `SECRET`은 해당 환경의 `main-pg`와 `PG_MAIN_PASSWORD`의 `metadata.uid`입니다. 새 암호는 재출력하지 않으므로 생성된 계획을 적용하세요.
DB와 Compose에는 현재 세대가 준비된 환경 단위 `runtime` 시크릿의 참조 ID를 사용합니다. 배포 리비전에서 시크릿 버전을 고정합니다.
단일 쓰기 앱은 볼륨 서버에 고정됩니다. `volume-claim resize main-pg --claim-id "$CLAIM" --base-generation "$CLAIM_GEN" --size 40Gi --dry-run`은 선언 크기만 늘립니다. Docker 디스크 할당량은 별도로 관리하세요.
`data-service restart main --dry-run`으로 재시작 계획을 검토하세요. 적용하면 서비스가 잠시 중단됩니다. 초기화된 DB의 암호를 시크릿만 바꿔 회전할 수 없습니다.

### 앱 하나에만 연결

`DB_APP`은 DB 상태의 `applicationRef`, `GEN`은 연결할 앱의 현재 `metadata.generation`입니다.
같은 조직·프로젝트·환경·그룹·서버에서 단일 서비스와 복제본 하나를 가진 일반 `replicated` 앱을 선택하세요. 볼륨이나 Compose 네트워크가 있는 앱은 연결할 수 없습니다.

```bash
codename app status api -o json
codename data-service bind api --database-id "$DB_APP" --base-generation "$GEN" --dry-run
codename artifact submit api --registry-name images --digest "$API_DIGEST" --dry-run
codename app deploy api --registry-name images --digest "$API_DIGEST" --dry-run
```

전용 내부 브리지는 준비가 끝난 DB와 지정한 앱만 연결합니다. DB 호스트 포트와 외부 릴레이는 열지 않습니다.
앱은 `PGHOST`, `PGPORT`, `PGUSER`, `PGDATABASE`를 사용하고 `POSTGRES_PASSWORD_FILE`이 가리키는 파일을 직접 읽어야 합니다.
기본 `postgres` 역할은 관리자이므로 신뢰하는 앱에만 바인딩하세요. 복구한 DB는 `--database recovered`로 선택합니다.
해제할 때는 새 세대로 `data-service unbind api --database-id "$DB_APP" --base-generation "$GEN" --dry-run`을 적용합니다.
연결·해제 모두 이미지가 같아도 다시 제출하고 배포해야 실행 중인 연결이 바뀝니다. 해제 후 서버 고정은 유지됩니다.

## Compose를 서비스별로 배포

`compose.yaml`에서 각 서비스가 TCP 포트 하나를 `expose`로 선언합니다. 이미지 저장소를 미리 등록하고 `API_DIGEST`에는 `sha256:`을 포함하세요.

```yaml
services:
  api:
    image: registry.example.test/team/api:v1
    expose: [8080]
    environment:
      MODE: production
      API_TOKEN: ${TOKEN}
    deploy:
      resources:
        limits: {cpus: '0.25', memory: 128m}
```

```bash
stack=(shop -f compose.yaml --digest "api=$API_DIGEST" --public-env MODE
       --secret-ref "TOKEN=$TOKEN_REF" --health-path api=/ready)
placement=(--group-name primary --server-name node-2)
codename compose validate "${stack[@]}" -o json
codename compose plan "${stack[@]}" "${placement[@]}"
codename compose submit shop-api --registry-name images --dry-run
codename compose deploy shop-api --registry-name images --dry-run
```

`validate`는 오프라인에서 지원 범위를 검사합니다. `plan`에서 묶음 계획을 적용하거나 같은 인자로 `compose apply`를 실행하세요.
한 서버에서 최대 50개 서비스를 `shop-서비스명` 형식의 앱으로 만들고 프로젝트별 내부망에서 서비스 이름으로 연결합니다. 제출·배포·재시작은 앱별로 진행합니다.
기존 앱은 `--generation api=7`처럼 현재 세대를 지정하세요. `--public-env` 값은 계획에 공개됩니다. 시크릿은 변수 전체에만 대입하며 예제의 앱은 `API_TOKEN_FILE`을 읽습니다.
호스트 환경은 가져오지 않습니다. 명시한 `--env-file`과 서비스 `env_file`은 Compose 디렉터리 안에서만 읽습니다.
쓰기 볼륨은 `--volume-claim cache="$CLAIM"`처럼 연결하고 파일 시크릿과 분리하세요. 호스트 포트·바인드 마운트, 추가 네트워크, 명령 재정의, `depends_on`, 자동 재시작은 거부합니다. 기존 상태 검사를 대체하려면 `--health-path`를 지정하세요.

### 웹 콘솔에서 비교하기

환경 화면의 **Docker Compose 가져오기**에서 Docker 그룹과 준비된 워크로드 서버를 고릅니다. 위 예시의 `stack` 인자를 그대로 사용하고 `GROUP_ID`와 `SERVER_ID`에는 선택한 UUID를 넣습니다.

```bash
codename compose render "${stack[@]}" --group-id "$GROUP_ID" --server-id "$SERVER_ID" --spec-file codename-shop.json
```

`render`는 서버에 접속하지 않습니다. 기존 파일을 덮어쓰지 않으며, 웹에서 읽을 수 있는 최대 1 MiB의 JSON을 새 파일로 만듭니다. 공개 환경변수와 리소스 참조가 포함되므로 공유 전에 확인합니다. 환경 설정 JSON에서 파일을 선택해 비교합니다. 대상 이름과 세대를 확인한 다음 계획을 검토하고 적용합니다. 현재 세대, 배치와 시크릿을 서버에서 확인하는 단계와 각 앱의 이미지 제출·배포가 남습니다.

## 노드에서 앱 백업

등록된 워크로드 노드 소유자가 실제 에이전트 상태 경로 `NODE`와 서로 분리한 절대 경로를 사용합니다. 저장소 `STORE`, 키 디렉터리 `KEYS`와 복구 파일 `RECOVERY`의 상위 디렉터리를 각각 `0700`으로 준비하세요.

```bash
codename-agent backup init --key-dir "$KEYS" --recovery-file "$RECOVERY"
local_args=(--state-dir "$NODE" --directory "$STORE" --key-dir "$KEYS")
db=(--environment-id "$ENV_ID" --application-id "$DB_APP" --claim-id "$CLAIM" --kind postgresql)
codename-agent backup create "${local_args[@]}" "${db[@]}" --if-due --dry-run
codename-agent backup create "${local_args[@]}" "${db[@]}" --if-due --confirm-plan "$CAPTURE"
```

`init`은 한 번만 실행합니다. `RECOVERY`는 오프라인에 보관하고 `signing.pub`와 `recipient`도 복구용으로 보존하세요.
`CAPTURE`는 검토한 `confirmPlan`입니다. 실행 중인 앱, 볼륨과 적용 기록이 일치해야 합니다. 배치·리비전·세대·키 또는 등록 상태가 바뀌면 다시 검토합니다.
`--if-due`는 호출 시 승인한 계획별로 UTC 하루 한 번 백업하고 유효한 당일 기록이 있으면 같은 `id`를 반환합니다. 예약기는 설치하지 않습니다.
[노드 백업 예약과 복구](workload-backup-schedule.md)에서 서명한 계획을 승인하고 선택형 systemd 타이머, S3 전송 재시도와 최근 성공 확인을 설정할 수 있습니다.
일회성 실행은 검토와 실행 양쪽에서 이 옵션을 빼세요. `--max-bytes`는 암호문 기준 기본 32 GiB, 최대 1 TiB입니다. 명령 제한은 4시간입니다.
DB는 `pg_dump`로 논리 DB 하나를 백업합니다. `--database`의 기본값은 `postgres`입니다. 역할·권한·WAL·시점 복구는 포함하지 않습니다.
일반 파일은 `--kind volume`으로 해당 앱과 볼륨을 선택합니다. 복사 중 쓰기 컨테이너가 중단됩니다. 운영 DB에는 파일 백업을 사용하지 마세요.

```bash
files=(--kind volume --environment-id "$ENV_ID" --application-id "$WRITER" --claim-id "$FILES")
codename-agent backup create "${local_args[@]}" "${files[@]}" --if-due --dry-run
codename-agent backup create "${local_args[@]}" "${files[@]}" --if-due --confirm-plan "$VOLUME_CAPTURE"
```

## 암호문을 S3에 보관

같은 릴리스의 `codename-server`가 별도 서버 프로세스 없이 전송을 수행합니다. `S3_FILE`은 백업 디렉터리와 분리된 `0700` 디렉터리의 `0400` 또는 `0600` 파일입니다.
설치와 조직 ID는 노드 계획에서 확인하세요. 임시 자격은 `session_token`을 추가합니다. 전송에는 공개 검증 키만 전달하세요.

```json
{
  "installation": "<installation-uuid>", "organization": "<organization-uuid>",
  "endpoint": "https://s3.example.test", "bucket": "app-archives", "prefix": "shop/nightly",
  "region": "us-east-1", "access_key_id": "<access-key-id>", "secret_key": "<secret-key>"
}
```

```bash
set -o pipefail
remote=(--credential-file "$S3_FILE" --verification-key-file "$KEYS/signing.pub")
codename-agent backup create "${local_args[@]}" "${db[@]}" --if-due --confirm-plan "$CAPTURE" |
  codename-server workload-archive upload "${remote[@]}" --directory "$STORE" --id -
codename-server workload-archive upload "${remote[@]}" --directory "$STORE" --id "$ARCHIVE"
codename-server workload-archive verify "${remote[@]}" --directory "$STORE" --id "$ARCHIVE"
codename-server workload-archive download "${remote[@]}" --directory "$FRESH" --id "$ARCHIVE"
```

기존 예약기에는 위 파이프라인을 등록할 수 있습니다. 볼륨은 `db`와 `CAPTURE`를 각각 `files`와 `VOLUME_CAPTURE`로 바꿉니다. 두 번째 업로드 명령은 수동 재시도 예입니다. 출력의 `id`를 `ARCHIVE`로 별도 보관하세요. 경로는 `prefix/workloads-v1/archives/ID/`로 제한됩니다.
업로드에는 읽기와 조건부 쓰기, 검증과 다운로드에는 읽기만 필요합니다. 전송이 끊기면 같은 ID로 재실행하세요. 이미 올라간 앞부분은 바이트 단위로 대조해 재사용하고 서로 다른 기존 객체는 덮어쓰지 않습니다.
S3 검증은 서명과 전체 암호문을 확인합니다. 복구 키는 사용하지 않습니다. 내려받을 때 새 `0700` 경로 `FRESH`에 임시 암호문과 최종 파일 공간을 확보하세요. 자동 삭제는 하지 않습니다.
전송 서명이 없는 이전 백업은 원본 디렉터리에서 `codename-agent backup prepare-upload`를 아래 `verify`와 같은 인자로 한 번 실행하세요.

## 새 대상으로만 복원

로컬 백업이라면 `FRESH` 대신 `STORE`를 사용합니다. 설치·조직·환경이 같은 실행 중인 대상 앱과 해당 앱의 현재 볼륨 ID를 선택하세요.

```bash
read_args=(--state-dir "$NODE" --directory "$FRESH" --key-dir "$KEYS" --recovery-file "$RECOVERY")
codename-agent backup list "${read_args[@]}"
codename-agent backup verify "${read_args[@]}" --id "$ARCHIVE"
restore=("${read_args[@]}" "${db[@]}" --id "$ARCHIVE" --new-database recovered)
codename-agent backup restore "${restore[@]}" --dry-run
codename-agent backup restore "${restore[@]}" --confirm-plan "$RESTORE"
```

`verify`는 서명·복호화·볼륨 증거나 DB 덤프 헤더를 검사합니다. DB 복원 계획은 대상의 `pg_restore`로 전체 덤프도 검사합니다.
원본과 같은 카탈로그 다이제스트에서 새 이름을 사용하세요. `RESTORE`는 이 복원 계획의 `confirmPlan`입니다. 임시 DB에 단일 트랜잭션으로 복원하고 확인한 뒤에만 새 이름으로 공개합니다.

대상 쓰기 앱과 같은 서버에 미사용 볼륨을 선언하고 계획을 적용한 뒤 그 `metadata.uid`를 `NEW_CLAIM`으로 사용하세요.
`VOLUME_RESTORE`는 이 볼륨 복원 계획의 `confirmPlan`입니다. `restored`가 확인된 후에만 별도 마운트를 계획하세요.

```bash
codename volume-claim create restored-files --server-name node-2 --size 20Gi --dry-run
codename volume-claim list -o json
codename-agent backup verify "${read_args[@]}" --id "$VOLUME_ARCHIVE"
restore_files=("${read_args[@]}" "${files[@]}" --id "$VOLUME_ARCHIVE" --new-claim-id "$NEW_CLAIM")
codename-agent backup restore "${restore_files[@]}" --dry-run
codename-agent backup restore "${restore_files[@]}" --confirm-plan "$VOLUME_RESTORE"
codename volume-claim attach shop-files --claim-id "$NEW_CLAIM" --mount-path /recovered \
  --base-generation "$WRITER_GEN" --dry-run
```

원래 마운트는 유지됩니다. 앱을 다시 제출하고 배포한 뒤 `/recovered`를 확인합니다. 쓰기 앱 재시작 실패나 정리 오류는 성공으로 처리하지 않습니다. 중단된 초기화로 검증되지 않은 볼륨은 배포가 차단됩니다.

## 관리 서버 백업 정책

이 정책의 대상은 **제어면 DB 하나**입니다. 앱 DB와 볼륨에는 위 노드 절차를 사용하세요.
`BACKUP_SECRET`은 조직 단위의 승인된 `backup` 시크릿 ID입니다. 정확한 시크릿 버전 ID를 아는 경우 `--credential-id`로 지정할 수 있습니다.

```bash
codename backup-destination set --name archive --endpoint https://s3.example.test \
  --bucket cp-archives --credential-secret-id "$BACKUP_SECRET" --dry-run
codename backup-destination verify "$DEST"
codename backup-policy set --name daily --installation-id "$INSTALLATION" \
  --destination-id "$DEST" --retention-days 30 --dry-run
codename backup create --policy-id "$POLICY" --dry-run
codename backup verify "$BACKUP" --dry-run
```

`backup-destination verify`는 즉시 저장소를 검사합니다. 실패 시 종료 코드를 확인하세요. [관리 서버 복구](recovery.md) 절차는 별도입니다.
