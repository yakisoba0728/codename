# Codename CLI 사용법

> 예제 규칙: ` ```console ` 블록에서 `$ `로 시작하는 줄은 명령이고 다음 `$ ` 줄 전까지는 그 명령이 터미널에 남기는 출력 전부다. 명령 끝의 `2>&1`은 stderr를 함께 보이고 `; echo $?`는 종료 코드를 덧붙인다. 모든 블록은 위에서부터 한 셸 세션으로 이어지며 [`test/contract/cli/docs_test.go`](../test/contract/cli/docs_test.go)가 가짜 관리 서버에 실행해 글자 그대로 비교한다.

알파 `codename`은 관리 API를 그대로 호출하는 사람·자동화용 CLI다. AI 클라이언트가 쓰는 로컬 서버는 [MCP 사용법](mcp.md#실행)을 본다.

앱에 DB를 연결하거나 여러 서비스를 배포할 때는 [PostgreSQL·Compose 배포와 앱 데이터 복구](data-workloads.md)를 따른다. 이 문서에는 워크로드 노드에서 DB와 볼륨을 백업하고 S3에서 새 대상으로 복원하는 절차도 있다.
[개발용 앱 템플릿](app-templates.md)에서는 고정된 PostgreSQL·Uptime Kuma·Umami 예제를 미리 보고 노드와 참조를 확인한 뒤 새 앱을 계획한다.
일일 캡처와 전송 재시도는 [노드 소유자의 백업 예약](workload-backup-schedule.md)에서 `codename-agent backup schedule`, `run`, `status`를 사용한다.

처음이라면 [빠른 시작](quickstart.md)과 [개념](concepts.md)을 먼저 본다. 새 환경에서는 [컨트롤 플레인 설치](control-plane-install.md), [첫 관리자 등록](first-admin.md)과 [노드 설치](node-install.md)를 먼저 진행한다. [첫 OCI 앱 배포](first-deployment.md)에서 선언부터 롤백까지 따라 할 수 있다.
운영 중에는 [복구 리허설과 전환](recovery.md), [서버 상태와 자원 관측](fleet-observability.md), [앱 로그](workload-logs.md), [운영 알림](operation-notifications.md), [로컬 진단](local-diagnostics.md), [오류 코드별 조치](problems.md), [작업 목록과 디스패처 실측](research/backend-scaling.md)을 참고한다.
설치·업그레이드 순서와 제약은 [백엔드 통합판 운영 준비](research/backend-integration.md), 조사 시점의 현황과 후속 제안은 [백엔드 기능 비교와 확장 순서](research/backend-capability-research.md)에 정리했다.

## 연결 설정

설정 우선순위는 플래그 > `CODENAME_*` 환경 변수 > 저장 컨텍스트 > 기본값이다.

| 환경 변수 | 플래그 | 뜻 |
|---|---|---|
| `CODENAME_SERVER` | `--server` | 관리 HTTPS 출처. `https://호스트[:포트]`만 받고 경로·쿼리·사용자 정보는 거부한다 |
| `CODENAME_TOKEN` | 없음 | 자격. 이 값을 쓰면 `CODENAME_SERVER`가 실제 연결 출처와 같아야 한다 |
| `CODENAME_ORG`, `CODENAME_PROJECT`, `CODENAME_ENVIRONMENT` | `--org`, `--project`, `--environment` | 기본 조직·프로젝트·환경 UUID. 명령의 `--org-id` 같은 플래그와 위치 인자가 더 우선한다 |
| `CODENAME_CONTEXT` | `--context` | 저장 컨텍스트 이름 |
| `CODENAME_OUTPUT` | `-o`, `--output` | 출력 형식 `table`(기본), `json`, `yaml`, `ndjson` |
| `CODENAME_NONINTERACTIVE=1` | `--non-interactive` | 확인 프롬프트를 쓰지 않는다 |
| `CODENAME_CA_FILE` | 없음 | 사설 CA PEM의 절대 경로. `CODENAME_SERVER`와 함께 지정한다 |
| `LC_ALL`, `LC_MESSAGES`, `LANG` | `--lang` | `ko`로 시작하면 한국어, 그 밖에는 영어 메시지 |

`CODENAME_TOKEN`은 CI 비밀 저장소처럼 보호된 환경에서 주입하며, 아래 예제 세션에는 이미 들어 있다.
출처나 조직이 저장 컨텍스트·자격과 어긋나면 네트워크 호출 전에 `E-CLI-001`(종료 2)로 끝난다.

```console
$ export CODENAME_SERVER=https://manage.codename.example
$ export CODENAME_ORG=00000000-0000-4000-8000-000000000001
$ export CODENAME_PROJECT=00000000-0000-4000-8000-000000000002
$ export CODENAME_ENVIRONMENT=00000000-0000-4000-8000-000000000003
$ export LANG=ko_KR.UTF-8
```

### 저장 컨텍스트

사용자 설정 디렉터리의 `codename/contexts.json`(Linux 기본값 `~/.config/codename/contexts.json`)에 컨텍스트 이름별로 `server`, `organization`, `project`, `environment`, `output`, `credentialRef`, `caFile`을 둔다.
파일은 소유자 전용(0600)이어야 하고 디렉터리는 그룹·다른 사용자가 쓸 수 없어야 한다.
`codename context list`, `codename context show`, `codename context use <이름>`으로 확인하고 전환한다.
`codename context credential set`은 `credentialRef`가 있는 선택 컨텍스트에 대해, 그 `server`·`organization`과 같은 `CODENAME_SERVER`·`CODENAME_ORG`에서 `CODENAME_TOKEN`을 OS 키링에 저장한다. 그 뒤 이 컨텍스트는 환경 변수 없이 키링 자격을 쓴다.

관리 API에 연결하기 전에 설정을 확인하려면 [로컬 진단과 지원 번들](local-diagnostics.md)의 `codename doctor`와 `codename support-bundle`을 사용한다.

### 자주 쓰는 범위 저장

키링에 사람 세션을 저장한 후 `codename context set-scope --org-name default --project-name storefront --environment-name production`으로 기본 범위를 정한다. `codename context show`로 결과를 확인한다. 단계마다 정확한 이름 또는 `--org`, `--project`, `--environment`의 UUID 중 하나만 쓴다. CLI가 각 상위 범위에서 대상을 하나로 확인해야 저장한다.

- `--environment-name staging`만 주면 저장된 조직과 프로젝트를 다시 확인한다. `--project-name storefront`만 주면 이전 환경이 지워지고, `--org-name default`만 주면 프로젝트와 환경이 모두 지워진다.
- `CODENAME_TOKEN`과 선택에 충돌하는 범위 환경 변수는 해제한다. 이미 선택한 조직을 바꾸려면 별도 컨텍스트로 로그인한다.
- 조직 없이 로그인한 경우 새 조직 UUID를 `defaultOrganization`에 기록해 기존 키링 계정을 유지한다. 이 필드를 모르는 예전 CLI와 같은 설정 파일을 공유하지 않는다.

## 관리 접속 확인

`codename status`는 `GET /api/v1/access`로 관리 접속 프로필, 공개 여부, 수신 주소·포트, 관리 TLS 종단, 관리자 MFA와 로그인 속도 제한 상태를 조회한다.
응답의 `publicExposure`가 `true`면 stderr에 공개 경고를 쓴다.
앱 상태는 `codename app status`, 사람 세션은 `codename auth status`로 조회한다.

```console
$ codename status 2>&1
경고: 관리 엔드포인트가 공개되어 있습니다.
- 계정 전체 추측 상한은 예약한 Argon2id 1칸의 처리량이다. 관리자 TOTP 필수(공개 노출의 전제)가 이 상한을 받친다.
- 공격 중 소유자의 로그인 성공은 12번 중 0번으로 측정됐다. 몰아치기가 이어지는 동안 소유자가 공개 경로로 들어오지 못할 수 있다.
- /64를 함께 쓰는 망의 사용자는 같은 한도를 나눈다. /53 이상을 가진 공격자는 출처 키를 바꿔 가며 시도할 수 있다.
- 기존 응답 시간 차는 남는다. 프록시 뒤에서는 여러 사용자가 한 출처로 보여 한도를 나눈다.
필드                        값
accessProfile             public
adminMfaConfigured        true
isolationProfile          standard
listenAddresses           ["203.0.113.10"]
listenPorts               [443,80]
loginRateLimitEnabled     true
managementOrigin          https://manage.codename.example
managementTlsTermination  local
publicExposure            true
```

## 출력 형식

- `table`: 객체는 `필드`·`값` 두 열, 목록은 `이름`·`ID`·`상태` 열로 쓴다. 중첩 값은 JSON으로 적는다.
- `json`: 응답 객체 하나를 키 순서대로 한 줄에 쓴다. 구조는 OpenAPI 응답 스키마와 같다.
- `yaml`: JSON과 같은 구조를 YAML로 쓴다.
- `ndjson`: `app logs`와 `operation wait` 전용이다. 다른 API 명령에서는 `E-CLI-001`(종료 2)이다.

자동화는 표의 열이나 번역 문구 대신 JSON 필드와 종료 코드로 분기한다.
응답에 자격 문자열이 섞여 있으면 출력하지 않고 `E-PLATFORM-001`(종료 9)로 끝난다.

```console
$ codename org list
이름      ID                                    상태
studio  00000000-0000-4000-8000-000000000001  Ready
$ codename org list -o json
{"items":[{"apiVersion":"codename.example/v1alpha1","kind":"Organization","metadata":{"createdAt":"2026-12-03T00:00:00Z","generation":1,"name":"studio","resourceVersion":"rv-1","uid":"00000000-0000-4000-8000-000000000001","updatedAt":"2026-12-03T00:00:00Z"},"spec":{},"status":{"conditions":[],"observedGeneration":1,"phase":"Ready"}}]}
```

## 계획 검토와 적용

변경 명령은 먼저 `ChangePlan`을 만든다. `codename plan show`로 차이·위험·digest를 검토하고, `status.digest`를 복사해 `codename plan apply "$PLAN" --plan-digest "$DIGEST"`로 적용한다. CLI가 요청에 필요한 큰따옴표를 붙인다. 기존 `--if-match`에는 큰따옴표를 포함한 값을 넘기며 두 옵션은 함께 쓸 수 없다.
적용 직전에 계획을 다시 조회해 digest가 다르면 적용 요청 없이 `E-PLAN-001`(종료 5)로 끝난다.

```console
$ codename plan show 00000000-0000-4000-8000-000000000041
필드          값
apiVersion  codename.example/v1alpha1
kind        ChangePlan
metadata    {"createdAt":"2026-12-03T00:00:00Z","environment":"00000000-0000-4000-8000-000000000003","generation":1,"name":"deploy-web","org":"00000000-0000-4000-8000-000000000001","project":"00000000-0000-4000-8000-000000000002","resourceVersion":"rv-1","uid":"00000000-0000-4000-8000-000000000041","updatedAt":"2026-12-03T00:00:00Z"}
spec        {"subjectRef":{"kind":"Application","uid":"00000000-0000-4000-8000-000000000042"}}
status      {"baseGeneration":7,"conditions":[],"diff":[],"digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","expiresAt":"2026-12-03T00:15:00Z","impact":"rolling","irreversible":false,"observedGeneration":1,"phase":"Ready","requiredApprovals":[],"risk":"change"}
$ codename plan apply 00000000-0000-4000-8000-000000000041 --plan-digest sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --yes --no-wait 2>&1
변경 계획 검토 00000000-0000-4000-8000-000000000041 sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
관리 출처 https://manage.codename.example
조직 00000000-0000-4000-8000-000000000001
프로젝트 00000000-0000-4000-8000-000000000002
환경 00000000-0000-4000-8000-000000000003
대상 Application 00000000-0000-4000-8000-000000000042
필드          값
apiVersion  codename.example/v1alpha1
kind        Operation
metadata    {"createdAt":"2026-12-03T00:00:00Z","environment":"00000000-0000-4000-8000-000000000003","generation":1,"name":"deploy-web","org":"00000000-0000-4000-8000-000000000001","project":"00000000-0000-4000-8000-000000000002","resourceVersion":"rv-1","uid":"00000000-0000-4000-8000-000000000044","updatedAt":"2026-12-03T00:00:00Z"}
spec        {"planRef":"00000000-0000-4000-8000-000000000041","subjectRef":{"kind":"Application","uid":"00000000-0000-4000-8000-000000000042"},"type":"deploy"}
status      {"conditions":[],"observedGeneration":0,"phase":"Queued"}
```

- `--wait`(기본)는 작업이 끝날 때까지 기다리고 최종 `Operation`을 출력한다. `--no-wait`는 접수된 `Operation`을 바로 출력한다.
- `--timeout`(기본 10분)을 넘기면 `E-CLI-002`(종료 6)와 작업 ID를 남긴다. `codename operation wait <작업 ID>`로 이어서 추적한다.
- 기본 `table` 출력에서는 기다리는 동안 stderr에 진행 줄을 남긴다. 대기를 시작할 때 작업 ID와 이어서 추적하는 명령 한 줄을, 이후 진행 기록마다 경과 시간(`MM:SS`)·단계(`Build step 2`)를 한 줄씩 쓴다. 같은 단계가 반복되면 한 줄로 합치고 건너뛴 기록이 있으면 그 사실을 알린다. 색상 코드나 덧쓰기는 없고 stdout과 종료 코드는 그대로다. `-o json`·`-o yaml`은 stderr도 조용하다.
- `operation wait -o ndjson`은 진행 기록을 한 줄씩 출력한다. `-o json`과 `-o yaml`은 성공 시 최종 작업 한 건을 출력한다. 보류 이벤트가 오면 작업을 다시 조회해 현재 상태를 확인한다.
- `Failed`에 등록된 오류 코드가 있으면 그 코드의 종료 값을 사용한다. 예를 들어 `E-BUILD-001`·`E-RUN-002`는 종료 1이다. 코드가 없거나 알 수 없으면 종료 8이며 JSON·YAML은 받은 작업을 그대로 출력한다.
- `PartiallyApplied`·`Held`는 `E-WORK-002`, `Cancelled`는 `E-WORK-003`으로 종료한다(종료 8).
- 다른 사람의 승인이 필요한 계획은 `status.phase`가 `AwaitingApproval`이고 `requiredApprovals`에 `person`이 있다. 사람이 만든 보류 해소의 `skip`·`rollback`도 여기에 해당한다. 이 계획에는 MFA를 묻지 않고 적용 요청도 보내지 않는다. 계획을 만드는 명령은 계획을 출력하고 `plan apply`는 `E-APPROVAL-001`을 출력한다. 두 경우 모두 종료 7이며, stderr에 계획 ID·필요한 승인 인원·재개 명령을 남긴다. 요청자는 계획 ID와 차이·위험을 공유하고, 승인자는 `codename approval list`와 `codename approval show "$APPROVAL"`에서 ID와 계획 다이제스트를 대조한다. 승인 뒤에는 원래 요청자가 다시 확인하고 `codename plan apply "$PLAN" --plan-digest "$DIGEST" --approval-ref "$APPROVAL"`로 같은 계획을 적용한다. [승인 절차](automation.md#승인이-필요한-자동화)를 참고한다.

### 보류된 배포 복구

사람 세션에서 `codename operation show "$OP"`로 보류 이유와 이미 적용된 결과, 현재 `metadata.generation`을 확인한다. 화면에 제시된 선택지에서 `RESOLUTION`을 고르고, 기밀을 제외한 판단 근거를 `REASON`에 지정한다. `GEN`에 조회한 세대를 넣어 `codename operation resolve-held "$OP" --base-generation "$GEN" --resolution "$RESOLUTION" --reason "$REASON" --dry-run`으로 계획을 만든다.

정책 변경으로 보류됐으면 `retry`를 쓸 수 없다. `rollback`에는 대상 릴리스가 필요하다. `skip`과 `rollback`은 다른 사람의 승인이 필요하며 모든 복구 계획은 적용 시 MFA를 요구한다. `cp-history-regressed`는 설치 호스트에서 이력을 복구해야 한다. 상태가 바뀌면 먼저 다시 조회한다.

### 잔여 후보 회수 이력

배포 중 실패한 후보가 남으면 다음 롤아웃이 같은 대상에 새 후보를 준비하기 전에 회수를 시도한다. **회수를 시도한 작업**의 ID로 조회한다.

한국어 표는 `codename operation show --operation-id "$OPERATION_ID" --lang ko`로, 원본 기록은 `codename operation show --operation-id "$OPERATION_ID" -o json`으로 확인한다.

표의 `잔여 후보 회수` 행에서 `step`은 회수 단계 번호, `attempt`는 해당 단계의 시도 번호다. `revision`과 `ordinal`은 후보 리비전과 재시작 순번, `operation`은 **후보를 만든 이전 작업**이다. Docker의 순번은 0부터 시작한다. Kubernetes는 리비전으로 식별하므로 순번 자리에 `n/a`를 표시한다. 이전 기록으로 생성 작업을 특정할 수 없으면 `unknown`으로 표시한다.

| `result` | 의미 |
| --- | --- |
| `Pending` · `Reissuing` | 결과를 기다리거나 첫 거절 뒤 같은 단계를 한 번 더 발급하는 중이다. |
| `Succeeded` | 후보를 회수했다. 이후 새 배포가 실패해도 이 결과는 유지된다. |
| `Failed` · `Rejected` | 실패 코드로 완료됐거나 두 번째 시도도 거절됐다. 후보를 남기고 이 작업에서는 더 발급하지 않는다. |
| `Skipped` | 서명 근거를 확인할 수 없어 회수 명령을 보내지 않았다. |
| `Unknown` | 결과를 확정할 수 없다. 결과 불명만으로 자동 재발행하지 않는다. |

작업 상세의 JSON·YAML과 MCP `operation_show`는 `status.conditions`의 `CandidateReclaimed` 조건에 이력을 담는다. 자동화에서는 `reason`을 확인한다. 단일 결과는 `ReclaimSucceeded`처럼 `Reclaim` 뒤에 결과가 붙는다. 조건 수가 64개를 넘을 때는 여러 단계를 한 메시지에 묶고, 서로 다른 결과가 섞이면 `ReclaimMixed`로 표시한다. 메시지당 1,024자 한도까지 채워도 남은 단계가 있으면 마지막 조건은 `ReclaimHistoryTruncated`이고 `+N more`로 생략 건수를 알린다. `operation wait -o ndjson`은 진행 기록만 출력한다. 앱 상세의 `RetainedInstances`는 현재 남은 후보만 보여 주며 모두 회수되면 사라진다.

**검증 범위** · [PostgreSQL 통합 시험](../test/integration/postgres/reclaim_recovery_test.go)에서 Docker와 Kubernetes 모두 서명된 첫 거절 뒤 한 번만 재발행하고 두 번째 거절로 정리가 끝났다. 완료·결과 불명 뒤에는 재발행되지 않았고, 지난 영수증을 다시 받아도 이전 작업 이력이 유지됐다. REST 상세와 CLI 표·JSON, MCP 조회에서 회수 결과를 대조했다. 실제 API·워커·서명기·노드 저널을 사용하고 런타임의 실행 결과는 시험에서 지정했다. 실제 컨테이너와 클러스터에서의 장애 재현, 잘린 이력의 전건 조회는 이 시험 범위에 포함되지 않는다.

### 실행 중인 앱의 복제 수 변경

`codename app scale`은 대상 배치의 `placementRef`, 현재 앱의 `baseGeneration`, 원하는 총 복제 수 `replicas`로 변경을 계획한다. 서버 고정이나 볼륨 연결이 없는 `replicated` 서비스에 적용한다. 일반 증설·축소에는 현재와 다른 양수를 지정한다. 정지·재개는 [Docker 앱 정지와 재개](design/rulings/docker-stop-resume.md)를 따른다. Docker 축소 작업에서 제거가 실패해 `PartiallyApplied`로 끝났다면 최신 앱 세대와 같은 목표 복제 수로 다시 계획할 수 있다. 이미 제거한 슬롯은 건너뛴다.

| 런타임 | 지원 범위 | 적용 조건 |
|---|---|---|
| Docker | 1~32개로 증설 또는 축소 | 증설은 기존 호스트를 유지하고 새 복제본마다 사용 가능한 별도 호스트가 필요하다. 축소는 번호가 큰 복제본부터 에지 라우트에서 먼저 빼고 연결을 드레인한 뒤 정지·제거하며, 남는 복제본은 옮기지 않는다. 복제본이 있는 호스트가 하나라도 준비되지 않았으면 거절한다. 라우트와 DB 연결이 없는 단일 서비스·단일 배치는 정지 조건을 충족하면 0개로 줄일 수 있다. 축소한 호스트에 같은 리비전으로 곧바로 다시 증설하면 에이전트가 `E-AGENT-003`으로 거절할 수 있다. 새 리비전을 배포하거나 앱을 재시작한 뒤 증설한다. |
| Kubernetes | 1~100개로 증설 또는 축소 | 복제 수 변경을 지원하는 커넥터 하나가 연결돼 있어야 한다. 현재 리비전이 비밀을 참조하면 요청을 거절한다. |

지원하지 않는 변경은 희망 상태를 저장하기 전에 거절한다. 요청이 접수된 뒤에는 반환된 작업 ID로 `codename operation wait`를 실행해 배포 결과를 확인한다.

## 비대화식 사용

외부 CI에서 이미지를 배포할 때는 [OCI 이미지 승인 절차](oci-approval.md)에 따라 `artifact keygen`과 `artifact sign`으로 승인 파일을 준비한다. 이 두 명령은 로그인 없이 로컬에서 실행하며, 레지스트리 확인과 `artifact submit`은 관리 API에 연결한다.

- 비대화식 CLI는 `--from-stdin`, `--step-up-stdin`, `--totp-stdin` 또는 명령의 별도 입력 플래그로 지정한 경우에만 stdin을 읽는다.
- 일반 계획은 TTY에서 확인하거나 `--yes`를 사용한다. 파괴적 계획은 서버가 계획에 결속한 대상 이름과 정확히 일치해야 한다. 비대화식에서는 `--confirm <대상 이름>`을 사용한다.
- 동작별 MFA가 필요한 적용은 `E-AUTH-003`(종료 3)으로 끝난다. 일회 MFA 증거(43자)가 있으면 `--step-up-stdin`으로 stdin에서 넘긴다.
- 스크립트에는 `--non-interactive` 또는 `CODENAME_NONINTERACTIVE=1`을 붙이고 `-o json`으로 결과를 읽는다.

```console
$ codename plan apply 00000000-0000-4000-8000-000000000041 --plan-digest sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --non-interactive -o json; echo $?
{"code":"E-CLI-001","detail":"필수 입력이 누락되었습니다 (--yes / --confirm)","retryable":false,"title":"잘못된 플래그·충돌 컨텍스트·필수 확인 누락","type":"https://docs.codename.example/problems/E-CLI-001"}
2
```

## 로그 읽기

`codename app logs`(단축 `codename logs`)는 앱 로그를 읽는다. 앱 ID는 위치 인자로 주고 조직·프로젝트·환경은 위 환경 변수에서 가져온다.
`--service`, `--release-ref`, `--from`·`--until`(RFC 3339), `--limit`(1~1000), `--cursor`로 범위를 좁힌다.

- `-o json`·`yaml`·`table`은 `items`·`cursor`·`truncated`가 있는 한 페이지다. 다음 페이지는 `cursor` 값을 `--cursor`에 넣는다.
- `-o ndjson`이나 `--follow`는 한 줄에 레코드 하나인 NDJSON 스트림이다. `kind`는 `log`, `gap`, `progress`, `heartbeat`, `end` 중 하나다.
- 열린 스트림이 사용자당 8개(서버당 64개)를 넘으면 서버가 `429 E-AUTH-004`와 `Retry-After`로 거절한다. CLI는 스트림이 너무 많다는 안내와 `Retry-After` 초를 출력하고 종료 코드 1로 끝나며 자동으로 다시 열지 않는다. 다른 `logs --follow` 세션이나 브라우저 탭을 닫은 뒤 다시 실행한다.
- `--follow`는 서버의 건수 상한이나 연결 기한에 도달하면 마지막으로 출력한 레코드의 커서와 같은 조회 조건으로 이어서 읽는다. 연결 사이의 `limit`·`deadline` 종료 레코드는 출력하지 않는다.
- 재개 위치는 한 줄 전체를 출력한 `log`, `gap`, `progress`에서만 갱신한다. `heartbeat`와 `end`는 위치를 바꾸지 않는다. 사용자가 추적을 취소하면 종료 코드는 6이다. 자동화에서는 표준 출력의 NDJSON과 표준 오류의 진단을 분리해 받는다.
- `end`의 `reason`이 `revoked`면 `E-STREAM-002`(종료 3), `unavailable`이거나 레코드가 줄 중간에서 끊기면 `E-PLATFORM-002`(종료 9)다.
- 로그 본문은 앱이 쓴 비신뢰 텍스트이며 `untrusted: true`인 `entry` 블록에 담긴다.

```console
$ codename logs 00000000-0000-4000-8000-000000000042 --limit 2 -o ndjson
{"kind":"log","cursor":"c1","at":"2026-12-03T00:00:00Z","stream":"runtime","entry":{"untrusted":true,"source":"runtime","text":"listening on :8080","truncated":false}}
{"kind":"log","cursor":"c2","at":"2026-12-03T00:00:01Z","stream":"runtime","entry":{"untrusted":true,"source":"runtime","text":"GET /healthz 200","truncated":false}}
{"kind":"end","at":"2026-12-03T00:00:01Z","cursor":"c2","reason":"complete"}
```

## 셸 자동 완성과 버전 확인

`codename completion <shell>`은 자동 완성 스크립트를 표준 출력으로 씁니다. `bash`, `zsh`, `fish`, `powershell`을 지원합니다.
완성 대상은 명령, 하위 명령, 플래그와 `--output`·`--lang`의 고정 값뿐입니다. 탭을 누를 때 서버에 연결하거나 저장 컨텍스트와 자격을 읽지 않습니다.

- bash: `source <(codename completion bash)`를 실행하면 현재 셸에 적용됩니다. `~/.bashrc`에 넣으면 계속 적용됩니다.
- zsh: `codename completion zsh > "${fpath[1]}/_codename"`로 저장하면 새 셸부터 적용됩니다. `compinit`이 켜져 있어야 합니다.
- fish: `codename completion fish > ~/.config/fish/completions/codename.fish`로 저장합니다.

`codename version`은 클라이언트 빌드를 한 줄로 보여 줍니다. 네트워크 연결 없이 바이너리에 담긴 정보만 읽으며, 지원 요청에는 이 출력을 함께 보내 주십시오.
소스 트리에서 만든 빌드는 버전이 `devel`, 커밋을 알 수 없으면 `unknown`이고, 커밋에 변경이 있으면 `-dirty`가 붙습니다.
`-o json`·`-o yaml`은 `version`, `revision`, `goVersion`, `platform` 필드를 씁니다.

예를 들어 `codename version`은 `codename v0.1.0 (3f2a9c1d7b4e, go1.27.5, linux/amd64)`처럼 출력하고, `codename version -o json`은 `{"version":"v0.1.0","revision":"3f2a9c1d7b4e","goVersion":"go1.27.5","platform":"linux/amd64"}`처럼 출력합니다.

## 종료 코드

| 종료 | 뜻 | 대표 오류 코드 |
|---|---|---|
| 0 | 성공. `--no-wait`는 접수 성공 | |
| 1 | 요청 실패 | `E-REQ-006`, `E-AUTH-004` |
| 2 | 잘못된 명령·요청, 확인 누락 | `E-CLI-001`, `E-REQ-001` |
| 3 | 인증·권한 | `E-AUTH-001`, `E-AUTH-002`, `E-AUTH-003`, `E-STREAM-002` |
| 4 | 대상 없음 | `E-RES-001` |
| 5 | 충돌·전제 조건 실패 | `E-RES-002`, `E-PLAN-001` |
| 6 | 대기 시간 초과·중단 | `E-CLI-002` |
| 7 | 사람 승인 필요 | `E-APPROVAL-001` |
| 8 | 원격 작업 실패 | `E-WORK-002`, `E-WORK-003` |
| 9 | 서버·연결 실패 | `E-PLATFORM-001`, `E-PLATFORM-002` |
| 10 | `spec diff --exit-code`에서 차이 있음 | |

오류 코드와 종료 코드의 전체 대응은 [오류 레지스트리](../internal/platform/errcode/registry.go)가 정본이다.
`-o json`·`-o yaml`이면 오류를 Problem 객체로 stdout에 쓰고, `table`이면 stderr에 코드·원인·영향·해결(다음에 실행할 명령이나 조치)·문서 주소 카드와 요청 ID를, `ndjson`이면 `코드  설명  문서 주소` 한 줄을 쓴다.
MCP 도구의 같은 오류는 [MCP 오류 대응](mcp.md#오류-대응)을 본다.

```console
$ codename plan show 00000000-0000-4000-8000-000000000049 2>&1; echo $?
E-RES-001 존재하지 않거나 숨겨진 자원
원인 존재하지 않거나 숨겨진 자원
영향 명령이 완료되지 않았습니다
해결 선택한 환경의 목록에서 ID를 확인하세요. 없으면 소유자에게 대상과 조회 권한을 확인하세요
자세히 https://docs.codename.example/problems/E-RES-001
요청 00000000-0000-4000-8000-000000000005
4
```


## 사람 세션과 동작별 MFA

조직 관리자는 `member invite`로 조회할 프로젝트를 하나 지정하고 수신자는 `member accept`로 수락한다.
계정 등록, 비공개 코드 전달, 목록 확인과 회수는 [프로젝트 읽기 회원 초대와 회수](project-members.md)를 따른다.

- `auth login --from-stdin`은 `account`, `password`, `totp`를 담은 JSON을 읽는다. 로그인 세션은 선택한 컨텍스트의 키링에 보관한다.
- `approval approve`와 `approval deny`에는 검토한 계획의 `--plan-digest "$DIGEST"` 또는 큰따옴표를 포함한 `--if-match`를 넘긴다. CLI는 승인 ID와 계획 digest에 결속한 MFA를 요청한다.
- `token create`와 `token revoke`는 보낼 JSON 본문의 digest에 MFA를 결속한다. 발급한 토큰은 `--credential-file`로 새 비공개 파일에 저장한다.
- 등록 토큰은 `token create --kind enrollment --target-kind Server --target-id <서버 UUID> --roles workload --ttl 2m --credential-file <새 파일>`로 발급한다. 클러스터는 `--target-kind Cluster --roles cluster-connector`를 사용한다. 기본 유효 기간은 10분이며 1분부터 10분까지 지정할 수 있다. 발급 응답의 등록 URL과 CA 지문을 에이전트 설치에 사용한다.
- 비대화식 MFA는 JSON 본문을 `--request-file`로 지정하고 `--totp-stdin`으로 코드 한 줄을 넘긴다. 대화식에서는 CLI가 TTY로 코드를 묻는다.
- 사람의 `secret set`과 백업 계획에는 적용할 계획 digest에 결속한 MFA가 필요하다. 입력을 stdin으로 읽는 동안에도 CLI는 제어 TTY로 TOTP를 묻는다. TTY가 없는 경우 계획만 만든 뒤 `plan apply --totp-stdin`으로 적용한다.
- 별도 동작 증명은 `auth reauth --proof-file <경로> --from-stdin`에 `intent`와 `totp`를 담은 JSON을 넘긴다. `--step-up-file`로 읽은 증명 파일은 삭제한다.
