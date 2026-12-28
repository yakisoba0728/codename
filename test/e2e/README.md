# 종단 간 하네스

이 패키지는 출시 바이너리(`codename-server` 네 역할, `codename-agent`, `codename`)로 설치 하나를 띄우고 제품 REST로 요청하는 시험을 담는다. PostgreSQL과 DinD는 기존 통합 하네스(`internal/testkit`)를 쓴다. 파일은 `integration` 태그로 빌드되고, 배포 경로를 쓰는 시험은 `deploy` 태그가 더 붙는다. 실행은 `scripts/lab/suite.py`의 suite로 한다(`docs/ci.md`).

| suite | 시험 | 용도 |
|---|---|---|
| `e2e-stack` | `TestStackServesTheOwner`, `TestStackEnrollsANode`, `TestStackEnrollsABuilder`, 하네스 자체 단언 | 출시 전 스모크 |
| `e2e-traffic` | `TestE2E05` | 출시 전 스모크. 두 노드에 라우트 배포, 트래픽 중 노드 하나 단절과 복귀 |
| `e2e-cp`·`e2e-advisories`·`e2e-deploy`·`e2e-builder` | 보안 권고 회귀 | 출시 전 (`test/security/README.md`) |
| `e2e-web` | `TestWebUIBrowser` | 출시 전. 실제 브라우저로 본 웹 UI 보안(판정 web-ui-v02 R-6 5~7, 아래 [웹 UI 브라우저 시험](#웹-ui-브라우저-시험)) |
| `e2e-hello` | `TestRoutedHelloCLI` | 수동. 예제 이미지 두 개를 빌드하고 설치형 CLI 배포·교체·복귀 |
| `e2e-journeys` | 나머지 사용자 여정 | 수동. `--run`으로 하나씩 고른다 |

앞의 일곱 suite가 `e2e` 그룹이고 `make test-e2e`와 실환경 워크플로가 이 그룹을 돈다. `e2e-hello`와 `e2e-journeys`는 수동으로 실행한다.

시험 프로세스는 `go`로 픽스처(배포 이미지, 빌더 피어, 시험 바이너리)를 빌드한다. `internal/platform/execargv`는 경로의 모든 상위 디렉터리를 root나 현재 사용자만 쓸 수 있는 `go`만 실행하므로, 그룹 쓰기 권한이 있는 디렉터리의 Go 도구 체인을 `PATH`에 두면 스택이 `build codename-server: invalid executable policy`로 멈춘다.

## 전체 스택 픽스처

`stack_test.go`의 `startFullStack(t)`는 설치 하나를 출시 바이너리로 띄운다. 런타임 셀을 다루는 시험은 이 픽스처 위에서 제품 REST로 요청한다. 통합 시험 패키지끼리는 서로 가져올 수 없으므로 픽스처와 그것을 쓰는 시험은 이 패키지에 둔다.

- `codename-server`, `codename-agent`, `codename`을 빌드하고, `codename-server`를 signer·worker·gateway·api 네 역할의 컨테이너로 실행한다(권한 없음). signer·worker·gateway는 서로 다른 UID로 돌고 `/etc/codename/<역할>/server.json`을 기본 경로에서 읽는다. API는 시험을 실행한 사용자의 UID로 돌아, 시험이 로컬 운영자처럼 API 전용 디렉터리의 초기화 소켓에 접근한다.
- 설치마다 루프백 주소 하나를 골라 관리 `:8443`, 노드 세션 `:7443`, 등록 `:7444` 리스너를 연다. 등록 주소의 포트가 고정이라 주소로 설치를 구분한다.
- 네 역할은 호스트 네트워크가 아니라 역할 네트워크에 있다(`rolenet_test.go`). 보유 컨테이너 `<접두사>-net`이 랩 네트워크에만 붙고, 역할은 `--network container:<접두사>-net`으로 그 네임스페이스를 함께 쓴다. 위 리스너는 그 네임스페이스 안의 루프백 주소다.
  - 시험 프로세스는 `run/net`의 Unix 소켓 중계로 API와 게이트웨이에 닿고, 역할은 같은 중계로 호스트의 PostgreSQL에 닿는다. 중계는 연결 전에 상태 바이트 하나(대상에 닿았는지)를 보낸다.
  - 중계의 네임스페이스 쪽은 시험 바이너리 자신(`TestStackNetworkPeer`)이다. CI의 `-race` 바이너리가 glibc를 쓰므로 고정 PostgreSQL 이미지에서 돌린다.
- 랩 네트워크(`lab_test.go`)는 공개 대역 192.52.193.0/24의 /29 하나를 쓰는 internal 브리지이고, 게이트웨이를 격리 모드(`com.docker.network.bridge.gateway_mode_ipv4=isolated`)로 둔다. 호스트에서 랩 IP로는 접속되지 않는다. 역할은 `--add-host`로 랩 이름을 받고 `SSL_CERT_FILE`로 랩 CA를 신뢰한다.
  - 스택마다 `checkLabEgress`가 역할 네트워크 안의 probe 컨테이너에서 확인한다: 랩 서비스와 TLS 검증 접속이 되고 랩 이름이 풀린다. 공개 주소, 랩 블록의 다른 /29, 호스트의 IPv4 주소로는 경로가 없고 공개 이름은 풀리지 않는다. 네 역할이 모두 그 네임스페이스에 있다.
- 설치 프로그램 몫은 설치 문서(`deploy/roles/README.md`)의 출시 명령으로 한다. 둘 다 설치 호스트의 root처럼 root 컨테이너에서 돌리고, 입력은 root 소유 파일로 둔다.
  - DB 준비: `codename-server install database`가 기반 역할, 역할별 로그인(`cn_<역할>_…`), River 스키마와 설치별 접근 정책, 이관을 만든다. 이관에는 고정 goose를 쓴다. 시험은 `CN_TEST_GOOSE`가 가리키는 goose(`scripts/lab/install-tool goose`)를 컨테이너의 기본 경로 `/usr/local/libexec/codename/goose`에 root 소유로 복사한다. 이 변수가 없으면 픽스처는 바로 실패한다. suite가 `goose` 픽스처로 이 변수를 넘긴다. `go test`를 직접 돌릴 때는 `CODENAME_TEST_POSTGRES` 등과 함께 직접 넘긴다.
  - 자격 디렉터리: 각 역할은 명령이 만든 `/etc/codename/db/initial/<역할>.dsn`을 읽는다. 스택의 `db/`를 모든 역할 컨테이너의 같은 경로에 읽기 전용으로 붙인다.
  - 설치 행, 작업 서명 신뢰 키, 설정 토큰: `codename-server init --access local`을 실행한다. 복구 DSN은 `db/initial/recovery.dsn`을 쓴다.
  - 그 뒤의 변경은 소유자 세션의 계획·적용 요청(`plan`, `apply`)으로만 한다. `admin` 연결은 관측에만 쓴다.
- 준비는 조건을 기다린다. signer는 두 소켓, worker는 DB 준비가 만든 자기 로그인의 세션, gateway는 두 리스너, API는 초기화 소켓과 관리 리스너다. 리스너는 중계를 거쳐 확인한다. 기다리는 동안 역할 프로세스가 끝나면 그 로그와 함께 바로 실패한다.
- `stopRole`·`restartRole`로 역할을 내렸다 올리고, `logs`로 역할 로그를 읽어 자격 노출을 확인한다. 끝나면 컨테이너와 임시 디렉터리를 지운다.
  - 스택의 컨테이너와 네트워크는 스택 라벨(`codename.example/e2e-stack`)과 러너의 실행 라벨(`codename.example/ir0-gate`, `CODENAME_IR0_GATE_ID`)을 단다. CI의 잔여 검사는 실행 라벨로 찾는다.
  - 제거는 Engine API로 한다. 엔진에 이미 없는 것은 제거된 것으로 보고, 그 밖의 제거 실패는 시험 실패다. 마지막에 `leftovers`가 스택 라벨로 남은 자원을 찾아 실패로 올리고 지운다.
- 노드는 DinD 데몬이다(`daemons`). `node_test.go`의 `enrollNode`는 제품 경로만 쓴다:
  1. 서버를 REST로 등록하고, 1회용 등록 토큰을 소유자 step-up으로 발급한다.
  2. 출시 `codename-agent enroll`이 토큰을 표준 입력으로 받아 등록하고, 지문을 출력한 뒤 기다린다.
  3. 소유자가 그 지문을 API가 보여 주는 지문과 대조한 뒤 승인한다. step-up의 `targetRef`는 등록 ID, `requestDigest`는 `trust.EnrollmentApprovalDigest`다.
  4. 에이전트는 인증서를 받은 뒤 노드의 Docker 엔진에서 게이트웨이와 세션을 맺는다. 픽스처는 첫 진행 체크포인트가 저장될 때까지 기다린다.
- 등록 명령의 형식은 `stackNode.enroll` 한 곳에만 둔다.
- 픽스처가 다룬 자격(설정 토큰, 등록 토큰, step-up 증명)은 `canary`로 모은다. `leakedCanaries`가 역할 로그, 에이전트 출력, 저장 행에서 이 자격을 찾는다. 관리 API의 모든 응답(거부 포함)은 `scanReply`가 본문과 헤더에서 이 자격과 소유자 자격을 찾는다. 자격을 발급하는 응답은 자기가 발급한 자격만 담을 수 있다.
- 밖에서 읽은 출력(응답 본문·경로, 역할 로그, 에이전트·명령 출력, 오류)은 `redact_test.go`의 `redacted`·`showOutput`을 거쳐서만 실패 메시지·로그·증거에 남는다.
  - 실행이 다룬 자격(`runSecrets`)은 `[종류 #번호]`로 바뀐다. 목록에 없는 출시 토큰, PEM 개인 키, age 식별자, DSN 암호는 꼴 이름으로 바뀐다.
  - root 명령의 출력은 크기만 남긴다(`withheld`).
  - 검출은 가리지 않은 원문으로 한다.
- 하위 시험이 픽스처 단계를 쓸 때는 `s.in(t)` 보기를 쓴다. 보기에서 난 실패는 그 하위 시험만 끝내고, 보기가 띄운 것은 그 하위 시험이 끝날 때 지운다. 카나리와 에이전트 실행 기록(`stackRecord`)은 스택과 보기가 함께 쓴다.
- 랩 객체 저장소(`labstorage_test.go`)는 고정 MinIO 이미지를 랩의 `s3` 주소에 TLS로 띄운다. 역할과 설치 호스트 root 명령은 역할 네트워크 네임스페이스에서 `https://s3.lab.example.test`로 닿고 랩 CA로 신뢰한다.
  - 버킷(`rc-bucket`, `rc-checkpoints`)과 사용자 준비, 객체 관측은 저장소 컨테이너 안의 `mc`로 한다.
  - 사용자 비밀 키는 파일에서 표준 입력으로만 넘긴다. 인자, 환경 변수, 엔진의 컨테이너 기록에 남지 않는다.
  - 데이터는 tmpfs에 두어 볼륨을 남기지 않는다.
- 백업 여정(`backupstack_test.go`의 `backupJourney`)은 백업 문서의 순서를 제품 경로로 따른다.
  1. 소유자가 REST로 프로젝트·환경을 만든다. 백업 자격(쓰기용·예비)과 런타임 비밀은 `secret-refs/value/plan`으로 봉인한다.
  2. 소유자가 목적지(접두사 `own`)를 만든다. 계획 적용은 CLI와 같다: 계획에 `ApplyStepUpRequired` 조건이 있으면 `applyChangePlan` step-up을 붙인다. `requestDigest`는 `ApplyDigest(계획 digest)`, `targetRef`는 계획 주체, 범위는 계획 메타데이터의 조직·프로젝트·환경이다.
  3. 설치 호스트 root가 명령 입력을 `/etc/codename/backup`에 둔다(디렉터리 root 0700, 파일 0400, passfile 0600). `codename-server checkpoint destination set`이 체크포인트 자격을 표준 입력으로 받는다. `verify`가 `checkpoint database=N remote=N`(두 값 같음)을 출력해야 한다. 워커가 그사이 체크포인트를 복제하면 2초 간격으로 세 번까지 다시 확인한다.
  4. 소유자가 목적지를 검증하고(`StorageAccess` True, `ReadWriteVerified`) 설치를 대상으로 하는 정책을 만든다.
  5. root가 `codename-server backup run`을 한 번 띄우고(소켓 `executor.create`) 소유자가 백업 계획을 적용한다. 실행기는 종료 0, 백업은 Succeeded여야 한다. 버킷의 객체는 모두 `own/` 아래에 있고 카나리와 평문 덤프 표지(`PGDMP`, `CREATE TABLE`, `CREATE SCHEMA`)가 없어야 한다. 체크포인트 객체는 `codename/<설치>/` 아래에 있어야 한다.
  6. root가 `codename-server backup verify`를 한 번 띄운다. 독립 읽기 자격, 오프라인 복구 식별자, 검증 공개 키, 리허설 DB, 빈 키 복원 디렉터리, 복구 키트를 준다. 소유자가 검증 계획을 적용하면 백업은 Verified이고 리허설 DB에 이 설치가 복원돼 있어야 한다.
  7. AI 토큰(여정 프로젝트 범위)과 인벤토리 PAT를 step-up으로 발급한다.
  - 리허설 DB는 같은 PostgreSQL 서버의 별도 DB(`cn_rehearsal_…`)다. PUBLIC 권한을 거두고 `codename_migrator`에 CREATE를 준다. 세션 로그인은 서버 관리자다. 설치의 `codename_migrator`에는 로그인이 이미 하나 있고, 제품의 사전 점검(`checkDatabaseMemberships`)은 기반 역할마다 로그인 하나만 허용한다. 리허설 전용 로그인을 만들면 그 점검에 걸린다. 시험이 끝나면 DB를 지운다.
  - 실행기는 고정 PostgreSQL 이미지에서 root(기본 권한, `no-new-privileges`)로 돌고, 작업 디렉터리 `/scratch`는 0700 tmpfs다.

`make test-suite SUITE=e2e-stack`은 스택 시험과 하네스 자체의 단언들을 실행한다.

- `TestStackServesTheOwner`: 네 역할이 DB 준비가 각자에게 만든 로그인으로 도는지, 소유자가 REST로 프로젝트를 만들 수 있는지, 역할 로그에 소유자 자격이 없는지 확인한다.
- `TestStackEnrollsANode`: 노드 하나가 제품 경로로 등록·승인되는지 확인한다. 인증서와 세션 설정, 에이전트 1·인증서 1인 발급 수, 세션 유지, 자격 비노출을 본다.
- `TestStackEnrollsABuilder`: 빌더 노드 하나가 같은 경로로 등록된다.

- `TestHarnessWithholdsCredentials`: 모조 자격을 심은 자식 시험을 네트워크 없는 별도 컨테이너에서 돌린다.
  - 보고 경로 9개는 실패해야 한다.
  - 자식의 출력과 관측 기록에 심은 값이 원문·hex·base64 어느 꼴로도 남지 않아야 한다.
  - 허용된 발급 응답은 통과해야 한다.
- `TestStackCleanupKeepsToItsRun`: 스택처럼 라벨을 단 컨테이너로 정리를 확인한다.
  - 정리는 자기 스택의 자원만 본다.
  - 실행 라벨이 어긋난 자원은 보고한다.
  - 실패한 제거와 이미 제거된 것을 구분한다.

## 여정 시험

여정 시험은 일반 `go test` 함수다. 각각 전체 스택을 새로 띄우므로 하나씩 실행한다.

```sh
python3 -I scripts/lab/suite.py e2e-journeys --run '^TestE2E09$'
make test-suite SUITE=e2e-journeys RUN='^TestE2E10$'
python3 -I scripts/lab/suite.py e2e-journeys --run '^TestE2E15$'
python3 -I scripts/lab/suite.py e2e-journeys --run '^TestE2E15DefaultWorkloadLogs$'
```

| 시험 | 여정 | 소요 시간 (실측) |
|---|---|---|
| `TestE2E02` | 등록 토큰 범위, 동시 등록 중 하나만 승인 | 약 65초 |
| `TestE2E03/GitHub` | 승인 브랜치 폴링과 push로 각 한 번 빌드·배포, 웹훅 재전송과 이후 조건부 폴링으로 중복 배포 없음 | |
| `TestE2E03/ExternalCI` | 범위 토큰으로 산출물 제출·재전송, 관리자가 승인한 digest와 제출 SHA를 태그가 바뀐 뒤에도 확인 | |
| `TestE2E06` | 빌더 권고와 레지스트리 GC가 서빙 중인 매니페스트를 보존 | 약 6분 |
| `TestE2E08DockerPostgresRestore` | 격리 PostgreSQL 덤프·복원 (호스트 PostgreSQL 18 `pg_dump`·`pg_restore` 필요) | 약 7초 |
| `TestE2E09` | 20 RPS 트래픽 중 롤아웃 10회, 실패 후보 폐기, 롤백 10회(QR-04·05) | 약 15분 |
| `TestE2E10` | 런타임 시크릿 전달 중 단절과 자동 재개, 파일·환경 변수 전달, 버전 교체와 폐기 | 약 4분 |
| `TestE2E14` | 살아 있는 에이전트가 있는 서버 제거 거부, 폐기 뒤 제거 | |
| `TestE2E15` | 두 조직 동시 배포 중 노드 단절, 64 KiB 스풀의 강제 유실과 재개, 보류 작업 취소 | 약 4분 |
| `TestE2E15DefaultWorkloadLogs` | 설정을 생략한 두 조직의 4 MiB 기본 스풀, 게이트웨이 단절과 재접속, 순서·유실 범위·조직 분리 | 약 4분 |
| `TestE2E23` | 만료된 노드 인증서의 복귀는 새 키 승인 필요 | |
| `TestE2E25DisablesStartedAIDeployment` | 진행 중인 AI 배포를 조직 AI 쓰기 중지로 멈춤 | 약 9분 |

E2E-09는 15분쯤 걸려 출시 스모크에서는 같은 라우트·에지 경로를 4분 안에 지나는 E2E-05를 쓴다.

E2E-03의 GitHub API는 격리된 랩에서 두 커밋과 각각의 트리, 조건부 응답을 제공한다. 빌더·레지스트리·에이전트는 실제로 실행한다. 외부 CI 시험에서는 로컬 발행자가 서로 다른 두 이미지를 같은 태그로 발행한다. 두 경로 모두 실제 GitHub 계정이나 외부 CI 서비스에 접속하지 않는다.

E2E-15의 기본값 시험은 세션과 런타임 설정에서 로그 용량을 모두 생략한다. 두 에이전트를 실행한 채 게이트웨이만 중단한다. 일반 출력은 유실 없이 보존하고, 큰 출력은 스냅샷이 2 MiB 가까이 찰 때까지 쌓는다. 재접속 뒤 두 조직의 표준 출력·표준 오류를 각각 조회해 줄 번호와 워커가 기록한 유실 구간을 대조하고 상대 조직의 로그 조회가 양방향으로 거부되는지 본다. [스풀 한도와 재개 방식](../../docs/workload-logs.md#재연결과-저장-한계)을 참고한다.

E2E-10은 첫 전달이 만료돼 보류된 동안 근거 없는 재시도 계획이 거절되는지 본다. 기존 큐 작업이 끝난 뒤 같은 노드를 다시 연결한다. 저널로 미수락이 입증되면 사람의 해제 없이 새 전달 단계의 완료를 거쳐 실행해야 한다. [N3](../../docs/design/rulings/n3-secret-delivery-held.md)의 사설 이미지 pull과 두 용도의 승인 재확인은 다음 시험으로 확인한다.

```sh
python3 -I scripts/lab/suite.py docker-r4 --run '^TestR4ProductPrivateImagePull$'
python3 -I scripts/lab/suite.py pg --run '^TestDocker(RuntimeSecret|RegistryPull)'
```

### CLI로 등록한 에지와 워크로드의 HTTPS 응답

```sh
python3 -I scripts/lab/suite.py e2e-traffic --run '^TestRoutedNodeCLI$'
```

관리 CLI로 두 서버를 등록하고 설치 명령이 출력한 지문을 승인한다. 설치된 에이전트의 첫 체크포인트를 기다린 뒤 환경별 배치 그룹, 레지스트리와 앱을 만들고 실제 레지스트리 세대를 사용해 이미지 승인을 준비한다. 이미지 제출과 배포 후 서명된 리비전·라우트의 실행 기록, 전용 HTTP 준비 경로 `/cli-ready`, 라우트 세대와 백엔드, TLS 응답의 인스턴스 이름을 실제 컨테이너와 대조한다. 랩은 호스트 이름, 인증서와 라우트 권한을 미리 준비한다. 공개 DNS와 ACME 발급은 별도로 검증한다. 기본 E2E-05는 그대로 유지한다.

### Hello 예제 교체와 CLI 복귀

Linux amd64에서 Docker Buildx와 containerd 이미지 저장소를 준비한 뒤 저장소 루트에서 실행한다.

```bash
python3 -I scripts/lab/suite.py e2e-hello
```

이 명령은 [예제 소스](../../docs/examples/hello/)에서 두 버전을 각각 임시 태그로 빌드하고 컨테이너 내부의 세 경로를 검사한다. 이미지를 저장한 뒤 실행마다 만든 태그를 지우고 랩에서 배포 시험을 시작한다. 기존 이미지 태그와 외부 레지스트리를 변경하지 않는다.

#### 이미 빌드한 예제를 그대로 검증할 때

[Hello 예제](../../docs/examples/hello/README.md)로 amd64 이미지 두 개를 준비한다. 아래 예시는 현재 Docker 엔진에서 검증한 `codename-demo/hello:v1`과 `:v2`를 사용한다. 이미지 저장소가 OCI 레이아웃(`index.json`과 `blobs/sha256`)을 출력해야 한다. 외부에서 받은 평가 패키지는 서명과 체크섬을 먼저 확인한 다음 압축된 Hello 아카이브를 새 전용 디렉터리에 풀어 같은 레이아웃을 쓸 수 있다.

```bash
set -euo pipefail
layout=$(mktemp -d)
docker image save codename-demo/hello:v1 codename-demo/hello:v2 | tar -xf - -C "$layout"
CN_E2E_HELLO_LAYOUT="$layout" python3 -I scripts/lab/suite.py e2e-traffic --run '^TestRoutedHelloCLI$'
```

두 매니페스트를 원래 다이제스트 그대로 랩 레지스트리에 게시하고 한 세대의 CI 키로 각각 승인한다. 동일한 설치형 에이전트와 라우트에서 첫 배포, 두 번째 배포, `release rollback hello --previous`를 수행한다. 각 단계에서 실제 Docker 컨테이너의 다이제스트와 리비전, CLI의 활성 리비전, HTTPS `/ready`와 `/version.txt`를 대조한다. 시험이 끝나면 직접 만든 임시 레이아웃을 정리한다.

### 두 Docker 호스트의 같은 URL과 단절 복구 (E2E-05)

```sh
export CN_E2E_ROLE_EVIDENCE_DIR="$(mktemp -d)"
python3 -I scripts/lab/suite.py e2e-traffic
```

1. 두 워크로드 에이전트가 서로 다른 DinD에서 승인한 같은 digest를 한 개씩 실행한다. 에지의 두 백엔드와 할당 상태를 확인하고 `https://runtime.e2e.example.test/`에 20회 요청한다. 응답의 인스턴스 이름을 각 엔진에서 읽은 컨테이너 호스트 이름과 대조해 두 복제본 모두 응답했는지 판정한다. 클라이언트는 랩 CA를 신뢰하고 이 호스트 이름을 TLS와 HTTP에 쓰며 시험 에지의 로컬 리스너에 직접 연결한다.
2. 시험이 만든 첫 번째 DinD만 일시 정지한다. 15초 안에 에지에 생존 호스트의 기존 주소만 남고, 30초 안에 이 인스턴스가 20회 연속 정상 응답해야 한다. 운영자는 할당 조회에서 목표 2개 중 서빙 1개와 제외된 대상을 확인한다. 생존 노드는 원래 인스턴스 하나를 유지한다.
3. 원래 호스트의 연결을 복구한다. 에지의 기존 두 주소와 할당의 서빙 2개, 두 엔진의 기존 컨테이너 ID를 확인한다. 같은 URL에 다시 20회 요청해 두 인스턴스의 응답을 확인한다. 주입·제외·안정·재개 시각과 구간별 응답은 `$CN_E2E_ROLE_EVIDENCE_DIR/e2e-05-traffic.json`에 남는다.

단일 에지와 원래 호스트가 복구되는 조건이다. 자동 재배치, 영구 손실 뒤 수동 이관, 실제 공인망과 인증서 발급은 이 판정에 포함하지 않는다.

### 배포 실패와 운영자 롤백 (E2E-09)

```sh
export CN_E2E_ROLE_EVIDENCE_DIR="$(mktemp -d)"
python3 -I scripts/lab/suite.py e2e-journeys --run '^TestE2E09$'
```

시험은 별도 계정 없이 로컬 레지스트리와 랩 CA, 제품 API·워커·서명자·게이트웨이, 워크로드·에지 에이전트와 Traefik을 쓴다. 알림은 외부 경로가 없는 랩 네트워크의 HTTPS 수신기에만 전달된다.

1. 초당 20건을 보내며 정상 리비전 10개를 차례로 배포한다. 새 컨테이너의 준비, 이전 리비전의 5초 드레인과 은퇴 영수증, 응답 인스턴스를 대조한다.
2. 준비 검사에 실패하는 이미지를 승인한다. 응답 유실을 가정해 같은 키로 적용을 반복하면 같은 작업이 반환된다. 별도 계획을 진행 중인 앱에 다시 적용하면 `409 E-RES-002`로 거절된다. 이때는 진행 중인 작업의 종결을 먼저 확인한다.
3. 작업이 `Failed`이고 `failureClass=user_health`이면 원래 서빙 인스턴스가 그대로인지, 실패 후보의 서명된 은퇴가 한 건이고 그 리비전의 정지 컨테이너까지 제거됐는지 확인한다. 기존 인스턴스가 계속 정상 응답하므로 먼저 잘못된 준비 포트나 시작 설정을 진단한다.
4. 운영자가 최신 앱 세대와 대상 배치, 이전 정상 리비전으로 롤백 계획을 검토하고 적용한다. 성공 후 대상의 실행 중 워크로드가 한 개이고 이전 digest의 인스턴스에서 연속 20건이 정상인지 확인한다. 같은 방식으로 총 10회 측정해 롤백 p95 60초 이내, 전체 요청 중 오류 0건을 확인한다. 원시 기록은 `e2e-09-traffic.json`이다.
5. [운영 알림](../../docs/operation-notifications.md)에서 일반 실패와 배포 실패를 함께 구독해도 배포 실패 사건 하나가 선택된다. 수신기는 첫 실패를 처리한 뒤 HTTP 503을 돌려준다. 워커가 재전송한 동일 `source`·`id`의 사건은 중복 처리하지 않고 204로 확인한다. 복구 사건은 첫 성공 롤백을 가리키며 이후 성공 때 반복되지 않는다. 전송 이력과 채널의 `lastDeliveryStatus`를 대조한다. `e2e-09-notifications.json`에는 수신한 사건, 응답 상태와 중복 여부를 기록한다.

위 연속 응답 조건은 새 인스턴스와 이전 인스턴스를 함께 실행할 수 있는 무상태 서비스에 적용한다. 같은 쓰기 볼륨을 쓰는 배타 서비스는 이전 컨테이너가 정지해 중단이 생길 수 있다. 별도 [수동 복구 시험](../../docs/design/rulings/docker-scale-down.md#제품-시험과-한계)에서 롤백 승인과 데이터 보존을 확인한다.

### 여정 공통 준비

`e2e-journeys`는 PostgreSQL·DinD·BuildKit 스위치를 켜고 goose를 준비한다. E2E-03·06의 전용 빌더가 호스트 Docker의 고정 BuildKit·DinD 이미지를 복사하므로 suite가 먼저 `scripts/lab/prepare-runner images buildkit docker`로 받아 둔다. 같은 태그만 있거나 다른 Docker 컨텍스트에 있는 이미지는 쓸 수 없다. 빌더를 쓰는 스택은 이미지가 없으면 PostgreSQL을 시작하기 전에 실패한다.

호스트 k3s·cert-manager·Pebble·참조 VM이 있어야 하던 여정은 지웠다. E2E-04(에지 ACME 발급과 k3s cert-manager 라우트), E2E-11(Docker·k3s 혼합 릴리스 중 커넥터 단절), E2E-29(1 GiB 평가 VM과 외부 관측기), 참조 VM 등록(`TestLocalCandidateVMEnrollment`)이다. k3s 라우트 발급과 혼합 릴리스의 구성요소는 `k3s-product`와 `mixed` suite가 계속 다룬다.

## RC 권고 바인딩

`TestCriticalAdvisories`(`advisory_*_test.go`)는 E2E·CH 시나리오에 속한 Critical 권고의 v0.1 CP 셀을 하위 시험 하나씩으로 재현한다(`make test-suite SUITE=e2e-cp`). 하위 시험 경로는 `TestCriticalAdvisories/<시나리오>/<권고>/v0.1_CP`다.

- 한 설치에 두 조직을 시드한다. 공격 조직의 관리자 MFA 세션, 프로젝트 범위 AI 토큰, 조회 PAT로 피해 조직의 자원과 범위 밖 자원을 겨냥한다.
- 하위 시험은 같은 요청 형태의 정상 대조를 먼저 통과시킨 뒤, 공격 형태마다 정확한 상태와 문제 코드를 단언한다. 다른 조직의 자원을 가리킨 요청은 없는 자원을 가리킨 쌍 요청과 같은 응답이어야 한다.
- 공격 전후로 다음이 그대로인지 확인한다.
  - 피해 조직의 조직 표 행
  - 공격 조직의 행 수. 거부도 기록되는 감사 행(`audit_events`)과, 거부된 요청까지 세는 AI 요청 계량(`rate_buckets`)은 뺀다
  - 설치 소유자·사용자·멤버십
- 하위 시험들은 AI 토큰 하나를 함께 쓴다. 분 단위 AI 요청 계량이 앞 하위 시험의 요청을 남기지 않도록, 하위 시험마다 정상 대조 전에 공격 조직의 `rate_buckets`를 비운다.
- 심은 비밀과 자격이 응답과 API 로그에 없는지도 확인한다.
- API 역할은 `codename-server`와 같은 진입점으로 시험 프로세스 안에서 돈다. PostgreSQL은 기존 통합 게이트를 쓴다(`CODENAME_TEST_POSTGRES=1`, `TESTCONTAINERS_RYUK_DISABLED=true`).
- API는 GitHub 웹훅 서명을 접수 때 워커의 검증 소켓으로 확인한다. 시험은 같은 시험 바이너리(`TestGitHubVerifyPeer`)를 핀 고정 PostgreSQL 이미지의 컨테이너에서 워커 UID로 띄운다. 피어는 공격 조직 훅의 비밀만 표준 입력으로 받고, 준비 줄을 낸 뒤 입력이 닫히면 검증 건수를 남기고 끝난다. 정상 대조는 그 비밀로 서명하고, 공격자가 고른 키로 서명한 전달은 403 `E-AUTH-002`여야 한다.
- 웹훅 수신기는 API 프로세스마다 한 피어에 16건의 버스트를 준다(R4V-004). E2E-03 사례는 제한기에 닿는 전달 10건을 하나씩 보낸다.
- E2E-25의 GHSA-xmmr-fhf3-cwwj는 열린 라우트 계획(`planRouteSet`)으로 확인한다. 정상 대조는 자기 앱으로 가는 라우트 계획(201)이다. 시드한 웹 서비스에는 라우트가 묶을 HTTP 포트 `http`를 둔다. 공격 형태와 기대 응답은 다음과 같다.
  - 피해 조직의 앱이나 배치 그룹을 가리킨 라우트: 없는 앱·그룹과 같은 404 `E-RES-001`
  - 피해 환경 경로의 라우트: 404 `E-RES-001`
  - 명령을 실은 서비스 이름: 422 `E-REQ-006`
  - 자기 라우트를 피해 조직 라우트의 호스트로 옮기는 계획: 422 `E-ROUTE-002`
  - 없는 세대를 기준으로 한 계획: 409 `E-PLAN-003`
- UI-12의 v0.1 CP 셀(관리 출처, SEC-REQ-012)은 관리 진입점에서 확인한다. 웹 콘솔의 렌더링은 v0.2 웹 셀이다. 모든 응답은 JSON 또는 NDJSON 형식에 `nosniff`, `default-src 'none'; frame-ancestors 'none'`이어야 한다. 관리 출처가 아닌 요청은 다른 사이트·`null`·다른 스킴이나 포트의 `Origin`, 다른 `Host`(DNS 리바인딩 포함)이고, 전달 헤더가 무엇을 주장하든 403 `E-AUTH-002`여야 한다.
  - GHSA-h52r-jxv9-9vhf(쓰기): 프로젝트 이름에 넣은 마크업은 저장 전에 422 `E-REQ-006`으로 거부되고, 관리 출처가 아닌 프로젝트 계획은 거부된다.
  - GHSA-652w-qv22-2r7c(스트림): 정상 대조는 관리 출처에서 연 자기 작업 스트림이다(`until`을 현재로 두어 `end` 기록으로 끝난다). 유효한 자격이 있어도 관리 출처가 아닌 작업 스트림과 로그 따라가기는 거부된다. 자격은 `Authorization` 헤더에서만 받으므로 주소의 `access_token`·`token`·`ticket`이나 쿠키로 보낸 토큰은 401 `E-AUTH-001`이다.
  - GHSA-mw6q-2hmg-mhxv(일회 증명): 정상 대조는 관리 출처에서 step-up 증명으로 발급한 자기 PAT이다. 관리 출처가 아니면 step-up 도전은 발급되지 않고 유효한 증명도 받지 않는다. 증명은 `Codename-Step-Up` 헤더에서만 받으므로 주소나 쿠키에 둔 증명은 필수 헤더가 없는 요청과 같은 400 `E-REQ-001`이다. 터미널 경로로 보낸 WebSocket 전환 요청은 404 `E-RES-001`이고 터미널·exec·attach 작업은 카탈로그에 없다.
  - 주소에 자격을 실은 요청은 주소의 자격 부분을 빼고 기록한다. 시험 로그에 자격을 남기지 않기 위해서다.
- 런타임 셀(워커·게이트웨이·서명기·에이전트 실행)은 이 시험에 바인딩하지 않는다.

`CN_RC_OBSERVATIONS=<파일>`을 주면 하위 시험별 요청·응답 관측을 JSON Lines로 남긴다.

### 런타임 셀

`TestRuntimeAdvisories`(`runtime_advisory_test.go`)는 v0.1 런타임 셀을 전체 스택 픽스처 위에서 재현한다. 하위 시험 경로 `TestRuntimeAdvisories/<시나리오>/<권고>/v0.1_런타임`이 `cases.json`의 `test` 값이다.

- 실행 태그: 런타임 셀은 `cases.json`에 `integration` 태그만으로 등록한다. RC 증거 수집은 (패키지, 태그) 묶음마다 시험 바이너리 하나를 10분 제한으로 돌리므로, 이렇게 하면 런타임 셀이 `TestCriticalAdvisories`(`e2e`, `integration`)와 다른 실행에 들어간다. 그래서 이 패키지의 파일은 `integration` 태그만으로 빌드된다.
- 설치 구성:
  - 자기 조직 노드 하나: 제품 경로로 등록하고 세션을 유지한다.
  - 피해 조직: v0.1에 조직을 만드는 REST가 없어, CP 하네스처럼 조직·서버·대상과 등록 토큰 행을 SQL로 쓴다. 그 노드는 출시 에이전트로 등록해 승인을 기다린다.
  - 공격 노드: 예비 DinD 데몬에서 등록을 시도한다.
- 사례마다 D-066 분류와 근거 한 줄을 로그에 남긴다. 지금 셀은 모두 (나) 공통 경계다.
- 하위 시험의 순서: 정상 대조 → 공격 → 거부 뒤 상태 비교.
  - 정상 대조 뒤와 공격 뒤에 자기 노드 세션이 살아 있어야 한다.
  - 거부 뒤 비교 대상: 세 노드의 엔진 상태, 노드 발급 수(에이전트·인증서·서명 의도·서명 봉투·영수증), 피해 조직 행, 설치 신원, 피해 노드의 등록 상태.
  - 역할 로그, 에이전트 출력, 저장 행에 카나리가 없어야 한다.
- E2E-25가 E2E-02와 같이 거는 권고(v2pj, 3w2c, wg8x)는 E2E-02 사례를 E2E-25 묶음에서 다시 실행한다. CP 하네스가 두 묶음에 같은 공격을 쓰는 것과 같다.
- E2E-13(`backup_runtime_test.go`)은 맨 마지막에 돈다. 묶음을 시작할 때 한 번 피해 조직의 백업 자산을 시드하고 백업 여정을 돌린다(`prepareBackups`). 저장소, 실행기, 리허설 DB는 묶음이 끝날 때 지운다.
  - 피해 조직의 백업 자산: v0.1은 설치 소유 조직만 백업을 설정·실행하므로(`requireBackupOwner`) REST로 만들 수 없다. CP 하네스처럼 SQL로 쓴다. 프로젝트·환경·볼륨 청구, 백업 자격과 봉인 페이로드(카나리), 랩 저장소의 목적지(접두사 `victim`), 정책, 백업을 실행한 계획·작업, Succeeded 백업이다. 공격 대상으로만 쓴다.
  - v0.1에는 자기 볼륨이나 앱이 없다. 그래서 CP 셀이 자기 볼륨·앱을 대상으로 거는 거부를 자기 노드의 서버(w223)와 여정의 환경(vm5p)으로 건다.
  - AI의 작업 스트림 거부는 프로젝트 밖 환경을 만든 작업과 조직 수준의 백업 작업으로 본다.
  - 거부 뒤 비교에 랩 저장소가 더해진다. `rc-bucket`은 객체가 etag까지 그대로이고 새 객체가 없어야 한다. `rc-checkpoints`는 기존 객체의 etag가 그대로여야 한다. 워커가 체크포인트를 더할 수 있으므로 추가는 허용한다.
  - 시간: 여정의 step-up은 9번(비밀 3, 목적지, 정책, 백업, 검증, 토큰 2)이다. TOTP 창은 30초마다 하나씩 열리므로 여정에 몇 분이 든다. 전체 실행은 증거 수집의 10분 제한 안에 들어야 한다.

## 웹 UI 브라우저 시험

`TestWebUIBrowser`(`webui_browser_test.go`)는 실제 headless Chrome으로 관리 출처의 웹 UI를 연다(`make test-suite SUITE=e2e-web`). API 역할은 `RC 권고 바인딩`과 같이 시험 프로세스 안에서 PostgreSQL 위에 돌고, 커밋된 내장 번들을 관리 리스너로 서빙한다. 브라우저는 화면에서 계정·비밀번호·TOTP(뒤의 로그인은 복구 코드)로 로그인한다. 요소는 접근성 역할과 이름, 그리고 `web/src/i18n`의 영어 문구로 찾는다. CSS 구조에는 기대지 않는다. 노출 표시기만 그 구성 요소가 시험용으로 남긴 `exposure` 클래스와 `data-public`으로 찾는다.

- 적대적 값을 넣는다.
  - 앱 로그 줄(`logs.safe_text`)과 같은 작업의 로그
  - 서버 라벨의 키와 값
  - 두 앱의 소스 Git URL과 이미지
- 값은 스크립트·이벤트 처리기·`srcdoc`·`javascript:`·외부 이미지와 스타일시트·템플릿 식이다. 실행되면 페이지 카나리 `__codenameCanary`를 부르고, 요소가 되면 `data-canary`가 붙는다.
- 화면마다(프로젝트, 환경, 앱 둘, 서버, 로그, 작업) 다음을 확인한다.
  - 값이 글자로 보인다.
  - 카나리 호출, CSP·Trusted Types 위반, 예외가 0건이다.
  - 값이 만든 요소가 없다.
  - 관리 출처의 `/`·`/assets/`·`/api/` 밖으로 나간 요청이 없다.
- `https://localhost:<포트>`(다른 사이트)와 `https://127.0.0.1:<다른 포트>`(같은 사이트의 다른 출처) 공격 페이지를 피해자의 브라우저에서 연다.
  - 공격 페이지는 다음을 시도한다.
    - 로그아웃·프로젝트 계획 POST(단순 요청·`no-cors`·`text/plain`·preflight 요청, 폼 POST)
    - JSON 읽기
    - `getAppLogs` 따라가기와 `streamOperation` NDJSON 읽기
    - 관리 화면 프레임
  - 공격 페이지가 읽은 바이트, 성공한 API 응답, 열린 프레임은 0건이어야 한다.
  - 같은 사이트 공격에는 쿠키가 실려 가고, 서버가 거부해야 한다.
  - 프로젝트·계획·작업·살아 있는 세션 수가 그대로여야 한다.
- 다음 쿠키 요청은 거부된다.
  - CSRF 토큰 없이 보낸 로그아웃
  - 다른 CSRF 토큰으로 보낸 로그아웃
  - 쿠키와 Bearer를 함께 보낸 요청
  - 세션 쿠키 두 개를 보낸 요청(브라우저는 같은 이름의 `__Host-` 쿠키를 하나만 두므로 HTTP로 보낸다)
- `index.html`을 세 번 받는다. 매번 nonce가 새롭고, 로드된 스크립트의 nonce와 같으며, R-2 헤더가 모두 붙는다. SC-11(`#/setup`)은 API를 한 번도 부르지 않는다.
- 로그 화면에서 따라가기를 켠 뒤 다른 탭에서 로그아웃하면, 열린 NDJSON 스트림이 `revoked`로 끝나고 화면이 그 이유를 보인다.
- SEC-REQ-028을 다음으로 확인한다.
  - API 역할을 띄우면 이 프로세스의 TCP 리스너가 관리 주소(루프백) 하나만 는다. 그 주소는 `getAccess`의 `listenAddresses`·`listenPorts`와 같다. 초기화 소켓은 웹 UI를 서빙하지 않는다.
  - 노출 표시기는 같은 세션의 `getAccess().publicExposure`와 같다(`local`, `public` 둘 다). 공개 프로필의 로그인 MFA 단계는 경고를 보인다.
  - 관리 출처를 다른 포트로 옮기면, 저장소에 살아 있는 이전 쿠키 세션도 새 출처에서 401 `E-AUTH-001`이다. 다시 로그인하면 된다.
  - 출처 변경 절차(세션 무효화·패스키 재등록)는 아직 제품에 없다. 그래서 시험은 설치 행을 직접 바꾸고 쿠키의 출처 결속만 본다.

브라우저는 `CODENAME_TEST_BROWSER`가 가리키는 Chrome·Chromium 실행 파일이다. 변수가 없으면 시험은 건너뛴다. suite의 `browser` 픽스처는 GitHub Ubuntu 러너에 깔린 `/opt/google/chrome/chrome`을 쓴다. 시험 중에는 아무것도 내려받지 않는다. `internal/platform/execargv`가 실행하므로 다음 조건을 지킨다.

- 셸 스크립트인 `google-chrome` 래퍼가 아니라 실제 실행 파일을 가리킨다.
- 상위 디렉터리를 root나 현재 사용자만 쓸 수 있어야 한다.

Playwright가 받은 브라우저처럼 그룹 쓰기 디렉터리에 있으면 `chmod -R go-w`한 복사본을 쓴다. 브라우저는 DevTools 프로토콜을 파이프(`--remote-debugging-pipe`)로 몰고, 포트를 열지 않는다. 구동기는 표준 라이브러리만 쓴 `internal/testkit/browser`다.

PR마다 도는 브라우저 스모크는 `internal/cp/rest`의 `TestWebUIBrowserSmoke`다. 같은 관리 라우트와 내장 번들을 메모리 세션 저장소로 띄우고 CI `browser` 잡이 돌린다(`docs/ci.md`).

```sh
CODENAME_TEST_BROWSER=/opt/google/chrome/chrome make test-suite SUITE=e2e-web
CODENAME_TEST_BROWSER=/opt/google/chrome/chrome go test -tags=integration -count=1 -run '^TestWebUIBrowserSmoke$' ./internal/cp/rest
```

## 성능 타깃

| 타깃 | 관측 및 합격선 |
|---|---|
| `make test-perf-edge` | Traefik HTTPS에서 20 RPS·전환 10회·오류 0. 라우트 게시부터 이전 응답이 끝날 때까지와 드레인 종료 시각을 기록한다. 명시적 라우트 복귀 10회 p95 ≤ 60초, 실제 Traefik 백엔드 제외 ≤ 15초, 정상 응답 ≤ 30초 |
| `make test-perf-dind` | 독립 DinD 두 노드에서 배치·전환·드레인 10회, 20 RPS 오류 0, 이전 정상 digest 복귀 ≤ 60초 |
| `make test-perf-cp` | A는 역할 준비 후 2초, B·C는 사용 묶음의 마지막 응답 후 10초·200초에 시작한다. 각 구간에서 같은 300ms 칸의 역할별 프로세스 VmRSS를 합한 표본 5개 중 최고를 판정한다. PostgreSQL의 모든 postgres PID도 같은 칸에서 별도 합산한다. CP ≤ 200 MiB, PostgreSQL ≤ 256 MiB, B−A API 증가 ≤ 16 MiB를 검사한다. 부분 합 한도 초과도 실패다. |
| `make test-perf-queue` | 디스패처 구성요소 적합성. QR-02의 접수 ID·실제 리소스 대조는 별도로 수행한다 |
| `make test-perf-revocation` | 작업·스트림 폐기 회귀 및 열린 스트림 60초 이내 차단 (QR-14 일부) |
| `make test-perf-k3s-gateway` / `make test-perf-k3s-ingress` | 기존 일회용 클러스터에 핀 이미지 적재. HTTPS 응답의 인스턴스를 Service 소유 EndpointSlice와 Deployment가 소유한 준비 Pod의 실제 digest로 검증 |
| `make test-perf-mixed` | DinD+k3s 및 인메모리 상태 전이 진단. QR-12의 참조 VM·합성 제어면 스트레스는 미측정 |

빌드 ID별 OCI manifest digest는 `tools/versions.lock`의 `fixture-image`에 고정한다.
`python3 -B test/e2e/revision_image.py <기존 출력 디렉터리>`로 빌드하면 고정 도구 체인과 정규 OCI 아카이브를 사용하고 digest 불일치 시 중단한다.
앱은 빌드 ID, `FIXTURE_MARKER`, 호스트 이름을 응답 헤더로 돌려준다. 배포 기록의 리비전 ID와 이미지는 하네스가 비교한다.
QR-07 에지 장애 주입은 현재 실행당 1회다. 연속 정상 응답 조건은 50ms 간격의 정상 HTTPS 응답 20개다. 시간을 처음 정상 응답과 확정 시점으로 나누어 남긴다.

에지 성능 프로필은 새 Docker 컨테이너의 readiness, Traefik 전환, 이전 컨테이너의 정상 종료를 차례로 관측한다. 제품 REST 작업 접수 및 디스패치가 필요한 출시 QR-04·05는 별도로 판정한다. `route_restore_p95_s`는 Traefik 구성요소 복귀 시간이다. k3s 성능 프로필은 일회용 클러스터 준비 시간과 Service 선택자 변경부터 연속 정상 응답 및 이전 Pod 삭제까지를 따로 기록한다.

성능 게이트는 실행 시작과 종료의 후보 SHA와 작업 트리를 대조하며 샘플링 중 1분 부하가 48을 넘은 결과를 거부한다. 공유 Docker 데몬에는 잠금 파일과 일치하는 픽스처 이미지를 캐시한다.

성능 결과는 `component`(랩 구성요소 통과), `lab`(진단 기준 충족), `failed`(적격 실행에서 단언 실패), `unmeasured`(미측정)를 구분한다. 준비 실패는 실행 상태와 원인에 별도로 기록한다. QR-04의 k3s 전환 1회는 달성 19.8 RPS를 검사하고 전환 지표를 남긴다. QR-04 판정은 미측정이다. 참조 VM이 필요한 설치·첫 배포 p90(QR-10)과 CP 중단 중 가용성(QR-06) 프로필은 지웠다.

`python3 -E -B test/e2e/run_performance.py --ci <profile>`은 Runquill에서 성능 프로필 한 건을 이전 실행 원장과 함께 판정한다. Python 종료 코드 0은 통과, 1은 실패·무효·격리·건너뜀이다. `make test-perf-<profile>`은 로컬 진단이다.

Runquill은 후보 SHA와 프로필을 키로 실행을 직렬화하고 이전 증거를 보존한다. 최초 실행만 `CN_PERF_ATTEMPT=1`과 `CN_PERF_PREVIOUS_SHA256=first`로 시작한다. 이후에는 키별 연속 실행 번호 `CN_PERF_ATTEMPT`, 이전 `performance-receipt.json`의 경로 `CN_PERF_PREVIOUS_RECEIPT`, 같은 파일의 SHA-256 `CN_PERF_PREVIOUS_SHA256`을 전달한다. digest와 실행 번호는 CI가 보존한 메타데이터에서 가져온다. 원장이 없거나 바뀌면 측정을 시작하지 않고 실패한다. 성공·실패와 관계없이 `CI_EVIDENCE_ROOT/perf-*/`를 산출물로 올리고, 승인된 원장 digest와 함께 보존한다. 원장은 후보 SHA·프로필·실행 번호·`performance.json`의 digest·최초 단언 실패를 담는다.

DinD 과거 최초 실패와 7일 격리의 소유자·만료일·대체 관측은 `dind-quarantine.json`에 기록한다. 최초 실패와 같은 SHA의 판정은 격리 종료 뒤에도 유지된다. 야간 예약이 누락되면 미실행으로 기록한다. `CODENAME_DIND_COMPARE_EXEC=1`은 기존 요청별 Docker exec 경로를 조사할 때만 사용한다.

QR-11의 냉기동 창은 역할 준비부터 A 종료까지이고, 사용 뒤 창은 마지막 응답부터 C 종료까지다. 관리자 PostgreSQL 연결은 첫 창 전에 닫고, RSS·Pss는 두 창에서 호스트 procfs로 읽는다. 하네스의 HTTP·DB 요청과 접속, 프로파일 요청, 하네스의 런타임 추적에 나타난 강제 GC·OS 메모리 반환, 기록 경계를 통과하는 시험 훅, 표본 일정과 역할 GC 환경의 위반은 무효로 판정한다. 역할은 운영 Go 런타임 기본값으로 기동한다. 제품 기본 주기 작업과 gctrace는 계속 두며, 제품 로그에 나타난 주기 작업 횟수만 센다. 노드 세션·Git 폴링·레지스트리 GC·백업·알림·업그레이드 일정은 측정을 위해 활성화하지 않는다. 운영 빌드의 최종 판정은 IR-2 D가 맡는다.
