# v0.2 Docker PostgreSQL 카드(F-DB-001) 구현 설계

> 2026-12-29 후속 구현의 CLI·Docker 지원 범위는 [앱 데이터와 Compose 운영 판정](data-workload-operations.md)을 참조한다.

- **날짜**: 2026-12-15
- **근거 브랜치**: `feat/docker-postgres`(`main` `8e3b4303` 위)
- **정본 근거**: [D-020](../00-decisions.md#d-020-앱-데이터), [D-027](../00-decisions.md#d-027-비밀-전달-기본값), D-039 개정(DR-07-07: PostgreSQL 단독 카드는 일반 `DataService` 작업), F-DB-001·F-PLC-009, 02 A.2·A.3의 `DataService` 행, 12 §11의 번들 PostgreSQL 고정 참조
- **범위**: 구현에 필요한 결정만 적는다. 새 결정 번호는 없다.

## 결론

1. **자원은 정본에 이미 등록된 선언 kind `DataService`다.** 새 kind를 만들지 않는다.
2. **`DataService`는 새 실행 경로를 갖지 않는다.** 계획 단계에서 순수 함수가 일반 `Application` 문서 하나로 펼친다. 서명 작업·에이전트·Docker 실행기는 기존 배포 경로를 그대로 쓴다. 다만 그 경로에 상태 저장 워크로드가 아직 없다([런타임 확인 결과](#런타임-확인-결과2026-12-15)).
3. **이미지는 코드에 고정한 카탈로그에서만 고른다.** 사용자는 주 버전만 고른다.
4. **볼륨은 기존 `VolumeClaim` 하나를 참조하고, 배치는 그 볼륨의 서버에 고정한다.**
5. **비밀번호는 플랫폼이 생성하는 `SecretRef`이고 파일로만 전달한다.**
6. **연결은 같은 환경 안에서만 쓰는 참조다.** 비밀 값은 담지 않는다.

## 선언 형태

```yaml
apiVersion: codename.example/v1alpha1
kind: DataService
metadata:
  name: main-db            # DNS 라벨, 52자 이하
spec:
  engine: postgresql       # 유일한 값
  version: "18"            # 카탈로그의 주 버전
  volumeClaimRef: <UID>    # 같은 환경의 VolumeClaim(ReadWriteOnce, serverRef 필수)
  groupRef: <UID>          # Docker PlacementGroup. 추가 필드(사용자 확인 필요)
```

- 02 A.3은 `engine`, `version`, `volumeClaimRef`, `backupPolicyRef`를 등록했다.
  - `Application.placements[].groupRef`가 필수라서 배치 그룹을 정할 `groupRef`를 더한다(사용자 확인 필요).
  - `backupPolicyRef`는 F-BAK-001의 앱 백업 정책이 연결될 때까지 거부한다(`E-REQ-006`). 받고 무시하면 백업이 있다고 오해한다.
- 알 수 없는 필드는 거부한다. 이름 길이 상한 52자는 비밀번호 키 길이(아래 5항) 때문이다.

## 펼침 결과(일반 Application)

| 항목 | 값 |
|---|---|
| 문서 | `Application`, 이름은 `DataService`와 같다. 같은 환경에 같은 이름의 사용자 `Application`이 있으면 거부한다(사용자 확인 필요) |
| 서비스 | `postgresql` 하나. `type: worker`, `availability: stateful` |
| 이미지 | 카탈로그 고정 참조(`이름:태그@sha256:…`) |
| 포트 | `postgresql` 5432/tcp. 공개 `Route`는 만들지 않는다(F-DB-002는 Next) |
| 환경 | `POSTGRES_PASSWORD`의 `secretRef` 하나. 역할과 DB는 이미지 기본값 `postgres`다(아래) |
| 전달 | `secretDelivery: {POSTGRES_PASSWORD: file}` |
| 볼륨 | `volumeClaimRef`를 `/var/lib/postgresql`에 마운트 |
| 배치 | `primary` 하나, `replicas: 1`, `scheduling.serverRef`는 볼륨의 `serverRef` |

- PostgreSQL 18 공식 이미지는 데이터 디렉터리를 `/var/lib/postgresql/18/docker`로 옮기고 `VOLUME`을 `/var/lib/postgresql`로 바꿨다. 그래서 `PGDATA`를 따로 두지 않고 상위 경로를 마운트한다. 주 버전 변경(F-DB-007, Later)에서 같은 볼륨 안의 새 디렉터리를 쓸 수 있다.
- 단일 writer(F-PLC-009): `replicas`는 1로 고정하고 다른 서버로 자동 기동하지 않는다. 같은 `VolumeClaim`을 다른 `Application`이나 다른 `DataService`가 쓰면 계획을 거부한다.
- 일반 환경 변수를 두지 않는다. 지금의 서명 Docker 작업은 일반 환경 항목을 거부한다(`internal/agent/executor/docker.go`의 `unsupportedDockerSettings`). 그래서 `POSTGRES_USER`·`POSTGRES_DB`를 두지 않고 이미지 기본값 `postgres`를 쓴다. 앱 전용 역할은 F-DB-003(Later)에서 연다(사용자 확인 필요).

## 이미지 고정 정책

- 카탈로그는 코드에 있다. 항목은 `주 버전 → 정규형 참조` 하나다.
  - v0.2 항목은 `18 → docker.io/library/postgres:18.7@sha256:64c8b0d3…a9328`이다. 12 §11에서 제품 상태 저장소용으로 이미 검증한 Debian 이미지와 같은 digest다.
- digest 갱신은 제품 릴리스(서명된 바이너리)로만 한다. 사용자가 이미지를 바꾸는 필드는 없다.
- 공개 레지스트리 pull: 일반 이미지 앱은 같은 조직 레지스트리 계정과 일치해야 한다(12 §5 이미지 소스 앱). 카탈로그 이미지는 이 결속에서 빠지고 digest로만 검증한다(사용자 확인 필요).

## 비밀번호 생성과 전달

- `apply`가 `SecretRef`를 만든다.
  - 키는 `PG_<NAME>_PASSWORD`다. `<NAME>`은 이름을 대문자로 바꾸고 `-`를 `_`로 바꾼 값이다. 키 형식(`^[A-Z_][A-Z0-9_]{0,63}$`)에 맞추려고 이름을 52자로 제한한다.
  - 행은 `platform_generated = true`, `delivery_mode = 'file'`이다. 0001 DDL의 `CHECK (NOT platform_generated OR delivery_mode = 'file')`가 파일 전용을 강제한다.
  - 값은 CSPRNG 32바이트의 base64url(패딩 없음, 43자)이고 목적은 `runtime`이다. 계획·스펙·감사·출력에 값이 없다.
- 전달은 기존 Docker 실행기 경로다. 노드가 `/run/secrets/POSTGRES_PASSWORD`를 쓰고 `POSTGRES_PASSWORD_FILE`만 설정하며 `POSTGRES_PASSWORD`는 지운다. 공식 이미지 진입점이 `_FILE`을 읽는다.
- 값 재열람은 없다(D-027 6항, F-ENV-010). 회전은 F-ENV-009(Next)다.

## 연결 참조

- 형태: `{host, port, database, user, passwordSecretRef}`와 비밀번호가 없는 URL `postgresql://postgres@<host>:5432/postgres`.
- `host`는 `DataService` 이름이다. 실행기가 DB 컨테이너에 이 네트워크 별칭을 단다(아래 남은 일).
- 범위: 같은 환경의 `Application`만 쓴다.
  - 소비 앱은 `env: {DB_PASSWORD: {secretRef: <passwordSecretRef>}}`와 `secretDelivery: {DB_PASSWORD: file}`로 받는다. 플랫폼 생성 비밀이라 `compat`은 거부된다(기존 `ResolveSecretDelivery`).
  - 다른 환경의 앱은 `SecretRef` 범위 검사로 막힌다.

## 런타임 확인 결과(2026-12-15)

로컬 Docker 29.10.1에서 고정 digest 이미지를 워크로드 제한 프로필 그대로 띄워 확인했다. 제한 프로필은 `internal/adapters/docker/revision.go`의 `create`와 같다: UID·GID 10000, 읽기 전용 루트, `CapDrop: ALL`, `no-new-privileges`.

| 조건 | 결과 |
|---|---|
| 제한 프로필 + 볼륨 `/var/lib/postgresql` + `POSTGRES_PASSWORD_FILE` | 실패. `/run/postgresql`의 `chmod`와 `/tmp`의 `mktemp`(nss_wrapper)가 읽기 전용 루트에 막힌다 |
| 위 조건 + tmpfs `/run/postgresql`·`/tmp`(uid 10000, mode 0700, `nosuid,nodev,noexec`) | 성공. PostgreSQL 18.7이 뜨고 TCP 접속이 된다. 데이터는 `/var/lib/postgresql/18/docker`(10000 소유, 0700)에 쌓인다. `docker inspect`의 환경 변수에 비밀번호가 없다 |

- 새 named volume은 이미지의 `/var/lib/postgresql`(1777)을 복사받는다. 그래서 UID 10000도 하위 디렉터리를 만든다.
- 이미지 진입점은 `_FILE` 값을 읽어 자기 프로세스 환경에 둔다. 컨테이너 안 같은 UID에는 보인다. 컨테이너 메타데이터에는 없으므로 D-027 5항과 충돌하지 않는다.

서명 작업 경로에는 아직 상태 저장 Docker 워크로드가 없다. 아래 세 공백은 이 카드만의 일이 아니라 v0.1 `VolumeClaim` 실행 전체의 공백이다.

1. 에이전트 바인더가 `EnsureRevision.volumes`, 일반 환경 항목, `stateless` 밖의 `availability`를 거부한다(`internal/agent/executor/docker.go`).
2. CP 작업 생성이 볼륨을 싣지 않는다. 실행기의 볼륨 코드(`ensureVolume`·`ValidDockerVolumes`)는 시험 도구(`internal/testkit/docker_advisory.go`)에서만 채워진다.
3. 실행기에 쓰기 가능한 임시 경로가 없다. DB 프로필은 tmpfs 두 경로가 필요하다. protobuf는 `VolumeMount`·`availability`가 이미 있다. 그러나 tmpfs를 알릴 필드는 없어서 계약 변경이 필요하다(사용자 확인 필요: 서비스 단위 tmpfs 필드를 열지, `DataService` 펼침에만 실행기 프로필을 둘지).

### 추가 확인(2026-12-22)

12-15 이후 #75(와이어)·#79(tmpfs 실행기)·#81(CP 서명)이 합쳐졌다. 위 세 공백의 현재 상태는 다음과 같다. 상태 저장 Docker 서비스는 v0.1 범위다(01-prd F-PLC-009·F-APP-006: Alpha, v0.1, Docker preview).

| 공백 | 상태 | 근거 |
|---|---|---|
| 1. 바인더 | 부분 해소 | `bindDockerVolumes`는 `pinned_target_id`가 에이전트 대상과 같고 `availability`가 `singleton`·`stateful`일 때만 `EnsureRevision.volumes`를 받는다(`internal/agent/executor/docker.go`). `availability`는 네 값을 받는다(`validDockerAvailability`). 일반 환경 항목(`settings.environment`)은 여전히 거부한다(`unsupportedDockerSettings`). 비밀은 `secretRef` 파일 경로로 가므로 DataService 펼침에는 필요 없다. |
| 2. CP 작업 생성 | 코드 해소, 운영 미해소 | worker와 signer가 `readDockerVolumes`(`internal/adapters/postgres/docker_volumes.go`)로 마운트를 읽어 서명 입력에 싣는다(`dockerVolumeInputs`, `internal/cp/bootstrap/work_evidence_secrets.go`). 그러나 이 읽기는 `targets.capabilities['docker-volume-revisions']`가 참일 때만 통과한다. 이 값을 쓰는 비시험 코드가 없고(에이전트 hello는 세션별 `agent_progress_checkpoints` 플래그만 기록한다) 앱 역할에는 `targets` 쓰기 권한이 없다(`db/migrations/0001_init.sql`, signer는 컬럼 SELECT만). 그래서 마운트가 있는 서비스는 모두 `E-WORK-001`로 거부된다. |
| 3. tmpfs | 부분 해소 | 필드(`WorkloadSettings.tmpfs_paths`), 에이전트 바인더, 실행기 마운트, `docker-workload-tmpfs` 능력은 있다(`internal/agent/executor/docker.go`, `internal/adapters/docker/revision.go`). CP 쪽에는 `tmpfs_paths`를 채우는 코드가 없다. 누가 어떤 경로를 선언하는가(`DataService` 펼침 전용인지 서비스 단위 필드인지)는 여전히 사용자 확인 필요다. |

이 브랜치가 닫은 것: 상태 저장 Docker 서비스의 실행기 단위 보증. 실제 Docker에서 볼륨과 tmpfs를 함께 가진 읽기 전용 루트 워크로드가 선언한 tmpfs 경로만 얻고, 같은 선언의 재적용이 컨테이너를 바꾸지 않음을 통합 시험으로 고정했다(`test/integration/docker/tmpfs_test.go`). 계약(OpenAPI·proto·DDL)은 바꾸지 않았다.

이 브랜치가 닫지 않은 것(계약 또는 DDL 결정이 필요하다):

- `docker-volume-revisions` 능력을 기록할 곳. `targets.capabilities`에 쓸 권한(DDL)을 열지, 마운트 읽기가 세션 플래그를 쓰도록 바꿀지 정해야 한다.
- CP가 `tmpfs_paths`를 서명하는 정책(위 사용자 확인 필요 항목).
- 일반 환경 항목. DataService 펼침이 쓰지 않으므로 보류한다.

## 범위 밖

- 백업·복원·리허설(F-BAK-001·006·008·009). 다음 단위에서 `backupPolicyRef`를 연다.
- 외부 접속·TLS(F-DB-002), 사용자·권한(F-DB-003), 콘솔·메트릭·풀러, 주 버전 변경, 다른 엔진.
- Swarm·Kubernetes 대상. 펼친 배치가 Docker 그룹이 아니면 거부한다.
- 비밀번호 회전, 자원 한도 조정.

## 남은 일과 순서

1. 순수 도메인: 선언 검증, 카탈로그, 펼침, 연결 참조, 환경 명세의 이름·볼륨 배타 검사(`internal/domain/plans/dataservice`). 이 브랜치에서 구현했다.
2. 계획 단계: `VolumeClaim`·`PlacementGroup`을 조회해 볼륨 서버가 그룹 대상인지 확인한다. 생성 `SecretRef`를 단계 값으로 만든다.
3. 서명 작업: 위 런타임 공백 1~3을 연다. 상태 저장 Docker 워크로드 전체에 해당한다.
4. 실행기: 소비 앱 컨테이너를 DB 앱의 내부 네트워크에 붙이고 별칭 `host`를 단다. 지금은 앱마다 내부 네트워크(`cn-net-<env>-<app>`)가 분리되어 앱 사이 연결이 없다.
5. 계약: `DataServiceDeclaration`을 `Declaration`에 더하고 `listDataService`·`getDataService`(02 A.9)와 CLI·MCP 대응을 연다. 다른 계약 변경과 겹치지 않게 별도 구역에 더한다.

## 사용자 확인 필요

- `groupRef` 필드 추가.
- 펼친 `Application`이 `DataService`와 같은 이름을 쓰고, 이름 충돌을 거부하는 것.
- 이미지 기본 역할·DB `postgres`를 연결 역할로 쓰는 것(앱 전용 역할은 F-DB-003).
- DB 실행기 프로필의 tmpfs 두 경로를 어떤 계약으로 알릴지.
- 카탈로그 이미지의 레지스트리 계정 결속 면제.
- `backupPolicyRef`를 F-BAK-001 전까지 거부하는 것.
