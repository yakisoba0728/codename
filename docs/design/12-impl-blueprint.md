# Codename 구현 청사진

- 문서 `final/12-impl-blueprint.md` · 작성 2026-12-03 KST · 작성자 구현 청사진 설계 담당
- 상태 **계약 초안 · 설계 QA 6차 반영 · B.13.6 마지막 수정 라운드 · v1 동결은 표적 확인 통과 뒤**
- 기준 `final/00-decisions.md`(D-001~D-072, §16~19 및 부록 B.6.12·B.7.12·B.8.12·B.9.12·B.13), `goal.md` §2·§5
- 기반 Claude·GPT 통합 설계의 이름·보안·표면·회차 계약(`final/01`~`03`·`05`·`06`·`09`) 및 `review/07-tech-verification.md`의 2026-12-03 검증 스냅숏
- 반영 범위 백엔드·CLI·stdio MCP 알파 v0.1과 IR-0~6. 릴리스 범위와 W59(P90 W75)은 D-004에 따른다(사용자 확인 필요: D-004).
- 모듈 경로와 배포물은 코드명으로 유지한다(사용자 확인 필요: D-001). 저장소는 비공개로 작업한다. 목표 §6

설계 결정 번호와 공개 이름은 00과 02 부록 A를 따른다.
이 문서는 05에서 위임한 전송·작업·오류 결정을 정하고, QA에서 상위 결정을 고쳐야 하는 사항은 §14에 올린다.
파일에 등장하는 새로운 전송 필드·스코프·CLI/MCP 이름은 02 부록 A의 등록 목록과 대조한다. 남은 등록 변경은 이 문서 부록 D에서 인계한다.
개발·시험 순서는 M0 증거 → 독립 검증 → 청사진 v1 → 계약 이관 → 생성 → 역할별 구현이다. M1은 W17, M2는 W33(P90 W42)다. (D-004·D-007·D-022·D-045)

## 1. 저장소 디렉터리 트리

아래는 저장소 최상위 기준이다. 2026-12-14부터 저장소 `codename`은 백엔드·웹·설계 문서를 함께 담는 모노레포이며, Go 모듈은 최상위에 있다.
소유자는 최초 작성 단위이며, 동일 경로의 후속 소유권은 §13으로 인계한다.
트리의 기능 패키지는 도입된 회차에만 실제 소스 파일을 만든다.

```text
codename/
├── go.mod, go.sum                         IR-0 B  단일 Go 모듈, 직접/전이 모듈 및 toolchain
├── DEPENDENCIES.md                        IR-0 B  용도·대안·라이선스·선택 근거·전이 예외
├── Makefile, .golangci.yml                IR-0 B  재현 가능한 빌드·품질 진입점
├── .go-arch-lint.yml                     IR-0 B  패키지 분류와 의존 허용 목록
├── .github/
│   ├── workflows/                       IR-0 B  `ci.yml` PR 검사, `integration.yml` 실환경 시험, `security.yml` 주간 취약점 검사
│   ├── actions/setup-go/                IR-0 B  `go.mod` toolchain 설치·캐시와 픽스처용 Go 실행 경로 준비
│   └── dependabot.yml                   IR-0 B  Go 모듈 주간·GitHub Actions 월간 갱신 PR
├── cmd/
│   ├── codename-server/                 IR-0 B  CP 역할과 로컬 명령의 실행 진입점
│   ├── codename-agent/                  IR-0 B  노드 실행기 시작, SIGTERM 전달
│   └── codename/                        IR-0 B  CLI 진입점, IR-6 D가 stdio MCP와 합류
├── api/
│   ├── generate.sh, sync.sh, blueprint-pins  IR-0 A  코드 생성과 재생성 차이 검사(`--check`), 청사진 원천 이관·바이트 고정
│   ├── openapi/
│   │   ├── openapi.yaml                 IR-0 A  공개 REST와 CLI·MCP 메타데이터의 원천
│   │   ├── spec.go                      IR-0 A  명세 원문 내장과 JSON 변환
│   │   ├── codegen-server.yaml          IR-0 A  chi 서버·strict DTO 생성 옵션
│   │   ├── codegen-client.yaml          IR-0 A  CLI·MCP 전용 REST 클라이언트 생성 옵션
│   │   └── redocly.yml, .redocly.lint-ignore.yaml, oasdiff-severity.txt, oasdiff-alpha-exceptions.txt  IR-0 A  계약 검사 범위와 호환 등급·알파 예외
│   └── proto/
│       ├── buf.yaml, buf.gen.yaml       IR-0 A  모듈·호환성·로컬 생성 플러그인
│       └── codename/agent/v1/           IR-0 A  운영·등록·서명 봉투 원천
├── db/
│   ├── roles.sql                        IR-1 A  기반 역할 생성·속성 검증
│   ├── database-access.sql              IR-1 A  DB별 권한
│   ├── new-install-schemas.sql          IR-1 A  새 설치용 빈 스키마
│   ├── river-access.sql                 IR-2 B  River 설치별 RLS와 네 운영 표의 권한
│   ├── install.go                       IR-1 A  설치 SQL ①~③ 내장
│   ├── migrations/                      IR-1 A  PostgreSQL 순번 적용·복귀 DDL, 청사진 동기화 `sync-blueprint`
│   ├── queries/                         IR-1 A  범위가 지정된 sqlc 원천
│   ├── schema/                          IR-1 A  청사진 정본 DDL 사본, 이관 동등성 기준
│   ├── verification/                    IR-1 A  카탈로그·ACL·덤프·전체 이관 재검증
│   └── sqlc.yaml                        IR-1 A  pgx/v5 sqlc 계약
├── internal/
│   ├── cp/
│   │   ├── bootstrap/                   IR-0 B  역할별 조립과 자격 매핑, 후속 단위별 파일
│   │   ├── rest/                        IR-1 C  HTTP 핸들러와 인증·입력·오류 투영. 웹훅·비밀·관측·백업 핸들러는 루트 파일(`webhook.go` 등)
│   │   │   ├── middleware/              IR-1 C  관리 Origin·본문 제한·인증·다음 경계
│   │   │   ├── pagination/              IR-1 C  불투명 커서 위치를 현재 조회에 대해 인증
│   │   │   ├── internal/                IR-1 C  노출 목록 생성기 `genexposure`, 페이지 `paging`, 응답 표현 `representation`
│   │   │   ├── release/                 IR-4 D  앱·빌드·계획/적용 표면
│   │   │   ├── routing/                 IR-5 B  도메인·관리 노출 표면
│   │   │   └── providers/               IR-5 C  공급자·터널·가입
│   │   ├── gateway/                     IR-2 C  mTLS·제한 등록 리스너 및 프레임 중계
│   │   ├── worker/                      IR-2 B  작업 소비·영수증 수집·서버 실행 단계
│   │   │   ├── supply/                  IR-4 A  소스·빌드 작업 단계 조정
│   │   │   ├── rollout/                 IR-4 B  대상별 전개·복귀 단계
│   │   │   └── providers/               IR-5 C  공급자용 전용 호출과 결과 정제
│   │   ├── signer/                      IR-2 A  승인 근거·세대·대상 재검증과 키 사용 경계
│   │   └── local/
│   │       ├── bootstrap/               IR-1 C  로컬 관리 Unix 소켓
│   │       ├── install/                 IR-6 D  CP 설치의 로컬 OS 단계·사전 점검·재개
│   │       ├── recovery/                IR-5 E  복구 체크포인트 자격
│   │       ├── roleexec/                IR-2 D  서버 바이너리의 보조 명령을 CP 역할 사용자로 실행
│   │       └── upgrade/                 IR-6 D  설치 로컬 CP 바이너리 전환
│   ├── agent/
│   │   ├── bootstrap/                   IR-0 B  로컬 어댑터·부트스트랩·역할 선택
│   │   ├── session/                     IR-2 C  아웃바운드 스트림·갱신·되감기 확인
│   │   ├── executor/                    IR-2 C  봉투 검증 후 작업 유형·로컬 정책 집행
│   │   ├── journal/                     IR-2 C  SQLite 서명·세대·영수증·체크포인트
│   │   ├── secretfiles/                 IR-5 A  노드 전용 파일 전달
│   │   └── spool/                       IR-5 D  제한 스풀·ACK·gap·스트림 보호
│   ├── builder/                         IR-4 A  독립 BuildKit 호스트의 Git 빌드와 결과 게시
│   │   └── agent/                       IR-4 A  빌더 에이전트의 서명 빌드 실행·소스 체크아웃 정리
│   ├── client/
│   │   ├── bootstrap/                   IR-6 D  CLI와 stdio MCP 실행 의존성 조립
│   │   ├── cli/                         IR-6 A  명령, 컨텍스트·포워딩·출력·사람 확인
│   │   ├── mcp/                         IR-6 B  SDK·카탈로그·정제·stdio
│   │   └── rest/                        IR-6 D  생성 클라이언트, 자격 주입·TLS·NDJSON 계약
│   ├── workcodec/                       IR-0 A  protobuf 기반 단일 정규 코덱
│   ├── runtimeplan/                     IR-3 A/B/D  SDK 없는 런타임 계획기
│   ├── testkit/                         IR-0 B  테스트 전용 시계·ID·거래 대역
│   ├── model/                           IR-0 A  소유 범위·업무·정책의 타입과 상태
│   ├── ports/
│   │   ├── *.go                         IR-0 A  도메인 측 저장·인가·감사·공급자 포트
│   │   ├── outbound/                    IR-0 A  CP와 에이전트가 공유하는 Egress 포트 어휘
│   │   └── runtime/                     IR-0 A  CP 소유권을 모르는 순수 실행·라우트 계약
│   ├── domain/
│   │   ├── identity/                    IR-1 B  로그인·세션·토큰·TOTP·동작별 MFA
│   │   ├── policy/                      IR-1 B  작업 카탈로그 인가·스코프·기본 거부
│   │   ├── audit/                       IR-1 B  안전 필드·업무와 감사의 동시 수락
│   │   ├── operations/                  IR-2 B  단계 상태·리스·outbox·관측된 수렴
│   │   ├── trust/                       IR-2 A  등록·갱신·폐기·신뢰 세대
│   │   ├── inventory/                   IR-3 D  인벤토리·능력·대상 정책과 선택
│   │   ├── supply/                      IR-4 A  신뢰 소스·빌더·아티팩트 digest
│   │   ├── placement/                   IR-4 B  배치·예약·귀속·최대 수 계산
│   │   ├── releases/                    IR-4 B  Revision·대상 전개·롤백·보호
│   │   ├── plans/                       IR-1 B  계획·승인·소비·정규 입력, IR-4 C 위험 정책 확장
│   │   │   └── deploy/                  IR-4 C  검토한 배포 효과를 공통 계획 거래에 결속
│   │   ├── secrets/                     IR-5 A  버전·목적·대상·쓰기 전용 값 정책
│   │   ├── routing/                     IR-5 B  공개 상태·호스트 소유·TLS 결정
│   │   ├── providers/                   IR-5 C  DNS·터널·tailnet 상태 조정
│   │   ├── observability/               IR-5 D  로그·사건·알림·대상 지표
│   │   └── recovery/                    IR-5 E  백업·검증·재신뢰·폐기 증거
│   ├── adapters/
│   │   ├── postgres/                    IR-1 A  pgx 단일 거래·sqlc·RLS 어댑터
│   │   ├── queue/                       IR-2 B  River 작업 전달과 트랜잭션 어댑터
│   │   ├── pki/, signing/               IR-2 A  키 용도·X.509 발급·Ed25519 비교·서명
│   │   ├── docker/                      IR-3 A  Docker SDK, 적용·관측·정책
│   │   ├── kubernetes/                  IR-3 B  기존 Kubernetes, Gateway/Ingress 집행
│   │   ├── traefik/, network/           IR-3 C  Docker 에지 원자 반영·사설망 프로브
│   │   ├── swarm/                       IR-3 D  계약 구현체·모든 능력 미지원
│   │   ├── github/, buildkit/           IR-4 A  GitHub·별도 빌더 실행
│   │   ├── registry/                    IR-4 A  OCI 레지스트리
│   │   │   └── attestation/             IR-4 A  referrer의 승인 digest·신뢰 키 검증
│   │   ├── secrets/                     IR-5 A  age 암호화·Ref/Vers와 전달
│   │   ├── cloudflare/, tailscale/      IR-5 C  제한 공급자 REST·자격 용도
│   │   └── backup/                      IR-5 E  백업 저장소·pg_dump/restore·독립 체크포인트
│   ├── transport/
│   │   ├── agentwire/                   IR-2 C  Connect 프레이밍·세션 전달
│   │   ├── cpipc/                       IR-2 D  역할별 Unix 채널·상대 UID·타입 제한
│   │   └── egress/                      IR-0 B  공통 송신 포트, IR-4 A 검증기 구현
│   │       ├── management/              IR-0 B  관리 HTTPS의 TCP 연결기, client/rest 전용
│   │       ├── githubread/              IR-4 A  GitHub 읽기 토큰의 체크아웃과 회수
│   │       ├── ociregistry/             IR-4 A  승인 레지스트리의 digest 조회·게시·referrer 읽기
│   │       ├── probe/                   IR-3 C  고정 주소 HTTP·TCP 가용성 탐침
│   │       └── uplink/                  IR-3 A  제한 TCP 리스너를 사설 워크로드 끝점 하나로 전달
│   ├── platform/
│   │   ├── errcode/                     IR-0 B  E-코드·오류 식별/등록·안전 필드
│   │   ├── config/, log/, redact/       IR-0 B  타입 설정·구조화 로그·비밀 정제
│   │   ├── clock/, id/, retry/          IR-0 B  시간·식별자·지터/예산 표준
│   │   ├── validate/, execargv/         IR-0 B  공통 값·길이 검증, 고정 argv 실행
│   │   ├── lifecycle/, requestproof/    IR-0 B  감독 서비스 완료 추적, 동작·계획 digest의 RFC 8785 정규 JSON 결속
│   │   ├── update/                      IR-6 D  로컬 호스트 신뢰 경계의 릴리스 아티팩트 TUF 검증
│   │   └── secretvalue/, work/          IR-0 A  값 포맷 차단 타입과 공유 작업 값의 형식
│   └── gen/
│       ├── openapi/{server,client}/     IR-0 A  명세에서 생성한 두 호출 경계
│       ├── agent/v1/                    IR-0 A  protobuf·Connect 생성물
│       └── sql/                         IR-1 A  sqlc 생성물
├── deploy/
│   ├── install/, systemd/               IR-0 B  환경 하네스, IR-2 D 권한·IR-6 D 운영 배포
│   ├── roles/                           IR-2 D  역할별 sysusers·tmpfiles·서비스 drop-in
│   ├── sysusers.d/                      IR-4 A  빌더 서비스 계정
│   ├── lab/                             IR-0 B  고정 포트·이미지·고정된 공통 초기화
│   └── helm/                            IR-0 B  K Gateway와 Ingress 공용 픽스처
├── scripts/
│   ├── lab/                             IR-0 B  실환경 suite 표 `suite.py`·도구 설치·랩 준비. Make와 CI가 공유
│   ├── dev/                             IR-0 B  로컬 무거운 시험 사전 점검·픽스처 정리
│   └── release/                         IR-6 D  로컬 출시 후보 빌드·검증
├── tools/
│   ├── versions.lock                    IR-0 B  외부 도구·이미지·차트 버전과 플랫폼별 해시
│   ├── runner-tool-releases.lock        IR-0 B  릴리스 바이너리로 받는 도구의 플랫폼별 URL·SHA-256
│   ├── parity/                          IR-0 A  OpenAPI 매핑 검사·카탈로그 생성
│   ├── quality/                         IR-0 B  배포 바이너리 전이 의존·실행 경로 정책·OpenAPI 템플릿 보조 검사
│   └── redocly/                         IR-0 A  Redocly CLI npm 잠금
├── test/
│   ├── fixtures/                        IR-0 B  합성 CA·두 조직·표준 OCI의 응답 계약·테스트 카나리
│   ├── contract/                        IR-0 A  명세·예제·protobuf 벡터
│   ├── integration/                     IR-1~5  역할 또는 어댑터별 실제 스위트
│   ├── security/                        IR-0 B  SEC-REQ·회귀 ID와 시험·권고 suite 대응표
│   └── e2e/                             IR-6 C  실제 VM·전체 v0.1 표면과 게이트
├── docs/                                        설치·운영·CLI·MCP 안내
│   └── design/                          설계 원본(이 문서 포함), 설계 판정 `rulings/`, 청사진 `blueprint/`
└── web/                                 v0.2    생성 TypeScript 클라이언트와 웹, 경로 예약
```

`deploy/install/`의 로컬 root 단계가 CP 호스트에 다음 자격을 배치한다. CP 비밀 키의 소유 UID와 모드는 §8.2를 따른다.

```text
/etc/codename/
├── secret-master.age
├── secret-keys.json
├── secret-recipients.json
└── db/{api,worker,gateway,signer,recovery,backup,migrator}.pgpass
```

독립 실행 도구 캐시와 증거는 Git 무시 경로에 둔다.
D-045에 따라 공개 Go 패키지나 별도 모듈을 만들려면 구조 변경 절차를 적용한다.
이관할 원천의 정본과 편집권은 다음과 같다.

| 초안 | 저장소 위치 | 최초 반영 |
|---|---|---|
| [OpenAPI](blueprint/openapi.yaml) | `api/openapi/openapi.yaml` | IR-0 A |
| [서버 생성 설정](blueprint/oapi-server.yml), [클라이언트 생성 설정](blueprint/oapi-client.yml) | `api/openapi/codegen-server.yaml`, `api/openapi/codegen-client.yaml` | IR-0 A |
| [proto](blueprint/proto/codename/agent/v1/agent.proto), [buf 검사](blueprint/proto/buf.yaml), [buf 생성](blueprint/proto/buf.gen.yaml) | `api/proto/`의 동일 상대 구조와 `internal/gen/agent/v1/` | IR-0 A |
| [CP 비밀 키 계약](#82-쓰기-전용-값과-동작별-mfa) | `/etc/codename/{secret-master.age,secret-keys.json,secret-recipients.json}`. 설치 로컬 root 단계가 배치한다. | REST-D · IR-5 A |
| [역할](blueprint/schema/roles.sql), [DB 권한](blueprint/schema/database-access.sql), [빈 스키마](blueprint/schema/new-install-schemas.sql), [DDL](blueprint/schema/0001_init.sql) | `db/{roles,database-access,new-install-schemas}.sql`, `db/migrations/0001_init.sql` | IR-1 A |
| 역할별 DB 자격 | `/etc/codename/db/{api,worker,gateway,signer}.pgpass`는 각각 대응 서비스 UID가 소유한다. `{recovery,backup,migrator}.pgpass`는 로컬 root 소유로 해당 명령에서만 읽는다. 모두 역할별 libpq 자격 파일(0400)이며 상시 CP 프로세스에 다른 역할의 파일을 전달하지 않는다. 복원·침해 대응 때 새 로그인 자격으로 원자 교체하고 기존 프로세스를 재시작한다(§8.3). | IR-1 A · IR-5 E |
| 구현 저장소 `.go-arch-lint.yml`·`.golangci.yml`(동결 밖) | 두 설정이 §2·§8.1의 원칙을 직접 표현하고 `make arch-lint`와 `make lint`가 집행한다. [Make](blueprint/Makefile.outline)는 `Makefile`로 이관한다. | IR-0 B |

## 2. 패키지 의존 방향

```mermaid
flowchart LR
    Server["cmd/codename-server"] --> CP["CP 역할 조립"]
    CP --> Role["REST · gateway · worker · signer · local"]
    Role --> Domain["업무 서비스"]
    Domain --> Ports["포트와 불변 모델"]
    Adapters["큐 · 런타임 · 공급자 어댑터"] --> Ports
    Postgres["PostgreSQL 어댑터"] --> Ports
    Postgres --> Stores["도메인 저장소 포트"]
    CP --> Adapters
    CP --> Postgres
    Agent["cmd/codename-agent"] --> AgentWiring["에이전트 조립"]
    AgentWiring --> Node["세션 · 로컬 실행 · 저널"]
    AgentWiring --> NodeAdapters["노드 어댑터"]
    Node --> Shared["공유 작업 · 런타임 포트"]
    NodeAdapters --> Shared
    Role --> AgentWire["agentwire"]
    Node --> AgentWire
    Signer["signer"] --> Codec["workcodec"]
    Codec --> AgentProto
    AgentWire --> AgentProto["생성 Connect/protobuf"]
    CLI["cmd/codename"] --> Surface["CLI · 로컬 MCP"]
    Surface --> RESTClient["생성 REST 클라이언트"]
    Role --> RESTServer["생성 REST 서버"]
    Postgres --> SQL["생성 SQL"]
```

화살표는 직접 의존한다는 뜻이다.
위 도식의 포트와 타입에 의존하며 런타임·DB·외부 SDK 패키지 값은 해당 구현의 경계에서 변환한다. (D-022, D-045, [02 §11](02-architecture.md#11-구현-청사진-final12-인계))

| 가져오는 쪽 | 허용하는 방향 |
|---|---|
| 세 바이너리 | 각각 자신의 `bootstrap`만 조립한다. 공통 플래그·로깅은 공유한다. |
| CP 역할 조립 | 자기 역할에 필요한 타입 포트와 인스턴스를 구성한다. 실제 런타임 소켓을 사용하는 노드 어댑터는 CP의 전이 그래프 밖이다. |
| 도메인 | 불변 모델·포트·공통 리프만 사용한다. HTTP 라우터, DB·파일 I/O, SDK와 생성 DTO는 이 경계에서 끝낸다. |
| 에이전트 | `agentwire`, `ports/runtime`, `platform/work`와 로컬 어댑터를 쓴다. CP·DB·공급자/REST 클라이언트 코드가 전이 그래프에 들어가면 실패한다. |
| 런타임·저장소·공급자 어댑터 | 선언한 포트와 허용 SDK를 가져온다. Cloudflare·Tailscale는 `transport/egress`의 승인 목적지 생성과 타입만 가져오며, 송신은 조립 시 주입한 `Egress`로 수행한다. |
| 관리 HTTPS 송신 | `internal/transport/egress/management`는 TCP 연결기를 제공한다. `internal/client/rest`만 가져오며, 호출 전에 목적지가 설정의 관리 Origin인지 확인한다. |
| `internal/adapters/postgres` | 도메인 저장소 포트를 구현하고, 그 포트의 업무 자료와 DB 자료를 변환한다. 실행 자료에는 `ports/runtime`도 쓴다. 도메인에서 PostgreSQL 어댑터로 향하는 역방향 import는 금지한다. |
| CLI·MCP | 같은 `client/rest`와 생성 클라이언트를 쓴다. 셸 포워딩·OS 저장소 등 로컬 작업은 CLI 로컬 명령으로 한정한다. |
| 생성물 | REST 서버는 `cp/rest`, REST 클라이언트는 `client/*`, SQL은 PostgreSQL이 참조한다. `agentwire`는 Connect와 메시지 타입을, `workcodec`은 메시지 타입만 참조한다. `cp/signer`는 `workcodec`의 타입 있는 경계를 쓰며 `internal/gen/agent/v1` 직접 import는 거부한다. |
| 공통 리프 | `platform/`의 각 패키지는 도메인과 조립 계층을 참조하지 않는다. 리프 사이 순환 또는 공통 모듈을 통한 업무 타입 우회는 실패 처리한다. |
| 테스트·CI | 단위 시험은 본 패키지의 간선에 testkit을 더한다. 통합 패키지끼리 공유할 수 있는 곳은 `test/integration/runtime`의 공통 적합성 컴포넌트뿐이다. 통합 하네스는 고정 도구를 실행할 수 있다. 배포 패키지의 `test/`·`tools/` import는 금지한다. |

| 금지 간선 | 판정 기준 |
|---|---|
| 도메인 → 어댑터·전송·조립·생성물 | 도메인은 불변 모델·포트·공통 리프·순수 계획기를 쓴다. I/O와 SDK는 경계에서 끝낸다. |
| 어댑터 → 다른 어댑터의 내부 또는 호출자의 조립 | 포트를 구현하고 구체 구현의 선택·주입은 조립에서 한다. 업무 역할이 구체 어댑터를 가져오는 경로도 거부한다. |
| 에이전트 → CP·저장소·관리 REST·CP 공급자, CP → 노드 런타임 어댑터 | 배포 진입점의 직접 의존과 전이 의존을 검사한다. |
| 담당 경계 밖 → 생성 SQL·생성 REST, signer → 생성 에이전트 타입 | 생성 타입은 각 경계에서만 쓰고 signer는 `workcodec`을 사용한다. |
| 런타임 계획기 간 교차 참조, 공통 리프 → 업무 계층, 도메인 순환 | 계획기는 공유 모델·포트로 통신하며 같은 도메인 계열의 하위 패키지는 동일 원칙을 적용한다. |
| 제품 → 시험·개발 도구, 비공통 통합 패키지 간 교차 참조 | 테스트가 공용 testkit·런타임 적합성을 쓴다. |

도메인 DAG는 audit/policy → identity/plans → operations → 업무 조정 순서로 쌓는다.
import는 소비자에서 선행 패키지 방향이다. identity와 plans 사이 직접 import는 없다.
trust는 identity, placement는 inventory, releases는 placement·plans·operations를 가져올 수 있다.
supply·routing·providers는 plans·operations, secrets는 plans, observability는 audit·operations, recovery는 identity·trust·operations를 가져올 수 있다.
허용된 도메인 하위 패키지는 컴포넌트 안에서 같은 규칙을 따른다. 새 하위 패키지는 arch-lint의 미등록 검사로 검증한다.

import 경계는 `.go-arch-lint.yml`과 golangci depguard 두 설정으로만 집행한다. `make arch-lint`가 `-tags=integration`으로 `go-arch-lint check --arch-file .go-arch-lint.yml`을 실행하고, `make lint`가 depguard를 포함한 golangci-lint를 실행한다. PR CI의 `lint` 잡이 `make lint vet arch-lint`로 둘을 돌린다. 두 설정과 Go 그래프를 §2·§8.1에 따로 대조하던 검사는 2026-12-13 CI 개편(`e6e6fb73`)에서 제거했다. 따라서 두 설정이 이 절의 원칙을 직접 표현해야 한다. 허용 범위를 넓히거나 필수 차단 규칙을 완화할 때는 결정 로그에 먼저 기록한다.
`internal/testkit`은 시험 대역과 DinD·호스트 K·DB 하네스를 제공한다. 여기서 testcontainers·Docker SDK·K SDK·pgx를 가져올 수 있고, depguard는 제품 파일에서 testkit import를 거부한다.
`make arch-lint`의 `tools/quality/binary-deps.py`는 세 배포 진입점의 `go list -deps -json`으로 testkit·시험·개발 도구와 금지된 전이 의존을 별도로 검사한다.
에이전트가 CP `internal/ports` 루트·저장소·REST·CP 공급자 어댑터(`cloudflare/`·`tailscale/`)를 가져오면 실패한다. 공급자 SDK는 제품에서 링크하지 않는다.
공유 코덱은 protobuf 메시지만 참조하며 Connect 서비스 타입이나 CP 업무 패키지를 가져오지 않는다.
공통 발신·argv 정책은 depguard·forbidigo에 연결한다. (D-045·D-066)
로컬 SQLite 드라이버의 `database/sql` 연결은 `internal/agent/journal/sqlite.go`에 한정한다. PostgreSQL은 pgx를 쓴다.

## 3. 핵심 포트와 조립 시그니처

아래 블록은 계약용 Go 서명이다.
실제 구현의 반환 타입은 SDK 대신 정의한 불변 모델·공유 작업 값을 사용한다.
`TenantScope`와 `InstallAction`은 신원·인가 단계나 복구 승인에서만 만들어진다.
`Subject`의 식별자·범위·대상은 문자열 요청에서 바로 옮길 수 없다.
선택 값과 "설치/조직/프로젝트/환경" 구별은 타입의 생성 규칙과 §4의 SQL 제약이 함께 강제한다.

### 3.1 모델과 런타임

```go
// internal/platform/work
type ID [16]byte
type Digest [32]byte
type Generation uint64
type ResourceFence uint64
type ScopeKind uint8
type AgentRole uint8
type RuntimeKind uint8
type ActionKind uint16
type StepNumber uint32

type WorkKey struct {
    InstallationID ID
    OrganizationID ID
    OperationID ID
    Step StepNumber
    TargetID ID
}

type TargetRef struct {
    Kind RuntimeKind
    TargetID ID
    AgentID ID
}

type ResourceRef struct {
    ID ID
    Generation Generation
    Fence ResourceFence
}

type TypedAction interface {
    Kind() ActionKind
    Resource() ResourceRef
}

// internal/ports/runtime
type RuntimePlanner interface {
    Validate(ResolvedPlacement, CapabilitySet) Diagnostics
    Plan(ResolvedPlacement, Observation) (RuntimePlan, error)
}
type RuntimeExecutor interface {
    Capabilities(context.Context, TargetRef) (CapabilitySet, error)
    Observe(context.Context, TargetRef, ResourceRef) (Observation, error)
    Apply(context.Context, VerifiedEnvelope) (Receipt, error)
}
type RouteIntent struct {
    Resource ResourceRef
    Hostname ApprovedHostname
    Backends []RouteBackend
}
type RouteBackend struct {
    Endpoint ApprovedEndpoint
    Health BackendHealth
}
type BackendHealth struct {
    Kind ProbeKind
    Path string
    Port uint16
    HTTPSuccessMin uint16
    HTTPSuccessMax uint16
    Interval time.Duration
    Timeout time.Duration
    Weak bool
}
type RouteRenderer interface {
    Validate(RouteIntent, CapabilitySet) Diagnostics
    Prepare(context.Context, LastKnownRoute, RouteIntent) (PreparedRoute, error)
    Apply(context.Context, VerifiedEnvelope, PreparedRoute) (RouteReceipt, error)
    Observe(context.Context, ResourceRef) (RouteObservation, error)
}
type DataPlaneProbe interface {
    ProbePrivate(context.Context, ApprovedEndpoint) (Connectivity, error)
    ProbePublic(context.Context, ApprovedHostname, ExpectedService) (PublicProbe, error)
}
type Builder interface {
    Capabilities(context.Context) (BuilderCapabilities, error)
    Build(context.Context, VerifiedEnvelope, BuildIntent, BuildLogSink) (PublishedArtifact, error)
    Observe(context.Context, BuildRef) (BuildObservation, error)
}
type LocalJournal interface {
    Snapshot(context.Context) (JournalCheckpoint, error)
    Accept(context.Context, VerifiedEnvelope) (StoredReceipt, error)
    Complete(context.Context, WorkKey, TargetRef, Digest, Receipt) (StoredReceipt, error)
    Reconcile(context.Context, WorkKey, ObservedEffect) (StoredReceipt, error)
    ConfirmAck(context.Context, ReportAck) error
}
```

Docker·K·Swarm 계획기는 `internal/runtimeplan/{docker,kubernetes,swarm}`에 놓고 CP·노드가 공유한다. SDK를 쓰는 `RuntimeExecutor`는 노드 전용이다.
`Validate`와 `Plan`에는 부작용이 없다.
`Capabilities`는 런타임·버전·환경·전제·진단을 반환한다.
K는 선택한 라우팅 프로필, 컨트롤러·클래스, 검증한 API 가용성을 capability에 기록한다. Gateway 프로필에서 승인한 `ClusterPlan.gatewayName`·`gatewayNamespace`·`gatewayListener`를 커넥터 설정과 대조한다. 라우트 작업에서는 `signer`가 같은 값과 환경 네임스페이스를 `cluster_bindings`에서 채워 `ApplyRoute`의 7·8·9·12번에 서명한다. 커넥터 바인더는 네 값이 설정과 모두 같을 때만 받는다. HTTPRoute의 `parentRefs[]` 항목 하나에 서명값을 각각 `name`·`namespace`·`sectionName`으로 넣는다. `port` 없이 검증한 HTTPS listener 하나에 결속한다. HTTP listener의 HTTPS 리다이렉트는 운영자 Gateway가 맡는다. Gateway 네임스페이스의 Role은 그 Gateway 이름의 `get`·`watch`만 허용한다.
`verifyCluster`와 능력 확인은 GatewayClass의 `Accepted`, Gateway의 `Programmed`와 승인 listener의 존재·`protocol: HTTPS`·TLS `Terminate`(생략 시 기본값)를 본다. 해당 listener의 `ResolvedRefs`·인증서 참조, `allowedRoutes`의 환경 네임스페이스 허용과 위임한 호스트를 확인한다. 설정 불일치나 필수 확인 실패는 `E-RUN-002`다. 전환 성공은 그 Gateway와 `sectionName`이 일치하는 `status.parents[]` 항목의 현재 세대 `Accepted`·`ResolvedRefs`와 탐침으로 판단한다. `gatewayListener`는 Gateway API `SectionName` 형식을 따른다. [Gateway API v1.7.0 형식](https://github.com/kubernetes-sigs/gateway-api/blob/v1.7.0/apis/v1/shared_types.go#L692-L721)
Gateway와 운영자 TLS Secret은 환경 네임스페이스 밖에 둔다. 환경과 같은 네임스페이스를 사용하면 `gateway_tls_namespace`를 미확인으로 보고 배포를 막는다. 알파의 `allowedRoutes.namespaces.from: Same`도 거부된다. Ingress 적합성은 Gateway API CRD 없는 K에서 승인 IngressClass·컨트롤러와 환경 네임스페이스의 TLS Secret으로 확인한다. 두 프로필 모두 PSA `restricted`, 실제 CNI 집행, 시크릿 저장 암호화, 제한 RBAC와 운영자 cert-manager 증거를 요구한다. 커넥터는 이 증거를 세션 전에 한 번, 그 뒤 회차 시작부터 10분마다 다시 증명하고, 증거는 회차 시작 15분 뒤 만료된다. 저장 암호화 증거의 대조와 판정은 02 §6.4·03 §5.4를 따른다. (D-029 해석)

계획기와 서버 admission은 같은 워크로드 제약을 집행한다. 운영자가 `admissionregistration.k8s.io/v1`의 `ValidatingAdmissionPolicy`(VAP)와 바인딩을 적용하고 `kubernetes.io/metadata.name` 라벨로 환경 네임스페이스를 선택한다.

| 대상 | 계획기와 VAP의 CREATE·UPDATE 조건 |
|---|---|
| Deployment | 지정 워크로드 ServiceAccount, `automountServiceAccountToken: false`, 앱 컨테이너 하나. init 컨테이너·볼륨·`envFrom`·`valueFrom`·`nodeName`·`tolerations`·`imagePullSecrets`를 거부한다. |
| Service | `ClusterIP`만 허용한다. `externalIPs`와 `ExternalName`·`NodePort`·`LoadBalancer`를 거부한다. |

HTTPRoute의 위임은 운영자 Gateway의 listener와 `allowedRoutes`에서 확인하고 커넥터의 `ReferenceGrant` 생성을 금지한다. Pod 생성 kind나 Secret 쓰기 권한을 추가할 때는 같은 변경으로 계획기와 VAP를 확장한다. K 시크릿 전달(D-027)을 추가할 때 참조는 Deployment 이름에서 결정되는 해당 리비전의 버전 Secret 하나로 제한한다. Secret 쓰기를 열면 예약 이름의 `Opaque`만 허용한다. v0.3 Ingress 공개 전에 승인 IngressClass·위임 호스트·해당 환경 TLS Secret 이름을 검사한다. (D-029)

`cluster verify`(`verifyCluster`)와 능력 확인은 서버 버전 1.30 이상과 `admissionregistration.k8s.io/v1`의 `validatingadmissionpolicies` 리소스를 전제로 세 가지를 검사한다.

1. Deployment·Service VAP의 `failurePolicy: Fail`과 바인딩의 `validationActions: [Deny]`, 환경 네임스페이스 선택이 올바르다.
2. 커넥터 신원으로 제출한 `SelfSubjectAccessReview`에서 VAP·바인딩·네임스페이스를 변경할 권한이 모두 없다.
3. 커넥터 신원으로 제출한 다른 ServiceAccount의 Deployment와 `externalIPs`가 있는 Service의 서버 dry-run을 거부한다.

전제나 검사 하나라도 실패하면 조회만 허용하고 배포를 `E-RUN-002`로 차단한다. (D-015·D-029)

K의 세 검증은 목적이 달라 근거와 막는 주체를 나눈다. 새 서명 작업은 두지 않고, 롤아웃 단계 이름 `Verify`는 노드 작업을 따로 내지 않는다. 다중 환경과 Ingress는 별도 승인 모델이 생길 때까지 조회 전용이다. Ingress의 조회 전용을 풀려면 Ingress 전환 확인(02 §7.4)과 N-17 선택자 복원을 Gateway와 같은 수준으로 함께 갖춰야 하며, v0.1에는 넣지 않는다. (D-015·D-029 해석·보강)

| 검증 | 근거 | 기한 | 막는 주체 |
|---|---|---|---|
| 운영자 사전 검증(`verifyCluster`) | 승인 계획이 결속한 Gateway·listener·환경(이관 0133), 현재 세션 리스, `signer`가 기록한 커넥터 서명 관측 | 관측 25초 | `api`가 조회 가능·배포 불가(`E-RUN-002`)로 판정한다. |
| 롤아웃 후보 준비(`PREPARE`) | `signer`가 검증한 `PREPARE` 완료 영수증 | 작업 단계 기한 | `signer`가 `SHIFT`를 서명하지 않는다. 미결 전환은 `Held(result-unknown)`이다. |
| 전환 뒤 서빙(`SHIFT`) | 노드의 EndpointSlice·Gateway/HTTPRoute·Host/SNI 검증과 결과 영수증 | 전환 검증 기한 | 노드는 실패를 보고한다. CP는 확정 실패에서만 같은 작업의 후속 `SHIFT`를 서명해 이전 선택자로 되돌린다. 되돌릴 리비전이 없으면 선택자를 유지하고 `PartiallyApplied`로 끝낸다. 결과가 불명이면 후속 `SHIFT` 없이 보류한다. |

**관측 신선도(v0.1 제약).** 커넥터는 작업을 실행하는 동안 클러스터 검증 보고를 다음 주기로 미룬다. 그래서 Apply(봉투 만료·임대·30초 중 이른 기한) 동안 서명 관측이 25초를 넘을 수 있다. 그 사이 `verifyCluster`는 배포 불가이고 K 라우트 계획은 `E-RUN-002`다. 작업이 끝나면 밀린 보고가 곧바로 나간다. 쓰기는 커넥터가 효과 단계마다 클러스터를 다시 검증해 막는다. 25초와 증거의 10분 재검증·15분 만료(사용자 결정 #21)는 그대로다. (D-029 보강)

**선택자 복원(N-17).** 후속 `SHIFT`에는 같은 작업에서 검증한 최초 `SHIFT` 적용과 후속 서빙 확인 실패, 최초 전환이 바꾼 이전 리비전, 승인 리비전을 고르는 현재 선택자, 더 높은 펜스, 원래 계획 승인을 결속한다. 노드는 현재 선택자와 되돌릴 후보의 준비를 다시 확인한다. 복원 성공을 확인한 뒤 실패 후보를 퇴역한다. 첫 결속과 같은 리비전 재배포에 되돌릴 리비전이 없으면 `PartiallyApplied`이고, 서빙 대기 시간 초과를 포함한 불명 결과는 `Held(result-unknown)`이다.

**정책 증거의 범위(K-7).** cert-manager는 API discovery만 확인해 `Certificate` 상태와 발급·갱신을 증명하지 않는다. PSA는 승인 환경의 `restricted` 라벨까지만 확인한다. VAP와 CNI는 별도 dry-run과 차단 시험을 요구한다.

**제3 네임스페이스 증명(K-5, 사용자 결정 #21).** Namespace 목록의 resourceVersion에서 watch를 이어 받고 각 네임스페이스의 SelfSubjectRulesReview로 현재 커넥터 규칙을 대조한다. 불완전 응답·오류·승인 밖 권한·watch 공백에는 조회만 허용한다. 목록 변경 뒤 전수 검증을 갱신하며, 회차 시작부터 10분 재검증·15분 만료를 적용한다. 승인 Gateway 접근은 지정 객체 하나로 유지한다. [K-5 구현 요구사항](rulings/s3-k5-requirements.md).

K는 앱 서비스별 고정 Service 하나와 리비전별 Deployment를 사용한다. Deployment·Pod 템플릿의 `codename.example/revision`을 Service에서 선택한다. 내부 서비스 이름과 HTTPRoute의 backendRef는 고정 Service를 가리킨다. 현재 Deployment의 `observedGeneration`에서 원하는 복제본 모두 Ready이고 `updatedReplicas`와 `availableReplicas`가 원하는 수와 같아야 후보를 준비 완료로 본다.
IR-3 B는 후보 준비와 고정 Service 선택자 변경을 집행하고, IR-4 B는 순서와 복귀를 결정한다. 서명 `EnsureRevision.kubernetes_stage`의 `PREPARE`는 후보만 만들고, `SHIFT`는 `expected_active_revision_id`에 현재 선택자가 맞을 때 Service 선택자와 승인된 새 포트를 한 번 갱신한다. 빈 기존 리비전은 최초 결속에서만 허용한다. HTTPRoute 갱신은 0건이다. HTTPRoute는 라우트 자원(라우트 ID·`route_generation`)의 객체이고 라우트 작업의 `ApplyRoute`만 바꾼다. 배포 계획은 라우트 동작을 내지 않는다(§4.4 「K Gateway 라우트」). 안정 Service의 `kubernetes.io/service-name` 라벨로 EndpointSlice 전체를 읽는다. 슬라이스의 `endpointslice.kubernetes.io/managed-by`는 EndpointSlice 컨트롤러(`endpointslice-controller.k8s.io`)이고 `ownerReferences`의 Service UID는 안정 Service와 일치해야 한다. 준비된 endpoint의 `targetRef`와 실제 Pod UID를 대조하고 ReplicaSet 소유 관계를 따라 후보 Deployment UID까지 확인한다. 서명 직전에 후보 Deployment의 UID와 `observedGeneration`이 승인 대상과 현재 세대에 맞고, 준비 Pod가 승인한 양수 목표 수 이상이며, 준비된 endpoint의 Pod UID 집합이 후보의 준비 Pod UID 집합과 정확히 일치하고 비어 있지 않아야 한다. endpoint 포트 이름도 승인값과 일치해야 한다. 관측 중 UID·세대·집합이 바뀌거나 조건에 맞지 않는 옛 슬라이스가 남아 있으면 전환 검증 기한 안에 다시 관측한다. 커넥터의 환경별 역할은 Pod·ReplicaSet·EndpointSlice의 `get`·`list`·`watch`로 관측하며 기존 쓰기 권한을 사용한다.
EndpointSlice 판별, 현재 세대의 Gateway·HTTPRoute 조건, 라우트를 거친 Host/SNI 탐침을 함께 확인한 뒤 노드가 관측을 서명한다. HTTPRoute 조건과 탐침은 안정 Service를 backendRef로 가진 소유 HTTPRoute마다 본다. 그런 HTTPRoute가 없으면 EndpointSlice 판별만 한다. 이 관측으로 제품의 서비스 중 리비전(`Release.status.placements[].activeRevision`)과 전환을 확정한다(D-011 6항). Ingress 프로필도 같은 EndpointSlice 판별을 쓰고 승인한 컨트롤러 상태와 탐침을 확인한다. Host/SNI 탐침은 외부 도달 시각과 결과를 기록한다. 제품은 앱 응답에 리비전 헤더를 넣지 않고 리비전 환경 변수도 주입하지 않는다. 전환 직후에도 이전 Pod가 드레인 중에 응답할 수 있다. 요청별 리비전은 §4.1의 참조 픽스처에서 검증한다.
`signer`는 `SHIFT`·`RESTART`의 `expected_active_revision_id`를 다시 검증한 마지막 완료 `SHIFT` 영수증에서 정한다. 근거는 `signer`가 직접 검증한 노드 서명뿐이며 `worker`가 쓰는 배치 상태 표(`release_placement_states` 등)는 근거가 아니다. 미결 `SHIFT`가 있으면 새 `SHIFT`·`RESTART`를 보류한다. 기존 의도의 영수증을 검증할 수 없으면 미결로 두고, 긴급 복구·신원 교체 뒤의 새 기준은 운영자 채택(§6.3, 사용자 결정 #20)으로만 정한다. 성공한 `SHIFT`가 없고 모든 `SHIFT` 의도에 검증된 실패 종결 영수증이 있으면(의도 0건 포함) 빈 기대값으로 서명한다. 이것이 최초 결속이다. 성공한 `SHIFT`가 없는 리소스의 `RESTART`는 `E-RUN-002`다(D-015 해석).
K는 `WorkloadSettings.required_node_labels`의 서명된 필수 라벨을 Pod `nodeSelector`로 렌더한다. 계획은 관측 라벨에서 조건을 충족하는 노드가 있는지 확인한다. 알파는 같음 비교만 지원하고 존재·부정·집합 연산자, 선호 배치, taint·toleration, 서버 pin은 계획에서 거부한다. 필수 라벨에 맞는 관측 노드가 없으면 계획 오류다. 노드의 Ready·cordon·taint는 계획을 막지 않고 배치 설명의 노드별 사유로 보인다(D-012 해석). Docker의 라벨 선택은 CP에서 끝내므로 Docker 작업의 이 필드는 비운다(D-015).
포트 이름별 최초 Service 포트는 유지하고 `targetPort`는 이름을 쓴다. 라우트가 참조하는 이름을 없애는 계획은 `E-REQ-006`으로 거부한다. 아직 완료되지 않은 최초 전환 자체를 실패로 종결할 때는 노드가 시도 전 선택자와 포트를 확인하며 불명은 보류한다. 완료 영수증이 있는 전환의 후속 서빙 확인 실패는 위 N-17의 CP 복원 `SHIFT`로 처리한다. 복원 성공 후 실패 후보를 정리한다. 검증에 성공한 이전 Deployment는 `drain_timeout_seconds` 뒤 `RetireRevision`으로 제거한다. 포트 없는 워커 서비스는 후보가 준비되면 이전 Deployment를 은퇴시킨다. (D-015)

**전환 전 실패 후보의 정리.** 전환 전에 후보가 실패할 수 있다. Docker는 `Verify`의 지속 준비 마감 초과나 실패 코드가 있는 `EnsureRevision` 완료, K는 `PREPARE` 실패다. 이 후보가 직전 서빙 인스턴스와 다른 (리비전, 재시작 순번)이면 같은 작업이 종결 전에 은퇴 단계로 걷는다. Docker는 그 대상의 계획 `Drain` 단계(`RetireRevision`, 역할 `workload`)를 쓰고, `Shift` 단계에는 의도를 만들지 않는다. K는 `Retire` 단계를 쓴다. 은퇴 입력은 후보의 리비전·순번과 승인 drain 기한이며 입력 형식은 그대로다.

`signer`는 정상 drain의 근거와 별개인 정리 근거로 서명한다. 근거는 노드 서명과 `signer`의 서명 기록뿐이고 배치 상태 표는 쓰지 않는다. 확인하는 항목은 다섯이다.

- 같은 작업 `Prepare`의 검증된 `EnsureRevision` 완료(실패 코드 포함)
- 서빙 인스턴스가 아님
- 후보 완료 뒤 그 배치 라우트에 서명된 `ApplyRoute`·`SHIFT`의 백엔드에 없고, 미결 전환 의도도 없음
- 같은 (작업, 대상)의 `Shift`와 서로 배제
- 후보 완료보다 큰 자원 펜스

K 커넥터는 선택된 적 없는 리비전의 Deployment를 기한 없이 지운다. 선택된 적 없는 리비전은 선택자가 아니고, 전환 주석이 없고, drain 기록이 없는 리비전이다. 작업은 정리를 정산한 뒤 `Failed`로 끝나고, 정리의 보류는 D-055를 따른다. 은퇴 영수증이 없는 후보는 롤아웃 보존 목록과 GC 보호에 남는다. 같은 대상의 다음 롤아웃이 `Prepare` 전에 같은 근거로 걷는다. (D-012 해석 2026-12-07)

**잔여 회수와 미준비 보고.** 다음 롤아웃은 대상의 논리 `Prepare` 앞에서 잔여 후보를 은퇴시킨다. 단계 번호는 사설 풀 띠처럼 논리 `Prepare`에서 결정적으로 계산한 별도 물리 띠이고, `signer`는 그 번호를 그 대상의 `Prepare`로 해석한다. 근거 1은 「이전 작업의 검증된 `EnsureRevision` 완료, 그 뒤 은퇴 영수증 없음」으로 읽는다. 롤아웃 보존 목록의 원소는 (리비전, 재시작 순번, 만든 작업)이고, 롤아웃 체크포인트 JSON을 확장한 것이다. K 원소는 리비전만 쓴다. 정리와 잔여 회수의 봉투는 서명할 때 그 노드 세션 리스의 정책 세대로 결속한다(§7). CP는 Docker 후보의 Ready가 아닌 서명 보고도 `rollout_workload_evidence`에 저장한다. 지속 준비의 시계 재시작과 `user_health` 근거에 쓰고, `resource_observations`는 이 근거로 쓰지 않는다. (D-012 해석 2026-12-08)

K `RESTART`는 요청 리비전과 `expected_active_revision_id`, 현재 안정 Service 선택자가 같을 때 활성 Deployment의 Pod 템플릿 `codename.example/instance`만 갱신한다. 순번은 십진수이며 Deployment 선택자·Service·HTTPRoute는 그대로 사용한다. `rollingUpdate`는 `maxUnavailable: 0`, `maxSurge: 1`이다. 커넥터의 계획기 검사와 VAP가 이 템플릿 갱신을 허용하는지 시험한다. 현재 `observedGeneration`의 갱신·가용 복제본이 모두 준비되고 이전 템플릿의 Pod가 0일 때 완료를 서명한다. 여분 자원이 없으면 기존 Pod가 응답하는 동안 갱신을 대기한다. 기한 초과나 검증 실패 때는 직전 라벨 값을 결속한 `RESTART`로 복귀한다. 이전 템플릿이 순번 0을 키 부재로 나타냈다면 그 형태를 복원한다. (D-054)

`Apply`는 검증기가 만든 `VerifiedEnvelope`에서 결속된 `TypedAction`을 읽는다. 서명 동작은 `work.proto`의 Action 10종이며 CP와 노드는 같은 `runtimeplan`으로 실행 단계를 계산한다. Docker 정지·빈 소유 네트워크 제거는 `RetireRevision`의 실행 단계다. 볼륨은 보존하고 삭제 API는 알파에서 제공하지 않는다. `DockerRemoveVolume`은 testkit의 격리된 시험 정리에만 쓴다.
Docker `Prepare`는 검증한 타입 입력의 후보를 마지막 정상 파일과 같은 파일시스템의 감시 폴더 밖에 쓴다. `Apply`는 감시 경로에 원자적으로 rename한다. `RouteReceipt`는 적용 시각, `RouteObservation`은 데이터 평면의 실제 준비 시각을 기록한다.
**서빙 인증서 관측.** 라우트를 탐침하는 노드(D 에지 에이전트, K 커넥터)는 라우트 호스트 이름을 SNI로 한 HTTPS 탐침이 체인과 이름 검증을 통과하면, 응답 leaf의 SHA-256·만료·SNI를 그 라우트의 `ResourceObservation.serving_certificate`(30)에 싣는다. 검증하지 못했으면 비우고 실패는 조건으로 보낸다. CP(`worker`)는 확정된 현재 라우트 세대의 관측이고 앞선 반영보다 새로울 때만 `routes.certificate_expires_at`을 쓴다. 라우트 세대가 오르면 새 세대의 관측이 올 때까지 비운다. 갱신된 인증서는 다음 관측으로 바뀐다. 발급자 쪽 저장소(Traefik ACME 저장소, K Secret)는 읽지 않는다. `tunnel` 노출은 비운다. (D-014 해석 2026-12-08, F-RTE-022)
후보 탐침이 실패하면 이전 정상 파일을 같은 방식으로 복구해 재탐침한다. 계획기는 서비스 `probes.readiness`에서 백엔드별 헬스 기준을 채운다. 명시 HTTP 경로는 200~399가 성공이다. Docker 기본은 TCP 연결 후 HTTP GET `/`가 500 미만이면 약한 준비로 표시한다. 응답을 따라 새 URL로 요청하지 않는다. 에지 에이전트가 서명된 집합 안에서만 백엔드를 제외·복귀시키고 Traefik의 자체 `healthCheck`는 렌더링하지 않는다. K의 명시 HTTP는 Pod `readinessProbe.httpGet`, 기본은 `tcpSocket`이며 기본 HTTP 관측은 공개 준비 판단과 보고에만 사용한다. IR-3 에지는 라우트별 인증 미들웨어와 동일 호스트 에이전트 검증기를 연결할 위치를 둔다(D-070, v0.4).
Docker와 K의 같은 OCI digest는 각 대상 capability를 확인하고, Swarm의 쓰기 호출은 `E-RUN-001`을 반환한다. (D-012~D-017, D-029, D-045)

### 3.2 영속성과 큐

```go
// internal/ports
type Repository interface {
    InTenantTx(context.Context, TenantScope, TxMode, func(context.Context, TenantTx) error) error
    InInstallTx(context.Context, InstallAction, TxMode, func(context.Context, InstallTx) error) error
}
type RLSSession interface {
    Scope() TenantScope
    PrincipalID() SubjectID
    TraceID() RequestID
}
type TenantTx interface {
    Session() RLSSession
    Plans() PlanRows
    Operations() OperationRows
    Trust() TrustRows
    Inventory() InventoryRows
    Workloads() WorkloadRows
    Routes() RouteRows
    Observations() ObservationRows
    Secrets() SecretMetadataRows
    Outbox() OutboxRows
    StepLeases() StepLeases
}
type InstallTx interface {
    Installation() InstallationRows
    Checkpoints() RecoveryCheckpointRows
    Identity() InstallIdentityRows
}
type PlanRows interface {
    GetForApply(context.Context, PlanID) (ChangePlan, error)
    Insert(context.Context, ChangePlan) error
    Consume(context.Context, ConsumeEvidence) error
}
type OperationRows interface {
    Get(context.Context, OperationID) (Operation, error)
    InsertAuthorized(context.Context, AuthorizedOperation) error
    SetPhase(context.Context, OperationID, LeaseFence, PhaseChange) error
}
type DispatchHandler func(context.Context, DispatchNotice) error

type Dispatcher interface {
    Dispatch(context.Context, DispatchRef) error
    Consume(context.Context, DispatchHandler) error
}
type TxBinder interface {
    WithDispatchTx(context.Context, DispatchRef, func(context.Context, DispatchTx) error) error
}
type DispatchTx interface {
    LockPending(context.Context) (DispatchNotice, error)
    Enqueue(context.Context, DispatchNotice) error
    MarkPublished(context.Context) error
}
type StepLeases interface {
    Acquire(context.Context, StepKey) (LeaseFence, error)
    Renew(context.Context, LeaseFence) (LeaseFence, error)
    Complete(context.Context, LeaseFence, StepReceipt) error
}
type PlanRegistry interface {
    Lookup(Action) (PlanHandler, bool)
}
type Audit interface {
    AppendInTx(context.Context, TenantTx, AuditRecord) error
    AppendDenied(context.Context, DeniedAudit) error
}
```

각 `*Rows`는 리소스별 타입 메서드를 둔다. 일반 `TenantTx`의 업무 호출자는 원시 SQL·중첩 트랜잭션·SQL 드라이버에 접근할 수 없다.
River v0.51.2를 worker에 조립한다. `DispatchRef`는 조직 ID와 outbox ID다. `DispatchNotice`는 작업 ID·단계 번호·신뢰 세대를 더한다.
worker 전용 `TxBinder`가 outbox의 pending 행을 잠그고 같은 `pgx.Tx`의 `Client.InsertTx(ctx, pgxTx, …)`에 전달한다.
삽입 뒤에 발행 표시를 쓰며, 오류 또는 표시 없이 반환하면 거래 전체를 롤백한다. 이미 발행했거나 미도래한 참조는 성공으로 반환한다.
큐 고유 키는 조직·outbox ID다. `Consume`은 역할 수명 동안 실행하고 각 콜백에는 취소 가능한 작업 컨텍스트를 부여한다.

`StepKey`는 조직·작업·단계·리스 보유자·신뢰 세대를, `LeaseFence`는 토큰·시도·만료·업무 digest까지 결속한다.
`StepLeases`는 `operation_steps`에서 취소·신뢰 세대·복원 잠금과 holder·fence·만료·digest를 CAS로 대조한다.
업무 결과 커밋 뒤 큐를 ACK한다. ACK 유실로 재전달되면 기존 완료를 확인하고 ACK한다.
폐기된 세대·취소는 `river.JobCancel`, 리스 경합·복원 잠금은 `river.JobSnooze`, 일시 오류는 큐 재시도 정책을 사용한다.
업무 완료와 큐 완료의 원자화가 필요한 경우 worker 저장소 안에서만 실행 중 job 및 River 콜백 컨텍스트를 `JobCompleteTx[*riverpgxv5.Driver]`에 넘긴다.
최소 `SKIP LOCKED` 큐는 동일 적합성 시험의 대조 구현이며 제품 빌드에서 제외한다. (§7, D-009·D-059, M0 A)

### 3.3 서명·에이전트·권한

```go
type WorkSigner interface {
    SignApprovedStep(context.Context, ApprovedStepRef) (SignedEnvelope, error)
    VerifyAndAdvanceJournal(context.Context, AgentCheckpointRef, SignedJournalProof) (JournalCheckpoint, error)
    VerifyBuilderEvidence(context.Context, ApprovedStepRef, SignedReport) (VerifiedBuildRef, error)
    SignCheckpoint(context.Context, AgentCheckpointRef, SessionChallenge) (SignedCheckpoint, error)
    SignSessionLease(context.Context, ApprovedAgentSessionRef) (SignedSessionLease, error)
}
type WorkVerifier interface {
    Verify(context.Context, SignedEnvelope, LocalTrust, LocalResourceState) (VerifiedEnvelope, error)
    VerifyCheckpoint(context.Context, SignedCheckpoint, LocalTrust, SessionChallenge) (VerifiedCheckpoint, error)
    VerifySessionLease(context.Context, SignedSessionLease, LocalTrust, AgentSessionRef) (VerifiedSessionLease, error)
}
type NodeIssuer interface {
    IssueApprovedIdentity(context.Context, EnrollmentRef, KeyProof) (Certificate, error)
    Renew(context.Context, AuthenticatedAgent, KeyProof) (Certificate, error)
}
type AgentSession interface {
    Identity() AuthenticatedAgent
    Send(context.Context, SignedEnvelope) error
    Receive(context.Context) (AgentFrame, error)
    Acknowledge(context.Context, CommittedReport) error
    Close(context.Context, SessionEndReason) error
}
type AgentSessions interface {
    Open(context.Context, PeerIdentity, HelloSnapshot) (AgentSession, HelloResult, error)
    VerifyReport(context.Context, AgentSessionRef, SignedReport) (VerifiedReport, error)
    CommitReportInTx(context.Context, TenantTx, VerifiedReport) (CommittedReport, error)
}
type Authorizer interface {
    Decide(context.Context, Principal, Action, ScopedResource, PolicySnapshot) (Decision, error)
    RecheckExecution(context.Context, OperationAuthorization, ExecutionBoundary) (Decision, error)
}
type StepUpAuthenticator interface {
    Begin(context.Context, HumanSession, ActionIntent, []Digest) (StepUpChallenge, error)
    Verify(context.Context, HumanSession, ChallengeID, MFAEvidence) (StepUpToken, error)
    ConsumeInTx(context.Context, TenantTx, HumanSession, ActionIntent, StepUpToken) (StepUpReceipt, error)
}
```

시계와 ID 인터페이스는 각각 `platform/clock`과 `platform/id`에 둔다. `ports`는 타입 별칭으로 재사용하므로 메서드 반환형의 타입 정체성도 동일하다.

```go
// internal/platform/clock
type Clock interface {
    Now() time.Time
    NewTimer(time.Duration) Timer
}
type Timer interface {
    C() <-chan time.Time
    Stop() bool
}
// internal/platform/id
type IDSource interface {
    New() (work.ID, error)
}
```

정책이 없는 `operationId`, 내부 동작, 스트림 재개는 거부한다.
인가 계산 또는 발급 확인 저장소가 실패하면 실행 승인·인가 캐시 쪽으로 강등하지 않는다.
`work_signing`, mTLS CA, 복구·백업 키를 서로 다른 키 용도로 묶는다.
포트 경계의 `KeyProof`와 `MFAEvidence`는 관리 API 질의나 일반 로그에 투영할 수 없다. (D-010·D-011·D-021·D-028·D-046)

### 3.4 시크릿·공급자·로컬 실행·MCP

```go
type SecretStore interface {
    StageInTx(context.Context, TenantTx, PlanRef, SecretPurpose, WriteOnlyValue) (StagedValueRef, error)
    PutVersionInTx(context.Context, TenantTx, ApprovedValueRef) (SecretVersionRef, error)
    ListMetadata(context.Context, TenantTx, SecretFilter) (SecretMetadataPage, error)
}
type SecretDelivery interface {
    SealForTarget(context.Context, ApprovedStepRef, SecretVersionRef, AgentRef) (SealedValue, error)
    WithProviderCredential(context.Context, VerifiedProviderAction, func(CredentialSink) error) error
}
type DNSProvider interface {
    CheckAccess(context.Context, ProviderAccountRef, ZoneRef) (ScopeReport, error)
    Lookup(context.Context, ZoneRef, Hostname) (ProviderRecordState, error)
    Reconcile(context.Context, ZoneRef, OwnedRecordIntent) (ProviderRecordRef, error)
    ReplaceOwned(context.Context, ZoneRef, []ExpectedRecord, []OwnedRecordIntent) ([]ProviderRecordRef, error)
    DeleteOwned(context.Context, ZoneRef, ProviderRecordRef, ExpectedRecord) error
}
type TunnelProvider interface {
    CheckAccess(context.Context, ProviderAccountRef) (ScopeReport, error)
    Ensure(context.Context, PlacementGroupRef, OwnedTunnelIntent) (ProviderTunnelRef, error)
    ApplyIngress(context.Context, ProviderTunnelRef, IngressIntent) (ConfigurationReceipt, error)
    Observe(context.Context, ProviderTunnelRef) (ConnectorObservation, error)
    Rotate(context.Context, ProviderTunnelRef, ApprovedStepRef) (RotationEvidence, error)
    DeleteOwned(context.Context, ProviderTunnelRef, OwnerProof) error
}
type TailnetProvider interface {
    CheckAccess(context.Context, ProviderAccountRef, TagSet) (ScopeReport, error)
    IssueOneOffKey(context.Context, EnrollmentRef, TagSet, time.Time) (*JoinMaterial, error)
}
type ProviderMaterialIntake interface {
    AcceptIssued(context.Context, ApprovedStepRef, SealedProviderMaterial) (SecretVersionRef, error)
}
func (*JoinMaterial) Consume(EnrollmentRef, JoinSink) error

type Egress interface {
    Do(context.Context, ApprovedDestination, BoundedRequest) (BoundedResponse, error)
}
type TriggerSource interface {
    ObserveApprovedRef(context.Context, SourceConnectionRef, ApprovedGitRef) (SourceRevision, error)
    AcceptDelivery(context.Context, VerifiedDelivery) (SourceRevision, error)
}
type HostUpgrade interface {
    VerifyCandidate(context.Context, TrustedMetadataRef, ReleaseRef) (VerifiedRelease, error)
    ApplyLocally(context.Context, LocalUpgradeAuthorization, VerifiedRelease) (UpgradeReceipt, error)
    RevertLocally(context.Context, LocalUpgradeAuthorization, UpgradeReceipt) error
}
type RecoveryWitness interface {
    Highest(context.Context, InstallationRef) (VerifiedCheckpoint, error)
    Advance(context.Context, VerifiedCheckpoint, NextRecoveryProof) (VerifiedCheckpoint, error)
    RecordPriorCPStopped(context.Context, InstallationRef, OperatorAttestation) error
}
type MCPToolRegistry interface {
    List(context.Context, ToolsetSelection) ([]ToolDefinition, error)
    Call(context.Context, ToolName, ToolInput) (StructuredToolResult, error)
}
```

`MCPToolRegistry`는 `client/mcp` 소유 인터페이스이며 서버 업무 포트로 이어지는 권한을 얻지 않는다.
`HostUpgrade` 구현은 로컬 실행 경계에만 연결한다.
`TriggerSource`, `RecoveryWitness`는 QA의 사설 진입·복구 결정에 맞춰 방식을 바꾸더라도 호출자가 재작성되지 않는 확장점이다.
`ExpectedRecord`는 존·호스트·타입·예상 값·소유 표식을 담는다. `EnrollmentRef`는 작업·노드 ID이며 `JoinSink`는 보호된 일회 전달에 사용한다. 공급자 입력은 이미 인가한 계정·존·태그·목적 참조를 사용하고, 평문은 worker의 `WithProviderCredential` 경계에만 남는다. `ProviderMaterialIntake`는 §8.2의 API 암호문 접수 포트다. `SealIssued`의 입력 버전 참조와 `SealedProviderMaterial.Version`은 승인 단계에 미리 결속된 같은 `SecretVersionRef`다. (D-021, D-036, D-046~D-047, D-059, RT-004·005·009)

### 3.5 타입 소속과 단일 코덱

| 타입 또는 이름군 | 패키지 | 소유 회차 |
|---|---|---|
| ID/Digest/Generation, WorkKey, 표면 없는 대상·자원 참조 | `platform/work` | IR-0 A |
| WorkInput·SignedEnvelope·WorkReceipt·Hello 계열 와이어 형식 | `gen/agent/v1`가 원천, `workcodec`는 제한된 핸들 제공 | IR-0 A, IR-2 계약 검증 |
| VerifiedEnvelope·Receipt/Outcome·Observation·계획 입력·CapabilitySet·RouteIntent·BuildIntent·LocalJournal 입출력 | `ports/runtime`, 타입 있는 값 참조와 코덱 핸들 | IR-0 A/IR-3 |
| TenantScope·InstallAction·SubjectID·ChangePlan·ConsumeEvidence·AuthorizedOperation·승인과 정책의 작업 값 | `internal/model` | IR-0 A, IR-1 C(공통 모델), IR-1 B(계획 업무 로직) |
| TenantTx·InstallTx·*Rows·TxBinder·DispatchRef·LeaseFence·ApprovedStepRef 등 저장·인가·공급자 경계 및 Ref/Intent/Observation | `internal/ports` 및 필요한 불변 입력은 `internal/model` | IR-0 A, IR-1/2 동결 |
| 비밀 값·증거 핸들 | `platform/secretvalue` | IR-0 A |
| `Clock`, `Timer`, `IDSource`와 공통 시계·ID 구현 | `platform/{clock,id}` | IR-0 B |
| CLI/MCP ToolName·ToolInput·StructuredToolResult | `client/mcp`, 입력/출력은 생성 REST DTO 투영 | IR-6 B |

단일 정규 코덱은 `internal/workcodec`이다. `protoreflect`의 생성 descriptor로 규범적 필드 순서·타입·oneof·정규 바이트를 검증한다.
실행 동작별 순수 DTO나 필드 번호 표를 다시 만들지 않는다. Go의 결정적 Marshal은 독립 참조 벡터에만 쓴다.
signer·실행기·저널은 코덱의 타입 있는 값을 쓰고, agentwire는 Connect 프레이밍과 세션 전달을 맡는다. 생성 enum에서 내부 동작·조건으로의 변환과 미지 값 거부는 `workcodec` 한 곳에서 한다.
Receipt는 관측 확인·거부·효과 불명과 안정 코드를 구분한다.

## 4. 공통 모듈과 데이터 모델

### 4.1 공통 구현 위치

각 행이 공통 구현의 단독 소유 위치다.
입출력 어댑터는 여기서 정한 값을 변환해 사용한다.

| 기능 | 공통 구현 위치 | 재사용 계약 |
|---|---|---|
| 오류 타입·안정 코드 | `internal/platform/errcode` | `errors.Is/As`, 안정 코드와 정제 필드만 있다. HTTP/CLI 색인은 등록표에서 투영한다. |
| 구조화 로깅 | `internal/platform/log` | `slog`와 고정 키. 본문·네이티브 런타임 문자열 등 비신뢰 필드를 공통 정제한다. |
| 마스킹·비신뢰 텍스트 | `internal/platform/redact` | ANSI·제어 문자·비밀 패턴·UTF-8 바이트 예산. 단계별 정제의 같은 규칙을 사용한다. |
| 비밀 타입 | `internal/platform/secretvalue` | 평문 소유·제로화·증명 핸들 한정. 일반 `Stringer`에는 가림 문자열만 허용하고 JSON·YAML 직렬화는 오류를 낸다. |
| 타입 설정 | `internal/platform/config` | 알려진 키·기본값·범위·파일 권한. 인증서·DSN 등 민감 값은 로거에 넘기지 않는다. |
| argv 실행 | `internal/platform/execargv` | 고정 프로그램, 허용 옵션·cwd·환경, 실행 시간·출력 제한, 필요시 stdin/전용 FD. |
| 기본 검증 | `internal/platform/validate` | UUID·DNS(ASCII 정규형, A-label 허용)·포트·경로·범위·크기. 도메인 검증도 같은 규칙으로 해석한다. |
| REST 미들웨어 | `internal/cp/rest/middleware` | 출처·TLS·추적 ID·요청 건수/미디어·인증·정제된 실패. 모든 관리 핸들러가 통과한다. |
| 클라이언트 REST 연결 | `internal/client/rest` | TLS, 요청 컨텍스트, 자격, 계약 Problem·NDJSON. 두 표면 모두 생성 클라이언트를 쓴다. |
| 페이지·재개 커서 형식 | `internal/cp/rest/pagination` | 키·시그니처·아이디 동률·스코프와 범위 검증. SQL/로그 검색은 자신의 행 표현만 전달한다. |
| HTTP 멱등과 Digest | `internal/domain/plans` | 정규 작업 인수·계획 digest·단일 적용 규칙. 분산 실행의 step fence는 `domain/operations`가 맡는다. |
| 기본 거부와 위험 | `internal/domain/policy` | 공통 작업 등록·범위·목적·보호 정책. 계획에서 분류한 동적 위험의 최댓값을 적용한다. `planAppRestart`는 `safe`가 하한이며 중단 대상이 있으면 `change`다. |
| 감사 이벤트 | `internal/domain/audit` | 필드 허용 목록·거절·동시 기록 원칙. transport 진단과 CloudEvents 업무 이력은 별도 입력이다. |
| 시간·ID·재시도 | `internal/platform/{clock,id,retry}` | 실제 시계·ID 생성, 지터와 총 예산의 공통 위치다. 현재 시각·새 ID가 필요한 도메인은 인터페이스로 주입받는다. |
| 외부 송신 | `internal/transport/egress` | 공급자·Git·웹훅·공개 프로브 네트워크 공통 검증과 TLS·응답 상한. |
| 에이전트 공유 작업 코덱 | `internal/workcodec` | 정규 인코딩·검증의 단일 위치. agentwire는 프레이밍만 한다. |
| 실행 가능한 시험 대역 | `internal/testkit/` | 가짜 시계·ID·거래·저장소 포트. 테스트 파일에서 주입한다. |
| 공유 시험 자료 | `test/fixtures/` | 합성 CA, RLS 2조직과 범위, 표준 OCI 앱의 응답 헤더와 빌드 ID → digest 표, 카나리. |

#### 표준 OCI 참조 픽스처 응답

`test/fixtures/`의 표준 OCI 앱은 시험 요청에 다음 HTTP 응답 헤더를 하나씩 보낸다(D-015 해석).

| 헤더 | 값과 출처 |
|---|---|
| `X-Codename-Fixture-Build-Id` | 이미지 빌드 때 고정한 식별자, ASCII `[a-z0-9][a-z0-9._-]{0,63}`. |
| `X-Codename-Fixture-Marker` | 하네스가 일반 `config`로 넣은 배포 표지, ASCII `[a-z0-9][a-z0-9._-]{0,63}`. |
| `X-Codename-Fixture-Instance` | 런타임 인스턴스 이름. Docker는 컨테이너 호스트 이름, K는 Pod 이름, 지원 시 Swarm은 작업과 대조한다. 1~253자의 ASCII DNS 이름 형식이다. |

픽스처의 빌드 ID → digest 표는 이미지 빌드·고정 단계에서 작성한다. 열은 `buildId`와 `imageDigest`(`sha256:<소문자 16진수 64자리>`)이며 한 빌드 ID에 digest 하나를 결속한다. `internal/testkit/`은 배포마다 (`buildId`, `marker`) → (리비전 ID, digest)를 저장해 응답과 승인 값을 대조한다. 인스턴스 이름은 같은 시각의 컨테이너 또는 EndpointSlice `targetRef` 등 런타임 관측과 교차 확인한다. 선택자 갱신부터 이전 리비전의 마지막 응답까지의 수렴 시간을 기록하고 드레인 종료 전 수렴을 확인한다. 평가자의 앱이 표지를 주지 않으면 목표 리비전이 서비스 중으로 보고된 뒤 첫 외부 HTTPS 성공으로 첫 배포를 측정한다.

### 4.2 PostgreSQL과 SQLite

CP DDL의 정본은 [0001_init.sql](blueprint/schema/0001_init.sql)이다.
PostgreSQL 주 버전은 18로 고정했다(M0 2026-12-03). 번들은 18.7과 §11의 OCI digest를 쓴다.
외부 DSN도 주 버전 18이다. 단일 쓰기 서버와 확인된 커밋의 무손실 장애 전환을 지원한다(D-071). 권한 준비는 기반 역할을 먼저 마련한다. 클러스터에 기반 역할이 없으면 superuser 또는 `CREATEROLE`과 `BYPASSRLS`를 함께 가진 자격이 필요하다. 조건을 충족하지 못하면 `roles.sql`과 `pg_restore` 전에 멈추고 DBA를 안내한다. DBA가 기반 역할을 사전 준비한 경우 대상 DB 소유자는 기존 속성 확인과 DB별 권한 준비를 맡을 수 있다. 복원 자격은 `codename_migrator`의 SET 멤버십을 갖는다(`INHERIT FALSE`, `SET TRUE`, `ADMIN FALSE`). 둘은 같은 로그인일 수 있다. DBA가 미리 준비했으면 실제 복원 연결에서 `SET ROLE codename_migrator` 실행, migrator의 DB CREATE, PUBLIC의 TEMP·CONNECT 회수, PUBLIC의 `public` 스키마 CREATE 회수, 기반 역할의 기대 로그인과 멤버십 옵션(§4.3)을 점검한다. CREATE만 위임받은 자격은 권한 준비에 쓸 수 없다. 점검 실패 시 `pg_restore` 전에 멈추고 원인과 수정 주체(DB 소유자 또는 DBA)를 표시한다. 비동기 복제 자동 전환은 지원 범위 밖이다.
SQLite는 노드의 실행 저널용으로만 쓴다. (D-008·D-009, DR-02-07, 기술 검증 §1)

| 영역 | 주요 행과 불변식 |
|---|---|
| 설치·신원 | installations·trust_checkpoints·trust_keys·users·human_sessions·step_up_challenges·recovery_codes. 호스트 첫 설치 토큰과 사용자 자격은 용도별 해시/HMAC로 보관한다. |
| 조직·역할 | organizations·installation_owners·memberships·projects·environments·project_grants. 설치 전용 백업은 설치 운영자의 조직 거래에서만 접근한다. |
| 인벤토리·노드 | servers·clusters·cluster_bindings·targets·agents·enrollments·agent_certificates·agent_identity_quarantines·agent_sealing_keys·revocations·agent_progress_checkpoints. 노드의 지정 역할과 승인 키를 따로 저장한다. |
| 스케줄·작업 | change_plans·approvals·confirmation_tokens·idempotency_keys·operations·operation_authorizations·operation_steps·resource_fences·signed_envelopes·work_receipts·outbox. plan ID당 수락 작업 한 개. |
| 앱·배치 | applications·services·placements·assignments·runtime_reservations·placement_groups·placement_group_grants·volume_claims. 활성 Docker 할당은 해당 배치 그룹과 대상 멤버십, 대상–서버 및 예약 복합 FK를 모두 충족한다. 효과 확인과 retire 뒤 그룹 변경을 허용하며, 과거 할당은 기존 group_id를 보존한다. |
| OCI·릴리스 | registry_accounts·source_connections·trigger_observations·trigger_observation_heads·deferred_github_triggers·build_pools·artifact_submissions·revisions·releases·release_target_states. 관측 전이와 앱이 바쁠 때 미룬 전이는 §12.3을 따른다. 활성/직전 정상은 앱이 같은 불변 리비전, 부분 실패는 대상별 실제 serving 상태다. |
| 도메인·공급자 | host_reservations·route_dns_challenges·routes·route_groups·provider_accounts·provider_zones·provider_tailnet_tags·tunnels·dns_records. 조직별 TXT 대기 행은 예약을 만들지 않는다. 전역 호스트의 단일 PK와 라우트↔예약 지연 FK를 동일 거래에서 확정한다. |
| 비밀·백업 | secret_refs·secret_versions·secret_payloads·staged_secret_values·tailnet_join_material·backup_destinations·backup_policies·backups. 값은 암호문과 목적·대상, 백업에는 암호화된 무결성 근거만 보존한다. |
| 관측·알림 | resource_observations·logs·log_spool_offsets·log_gaps·domain_events·audit_events·notification_*·installation_audit. 카나리·자격·임의 공급자 본문을 저장하지 않는다. |
| 노드 SQLite | `trust_state`, `journal_checkpoints`, `target_fences`, `work_receipts`, `last_known_routes`, `spool_cursors`. SQLite 쓰기와 로컬 자원 표시의 순서를 §6에 따른다. |

테넌트 인덱스는 `org_id`가 선두이며 자식 FK는 `(org_id, id)`부터 포함한다.
환경·앱 사이에 톱니가 있는 참조는 더 긴 키로 부모 범위까지 확인한다.
불일치한 FK·유일키의 원시 SQL 메시지는 외부에 공개하지 않는다.
조직·프로젝트·환경·설치 ID는 불변이다.
뷰/조인·연관 목록에도 동일 부모 범위를 적용하고, 복합 FK 순서와 인덱스는 `test-migrations`에서 검사한다.
핵심 이력은 시간과 불변 ID의 keyset 인덱스, 펜스·리스는 활성 조건 인덱스로 조회한다.

### 4.3 RLS 세션·프로세스 권한

```sql
BEGIN;
SELECT set_config('app.org_id', $1::text, true),
       set_config('app.subject_id', $2::text, true);
-- 같은 거래의 sqlc Queries.WithTx를 사용한다.
COMMIT;
```

`NULLIF(current_setting('app.org_id', true), '')::uuid`가 비어 있으면 테넌트 행을 읽거나 쓸 수 없다.
조직 행도 자기 ID에 같은 조건을 쓴다.
설치에서 이미 검증한 사람이 자기 조직 ID 목록만 찾는 데 `app.subject_id`의 별도 RLS 정책을 사용한다. 복원 대상 채우기의 로컬 복구 로그인은 설치 문맥에서 `organizations(id, installation_id)`를 열거한다.
설치·조직 선택과 구체 작업의 데이터 접근은 새 범위 거래로 넘어간다.
프로젝트·환경·앱 범위는 인가 자료형과 sqlc의 명시적 조건·복합 FK로 함께 강제한다.
트랜잭션 로컬 값과 검증된 UUID 바인딩만 쓴다. 취소된 요청은 독립 정리 예산으로 롤백하고 롤백 불명 연결은 폐기한다.
커넥션 풀 검증은 한 연결을 재사용해 성공·실패·취소 후 범위 누출을 각각 확인한다. (D-008, SEC-REQ-002)

| 자격 | 쓰기 | 읽기·검증 |
|---|---|---|
| `codename_migrator` | 스키마·마이그레이션 이력 | 설치 전용 로그인만 역할을 얻는다. |
| `codename_api` | 원하는 상태는 apply 및 승인 Operation 결속 거래(접수·마무리)에서만 쓴다. 계획·Operation과 근거(시스템 포함), Revision, 등록·사람 승인(신원 격리 해제 포함), 작업 접수 기록 INSERT와 공급자 검증 결과 최초 기록, 교체·복귀 승인 INSERT와 회수, 노드 폐기 적용의 `agents`·현재 봉인 키·인증서 `revoked_at`과 클러스터 해체의 `clusters.decommissioned_at`(NULL에서 시각으로 한 번)·네임스페이스 예약 삭제, 동작·의도 digest에 결속한 확인/MFA와 임시 입력 소비, 조직별 대기 TXT 증명, outbox, 웹훅 원문 INSERT, 감사 INSERT | 범위 DTO와 작업 접수 기록, 인증에 필요한 키 하나, tailnet 가입 값의 비밀 아닌 다섯 열, 조직 운영자용 격리 기록, 같은 계획의 임시 암호문, 설치 복구의 `cause`·`stage`·`emergency`와 허용 작업 판정용 `trust_generation`. 체크포인트 위치의 `installation_id`·`verified_at`은 DR 증거 표시와 `E-BACKUP-002` 판정에 쓴다. |
| `codename_worker` | 단계·리스·펜스·실행 상태·검증 관측, 영수증 처리와 웹훅 검증 표시, 보존이 끝난 수신함·웹훅과 만료된 미소비 입력 및 승인된 소유 DNS 정리, 작업 접수 기록 중 `provider_tunnel_work.connections_retired`와 발급 시도 번호·시각, 레지스트리 수집 예약(`registry_collection_claims`) INSERT와 `claimed_at`·`deleted_at` 갱신, 삭제를 확인한 digest의 `artifact_submissions` 행 삭제(제한 정책 `delete_collected_artifacts`), 큐·outbox, 감사 INSERT | 작업 접수 기록과 필요한 단계의 암호문·공급자 자격, 폐기·스코프 판정용 자격 열, 복제할 체크포인트 항목과 위치(자격 세대 `credential_generation` 포함), 복구 단계 판정용 `recovery_states`의 `installation_id`·`cause`·`stage`·`trust_generation`. 터널 관측, 백업 확인 시각, 아티팩트 보호 시각만 갱신한다. |
| `codename_signer` | 서명 결과, 검증한 노드 발급·노드 신뢰 세대 결속(`agents.trust_generation`)·저널·빌더 증거, 이력 역행 발급 잠금, 인증서 활성·겹침 시각, 전달 공개키 갱신, 교체 승인 소비, 등록 challenge와 신원 격리 최초 기록 INSERT, 체크포인트 항목 추가, 감사 INSERT | 아래 동작별 열, 토큰·세션·멤버십 폐기, 신원 격리, 조직 설치 ID·등록 발급 시각, 등록 ID로 제한한 토큰 색인, 해시 체인을 이을 체크포인트 항목을 독립 조회한다. 복구 단계 판정에는 `recovery_states`의 `installation_id`·`cause`·`stage`·`trust_generation`을 읽는다. 체크포인트 위치 조회는 거부한다. 수신함·영수증에서 가져온 노드 서명은 직접 검증한다. |
| `codename_gateway` | 영수증 수신함 INSERT만 | DB 읽기 0. 폐기·신뢰·발급 잠금·신원 격리의 판정은 역할 IPC로 받는다. |
| `codename_recovery` | 로컬 설치·예약·감사 INSERT, 설치 신뢰 세대·복구 잠금/단계·폐기, 복원 대상 채우기·제외. `checkpoint-unavailable`에서 공급자 계정이 가리키는 버전의 `secret_versions.revoked_at`에 폐기를 기록하고, 공급자 계정의 `active`는 끄기만 한다(`recovery_deactivate_only`). 복구 역할이 갱신하는 모든 폐기 열과 제외 표시는 되돌리기·덮어쓰기 없음(제한 정책). 계정 폐기는 설치, 조직 멤버십·프로젝트 권한 폐기는 조직 문맥에서 한다. | 복구에 필요한 식별자·상태 열, 대상 조직의 `organizations(id, installation_id)`, `agents.trust_generation` 및 MFA 확인용 `human_sessions(trust_generation, expires_at, recent_mfa_at)`, 해당 설치의 복구 단계와 대상. `awaiting-providers`에서 같은 신뢰 세대의 `recovery-provider-reissue` 계획·작업의 판정 열(`typed_input`은 참조만), 공급자 계정의 `credential_version_id`를 읽는다. 비밀·해시 열은 읽지 못한다. 로컬 복구 전용 로그인은 상시 CP에 배치하지 않는다. |
| `codename_backup` | — | CP 호스트 root의 로컬 덤프 전용. `codename`·`codename_queue`·`codename_migrations`의 USAGE와 모든 표·시퀀스의 SELECT만 갖는다. 이 역할의 `BYPASSRLS`로 모든 조직 행을 읽는다. |

기반 역할은 NOLOGIN·NOINHERIT다. `codename_backup`만 BYPASSRLS이고, 다른 기반 역할과 실제 로그인 모두 NOBYPASSRLS다. 배포와 합격 시험은 역할별 NOINHERIT 로그인·`SET ROLE`·고정 `search_path`를 쓴다. `pg_auth_members`에서 각 기반 역할의 멤버는 해당 설치에서 기대한 로그인과 정확히 일치하고, 멤버십 옵션은 `INHERIT FALSE`·`SET TRUE`·`ADMIN FALSE`다. PUBLIC의 DB CONNECT가 거짓인지 확인한다.

| D-059 허용표 범위 | 표 묶음과 정책 | 로컬 백업 도구 |
|---|---|---|
| 조직 업무와 이력 | 일반 표는 조직 범위 RLS와 위 역할을 따른다. River·goose 이력 관리는 migrator만 한다. | 읽기(덤프, 이력 포함) |
| ① 이름 예약 | API는 apply에서 조직 예약을 라우트나 클러스터 바인딩과 함께 확정하고 마무리 거래에서 지운 라우트의 예약을 반납한다. 네임스페이스 예약의 충돌 키·조직·클러스터·환경 열은 같은 조직의 조건부 갱신에서 읽는다. 수동 DNS 호스트 첫 결속은 §12.2의 TXT를 재검증한 뒤 토큰 소비를 같은 거래에 묶는다. `route_dns_challenges`의 조직별 7일 대기 행은 전역 예약이 아니다. 알파에는 결속 없는 영속 예약이 없어 worker에 예약 DELETE를 주지 않는다. 기존 소유 조직은 응답에 싣지 않는다. 설치 관리 호스트·예약어는 로컬 초기화·복구 도구가 등록한다. | 읽기(덤프) |
| ② 작업 배분 | `dispatch_organizations`는 설치와 조직별 다음 점검 시각만 보존한다. worker가 설치 문맥에서 찾아 별도 조직 거래를 연다. River 운영 표는 설치 범위의 전달 자료와 서비스 상태를 보존한다. | 읽기(덤프) |
| ③ 설치 신뢰 | 설치·발급 잠금·폐기 순번·체크포인트·검증 키·`recovery_states`·`recovery_targets`는 고정 설치 ID로 찾는다. 로컬 복구 도구만 설치 신뢰 세대를 전진시키며 해당 설치의 단계 행 전체를 읽고 쓴다. API는 단계 행의 표시용 세 열과 허용 작업 판정용 신뢰 세대, 체크포인트 위치의 설치 ID·검증 시각을 조회하고, 조직 행을 잠가 다음 폐기 순번을 배정한다. worker와 signer는 위 역할 표에 적힌 단계 판정 열을 읽는다. worker는 체크포인트 항목과 자격 세대가 포함된 위치를 읽고 signer는 항목을 읽고 추가한다. 로컬 복구 도구는 검증한 원격 뒷부분을 설치 범위로 `recovery_checkpoint_entries`에 INSERT한다. 기존 체크포인트 행은 수정·삭제할 수 없다. 복구 도구는 대상 표를 쓰고 api·worker·signer는 읽는다. 소비자는 순번 누락·역순을 발견하면 새 효과를 보류하고 원본을 대조한다. | 읽기(덤프) |
| ④ 감사 | 감사 쓰기는 설치 ID 또는 조직 문맥의 INSERT만 허용한다. 조직 감사 열람은 §5.1의 조직 전체 범위 인가를 사용한다. | 읽기(덤프) |
| ⑤ 자격·ID | API/등록 토큰 MAC, 훅 ID, 계획/작업 ID의 locator는 거래 한정 키 하나로 찾는다. 훅 ID는 소스 연결 UID와 같으며 소스 연결 apply 거래가 소스 행과 함께 색인 행을 쓴다(D-051 해석). `signer`는 `enrollment_id_lookup`에서 거래의 신뢰한 조직(`app.org_id`)과 `app.lookup_enrollment`가 함께 지정한 등록 하나만 읽는다. 제한 읽기는 위 역할과 RLS를 따른다. | 읽기(덤프) |

작업 접수 기록은 `provider_tunnel_work`·`provider_tailnet_work`·`tailnet_join_admissions`·`spec_route_work`·`provider_account_work`다. 공급자 검증 결과는 기존 `outcome`이 NULL일 때만 기록한다. `provider_tailnet_work.material`에는 비밀 아닌 문맥만 두고 발급 비밀은 `tailnet_join_material`에 결속한 암호문에 보존한다. API의 가입 값 메타데이터 조회는 `org_id`·`operation_id`·`server_id`·`expires_at`·`claimed_at`으로 제한한다. spec의 마운트 제거는 `spec_mount_remove`가 현재 승인 Operation과 적용 계획, 주체 및 조직·프로젝트·환경을 확인하는 거래에서만 허용한다.

API는 자격에서 얻은 키로 locator 한 행을 찾고 MAC·만료·철회와 허용 범위를 확인한다.
그 뒤 주체·조직·범위만 넘겨 조직 거래를 연다. 조직 힌트 없는 토큰 요청은 검증한 토큰의 조직 안에서 작업 ID를 찾는다.
여러 조직의 사람 세션은 ID 색인으로 후보 조직을 좁히고 검증한 멤버십으로 권한을 결정한다. 외부에는 범위 밖 ID도 없는 것으로 답한다.
확인과 MFA 증명 소비는 각각 고유 키의 INSERT 전용 기록이다. 프리뷰 회수 상태(v0.4)는 §14의 조직별 `revocations.sequence`를 쓴다. 프리뷰 회수 목록 변경과 조직 폐기 행 INSERT는 같은 거래에 둔다. (D-008·D-010·D-059·D-070)

`signer`의 권위는 API·signer·로컬 복구 도구가 쓴 행과 직접 검증한 노드 서명이다.
관리 작업은 정확한 세션 또는 토큰·인가 근거·계획 digest를 대조한다. 수렴은 apply 목표나 마지막 정상의 안전 정리, 일정은 승인한 정책·일정에 결속한다.
트리거는 승인한 (소스, 참조)의 관측 전이에 결속한다. worker 폴링·웹훅의 SHA는 작업 요청 힌트다.
트리거와 AI 빌드에서는 빌더 노드가 승인한 브랜치(후속 프리뷰는 같은 저장소의 PR)의 커밋 포함 여부를 직접 확인하고, 소스·참조·검증 커밋·이미지 digest를 노드 서명 영수증에 남긴다.
signer가 원본 서명을 재검증해 `verified_builder_evidence`를 쓰고, API가 리비전 접수 시 빌드의 이미지 digest와 연결한다.
worker가 제안한 단계·리스·관측은 독립 근거와 대조한다. signer는 원하는 상태와 승인한 그룹·환경에서 후보 대상을 재계산하고 대상과 현재 노드 신원·세대를 직접 비교한다. worker가 가진 할당·단계 행은 작업 참조이며, 등록된 복합 FK와 별도로 signer의 대상 재계산을 통과해야 한다. 완료 행은 원본 보고의 정규 서명 입력 `work_receipts.report_signing_bytes`·노드 서명·서명 ID를 보존한다. 원본 검증용 `report_digest`와 재전송 동등성용 `report_content_digest`를 함께 기록한다. 현재 세션·토큰·멤버십 철회는 제한된 원본 열을 직접 조회한다.
등록 승인은 CSR 지문과 사람 MFA 소비 증거를 요구하고, 저널 체크포인트는 signer가 노드 증명을 검증한 뒤 단조 증가시킨다. 복구 로그는 원본 폐기 열을 확인한 `signer`가 D-057이 위임한 전용 키로 추가한다. S-2b의 추가 ACL은 정확한 폐기 열·식별자 읽기와 설치·조직 범위의 처리 위치 쓰기로 제한한다(§8.3). API는 멤버십의 `revoked_at`와 ③의 폐기 순번·감사를 한 거래에 쓴다. (D-010 8항)

| 서명 동작 | 독립 권위로 읽는 관계와 열 | 실행 참조 또는 직접 검증 |
|---|---|---|
| 공통 인가 | `change_plans`의 주체·범위·동작·대상명·digest·정규 입력·상태·세대, `operations`의 수락 식별자·인가 종류·참조, `operation_authorizations`와 승인·소비, 조직·환경의 정책 및 설치 잠금, 자격·멤버십의 범위·폐기 | 단계·리스·펜스와 `operations.phase`는 현재 작업의 대조·거부에 사용한다. worker 표식만으로 권한을 열지 않는다. |
| `EnsureRevision` · `SetReplicas` · `RetireRevision` | 앱·서비스 스펙, 불변 Release·Revision, 승인한 배치·대상·그룹·환경과 재시작 발급 순번 | 재시작은 수락한 배치의 발급 순번, 되돌림은 대상의 직전 적용 순번, 은퇴는 지울 인스턴스의 적용 순번, 일반 배포·수렴과 `SetReplicas`는 대상의 적용 순번을 대조한다. 적용 순번과 마지막 정상 효과는 원본 노드 서명으로 확인한다. K의 기대 활성 리비전은 다시 검증한 마지막 완료 `SHIFT` 영수증으로 확인한다(§3.1, D-015 해석). |
| `ApplyRoute` · 터널 두 동작 | `routes`의 범위·host/port·노출/DNS/라우팅 모드·그룹·계정·승인 주소·세대·대기 Operation, `route_groups`와 터널의 그룹·계정·세대·커넥터 버전·삭제 Operation. K는 `cluster_bindings`의 환경 네임스페이스·Gateway·listener와 대상 매핑, 세션 결속 능력과 `kubernetes-gateway-route` 합의, 배치의 최초 결속(검증한 완료 `SHIFT` 영수증). K 의도는 역할 `cluster-connector`, 자원 라우트 ID다 | 인증서와 TLS 종단·원격 터널 ID·준비/삭제 단계는 worker 관측을 서명 권위로 쓰지 않는다. 외부 효과는 해당 노드 서명을 직접 검증한다. |
| `EnsureVolume` | 관리 볼륨의 소유 범위·대상·크기·접근 방식·세대, 서비스 마운트 경로·읽기 정책 | 볼륨 준비와 기존 writer는 서명한 관측과 대조한다. |
| `RunBuild` | 승인 소스·참조, 빌드 풀과 멤버, 레지스트리 주소·저장소·자격 버전 참조, 아티팩트 선언, 빌드 자격 전달의 대상(빌드 풀 멤버·`builder` 역할)과 허용 용도 셋(`source-key`의 `source-token`, `registry-push`, `build`) | 폴링 SHA는 힌트다. 빌더의 원본 서명에서 확인 커밋과 산출물 digest를 얻는다. |
| `DeliverSecret` · `ApplyAgentUpgrade` | 시크릿 참조·버전·목적·폐기와 활성 봉인 키 결속, 또는 승인 업그레이드 입력·대상·현재 신뢰 세대 | 봉인물은 승인된 전달 바이트와 대조한다. 평문·저장 암호문·자격 MAC 읽기는 거부한다. 노드는 업그레이드의 TUF 자료를 따로 검증한다. |
| 등록·보고·일정·신뢰 메시지 | 노드 신원, 등록 요청·MFA 결정·CSR·롤오버 결속, 복구 세대, 승인한 백업 정책·목적지·일정 | `work_receipts`·`resource_observations`·수신함은 정규 전상과 서명을 운반한다. signer가 신원·용도·세대·대상과 서명을 직접 검증한다. |

정확한 열 허용 목록은 DDL의 signer GRANT와 카탈로그 검사가 일치해야 한다. `environments` 정책과 `releases` 선언 열은 포함한다. `clusters` 전체와 worker 관측인 `routes.tls_termination/observed_generation`, `tunnels.remote_id/phase/observed_generation`, `assignments.retired_at`, `servers.isolation_degraded`는 제외한다.

### 4.4 트랜잭션과 마이그레이션 경계

1. `plan`은 검증한 DTO·권한·스냅숏에서 계산한다.
   DB 거래 하나에 계획, 암호화 입력 연결, 멱등 키 지문, 감사 수락을 넣는다.
   AI 계획 생성 거래는 `organizations.ai_write_disabled`를 `FOR SHARE`로 읽고 중지 뒤 새 쓰기는 `E-AI-001`로 거부한다. `disableAI`는 READ COMMITTED에서 조직 행을 먼저 갱신하고 다음 문장에서 미적용 AI 계획을 닫는다. 계획 정리를 먼저 실행하거나 REPEATABLE READ로 처리하지 않는다. SERIALIZABLE이면 생성 거래도 SERIALIZABLE로 하고 `40001`을 재시도한다. 킬 스위치는 정책 세대를 올리지 않는다.
2. `apply`는 멱등 조회·계획 행·정책과 대상 세대·승인 증거·동시 작업 상한을 검사한다.
   새 수락이면 1회 승인/확인 토큰/step-up 소비, 계획 전이, 업무와 승인 근거, 조직의 접수 순번 증가와 outbox를 원자화한다.
   재시작은 이 거래에서 배치 행을 잠그고 세대·계획 순번·배치 내 진행 작업을 확인한 뒤 `placements.issued_restart_ordinal`을 1씩 올린다. 발급 순번을 승인된 작업 입력에 결속한다. 멱등 재접수는 같은 작업과 발급 순번을 돌려준다.
   시크릿 값은 `app.stage_plan_id`에 해당하는 살아 있는 임시 행을 잠가 암호문을 버전으로 옮기고, 같은 거래에서 `consumed_at`을 기록하며 임시 암호문과 키 ID를 비운다. 복호화는 없다.
   커넥터 토큰 회전·tailnet 가입을 수락할 때 API가 시크릿 ID·새 버전 ID·용도·대상·단계 키를 승인 단계 입력에 결속한다. `ApprovedStepRef`로 이 문맥을 읽은 뒤에만 공급자 호출과 봉인을 시작한다.
3. 워커는 짧은 거래에서 업무 세대·취소·라이브 자격과 리스를 재검증한다.
   공급자 호출·빌드·스트리밍은 트랜잭션 밖에서 진행한다. 공급자 호출마다 짧은 승인 거래가 READ COMMITTED에서 첫 문장으로 `codename.trust` 공유 거래 잠금을 잡고 뒤 문장에서 발급 잠금·복구 단계·신뢰 세대·리스 펜스를 재확인한다. `operation_steps.provider_attempt`와 `provider_attempt_started_at` 기록 및 COMMIT을 보내기 전에 시작한 단조 시계 10초의 송신 시작 기한, DB 단절 처리는 §8.2를 따른다.
   결과 기록은 다시 범위 거래로 들어가 리스 CAS와 영수증·업무 전이를 묶는다.
4. 외부 부작용과 PostgreSQL 커밋 사이에는 재조정이 있다.
   큐 완료 플래그로 외부 효과를 추정하지 않고 §6·§7 계약에 따라 관측한다.
5. API는 outbox를 쓰고 worker의 Dispatcher가 River로 전달한다. `queue.Migrate`는 `codename_migrator`로 `codename_queue`에 `rivermigrate`를 적용하고 goose보다 먼저 상태별 부분 색인 세 개를 거래 밖에서 `CONCURRENTLY`로 만든다. [river-access.sql](blueprint/schema/river-access.sql)의 색인과 설치별 권한을 사용한다. 생성에 실패한 무효 색인은 같은 큐 이관 잠금 아래 재생성한다. 큐 잠금도 `pg_try_advisory_lock`을 재시도해 잡고 취소하면 푼다.
   `river_job`·`river_leader`·`river_notification`·`river_queue`에 FORCE RLS를 적용하고 worker에게 고정 설치 문맥의 DML 및 필요한 시퀀스·함수만 준다. `river_migration`은 마이그레이션 역할에 한정한다. (D-009·D-059)

영수증 수신함의 `processed_at`은 worker가 검증·정규 영수증 커밋 또는 거부 감사와 함께 DB 거래 시각으로 한 번만 쓴다. worker는 별도 조직 거래의 작은 배치로 처리 후 24시간이 지난 원시 프레임만 삭제한다. 미처리·최근·다른 조직의 행과 `work_receipts`의 정규 서명 입력·노드 서명은 보존한다.
수신함 프레임의 상한은 256 KiB(`receipt_inbox.frame`)다. 노드 와이어의 1 MiB 상한(D-054)은 전송 상한으로 두고, 수신함으로 가는 노드 보고(영수증·관찰·체크포인트)는 만들 때부터 256 KiB 안에 들도록 형식별 상한을 둔다. gateway는 이를 넘는 프레임을 거부 종료하고, 고정 사유 `inbox-frame-too-large`를 남긴다. 같은 프레임을 다시 보내도 받을 수 없기 때문이다. 이것은 신원 격리가 아니다. gateway의 DB 역할·조직 범위가 맞지 않는 것은 CP 구성 결함이다. 그래서 기동 점검에서 막고, 실행 중에 만나면 노드를 끊지 않고 `unavailable`로 끝내며 고정 사유 `config`를 남긴다. (2026-12-08 [판정](rulings/wave3-residuals.md))
웹훅도 같은 DB 시각·조직 경계로 표시한다. worker는 처리 시각부터 7일이 지난 원문·중복 제거 자료만 정리한다. (소스, 참조)별 관측 전이와 Operation은 별도 불변 근거여서 원문 삭제 뒤에도 남는다.

#### K Gateway 라우트

K 그룹 라우트의 HTTPRoute는 라우트 작업의 서명된 `ApplyRoute`로만 만들고 바꾸고 지운다(D-029 보강). [판정과 구현·시험 요건](rulings/k-gateway-route.md)

1. **계획**: 노출은 `edge`이고, 그룹은 클러스터 대상 하나와 승인 커넥터 하나다.
   - 커넥터가 `kubernetes-gateway-route`를 합의하지 않았으면 `E-RUN-001`이다. 02 A.7의 `routing.gateway`는 이 합의와 결속이 함께 있을 때만 충족된다.
   - 결속의 listener, 유효한 최근 검증, 배치의 최초 결속(첫 `SHIFT` 완료) 중 하나가 없으면 `E-RUN-002`다. CP는 listener 호스트 이름을 받지 않으므로, 호스트가 그 안인지는 3항의 커넥터가 본다.
   - 그룹을 바꾸는 변경은 `E-RUN-001`이다. 라우트가 가리키는 K 배치를 없애는 계획은 `E-RES-002`다.
2. **발급**: worker는 그룹의 클러스터 대상과 그 커넥터를 고른다. `signer`는 다음을 한다.
   - `cluster_bindings` 한 행에서 7·8·9·12번을 채운다.
   - 백엔드 하나(배치 ID, `port_name`, `port` 0)를 만든다. 11번과 S-3 세 값은 비운다.
   - 의도는 역할 `cluster-connector`, 자원 라우트 ID·`route_generation`, 펜스 세대×8+단계로 기록한다.
3. **적용**: 커넥터 바인더는 7·8·9·12번이 설정과 모두 같을 때만 받는다. 어댑터는 다음 순서로 적용한다.
   - 클러스터를 다시 검증하고 listener 호스트를 검사한다. 어긋나면 쓰기 없이 `Rejected`·`E-RUN-002`다(listener 밖 호스트는 필드 `gateway_hostname`).
   - 라우트 소유 표식의 HTTPRoute 하나를 서버 측 적용한다. `parentRefs[]`는 서명값이고, 백엔드 포트는 이름으로 찾은 안정 Service 포트다.
   - 제거는 그 HTTPRoute를 지운다.
4. **확인**: 관측에 부모 `sectionName` 조건, Gateway `Programmed`, Host/SNI 탐침을 싣는다. 관리 DNS면 `RouteAddressEvidence`(§12.2)도 싣는다.
   - 확인이 실패하면 같은 Apply 안에서 쓰기 전 HTTPRoute로 되돌리고, 없었으면 지운다(D-055 7항의 보상).
   - 다시 읽어 복원을 확인하면 `Rejected`·`E-ROUTE-002`다. 남은 효과가 없으며 Docker 경로 복구(§3.1)와 같은 계약이다.
   - 복원이 실패하거나 확인할 수 없으면 `ResultUnknown`이다.
5. **롤아웃**: 배포 계획은 라우트 동작을 내지 않는다. `SHIFT`·`RESTART`·롤백은 HTTPRoute를 바꾸지 않는다(§3.1).
6. **삭제·이력**: 아래 삭제 절차를 쓴다.
   - 이전 세대에 서명한 대상의 확인과 CP 단독 삭제는 Docker 라우트와 같은 서명 이력을 본다. 곧 `step_signing_intents`의 `ApplyRoute` 의도다. 이력 색인은 두 역할을 덮는다(이관 0157).
   - 커넥터가 모두 폐기된 클러스터에는 §6.1의 폐기 대상 규칙을 쓴다.
7. **전환·직렬화**: K `ApplyRoute`는 전환 의도가 아니다.
   - 채택 대상이 아니고(§6.3), 앱 작업도 아니다(§7).
   - 결과 불명은 일반 보류 해제를 따른다.

#### 터널·라우트의 삭제와 DNS·노출 전환

1. API apply는 삭제 또는 DNS 전환을 승인 대상에 결속하고 라우트의 `pending_operation_id`·`pending_change` 또는 터널의 `delete_operation_id`와 새 세대를 기록한다. 해당 세대에서 같은 작업의 정리만 새로 허용한다. 기존 일반 프로브·서명 후보는 제외한다. DNS 전환이 확인되기 전 마지막 정상 라우트와 예약을 유지한다.
2. worker는 §12.2의 승인된 기존 계정·존·원격 ID·호스트·값·소유 표식을 다시 확인한다. 소유 레코드를 없앤 것이 확인되어야 대기 중인 라우트의 `dns_records` 행을 지울 수 있다. 터널은 승인된 라우트를 먼저 회수하고 서명된 커넥터 중지와 소유 터널의 부재를 확인한 후 같은 세대·커넥터 수 0의 `Deleted`를 기록한다. 증거가 불명확하면 작업과 원본 참조를 보류한다.
3. API는 같은 조직의 마무리 거래에서 apply가 남긴 작업 ID와 승인 digest·대상 범위·세대를 대조한다. 검증한 정리 결과가 커밋됐고 `writes_locked`가 거짓일 때만 승인한 효과를 쓴다. `Held` 또는 실패·취소된 작업, 근거가 어긋난 건은 보류 표시를 보존하고 진행 중이면 `Held`로 둔다. 삭제는 `route_groups`·라우트·호스트 예약을 함께 제거하거나 종료된 터널 한 행을 제거한다. DNS 전환은 기존 관리 레코드가 정리된 뒤 승인한 모드·계정으로 바꾸고 보류 표시를 함께 없앤다. 아직 한 번도 배포되지 않은 수동 DNS 에지 라우트는 정리할 효과가 없음을 확인한 apply에서 바로 지울 수 있다. 이미 마무리한 같은 작업의 재호출은 멱등 성공이며 최초 커밋의 감사에 작업 ID와 원 주체를 남긴다.

DNS 행은 관리 모드·계정과 복합 FK로 묶고, 터널의 배치 그룹 유일키는 마무리 커밋까지 유지한다. FK로 남은 라우트·DNS·예약을 확인하고 일괄 삭제를 연쇄 FK에 위임하지 않는다. 앱 삭제는 승인된 소유 라우트를 같은 절차로 회수하며 보관된 앱의 이름 점유·볼륨·이력은 유지한다. D-059 8항 보강(승인 Operation 결속 거래)을 따른다.

Docker의 `edge`↔`tunnel` 전환은 아래 두 거래 경계에 둔다. 같은 계획에서 DNS 모드·계정을 바꾸거나 `external`을 섞는 요청은 거부한다. 관리 DNS의 터널과 존은 같은 Cloudflare 계정이어야 한다.

운영자 채택 뒤 첫 후속 작업으로 노출 프로필을 교체하는 요청은 §6.3에 따라 `E-RUN-002`로 보류한다. `pending_change=exposure-change`를 기록하거나 경로 준비를 시작하기 전에 이 조건을 확인한다.

1. apply는 승인된 라우트의 새 세대와 `pending_change=exposure-change`, 작업 ID, 새 노출 모드와 해당 터널·계정 참조를 기록한다. 원래 `spec.exposure`와 예약은 유지한다. 승인 입력에 기존 레코드의 소유 ID·값·TTL과 교체할 값을 결속하고 worker가 공급자에 다시 대조한다. IR-5 C가 작업을 소유하고 IR-5 B의 인증서 선발급·에지 탐침을 사용한다.
2. worker가 §12.2에 따라 새 경로를 준비하고 DNS 교체·검증·이전 TTL 경과·이전 경로 철거를 순서대로 입증하면 API가 같은 승인 Operation의 마무리 거래에서 새 모드와 참조를 확정하고 보류 열을 비운다. 응답이 유실되면 같은 작업과 공급자 관측을 재대조하고, 효과나 복원을 확정하지 못하면 두 경로를 보존한 채 `Held`에 둔다.

`check-contracts`는 실제 마이그레이션을 빈 PostgreSQL에 올려 `pg_class`·`pg_proc`·`pg_roles`·`pg_namespace`를 검사한다. `UPDATE`·`DELETE` 역할의 SELECT 권한과 RLS 정책을 대조한다. 열 제한 표에서는 `WHERE`·`RETURNING`·`ON CONFLICT`에 참조하는 키와 상태 열만 부여하고 실제 문장으로 검증한다.
다섯 전역 경로의 RLS/FORCE, `security_invoker=true`인 뷰, 미승인 SECURITY DEFINER 0건과 실행 역할의 객체 소유·BYPASSRLS·마이그레이션 역할 상속 0건을 검사한다. `BYPASSRLS`가 있는 Codename 기반 역할은 `codename_backup` 하나이며 세 스키마 USAGE·모든 표와 시퀀스 SELECT·동일 기본 권한이 정확히 맞아야 한다. 이 역할 자체의 소유·상속·쓰기·DDL 권한은 0이다. [표 이름 검사](blueprint/verification/check-db-registry.py)와 [카탈로그 SQL](blueprint/verification/db-registry.sql)·TSV는 02 A.5.1, 부록 D의 등록 인계 및 실제 권한을 대조한다.
단계 쓰기는 설치별 공유 거래 잠금 `hashtextextended('codename.trust:' || installation_id::text, 0)`을 잡고, 신뢰 세대·쓰기 보류 전이는 같은 키의 배타 거래 잠금을 잡는다. 취소는 작업 행 잠금으로 순서를 정한다.
공유 잠금 아래 `writes_locked`는 `restore_locked OR upgrade_failed_locked OR (issuance_lock_reason IS NOT DISTINCT FROM 'cp-history-regressed')`로 계산한다. 새 쓰기·효과·서명 전에 적용한다. 일반 인증서 발급은 별도로 `issuance_locked`도 확인한다. 복구 단계가 진행 중이면 그 단계의 허용 작업만 예외다. 앞 단계의 허용은 뒤의 허용 단계에도 남는다.

업그레이드 보류 중 API가 허용하는 쓰기는 세션 갱신·로그아웃, step-up을 거친 토큰·세션 폐기와 그 흐름의 step-up 시작·검증·증명 소비, 로그인 시도 정리, 감사 기록이다. 검증이 남기는 재사용 방지 기록(알파는 사용자 행의 마지막 TOTP 단계)도 허용한다. 보류 중 사용자 행 갱신은 이 기록만 받고, 계정 이름·비밀번호·MFA 비밀·자격 세대·비활성 가운데 하나라도 바뀌면 `E-PLATFORM-002`다. 새 step-up 도전은 허용 목록의 폐기 동작에 묶인 것만 만들고, 다른 동작의 도전 생성은 `E-PLATFORM-002`다. step-up을 요구하는 동작의 범위는 그대로다(D-058 해석). 로그인·세션 생성, 토큰 발급, 사용자·MFA 변경, 확인·복구 코드 소비, 조직 쓰기는 `E-PLATFORM-002`로 거부한다(IR-6 D). IR-5 E가 이 원인별 목록에 QA16-002의 단계별 목록을 합쳐 복원 잠금과 이력 역행에도 API 게이트를 적용한다. 그때까지 복원 잠금과 이력 역행의 효과는 worker와 signer가 차단한다.

| 현재 복구 단계 | 이 단계에서 추가로 허용하는 작업 |
|---|---|
| `awaiting-administrator` | 비활성화되지 않은 관리자의 로그인·MFA·새 신뢰 세대에 결속한 세션 생성 |
| `awaiting-nodes` | `recovery-node-reapproval`로 복원 DB에 있던 미제외 노드의 복귀 등록 토큰 발급, 요청 접수, MFA 지문 승인, signer의 새 세대 인증서 서명 |
| `awaiting-providers` | `recovery-provider-reissue`로 미제외 계정 확인, 커넥터 토큰 회전·tailnet 가입 키 발급·`ProviderMaterialIntake` 접수 및 계정 활성화(§8.2) |

두 전용 작업 종류를 내부 작업 카탈로그에 등록한다. API가 승인 입력에 현재 설치·복구 원인·단계·신뢰 세대를 결속하고, Operation의 `trust_generation`과 연결한 계획 입력으로 확인한다. 공유 설치 잠금 아래 `api`는 접수 직전, `worker`는 단계 시작과 공급자 호출 승인 때, `signer`는 서명 직전에 `recovery_states`를 다시 읽는다. API의 설치 범위는 거래 문맥의 RLS가 적용한다. 설치·원인·단계가 결속과 일치하고, 그 단계가 작업 종류를 허용하며, 결속한 세대가 현재 세대와 같아야 진행한다. 두 전용 작업에서 `recovery_targets`에 제외된 대상을 거부한다. `exclude`와 공급자 접수는 같은 거래 advisory 키 `codename.recovery-target:<설치 ID>:<종류>:<대상 ID>`를 잡고 완료·제외 상태를 재확인한다. 재발급 호출 승인 거래도 신뢰 공유 잠금 뒤 같은 대상 키를 잡고 제외 상태를 읽는다. 제외 쪽도 키를 잡은 뒤 판정 열을 읽는다. 노드 재승인의 `agents` 갱신은 `revoked_at IS NULL`, 제외의 폐기는 새 신뢰 세대로 아직 재승인되지 않았음을 조건으로 한다. 뒤의 갱신이 0행이면 해당 전이는 실패다.
일반 apply·이전 큐 작업 재실행·노드 런타임 효과·다른 발급은 보류한다. 이력 역행 잠금 커밋 직후 새 접수·단계 시작·공급자 호출 승인·서명·리스 갱신을 멈춘다. 실행 정지는 잠금 전 발급한 `SessionLease`의 유효기간 안에 이뤄지므로 노드의 새 런타임 호출은 최대 30초 안에 멈춘다.
설치 관리자용 SQL의 순서는 ① 기반 역할 생성·검증([roles.sql](blueprint/schema/roles.sql), 멱등), ② DB별 권한([database-access.sql](blueprint/schema/database-access.sql), PUBLIC의 TEMP·CONNECT와 `public` 스키마 권한 회수, migrator의 CREATE), ③ 빈 이력·큐 스키마 생성([new-install-schemas.sql](blueprint/schema/new-install-schemas.sql), 새 설치만)이다. `codename_backup`에만 BYPASSRLS를 허용한다. goose는 `codename_migrations.goose_db_version`에 이력을 둔다.
설치 마이그레이션 실행기는 세션 잠금을 `pg_try_advisory_lock`으로 잡는다. 차단형 대기는 스냅숏을 쥐어 `CONCURRENTLY`와 감지되지 않는 교착을 만든다. 수동 실행은 진행 중 안내 뒤 짧게 재시도하며 취소할 수 있고, 타이머 실행은 그 회차를 건너뛴다. 잠금은 사전 점검부터 버전 기록과 사후 검사까지 유지하고 실패·취소에서도 푼다. 순서는 실행기 잠금 → `queue.Migrate` → goose → 버전 기록이다. 잠금 아래 전후 스키마와 binary 호환 범위를 검사한다.
일반 이관 SQL은 트랜잭션 안에서 실행한다. 기존 데이터의 온라인 색인 이관에서 `CONCURRENTLY`는 트랜잭션 밖에서 실행한다. 새 릴리스 이력 색인이 유효해진 뒤에 이전 색인을 제거한다. 온라인 색인 정리는 `LOCK … NOWAIT`로 겹친 뒤 실행을 `55P03`으로 끝내고, 최종 색인이 무효면 `55000`으로 끝낸다. 이 경우 버전은 기록하지 않는다. 실행기는 다른 실행이 끝난 뒤 재시도하라고 안내한다. 운영 이관은 실행기만 돌린다. 청사진 `0001_init.sql`은 새 설치의 완성 스키마다. 이미 적용한 구현 파일은 보존하고 청사진 DDL의 열·제약·권한·정책 변경을 같은 회차에 증가 순번의 가산 이관으로 옮긴다. 바뀐 권한은 `REVOKE`와 `GRANT`를 함께 적는다.
회차 종료는 이전 판 DB에 가산 이관 사슬을 끝까지 적용한 카탈로그와 새 설치 카탈로그가 같은지 검사한다(D-059 9항 (나)). 표·열·형식·제약, 역할별 표·열 ACL, RLS·FORCE 및 정책을 대조한다. 청사진 기준에는 기존 구현 0002·0003의 인증 세대·계획 펜스와 0004의 공급자 암호문 digest가 들어 있다.
최초 DDL의 Down은 격리된 빈 DB에서 적용·철거·재적용을 시험하는 용도다.
실데이터 마이그레이션은 expand → backfill(체크포인트·재시도) → 두 버전 검증 → contract 순으로 진행한다.
파괴적 Down에서 운영 데이터를 삭제하는 실행 경로를 만들지 않는다.
이전 바이너리가 읽는 스키마 폭 안에서만 복귀하고, 호환 창 밖은 서명된 백업·재신뢰 절차로 전환한다. (D-021·D-036·D-045)

노드 SQLite는 WAL과 fsync 내구성 설정을 고정하고, 저널 용량을 초과하면 새 업무를 멈춘다.
스풀의 최신 기록을 버려야 할 때는 `LogGap`을 영속하며 영수증/신뢰 기록 예산을 침범하지 않는다.
SQLite 업그레이드는 단조 세대·수락 증거를 유지한다.
이전 바이너리로 돌아갈 때 해당 메타데이터를 알 수 없어도 삭제하거나 신규 쓰기로 해석하지 않는다. (D-011·D-023)

**Docker 워크로드 로그.** 에이전트는 자기가 만든 워크로드 컨테이너마다 Docker Engine 로그(stdout·stderr, 시각 포함)를 따라 읽어 런타임 스풀에 넣는다. 원천은 `EnsureRevision` 완료로 생기고 `RetireRevision` 완료로 닫힌다. 범위(앱·서비스·리비전·재시작 순번)는 그 단계의 저널 기록에서 정하며 컨테이너 라벨만으로 정하지 않는다. 운영자가 세션 구성에 적지 않아도 동작한다. 에이전트 재시작 뒤에는 스풀에 마지막으로 넣은 시각부터 다시 읽고 겹친 줄은 버린다. 다시 읽을 수 없는 구간은 `LogGap`으로 남긴다. 가림·제어 문자 제거·상한·역압력은 위 스풀 규칙과 같고, 로그 전송이 하트비트·영수증 자원을 쓰지 않는다. 세션 구성의 고정 로그 원천과 로컬 소켓 입력은 보조 입력으로 남는다. (D-022 해석 2026-12-08, F-OBS-001)

## 5. 공개 REST·오류·CLI 매핑

### 5.1 주소, 전제와 공통 규약

알파 공개 원천은 [openapi.yaml](blueprint/openapi.yaml)이고 경로는 `/api/v1`을 붙인 표의 URI다.
`x-stability: alpha`는 작업마다 명시한다.
리소스가 `beta`면 삭제 전 1개 마이너, `stable`이면 2개 마이너 및 최소 6개월을 유예한다.
선언 `apiVersion`은 `codename.example/v1alpha1`이며, 에이전트 protobuf 버전과 독립적이다.
자체 bundle을 다른 환경으로 가져올 때는 영향을 받는 기존 참조를 해당 환경에 허용된 `referenceMap` 대상으로 치환한다.
참조 매핑 누락, 자격 재입력 필요, 물리 볼륨 데이터 미포함은 계획에서 보인다. (D-007·D-023)

- GET 목록은 `pageSize` 기본 50·최대 100과 불투명 `pageToken`을 받는다.
  `items`는 항상 배열이다. 다음 페이지가 있을 때만 `nextPageToken`을 포함한다.
- 이력은 UTC `from` 포함, `until` 제외다. 이벤트·작업 조회의 미지정 구간은 최근 24시간, 요청당 최대 30일이다.
  일반 인벤토리 정렬은 `(created_at, uid)`, 이력은 `(occurred_at, id)` 혹은 `(created_at, id)`다.
  첫 페이지 상한·정렬·필터·스코프·주체·만료(15분)를 MAC으로 결속한다.
  커서를 신뢰 자격으로 쓰지 않는다.
- 정적 객체 `ETag`는 불투명한 강한 resourceVersion이다. 계획과 승인 조회의 태그는 큰따옴표를 포함한 `"sha256:<64 hex>"`다.
  `baseGeneration: 0`은 명시한 이름의 생성을 뜻한다. 기존 자원의 generation은 1부터이고 검증된 모든 효과 대상은 서버 측 세대 벡터로 보존한다.
- 쓰기 계획은 `201`, `ChangePlan`, `ETag`, 정식 계획 `Location`을 사용한다.
  적용은 `If-Match`와 `Idempotency-Key`를 요구하며 실제 수락 기록이 존재할 때 `202`, `Operation`, 정식 작업 `Location`을 반환한다.
  `If-Match`의 목록·약한 태그·별표는 지원하지 않는다.
- 일반 API는 목적별 관리 자격을 검증한다.
  초기 등록·만료 복귀와 작업 호출은 REST 관리 포트 밖의 protobuf 계약이다.
  첫 관리자 쓰기 두 작업과 설치 상태 조회는 같은 명세에서 Unix 소켓 전용으로 생성하고 관리 라우터의 허용 목록에는 추가하지 않는다.
- `codename status`는 사람 세션으로 `GET /api/v1/access`를 조회한다. `codename-server status`는 Unix 소켓의 운영자 자격으로 `GET /api/v1/bootstrap/status`를 호출해 온보딩 단계와 같은 `AccessStatus`를 읽는다.
  D-050과 02 A.3의 `AccessStatus` 비교 키는 `accessProfile`, `publicExposure`, `listenAddresses`, `listenPorts`, `managementTlsTermination`, `adminMfaConfigured`, `loginRateLimitEnabled`다. OpenAPI는 격리 프로필 `isolationProfile`과 관리 출처 `managementOrigin`도 필수로 요구한다. 상태·로그인·토큰 발급의 `publicExposure`가 참이면 CLI는 공개 경고를 표시한다.
  v0.2 웹의 상태 조회는 인증 경계를 02·05에 등록한 후 노출한다. 첫 관리자 생성은 설치 호스트 정책을 계속 적용한다. v0.2 웹의 SC-11은 첫 관리자가 생기기 전에 API를 부르지 않는 정적 안내 화면이다. 부트스트랩 작업을 관리 라우터에 열지 않는다(2026-12-08 [웹 UI v0.2 판정](rulings/web-ui-v02.md)).
- `POST /api/v1/auth/reauth`는 암호와 TOTP를 확인해 이전 사람 세션을 회수하고 새 `sessionToken`을 한 번 발급한다. 200의 `SessionRotated`는 세션 상태와 `publicExposure`를 평탄한 필드로 반환하며 `Cache-Control: no-store`를 쓴다. `GET /api/v1/auth/session`은 `SessionStatus`를 반환한다. (F-IAM-008, D-050)
- 쓰기 계획·멱등·작업 진척의 주요 상태는 §5.2와 §7에 따른다.
  내부 오류·원격 응답 원문은 공통 오류 형태로 정제한다.

모든 조직·설치 감사는 요청 주체를 남긴다. 사람은 사용자 ID, 토큰 요청은 토큰 ID이며 사람의 세션 ID는 자격 참조로 DB 행에만 둔다. 신원을 모르는 401 요약은 주체 없이 기록한다. 신원이 확인된 요청은 거부를 포함해 요청마다 한 행을 남기고 업무 거래에 같은 요청의 감사가 있으면 그 행을 쓴다. 주체 조직 내 판정은 `audit_events`에 쓴다. 거부 행의 대상 쪽 정보는 오류 코드, `operationId`, 형식이 유효한 요청 경로 ID로 제한한다. 거부한 업무 거래가 롤백되면 같은 조직의 별도 짧은 거래로 쓴다. 계획 서비스의 거부(`AppendDenied`)도 조직 감사 경계를 쓰며 도메인 기록에 요청 주체를 남긴다.
설치 범위 작업, 다른 조직 경로, 조직을 명시하지 않는 경로에서 대상이 없거나 주체 조직 밖인 경우는 `installation_audit`에만 쓴다. 있는 대상과 없는 대상의 404 감사 행 비교는 조직 경로에 적용한다.
신원 미확인 401은 설치 감사에 리스너·사유별로 1분마다 건수와 처음 출발지 주소 5개를 요약한다. 만료 자격도 1분 요약에 센다. 폐기 자격·비활성 사용자 401은 자격별 10분 창의 첫 사건을 401 응답 전에 별도 짧은 거래로 한 행 쓴다. 창 안의 나머지 건수가 양수이면 창이 닫힐 때 한 행 더 쓴다. 조직 토큰은 조직 감사, 사람 세션은 설치 감사에 남긴다. 감사 쓰기가 실패해도 401을 보내고 경고와 실패 계수를 남긴다.

1분 요약은 메모리에 모으므로 강제 종료 때 열린 창을 잃을 수 있다. API는 기동 때 설치 감사에 집계 시작 행을 쓴다. 정상 종료에서는 모든 처리기가 끝나고 열린 창을 모두 쓴 뒤 종료 행을 쓴다. HTTP 종료가 시한을 넘기면 종료 행을 생략한다. 다음 기동에서 종료 행이 없는 이전 시작 행을 발견하면 이전·이번 기동 시각을 담은 유실 표지 한 행을 쓴다. 설치 감사의 열람은 CP 호스트의 로컬 root가 맡는다(D-061).

로그인 거부(`startLogin`의 401)는 1분 요약과 「실패해도 401」 규칙의 예외다. 계정 유무와 관계없이 요청마다 설치 감사에 한 행을 응답 전에 같은 경로로 쓴다. 등록된 계정이면 그 계정을 주체 참조로 남기고, 없는 계정이면 주체가 없다. 이 쓰기가 실패하면 두 경우 모두 503(`E-PLATFORM-002`)이다. 쓰기 수는 로그인 시도 한도가 묶고, 한도를 넘은 시도는 비밀번호 확인 없이 429로 끝나며 표본만 남는다(D-047 해석, D-061 해석).
메모리의 요약 창은 모두 4096개까지 둔다. 폐기 자격 401의 창은 그중 4080개까지만 쓰고 16개는 신원 없는 401 요약 몫으로 남긴다. 창이 가득 차면 새 사건은 감사 행 없이 버리고, 버린 건수를 경고 로그와 누적 계수(`codename_authentication_audit_dropped_total`)로 남긴다. 폐기 자격 401의 첫 사건 쓰기나 창 끝의 요약 쓰기가 실패해도 같은 로그와 계수만 남는다. 이 둘은 감사 행이 남지 않는 한계다(D-061 해석).

### 5.2 오류 레지스트리

`application/problem+json`은 `type`, `title`, `status`, `detail`, `instance`, `code`, `requestId`, `retryable`을 보낸다.
`retryable`의 기본값은 코드마다 정한다. 같은 코드 안에서 발생 단위로 `true`로 바꿀 수 있는 사례는 오류 등록부에 닫힌 목록으로 둔다. 사례마다 고정 `detail` 문구를 둔다. 런타임 값은 넣지 않는다. 지금 사례는 `E-RUN-002`의 「관측 저장 대기」(D-015 해석 2026-12-08, N9) 하나다. 기계 분기는 `code`와 `retryable`로 하고, 종료 코드는 코드를 따른다. 사례를 이유로 새 코드를 만들지 않는다. ([N9 판정 보충](rulings/n9-transition-review.md#보충2026-12-08-retryable의-발생-단위-지정))
`type`은 `https://docs.codename.example/problems/<code>`, `instance`는 서버가 만든 `urn:uuid:<requestId>`다.
필요한 경우 `errors[].path`(JSON Pointer), `errors[].code`, `errors[].detail`, `remedies[].action`·`resourceRef`·`url`, 인가된 `operationRef`를 넣는다.
기계 분기는 안정 `code`와 HTTP 상태로 한다. `Accept-Language`는 사람 메시지에만 영향을 준다.
인가 실패는 대상 존재를 숨기는 같은 404로 정규화하고, 요청 ID에는 원본 본문과 자격을 넣지 않는다.
Connect는 `ProtocolProblem.code` 또는 unary 오류 메타데이터로 같은 코드만 쓰고 원시 인증서·레코드 원문은 전달하지 않는다. (D-024·D-044·D-046, DR-02-08·DR-05-03, [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html))

| 코드 | 의미 | HTTP | CLI | MCP |
|---|---|---:|---:|---|
| `E-REQ-001` | 잘못된 구문·헤더·필수 인자 | 400 | 2 | 도구 결과 isError |
| `E-REQ-002` | 범위·정렬·주체 또는 만료가 맞지 않는 페이지 토큰 | 400 | 2 | 도구 결과 isError |
| `E-REQ-003` | 요청 크기 초과 | 413 | 2 | 도구 결과 isError |
| `E-REQ-004` | 허용하지 않는 Content-Type | 415 | 2 | 도구 결과 isError |
| `E-REQ-005` | 허용하지 않는 Accept | 406 | 2 | 도구 결과 isError |
| `E-REQ-006` | 타입 검증·허용 필드·실행 전제 실패 | 422 | 1 | 도구 결과 isError |
| `E-AUTH-001` | 없거나 만료·무효·회수된 자격 | 401 | 3 | 도구 결과 isError |
| `E-AUTH-002` | 현재 대상·목적·범위에서 거부 | 403 | 3 | 도구 결과 isError |
| `E-AUTH-003` | 동작별 MFA가 필요하거나 증거가 사용·만료됨 | 403 | 3 | 도구 결과 isError |
| `E-AUTH-004` | 속도·동시성 제한, `Retry-After` | 429 | 1 | 도구 결과 isError |
| `E-AUTH-005` | 발급 접수는 됐으나 1회 자격 재출력 없음 | 409 | 5 | 도구 결과 isError |
| `E-RES-001` | 존재하지 않거나 숨겨진 자원 | 404 | 4 | 도구 결과 isError |
| `E-RES-002` | 리소스 세대·이름·동시 수정의 충돌 | 409 | 5 | 도구 결과 isError |
| `E-PLAN-001` | 강한 If-Match digest가 검토한 계획과 다름 | 412 | 5 | 도구 결과 isError |
| `E-PLAN-002` | 계획·승인 단계 만료 | 410 | 5 | 도구 결과 isError |
| `E-PLAN-003` | 승인에 결속한 대상 또는 정책 세대 변경 | 409 | 5 | 도구 결과 isError |
| `E-PLAN-004` | 같은 키로 서로 다른 인수가 들어옴 | 409 | 5 | 도구 결과 isError |
| `E-PLAN-005` | 다른 키로 이미 적용한 계획 요청 | 409 | 5 | 도구 결과 isError |
| `E-PLAN-006` | 적용에 If-Match 누락 | 428 | 5 | 도구 결과 isError |
| `E-PLAN-007` | 이 계획의 적용이 이미 거부됨 | 403 | 3 | 도구 결과 isError |
| `E-APPROVAL-001` | 유효한 사람 승인이 없음 | 403 | 7 | 도구 결과 isError |
| `E-APPROVAL-002` | 확인 토큰이 다른 범위·digest 또는 최대 건수에 묶임 | 403 | 3 | 도구 결과 isError |
| `E-APPROVAL-003` | 일회 확인 증거 소비됨 | 409 | 5 | 도구 결과 isError |
| `E-AI-001` | 조직 AI 쓰기 중지 | 403 | 3 | 도구 결과 isError |
| `E-AI-002` | 위험·toolset·명시 범위 불충족 | 403 | 3 | 도구 결과 isError |
| `E-AI-003` | 읽기·계획·적용·활성 작업 상한 | 429 | 1 | 도구 결과 isError |
| `E-MCP-001` | 로컬 도구 인자 불량 또는 제외 | — | 2 | 프로토콜 오류 |
| `E-MCP-002` | 보호된 MCP 전송 또는 CP 연결 실패 | — | 9 | 프로토콜 오류 |
| `E-WORK-001` | 작업 단계 digest·멱등 업무 키 충돌 | 409 / RPC | 5 | 도구 결과 isError |
| `E-WORK-002` | 결과 불명으로 관측·재조정 대기 | 작업 상태 / RPC | 8 | 도구 결과 isError |
| `E-WORK-003` | 작업 취소 또는 새 실행 경계에서 권한 철회 | 작업 상태 / RPC | 8 | 도구 결과 isError |
| `E-AGENT-001` | 등록·인증서·폐기·지문 증거 불일치 | 403 / RPC | 3 | 도구 결과 isError |
| `E-AGENT-002` | 협상 버전·능력·시계 오차 불충족 | 422 / RPC | 1 | 도구 결과 isError |
| `E-AGENT-003` | 서명·세대·TTL·펜스 거부 또는 로컬 체크포인트 후퇴 | 409 / RPC | 5 | 도구 결과 isError |
| `E-RUN-001` | 런타임 능력 또는 지원 조합 없음 | 422 | 1 | 도구 결과 isError |
| `E-RUN-002` | 실행 준비·격리·정책 검증 실패. VAP 미집행·정상성 실패, Kubernetes 1.30 미만 포함 | 422 | 1 | 도구 결과 isError |
| `E-BUILD-001` | 빌드 실패. 빌드 단계 실패·결과 검증 실패 | 작업 상태 | 1 | 도구 결과 isError |
| `E-BUILD-002` | 빌드 하나의 상한 초과(시간·출력·메모리) | 작업 상태 | 1 | 도구 결과 isError |
| `E-ROUTE-001` | 다른 조직의 결속 호스트·관리 출처·예약 이름과 충돌. 기존 소유자는 숨김 | 409 | 5 | 도구 결과 isError |
| `E-ROUTE-002` | 첫 수동 DNS 결속의 TXT 불일치 또는 적용·공개 프로브·인증서 확인 실패 | 422 / 작업 상태 | 1 | 도구 결과 isError |
| `E-DNS-001` | DNS 소유 표식·값 불일치 | 409 | 5 | 도구 결과 isError |
| `E-DNS-002` | 권위·공용 관측 또는 정리가 제한 시간 안에 수렴하지 않음 | 502 / 작업 상태 | 1 | 도구 결과 isError |
| `E-TUN-001` | 커넥터 연결·회전·공개 프로브 실패 | 502 / 작업 상태 | 1 | 도구 결과 isError |
| `E-PROVIDER-001` | 계정·존·태그의 필요 권한을 증명하지 못함 | 403 | 3 | 도구 결과 isError |
| `E-PROVIDER-002` | 시간 초과·공급자 가용성·API 실패 | 502 | 1 | 도구 결과 isError |
| `E-SECRET-001` | 값·버전·목적·대상 또는 단계 인증 불충족 | 422 | 1 | 도구 결과 isError |
| `E-BACKUP-001` | 백업 출처·데이터셋·digest 무결성 불충족 | 422 | 1 | 도구 결과 isError |
| `E-BACKUP-002` | 표준 백업 정책에 검증한 별도 체크포인트 위치 필요 | 422 | 1 | 도구 결과 isError |
| `E-RECOVERY-001` | 최신 증거·기존 CP 펜싱 미완료 | 로컬 / 상태 | 1 | 비적용 |
| `E-RECOVERY-002` | 체크포인트와 DB 백업 자격이 같음 | 로컬 | 1 | 비적용 |
| `E-STREAM-001` | 커서가 보존 범위 밖. 이 코드에만 `firstAvailableCursor`를 항상 전달하며 보존 레코드가 없으면 스트림 끝 위치를 넣는다. | 410 | 5 | 도구 결과 isError |
| `E-STREAM-002` | 열린 스트림의 권한 철회 | NDJSON end | 3 | 도구 결과 isError |
| `E-PLATFORM-001` | 일반 내부 실패 | 500 | 9 | 도구 결과 isError |
| `E-PLATFORM-002` | 일시적 가용성, 접수 여부 재확인 | 503 | 9 | 도구 결과 isError |
| `E-CLI-001` | 잘못된 플래그·충돌 컨텍스트·필수 확인 누락 | — | 2 | 해당 없음 |
| `E-CLI-002` | 대기 시간 초과 또는 대기 중단 | — | 6 | 해당 없음 |

성공은 종료 0, `spec diff --exit-code`의 차이는 종료 10이다.
분류는 0 성공, 1 일반 실패, 2 사용법, 3 인증·권한, 4 대상 없음, 5 충돌·전제, 6 대기 시간 초과, 7 승인 필요·대기, 8 원격 업무 실패·취소·부분 적용, 9 서버·네트워크 오류다. 10은 `spec diff --exit-code`의 비교 결과 전용이다.

런타임 지원 조합이 없으면 `E-RUN-001`을 쓴다. Swarm 쓰기, 알파 K의 F-PLC-009, 다른 런타임용 동작, 능력 부재가 여기에 해당한다. 지원 조합의 준비·격리·정책이나 노드 입력 재검증에 실패하면 `E-RUN-002`다. 없는 대상은 `E-RES-001`, 서명 봉투에 결속된 대상과 실제 대상이 다르면 `E-AGENT-003`이다.
앱의 소스·레지스트리 결속이 없거나 어긋나는 선언은 입력 오류라 `E-REQ-006`이다. 정규형이 아닌 `source.image`·`source.git.url`, 같은 조직에 일치하는 계정·연결이 없는 참조(다른 조직의 것과 같은 응답), 결속 없는 이미지 소스 앱의 OCI·`revisionRef` 새 배포가 여기에 해당한다. 같은 계정을 확인한 뒤 이미지나 런타임을 준비하지 못하면 `E-RUN-002`다. (D-019 해석)
빌더가 빌드 세션을 만든 뒤 사용자 빌드가 승인된 결과를 내지 못하면 `E-BUILD-001`이다. Dockerfile 단계 실패, buildkitd가 돌려준 빌드 실패, 상한 관측이 없는 buildkitd 단독 종료, 내보낸 결과의 형식 검증 실패가 여기에 해당한다. 빌드 실행 중 단계 기한 20분 경과, 출력 크기 상한 초과, 빌드 컨테이너의 메모리 상한에 따른 OOM 종료처럼 상한을 넘긴 관측이 있으면 `E-BUILD-002`다.
두 코드는 HTTP 응답으로 보내지 않는다. `RunBuild`의 `Completed` 영수증과 `Failed` 작업의 `Operation.status.problem`으로만 전달하며, 이 문제 본문의 `status`는 422, `retryable`은 `false`다. `failureClass`는 각각 `user_build`·`resource`다. `failureClass`만으로 코드를 고르지 않는다. `resource`는 빌드 밖의 용량 부족에도 쓴다.
`--wait`로 기다린 작업이 `Failed`로 끝나면 CLI는 `status.problem.code`의 종료 분류를 쓴다. 두 코드는 1이고, 문제 본문이 없는 원격 실패는 8이다.
안정 코드 없이 확정한 실패는 `Operation.status.problem`을 싣지 않는다. Docker `Verify`의 준비 마감 초과가 여기에 해당한다. 작업 조회(`getOperation`, 릴리스의 작업 보기)는 이 작업도 200으로 돌려준다. 본문은 `phase: Failed`이고, 근거가 있을 때만 `failureClass`를 싣는다(06 §1.2의 `user_health` 조건, 근거가 없으면 미분류). 정리 단계를 거쳐도 이 값은 바꾸지 않는다. 이 실패에 새 오류 코드를 만들거나 `E-RUN-002`·`E-PLATFORM-001`을 빌려 쓰지 않는다. CLI 종료는 위 문장대로 8이다. (D-007 해석 2026-12-08, D-019 보강)
CLI는 이 실패를 `E-WORK-002`(결과 불명)로 표시하지 않는다. `Failed`는 결과가 확정된 실패이기 때문이다. 사람 출력의 오류 카드는 코드 자리에 「코드 없음」을 적고, 작업 ID·마지막 활동 단계(`status.lastActivePhase`, 없으면 `status.step` 번호)·`failureClass`(있을 때)와 「`codename operation show <작업 ID>`로 사유를 확인하라」를 보인다. `-o json`·`yaml`은 문제 본문을 만들어 내지 않고, 받은 종결 `Operation` 문서를 그대로 내보낸다. 자동화는 종료 8과 `status.phase`로 분기한다. `status.problem.code`가 CLI가 모르는 코드이면 받은 문자열 그대로 표기하고 종료는 8이다. (2026-12-08 [판정](rulings/wave3-residuals.md))
`RunBuild`는 `Completed`·`E-RUN-001`을 내지 않는다. 시작 전 거부는 `Rejected`의 `E-RUN-001`·`E-RUN-002`, 시작한 뒤 노드 측 중단은 `E-RUN-002`, 어느 근거도 없으면 `E-PLATFORM-001`이다. 시작한 뒤 원인이 겹치면 노드 측 중단, `E-BUILD-002`, `E-BUILD-001`, `E-PLATFORM-001` 순으로 하나를 고른다. (D-019 보강, D-060 보강)
`--wait`의 시간 초과·CLI 중단은 작업 ID와 `E-CLI-002`를 남기고 서버 작업을 변경하지 않는다.
`--no-wait`는 접수가 성공하면 종결 상태가 아직 없어도 0이다.
HTTP 429/503은 서버의 `Retry-After`를 따른다.
다른 HTTP 코드에서 일반적인 재시도를 허용하더라도 작업 인가를 건너뛰지 않는다. (D-024, 02 A.9.3)


### 5.3 REST 작업표

표의 모든 작업은 `/api/v1` 접두사를 공유한다.
기능 ID는 01의 Alpha 행 중 대응하는 대표 수용 조건을 연결한다.
여러 호출이 필요한 CLI 명령은 작업별 입력으로 분기한다. `plan apply`는 모든 변경의 공통 종점이다.

| operationId | 경로 | CLI | MCP | toolset | 기본 위험 | 통합 ID |
|---|---|---|---|---|---|---|
| `listOrg` | `GET /organizations` | `org list` | org_list | read | `read` | F-APP-001 |
| `getOrg` | `GET /organizations/{orgId}` | `org show` | org_show | read | `read` | F-APP-001 |
| `getPreviewAccess` | `GET /organizations/{orgId}/projects/{projectId}/preview-groups/{previewGroupId}/access` | `preview status` | 제외 · 관리 출처에서 사람만 사용할 수 있는 프리뷰 접속과 공유 링크 관리 | — | `read` | F-PRV-007 |
| `openPreview` | `POST /organizations/{orgId}/projects/{projectId}/preview-groups/{previewGroupId}/access/open` | `preview open` | 제외 · 관리 출처에서 사람만 사용할 수 있는 프리뷰 접속과 공유 링크 관리 | — | `sensitive` | F-PRV-007 |
| `sharePreview` | `POST /organizations/{orgId}/projects/{projectId}/preview-groups/{previewGroupId}/access/share` | `preview share` | 제외 · 관리 출처에서 사람만 사용할 수 있는 프리뷰 접속과 공유 링크 관리 | — | `sensitive` | F-PRV-007 |
| `revokePreview` | `POST /organizations/{orgId}/projects/{projectId}/preview-groups/{previewGroupId}/access/revoke` | `preview revoke` | 제외 · 관리 출처에서 사람만 사용할 수 있는 프리뷰 접속과 공유 링크 관리 | — | `sensitive` | F-PRV-007 |
| `listMember` | `GET /organizations/{orgId}/members` | `member list` | 제외 · 사람 계정의 조직 멤버십과 권한 관리 | — | `read` | F-IAM-002 |
| `revokeMember` | `POST /organizations/{orgId}/members/{userId}/revoke` | `member revoke` | 제외 · 사람 계정의 조직 멤버십과 권한 관리 | — | `sensitive` | F-IAM-002 |
| `listMemberInvitation` | `GET /organizations/{orgId}/member-invitations` | `member invites` | 제외 · 사람 계정의 조직 멤버십과 권한 관리 | — | `read` | F-IAM-002 |
| `createMemberInvitation` | `POST /organizations/{orgId}/member-invitations` | `member invite` | 제외 · 사람 계정의 조직 멤버십과 권한 관리 | — | `sensitive` | F-IAM-002 |
| `acceptMemberInvitation` | `POST /organizations/{orgId}/member-invitations/{invitationId}/accept` | `member accept` | 제외 · 사람 계정의 조직 멤버십과 권한 관리 | — | `sensitive` | F-IAM-002 |
| `revokeMemberInvitation` | `POST /organizations/{orgId}/member-invitations/{invitationId}/revoke` | `member cancel` | 제외 · 사람 계정의 조직 멤버십과 권한 관리 | — | `sensitive` | F-IAM-002 |
| `listProject` | `GET /organizations/{orgId}/projects` | `project list` | project_list | read | `read` | F-APP-001 |
| `getProject` | `GET /organizations/{orgId}/projects/{projectId}` | `project show` | project_show | read | `read` | F-APP-001 |
| `listEnv` | `GET /organizations/{orgId}/projects/{projectId}/environments` | `env list` | env_list | read | `read` | F-APP-001·F-MCP-004 |
| `getEnv` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}` | `env show` | env_show | read | `read` | F-APP-001·F-MCP-004 |
| `planProjectCreate` | `POST /organizations/{orgId}/projects/plan` | `project create` | project_create | config | `change` | F-APP-001 |
| `planEnvironmentCreate` | `POST /organizations/{orgId}/projects/{projectId}/environments/plan` | `env create` | env_create | config | `change` | F-APP-001 |
| `planEnvironmentAIPolicy` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/ai-policy/plan` | `env ai-policy` | 제외 · 사람 전용 정책 변경 | — | `sensitive` | F-MCP-004 |
| `listServer` | `GET /organizations/{orgId}/servers` | `server list` | server_list | read | `read` | F-SRV-004·F-SRV-009·F-NET-010·F-OBS-002 |
| `getServer` | `GET /organizations/{orgId}/servers/{serverId}` | `server show` | server_show | read | `read` | F-SRV-004·F-SRV-009·F-NET-010·F-OBS-002 |
| `listCluster` | `GET /organizations/{orgId}/clusters` | `cluster list` | cluster_list | read | `read` | F-K8S-001·F-K8S-003·F-K8S-004·F-K8S-016 |
| `getCluster` | `GET /organizations/{orgId}/clusters/{clusterId}` | `cluster show` | cluster_show | read | `read` | F-K8S-001·F-K8S-003·F-K8S-004·F-K8S-016 |
| `listAgent` | `GET /organizations/{orgId}/agents` | `agent list` | agent_list | read | `read` | F-SRV-003·F-SRV-004 |
| `getAgent` | `GET /organizations/{orgId}/agents/{agentId}` | `agent show` | agent_show | read | `read` | F-SRV-003·F-SRV-004 |
| `listTarget` | `GET /organizations/{orgId}/targets` | `target list` | target_list | read | `read` | F-SRV-006·F-K8S-002 |
| `getTarget` | `GET /organizations/{orgId}/targets/{targetId}` | `target show` | target_show | read | `read` | F-SRV-006·F-K8S-002 |
| `listPlacementGroup` | `GET /organizations/{orgId}/placement-groups` | `placement-group list` | placement_group_list | read | `read` | F-PLC-001·F-PLC-002 |
| `getPlacementGroup` | `GET /organizations/{orgId}/placement-groups/{placementGroupId}` | `placement-group show` | placement_group_show | read | `read` | F-PLC-001·F-PLC-002 |
| `listAssignment` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments` | `assignment list` | assignment_list | read | `read` | F-PLC-002·F-PLC-009 |
| `getAssignment` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/assignments/{assignmentId}` | `assignment show` | assignment_show | read | `read` | F-PLC-002·F-PLC-009 |
| `explainPlacement` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/placement/explain` | `placement explain` | placement_explain | servers · read | `read` | F-PLC-006·F-PLC-003 |
| `planPlacementGroupSet` | `POST /organizations/{orgId}/placement-groups/plan` | `placement-group set` | placement_group_set | servers | `sensitive` | F-SRV-005·F-PLC-001·F-PLC-002 |
| `planServerAdd` | `POST /organizations/{orgId}/servers/plan` | `server add` | server_add | servers | `sensitive` | F-SRV-001·F-SRV-005·F-TUN-002·F-NET-003 |
| `planServerEdit` | `POST /organizations/{orgId}/servers/{serverId}/edit/plan` | `server edit` | server_edit | servers | `sensitive` | F-SRV-005·F-NET-003 |
| `planServerRemove` | `POST /organizations/{orgId}/servers/{serverId}/remove/plan` | `server remove` | server_remove | servers | `destructive` | F-SRV-011 |
| `planClusterConnect` | `POST /organizations/{orgId}/clusters/connect/plan` | `cluster connect` | cluster_connect | servers | `sensitive` | F-K8S-001·F-K8S-016 |
| `verifyCluster` | `POST /organizations/{orgId}/clusters/{clusterId}/verify` | `cluster verify` | cluster_verify | servers · read | `read` | F-K8S-016 |
| `planClusterRemove` | `POST /organizations/{orgId}/clusters/{clusterId}/remove/plan` | `cluster remove` | cluster_remove | servers | `destructive` | F-SRV-011 |
| `listEnrollment` | `GET /organizations/{orgId}/enrollments` | `enrollment list` | 제외 · 노드 신뢰 결정은 사람 전용 | — | `read` | F-SRV-001·F-SEC-002 |
| `getEnrollment` | `GET /organizations/{orgId}/enrollments/{enrollmentId}` | `enrollment show` | 제외 · 노드 신뢰 결정은 사람 전용 | — | `read` | F-SRV-001·F-SEC-002 |
| `approveEnrollment` | `POST /organizations/{orgId}/enrollments/{enrollmentId}/approve` | `enrollment approve` | 제외 · 사람의 키 지문 확인 | — | `sensitive` | F-SRV-001·F-SEC-002 |
| `releaseAgentQuarantine` | `POST /organizations/{orgId}/agents/{agentId}/quarantine/release` | `agent release-quarantine` | 제외 · 조직 운영자의 격리 사건 확인과 동작별 MFA | — | `sensitive` | F-SRV-001·F-SEC-002 |
| `planAgentRevoke` | `POST /organizations/{orgId}/agents/{agentId}/revoke/plan` | `agent revoke` | 제외 · 사람의 노드 신뢰 폐기 판단과 동작별 MFA | — | `destructive` | F-SRV-011·F-SEC-017 |
| `issueTailnetJoin` | `POST /organizations/{orgId}/servers/{serverId}/tailnet-join` | `server add --network tailscale` | 제외 · 가입 자격의 제한 전달은 사람 전용 | — | `sensitive` | F-TUN-002 |
| `listBuildPool` | `GET /organizations/{orgId}/build-pools` | `build-pool list` | build_pool_list | read | `read` | F-BLD-001·F-BLD-006 |
| `getBuildPool` | `GET /organizations/{orgId}/build-pools/{buildPoolId}` | `build-pool show` | build_pool_show | read | `read` | F-BLD-001·F-BLD-006 |
| `planBuildPoolSet` | `POST /organizations/{orgId}/build-pools/plan` | `build-pool set` | build_pool_set | servers | `sensitive` | F-BLD-001·F-BLD-006 |
| `listArtifact` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/artifacts` | `artifact list` | artifact_list | read | `read` | F-SRC-015·F-REG-004 |
| `getArtifact` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/artifacts/{artifactId}` | `artifact show` | artifact_show | read | `read` | F-SRC-015·F-REG-004 |
| `planArtifactSubmit` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/artifacts/plan` | `artifact submit` | artifact_submit | deploy | `change` | F-SRC-015·F-REG-003 |
| `listApp` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications` | `app list` | app_list | read | `read` | F-APP-001·F-APP-002·F-APP-003·F-APP-012·F-OBS-002·F-OBS-014·F-K8S-005 |
| `getApp` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}` | `app status` | app_status | read | `read` | F-APP-001·F-APP-002·F-APP-003·F-APP-012·F-OBS-002·F-OBS-014·F-K8S-005 |
| `validateSpec` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/validate` | `spec validate` | spec_validate | config · read | `read` | F-API-003 |
| `diffSpec` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/diff` | `spec diff` | spec_diff | config · read | `read` | F-API-003·F-ENV-005 |
| `planSpecApply` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/plan` | `spec apply` | spec_apply | config | `change` | F-API-003·F-DEP-009·F-APP-005·F-ENV-001·F-ENV-002·F-ENV-004·F-ENV-005·F-ENV-011 |
| `exportSpec` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/spec/export` | `spec export` | spec_export | config · read | `read` | F-MIG-008 |
| `planImportBundle` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/imports/bundle/plan` | `import bundle` | import_bundle | config | `sensitive` | F-MIG-008 |
| `planAppDeploy` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/plan` | `app deploy` | app_deploy | deploy | `change` | F-SRC-001·F-SRC-007·F-SRC-010·F-SRC-015·F-BLD-001·F-BLD-007·F-BLD-009·F-BLD-010·F-BLD-012·F-DEP-001·F-DEP-002·F-DEP-003·F-DEP-005·F-DEP-022 |
| `planAppRestart` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/restart/plan` | `app restart` | app_restart | deploy | `safe` | F-DEP-008 |
| `planAppScale` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/scale/plan` | `app scale` | app_scale | deploy | `safe` | F-SCL-001·F-SCL-006·F-SCL-007 |
| `planAppDelete` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/delete/plan` | `app delete` | app_delete | deploy | `destructive` | F-APP-013 |
| `getAppLogs` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/logs` | `app logs` | app_logs | read | `read` | F-OBS-001·F-UX-007·F-MCP-002 |
| `listRevision` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/revisions` | `revision list` | revision_list | read | `read` | F-DEP-005·F-ENV-005 |
| `getRevision` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/revisions/{revisionId}` | `revision show` | revision_show | read | `read` | F-DEP-005·F-ENV-005 |
| `listRelease` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases` | `release list` | release_list | read | `read` | F-DEP-005·F-DEP-018 |
| `getRelease` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/{releaseId}` | `release show` | release_show | read | `read` | F-DEP-005·F-DEP-018 |
| `planReleaseRollback` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/applications/{appId}/releases/rollback/plan` | `release rollback` | release_rollback | deploy | `safe` | F-DEP-004·F-ENV-005 |
| `listOperations` | `GET /operations` | `operation list` | operation_list | read | `read` | F-DEP-022·F-DEP-018 |
| `getOperation` | `GET /operations/{operationId}` | `operation show` | operation_show | read | `read` | F-DEP-022 |
| `streamOperation` | `GET /operations/{operationId}/stream` | `operation wait` | 제외 · MCP는 operation_show와 제한 app_logs를 사용 | — | `read` | F-DEP-022·F-UX-007 |
| `planOperationCancel` | `POST /operations/{operationId}/cancel/plan` | `operation cancel` | operation_cancel | deploy | `safe` | F-DEP-022 |
| `planResolveHeldOperation` | `POST /operations/{operationId}/resolve-held/plan` | `operation resolve-held` | 제외 · 사람의 복구 판단과 적용 확인 | — | `sensitive` | F-DEP-022 |
| `planAdoptOperationTransition` | `POST /operations/{operationId}/adopt-transition/plan` | `operation adopt-transition` | 제외 · 운영자 채택 판단과 동작별 MFA | — | `sensitive` | F-DEP-022 |
| `listEvents` | `GET /events` | `event list` | event_list | read | `read` | F-OBS-010 |
| `getChangePlan` | `GET /change-plans/{planId}` | `plan show` | plan_show | read · deploy · config · routes · servers · backups | `read` | F-DEP-009·F-MCP-003·F-UX-006 |
| `applyChangePlan` | `POST /change-plans/{planId}/apply` | `plan apply` | plan_apply | deploy · config · routes · servers · backups | `change` | F-DEP-009·F-MCP-003·F-MCP-004 |
| `listApproval` | `GET /organizations/{orgId}/approvals` | `approval list` | 제외 · 사람 전용 승인함 | — | `read` | F-DEP-012·F-MCP-004 |
| `getApproval` | `GET /organizations/{orgId}/approvals/{approvalId}` | `approval show` | 제외 · 사람 전용 승인함 | — | `read` | F-DEP-012·F-MCP-004 |
| `approveApproval` | `POST /organizations/{orgId}/approvals/{approvalId}/approve` | `approval approve` | 제외 · 사람 MFA 결정 | — | `sensitive` | F-DEP-012·F-MCP-004 |
| `denyApproval` | `POST /organizations/{orgId}/approvals/{approvalId}/deny` | `approval deny` | 제외 · 사람 MFA 결정 | — | `sensitive` | F-DEP-012·F-MCP-004 |
| `approveApprovalBatch` | `POST /approvals/batch/approve` | `approval approve-batch` | 제외 · 사람의 동작별 새 MFA | — | `change` | F-DEP-012 |
| `listRoute` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes` | `route list` | route_list | routes · read | `read` | F-RTE-002·F-RTE-022·F-RTE-025 |
| `getRoute` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}` | `route show` | route_show | routes · read | `read` | F-RTE-002·F-RTE-022·F-RTE-025 |
| `planRouteSet` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/plan` | `route set` | route_set | routes | `sensitive` | F-RTE-001·F-RTE-002·F-RTE-004·F-RTE-006·F-RTE-012·F-RTE-014·F-RTE-022·F-RTE-025·F-RTE-026 |
| `planRouteDelete` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}/delete/plan` | `route delete` | route_delete | routes | `destructive` | F-RTE-026·F-RTE-004 |
| `verifyRoute` | `POST /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/routes/{routeId}/verify` | `route verify` | route_verify | routes · read | `read` | F-RTE-004·F-RTE-022·F-RTE-026 |
| `listProviderAccount` | `GET /organizations/{orgId}/provider-accounts` | `provider-account list` | provider_account_list | routes · read | `read` | F-TUN-001·F-TUN-002·F-RTE-004 |
| `getProviderAccount` | `GET /organizations/{orgId}/provider-accounts/{providerAccountId}` | `provider-account show` | provider_account_show | routes · read | `read` | F-TUN-001·F-TUN-002·F-RTE-004 |
| `planProviderAccountConnect` | `POST /organizations/{orgId}/provider-accounts/connect/plan` | `provider-account connect` | provider_account_connect | routes | `sensitive` | F-TUN-001·F-TUN-002·F-RTE-004 |
| `planProviderAccountRevoke` | `POST /organizations/{orgId}/provider-accounts/{providerAccountId}/revoke/plan` | `provider-account revoke` | 제외 · 사람의 영구 차단 판단과 동작별 MFA | — | `destructive` | F-BAK-011·F-IAM-009·F-RTE-004 |
| `planUserAccountDelete` | `POST /organizations/{orgId}/users/{userId}/delete/plan` | `user delete` | 제외 · 사람의 영구 차단 판단과 동작별 MFA | — | `destructive` | F-BAK-011·F-IAM-008·F-IAM-009 |
| `verifyProviderAccount` | `POST /organizations/{orgId}/provider-accounts/{providerAccountId}/verify` | `provider-account verify` | provider_account_verify | routes · read | `read` | F-TUN-001·F-TUN-002·F-RTE-004 |
| `listTunnel` | `GET /organizations/{orgId}/tunnels` | `tunnel list` | tunnel_list | routes · read | `read` | F-TUN-001 |
| `getTunnel` | `GET /organizations/{orgId}/tunnels/{tunnelId}` | `tunnel show` | tunnel_show | routes · read | `read` | F-TUN-001 |
| `planTunnelConnect` | `POST /organizations/{orgId}/tunnels/connect/plan` | `tunnel connect` | tunnel_connect | routes | `sensitive` | F-TUN-001 |
| `planTunnelRotate` | `POST /organizations/{orgId}/tunnels/{tunnelId}/rotate/plan` | `tunnel rotate` | tunnel_rotate | routes | `sensitive` | F-TUN-001 |
| `planTunnelDelete` | `POST /organizations/{orgId}/tunnels/{tunnelId}/delete/plan` | `tunnel delete` | tunnel_delete | routes | `destructive` | F-TUN-001·F-RTE-004 |
| `listSecrets` | `GET /organizations/{orgId}/secret-refs` | `secret list` | secret_list | config · read | `read` | F-ENV-003 |
| `getSecret` | `GET /organizations/{orgId}/secret-refs/{secretRefId}` | `secret show` | secret_show | config · read | `read` | F-ENV-003 |
| `planSecretBind` | `POST /organizations/{orgId}/secret-refs/{secretRefId}/bind/plan` | `secret bind` | secret_bind | config | `sensitive` | F-ENV-003·F-ENV-011 |
| `planSecretRevoke` | `POST /organizations/{orgId}/secret-refs/{secretRefId}/revoke/plan` | `secret revoke` | secret_revoke | config | `destructive` | F-ENV-003 |
| `planSecretSet` | `POST /organizations/{orgId}/secret-refs/value/plan` | `secret set` | secret_set | config | `sensitive` | F-ENV-003·F-MCP-004 |
| `listVolumeClaim` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/volume-claims` | `volume-claim list` | volume_claim_list | backups · read | `read` | F-APP-006 |
| `getVolumeClaim` | `GET /organizations/{orgId}/projects/{projectId}/environments/{environmentId}/volume-claims/{volumeClaimId}` | `volume-claim show` | volume_claim_show | backups · read | `read` | F-APP-006 |
| `listBackupPolicy` | `GET /backup-policies` | `backup-policy list` | backup_policy_list | backups · read | `read` | F-BAK-005·F-BAK-011 |
| `getBackupPolicy` | `GET /backup-policies/{backupPolicyId}` | `backup-policy show` | backup_policy_show | backups · read | `read` | F-BAK-005·F-BAK-011 |
| `listBackup` | `GET /backups` | `backup list` | backup_list | backups · read | `read` | F-BAK-003·F-BAK-011 |
| `getBackup` | `GET /backups/{backupId}` | `backup show` | backup_show | backups · read | `read` | F-BAK-003·F-BAK-011 |
| `listBackupDestination` | `GET /backup-destinations` | `backup-destination list` | backup_destination_list | backups · read | `read` | F-BAK-004 |
| `getBackupDestination` | `GET /backup-destinations/{targetId}` | `backup-destination show` | backup_destination_show | backups · read | `read` | F-BAK-004 |
| `planBackupDestination` | `POST /backup-destinations/plan` | `backup-destination set` | backup_destination_set | backups | `sensitive` | F-BAK-004 |
| `verifyBackupDestination` | `POST /backup-destinations/{targetId}/verify` | `backup-destination verify` | backup_destination_verify | backups · read | `read` | F-BAK-004 |
| `planBackupPolicySet` | `POST /backup-policies/plan` | `backup-policy set` | backup_policy_set | backups | `sensitive` | F-BAK-005·F-BAK-011 |
| `planBackupCreate` | `POST /backups/plan` | `backup create` | backup_create | backups | `change` | F-BAK-003·F-BAK-011 |
| `planBackupVerify` | `POST /backups/{backupId}/verify/plan` | `backup verify` | backup_verify | backups | `safe` | F-BAK-003·F-BAK-011 |
| `listSource` | `GET /organizations/{orgId}/sources` | `source list` | source_list | config · read | `read` | F-SRC-001·F-SRC-010 |
| `getSource` | `GET /organizations/{orgId}/sources/{sourceId}` | `source show` | source_show | config · read | `read` | F-SRC-001·F-SRC-010 |
| `planSourceConnect` | `POST /organizations/{orgId}/sources/github/plan` | `source connect` | source_connect | config | `sensitive` | F-SRC-001·F-SRC-010 |
| `listRegistry` | `GET /organizations/{orgId}/registries` | `registry list` | registry_list | config · read | `read` | F-REG-003 |
| `getRegistry` | `GET /organizations/{orgId}/registries/{registryId}` | `registry show` | registry_show | config · read | `read` | F-REG-003 |
| `planRegistrySet` | `POST /organizations/{orgId}/registries/plan` | `registry set` | registry_set | config | `sensitive` | F-REG-003·F-SRC-007 |
| `listNotification` | `GET /organizations/{orgId}/notifications` | `notification list` | notification_list | config · read | `read` | F-OBS-004·F-OBS-005 |
| `getNotification` | `GET /organizations/{orgId}/notifications/{notificationId}` | `notification show` | notification_show | config · read | `read` | F-OBS-004·F-OBS-005 |
| `planNotificationSet` | `POST /organizations/{orgId}/notifications/plan` | `notification set` | notification_set | config | `sensitive` | F-OBS-004·F-OBS-005 |
| `planNotificationTest` | `POST /organizations/{orgId}/notifications/{notificationId}/test/plan` | `notification test` | notification_test | config | `sensitive` | F-OBS-004·F-OBS-005 |
| `listAudit` | `GET /organizations/{orgId}/audit` | `audit list` | audit_list | read | `read` | F-IAM-009 |
| `getAccess` | `GET /access` | `status` | 제외 · 관리 접속과 사람 세션 확인 | — | `read` | F-TUN-003·F-SEC-001·F-SEC-014 |
| `getOnboardingStatus` | `GET /bootstrap/status` | `codename-server status` | 제외 · 설치 호스트 로컬 운영자 전용 | — | `read` | F-ONB-002·F-ONB-003 |
| `bootstrapBegin` | `POST /bootstrap/begin` | `codename-server init` | 제외 · 설치 호스트의 로컬 첫 관리자 전용 | — | `sensitive` | F-ONB-002·F-ONB-003·F-IAM-004 |
| `bootstrapComplete` | `POST /bootstrap/complete` | `codename-server init` | 제외 · 설치 호스트의 로컬 첫 관리자 전용 | — | `sensitive` | F-ONB-002·F-ONB-003·F-IAM-004 |
| `startLogin` | `POST /auth/login` | `auth login` | 제외 · 사람 세션 인증 전용 | — | `safe` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `finishLogin` | `POST /auth/login/verify` | `auth login` | 제외 · 사람 세션 인증 전용 | — | `safe` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `reauthenticate` | `POST /auth/reauth` | `auth reauth` | 제외 · 사람 세션 인증 전용 | — | `safe` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `logout` | `POST /auth/logout` | `auth logout` | 제외 · 사람 세션 인증 전용 | — | `safe` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `getOIDCStatus` | `GET /auth/oidc` | `—` | 제외 · 관리 웹의 OIDC 로그인 및 관리자 설정 전용 | — | `read` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `startOIDCLogin` | `POST /auth/oidc/start` | `—` | 제외 · 관리 웹의 OIDC 로그인 및 관리자 설정 전용 | — | `safe` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `exchangeOIDCCode` | `POST /auth/oidc/callback` | `—` | 제외 · 관리 웹의 OIDC 로그인 및 관리자 설정 전용 | — | `safe` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `finishOIDCLogin` | `POST /auth/oidc/verify` | `—` | 제외 · 관리 웹의 OIDC 로그인 및 관리자 설정 전용 | — | `sensitive` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `getOIDCSettings` | `GET /auth/oidc/settings` | `—` | 제외 · 관리 웹의 OIDC 로그인 및 관리자 설정 전용 | — | `read` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `configureOIDC` | `POST /auth/oidc/settings` | `—` | 제외 · 관리 웹의 OIDC 로그인 및 관리자 설정 전용 | — | `sensitive` | F-IAM-004·F-IAM-008·F-IAM-012 |
| `listPasskeys` | `GET /auth/passkeys` | `—` | 제외 · 관리자 본인의 패스키 설정 | — | `read` | F-IAM-004 |
| `startPasskeyRegistration` | `POST /auth/passkeys/registration` | `—` | 제외 · 관리자 본인의 패스키 설정 | — | `safe` | F-IAM-004 |
| `finishPasskeyRegistration` | `POST /auth/passkeys/registration/verify` | `—` | 제외 · 관리자 본인의 패스키 설정 | — | `sensitive` | F-IAM-004 |
| `revokePasskey` | `POST /auth/passkeys/revoke` | `—` | 제외 · 관리자 본인의 패스키 설정 | — | `sensitive` | F-IAM-004 |
| `startStepUp` | `POST /auth/step-up/challenge` | `auth reauth` | 제외 · 사람 세션에서 동작별 MFA 증명을 수령한다 | — | `safe` | F-IAM-004·F-IAM-012·F-MCP-004·F-SEC-015 |
| `finishStepUp` | `POST /auth/step-up/verify` | `auth reauth` | 제외 · 사람 세션에서 동작별 MFA 증명을 수령한다 | — | `safe` | F-IAM-004·F-IAM-012·F-MCP-004·F-SEC-015 |
| `getSession` | `GET /auth/session` | `auth status` | 제외 · 사람 세션 조회 | — | `read` | F-IAM-008 |
| `listTokens` | `GET /organizations/{orgId}/tokens` | `token list` | 제외 · 사람 전용 토큰 관리 | — | `read` | F-IAM-007 |
| `createToken` | `POST /organizations/{orgId}/tokens` | `token create` | 제외 · 사람 MFA가 필요한 목적별 토큰 발급 | — | `sensitive` | F-IAM-007·F-MCP-004·F-SRV-001 |
| `revokeToken` | `POST /organizations/{orgId}/tokens/{tokenId}/revoke` | `token revoke` | 제외 · 사람 전용 토큰 관리 | — | `sensitive` | F-IAM-007·F-MCP-004 |
| `disableAI` | `POST /organizations/{orgId}/ai/disable` | `ai disable` | 제외 · 조직 운영자의 쓰기 정책 제어 | — | `sensitive` | F-MCP-004 |
| `enableAI` | `POST /organizations/{orgId}/ai/enable` | `ai enable` | 제외 · 조직 운영자의 쓰기 정책 제어 | — | `sensitive` | F-MCP-004 |
| `receiveGitHubWebhook` | `POST /hooks/github/{hookId}` | `—` | 제외 · 서명 검증이 있는 GitHub App 전용 수신 작업 | — | `change` | F-SRC-001·F-SRC-010·F-SEC-018 |

`x-codename-policy`는 정책 등록 키다.
단일 스코프는 기본 승인 상한이고, `plan-original:read`·`plan-original:apply`는 계획이 만든 작업의 실제 권한과 인수를 다시 가져온다.
`human*`, `local-setup`, `local-operator`, `credentials`, `login-proof`, `github-signed-trigger`는 명시된 목적의 인증 정책이다.
`local-operator`는 설치 Unix 소켓의 커널 peer 자격으로 읽기 전용 상태를 허용한다. 첫 관리자 쓰기는 `local-setup`의 별도 초기화 자격으로 검사한다.
`approveApprovalBatch`와 `planResolveHeldOperation`의 첫 REST·CLI 버전은 v0.1이다. 전자는 동작별 새 MFA와 승인 ID·digest 목록을, 후자는 권한 있는 사람의 새 계획·공통 apply·확인 증거를 요구한다. 작업표의 해제 등급 `sensitive`는 하한이며 재시도는 §7의 단계 재평가를 반영한다. 두 작업은 MCP 카탈로그에서 제외하며 일괄 승인 웹 화면은 v0.3이다.
값 입력, 역할 변경, 설치 범위 백업, 외부 전송이 들어 있는 복수 선언은 가장 좁은 각 자원의 정책으로 검사한다. (D-008·D-046)

공개 API 전송은 URL의 부모 ID 또는 locator를 통해 해당 scope에서 해결한다.
`/change-plans/{planId}`와 `/operations/{operationId}`는 정식 항목 주소이고 중첩 별칭을 추가하지 않는다.
GitHub 서명 입력은 유일한 공급자별 webhook 작업으로 별도 접수 조건을 적용한다.
클러스터 Gateway/Ingress, 앱 백업, 원격 MCP 기능 노출은 §14의 출시 범위에 따른다.

**노드 신원 격리(D-054).** 에이전트의 `status.identityQuarantine`와 등록의 `identityQuarantine`은 현재 세대의 미해제 사건이 있는 경우 조직 운영자 사람 세션에만 보인다. 사건 ID, 최초 감지 시각, 이전·새 연결의 인증서 SHA-256 지문과 원격 IP를 반환한다. 주소와 지문은 토큰·MCP 응답과 일반 감사 필드에 싣지 않는다.
격리가 있는 만료 복귀의 `approveEnrollment`는 화면에서 확인한 `quarantineIncidentId`를 요구하고, 사건 ID 대조·MFA 소비·등록 승인·격리 해제·조직 감사 INSERT를 한 거래에 둔다. 일괄 확인 화면에서도 항목마다 그 사건 ID를 대조하고 기존 승인 경로를 쓴다. 유효한 인증서로 연결한 노드는 `releaseAgentQuarantine`에 `incidentId`를 전달한다. 동작별 MFA는 경로·사건 ID를 포함한 요청 digest에 결속하며, 같은 멱등 키의 재접수는 기존 결과를 돌려준다. 대상 사건이 바뀌거나 해제된 상태에 대한 새 승인 요청은 409다.
해제 거래는 현재 에이전트·신뢰 세대·등록 세대 및 사건 ID를 대조한다. signer의 최초 기록과 api의 해제는 노드 문맥의 같은 거래 잠금 키(`codename.agent-identity:<설치 ID>:<조직 ID>:<노드 ID>`)를 잡고 현재 사건을 읽는다. 두 승인 경로에서 내부 수락 계획과 완료된 조직 범위 승인 Operation을 같은 거래에 기록하고, 그 Operation ID와 MFA 소비 참조를 해제 행에 쓴다. 유효 인증서 해제의 `Operation.spec.type`은 `releaseAgentQuarantine`이다. 사용자가 적용할 별도 계획은 노출하지 않는다.

**AI 계획과 감사.** `getChangePlan`은 자격의 유효·폐기, 계획 대상 범위(범위 밖은 `E-RES-001`), `read` 또는 계획의 toolset, 읽기 속도 상한을 확인한다. 만든 주체·자격 결속은 그대로다. 해당 계획의 쓰기 동작 인가를 다시 거치지 않으므로 킬 스위치 중에도 읽을 수 있다.
`disableAI`는 §4.4의 순서로 AI 주체의 미적용 계획(`Planned`·`AwaitingApproval`·`Ready`)을 같은 거래에서 `Stale`로 닫고 `stale_reason = 'ai-disabled'`와 `stale_at`을 쓴다. 조회는 기존 `Condition`으로 사유 `ai-disabled`와 `lastTransitionTime = stale_at`을 돌려준다. `enableAI`는 닫힌 계획을 복구하지 않는다.
`listAudit`의 `audit:read`는 조직 전체 범위에서만 인가한다. `AuditEntry.actorRef`는 요청 주체이며, 폐기된 조직 토큰의 요약은 그 토큰 ID를 싣는다. `createToken`도 프로젝트·환경·대상 등 하위 범위가 있는 자격에 이 스코프 발급을 거부한다(§5.1).
`AuditEntry.code`는 공개 오류 코드, `pathIds`는 유효한 요청 경로 식별자, `count`는 요약된 인증 실패의 묶음 수다. 설치별 요약 실행 행은 `authentication_summary_runs`의 로컬 설치 범위에서 API만 생성·회수한다(D-061, B.13.7 AUDR-003).

**앱 소스와 레지스트리 결속(D-019 해석).** `planSpecApply`가 계획 단계에서 결속을 정하고, 적용 거래가 `applications`의 `registry_id`·`source_id`를 함께 쓴다. 조회는 요청 조직 안에서만 하고, 다른 조직의 계정·연결은 없는 것과 같은 응답이다. 본문에 이름·UID·목록을 넣지 않는다.
- 이미지 소스 앱: `source.image`는 정규형 `호스트[:포트]/저장소[:태그][@sha256:<64자리 16진수>]`만 받는다. 단축형과 별칭은 풀지 않는다. 같은 조직 레지스트리 계정의 origin·repository와 완전히 일치해야 한다. 0건이거나 정규형이 아니면 422 `E-REQ-006`이고 계획을 만들지 않는다. 태그와 digest는 결속에 쓰지 않는다.
- Git 소스 앱: `source.git.sourceRef`와 앱 수준 `build.registryRef`가 둘 다 있어야 한다. `source.git.ref`(`refs/heads/` 접두를 뗀 값)는 연결의 승인 브랜치와 같고, 계정에는 push 자격이 있고, `source.git.url`은 정규형 `https://호스트/소유자/저장소`여야 한다. 누락·없는 UID·불일치는 422 `E-REQ-006`이고 `errors[].path`는 그 속성이다. 이미지 소스 앱의 `build.registryRef`와 서비스 수준 `services.<이름>.build.registryRef`도 같은 422다. `worker`는 빌드 전에 연결의 저장소 정규 주소를 `source.git.url`과 대조하고, 다르면 빌드하지 않고 `E-RUN-002`로 보류한다.
- 적용 거래는 결속할 행을 다시 읽고, 없거나 계획 때와 다르면 409 `E-PLAN-003`이다. 재적용이 참조를 바꾸면 같은 거래에서 열을 바꾼다. git → image는 `source_id`를 비우고, image → git은 두 열을 새로 쓴다. 기존 제출·리비전·릴리스는 자기 참조를 가진 불변 기록이다.
- `planRegistrySet`은 결속한 앱이나 제출 기록이 있는 계정의 origin·repository 변경을 409 `E-RES-002`로 거부한다. 결속한 앱이 있는 소스 연결의 `repository_id`·`github_installation_id` 변경도 409 `E-RES-002`다. 연결의 승인 브랜치가 바뀌면 그 앱의 배포 계획은 스펙을 다시 적용할 때까지 422 `E-REQ-006`이다.
- `planAppDeploy`의 명시적 OCI 입력과 이미지 소스 앱의 `revisionRef`는 현재 결속을 요구한다. 미결속, 결속과 다른 명시 계정, 결속으로 해석되지 않는 리비전은 같은 422 `E-REQ-006`이다. `planReleaseRollback`은 그 리비전의 역사 계정과 digest를 쓴다. `source.git`의 `revisionRef`는 Git 결속 흐름을 그대로 따른다.

#### 알파 기능 ID의 나머지 계약

01의 v0.1 기능 126개 중 위 작업표에 99개 ID를 연결했다.
아래 27개는 노드·로컬·공통 게이트에서 수행한다.
패리티 검사는 작업 ID의 정방향과 이 표를 포함한 기능 ID의 역방향을 모두 확인한다.

| 기능 ID | 계약 또는 독립 관측 위치 |
|---|---|
| F-API-001·F-API-002 | 전 작업 OpenAPI 3.1·CLI 호환/출력과 `check-contracts`. |
| F-IAM-002·F-SEC-019 | 모든 작업의 기본 거부·프로젝트 범위·입출력/동시성·크기 제한. |
| F-MCP-001·F-MCP-006 | 로컬 `mcp serve`와 정적 카탈로그·양방향 패리티. |
| F-NET-004·F-NET-005·F-SEC-003·F-SEC-005 | 배포·런타임에서 프로젝트 격리, 허용 네트워크/이름/호스트 정책. |
| F-ONB-001·F-ONB-004·F-PLT-004 | 로컬 설치 진단·지원 번들·샘플 OCI의 일반 배포/삭제. |
| F-PLT-001·F-PLT-002·F-PLT-003·F-SEC-017·F-SEC-020 | 설치 호스트와 에이전트의 TLS/갱신 프로토콜, 독립 서명·업데이트 검증. |
| F-PLT-005·F-PLT-010 | CP의 PostgreSQL 및 운영자 전용 `/metrics`·프로세스 상태. |
| F-SEC-009 | 공개된 보안 신고 정책·조율 경로. |
| F-SEC-010·F-SEC-012·F-SEC-016 | 자격 목적·대상 제한과 워커 송신 정책, 쓰기 전용 포트. |
| F-UX-004·F-UX-005·F-UX-011 | CLI의 언어·Problem 투영·안정 문서 링크. |

### 5.4 핵심 스키마 발췌

아래는 참조 관계를 읽기 위한 OpenAPI 발췌다.
필드의 필수 조건, 작업별 요청 DTO, 문자열 한도와 예시는 전체 YAML이 우선한다.
응답 DTO의 `status`·불변 `metadata.uid`는 쓰기 선언에서 받지 않는다.

```yaml
components:
  schemas:
    Application:
      required: [apiVersion, kind, metadata, spec, status]
      properties:
        metadata: {$ref: '#/components/schemas/EnvironmentMetadata'}
        spec: {$ref: '#/components/schemas/ApplicationSpec'}
        status: {$ref: '#/components/schemas/ApplicationStatus', readOnly: true}
    ApplicationSpec:
      required: [services, placements]
      properties:
        source: {$ref: '#/components/schemas/AppSource'}
        build: {$ref: '#/components/schemas/DockerfileBuild'}
        services:
          type: object
          additionalProperties: {$ref: '#/components/schemas/ApplicationService'}
        placements:
          type: array
          items: {$ref: '#/components/schemas/Placement'}
    ReleaseSpec:
      required: [revisionRef, placementRefs]
      properties:
        revisionRef: {$ref: '#/components/schemas/UID'}
        placementRefs:
          type: array
          items: {$ref: '#/components/schemas/UID'}
    ReleasePlacementState:
      required: [placementRef]
      properties:
        placementRef: {$ref: '#/components/schemas/UID'}
        activeRevision: {$ref: '#/components/schemas/UID'}
        lastHealthyRevision: {$ref: '#/components/schemas/UID'}
    ReleaseStatus:
      required: [phase, observedGeneration, conditions]
      properties:
        placements:
          type: array
          items: {$ref: '#/components/schemas/ReleasePlacementState'}
        targets:
          type: array
          items: {$ref: '#/components/schemas/ReleaseEndpoint'}
    OperationSpec:
      required: [type, subjectRef]
      properties:
        subjectRef: {$ref: '#/components/schemas/SubjectRef'}
        planRef: {$ref: '#/components/schemas/UID'}
    ChangePlanStatus:
      required: [phase, observedGeneration, conditions, digest, diff, impact, risk, irreversible, expiresAt, baseGeneration, requiredApprovals]
      properties:
        digest: {$ref: '#/components/schemas/Digest'}
        risk: {$ref: '#/components/schemas/Risk'}
        impact: {$ref: '#/components/schemas/Impact'}
        baseGeneration: {type: integer, minimum: 0}
        expiresAt: {$ref: '#/components/schemas/Timestamp'}
        ownershipChallenge: {$ref: '#/components/schemas/RouteOwnershipChallenge', readOnly: true}
    ApprovalSpec:
      required: [planRef, planDigest]
      properties:
        planRef: {$ref: '#/components/schemas/UID'}
        planDigest: {$ref: '#/components/schemas/Digest'}
    RouteSpec:
      properties:
        host: {$ref: '#/components/schemas/Hostname'}
        exposure: {$ref: '#/components/schemas/RouteExposure'}
        dns: {$ref: '#/components/schemas/RouteDNS'}
        routing: {$ref: '#/components/schemas/RouteRouting'}
    ProviderAccountSpec:
      properties:
        type: {type: string, enum: [cloudflare, tailscale]}
        credentialRef: {$ref: '#/components/schemas/UID'}
    TunnelSpec:
      required: [groupRef, providerAccountRef]
      properties:
        groupRef: {$ref: '#/components/schemas/UID'}
        providerAccountRef: {$ref: '#/components/schemas/UID'}
    Problem:
      required: [type, title, status, detail, instance, code, requestId, retryable]
      properties:
        code: {type: string, pattern: '^E-[A-Z]+-[0-9]{3}$'}
        requestId: {$ref: '#/components/schemas/UID'}
        operationRef: {$ref: '#/components/schemas/UID'}
```

### 5.5 NDJSON과 CLI 동작

`GET .../applications/{appId}/logs`는 `Accept: application/json`으로 한정 로그를, `Accept: application/x-ndjson`으로 실행 범위의 스트림을 반환한다.
`GET /operations/{operationId}/stream`은 작업 진행 NDJSON을 사용한다.
`x-codename-record-schema`는 `responses.<status>.content.application/x-ndjson`에 붙는 `$ref` 객체다. 위 두 작업에서 `#/components/schemas/StreamRecord`를 가리키며, 계약 검사와 스트림 클라이언트가 LF로 구분한 JSON 레코드마다 이 스키마를 적용한다.
`includeLogs=true`면 `logs:read`와 실제 앱·서비스 범위를 따로 검사한다.
일반 JSON 로그는 서비스·릴리스·기간·줄 수·`cursor`를 받는다.
기본 최근 15분/100레코드, 최대 24시간/1000레코드이며 `follow`는 NDJSON에서만 쓴다.
초기 보존은 CP 로그 7일 또는 설치 로그 예산 충족까지다. 보존 범위를 잃은 커서는 두 작업의 HTTP 410 `StreamCursorGone` 응답에서 `E-STREAM-001`과 필수 `firstAvailableCursor`로 최초 가용 위치를 전달한다. 계약 시험은 생성 서버·클라이언트에서 `Code string`과 `Status int`를 단언하고 로그·작업 진행 두 410을 HTTP로 왕복한다. 보존 레코드가 없으면 현재 끝 위치를 넣는다. 다른 오류에는 이 필드를 보내지 않는다.
각 연결의 최대 시간은 5분, 유휴 heartbeat는 15초, 한 레코드 32 KiB, 한 연결 최대 1000 레코드다.
상한 뒤 마지막 완전한 데이터/진행 레코드의 커서로 재연결한다.
HTTP 시작 전 보존 범위 만료는 410, 뒤늦은 스풀 유실은 `gap`, 철회·장애는 정제된 `end` 또는 전송 종료다.
`heartbeat`로 데이터 커서를 전진시키지 않는다.
LF를 읽지 못한 마지막 줄은 재개 커서로 사용하지 않는다. strict 응답의 `Body io.Reader`를 레코드마다 flush하고, 생성 기본 `StreamOperation`·로그 클라이언트의 `*http.Response.Body`로 읽는다. NDJSON에서는 EOF까지 버퍼링하는 `*WithResponse`를 제외한다. `Cursor`는 `^[A-Za-z0-9_-]+$`와 `maxLength: 1024`를 함께 검사한다.
진행·로그·gap을 받는 동안 범위를 같은 정책으로 재확인하고, 최종 상태는 정식 `Operation`을 조회한다. (D-022·D-024·D-046, SEC-REQ-003)

```json
{"kind":"progress","cursor":"c123","at":"2026-12-03T00:00:00Z","phase":"Verify","operationRef":"00000000-0000-4000-8000-000000000044","step":4}
{"kind":"heartbeat","at":"2026-12-03T00:00:15Z"}
{"kind":"end","cursor":"c123","at":"2026-12-03T00:00:20Z","reason":"complete"}
```

| CLI 입력 또는 동작 | 처리 계약 |
|---|---|
| `--context`·`CODENAME_CONTEXT` | 명시 플래그 → 환경 변수 → 활성 저장 컨텍스트. 저장 파일에는 URL·범위·키링 레퍼런스만 넣는다. |
| 관리 주소·소유 범위 | 명시 플래그 → 환경 변수 → 선택된 컨텍스트. 다른 관리 Origin/조직을 가리키면 네트워크 전송 전에 종료 2로 실패한다. 올바른 컨텍스트에서 새 호출을 시작한다. |
| `CODENAME_TOKEN` | 보호된 프로세스 주입. 불일치하는 관리 Origin·조직의 자격을 저장 컨텍스트에서 물려받지 않는다. HTTP redirect로 자격을 전송하지 않는다. |
| `-o`, `CODENAME_OUTPUT` | 플래그 → 환경 → 컨텍스트 → table. JSON/YAML은 하나의 성공 DTO 또는 Problem을 stdout에, 진단은 stderr에 쓴다. |
| `--dry-run` | 계획만 출력한다. `--yes`는 일반 사람 확인에 쓴다. 파괴적 계획은 읽기 전용 `status.subjectName`의 이름을 `--confirm` 입력과 정확히 비교한다. 누락·불일치면 apply를 호출하지 않고 `E-CLI-001`과 종료 2를 반환한다. 서버는 승인과 MFA 증거를 별도로 검증한다. `secret set`처럼 서버 정책이 승인을 요구하는 사람 계획은 계획 뒤 `auth reauth`의 도전·검증으로 apply 입력에 결속한 증거를 받아 `Codename-Step-Up`으로 적용한다. |
| `--wait`, `--no-wait`, `--timeout` | 기본은 10분 대기. 제출한 작업 ID로 스트림·상태를 조회하고 응답 유실에도 같은 멱등 키를 사용한다. |
| `deploy`, `logs`, `rollback`, `login` | 각각 `app deploy`, `app logs`, `release rollback`, `auth login`과 의존 URI 및 출력이 같다. |
| `codename status` | `getAccess`로 관리 공개 상태를 조회한다. 앱 상태는 `codename app status`의 별도 작업이다. |
| `server add --network tailscale` | `getAccess` 본문의 `tailnetJoinAvailable`이 참일 때만 등록 계획과 TOTP로 간다. 없거나 거짓이면 네트워크 쓰기와 TOTP 소비 전에 `E-CLI-001`이다. `--dry-run`은 항상 허용한다. 필드는 기능 표시이며 발급 인가는 서버가 별도로 판정한다. |
| `export`, `import` | 각각 `spec export`, `import bundle`의 자체 구성 계약을 호출한다. |
| `login --ssh`·`context list/show/use` | CLI 로컬 포워딩 또는 선택. 서버에는 SSH 자격을 보내지 않는다. 실제 REST 인증은 같은 관리 Origin의 이름·인증서로 한다. |
| `spec convert`·`version -o json`·`doctor`·`support-bundle` | 로컬 작업. 지원 자료는 허용 목록·공통 마스킹을 거친다. |
| `codename-server init --resume`·`restore --drill`·`codename-server upgrade --revert` | 설치 호스트 전용. setup은 같은 Unix 계약, 복구·업그레이드·설치 작업은 로컬 명령이다. |
| `mcp serve` | 로컬 stdio. 원격 요청은 생성 관리 API 클라이언트를 사용한다. |

토큰 생성 `--kind ai`·`confirmation`·`enrollment`은 하나의 타입 있는 발급 작업에 결속한다.
`x-codename-cli.flow`는 `read`(조회·비변경 결과), `stream`(JSON/NDJSON 송신·재개), `plan-apply`(계획, 확인, apply), `direct`(명시 작업 한 번)의 4종이다. CLI가 없는 웹훅 작업에도 흐름을 기록한다. `then`은 활성 분기에서 이어지는 정식 operationId 배열이다. 초기 설치·로그인·동작별 reauth는 도전 뒤 검증으로 이어지며, `server add --network tailscale`만 서버 등록 apply 성공 뒤 사람의 새 MFA와 일회 자격 수령으로 이어진다. 일반 `auth reauth`와 BYO 서버 등록에는 해당 분기를 실행하지 않는다.
플래그는 요청 스키마에서 생성한다. `x-codename-cli.flags`는 `body.spec.network.provider` → `--network`, `body.value` → `--from-stdin`처럼 경로별 예외만 둔다. `tools/parity`는 별칭의 공백을 정규화한 정식 명령, `then` 대상의 존재·순환 0건, 플래그의 입력 스키마 경로를 대조한다.
발급 값·복구 코드가 필요한 명령은 보호된 파일·TTY·stdin 같은 해당 전달 경로를 선택하며 일반 출력·이력에 복제하지 않는다. `secret set --from-stdin`은 전량 입력 후 전송한다. 입력이 없으면 CLI 사용법 오류다. 길이 0인 시크릿 값은 `E-REQ-006`으로 거부한다. 빈 환경 변수 값은 일반 `EnvValue`로 쓰고, 시크릿을 끊으려면 참조를 제거하거나 `planSecretRevoke`를 요청한다. (02 A.9.3, D-027·D-048)

#### 배치 설명

`placement explain`과 `placement_explain`은 `explainPlacement`를 호출한다. MCP 입력은 `orgId`·`projectId`·`environmentId`와 `body: PlacementExplain`이다. CLI는 같은 앱·서비스·그룹·복제 수와 선택 입력인 배치 제약·요청 자원을 넘긴다. MCP `structuredContent`와 CLI JSON은 REST의 `PlacementExplanation`을 그대로 투영한다. CLI 기본 출력은 근거 세대·런타임·판정·희망 수·적격 슬롯 수와 런타임별 근거를 보여 준다.

| 판정 | 출력 |
|---|---|
| Docker `decided` | `slots`의 `slot`·`targetRef`·`action`(`create`·`keep`·`replace`·`move`)·`order`. 이동은 `fromTargetRef`도 준다. `order`는 실제 적용 순서를 나타내며 `keep`은 0이다. |
| K `delegated` | `delegation.constraints`, `eligibleNodeCount`(K의 `available`과 같다)와 노드별 판정 `nodes`(이름·클러스터 대상·적격·사유, 이름순, 최대 500개). 적격 노드는 그룹의 클러스터 후보가 적격일 때 필수 라벨이 같고 Ready·스케줄 가능하며 NoSchedule·NoExecute taint가 없는 노드다. 클러스터 후보가 탈락하면 그 노드도 적격이 아니다(`cluster-target-ineligible`). Pod 배치는 K 스케줄러가 결정한다. |
| 알파 Swarm `unsupported` | `unsupportedReason`. |

공통 필드는 `runtime`·`basisGeneration`·`decision`·`candidates`·`desired`·`available`이다. `available`은 적격 슬롯 수다. K는 그룹의 클러스터 후보가 적격일 때 렌더한 제약을 만족하는 관측 노드 수이고(후보가 탈락하면 0) `delegation.eligibleNodeCount`와 같다. 후보의 `reservation`은 요청 자원을 표시하며 `capacity-unverified`는 탈락이나 적용 차단을 일으키지 않는 정보 사유다. CPU·메모리·디스크 여유는 F-PLC-005(Later)에서 판정한다. CT-SCALE-01은 세 표면의 출력과 Docker 슬롯별 적용 순서를 확인한다(D-012).

### 5.6 엄격 핸들러 결합과 노출

IR-0 A는 OpenAPI 3.1.0을 oapi-codegen v2.9.0으로 생성한다. [서버 설정](blueprint/oapi-server.yml)은 `api/openapi/codegen-server.yaml`, [클라이언트 설정](blueprint/oapi-client.yml)은 `api/openapi/codegen-client.yaml`에 이관한다. `skip-prune: true`로 양쪽 패키지에 `StreamRecord`를 보존한다. Redocly는 그 확장 참조에만 미사용 예외를 둔다.
생성 DTO 경계 뒤에는 3.1 JSON Schema 검증을 적용해 `oneOf`, 조건부 `reason`·`subjectName`, 범위·예제와 중복 입력을 확인한다. IR-0 A는 strict 인터페이스와 동일한 미노출 기본 구현을 `internal/gen/openapi/server`에 생성한다.
`cp/rest/register.go`의 단일 strict 조립체에 기본 구현 하나를 포함한다.
영역별 패키지는 좁은 타입 핸들러만 제공한다. 단일 파일의 명시적 포워딩 메서드를 노출 목록에서 생성해 다중 임베드 충돌을 피한다.
`cp/rest/exposure.yaml`의 소유자는 IR-1 C, 이후 회차의 계약 조립 담당이다.
미연결·후속 릴리스·미등록 시안은 라우터와 CLI/MCP 카탈로그에서 제외한다. 호출이 들어오면 기본 응답은 같은 404 Problem이다.
설치 Unix 리스너와 public webhook 리스너는 관리 라우터와 별도 허용 목록을 쓴다.
webhook은 생성 `ServerInterface`의 경로·헤더를 사용하고 해당 본문을 raw 스트림으로 넘긴다. 생성 strict JSON 디코더가 실행되기 전에 별도 수신 핸들러로 연결한다.
D-061의 계약 시험은 노출 목록·작업 ID·x-stability·생성 handler를 양방향 비교한다. [oasdiff 정책](blueprint/oasdiff-severity.txt)은 응답 enum 추가를 WARN으로 분류하며 `--fail-on ERR`에서 경고를 기록한다. 소비자는 알 수 없는 응답 enum을 표시용 값으로 유지하고 새 효과·허용 판단에는 쓰지 않는다. 제거·이름 변경·요청 검증의 실제 비호환은 ERR에서 실패한다.

## 6. 에이전트 protobuf와 펜싱

### 6.1 리스너와 신원

`proto/codename/agent/v1/`의 세 파일이 내부 계약 원천이다.
Buf v2 모듈의 `STANDARD` lint, `FILE` breaking을 쓴다.
등록은 표준 메시지 이름 래퍼를 쓰고, 스트림은 A.11에 등록된 이름을 보존하기 위해 RPC 요청·응답 이름 규칙만 제외한다.
제거한 번호와 이름은 예약한다. 알려지지 않은 실행 동작·enum·필수 기능은 거부한다.
후속 앱 백업 동작은 v0.2 개정에서 협상과 함께 추가한다. (D-011·D-023·D-028, §18)

| RPC | 연결·입력 | 쓰기 효력 |
|---|---|---|
| `EnrollmentService.Enroll` | 제한 접수에서 서버 CA 고정 TLS, `cdn_et_`·CSR 서명·대상·역할·세대, D-069의 X25519 봉인 공개키·키 ID·소유 증명과 Ed25519 신원 결속 서명 | 10분/일회 접수. 승인 대상의 경우 지문이 확인될 때까지 발급 대기. 같은 CSR 키가 고정 `poll_challenge`로 서명한 `EnrollmentPoll`에서 상태를 조회한다. |
| `EnrollmentService.Return` | 같은 제한 리스너에서 등록 신원·CSR의 공개키 일치, RETURN 모드 `SealingKeyBinding`의 현재 신원키 서명 및 새 봉인 키 소유 증명 | 발급 내용은 등록 신원 표에서 만든다. 폐기·DR·격리·지문 변경을 확인한다. 기본 운영자 지문 승인, 선택 유예 0~30일. (사용자 확인 필요: D-028) |
| `AgentService.Connect` | 에이전트 시작 Connect HTTP/2 양방향 mTLS, 첫 프레임 Hello → CP의 서명한 체크포인트 → 노드 증명 | 검증된 신원·대상·역할과 세대에서만 writable. 관리 API나 인증서 없는 통신을 전달하지 않는다. |
| `AgentService.OpenDataStream` | 기존 운영 세션·로그 앱/작업·커서·시간·재생 한도에 결속한 단기 Grant, 별도 HTTP/2 스트림 | 스풀 전송 전용. 로컬 및 CP의 ACK는 영수증과 분리한다. |
| `CertificateRenewal` | 현재 mTLS 신원과 CSR의 공개키 일치, 현재 등록·신뢰 세대, `ReportProof`의 세션·challenge·agent ID 및 현재 신원 키의 `certificate-renewal` 서명 | 수명 24시간, 12시간 이후 지터로 준비한다. 미인수 발급을 신원마다 하나 둔다. 이전 인증서의 재인수 요청에 새 증명이 유효하면 같은 인증서를 재송신한다. 겹침 30초는 새 인증서의 인수 커밋부터 센다(§6.3). |

`Return`은 역할을 가리지 않는다. `workload`·`edge`·`cluster-connector`·`builder`가 모두 같은 agent ID와 신원 키로 돌아오고, 복귀 뒤 그 역할의 세션을 연다. 대상당 승인된 미폐기 `cluster-connector`는 하나(이관 0132)다. 만료된 커넥터는 `Return`으로 복귀하거나, 아래 노드 폐기 뒤 새 토큰으로 재등록해 교체한다. 커넥터 차트는 인증서·키·저널을 보존 볼륨에 두고 재기동 때 그 상태로 복원한다. (D-028 해석)

**노드 폐기와 해체**(D-028 보강 X1, D-069 6항). 노드 폐기는 사람 전용 계획 `planAgentRevoke`다. 입력은 `AgentRevokePlan`(`baseGeneration`, `compromised`, `reason`)이고 `baseGeneration`은 `getAgent`의 `metadata.generation`이다. 검토의 `diff`에는 에이전트, 현재 봉인 키, 침해 의심이면 미폐기 인증서 일련번호, 그 대상의 미은퇴 배치·라우트·터널 커넥터·K 바인딩, 그 봉인 키로 받은 시크릿 ID·버전(값 없음)을 싣는다. `irreversible`은 참이고 공통 apply는 동작별 MFA와 새 MFA 증거(§8.2)를 확인한 뒤 한 거래에서 다음을 한다.

1. 에이전트 신원 잠금(`codename.agent-identity:<설치 ID>:<조직 ID>:<노드 ID>`)을 잡고 기준 세대를 다시 대조한다. 다르면 `E-PLAN-003`(409), 이미 폐기됐으면 `E-RES-002`(409)다.
2. `agents.revoked_at`과 현재 `agent_sealing_keys.revoked_at`을 채운다. `compromised`면 그 에이전트의 미폐기 `agent_certificates.revoked_at`을 모두 채운다. 세 열은 api의 열 단위 UPDATE이고 일회 트리거가 NULL에서 시각으로의 한 번만 허용한다.
3. 조직 행을 잠가 `revocations`에 `agent` 행을 넣고 감사와 완료 `Operation`을 같은 거래에 쓴다. 열린 만료 복귀 요청은 쓰지 않는다. 0137의 승인 정책이 살아 있는 에이전트를 요구하므로 승인할 수 없게 된다. 열린 격리 사건은 이력이 된다.

커밋 뒤 `signer`는 폐기 행을 원본 열로 확인한 뒤 §8.3의 위임 키로 체크포인트에 `certificate-revoked` `org/<조직>/node/<에이전트>`를 추가한다. 침해 의심이면 인증서마다 `…/cert/<일련번호>`도 추가한다. DR 재적용(§8.3)은 이 항목으로 폐기를 되살린다. `gateway`는 60초 안에 그 노드의 운영·데이터 스트림을 닫고 새 연결·갱신·복귀를 거부한다. `signer`는 작업·리스·확인·전달을 서명할 때마다 `agents.revoked_at`을 직접 읽고 폐기된 노드에는 서명하지 않는다. 노드는 새 쓰기를 멈추고 마지막 정상 구성을 유지한다. 앱·볼륨·노드의 컨테이너와 클러스터 객체는 지우지 않는다. 침해 의심이 아니면 인증서 기록이 남아 그 노드의 이전 영수증은 D-015 해석의 「세대가 바뀐 뒤」 규칙으로 계속 검증된다. 침해 의심이면 이전 서명을 증거로 쓰지 않고, 그 노드에 걸린 미결 전환은 운영자 채택 경로로 푼다.

서버 해체(`planServerRemove`)와 클러스터 해체(`planClusterRemove`)는 폐기를 포함하지 않고 선행 조건으로 둔다. 두 계획의 입력은 `BaseGeneration`이다. 검토는 막는 항목(폐기되지 않은 에이전트, 열린 등록, 미은퇴 배치, 라우트)을 표시하고, 적용 때 하나라도 남으면 `E-RES-002`(409)다. 폐기된 대상을 향한 은퇴·라우트 삭제 단계는 서명을 요청하지 않는다. worker가 그 대상의 에이전트가 모두 폐기됐음을 확인하고 단계를 노드 효과 없이 닫으며, CP 기록(`assignments.retired_at` 등)을 정리하고 노드 쪽 정리가 운영자 몫임을 감사에 남긴다. 서버 해체는 지금 구현대로 서버를 `Decommissioned`로 두고 볼륨 기록을 보존한다. 클러스터 해체는 `clusters.decommissioned_at`(새 열)을 채우고, 클러스터 대상을 배치·라우팅 후보에서 빼며, 그 클러스터의 `cluster_namespace_reservations` 행을 지운다. `cluster_bindings`와 Gateway 결속은 이력으로 남기고 배치·라우팅·검증에서 해체된 클러스터를 뺀다. 클러스터 안의 네임스페이스·Deployment·Secret·VAP는 운영자가 지운다. 해체된 서버·클러스터의 이름은 재사용하지 않는다.

DB 권한(D-059): api에 `agents`·`agent_sealing_keys`·`agent_certificates`의 `revoked_at` 열 UPDATE, `clusters.decommissioned_at` 열 UPDATE, `cluster_namespace_reservations` DELETE를 더한다. 모두 일회 트리거나 행 조건으로 묶는다. 구현 이관이 먼저 넣고, 청사진 DDL과 권한 등록부는 C-2에서 흡수한다.
시험(IR-2·IR-5): 폐기 뒤 60초 안에 열린 스트림 종료, 새 연결·갱신·복귀 0건, 그 노드로의 서명·전달 0건. DR 재적용 뒤 폐기 유지. 침해 의심 폐기는 이전 영수증의 증거 사용 0건, 침해 의심이 아닌 폐기는 이전 영수증 검증 유지. 폐기 전 서버·클러스터 해체 적용은 `E-RES-002`, 폐기 뒤에는 `Decommissioned`와 볼륨 보존. 자동화 토큰의 폐기 계획은 `403`, MCP 노출은 0이다.

운영 연결은 생성된 `AgentService.Connect(context.Context, *connect.BidiStream[agentv1.AgentMessage, agentv1.ControlMessage]) error`를 사용한다.
TLS 1.3, ALPN h2, CP DNS SAN과 노드 URI SAN을 검증한다. 가입 기록·인증서에서 확인한 설치·조직·노드·대상·역할·세대와 첫 Hello를 대조한다.
`HelloResult`는 연결을 돌려준다. writable 전이는 서명한 체크포인트와 `JournalProof`가 모두 검증된 뒤다. M0 B

운영용 리스너는 7443/tcp, 제한 접수는 7444/tcp로 분리한다. 두 리스너는 같은 프로필 주소에 묶고 포트는 설정으로 변경할 수 있다.
운영은 mTLS 전용 직접 수신 또는 종단 간 L4 통과다.
최초 접수는 7444를 허용한 직접 경로/사설 IP에 열고 지정한 등록 시도 이후 라우팅과 속도를 제한한다.
tailnet 프로필에서는 두 포트를 tailnet 주소에만 열고 권장 ACL에 둘을 모두 넣는다.
설치 스크립트는 등록 주소·CA 지문을 별도로 사용자에게 확인시키고, 토큰·가입 키를 argv에 넣지 않는다.
갱신 겹침 밖에서 중복 신원을 감지하면 두 연결을 격리한다. `gateway`는 상대 UID로 인증한 `signer` IPC로 현 사건을 확인하고 최초 기록을 요청한다. `signer`는 인증·세션 점검·작업 전달 전에 해당 (조직, 노드, 신뢰 세대, 등록 세대)의 미해제 사건을 적용하고 처음 감지한 사건만 조직 거래에서 기록·감사한다. 중복 통지는 최초 시각과 두 연결의 증거를 보존한다. CP 재시작 뒤에도 같은 표로 격리하며 세대가 바뀌면 이전 행은 이력으로 남는다. 운영자 조회·해제는 §5.3을 따른다.

개발 포트와 관리 노출은 §10 표를 따른다. (D-010·D-028·D-045·D-047, DR-02-02, QA2-007)

운영 프로토콜의 제품 호환은 릴리스 마이너 N/N-1이고, protobuf 패키지는 `codename.agent.v1`이다.
`protocol_version`은 선형 증가 와이어 기능 epoch이고 `min_protocol_version`과의 교집합에서 높은 버전을 고른다.
같은 와이어 epoch라도 작업별 도입 제품 마이너·체크포인트 포맷·capability를 따로 검사한다.
같은 리비전의 재시작을 지원하는 대상은 `Hello.capabilities`에 `rollout.restart`를 알린다. 선택 대상 하나라도 이 키를 알리지 않으면 계획을 `E-RUN-001`로 거부한다. 양수 순번을 싣는 후속 작업도 이 능력을 검사한다. 필드 추가와 K의 `RESTART` 값은 같은 v1 epoch에서 검사한다. (D-011·D-054)
호환 범위 밖의 노드와 안전을 확인할 수 없는 downgrade는 관측 전용이다.
CP와 구 노드를 시험할 때 N-1이 이해하는 서명·저널 투영에만 쓰기 작업을 보낸다.
N 전용 미완료 봉투는 저널에 격리 보존하고 지원 버전으로 복귀하거나 운영자 재조정 전에는 다시 실행하지 않는다.
CP N−1과 노드 N의 조합도 실제 적용·영수증·기존 정상 앱 유지로 시험한다. (D-023·D-036, QA2-008)

#### D-069 등록·복귀·교체의 봉인 키

노드는 Ed25519 신원키와 X25519 봉인 키를 따로 생성·보관한다. 키 ID는 원시 32바이트 봉인 공개키의 SHA-256이다.
포트 7444의 최초 `Enroll.sealing_key_begin`은 서버 고정 TLS에서 토큰·설치·조직·대상·CSR을 확인하고, 만료 복귀는 `Return`의 challenge를 사용한다. 운영자의 교체 요청은 동작별 새 MFA 승인 뒤에만 7443의 현재 `Connect`에서 challenge를 받는다. 신원 침해가 의심되면 폐기 뒤 7444에 새 토큰·신원 키·봉인 키로 재등록한다.
signer는 60초 동안 유효한 일회 challenge ID·32바이트 nonce·임시 X25519 공개키를 발급하고, 연결 문맥에 등록 문서 또는 기존 신원·등록 세대를 결속한다.
`SealingKeyBinding` 정규본은 모드, 설치·조직·대상·신뢰 세대, 신원 공개키 digest, 봉인 공개키·ID, challenge 전체, 용도 `secret-delivery`를 넣는다. 최초 등록은 등록 토큰 digest, 복귀·교체는 기존 agent ID·등록 세대를 넣는다.
검증된 CSR 또는 현재 신원에 해당하는 Ed25519 키가 `codename.agent.v1/sealing-key-binding/1` + NUL + 정규본을 서명한다.
봉인 키 소유 증명은 해당 서명 전상의 SHA-256을 HMAC-SHA256한 32바이트다. HMAC 키는 X25519 공유 값에 HKDF-SHA256(salt=challenge nonce, info=`codename.agent.v1/sealing-key-pop/1`, length=32)를 적용한다.
signer는 공유 값 전체가 0인 입력과 다른 CSR·신원·대상·등록 세대·키 ID를 거부한다. 승인·발급 거래에서 이전 결속을 retire하고 `agent_sealing_keys`에 현재 키와 challenge에 결속한 완료 결과를 기록한다. 같은 challenge와 같은 키의 재시도에는 TTL이 지나도 아직 현재인 완료 결과를 돌려준다. 다른 키, 만료된 미완료 challenge, 이미 대체된 완료 결과는 거부한다. 노드는 새 키가 현재라는 응답을 검증할 때까지 두 개인 키를 보관한다.
정기 인증서 갱신은 같은 세대의 현재 봉인 키를 유지한다. 새 인증서는 인수 커밋 전까지 미인수이고 그동안 이전 인증서는 자체 만료까지 유효하다. 발급 응답을 잃은 노드는 이전 인증서로 다시 연결해 같은 신원·CSR 공개키와 현재 세션 challenge의 새 `ReportProof`로 갱신을 재요청한다. signer는 유효한 미인수 인증서를 같은 serial·체인으로 돌려준다. 미인수 인증서가 만료됐으면 나머지 전제를 재검증해 새로 발급한다. 폐기면 갱신과 재인수를 거부하고, 등록·신뢰 세대가 바뀌면 해당 세대의 복귀·등록 절차를 따른다.
§6.3의 준비 응답 수신 확인 거래가 새 인증서의 인수를 확정한다. 그 커밋부터 최대 30초와 이전 인증서의 자체 만료 중 이른 때까지 인증서 겹침을 허용한다. 인수에 따라 이전 세션을 교체하고 겹침이 끝나면 이전 인증서의 연결을 거부한다. 후속 hello로 기한을 연장하지 않는다. 발급·재인수·인수 확정을 각각 감사한다. (D-054·D-028)
RETURN은 CSR 공개키가 등록 키와 같아야 하며, 신원 키 소유는 RETURN 결속의 Ed25519 서명으로 보인다. 갱신·복귀에서 CSR이 요청한 다른 인증서 속성은 발급 입력에 넣지 않는다. `CertificateRenewal.proof` 2번과 `ReturnProof.proof` 4번은 예약한다. `EnrollmentPoll`의 `proof`는 해당 요청에서 변하지 않는 `poll_challenge`가 들어간 정규본에 CSR 키로 서명한다.
폐기 시 현재 키를 함께 폐기하고, `step_signing_intents` 원장에 남긴 키 ID와 시크릿 ID·버전·용도로 영향 목록을 조회한다. (D-069)

### 6.2 서명 봉투 격식

**Docker 워크로드 ImagePull(D-019 보강).** 비공개 pull의 소비 단계는 `EnsureRevision`이다. 같은 작업의 선행 `DeliverSecret`은 `key`와 `purpose`를 `registry-pull`, 모드를 `FILE`로 두며, `destination_ref`는 `pull:<ensure_step>:sha256:<image_ref_digest>`다. 단계는 양의 정규 십진수다. 해시는 정규 protobuf `ImageReference`의 SHA-256 소문자 16진수이며 입력은 정규 저장소(host·선택 port·경로), OCI digest 32바이트, 승인된 `credential_version_id`다. 봉인 머리에는 전달 단계 키를 쓴다. 두 봉투의 설치·조직·프로젝트·환경·작업·노드·대상·등록/신뢰 세대·서명된 서비스/서비스 세대와 현재 세션이 일치해야 한다.

`signer`는 API 승인 원장과 불변 리비전·아티팩트·배치로 계정, 저장소, digest를 다시 도출한다. 새 배포는 현재 결속, 되돌리기는 역사 리비전의 계정을 적용한다. 승인 계정 세대와 자격 버전·폐기, 현재 봉인 키, 자신의 서명 원장과 검증한 전달 영수증을 대조한다. 노드는 개봉 후 단조 시계 120초, 소비 봉투 실행 기한, 세션 임대 또는 알려진 공급자 만료 중 적용되는 가장 이른 경계에서 폐기한다. 일치하는 `EnsureRevision`만 원자 소비하며 로컬 이미지가 검증돼 있어도 자격은 소진한다. 완료한 전달의 재송신은 영수증을 돌려주고 값을 다시 적재하지 않는다. 기존 효과 없음 또는 최종 실패가 확인된 경우에만 새 전달/소비 쌍을 승인한다. 불명 효과는 `Held(result-unknown)`이다. 공개 입력은 빈 자격 버전을 쓰고 K의 자격 필요 배치는 닫힌 실패다. 에이전트는 승인 HTTPS origin 강제 클라이언트로 manifest·blob을 직접 취득한다. 최초와 모든 후속 요청의 스킴·호스트·유효 포트를 승인 origin과 대조하고 해당 origin에만 자격을 붙인다. 교차 origin 리다이렉트와 승인 밖 인증 요청은 거부한다. 승인 digest 및 각 OCI descriptor의 digest·크기를 검증해 만든 OCI 레이아웃은 자격 없는 `docker load`로 적재한다. 정확한 승인 digest와 연결되는 이미지로만 실행한다. [구현·시험 계약](rulings/imagepull-contract.md).

`SignedEnvelope`의 1~9번은 설치·범위·노드·역할·대상·동작, 10번은 입력 digest다.
서명 동작은 `work.proto`의 10종이다. Docker 정지와 빈 소유 네트워크 제거는 `RetireRevision` 안의 실행 단계이며, 볼륨 삭제는 알파 밖이다. 기능을 열 때 `RETIRE_VOLUME`과 해당 정규 벡터를 추가한다.
11~13번은 정책·등록·신뢰 세대, 14~19번은 작업·단계·시퀀스·발급·만료·키다.
20번은 서명, 21~24번은 업무 digest·nonce·리스 펜스·타입 입력이다.
25~31번은 서명 형식·프로토콜 버전·자원 세대·작업 범위·자원 ID·자원 펜스·attempt다.
`WorkScope`는 필수 부모 ID의 조합을 강제하며 설치 범위에서는 내부 설치 운영 조직과만 결속한다.

1. `signing_format=1`은 Ed25519 순수 모드다. SHA-256은 입력·업무 digest에 쓴다.
2. 입력은 `WorkInput`의 명시적인 oneof로 구성하며 자유 형식 JSON/YAML, protobuf Any, map, 임의 명령이 없다.
   필드 번호 순서, 최소 길이 varint, 길이 접두어와 proto3 기본 생략, 나열된 repeated의 정렬 순서를 사용한다.
   아래 정렬 표의 키는 오름차순이며, 문자열은 정규화한 값의 UTF-8 바이트 순서, 숫자와 enum은 수치 순서다. 집합 키 중복을 거부한다. 반복 스칼라는 descriptor가 지정한 packed 형식을 사용하며, 선언에서 별도 presence를 가진 기본값은 존재 여부를 보존한다.
   타임스탬프는 유효 protobuf Timestamp의 UTC 초/nanos, UUID는 소문자 하이픈 표기, 문자열은 유효 UTF-8로 제한한다.
   허용 타입을 해석한 뒤 규범적인 재인코딩과 원본을 비교한다.
   알려지지 않은 필드·중복 scalar·상충하는 oneof·정규형 이탈은 서명 검증 경계에서 거부한다.
3. `input_digest = SHA256(canonical(WorkInput))`.
   서명 범위는 설치·범위·대상·작업·단계·자원·자원 세대·동작·입력 digest를 모두 포함한다.
   `work_digest = SHA256("codename.agent.v1/work-key/1" + NUL + canonical(봉투 필드 1~10, 14, 15, 27~29만 남김))`이다.
   `DeliverSecret`의 업무 digest 계산에는 `sealed_value`와 `delivery_key_id`만 비운 입력의 digest를 사용한다. 서명된 봉투의 `input_digest`는 실제 봉인 바이트·현재 키 ID까지 포함하며, 목적·시크릿 ID·버전·대상은 두 digest에 모두 결속한다.
   시도 식별자인 nonce·리스/자원 펜스·발급 시간·순번과 재발급의 승인 검증에는 아래 전체 서명을 쓴다.
4. 서명 메시지는 UTF-8 `codename.agent.v1/work-envelope/1` + NUL + `canonical(SignedEnvelope)`다.
   마지막 정규본에는 signature와 원본 `input` 필드를 비운다. 입력 digest를 직접 다시 계산해 비교한다.
   다른 용도의 영수증·체크포인트·등록 증명에 같은 문자열을 재사용하지 않는다.
   필요한 검증 키는 허용된 `key_id`, 용도, 유효 기간, 설치 및 신뢰 세대에서 찾는다.
   signer는 작업자가 제안한 타입 입력을 승인 기록의 불변 정규 입력과 같은 효과인지 다시 계산한다. 관리 작업은 API 권한으로 쓴 승인 근거가 없으면 서명하지 않는다.
5. TTL 기본 45초·최대 60초다. 노드는 서명한 hello의 CP 시각과 요청 왕복의 로컬 중간 시각으로 원시 벽시계 차이를 구한다. ±60초를 벗어나면 관측 전용이다.
   CP 추정 시각은 원시 차이를 보정하고 단조 시계로 전진시킨다. 보정 뒤 허용 잔여 오차는 왕복 시간의 절반·타임스탬프 정밀도·측정 뒤 드리프트 예산을 합쳐 최대 5초로 둔다.
   추정 CP 시각에 잔여 오차의 상한을 더해 발급+TTL을 확인하고 단조 수신+TTL과 비교해 이른 만료를 택한다. 불확실성이 5초를 넘거나 suspend·벽시계 급변이 관측되면 새 hello가 완료될 때까지 새 효과를 멈춘다.
   15초마다 signer의 현재 세대와 세션에 결속한 `SessionLease`를 갱신한다. 유효 기간은 최대 30초다. 에이전트는 런타임 호출 직전마다 단조 시계로 남은 유효기간을 확인한다. 만료됐거나 정책·epoch를 확인할 수 없으면 호출하지 않는다. 갱신이 거부되면 즉시 새 호출을 멈춘다.

| 정규화 대상 | 정규 키 또는 값 |
|---|---|
| `Hello.capabilities`, `HelloResult.capabilities`, `Observation.capabilities` | capability 문자열 |
| `Hello.roles`, `EnrollmentRequest.roles`; `ResourceObservation.conditions` | 각 enum 숫자. 필수 필드는 UNSPECIFIED 거부 |
| `HelloResult.resource_watermarks`, `ReceiptAck.resource_watermarks`, `HistoryRegression.resource_watermarks` | `resource_id` |
| `Heartbeat.observation_watermarks`(8) | `resource_id`. 같은 자원 중복은 거부하고 엔트리의 관측 순번까지 서명한다. 빈 목록은 기존 바이트와 같다. |
| `KubernetesInventory.nodes` · `KubernetesNode.labels` · `KubernetesNode.taints` | 각각 `name` · `key` · `(key, effect)`. 중복 거부 |
| `WorkReceipt.tunnel_connectors` · `ResourceObservation.ready_edge_backends` | 각각 `connector_id` · 문자열 값. 중복 거부 |
| `Observation.resources` | `(resource_id, placement_id, service_id, slot)`. 같은 리소스의 다른 슬롯 보존 |
| `RouteAddressEvidence.public_ips` | 정규 IP의 주소 계열·네트워크 바이트. IPv4 후 IPv6 |
| `WorkReceipt.resource_ids` | 리소스 ID |
| `EnsureRevision.secrets`, `RunBuild.secrets` | 시크릿의 `key`. 참조 버전·용도·전달 모드도 인코딩 |
| `EnsureRevision.volumes`; `EnsureRevision.ports` | 정규 `mount_path`; `name` |
| `EnsureRevision.restart_ordinal`(13) · `RetireRevision.restart_ordinal`(8) | 서명되는 `WorkInput`의 `uint64`다. 0은 proto3 기본값으로 생략하고 양수는 최소 varint로 인코딩한다. K 템플릿 교체는 `KubernetesRevisionStage.RESTART`(3)와 기대 활성 리비전을 함께 결속한다. |
| `WorkloadSettings.environment`, `RunBuild.build_args` | 엔트리 `key` |
| `WorkloadSettings.required_node_labels`(11) | `NodeLabel`의 `key` UTF-8 바이트순으로 정렬하고 중복 키를 거부한다. 각 `value`까지 입력 digest와 서명에 결속한다. proto `map`은 쓰지 않는다. |
| `ApplyRoute.backends` | 백엔드 `uid` |
| `BackendEndpoint` 6~8 | `revision_id`·`placement_id`·`workload_target_id`을 같은 백엔드의 서명 입력에 결속한다. Traefik 확정 레코드는 검증된 전체 풀과 함께 세 값을 보존한다. 이전 레코드의 빈 결속은 운영자 채택 증거가 아니다. |
| `ResourceObservation.route_transition_evidence`(28) · `RouteTransitionEvidence.backends` | `backend_id` 순. 전체 구성·개별 리비전은 Observation 서명에 결속한다. 중복 ID를 거부한다. |
| `ResourceObservation.docker_serving_revisions`(29) | `instance_id` 순의 Docker 인스턴스 집합. 중복 거부. 명시적 재시작 순번 0과 누락을 구분한다. 빈 목록은 기존 전상과 같다. |
| `ApplyRoute.expected_route_transition_digest`(11) | 채택 기준의 정규 `RouteTransitionEvidence`에 목적 문자열과 NUL을 붙인 값의 SHA-256. 값은 업무 입력 digest가 덮는다. |
| `ApplyRoute.gateway_listener`(12) · `BackendEndpoint.port_name`(9) | K Gateway 프로필에서만 채운다. 7·8·9·12번은 같은 `cluster_bindings` 행의 값이다. K 백엔드는 하나(`uid`=배치 ID, `port` 0)다. 에지·터널은 둘 다 비우고, K는 11번과 S-3 세 값을 비운다. |
| `LogBatch.entries` | 수신한 순서 유지. 같은 스풀 epoch의 `offset`이 엄격하게 증가해야 한다 |
| `CertificateResult.certificate_chain_der`, `EnrollmentResult.certificate_chain_der` | TLS 체인 순서(리프부터) 유지 |

`DeliverSecret`는 서명된 입력과 age 암호문 안의 `SecretDeliveryBinding`에 노드·등록 세대·봉인 키 ID·시크릿 ID와 버전·용도·단계 키를 결속한다.
터널 커넥터 토큰은 봉인값을 기존 `EnsureTunnelConnector` 서명 입력에 싣는다(D-053). `TunnelTokenBinding`은 `SecretDeliveryBinding`과 동일한 설치·조직·대상·노드·등록 세대·전달 키·시크릿/버전·용도 `connector`·작업/단계를 정규 인코딩한다. `signer`는 대상의 승인된 현재 키와 공급자 터널을 확인한다. 복귀 봉투는 현재 세션을 추가 결속한다(D-069).
암호화할 평문은 최소 varint 길이 접두가 있는 정규 `SecretDeliveryBinding` 뒤에 값 바이트를 붙인다. 에이전트는 자기 현재 신원·키와 외부 서명을 확인하고 열어 두 문맥을 다시 대조한다.
signer는 승인된 전달·목적과 현재 키 표를 조회한다. 이미 봉인한 시도가 미완료로 남으면 기존 효과 없음 확인 뒤 같은 단계 키와 업무 digest로 재봉인하고 attempt를 1 올린다. 효과 없음 확인은 직전 attempt의 Rejected 영수증 또는 적용된 재시도 해제다. Rejected 뒤의 자동 재발급은 한 번이고, 다시 Rejected면 작업은 `Failed`다. 미수락 입증·결과 불명은 `Held(result-unknown)`이고 `DeliverSecret`에도 재시도 해제를 연다.
작업 노드로 가는 전달(용도 `runtime`·`registry-pull`)은 세션에 묶인다. 노드는 세션 종료 때 보관한 봉인 값을 지우고, `EnsureRevision`·이미지 취득은 현재 세션에서 수락·완료된 전달만 쓴다. 같은 신원·등록 세대의 새 세션을 `signer`가 검증하면 이전 세션의 미완료 전달은 효과 없음으로 확정되어 보류를 벗어나고, 재전달은 다음 전달 단계로 낸다. 이전 세션의 전달인지는 Accepted·ResultUnknown 영수증의 세션 ID로 가린다. 영수증이 없는 `pending`은 미수락 입증(봉투 만료 뒤 저널 일치)으로 확정한다. 서명할 때의 세션은 기록하지 않는다(보충 2026-12-08). 그 단계에 뒤늦게 온 영수증은 기록만 한다. (D-055 보강 2026-12-08)
이미 완료됐으면 기존 영수증을 반환하고 확인 불가이면 `Held(result-unknown)`을 유지한다. (D-054 7항, D-069)
빌더 대상 전달의 `destination_ref`는 `build:<artifact_id>`이고 `secret.key`는 `source-token`·`registry-push`·BuildKit secret ID다. 빌더는 `RunBuild` 시작 전에 보유 집합을 봉투의 참조와 대조한다. 재시도의 전달은 새 단계다. (D-019 해석)

**역할별 영수증(A31).** 에지의 서명 `ResultUnknown`은 적용이나 활성 경로의 전진을 확정하지 않는다. 재관측과 영수증을 기다리며 해당 단계를 보류한다. 빌더의 `RunBuild`는 아래 분류를 사용한다. 응답 유실에서 CP가 가진 미확정 상태와 실제 빌더 영수증의 종결 상태를 구분한다.

| RunBuild 조건 | 영수증 |
|---|---|
| 실행 전 노드 조건 미충족 | `Rejected` · `E-RUN-002` |
| 실행 전 미지원 또는 입력 형식 오류 | `Rejected` · `E-RUN-001` |
| 수락 뒤 노드 측 중단 또는 준비·정리 실패 | `Completed` · `E-RUN-002`. 재실행은 새 단계 |
| 빌드 실행 중 상한 초과(단계 기한 20분, 출력 크기, 메모리 OOM) | `Completed` · `E-BUILD-002`. `resource`로 집계 |
| 그 밖의 확정 빌드 실패(빌드 단계 실패, 결과 형식 검증 실패) | `Completed` · `E-BUILD-001`. 사용자 빌드 실패(`user_build`)로 집계 |
| 분류 밖 실행 실패 | `Completed` · `E-PLATFORM-001` |
| 성공 | 코드 없는 `Completed` |

`RunBuild`는 `ResultUnknown` 영수증을 발급하지 않는다. 실행은 20분이고 worker의 River 작업 상한은 22분이다.
`RunBuild`는 `Completed`·`E-RUN-001`도 내지 않는다. CP가 받으면 분류 밖 실패로 보고 `platform_` 분류군으로 센다. 시작한 뒤 원인이 겹치면 노드 측 중단, `E-BUILD-002`, `E-BUILD-001`, `E-PLATFORM-001` 순으로 하나를 고른다. 빌드 실패로 `Failed`가 된 작업은 그 영수증의 코드를 `Operation.status.problem`에 싣는다. (D-019 보강)

#### 정규화 재현 벡터

합성 벡터의 UUID는 `00000000-0000-4000-8000-` 뒤에 12자리 십진수를 붙인다.
설치 1, 조직 2, 에이전트 3, 대상 4, operation 5, 리소스/터널 6, 그룹 7이다.
`WorkScope=ORGANIZATION`, `TargetKind=SERVER`, `AgentRole=EDGE`, `Action=RETIRE_TUNNEL_CONNECTOR`를 사용한다.
정책 2, 등록 3, 신뢰 4, 단계 2, 전달 순번 10, 리스 펜스 2, 자원 세대 8, 자원 펜스 3이다.
서명 형식과 protocol version, attempt는 각 1, 키 ID는 `fixture`, nonce와 테스트 Ed25519 seed는 각각 바이트 `00`~`1f`다.
발급 시각은 `2026-12-03T00:00:00Z`, 만료는 45초 뒤다.
입력은 `RetireTunnelConnector(tunnel_id=6, group_id=7)`이고 프로젝트·환경 필드를 비운다.
봉인 시험의 X25519 개인키는 노드 `20..3f`, 검증자 `40..5f`, 부정 노드 `60..7f`의 연속 hex 바이트다. challenge는 17, nonce는 `00..1f`, 만료는 시작 후 59초다. 봉인물 바이트는 ASCII `fixture-1`·`fixture-2`, 키 ID는 차례로 `00..1f`와 그 SHA-256이다. 전달은 secret 20, version 19, 목적 `runtime`, 키 이름 `credential`, file 모드, destination 6이다.

| 계산값 | 합성 결과 |
|---|---|
| `input_digest` (정규 WorkInput SHA-256) | `63c7433f368ade465be75d3ee7a89b9119e0862d4260ca2694e45b1a32f1ace3` |
| 업무 SHA-256 | `23bbc03e88c94d0a29d31a42f1e191c30c14d9d0a3f1fcc9881ab5ef3741e240` |
| 서명 | `cd3780fda61ea4b4ab91385167be34c4b18fb3e7c8e8b4f212c1d618ac1b825c2b2d2e50a950f466c168da62c30267017257dca14aab1f8c292f7cdce983220a` |

K 준비·전환 벡터는 `kubernetes.io/os=linux`, `topology.kubernetes.io/zone=fixture-a`를 정규 키 순으로 인코딩한다. [노드 라벨이 결속된 준비 봉투](blueprint/verification/agent-preimages.json)는 순서가 바뀐 입력의 정규형 일치, 중복 키 거부, 라벨 값 변경 시 기존 서명 거부를 확인한다.

#### 독립 서명 형식과 D-054 대응

공통 입력은 UTF-8 `codename.agent.v1/<용도>/1` + NUL + §6.2 정규 protobuf다.
서명 필드 자체를 비우고 아래 정규본을 사용한다.
키 ID·신뢰 세대·대상과 용도를 일치시킨다. 프로토콜 버전과 해당 세션/연결을 밖에서 대조한다.

| 메시지 | 용도 문자열 | 정규본과 권위 |
|---|---|---|
| CheckpointProof | `hello-checkpoint` | `HelloResult`에서 `checkpoint_proof.signature`만 비운 전체. fresh client nonce, challenge, session, 시간, 저널 head·마지막 영수증·정렬된 resource watermarks를 포함한다. 전이 증거가 있으면 그 자체의 서명도 포함한다. CP 작업 서명 키. |
| SessionLease | `session-lease` | `signature`를 비운 전 필드. agent·session·sequence·정책/등록/신뢰 세대·시각이 결속된다. CP 작업 서명 키. |
| SessionLease(갱신 준비) | `renewal-lease-prepare` | `signature`를 비운 동일 구조를 별도 용도로 서명한다. CP 작업 서명 키. 준비 서명은 갱신 확인에만 쓰며 일반 임대 검증에서 거부한다. |
| DataStreamGrant | `data-stream-grant` | `grant`를 비운 전 필드. `grant`는 raw Ed25519 서명, 서버는 세션으로 찾은 원본 claim·cursor·앱·작업·노드·만료를 다시 확인한다. CP 작업 서명 키. |
| ReceiptAck | `receipt-ack` | `signature`를 비운 전체. 커밋 순번·자원 워터마크, 노드·세션·challenge·신뢰/등록 세대를 서명한다. CP 작업 서명 키. |
| SealingKeyBinding | `sealing-key-binding` | §6.1의 정규 결속 전상. 노드 신원키와 challenge의 X25519 소유 증명을 모두 검사한다. |
| CertificateRenewal | `certificate-renewal` | `report_proof.signature`만 비운 전체. 현재 신원 Ed25519 키와 검증한 세션·challenge·agent ID·등록/신뢰 세대를 검사한다. |
| EnrollmentPoll | `enrollment-poll` | `proof`만 비운 전체. 고정 `poll_challenge`와 Enrollment ID를 묶어 해당 요청의 CSR 키로 서명한다. |
| TrustTransition | `trust-transition` | `signature`를 비운 전 필드. 이전/새 세대·설치·서명된 키 매니페스트 digest를 결속한다. 독립 복구 키. 옛 bytes 필드는 폐기 표시하고 수락하지 않는다. |
| WorkReceipt · Observation · JournalProof | `work-receipt` · `observation` · `journal-proof` | `report_proof.signature`를 비운 전 필드. 세션·challenge·신원·journal counter·보고 순번을 함께 서명한다. 노드 Ed25519 신원키. |
| Heartbeat · LogBatch · LogGap | `heartbeat` · `log-batch` · `log-gap` | 같은 ReportProof 경계에서 메시지별 전 필드로 용도 분리. 노드 Ed25519 신원키. |
| ScheduleLease(v0.8) | `schedule-lease` | `signature`를 비운 전 필드. 설치·조직·노드·일정 digest·각 세대·TTL을 결속한다. CP 작업 서명 키. |

기존 벡터와 같은 UUID·seed·시각 표기다. 아래 벡터는 00~1f 바이트를 nonce/기대 digest로 하고 키 ID는 fixture다. [벡터 검사](blueprint/verification/agent-vectors.py)가 실제로 비운 필드가 포함된 서명 전상의 hex와 digest를 [합성 기대값](blueprint/verification/agent-preimages.json)에 대조한다. 기존 고정 벡터는 코덱 격식을 확인하며 일부 런타임 필수 필드를 생략한다.
Checkpoint는 protocol 1, session 8, 신뢰 4·등록 3·정책 2, 저널 카운터 7·영수증 6, 자원 6/세대 8이다.
Lease는 session 8·agent 3·sequence 1, 같은 세대다.
Grant는 session 8·stream 9·app 10·operation 5·agent 3·신뢰 4·cursor epoch 11/offset 7이다.
발급 0초·만료 30초다. Transition은 설치 1·이전 3·신규 4·manifest digest 00~1f다. 안 적힌 필드는 기본값이다.

| 용도 | 서명 입력 SHA-256 | 서명 |
|---|---|---|
| `hello-checkpoint` | `7ea2002ea67aec260f24821cda9f6552acc07618915cc78ee8ba016e0ed76505` | `3f9b595a6c9872f73c0e456e95430968ceecd2e7a5849c1dbd31e13684fa3049f0da3fc2e640976dd7f6a26d24da546c435d1187a0f0e237683006c6e2c12a05` |
| `session-lease` | `6ea9505b0e7fc8cb28fdc6b5502e9a57fc4bec539895f916e091c1e29cda561d` | `b517c0541c22c0dc0ef554476379d16ee9ca92268c85c13437f8e455c75a6906041a7077ac084743bcb09a6de2a17c0eb08c7382423ab530784c1ea6e4c9e202` |
| `data-stream-grant` | `633f7f1a9f364a1785486cefc9cb6cb1a4f95ddae977b1ecc81dc82d5148e0ad` | `0df55ce92b213efd063e78ec0174f3f011263de0e7fafdf22aff607f0a6aa62fe51e3be6ab6d865a8794504eb6aef572322c7b016df6f6294b44b4199ca31c06` |
| `trust-transition` | `b20bb29bdbf28c1b4cd6cb278f2414b7c22a6c214c516ccdeb1cbc7a2db365f1` | `286180558da90d9a2e9992f22dd40cbb3a34e492d44616056efdc7ce5bd9bc7735b1d564fa595ab3b0845e7a18c1011d34d30add0eaffc5dbeff3b45d1607d02` |


노드 보고 벡터는 ReportProof의 세션 8, 노드 3, 카운터 7, 순번 6, challenge 00~1f 및 키 ID fixture를 공유한다.
영수증은 작업 5/단계 2/전달 1, 대상 4, 신뢰 4·등록 3, attempt 1 및 Completed다.
관찰은 순번 6과 자원 6·리비전 12·서비스 13·배치 14·슬롯 1·단계 5/2·세대 8·Ready를 쓴다.
저널은 인스턴스 15와 head 00~1f, 이전 head 32개 영 바이트다.
Heartbeat는 세션 8·순번 6·신뢰 4·등록 3·writable, LogBatch는 spool 11/offset 7과 빈 레코드, LogGap은 spool 11/7~8 및 Retention이다.
갱신 벡터 `renewal-lease-prepare`는 같은 세션의 순번 5로 준비 응답을 서명한다. `heartbeat-renewal-confirmation`은 순번 6과 이 준비 서명을 결속한다. [고정 서명 전상](blueprint/verification/agent-preimages.json)
일정 임대는 설치 1·조직 2·노드 3·일정 16·신뢰 4·등록 3·정책 2와 24시간 TTL이다.
`heartbeat-observation-watermarks`는 같은 하트비트에 자원 17·6의 관측 순번 5·4를 이 순서로 넣어 `resource_id` 정규화와 중복 거부를 확인한다(합성 기대값에만 있고 아래 표에는 없다). 표에 없는 필드는 기본값이고 명시한 digest는 모두 00~1f다. 다중 슬롯은 동일 리소스의 슬롯 3·1 및 두 조건과 비정렬 capability를 넣어 정규화·중복 거부를 확인한다. 갱신은 위 ReportProof·등록 3·신뢰 4·합성 CSR 바이트 `fixture-csr`, poll은 접수 23과 challenge `00..1f`를 사용한다. 복귀 벡터는 agent 3·등록 세대 3·RETURN 결속을 쓴다. 추가 벡터는 이전 CP 서명 값의 역행과 미확인 보고 구별, 등록·복귀·교체 결속, 재봉인, 헬스 기준 변경에 따른 WorkInput digest 변경을 다룬다.
재시작 정규 입력은 리비전 12·서비스 13·배치 14에서 Docker 슬롯 1의 새 순번 2, 은퇴할 순번 1, K의 `RESTART` 순번 2와 기대 활성 리비전 12를 쓴다. 순번을 0으로 바꾸면 입력 digest가 달라진다. [정규 입력 벡터](blueprint/verification/agent-preimages.json)
K Gateway 라우트 정규 입력(`work-input-kubernetes-route`)은 라우트 6·그룹 7·호스트 `app.example.test`, 네임스페이스 `fixture`, Gateway `gateway-system`/`gateway`, listener `https`, 배치 14의 백엔드와 포트 이름 `http`를 쓴다. listener나 포트 이름을 바꾸면 입력 digest가 달라진다. [정규 입력 벡터](blueprint/verification/agent-preimages.json)

| 용도 | 서명 입력 SHA-256 | 서명 |
|---|---|---|
| `certificate-renewal` | `44dbc7ea54f3e5896afd2bcd66a70bf47a4f2050b37bb5552d0d40509b9ad61c` | `95ce7e21a473a8ec6509cebae5006d6c522d202ae49b8b835d968305ff887f3b932b8ece1dd47e8be03ff681afcb5088ad4a5ed75caea6c5e4add6606549950d` |
| `enrollment-poll` | `494fd770f6567bb272cd00934a5f54736354499f7efe608bae2f88f28fbe0503` | `64087981141c5aa1eb964fb866290a7656fdedd7f589103cb921e6d3988bbcbcf7153545c458f45baf9b29a2518348a52260b3af7b0034305061ad253660f50b` |
| `sealing-key-return` | `691d141e2dd035ed79a51cbe1e71ca1777a4683ed863d316a3198798a35d3d99` | `1412db8ced7068654c503158601b77fa2c0c7404cbeb6160c527966468aea7aa15ea228b7e4536e52986aa132698d45d4d724f4f1e2adb12a729e89cca00b109` |
| `work-receipt` | `79fb06bf178e775707337a913aabe98921203851dfff82607afd1e8b67272812` | `6c212cdcf9ba7884e36cc2d8cf17291235f91085290c274b3343fcf9a383d784614d7d0442d3014854205df1347624ce115955e008230676d11e54b52652bd03` |
| `observation` | `4fec1e7481ec582dc88baff73066732d2b7d7168c50318a09e305fa169437fc4` | `5d8837345fc878a30a90027c80db728b797c9be4680978ba090aba416c8363db2b74e8b7c7a248eff312da677281d8997a1a7ba87d494c02367488e457cbe407` |
| `journal-proof` | `2b041640ebe72500652e3b0ad21db78f4a053f28207d62307187fb367c38fe05` | `bf2d216545cf72bda32f09f76f06139872d0cb1fa600c5480835b28fb6a72633a4f38573d67619836097148159ff0ac837fa5337e2f52c35acfacde994a58703` |
| `heartbeat` | `5bec1ba43c803ccf7135082693bd4a085fc04ec117052cbf99843952acdbdba5` | `0a8cfa1f05133d7d54d297366d7d7785375d740e97eb50a26a070d84f7dde9f31cd49f38ab3ec5cd0f6b445d418d1414ec95f672687943e01999a2356878300a` |
| `log-batch` | `8645e08070cf75d51146b10bc2b2402be432ab858adbea530c733694c0b395af` | `0981892557694de3b2b19d8f71a84415b3310f137a0f81ad5a98206d18a9884ca53a6d8a79f6f7befe94e6c0e1fb426f521192ffe27c959d54505aeff26d6801` |
| `log-gap` | `aad9859c25cab96cdf082c09b9187fd55c029e72aa38052a88a334078bb7c11d` | `84e8b7de8341ee4d0ce0a84ed14b253122ca7afdb777c0dc48f4295c451eb0b8743ae0e8bec8b3fc184f95bef14563869889449916ecfcef28f873df14f36e05` |
| `schedule-lease` | `db1dc164b4f903e7062a3d17ae8f7235c39cf2127f443c5c9027c48a2d46dad7` | `a8250fce8f56ef9e57ff5aa2dfdc9032fce6fbce0bbc048c503d2ef85ef476766750aca682b60ffb7c383b00d49e7e6b79b2af7de6d6a7fb6f324632028f1804` |

| D-054 | 필드/경계 | 서명·시험 |
|---|---|---|
| 1·2 | TLS 등록/운영 포트 7444/7443, 미인수 인증서와 준비 응답 수신 확인 | 발급 응답 유실 뒤 현재 challenge의 새 `ReportProof`로 같은 serial을 재인수한다. 인수 커밋부터 겹침 최대 30초, 폐기·등록/신뢰 세대 변경은 거부한다. 등록은 API 토큰 검사·signer 발급·IP 제한·감사를 거친다. |
| 3 | 봉투 자원 세대·펜스, 생성 시의 `codename.example/generation`·`codename.example/fence`, 저널의 최고 수락 값 | 생성 라벨은 불변이다. 같은 리비전 재적용은 새 저널 세대·펜스로 전진한다. 더 높은 소유 라벨·과거 봉투·보고 변조는 거부한다. |
| 4·12 | CP 서명 server_time·봉투 issued/expires, 노드 단조 RTT | 원시 ±60초, 보정 잔여 최대 5초, 발급/수신 중 이른 deadline, suspend와 겹침 최대 30초. |
| 5·6·13 | Hello의 에이전트/와이어 버전·capabilities·journal_schema_version·저널 head, HelloResult의 마지막 영수증과 `ResourceWatermark.max_generation`, TrustTransition | 양측 서명 상태 대조·미전송 증거 조정, 교대 창 밖 동일 신원 둘 다 격리. D-071은 §6.3의 확인한 값에 적용한다. |
| 7 | signed attempt 및 영수증 attempt·세대·펜스 | 동일 불변 digest만 시도 증가. 낮은 attempt 거부와 효과 불명 Held. |
| 8 | SessionLease·DataStreamGrant | 온라인 철회 60초와 스트림 종료. v0.8 일정 임대는 별도 목적 서명, 최대 24시간, 오프라인 만료 후 새 일정 실행 금지. |
| 9·10 | agent_version·protocol_version·capabilities·journal_schema_version, 동작별 최소 제품 마이너 | 양방향 N/N-1·미지원 미완료 Held, 저널 expand/contract. 1~9항과 11~14항은 IR-2 전 02·03·12 선동결. |
| 11 | 위 용도별 서명 메시지 목록 | 키 용도, 도메인·정규본·합성 벡터를 함께 고정한다. |
| 14 | `ResourceObservation.resource_generation`·`applied_*`는 저널의 마지막 성공 단계, 리비전·스펙/이미지·슬롯·조건은 실제 슬롯의 현재 컨테이너/Pod | `WorkReceipt`의 펜스·attempt·세대와 관찰을 함께 대조한다. 수락만 된 단계나 실패·효과 불명은 성공 워터마크를 바꾸지 않는다. |

`WorkReceipt`의 Completed와 code는 성공과 확인된 실패를 구분한다. Rejected는 시작 전 거부다. 라우트 적용이 같은 Apply 안에서 시작 전 상태로 되돌아간 것을 확인한 경우도 남은 효과가 없으므로 Rejected다(§3.1 Docker 경로 복구, §4.4 「K Gateway 라우트」).
ResultUnknown은 종결 전 단계로 `Held(result-unknown)`을 요청하며 완료나 재발급의 성공 근거가 될 수 없다.

### 6.3 자원 순서·보고 위조 방지·저널 되감기

**운영자 채택(S-3, 사용자 결정 #20).** 폐기되거나 검증할 수 없는 키의 기존 전환 의도는 미결로 보존한다. `planAdoptOperationTransition`과 공통 적용에서 현재 신원의 최신 서명 관측, 대상·자원·열린 사건·기존 기준을 결속하고 사람의 동작별 MFA와 사유를 받는다. `signer`는 승인 원장, 현재 신원·세션·세대·자원·관측 서명, 최신성, 쓰기 주체 차단과 펜스를 검증한다. K는 안정 Service의 실제 선택자, Docker·에지는 배치·라우트의 승인된 리비전과 백엔드를 기준으로 채택한다. 검증 거래의 새 기준과 펜스, 채택 결과와 감사는 한 번만 커밋한다. 기존 서명 의도와 미결 기록은 채택 기록과 연결한다. 첫 후속 서명은 새 기준과 더 높은 펜스를 쓰고 실행기가 실제 상태와 기대값을 대조한다. 사건 작업은 채택 뒤에도 `Held(result-unknown)`로 남는다. 첫 후속 롤아웃이 그 실행을 인수하는 `worker` 거래에서 `PartiallyApplied`나 `Cancelled`로 종결하고 감사로 채택과 잇는다(§7 «채택된 보류의 예외», D-056 보강).

`signer`는 그 봉투와 `transition_adoption_uses` 행을 한 거래에서 커밋한다. 서명 시각은 같은 봉투에서 가져온다. 같은 채택을 사용한 새 봉투는 `E-RUN-002`로 보류한다. 거래가 롤백되면 현재 증거를 다시 검사해 재시도할 수 있다. 커밋된 동일 봉투의 재전송에는 기존 유효성·펜스 규칙을 적용한다. 커밋 뒤 노드 거부·완료 실패·결과 불명은 사용을 되돌리지 않는다.

Docker·에지 라우트의 `ApplyRoute` 11번은 요청 대상 프로필의 활성 경로 전체를 변경 직전에 비교한다. 프로필을 바꾸는 첫 후속 작업에서는 새 프로필에서 채택 기준인 기존 활성 경로를 입증할 수 없고, 백엔드가 비어 있는 제거 봉투에도 이 값은 허용되지 않는다. v1은 이 요청을 `E-RUN-002`로 보류하고 새 서명·채택 소비·외부 효과 없이 기존 서빙을 유지한다. 운영자는 현재 프로필에서 첫 후속 전환을 적용해 채택을 소비하고, 검증된 완료 영수증으로 기준을 확정한 뒤 §4.4의 일반 노출 전환을 새로 승인·적용한다. 결과가 불명이면 프로필 교체는 계속 보류한다. K Gateway 라우트의 `ApplyRoute`는 서빙 리비전을 바꾸지 않으므로 전환이 아니다. 11번을 비우고 채택 대상에 들지 않는다(D-029 보강).

검증된 종결 결과로 기준을 다시 확정할 수 있으면 일반 전환 규칙을 따른다. 결과가 불명이면 해당 전환을 보류한다. 긴급 복구 또는 신원 교체로 후속 의도가 별도의 채택 대상 미결 사건이 되면, 이전 쓰기를 막고 현재 서명 관측·더 높은 펜스·새 동작별 MFA로 그 사건을 채택할 수 있다. 이미 닫은 사건과 그 펜스는 재사용하지 않는다. [S-3 구현 요구사항](rulings/s3-k5-requirements.md)

업무를 다시 식별하는 키는 설치·조직 안의 `(Operation, step, target)`이다.
대상, 자원 및 실효 타입을 digest로 결속하므로 같은 키로 다른 내용을 재발급할 수 없다.
재발급은 동일 digest에 attempt를 1 올리고, 낮은 attempt를 거부한다. ACK·임대 상실 시 재발급 전에 서명된 관찰과 영수증으로 효과를 확정한다.
워커가 DB 행을 얻을 때 리스 펜스가, 자원 쓰기 권한을 다시 발급할 때 대상별 자원 펜스가 단조 증가한다.
실행기는 SQLite에서 `(자원 ID, 최고 generation, 최고 fence)`를 잠금과 함께 영속한다.
낮은 세대·낮은 펜스는 거부하고, 같은 버전에 같은 업무 digest면 기존 영수증을 반환한다.
DB 리스와 로컬 자원 펜스 중 하나라도 유효하지 않으면 새로운 실행 단계를 시작할 수 없다.
Docker 라벨·K 소유 상태·에지 라우트 파일에 영속적 효과 표식을 저장해 중단 직후에도 비교한다.
Docker의 `codename.example/generation`·`codename.example/fence`는 생성 시점의 세대·펜스를 앞 0 없는 십진수로 쓴다. 봉투보다 높은 라벨을 단 소유 객체는 `E-AGENT-003`으로 거부한다. 같은 리비전·순번·스펙 digest·이미지·네트워크를 재적용하면 컨테이너와 라벨을 보존하고, 정지 상태라면 시작한 뒤 준비를 확인한다. K도 같은 순번의 Deployment 템플릿을 유지한다. 재시작은 순번이 다른 같은 리비전의 교체다.

Docker는 컨테이너 신원의 `codename.example/instance`에 순번을 앞 0 없는 십진수로 쓰고, 순번 1 이상은 이름에 십진수 접미사를 붙인다. 순번 0은 기존 이름과 스펙 digest를 사용하며 라벨 없는 기존 소유 컨테이너도 순번 0으로 판정한다. 같은 리비전에서 다른 순번을 가진 컨테이너는 각 인스턴스의 소유 표식을 확인해 공존시킨다. 호스트 한 곳씩 새 인스턴스를 준비하고 실행 상태·스펙·라벨과 지속 readiness·운영 경로를 검증한 뒤 라우트를 전환한다. `RetireRevision`은 온전히 일치하는 리비전·순번의 컨테이너를 골라 드레인한다. 단일 쓰기 볼륨은 기존 writer 정지 뒤 새 writer를 시작하며 실패하면 이전 writer를 재기동해 검증한다. (D-054)

노드는 슬롯의 마지막 성공한 `EnsureRevision`이 가리키는 `(리비전, 순번)`으로 실제 컨테이너 또는 K Pod를 관측한다. 현재 인스턴스가 없으면 `MISSING`, 슬롯 은퇴에 성공했으면 항목을 내지 않는다. 서명 관찰에는 마지막 성공 단계의 `resource_generation`·`applied_work_digest`·`applied_operation_id`·`applied_step`을 전한다. CP는 순번을 결속한 기대 스펙과 단계 digest, 준비 조건을 대조하고 새 펜스는 서명 영수증과 저널에서 확인한다. `restart_count`는 인스턴스 안에서 런타임이 다시 시작한 횟수이며 새 인스턴스에서 0부터 센다. (D-054, CT-LC-02·06)
환경의 상태 저장 데이터는 동일 writer를 유지한다.
교체 노드가 별도의 물리 실행기라면 이전 노드의 효력 종료나 writer 펜싱이 확인될 때까지 신규 writer를 시작하지 않는다. (D-011·D-012, DR-02-01, QA2-003, RT-006)

노드는 Ed25519 노드 신원키로 `WorkReceipt`, `Observation`, 하트비트·스풀의 보고 digest와 세션 challenge·counter·report sequence를 서명한다.
CP의 worker는 signer의 신원·폐기 기록과 연결 시 CP가 만든 challenge로 보고를 검증한다.
서명 식별자는 mTLS 경로에서 주장한 노드 정보와도 비교한다.
보고 서명 입력은 `codename.agent.v1/<§6.2 표의 용도>/1` + NUL + 서명 필드를 비운 정규본이다. 현재 32바이트 challenge를 ReportProof에 넣고, JournalProof의 기존 challenge 필드와 일치시킨다.
CP는 재전송의 현재 challenge에 대한 서명을 검증하고, 수락 기록에는 서명 필드·세션 ID·challenge를 비운 보고의 정규 digest와 순번을 비교한다. 검증·커밋한 영수증의 정규 서명 입력(용도 접두 포함)과 서명은 보존한다. signer가 현재 세션과 커밋 워터마크를 확인해 ACK에 서명한 뒤 gateway가 중계한다.
**갱신 인수(B6-04, D-054).** signer는 인증서 원장에서 미인수를 확인한다. 서명된 `HelloResult.session_id`는 `codename.renewal-session/1`과 NUL, 현재 DB 활성 세션 UUID 바이트, 후보 인증서 SHA-256 지문, hello의 32바이트 client nonce, 서버 시각의 Unix 나노초를 big-endian 64비트로 인코딩한 값을 이은 뒤 SHA-256의 처음 16바이트에 UUIDv8 버전·RFC 변형 비트를 넣어 만든다. signer는 재전송 승인·준비·확인에서 결속을 다시 계산한다. 일반 `Confirm`은 미인수 인증서 또는 이 갱신 체크포인트로 쓰기 세션을 확정하지 않는다. gateway의 로컬 연결 기록과 무관하게 같은 조건을 적용한다.

인수 전에는 `agent_progress_checkpoints`의 `renewal_replay_session`·`renewal_replay_for`·`renewal_replay_until`·`renewal_replay_after`·`renewal_replay_through`로 미확인 영수증의 재전송만 허용한다. signer는 현재 challenge의 저널 증명을 검증하고 후보·기존 활성 세션과 증명 만료, 서명된 hello의 `expected_journal_counter` 하한과 검증한 후보 저널 상한을 기록한다. worker는 기존 서명·폐기·세대 검증에 더해 커밋 직전에 두 세션·만료와 `(after, through]` 범위를 다시 확인한다. 확인 전 EOF·시간 초과에는 후보 요청을 취소하고 그 후보의 허용을 지운다.

후보의 첫 유효 Heartbeat에는 `renewal-lease-prepare` 용도의 `SessionLease`를 보내며 기존 인증서·세션·작업 임대를 보존한다. 후보는 다음 Heartbeat의 9번에 64바이트 준비 서명을 담아 노드 신원키로 함께 서명한다. 일반 Heartbeat에서는 9번을 비우므로 기존 서명 전상과 같다. signer는 준비 서명의 용도와 유효기간, 후보 세션·노드·세대·정책·다음 순번·현재 challenge, 서명된 체크포인트의 활성 세션 결속을 검증한다. 그 거래에서 인증서와 세션을 교체하고, 재전송 허용 다섯 열을 함께 비우며 `session-lease`를 발급한다. 후보 작업은 이 임대 검증과 이전 로컬 스트림 종료 뒤 시작한다. 최종 응답이 유실되면 같은 인증서로 재접속하며 이전 세션은 다시 활성화하지 않는다.

signer는 일반 확정 또는 갱신 인수와 같은 거래에서 `agent_progress_checkpoints`의 `session_live_until`과 `session_remote_address`를 기록한다. 검증한 하트비트는 DB 시각을 `session_heartbeat_at`에 남기고 생존 기한을 30초 연장한다. 첫 작업 임대를 발급한 뒤 다음 서명 하트비트를 검증하면 `session_lease_acknowledged`를 참으로 기록한다. 접속, 임대 갱신, 종료, 교체는 현재 활성 세션에 결속한다. 일반 확정 IPC 응답이 유실되거나 취소돼도 gateway는 확정에 사용한 세션 ID로 종료를 요청하고, signer는 그 ID가 여전히 활성인 경우에만 생존 기록을 지운다. 겹침 판정과 세션 수신 확인은 제품 및 독립형 gateway에서 같은 signer DB를 쓴다. 네 열과 CHECK는 미출시 0153에 포함한다. 검증한 하트비트의 저널 카운터가 확인 카운터와 같으면 같은 거래에서 저널 일치 기록 `journal_proven_counter`·`journal_proven_at`(쓰기 문장의 `statement_timestamp()`)을 남긴다. 이 쓰기는 카운터·세대·활성 세션이 하트비트와 같은 행에만 한다. 세대나 저널 인스턴스를 바꾸는 쓰기는 두 열을 비우고, CHECK는 두 열이 함께 있고 일치 카운터가 카운터를 넘지 않게 한다. 두 열과 CHECK는 미출시 0156에 포함한다(D-055 보강 2026-12-05).

gateway는 서명을 만들거나 검증 결과를 권위로 대체할 수 없다.
업무 영수증은 SQLite 수락 영속 → 실행 → 자원 관측 또는 완료 영속 → 업로드 → CP에서 검증·커밋 → ACK 순서다.
ACK 유실은 같은 보고를 재수집해 같음을 확인한다.
변조된 주장, 같은 보고 순번의 다른 digest, 이전 세대의 새 결과는 거부·감사한다.

**관측 순번 하한**(K-3, D-015 해석 보강). 관측은 Ack를 받지 않고 worker가 저장하므로, worker나 gateway가 더 새로운 관측을 숨기면 `signer`는 알 수 없다. 그래서 노드는 하트비트마다 `observation_watermarks`에 이 세션에서 관측을 보낸 자원별 마지막 `Observation.sequence`를 싣는다.
- 형식: 자원당 하나이고 서명 입력은 `resource_id` 순 정규형이다(코덱의 집합 키 `resource_id`, 같은 자원 중복은 거부). 순번은 0보다 크고 그 하트비트의 `sequence`보다 작다. 관측을 아직 보내지 않은 자원은 넣지 않는다. 목록은 4096개 이하이고, 넘으면 노드는 순번이 큰 4096개만 싣는다. 가장 최근 검증된 하트비트에서 빠진 자원은 현재 하한이 없는 것으로 다룬다. 기존 최대 순번은 같은 세션에서 나중에 다시 등장한 자원의 역행 검사용으로 보존한다.
- 기록: `signer`의 하트비트 리스 검증(`lease`)이 서명을 확인한 뒤, 같은 세션의 기록보다 순번이 줄었거나 형식이 틀리면 하트비트 순번 역행과 같이 리스를 거부한다. 통과하면 `signer` 전용 표에 (조직, 에이전트, 자원)마다 한 행(세션 ID, 관측 순번, 하트비트 순번, 검증 시각)을 쓴다. 새 목록과 현재 검증 하트비트 순번을 원자 반영한다. 발급 거래도 같은 하한을 읽어 확인하며 이전 세션·이전 목록의 하한을 쓰지 않는다. 새 세션의 첫 기록이 이전 세션 행을 바꾸고, 자원의 은퇴 완료 영수증을 검증하면 행을 지운다. `signer`만 읽고 쓴다(조직 RLS, 이관 1개, 번호는 구현 이관의 다음 빈 번호).
- 사용: 운영자 채택(#20)과 K 지속 준비(A01 보강)는 가장 최근 검증 하트비트의 유효 하한 이상인 현재 세션 관측을 쓴다. 기록 누락·이전 세션·하한 미달이면 채택은 `E-RUN-002`로 보류하고 지속 준비는 `SHIFT`를 서명하지 않는다. 하한은 하트비트와 함께 `signer`에 바로 커밋되고, 그 순번의 관측은 수신함·`worker`를 거쳐 늦게 저장된다. 그래서 채택 계획·적용에서 실패 조건이 「하한 이상의 저장 관측 없음」 하나뿐이면, `api`는 관리 요청 한도(§7, 15초) 안에서 검토를 다시 요청한다. 검토마다 짧은 거래를 따로 쓴다. 끝까지 없으면 `retryable: true`로 답하고 계획과 일회 MFA 증거를 소비하지 않는다(D-015 해석 2026-12-08, N9).
- 호환: 출시 전이라 능력 협상은 두지 않는다. 8번 필드가 없는 하트비트는 빈 목록이고, 그 세션의 관측은 세 판정에 쓰지 않는다(닫힌 동작). 빈 목록의 서명 입력은 지금의 `heartbeat` 벡터와 바이트가 같다. 값이 있으면 같은 서명 도메인에 정규 목록을 포함하며, `heartbeat-observation-watermarks` 벡터를 추가한다. 필드를 모르는 검증기는 비어 있지 않은 목록을 생략해 서명을 재검증하면 안 된다. CP 검증기를 먼저 올린 뒤 보고를 활성화한다. 하한은 검증한 하트비트 시점까지의 누락을 탐지한다.

**K 지속 준비**(D-012 해석 A01 보강). K의 `minReadySeconds`도 Docker처럼 CP가 판정한다. worker는 현재 세션의 노드 서명 `Observation` 가운데 후보 자원(리비전·서비스·배치·재시작 순번·자원 세대·준비 인스턴스 결속)의 가장 새로운 연속 구간을 찾는다. 구간의 모든 관측은 Ready이고, 이웃한 관측의 서명된 `observed_at` 간격은 8초 이하이며, 가장 새로운 관측은 서명된 현재 세션의 CP 시각 기준으로 8초 안이어야 한다. 구간 길이가 `minReadySeconds` 이상이면 `SHIFT`를 요청한다. Ready가 아닌 관측, Pod 교체나 Ready 조건 전이로 인한 후보 인스턴스 증거 변경, 8초를 넘는 간격 또는 세션 변경은 시계를 다시 시작한다. `signer`는 worker가 보존한 각 관측의 서명 입력과 서명을 직접 검증해 같은 규칙을 다시 계산하고, 가장 새로운 관측의 순번이 위 하한 이상일 때만 서명한다. `Deployment.spec.minReadySeconds`는 렌더하지 않고 이 판정에 새 proto 필드는 없다.

Hello의 `journal_instance`, 단조 counter, digest를 CP 쪽 노드별 최신 체크포인트와 비교한다.
CP의 `HelloResult`는 signer가 새 client nonce와 현재 challenge에 결속한 신뢰세대·기대 counter·head digest·마지막 영수증 순번·리소스별 최대 세대를 `CheckpointProof`로 증명한다.
노드는 처음으로 전달되는 세대 전진을 복구 신뢰 앵커로 검증한다.
CP와 노드는 `JournalProof`까지 완료한 뒤 쓰기 가능 상태로 전이한다.
같은 인스턴스에서 로컬이 뒤처지거나 동일 counter의 digest가 다르면 새 효과를 잠그고 `Diverged`로 관측·재검증한다.
같은 신뢰 세대에서 새 `HelloResult`가 이전 CP 서명 `ReceiptAck`·hello 체크포인트의 영수증 순번/자원 워터마크 또는 서명 봉투의 `resource_generation`보다 낮으면 노드는 새 효과를 막는다. 대조한 이전 CP 원본(봉투인 경우 서명 헤더)과 새 hello 전상의 digest를 `JournalProof.history_regression`에 넣는다.
signer는 `HistoryRegression.committed_evidence`의 `previous_checkpoint`·`previous_ack`·`previous_envelope` 세 분기를 받는다. 이전 CP 서명과 현재 인증된 hello·노드 보고를 독립 검증한다. 봉투 분기(`previous_envelope = 6`)는 설치·조직·대상·노드·등록 세대·신뢰 세대를 대조하고, 봉투의 자원 ID에 해당하는 현재 워터마크와 `resource_generation`만 비교한다. 다른 자원이나 등록·신뢰 세대의 봉투는 근거로 사용할 수 없다. 확인한 역행에 §8.3의 설치 보류를 건다.
수신함 INSERT 또는 검증 커밋 전의 미확인 로컬 보고 구간은 CP head부터 연접한 영수증을 재전송해 조정한다. 노드는 현재 세션·신뢰 세대 및 서명 검증 뒤에 CP 확인 바닥을 SQLite에 영속한다. (D-054·D-071)
노드 두 개가 같은 신원으로 경쟁하면 둘 다 쓰기 보류 상태이고 교대 인증서를 정상 인수한 경우만 예외다.
CP 복원과 VM 복원이 동시에 일어날 때는 §8의 독립 신뢰·폐기 체크포인트와 구 CP 펜싱이 필요하다.
실행 결과의 진위를 독립적으로 확인하지 못하면 보류한 채 운영자 재조정을 요청한다. (D-011·D-021, RT-006·007·008)

| 벡터 | CP/노드 단언 |
|---|---|
| 같은 단계·digest 재전송, ACK 손실 | 동일 결과를 반환하며 부작용은 한 번이다. |
| 기존 `Shift` 축출 뒤 이전 세대 봉투 전달 | 낮은 자원 세대·펜스를 거부하고 살아 있는 트래픽·설정을 보존한다. |
| 다른 노드·조직·대상·역할·입력·nonce | 서명 또는 범위 비교 실패, 저장/실행 시작 0건. |
| 보고자와 원래 서명 불일치·만료된 세션·이전 counter | 재조정 대기, 작업을 완료로 표시하지 않는다. |
| 노드 복제·스냅숏 되감기 | 새 부작용 없이 `Diverged`, 구 CP 쓰기·발급 차단. |
| CP 확인 값의 역행과 미전송 영수증 | 서명한 CP 확인 값의 실제 역행에서 설치 보류·효과 0. ACK 전 정상 단절은 증거 재전송 뒤 진행. |
| 안전 시간 ±60초 경계, 만료, 호스트 suspend | 만료 후 새 효과 0. 지원 시각 경계와 단조 시간 시험. |
| 양방향 N/N-1, N 전용 미완료 봉투, 구버전 롤백 | 기존 작업 증거 유지, 제약에 맞는 교집합만 writable. |
| 만료 복귀 승인·직전 인증서 갱신 중 연결 경합 | 승인 없는 복귀 거부, 새 인증서의 동일 신원 인수 및 옛 연결 종료. |
| 갱신 발급 직후 응답 단절 | 발급 뒤 30초가 지나도 이전 인증서가 유효하면 현재 challenge로 같은 serial을 재인수해 새 Hello에 도달한다. 인수 커밋부터 겹침을 세고 다른 세션의 증명은 거부한다. |

## 7. 동시성·취소·멱등성

모든 I/O는 `context.Context`를 첫 매개변수로 받는다.
리스너에서 역할 루트 컨텍스트 → 요청 → 단일 거래·외부 호출을 전파한다.
비동기 work를 API 요청의 컨텍스트로 실행하지 않는다.
접수의 202 이후 워커가 작업 컨텍스트를 만들고 작업의 자체 deadline, 취소와 권한 회수로 중단한다.
`WithoutCancel`은 2초 롤백·리스 반납·하네스 소유 자원 정리처럼 별도 상한을 설정한 정리에만 사용한다.
각 worker·stream의 goroutine·버퍼·에러 전달을 제한하고 SIGTERM 시 접수 중단 → 진행 취소/정리 → 세션 종료 → 프로세스 경계를 지킨다. (D-009~D-011)

| 경계 | 초기 기본값 | 취소/실패 시 |
|---|---|---|
| 일반 관리 HTTP·DB | 요청 15초, DB statement 3초·lock 1초, 읽기 본문 1 MiB·서명 웹훅 1 MiB | 원자 거래 미커밋, 인증·폴링 한도 전파. |
| 외부 제어 API·프로브 | 단일 호출 10초, probe DNS·연결·TLS·헤더 예산 포함. 공급자 응답 1 MiB | 절대 시간·`Retry-After`·남은 budget을 확인한다. |
| operation 단계·리스 | 업무 lease 30초, 10초 갱신, 10초 단위 취소·정책 폴링 | 리스 소실 뒤 신규 효과 중단, 상태 관측. |
| River 전달 | `JobTimeout` 22분, `RescueStuckJobsAfter` 23분, 구조 스캔 기본 30초 | JobTimeout은 최대 단계 예산과 종료 정리를 포함한다. 구조 시간은 모든 작업 타임아웃보다 길게 유지하며 강제 종료 뒤 실제 전달 시간을 IR-2 B에서 기록한다. |
| 빌드/전개 | BuildKit 한 단계 20분·기본 빌더 동시 1, rollout은 계획한 전체 10분 | 프로젝트·신뢰 범위·아키텍처별 `--root`로 빌드마다 rootless buildkitd를 띄우고 종료한다. 디렉터리마다 캐시 상한·정리를 적용한다. 취소한 빌드는 정리하고 배포는 이전 정상·후보의 실제 상태를 확인한다. |
| 빌더의 실행·정리 | `RunBuild` 20분, River 작업자 22분 | `RunBuild` 단계 전체(체크아웃·빌드·push·정리)는 공통 30초 Apply 한도 대신 단계 기한을 쓴다. `Completed`·`E-RUN-002` 뒤 재실행은 새 단계로 시작한다(A31). 빌드 실행 중 기한 경과는 `E-BUILD-002`, 그 밖의 구간(체크아웃·내보내기·push·정리)의 기한 경과는 `E-RUN-002`다(D-019 보강). |
| 로그/진행 | 15초 heartbeat, 5분 연결, 사용자 범위 재검증 10초 | 권한 철회 시 더 이상의 레코드가 나오지 않으며 60초 안에 종료. |
| AI 호출 | 토큰당 읽기 120/분, 계획 20/분, 적용 10/10분, 동시 Operation 3 | 분산 DB 계산 및 조직별 총량. 429는 재시도 시각을 포함한다. |

영향이 있는 요청은 ASCII `Idempotency-Key` 16~128자를 받는다.
계획·적용 수락 키는 최소 24시간 보관한다.
키 결속 범위는 주체·자격 목적·설치·조직/프로젝트/환경·작업 ID·정규 DTO와 사유다.
이중 수락의 조회 자체도 현재 권한 확인 뒤에만 한다.
키와 지문이 같으면 기존 계획/작업을 조회해 반환한다. 최초 응답 유실 후에는 승인·확인 재소비 없이 같은 작업을 얻는다.
키가 같고 지문이 다르면 409 `E-PLAN-004`, 다른 키로 소비된 계획을 반복하면 409 `E-PLAN-005`와 허용된 `operationRef`다.
보존이 끝나면 같은 키만으로 과거 접수를 보장하지 않는다. 계획별 단일 적용은 작업 tombstone과 유일성으로 계속 보장한다.
명시적으로 재실행하려면 최신 비교를 거친 새 계획과 새 키가 필요하다.
시크릿 입력의 중복 판정용 지문은 설치 전용 키의 HMAC이며 API 응답·감사·일반 로그에 포함하지 않는다.
발급 비밀의 재시도는 기존 발급 기록의 메타데이터를 반환하거나 `E-AUTH-005`로 사용자 회수·새 키 발급을 안내한다. (D-009·D-011·D-046, DR-05-02)

계획의 digest는 정규 입력·차이·대상 세대·주체·설치·정책과 파괴적 계획의 불변 대상 이름 `status.subjectName`을 결속한다. 승인·표시·커서가 이 값을 바꾸지 않는다.
계획·승인·토큰의 만료는 최초 Operation 수락 때 판정한다.
유효하게 수락한 뒤에는 자연 만료를 이유로 단계를 멈추지 않는다.
worker는 단계 시작에, signer는 서명 직전에 실제 철회·AI 킬 스위치·정책 세대 변경을 확인한다. `policy-changed`는 현재 정책 세대가 수락 당시 결속한 `operations.policy_generation`과 다를 때 기록한다. 예외는 실패 후보 정리와 잔여 회수의 `RetireRevision`이다. 이 둘은 세 확인으로 보류하지 않고, signer는 봉투의 정책 세대를 서명할 때 그 노드 세션 리스의 세대로 정한다. 노드가 세대 불일치로 받지 않으면 미수락 입증 뒤 한 번 더 낸다(D-012 해석 2026-12-08, D-055 보강).
`managed` 작업은 사람 주체와 AI 주체를 같은 근거로 서명한다. AI 주체는 `operation_authorizations.principal_token_id`의 토큰과 `principal_user_id`의 발급 사용자로 확인한다. 토큰의 폐기·자격 세대, 발급 사용자의 멤버십 폐기·비활성, `organizations.ai_write_disabled`를 보고, 토큰의 만료는 수락 때만 판정한다. 수락한 작업의 주체 종류를 서명 조건에서 다시 거르지 않는다. 사람만 할 수 있는 동작은 계획 생성에서 거부한다. (D-010 8항, D-048 해석, D-055 6항)
같은 정책 세대에서 worker가 현재 상태로 다시 매긴 단계 평가를 승인이 덮지 못하면 `Held(risk-escalated)`로 두고 새 효과를 막는다. 위험 등급 상승, 새 공개 노출·비가역·데이터 손실 표식, 단계 또는 효과 digest 불일치가 이에 해당한다. 효과 digest가 다르면 등급 비교 없이 보류한다. signer는 승인 범위에서 계산한 대상·노드 신원·세대를 대조한다.
시작 전 AI 대기 작업은 `Cancelled`와 `ai-disabled`다. 이미 보낸 요청은 결과를 관찰하고 다음 경계에서 멈춘다.
ACK가 60초 없거나 이전 효과가 불명이면 신규 효과를 막고 `Held(result-unknown)`에 둔다. ACK는 그 봉투의 Completed·Rejected·ResultUnknown 영수증이다. Accepted는 실행 중이라는 뜻이라 그 봉투의 정지(만료와 실행 한도, 보정 잔여 5초가 지난 때, 아래 «보류 사유별 해제»와 같은 식)까지만 ACK로 본다. 그래서 Accepted만 온 봉투는 서명 60초와 정지가 모두 지난 뒤 보류한다. (D-055 보강 2026-12-05, Accepted와 앞 attempt의 Rejected)
보류 사유가 겹치면 해제 경로가 가장 좁은 하나를 `OperationStatus.reason`에 기록한다. 우선순위는 `cp-history-regressed` > `result-unknown` > `ai-disabled` > `principal-revoked` > `policy-changed` > `risk-escalated`이다. `risk-escalated`의 웹·CLI·MCP 표시명은 «승인 뒤 위험 상향»이다. 보류 응답의 `problem.detail`에 승인 등급 → 현재 등급과 새 표식 또는 «효과 변경»을 적는다.

권한 있는 사람은 `planResolveHeldOperation`으로 새 계획을 만들고 공통 apply에서 MFA를 증명한다. 재시도 계획의 등급은 `sensitive`와 다시 매긴 단계 등급 중 높은 쪽이다. 건너뛰기·되돌리기는 `sensitive`다. 검토에는 승인 평가와 새 평가를 함께 표시하고 새 비가역·데이터 손실 표식에는 일반 계획과 같은 승인 요건을 적용한다. 재시도 해제를 적용하면 해제 계획에 결속한 단계 평가와 효과 digest를 사용하며 이후 불일치가 생기면 다시 보류한다. `Held(cp-history-regressed)`는 D-057 로컬 잠금 해제에서만 풀 수 있다. 시스템의 안전 정리는 배치별 마지막 정상 상태에 한정하고 원 주체도 감사한다.
킬 스위치 60초 뒤 AI 기원 신규 서명·공급자 쓰기 0건을 시험한다. 같은 설치·같은 조건에서 중지하지 않은 AI 주체 작업이 서명·공급자 쓰기에 이르는 대조군과 함께 판정하고, 사람 주체 대조군으로 대신하지 않는다. (D-048·D-054·D-055)

**보류 사유별 해제.** 보류 단계와 그 뒤 미완료 단계의 서명된 의도마다 증거 등급을 매긴다. 확정은 그 의도(작업·단계·attempt·digest·대상·에이전트)에 결속한 Completed·Rejected 영수증이 있는 경우다. 미수락 입증은 그 봉투의 영수증이 없고, 같은 신원 세대의 저널 일치 시각이 봉투 만료+5초보다 뒤인 경우다. 저널 일치 기록(`agent_progress_checkpoints`의 `journal_proven_counter`·`journal_proven_at`)은 `signer`가 하트비트 임대 거래에서 노드가 서명한 저널 머리와 확인 카운터가 같음을 검증하고 남긴 카운터와 쓰기 문장의 시각이다. 그 시각까지 그 세대에서 수락한 봉투의 영수증이 버림 없이 모두 기록됐다는 뜻이다. 만료 뒤 hello의 첫 검증 하트비트에서 성립하고, 연결이 유지되면 하트비트마다 새로 성립한다. 같은 세대는 같은 저널 인스턴스다. 세대나 저널 인스턴스를 바꾸는 쓰기(일반 확정, `SaveCheckpoint`, 만료 복귀)는 두 열을 비운다. api는 두 열과 등급 계산에 쓰는 의도·영수증 열을 열 권한으로 읽는다. 쓰기 주체 차단은 의도의 에이전트 신원이 폐기·격리·교체되고 정지가 지난 경우다. 나머지는 노드 결과 불명이다. 정지는 보류 단계의 봉투가 모두 만료되고 실행 한도(공통 Apply 30초, `RunBuild`는 단계 기한)와 보정 잔여 5초가 지난 때다.
`Held(result-unknown)` 작업 단계의 영수증은 `E-AGENT-003`으로 버리지 않고 제때 온 것과 같이 검증·기록·정산한다. 보류 단계의 의도가 모두 확정되면 작업은 보류를 벗어나 다음 단계 시작 검사를 받고, 감사 `operation.result-confirmed`를 남긴다. 보류 해제가 적용됐거나 채택이 커밋된 작업과 `cp-history-regressed` 잠금 중인 작업은 영수증을 기록만 한다. 검증한 영수증은 단계가 완료됐거나 작업이 끝났어도 버리지 않고 기록하며, `E-AGENT-003`은 서명·결속이 틀린 증거에만 쓴다. 같은 단계 키의 Completed는 attempt와 관계없이 그 단계의 완료이고 단계마다 하나다(`work_receipts_one_completion`). 재시도로 attempt가 오른 뒤 앞 attempt의 Completed가 오면, 임대가 끝났어도 현재 attempt·lease_fence로 단계를 확인 전용으로 정산하고 감사 `operation.result-confirmed`에 두 attempt를 적는다. 같은 단계 키 재시도의 해제 주장은 기록만 하는 조건에서 뺀다. 다른 순번의 두 번째 Completed는 `E-AGENT-003`(감사 `agent.receipt` 거부)이다.
`planResolveHeldOperation`은 앱 작업의 모든 사유를 받는다. 부모가 `Held`가 아니거나 `cp-history-regressed`면 `409 E-PLAN-003`, 채택이 커밋된 사건이면 `409 E-RES-002`다. 건너뛰기·되돌리기는 정지 뒤 미결 의도가 모두 확정·미수락 입증·쓰기 주체 차단일 때만 받고, 되돌리기는 릴리스가 있는 부모만 받는다. 재시도는 원인이 풀렸을 때만 받는다. `result-unknown`은 정지 뒤 Rejected로 확정된 것을 뺀 미결 의도가 미수락 입증이거나 유효한 신원의 노드 결과 불명이고, 그 단계 키에 Completed가 없으며, 대상 에이전트가 동작별 최소 제품 마이너 이상일 때, `ai-disabled`는 킬 스위치가 꺼지고 원 주체가 유효할 때, `principal-revoked`는 원 주체가 다시 유효할 때다. `policy-changed`의 재시도는 받지 않는다. 전제가 안 되면 `422 E-REQ-006`, 에이전트 버전이 모자라면 `422 E-AGENT-002`이고, `detail`에 막는 의도와 다음 동작을 적는다. 계획은 부모의 세대·사유·보류 단계·의도별 등급을 결속하고, 적용 때 다르면 `409 E-PLAN-003`이다.
효과 digest가 같은 재시도는 부모가 같은 단계 키의 새 attempt로 다시 실행한다. 해제는 그 단계의 최신 attempt에 결속하고 그 attempt의 신원이 유효해야 한다. 앞 attempt의 Rejected는 효과가 없으므로 재시도를 막지 않는다(D-055 보강 2026-12-05, Accepted와 앞 attempt의 Rejected). worker는 적용된 재시도 해제가 있을 때만 서명된 의도가 있는 단계를 다시 임대한다. 그 단계 키에 Completed가 있으면 다시 임대하지 않고, signer도 attempt+1에 서명하지 않는다. signer는 직전 attempt의 Rejected 증명이나 그 해제의 증명(부모·단계·digest·직전 attempt에 결속, 한 번)을 worker와 독립적으로 확인한다. 노드 저널은 같은 digest의 새 attempt를 직전 결과가 ResultUnknown이거나 실행 중이 아닌 Accepted일 때, 그리고 처음 보는 단계 키일 때도 받는다. 효과 digest가 바뀐 `risk-escalated`의 재시도는 해제 작업의 단계로 실행한다. 릴리스 명령 단계의 재시도는 D-055 5항의 명시적 재실행이다.
건너뛰기는 보류 단계와 남은 단계를 실행하지 않고 종결한다. 되돌리기는 종결하고 롤백 릴리스를 만든다. 종결 단계는 완료된 효과 단계가 있으면 `PartiallyApplied`, 없으면 `Cancelled`다. `reason`을 비우고 `finished_at`을 채우며, 롤아웃 실행도 같은 거래에서 멈춘다. 취소 정산도 같은 규칙이다. 시작한 단계가 모두 확정·미수락 입증이면 종결하고, 정지 뒤에도 확정할 수 없는 단계가 남을 때만 `Held(result-unknown)`이다. `Held` 작업의 취소 요청은 받지 않고 `detail`로 보류 해제를 안내한다. (D-055 보강 2026-12-05)

| 효과 | 재시도 분류와 완료 근거 |
|---|---|
| 입출력 없는 충돌/DB 직렬화 실패 | 3회까지 full jitter, 250ms~4초, 남은 요청 예산 내 같은 거래를 다시 시도한다. |
| 일시 외부 장애·과부하 | 최초 포함 최대 5회, full jitter 1~30초와 공급자 하한, 총 작업 deadline 속에서 한 큐 경로로 지연한다. |
| 런타임 외부 효과 직후 응답 유실 | 소유 ID·리비전 digest·자원 세대·렌더를 관측하여 성공, 안전 재시도 또는 결과 불명으로 분류한다. |
| 빌드/OCI 푸시 응답 유실 | 고정 작업 키와 아티팩트 출처·digest를 조회한다. |
| Cloudflare/Tailscale 쓰기 유실 | 공급자 조회로 본인 객체와 값·소유권을 검증한다. 신규 가입 키 응답을 잃으면 동일 키를 다시 발급하거나 추정해 출력하지 않는다. |
| 정책·권한·만료·소유 충돌 | 자동 재시도하지 않는다. 새 검토·세대·허용 자격이 필요하다. |
| 효과의 동일성을 확인할 수 없음 | `E-WORK-002`, 영향과 현재 관측 기록. 원래 값으로 되돌리는 별개 승인·수렴 조건을 만족할 때만 보상한다. |

상위 Operation 하나가 배치를 차례로 전환한다. 배치별 `activeRevision`과 `lastHealthyRevision`은 서명된 관측으로 갱신한다.
readiness를 통과하지 못한 새 복제본에는 트래픽을 보내지 않고 기존 복제본을 유지한다.
후속 배치 실패 시 진행을 멈추고 기존 전환을 보존한다. 상위 `PartiallyApplied`, 서로 다른 활성 리비전은 `Mixed`다.
운영자는 재시도나 롤백할 배치를 고른다. 기본 롤백은 그 배치의 마지막 정상 리비전이며, 사람은 GC가 보호하는 다른 리비전을 선택할 수 있다.
AI의 다른 리비전 롤백은 minimum change, 릴리스 명령을 건너는 롤백은 destructive다. 폐기 비밀을 참조하면 적용을 차단한다.

**앱 작업 직렬화.** 앱 하나에는 진행 중인 앱 작업이 한 번에 하나다. 앱 작업은 `operations`에서 대상이 그 앱인 작업과, 대상이 그 앱의 작업인 보류 해제 작업이다. 취소 작업(`planOperationCancel`)은 세지 않는다. 진행 중은 `finished_at IS NULL`이며 `Held`·`Cancelling`·`RetryWait`와 릴리스 전 소스 배포를 포함한다.
배포(이미지·리비전·소스)·롤백·스케일·재시작·앱 삭제·시크릿 결속·선언 적용·보류 해제 되돌리기의 접수는 같은 앱의 접수 잠금 아래에서 이 검사를 한다. 걸리면 `409 E-RES-002`다. 문제 본문의 `operationRef`가 막은 작업을, `remedies`가 `getOperation`을 가리킨다. 접수가 이미 넣은 자기 작업과 보류 해제의 부모는 뺀다.
릴리스를 만드는 공통 경로(공급 접수 포함)는 같은 검사를 다시 한다. 공급 접수에서 걸리면 그 소스 작업을 `E-RES-002`로 끝내고 앞 작업을 막지 않는다.
같은 리비전의 여러 배치는 한 계획에 넣는다. 진행 중 작업이 있으면 롤백도 거부한다. 운영자는 기다리거나, `planOperationCancel` 정산 뒤 롤백하거나, `Held`면 `planResolveHeldOperation`의 되돌리기를 고른다. 취소 계획은 이 검사를 받지 않는다. 트리거는 거부하지 않고 미룬다(§12.3). (D-054 정정, D-056 해석)

**채택된 보류의 예외.** 운영자 채택(§6.3)으로 보류 단계의 전환이 모두 닫힌 `Held(result-unknown)` 작업은 배포 계열 접수의 검사에서 세지 않는다. 배포 계열은 배포(이미지·리비전·소스), 공급 접수, 트리거와 미룬 트리거의 재접수, 롤백, 릴리스를 만드는 스케일, 재시작이다.
조건은 넷이다. 같은 조직이고 대상(`subject_kind='Application'`)이 그 앱이다. 대상이 그 앱의 작업인 보류 해제 작업은 해당하지 않는다. 사유가 `result-unknown`이다. 미완료 단계(`operation_steps.completed_at IS NULL`)에 서명된 의도가 있고 모두 `edge`의 `ApplyRoute`나 `cluster-connector`의 `EnsureRevision`이며(K `ApplyRoute`는 라우트 작업에만 있어 해당하지 않는다), 그 (대상, 자원)마다 이 작업을 `previous_operation_id`로 하는 `transition_adoptions` 행이 있다. 그 채택 작업은 대상이 이 작업인 `planAdoptOperationTransition`이고 `Succeeded`이며, 프로젝트·환경과 증거의 앱이 이 작업과 같다.
앱 삭제, 릴리스 없이 스펙만 바꾸는 스케일, 시크릿 결속, 선언 적용, 보류 해제 되돌리기는 예외를 쓰지 않는다. 채택이 커밋된 사건 작업의 `planResolveHeldOperation`은 `E-RES-002`다.
첫 후속 롤아웃이 그 실행을 인수하는 `StartAdoptableRollout` 거래에서 사건 작업을 종결한다. 완료된 앞 단계가 있으면 `PartiallyApplied`, 없으면 `Cancelled`이고 `reason`을 비운다. 같은 거래에 감사 `operation.adoption-takeover`를 남긴다. 인수 검사가 실패하면 종결도 하지 않는다. (D-056 보강)

`RestartPlan.service`·`placementRef`가 없으면 복제본이 있는 모든 서비스와 배치의 활성 리비전을 사용한다. `Mixed`의 배치도 각자 활성 리비전을 교체한다. 계획 검토에는 대상별 무중단 또는 정지 후 시작 방식·중단 이유·여분 자원·순번 변화를 담는다. 무상태이고 고정 포트가 없으며 동시 실행 자원이 있는 Docker는 이전 인스턴스를 드레인할 때까지 응답을 유지한다. 기존 장기 연결은 드레인 기한 뒤 다시 연결한다. singleton·stateful·고정 포트·단일 쓰기 볼륨의 Docker는 기존 인스턴스를 멈춘 뒤 교체한다. 무중단은 `safe`, 중단이 있는 재시작은 `change`다. 적용 뒤 다시 매긴 등급이 승인 범위를 넘으면 §7의 `Held(risk-escalated)`를 적용한다. (D-048·D-054)

재시작 접수는 배포와 같은 앱 단위로 직렬화한다(위 «앱 작업 직렬화»). API가 §4.4에서 발급한 순번은 실패해도 다시 사용하지 않는다. worker는 검증한 마지막 성공 `EnsureRevision`에서 대상·리비전·순번을 얻어 `release_target_states.applied_restart_ordinal`로 기록한다. 실패한 대상은 직전 적용 값을 보존하며 남은 대상의 교체를 멈춘다. 이미 성공한 대상은 적용한 값을 유지한다. 일반 수렴과 같은 리비전의 새 Release는 각 대상의 적용 순번을 이어받고, 새 리비전의 대상은 0에서 시작한다. signer는 발급 순번을 승인 계획에, 적용 순번을 서명한 노드 증거에 대조한다. (D-054·D-055·D-056)

재시작은 작업 이력과 감사에 남기는 `Operation`이다. 동일한 리비전과 릴리스를 사용하고 빌드·릴리스 명령 실행은 0건이다. 재시작 검토의 릴리스 명령 항목은 «실행 안 함»으로 표시한다.
v0.3 릴리스 명령의 기본 실행 원장은 앱·리비전과 실행 순번으로 찾는다. 첫 배치에 실행 ID·대상·명령 digest를 고정한다. 같은 리비전의 재배포·롤백에서 이미 성공했으면 새 실행은 0회이며, 계획에 «실행 안 함(이전 실행 ID)»을 표시한다.
`Application.spec.release.idempotent` 기본은 false다. 확인된 실패의 자동 재시도는 idempotent true이며 재개 전제가 맞을 때만 같은 `CODENAME_RELEASE_RUN_ID`로 한다. 결과 불명은 route 전환 없이 Held다. 명시적 새 실행은 `sensitive` 계획에서 대상 배치·명령 digest를 표시하고 별도 실행 ID를 사용한다. (D-048·D-055·D-056)

## 8. 보안 코딩 규칙과 비밀·복구

보안 요구는 [03 §14](03-security.md#14-구현-청사진-체크리스트)에 따라 검사한다.
테스트 소유 단위는 §13이다.
06의 SEC-REQ 단계·시험 ID를 그대로 쓴다. (D-031·D-045)

| 기준 | 코드 규칙과 합격 관측점 |
|---|---|
| SEC-REQ-001·006·007 | CP 비root·소켓/호스트 SSH 키 없음. 관리 코드에서 임의 명령·스펙·렌더링 허용 금지. 타입 SDK, 네임스페이스쪽 정책 집행, 적용된 런타임 자원을 관측한다. |
| SEC-REQ-002·003 | 기본 거부와 scope를 API·계획·작업·스풀까지 전파한다. 개발 RLS의 합성 2조직·3역할에서 교차 범위와 장기 스트림 회수를 검사한다. |
| SEC-REQ-004·005 | 등록과 운영 채널 분리, 범위 있는 CSR·MFA·CA 고정, 승인된 기록만 서명. 되감기·롤아웃 세대·영수증 변조 벡터를 §6에서 확인한다. |
| SEC-REQ-008·020·021 | 볼륨/백업·복구 입력의 경로와 소유·서명 검증, 전송 전 암호화, 과거 CP와 자격을 복구 세대로 펜싱한다. |
| SEC-REQ-009·029 | 비밀 저장·전송·운영 메트릭·로그·inspect·지원 아카이브에 값 유출 0. 공급자/가입/커넥터 키는 목적·역할이 다르다. |
| SEC-REQ-010·011 | pre-DNS 입력 검증과 주소 고정 dial, 신뢰 가능한 CA/TLS와 redirect 정책. 승인 URL의 범위·포트, DNS 재해석·보조 요청과 사설망 프로브 승인 대상을 분리한다. |
| SEC-REQ-012·013·014·028 | 고정 관리 Origin, 신뢰 프록시 allowlist·비신뢰 전달 헤더 제거. 설치·MFA·부트스트랩·접속 프로필과 수신 포트의 실제 외부 관측. |
| SEC-REQ-015·016·017·018 | 웹훅 원문 HMAC, 대상 저장소/브랜치·전달 유일성, 검증 SHA. 빌드 신뢰 경계·외부 OCI 출처, 중복 호스트 소유 또는 오적용 방지. |
| SEC-REQ-022·027 | 설치·업그레이드 아티팩트의 서명·digest·TUF 검증. 취약성·구조·성능·실제 VM 회귀의 동결 증거. |
| SEC-REQ-024·030 | MCP toolset·정책·승인·step-up·킬 스위치와 비신뢰 출력. 직접 REST의 같은 기능도 동일 정책. |

### 8.1 경계에서 입력을 정규화

JSON은 알려진 필드만 허용하고 동일 객체의 중복 키·후행 토큰·잘못된 유니코드·누락된 대상 또는 타입을 거부한다.
YAML은 한 개 이상 제한된 문서만 받고 중복 키·별칭 확장·임의 태그를 거부한다.
호스트 이름은 ASCII LDH를 검사하고 소문자·끝 점이 없는 정규형으로 만든다. 라벨 세 번째·네 번째의 `--`는 `xn--` A-label에만 허용한다. 유니코드 입력은 `E-REQ-006`으로 거부한다.
경로는 고정 기준에서의 상대 경로 또는 승인한 관리 마운트 경로만 사용하며 파일을 열기 전에 해석·소유·심볼릭 링크 경계를 검증한다. 파일 범주에서 열기 전 `Lstat`으로 일반 파일인지 확인한다. 연 뒤 `fstat`의 (장치, inode)를 `os.SameFile`로 `Lstat` 결과와 비교하고 다르면 거부한다. 소유·모드·크기·링크 수는 연 파일의 `fstat`으로 확인한다. `os.Root`는 루트 안의 상대 링크를 따라갈 수 있다. `O_NONBLOCK`으로 검사와 열기 사이에 경로가 FIFO로 바뀌어도 멈추지 않게 한다. 마운트는 관리 named volume과 정규 절대 경로만 허용한다. `/`, `/proc`·`/sys`·`/dev`·`/run/secrets`와 그 하위, 진입 래퍼 경로, 같은 서비스 내 겹치는 경로는 거부한다. OpenAPI `mountPath`의 어휘 패턴은 `^/`이고 계획 검증은 `E-REQ-006`, 노드 재검증은 `E-RUN-002`로 거부한다.
열거된 스펙·정규 URI·상한을 확인한 뒤 SDK 타입으로 변환한다.
외부 프로그램은 고정 파일과 argv에 옵션을 분리하고 신뢰한 실행 디렉터리·정적 환경·stdin을 사용한다.
경로·텍스트·시크릿을 명령 문자열이나 옵션 문법으로 이어 붙이지 않는다.
빌드·공급자·웹훅·외부 폴링은 `Egress`에서 승인된 목적지의 IP·포트·DNS·리다이렉트·시간·크기를 확인한다.
HTTPS URL의 권한 부분, HTTP `Host` 또는 `:authority`와 서명 입력의 `host`는 같은 정규값을 쓴다. 소문자 A-label 또는 IP 리터럴을 쓰고 IPv6는 대괄호로 감싼다. 443은 URL 권한에서 생략하고 다른 포트는 `:<포트>`를 유지한다. 목적지 승인과 다이얼은 포트를 포함한 (호스트, 포트)를 비교하며 IP 고정은 다이얼 주소에만 적용한다. S3 SigV4 어댑터는 공통 정규화로 구성한 URL에 서명한다. egress는 그 URL·호스트를 그대로 사용하고 호출자가 지정한 `Host`는 거부한다. (D-022)
공급자용 주소와 승인 사설 데이터 프로브를 별도 등록한다. depguard는 허용된 전송·공급자·관리 REST 경계 밖의 네트워크 클라이언트(`net/http`·`net/smtp`·`net/rpc`·`golang.org/x/net/proxy`)와 미등록 시스템 패키지 import를 막는다. forbidigo는 원시 net/tls 연결, `net.ListenPacket`·`ListenConfig.ListenPacket`과 UDP/IP 패킷 리스너, syscall/unix 원시 소켓 및 직접 프로세스 시작을 통제한다. 통합 Unix 소켓 시험의 예외는 파일과 한 줄 원문을 지정한다.

| 시스템 호출 범주 | 허용 경로와 사용 범위 |
|---|---|
| 상수 | 진입점(`cmd/*`의 `SIGTERM`)과 경계의 신호·errno 상수. 관리 REST `internal/client/rest/request.go`의 `ECONNRESET`이 해당한다. |
| 파일 | 백업의 `internal/adapters/backup/{postgres,watermark}_linux.go`, Docker 상태 잠금의 `internal/adapters/docker/state.go`, 소유자·모드 확인의 `internal/client/bootstrap/ownership_unix.go`·`internal/cp/bootstrap/signer.go`·`internal/cp/local/recovery/checkpoint_credential.go`. 노드 시크릿 볼륨의 tmpfs·소유 확인과 `Lstat`·`fstat` (장치, inode) 대조(`internal/agent/secretfiles/volume.go`), 스풀 잠금(`internal/agent/spool/snapshot.go`), 설정 파일의 `Lstat`·`fstat` (장치, inode) 대조와 FIFO 열기 멈춤 방지(`O_NONBLOCK`, `internal/platform/config/flags_unix.go`), 소유 검사(`internal/platform/validate/owner_unix.go`)도 등록한다. 소유자·그룹·기타 모드의 명명 상수(`S_IRUSR` 등)와 등록된 로컬 소켓 경계의 경로 잠금·소유 확인도 파일 범주다. |
| 소켓 | `internal/transport/{egress,agentwire,cpipc}/`와 로컬 관리 Unix 소켓의 `internal/cp/local/bootstrap/socket_linux.go`·`internal/client/rest/client.go`. 원시 소켓 생성·연결·패킷 송수신은 이 경계에 한정한다. |

`syscall`·`golang.org/x/sys/unix`의 import 허용 경로는 depguard가, 호출 종류와 예외는 forbidigo가 검사한다. 프로세스 시작은 `platform/execargv`의 승인된 호출만 쓴다.
G107·G204·G304·G402를 보던 gosec 게이트는 2026-12-13 CI 개편에서 제거했다. `exec.CommandContext`는 forbidigo가 막는다. 예외는 `internal/platform/execargv/run.go`에서 고정 파일과 검증된 argv를 넘기는 한 줄(`#nosec G204 -- <사유>` 주석 포함)뿐이며 `.golangci.yml`의 경로·원문 규칙으로 고정한다. 청사진의 [예외 검사](blueprint/verification/check-suppressions.py)는 부록 C의 재검증 명령으로만 실행한다.
K가 namespace 범위·PSA·NetworkPolicy 집행·secret encryption·정상 TLS·RBAC·§3.1 VAP의 검증을 마치지 못하면 조회만 허용한다. (D-029·D-030)

### 8.2 쓰기 전용 값과 동작별 MFA

값 작성은 유효한 목적·범위로 서버 `StageInTx`에서 age recipient에 즉시 암호화한다.
API는 공개 수신 키로만 봉인하고 worker가 저장 암호문을 연다. 설치 마스터 키와 용도별 키 쌍은 age 하이브리드(ML-KEM-768 + X25519) 형식이다. 공개 키는 `age1pq1…`, 개인키는 `AGE-SECRET-KEY-PQ-1…` 형식을 쓴다. 용도별 개인키는 마스터 키로 감싼다. 암호문의 `key_id`는 용도별 수신 키의 ID다. public webhook 검증용 비밀도 worker만 연다.

| CP 호스트 파일 | 소유·모드와 내용 |
|---|---|
| `/etc/codename/secret-master.age` | worker UID·0400. `CODENAME_SECRET_MASTER_KEY_FILE`이 가리키는 설치 마스터 개인키. |
| `/etc/codename/secret-keys.json` | worker UID·0400. `CODENAME_SECRET_KEYS_FILE`이 가리키는 용도 → [키 ID, 감싼 값, 상태] JSON. 상태는 `active`·`retired`·`compromised`다. |
| `/etc/codename/secret-recipients.json` | api UID·0400. `CODENAME_SECRET_RECIPIENTS_FILE`이 가리키는 용도 → 현재 공개 수신 키 JSON. |

설치 단계의 systemd 단위가 표의 파일 환경 변수에 기본 경로를 넣는다. `ProviderMaterialIntake`는 일반 수신 키 파일의 `connector`·`tailnet-join`만 쓴다. 세 파일은 DB·지원 번들·체크포인트 내보내기에서 제외한다.

`codename-server init`의 로컬 root 단계가 첫 관리자 생성과 역할 시작 전에 파일을 멱등하게 만든다. 기존 키는 보존하고 업그레이드는 새 용도의 키만 추가한다. 설치 때와 역할 시작·재적재 때 환경 변수가 가리키는 파일의 소유 UID·0400·형식을 점검한다. 소유·모드가 어긋나거나 일반 파일이 아니면 해당 역할의 기동을 거부한다. 파일 없음·형식 오류, 키 ID 불일치, 용도별 활성 키 수 오류이면 역할은 기동하고 해당 용도의 시크릿 쓰기(api의 `E-PLATFORM-002`)와 시크릿 단계(worker의 개봉·전달)만 거부한다. 파일 전체를 읽을 수 없으면 모든 용도에 적용한다. 로그인·조회·시크릿 없는 배포·체크포인트 복제는 계속한다. 상태 명령에 문제를 표시하고 상태가 바뀔 때 설치 감사 한 행을 기록한다.
키 ID는 정규 수신 키 문자열 SHA-256의 소문자 16진수다. worker는 감싼 키에서 공개 키와 ID를 다시 계산해 목록과 대조하고 활성 키가 용도별로 하나인지 확인한다. api와 worker는 역할별 소켓 디렉터리 권한 및 `SO_PEERCRED`의 상대 UID로 인증한 IPC에서 시작·재적재 때와 60초마다 키 ID·상태를 대조한다. 활성 키 일치는 봉인, 정상 은퇴 키 일치는 봉인과 설치 감사 경고다. 두 키에 불일치하거나 IPC 미도달 또는 `compromised` 키 일치이면 해당 용도의 시크릿 쓰기를 `E-PLATFORM-002`로 거부한다.
로컬 root 회전 명령은 초기화·백업과 같은 로컬 잠금 아래 감싼 목록을 원자 교체하고 worker 재적재를 IPC로 확인한 뒤 api의 수신 키 파일을 원자 교체한다. 평시 회전은 이전 키를 `retired`, 침해 모드(`--compromised`)는 `compromised`로 남긴다. worker는 두 상태의 키로 기존 값을 열 수 있다. 새 버전으로 시크릿 값을 회전하는 일은 api가 새 공개 수신 키로 전환했음을 IPC로 확인한 뒤 시작한다. 알파에서는 은퇴 키를 보존한다(D-021).
계획에는 stage ID·대상·버전/목적과 정제된 변경 사실만 남는다.
평문이나 추측 가능한 평문 digest를 계획·승인·감사·버전 메타데이터에 남기지 않는다.
같은 키로 값이 바뀌는지 확인하는 HMAC은 별도 키를 써서 안전 저장하고 짧은 키 보존 뒤 정리한다.
계획을 적용할 때 API가 계획·소유·목적·만료를 확인하고 §4.4의 단일 거래로 소비한다. 유효하게 apply한 뒤에는 실행이 늦어져도 영속 버전을 사용한다. 커밋 전 중단은 전부 롤백되고, 커밋 뒤 재요청은 같은 Operation을 돌려준다. worker는 임시 행의 정리 메타데이터를 읽고 만료된 미소비 행만 지운다.
워커가 승인한 version으로 봉투를 재결속하고 대상 Ed25519 신원과 묶인 X25519 전달키로 해당 노드만 열 수 있게 한다.
폐기·재신뢰·대상 변동 뒤 예전 참조의 재활성화는 거부한다.
v0.2·v0.4부터 제공하는 플랫폼 생성도 `sensitive` 하한이다. 플랫폼 앱 시크릿 회전은 Next이며, 커넥터 토큰 교체와 DR 재발급은 각 알파 계약을 따른다. (D-027·D-046, DR-03-08·05-04)

기본 사용자 시크릿은 `compat`이며 Docker는 파일과 정적 런타임 래퍼, K는 파일 및 `secretKeyRef`를 사용한다.
플랫폼 시크릿, `_FILE` 템플릿 및 커넥터 자격은 `file`만 사용한다.
같은 키를 `_FILE`과 평문 env로 겹쳐 주입하지 않는다.
멀티호스트나 Kubernetes에서 기존 프로세스와 자격을 공유하지 않는다.
파일은 개별 목적/권한·읽기 가능 범위와 수명을 점검한다.
빌더에 별도 시크릿을 풀어 주는 작업은 도메인·빌더·승인 대상에 결속한다. (사용자 확인 필요: D-027)

동작별 step-up은 세션 로그인 때 검증한 MFA 이력과 별개다.
`auth/step-up/challenge`는 `operationId`·주체·설치/범위에 결속한다. 일반 동작은 `requestDigest`와 해당하는 `targetRef`를 쓰며, 계획 적용은 필수 `If-Match`를 포함한 입력에 결속한다. `approveApprovalBatch` 분기는 `orgRef`와 `approvalBatch`(승인 ID·계획 digest 목록, 1~10건)를 받고 `targetRef`·`requestDigest`가 함께 오면 거부한다. 서버는 저장된 승인·계획을 대조하고 승인 ID 순으로 정렬한 목록 전체의 digest에 증거를 결속한다. (D-049 3·5항, D-061 해석)
verify에서 TOTP를 한 번 검증한 뒤 90초짜리 난수 증거의 MAC을 저장한다.
같은 TOTP 시간 단계는 경쟁하는 요청에서 한 번만 승인한다.
적용 핸들러는 실제 요청으로 digest를 재계산하고 승인 전이와 증거 소비를 같은 DB 트랜잭션에 넣는다.
승인·거부, 확인/AI 토큰 신규 발급과 범위 확대, 가입 자격 수령, `ai enable`·보호 정책의 실제 변경, 비가역 apply, 서버 정책이 승인을 요구하는 사람 계획(시크릿 값·백업 계획 포함)의 apply에 신선한 증거가 필요하다.
사람이 만든 계획은 `Approval`을 만들지 않고 계획 digest에 결속한 동작별 MFA를 적용 근거로 쓴다. `Approval`은 AI·자동화 토큰 계획에 쓰며, 승인 주체가 계획의 요청 주체와 같으면 단건·일괄 모두 거부한다. AI 토큰을 만든 사람은 그 토큰의 계획을 승인할 수 있다(D-046·D-049).
`api`는 사람 세션과 증거를 둘 다 검증한다. 같은 OS 사용자·TTY 유무는 권한 근거가 아니다.
CLI는 비대화식 자격이나 저장된 로그인으로 step-up 코드를 전달하지 않으며, 별도의 사람 승인 채널에서 입력받는다.
JSON·argv·stderr·감사에는 증거 값을 표시하지 않는다. (SEC-REQ-014·030, RT-002, §14)

확인 토큰의 기본 만료는 15분이다.
`sensitive`는 설치·조직·환경·정책 세대·위험도와 허용 최대 변경 건수, `destructive`는 가역인 계획 digest 하나에 묶는다.
건수는 정규 diff에서 부작용 단위를 고유 리소스/전이별로 중복 제거한 합계다.
예를 들어 두 라우트를 바꾸는 계획에 maxChanges=1이면 실패한다.
maxChanges=2일 때도 토큰은 한 apply에만 소비되며 그 뒤 한 변경에 재사용할 수 없다.
같은 입력·멱등 키의 재전송은 기존 작업을 반환한다.
두 적용 경쟁, 다른 환경, 정책 세대 교체, irreversible 승격, 부분 성공 재시도의 각각을 테스트한다. (D-046, DR-05-07)

환경 생성에서 `protected`를 생략하면 서버와 DB 모두 true를 적용한다(사용자 확인 필요: D-048). 생성에서 `protected: false`는 사람만 요청하고 apply에서 동작별 새 MFA를 요구한다.
`mutableKeys` 기본은 빈 목록이며, 기존 허용 키의 값 변경만 change 후보다.
새 키/삭제/목록 밖 또는 `*_HOST`, `*_URL`, `*_URI`, `*_ENDPOINT`, `*_DSN`, `*PROXY*`, `*TLS*`, `*SSL*`, `*_CA_*`, `*ISSUER*`, `*WEBHOOK*`, `NODE_OPTIONS`, `JAVA_TOOL_OPTIONS`, `LD_*`는 항상 sensitive다.
패턴은 02의 버전 목록에서 관리하고, 시작/빌드/릴리스 명령 및 인수 변경도 민감 등급이다.
scale-to-zero는 destructive이며, 데이터/릴리스 명령 진행 중 취소와 DataService 재시작은 최소 change다.
입력의 길이·접두사·엔트로피·일반 해시는 계획·감사·메타데이터에서 제외한다.
정해진 경고 문구를 발급과 보호 해제에 표시한다. “이 환경에서 `change`를 자동 허용하면 AI 에이전트는 이 환경의 시크릿과 데이터를 외부로 보낼 수 있는 권한을 갖는다.”

D-049 대기 승인 슬롯은 AI 토큰당 3개다. 요청 주체·작업 종류·대상 범위가 모두 같은 새 계획에 한해 이전 계획을 `Superseded`로 전이시키고 슬롯을 같은 거래에서 잇는다. 다른 주체의 계획은 apply 전제 불일치로 `Stale`이 되거나 사람이 `Denied`로 닫는다.
change만 최대 10개 일괄 승인하고 정렬한 승인 ID–digest 목록 전체와 동작 ID에 MFA를 결속한다.
권한·상태를 전부 재검증하고 하나라도 다르면 거래 전체를 취소한다. sensitive 이상은 개별 승인이다.
알림 링크는 승인 화면 이동만 제공한다. 사람 CLI 로그인과 AI 실행을 같은 OS 사용자로 두지 않는다.
알파의 새 MFA 증거는 TOTP이며 같은 타임스텝은 재소비하지 않는다. 로컬 비밀번호의 Argon2id 작업 영역은 해시마다 64 MiB다. 모든 해시가 끝난 뒤 새 해시 없이 1초가 지나면 `debug.FreeOSMemory`로 GC와 OS 반환을 한 번 실행한다. 반환은 해시 작업과 겹치지 않으며 한 번에 하나씩 실행한다. 해시 매개변수를 유지하고 D-047의 동시 해시 슬롯 수 × 64 MiB로 작업 영역의 일시 최고를 제한한다. v0.3 패스키는 사용자 확인 UP을 검사한다.

새 공급자 발급 결과의 `connector`·`tailnet-join` 평문은 worker가 받아 §4.4의 승인 단계에 결속된 저장 문맥으로 즉시 봉인하고 지운다. worker는 승인 입력에서 버전을 읽는다.
`ProviderMaterialIntake.AcceptIssued`는 승인 단계 참조와 봉인물만 받는다. API 내부 IPC가 역할·단계 키·시크릿 ID·버전 ID·용도·대상·만료를 대조한다. 같은 버전과 암호문 digest는 최초 결과를 돌려준다. 같은 버전의 다른 암호문은 기록하지 않고 `Held(result-unknown)`로 두어 운영자가 공급자에서 확인하게 한다.
API는 `secret_versions.provider_ciphertext_digest`(접수한 암호문의 SHA-256), 시크릿 버전·암호문, 터널의 커넥터 버전 참조 또는 tailnet 가입 기록을 한 거래에 쓴다. 복구 계정의 `active`는 그 복구 세대의 필수 발급 접수가 모두 커밋되는 거래에서만 켠다. DNS 전용처럼 필수 발급이 없는 계정은 재검증 거래에서 켠다. 접수·재접수에는 기존 API INSERT·SELECT 권한을 쓴다. 응답을 잃으면 같은 버전·봉인물로 재시도한다. 작업을 인수한 worker는 같은 승인 단계·버전의 접수 여부를 확인하고 커밋된 발급은 다시 호출하지 않는다.
§4.4의 승인 거래는 DB 시각을 `operation_steps.provider_attempt_started_at`에 해당 시도 번호와 함께 커밋한다. worker는 승인 거래의 COMMIT을 보내기 전에 단조 시계를 시작한다. 커밋 성공을 확인한 뒤 그 시계에서 10초가 지나기 전에 송신을 시작한다. COMMIT 응답이 늦어 기한을 넘기면 미송신으로 닫는다. DB 연결 단절을 알게 되면 송신을 시작하지 않고, 재연결 뒤 이미 나간 요청인지에 따라 미송신 또는 결과 불명으로 기록한다. 발급 값이나 송신 결과를 모르면 어댑터가 선언한 대조 규칙을 적용한다.

| 어댑터 | 결과 불명 처리 |
|---|---|
| Cloudflare 커넥터 토큰 | 같은 버전 ID의 회전을 다시 수행한다. 새 터널 비밀로 덮어쓰면 접수되지 않은 이전 토큰이 무효가 된다. |
| Tailscale 가입 키 | `Held(result-unknown)`에서 시도 시작 + 10분 + 시계 오차 60초까지 기다린다. 키가 만료된 뒤 같은 버전 ID로 재발급한다. |
| 그 밖의 공급자 | `Held(result-unknown)`에서 운영자가 공급자 콘솔로 확인·폐기한 뒤 재시도한다. |

재시도 허용 여부는 직전 시도 시각으로 판정한다. 새 호출이 허용될 때만 새 시도 시각을 커밋하고, 접수가 끝날 때까지 교체를 보류한다.
복구 중 공급자 재발급·접수는 `recovery-provider-reissue`로만 진행한다. worker는 대상 키를 잡은 뒤 호출을 승인한다. 호출 승인과 API 접수 직전에 §4.4의 단계·신뢰 세대·대상 제외를 다시 확인한다. worker는 승인 단계 조회·시도 시각 기록, 작업에 필요한 암호문 조회와 가입 키의 일회 사용을 표시한다. signer의 서명 권위는 API·signer·복구 도구의 행 또는 독립 검증한 노드 서명이다(D-010·D-059, 부록 A).

### 8.3 백업·복원·로컬 업그레이드

CP 호스트 root의 `codename-server backup run`이 일일 systemd 타이머와 업그레이드의 백업 단계에서 실행된다. 역할별 DB 자격 파일(§1)의 전용 NOINHERIT 덤프 로그인으로 `pg_dump --role=codename_backup`을 실행해 세 스키마를 덤프한다. 번들 DB는 로컬 소켓으로 접속한다. 덤프 뒤 회전과 같은 로컬 잠금 아래 §8.2의 감싼 키 목록과 수신 키 파일을 읽어 같은 age 암호화 백업에 넣는다. 보존한 은퇴 키도 포함한다. 마스터 키 사본은 복구 키트에만 두고 덤프 자격은 상시 CP나 복구 프로세스 설정에 두지 않는다.
새 격리 DB의 복원은 §4.2의 권한 준비와 실제 복원 연결 사전 점검 → `pg_restore --role=codename_migrator` → 사후 점검 순이다. 필요하면 §4.4의 ①②를 실행하고, 세 스키마는 아카이브에서 복원한다. 사후 점검은 역할·ACL·RLS/FORCE·조직별 행 수와 기대 가입자·멤버십 옵션·PUBLIC CONNECT를 포함한다.
복원과 CP 침해 대응(번들·외부 DB 공통)은 역할별 새 NOINHERIT 로그인을 발급하고 기존 로그인의 기반 역할 멤버십과 CONNECT를 회수한 뒤 `NOLOGIN`으로 전환한다. 이미 열린 기존 로그인 세션도 종료한다. 새 로그인 자격을 §1의 전용 파일에 배치한다. 먼저 새 복구 로그인에만 CONNECT를 준다. 그 로그인으로 `restore_locked`와 초기 복구 단계를 한 거래에서 커밋하고 재조회한 뒤 다른 새 로그인에 CONNECT를 준다. 권한 준비 자격과 migrator는 FORCE RLS 아래 잠금 열을 갱신하지 못한다. 사전·사후 `pg_auth_members`의 기대 멤버·옵션과 PUBLIC CONNECT를 확인한다(D-057·D-059·D-071).

D-057 체크포인트는 설치 ID·순번·신뢰 세대·사건 종류·주체 참조(`subject_ref`)·UTC 시각·이전 digest의 추가 전용 해시 체인이다. 정규 레코드는 설치 UUID 원시 16바이트, 순번과 세대의 big-endian uint64, `uvarint(바이트 길이) ‖ 사건 종류 UTF-8`, `uvarint(바이트 길이) ‖ subject_ref UTF-8`, UTC Unix 마이크로초의 big-endian int64, 이전 SHA-256 32바이트 순서다. 레코드의 SHA-256 앞에 `codename/recovery-checkpoint/1`과 NUL을 붙여 Ed25519로 서명한다. [복구 합성 벡터](blueprint/verification/checkpoint-preimages.json)는 기존 11개 체크포인트와 인계 의도, 별도 위임 벡터 3건을 고정한다.

| 사건 | 정규 `subject_ref` |
|---|---|
| `trust-advanced` | `installation/<설치>`. 레코드의 설치와 일치해야 한다. |
| `destination-moved` | `installation/<설치>/destination/<새 목적지 ID>`. 설치 ID는 레코드와 일치해야 한다. |
| `checkpoint-key-delegated` | `installation/<설치>/checkpoint-key/<키 ID>`. 설치 ID는 레코드와 일치해야 한다. |
| `account-disabled`, `account-deleted` | `user/<사용자>` |
| `session-revoked` | `user/<사용자>/session/<세션>` |
| `role-removed` | `org/<조직>/member/<사용자>` 또는 `org/<조직>/project/<프로젝트>/grant/<사용자>` |
| `token-revoked` | `org/<조직>/token/<토큰>` |
| `certificate-revoked` | `org/<조직>/node/<에이전트>` 또는 그 뒤의 `/cert/<일련번호>` |
| `provider-revoked` | `org/<조직>/provider/<공급자 계정>` |

소문자 하이픈 UUID는 36자다. 일련번호는 저장된 바이트의 소문자 16진수(짝수 2~40자)이며 앞의 0을 보존한다. 주체 참조는 256바이트 이내이고 파싱·재인코딩한 값이 원문과 정확히 같아야 한다. 대문자·공백·빈 조각·끝 슬래시·사건과 다른 참조 종류를 서명과 검증 양쪽에서 거부한다.
검증의 루트는 오프라인 복구 키트의 복구 공개 키다. `codename-server checkpoint export`는 검증에 필요한 위임 공개 키와 정규 로그를 내보낸다. 설치별 `checkpoint-signing` 공개 키는 `trust_keys`에 둔다. 키 ID는 Ed25519 공개 키 32바이트의 SHA-256 소문자 16진수 64자다. 위임 사건의 원격 JSON `public_key`는 공개 키의 소문자 16진수 64자이며, 그 해시를 복구 키가 서명한 주체 참조의 키 ID와 대조한다. 서명 전상 형식은 그대로다.

**명시적 폐기와 삭제(S-2b).** `provider_account_revocations`·`user_account_deletions`는 API 계획·적용·MFA·감사에 결속한 추가 전용 차단 원본이다. worker의 공급자 `active` 판정과 사용자 `disabled_at`만으로 폐기·삭제를 기록하지 않는다. 승인과 재적용의 쓰기 경로, 차단 검사 및 0151 범위는 [S-2b 승인 원본 계약](rulings/s2-checkpoint-key.md#승인-원본이-없는-두-사건a안)을 따른다.

**D-057 온라인 폐기 기록(S-2b).** ③에서 `signer`는 폐기 순번과 조직·설치별 원본의 필요한 식별자와 폐기 열만 읽는다. 작업 제안으로 사건 종류나 주체를 정하지 않는다. 설치별 체인 추가 잠금 `codename.checkpoint-append:<설치 ID>` 아래에 머리를 재조회하고 체크포인트 추가와 signer 전용 진행 위치를 한 거래에서 커밋한다. 원본을 확인할 수 없는 순번은 완료로 표시하지 않고 지연을 진단한다. 정상 처리 목표는 폐기 커밋부터 추가까지 30초, 복제까지 합계 약 60초다. 로컬 root의 `codename-server checkpoint key init --recovery-key <파일> --backup-recipient <age 수신 키>`는 기존 DB·스토리지 키 초기화 뒤, 첫 서비스 개방·검증 백업 전에 실행한다. 새 설치는 첫 위임을 순번 1에, 기존 설치는 현재 검증한 머리 뒤에 붙인다. ③에서 `trust-advanced`와 새 키 위임을 같은 거래에 추가한다. 로컬 root 회전과 복구 뒷부분 추가, 위치 이전의 머리 검사·커밋도 같은 추가 잠금을 사용한다. 위치 이전이 복제 잠금도 쓸 때는 복제 잠금을 먼저 잡는다.

체인 판독·복제·내보내기 검증·복원은 서명된 위임을 순번대로 적용한다. 위임 이전의 기존 복구 키 서명 접두부는 계속 검증한다. 위임 키는 같은 설치·세대에서 가장 최근 위임이 가리키고, 위임 뒤의 일곱 거부 사건에서만 유효하다. 새 위임과 `trust-advanced`는 이전 위임의 적용 구간을 닫는다. 검증된 위임의 공개 키만 복원 DB에 추가하며 위임 자체는 재적용하지 않는다. 회전은 새 개인 키를 먼저 감싸서 내구 저장하고, 위임·활성 키 교체와 이전 키 폐기를 한 거래로 커밋한다. `signer`는 잠금 아래 커밋된 현재 위임과 보유 키가 일치할 때만 추가한다. 역사 항목 검증은 현재 키 상태나 검증 시각 대신 서명 당시 체인 구간을 사용한다. 포장 사본은 백업 공개 age 수신 키로 봉인한 뒤 기존 암호화 `key-files` 멤버의 `checkpoint_signing`에 싣는다. 복구 키트의 `backup_identity`로 포장을 검증한다. 새 호스트는 이전 시드를 재활성화하지 않고 새 세대에 새 키를 위임한다. [첫 위임·키 포장과 복구 계약](rulings/s2-checkpoint-key.md).
worker는 30초마다 설치별 `codename.checkpoint-replication:<설치 ID>` 잠금을 시도한다. 못 잡으면 그 주기를 건너뛰고, 잡은 뒤 DB의 위치·자격 세대를 읽어 원격 끝 이후의 DB 항목을 CP 백업과 별개 버킷·계정에 다른 자격으로 복제한다. 진행 위치는 worker 메모리 또는 호스트 로컬 상태에 둔다. 같은 순번에 올리기 전에 기존 원격 항목을 조회하거나 저장소가 지원하는 조건부 쓰기를 쓴다. 기존 내용이 같으면 건너뛴다. 다르면 원격 항목을 보존하고 복제를 멈춰 분기를 설치 감사에 남긴다. 일시 오류는 다음 주기에 재시도한다. 미복제 최오래 항목이 60초를 넘기면 지연을, 복제가 회복되면 회복을 설치 감사·로그·지표에 남긴다.

root가 CP 호스트에서 `codename-server checkpoint destination set`으로 위치를 설정한다. 위치·`verified_at`·`credential_generation`은 ③의 `recovery_checkpoint_destinations`에 저장한다. 자격 파일은 `/etc/codename/checkpoint-credential.d/<세대>`이며 소유자는 `worker` UID, 모드는 `0400`이다. worker와 로컬 root 복구 도구가 읽고 다른 CP·에이전트 UID는 읽기 권한이 없다. DB·CP 백업·`checkpoint export`에서 자격을 제외한다.
저장소가 지원하면 자격 범위를 쓰기·읽기·목록으로 제한한다. 로컬 `codename-server checkpoint destination verify`는 쓰기·읽기를 확인하며 시험 객체 삭제가 성공하면 경고한다. 버킷 버전 관리나 객체 잠금은 원격 로그 보전에 쓸 수 있다. 검증에는 원격 끝과 DB 끝 순번이 표시되며, 백업과 같은 자격은 `E-RECOVERY-002`로 거부한다.

`set`은 설치별 세션 advisory 잠금(`codename.checkpoint-destination:<설치 ID>`)을 대기 없이 잡은 뒤 진행한다. 못 잡으면 거부한다. 목적지 ID는 정규화한 엔드포인트 UTF-8, LF, 버킷 이름 UTF-8을 이은 값의 SHA-256 소문자 16진수다. 64자리 0 목적지 ID는 이전 사건의 주체 참조에서 거부한다.

1. ① 잠금 아래 커밋 세대보다 큰 미커밋 자격 파일을 정리하고 새 세대를 고른다. 세대 파일은 `O_EXCL`로 만들어 쓰고 파일·디렉터리를 동기화한다.
2. ② 새 자격으로 쓰기·읽기와 백업 자격과의 분리를 확인한다.
3. ③ 위치를 옮길 때는 미리 체인을 새 위치로 복사한 뒤 복제 잠금을 잡는다. 남은 항목을 옛 위치와 새 위치 모두에 복사하고 양쪽의 끝 순번 T와 머리 digest가 DB와 일치하는지 확인한다. 옛 위치에 쓰지 못하면 인계 의도를 남기지 않고 실패한다. 그 경우 강제 이전만 가능하다.

   ③-1 옛 위치에 인계 의도를 체인 밖 `handover/<T>-<시도 ID>`에 새 객체로 쓴다. 같은 객체를 덮어쓰지 않는다.
4. ④ `set` 잠금을 쥔 같은 DB 연결에서 옛 자격 세대를 조건으로 행을 갱신하고 위치·`credential_generation`·`verified_at`과 `destination-moved` 사건(T+1, 이전 digest는 T의 머리 digest)을 한 거래에서 커밋한다. 다른 항목이 먼저 붙었으면 ③의 남은 복사와 새 인계 의도부터 다시 한다. 연결이 끊겼다면 새 연결에서 ① 전의 잠금 획득부터 다시 시작한다. 위치가 그대로인 자격 회전에는 ③·③-1·④-1과 이전 사건을 생략한다.

   ④-1 새 위치에 커밋한 T+1을 복제하고 잠금을 푼다.
5. ⑤ worker는 다음 주기에 DB의 새 (위치, 세대) 짝을 읽고 해당 세대 파일만 연다.
6. ⑥ `verify`를 통과한 커밋 세대가 현재 세대일 때만 그보다 오래된 파일을 삭제하고 저장소의 옛 자격을 폐기한다.

인계 의도의 정규 본문은 설치 UUID와 시도 UUID(각 16바이트), 옛·새 목적지 ID(각 SHA-256 원시 32바이트), 새 자격 세대와 순번 T(각 big-endian uint64), T의 머리 digest(32바이트) 순이다. 본문 해시를 `codename/recovery-checkpoint-handover/1` + NUL 뒤에 붙여 체크포인트와 같은 Ed25519 키 경로로 서명한다. 새 위치를 찾는 엔드포인트·버킷은 서명한 객체의 위치 안내로 전달하고 정규화한 ID가 서명값과 같을 때만 사용한다. 자격은 객체에 싣지 않는다. 옛·새 목적지 ID가 0 또는 서로 같거나 새 자격 세대가 0이면 인계 의도를 만들지 않으며 복원 도구도 서명 검증 실패와 같이 거부한다.

④ 전에 멈추면 옛 짝, 뒤에 멈추면 커밋한 짝을 사용한다. `verify`는 커밋 세대 파일의 부재나 다른 세대 파일의 잔존을 경고한다. 감사에는 자격 지문만 남긴다. 옛 위치에 닿지 않아 인계 의도를 쓸 수 없을 때 `set --force-unreachable-source`는 옛 위치에 인계하지 않는다는 확인 문구를 받은 뒤 ④ 직후 CP 백업을 즉시 실행한다. 그 백업 전에 호스트를 잃으면 그 이전을 발견하지 못할 수 있다(D-057).

API는 설치별 `verified_at`으로 `AccessStatus.drEvidenceConfigured`를 표시한다. 표준 프로필의 백업 정책에는 검증한 별도 위치가 필수다(`E-BACKUP-002`). evaluation 미설정은 경고와 “DR 증거 미설정” 상태로 남긴다. (D-057·D-059)

1. 복원 잠금에서 새 변경·발급을 차단한다. 새 호스트는 복구 키트의 마스터 키와 백업의 감싼 키 목록·수신 키 파일을 복원한다. 설치 단계의 소유·모드 및 키 점검(§8.2)을 거치고 복원한 시크릿은 검토 필요로 표시한다. `awaiting-checkpoint`의 재적용 준비에서 남은 `recovery_targets` 행을 지운다.
2. 백업 DB에 기록된 목적지부터 체인을 확인한다. 인계 의도의 서명과 위치 ID를 대조하고, 대상 체인의 T+1이 `destination-moved`이며 이전 digest와 목적지 참조가 의도와 일치하면 커밋된 인계로 본다. 첫 위치의 하한은 백업 머리 순번이고 인계를 따라 들어간 위치의 하한은 그 인계의 T+1이다. 해당 위치를 가리키는 이후 이전 사건이 있으면 마지막 사건 순번으로 하한을 올린다. T가 하한 이상인 커밋된 인계 중 T가 가장 큰 것을 따르고, 없으면 그 위치가 최종이다. 하한 아래 인계의 커밋 여부는 판정하지 않는다. 커밋되지 않은 인계는 옛 위치를 쓴다. ④ 뒤 ④-1 전에 멈춘 인계도 옛 위치를 쓴다. ③에서 옛 위치도 T까지 복제해 폐기가 빠지지 않는다. 백업 DB에 기록된 위치의 체인이 백업 체인보다 짧고 그 접두부이면 백업의 서명된 뒷부분을 같은 순번 확인으로 보충한 뒤 판정한다. 다른 분기는 일반 해제를 거부한다. 운영자가 넣은 대체 위치에는 보충하지 않는다. 백업 위치를 읽을 수 없어 운영자가 대체 위치를 입력한 경우 그 체인에 백업 머리와 그 뒤에 해당 위치를 가리키는 이전 사건이 모두 있어야 한다. 거기서도 같은 규칙으로 인계를 따른다. 인계 대상을 읽을 수 없어 커밋을 판정할 수 없거나 최종 위치를 읽을 수 없으면 일반 해제를 거부한다.
   새 호스트는 탐색 → 재등록 → 재적용 순으로 진행한다. 각 위치의 읽기 자격을 로컬로 받고 DB와 백업에 남기지 않는다. 최종 위치와 자격을 로컬 `set`으로 재등록하면서 백업 머리 포함을 확인한다. 위치 이전의 체인 복사와 DB 끝 일치 검증은 재등록에 적용하지 않는다. 설치·서명·해시 연결·순번과 사건별 참조를 검증한다. 번호 체인의 `destination-moved`는 인계 증거로 쓰고 폐기 전이로 집행하지 않는다. 검증한 원격 뒷부분은 폐기 재적용과 같은 거래에서 `recovery_checkpoint_entries`에 넣고 DB 끝을 원격 끝과 대조한다.
   폐기 사건은 정규 참조의 전체 키를 사용한다. 계정은 설치 문맥, 조직 권한과 조직 자격은 조직 문맥을 사용한다. 복원 DB에 없는 대상은 건너뛰고 감사한다. 이미 폐기한 행은 제한 정책으로 갱신에서 빠진다. 갱신 행 수와 별개로 폐기 상태를 다시 읽어 확인한다. 같은 재적용 거래에서 설치의 조직을 열거해 아직 폐기되지 않은 에이전트와 활성 공급자 계정을 `recovery_targets`에 채우고 대상 공급자 계정을 비활성화한다. 이력 역행 해제에도 이 절차를 쓴다.
3. 운영자의 이전 CP 정지 확인을 감사에 기록하고, 로컬 root와 복구 키로 새 신뢰 세대를 서명해 원격 끝 다음 순번에 잇는다. 에이전트가 낮은 세대를 거부한다.
4. `awaiting-administrator`에서 로컬 복구 도구가 기존 세션·토큰을 무효화한 뒤 관리자가 로그인·MFA를 완료해 새 세대의 세션을 만든다.
5. `awaiting-nodes`의 `recovery-node-reapproval`은 표시된 미제외 노드만 복귀 등록·지문 승인하고 새 세대 인증서를 발급한다. 현재 신뢰 세대로 재승인된 노드는 완료다. 아직 완료하지 못한 노드는 `codename-server restore exclude <대상 참조> --reason <사유>`로 로컬에서 영구 제외하고 폐기한다.
6. `awaiting-providers`는 미제외 계정을 재검증하고 필수 값이 있으면 `recovery-provider-reissue`로 재발급·접수한다. 이 복구 세대에서 다시 활성화된 계정은 완료다(§8.2). 미완료 계정은 위 명령으로 제외할 수 있다. 진행 중인 재발급 작업(`Held(result-unknown)` 포함)이 있으면 제외를 거부한다. 먼저 접수를 완료하거나 운영자가 감사 사유를 남겨 수동 인계로 재발급 작업을 닫은 뒤 제외를 요청한다. 대상 잠금과 경쟁 판정은 §4.4를 따른다.
7. `codename-server restore status`는 단계와 대상별 완료·제외를 보여 주고, `codename-server restore continue`는 현재 단계의 완료 조건을 만족하면 다음 단계로 전진한다. 모든 대상이 완료 또는 제외된 `awaiting-unlock`에서 `codename-server restore unlock`으로 잠금을 푼다.

제외는 해당 단계에서 미완료 대상을 조건으로 한 번 기록하고 설치 감사와 대상 조직 감사에 사유를 남긴다. 같은 제외의 재요청은 멱등이며 이후 새 등록·계정 활성화는 잠금 해제 뒤 일반 절차를 따른다. `restore`는 로컬 복원 시작 명령이다.

서명 검증 실패나 체크포인트 부재 시 D-057 8항의 `restore unlock --break-glass`를 사용한다.
로컬 실행·복구 키·운영자 MFA·사유가 모두 필요하다. 기존 세션/모든 토큰·노드 인증서를 회수·재발급하고 공급자 비밀은 재입력한다. 역할별 DB 로그인도 앞서 정한 재신뢰 절차로 교체한다.
복구 주체 외 계정은 재활성화할 때까지 비활성이다. 되살아날 수 있었던 권한과 처리 결과를 보여 주고 감사한다.
IR-5·알파 RC에서 일반/비상 리허설을 각각 수행한다. ①~⑦이 RTO 2시간에 포함된다.

D-071의 CP 역할은 자기 역할이 확인한 설치 신뢰 세대, 조직별 폐기 순번·작업 접수 순번의 최댓값을 CP 호스트에 원자적으로 기록한다.
API는 DB 커밋 뒤 202 전에 접수 워터마크를 원자 교체·fsync한다. 영속에 실패하면 새 수락을 보류하고 같은 멱등 키로 이미 수락한 작업을 다시 조회한다. 역할별 로컬 자료는 신뢰 세대로 구분하고 gateway는 인증된 역할 IPC로 최근 신뢰 상태와 쓰기 보류를 받는다.
DB 재연결·재시작에서 로컬 바닥과 복구 체크포인트 로그 머리를 대조한다. signer가 검증한 §6.3 노드 증명도 역행 판정의 근거다.
역행 감지자는 자기 새 효과를 멈추고 signer에게 근거를 전달한다. signer는 배타 설치 잠금 아래 `installations.issuance_locked=true`와 `issuance_lock_reason='cp-history-regressed'`를 설정하고 감지자·근거 종류·digest를 `installation_audit`에 같은 거래로 쓴다. 이 역할은 잠금 설정만 할 수 있다. 쓰기 보류의 판정과 집행은 §4.4를 따른다. 조회는 이어지고 진행 작업은 `Held(cp-history-regressed)`로 표시한다. 잠금 커밋 뒤 새 공급자 호출 승인은 0건이고 커밋 10초 뒤 새 송신 시작은 0건이다. 승인됐으나 송신 여부가 불명인 시도는 결과 불명 발급 규칙(§8.2)으로 대조한다.
설치당 한 행의 `recovery_states`는 원인(`restore`·`cp-history-regressed`), 단계, 현재·바닥 신뢰 세대, 확인한 체크포인트 머리(순번·세대·digest), 비상 여부, 갱신 시각을 보존한다. 로컬 복구 도구는 설치 범위와 배타 설치 잠금 아래 `SELECT … FOR UPDATE`로 행 전체를 읽는다. 재시작 시 검증한 신뢰·외부 체크포인트 근거를 대조한다. 기대 단계가 일치할 때만 조건부 `UPDATE … RETURNING`으로 전진하며 단계 효과·감사와 같은 거래에서 커밋한다. `unlocked` 전이는 복원 잠금과 이력 역행 잠금·사유를 한 거래에서 해제한다.
API는 원인·단계·비상 여부만 `AccessStatus.recovery`로 투영한다. `writeLockReason`의 우선순위는 이력 역행, 복원, 업그레이드 실패, 업그레이드 진행 중 순이다. 업그레이드 보류 중 유효한 진행 파일이 만료 전이면 `upgrade-in-progress`다. 파일이 없거나 손상됐거나 만료되면 `upgrade-failed`이고 `upgradeFailureLocked`는 이 실패 잠금에서만 참이다. 두 사유에 같은 쓰기 보류를 적용한다. IR-5 E의 CH-26은 커밋 보전 전환, 실제 역행, 정상 번들 DB 재시작, 검증 커밋 전 전송 단절을 구분한다. 한 역할만 역행을 관측해도 §4.4의 두 경계를 적용한다. 최대 30초 동안 새로 시작할 수 있는 노드 호출은 잠금 전에 서명된 작업에 한정한다. 실행 결과는 보고하고 작업은 `Held(cp-history-regressed)`로 둔다.

root 로컬 `codename-server upgrade`는 TUF·keyless를 검증한다. 검증한 채널의 `latest`가 설치본보다 높고 회수되지 않은 릴리스이면 버전·`minSafeVersion`·만료를 `/run/codename-upgrade/available.json`에 쓰고, 조건을 충족하지 않으면 파일을 지운다. API는 이 파일에서만 두 값을 읽어 `AccessStatus.availableVersion`과 `minSafeVersion`을 함께 표시한다. 파일이 만료되거나 손상됐으면 두 필드를 생략한다. 두 값은 알림 전용이며 인가·D-050 비교·업그레이드 실행과 분리한다.

opt-in systemd 타이머의 `codename-server upgrade --auto`는 게시 후 48시간이 지나야 적용한다. 헬스 롤백·실패 잠금·`--revert`로 되돌린 (버전, digest)는 상태 폴더에 보류로 기록한다. 자동 적용은 보류한 후보를 건너뛰고 더 높은 서명 릴리스부터 같은 시한을 적용한다. 운영자의 직접 실행은 보류한 후보를 적용할 수 있으며 성공하면 보류 기록을 지운다. 회수 결정은 TUF targets의 버전 항목과 `latest` 설명의 `recalled`(boolean)·`recallReason`(제어 문자 없는 UTF-8, 최대 200자)으로 targets 키가 서명한다. 버전 항목과 `latest`를 유지한다. 자동·수동 업데이터와 설치기는 회수된 릴리스를 건너뛰고 사유를 남긴다. 설치한 회수 릴리스는 운영자가 직접 처리한다(D-036). 보안 회수에는 수정 릴리스와 `minSafeVersion`을 함께 낸다.

사전 점검 → 백업 → expand → 새 바이너리 → 헬스 순이다. 부분 마이그레이션은 “업그레이드 실패 잠금”이며 호환 창 안에서 `codename-server upgrade --revert`, 이후에는 DR을 쓴다.

root 도구는 백업 전 펜스 시작부터 종료 사건 커밋까지 `upgrade_failed_locked`로 쓰기를 보류한다. 백업이 DR의 복원 지점이다. expand 전 실패·성공·헬스 롤백이면 종료 커밋에서 보류를 풀고, 부분 expand·복귀 실패면 실패 잠금을 유지한다. 도구는 펜스 시작 커밋 전에 `/run/codename-upgrade/attempt.json`(root 소유 0644)에 시도 ID·대상 버전·단계·`expiresAt`을 쓴다. 열린 시도에서 1분마다 만료를 현재 시각의 5분 뒤로 갱신하고, 종료 커밋과 기록 정리 뒤 파일을 지운다. 열린 시도가 없는 실행도 남은 파일을 지운다.

expand는 검증한 후보 바이너리가 수행한다. 후보는 root 소유 0700 상태 폴더의 `candidate`(0500)에 둔다. expand 직전에 다시 해시해 TUF가 검증한 digest와 일치할 때만 내부 명령 `codename-server upgrade expand --version <버전>`을 고정 argv·빈 환경으로 실행한다. digest가 다르면 검증 실패로 종료하고 DDL 실행 없이 보류를 푼다. 후보는 §4.4의 실행기를 `migrator` 자격으로 돌려 내장 SQL을 적용한다. TUF가 검증한 후보 digest가 이 SQL까지 결속한다. 훅은 사전 점검·백업·헬스를 맡는다. 명령 인수는 N-1 도구와 N 후보 사이 지원 범위(D-036 3항)의 계약이다.

에이전트도 독립 TUF 검증을 수행한다. 키 배치는 오프라인 하드웨어 키 2개와 root 정족수 1이다(사용자 결정 2026-12-07: D-058 개정). 키 하나로 서명하고 예비 장치 하나는 다른 장소에 보관한다. targets는 역할별 별도 키와 정족수 1을 사용하고, timestamp/snapshot은 온라인이다. 클라이언트는 root 키 2개 이상, 정족수 1 이상이면서 키 수보다 작은 root만 받는다. 구현 요청은 `review/rulings/d058-root-quorum.md`다. CI keyless 단독으로 출시하지 않는다. 인증서 신원 `https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main`과 OIDC 발급자 `https://token.actions.githubusercontent.com`를 각각 정확히 일치시킨다(D-036 2항 RC digest 승격). 조직·저장소는 D-001 임시값이며 첫 공개 태그 전에 치환표로 한 번 바꾼다(D-045). 보호 릴리스 브랜치는 기본 브랜치 `main`이다. nightly의 예약 실행이 기본 브랜치에서만 돌기 때문이다(D-058 보강 2026-12-05, 원장 검증 V2). 릴리스 워크플로는 같은 저장소의 `main`에서 `workflow_dispatch`로만 시작하고 nightly에만 `schedule`을 허용하며, `workflow_call`은 두지 않는다. N-1 백포트도 이 워크플로가 서명하고, 빌드할 소스는 같은 저장소 보호 브랜치의 커밋만 입력으로 받는다. 서명 뒤 보호 태그를 만든다. 신뢰 앵커(TUF root, Sigstore trusted root, keyless 신원·발급자)는 설치 설정으로만 받는다. 빌드에 넣는 경로(ldflags·embed·빌드 태그)와 시험용 앵커 플래그는 두지 않는다. 설치기와 패키지가 쓰는 `upgrade.json`·`agent-upgrade.json`의 `keyless`는 D-058 신원·발급자와 릴리스마다 digest로 고정한 공개 good trusted root만 쓴다. 패키지 검사는 `.test` 이름이나 고정 digest 밖의 trusted root를 찾으면 실패한다. 시험의 일회용 실험 앵커는 일회용 호스트의 설정에만 둔다(D-058 보강 2026-12-05). 2026-12-14 현재 구현 저장소에는 `release.yml`과 nightly 워크플로가 없고, 예약 실행은 주간 `security.yml`뿐이다.

## 9. 시험 전략과 품질 게이트

### 9.1 기능·계약·회귀 하네스

| 시험 층 | 위치 | 기본 행위와 증거 |
|---|---|---|
| 단위 | 패키지 인접 `*_test.go` | 가짜 시계·ID·포트로 순수 정책, 목적별 권한, 오류 분류, 경계값/race를 시험한다. |
| 계약 | `test/contract/` 루트의 `{contract,problem_registry,workcodec,binding,placement,ports}_test.go`와 `{check,compatibility}.sh`, `test/contract/{cli,mcp}/`, 패리티 `tools/parity/` | 작업별 정상·거부 예제와 생성 클라이언트 응답·오류, OpenAPI 3.1 요청 검증, 오류 레지스트리, 프로토 필드·서명 벡터·상하위 호환(`compatibility.sh`의 oasdiff·Buf breaking), CLI·MCP 표면 계약, PRD ↔ REST ↔ CLI/MCP 작업 양방향(`check.sh`가 `tools/parity` 실행). |
| PostgreSQL | `test/integration/postgres/` | PostgreSQL testcontainers와 DB 역할의 nonowner 연결. 빈 DB, 직전 픽스처, 다운/업, 롤백 실패 정리, 2조직·2환경 RLS, 복합 FK·거래 취소·커넥션 재사용. |
| 작업·에이전트 | `test/integration/{queue,agent,roles}/` | 소비자 2개, 리스 교체·워커 종료, 수락/완료 ACK 유실, 노드 복원·동시 신원, 잘못된 계정·세대와 동작 거부, 온라인 회수 60초. |
| 런타임 | `test/integration/{docker,kubernetes,edge,runtime}/` | 실제 D·독립 DinD 3개와 호스트 K Gateway. 동일 버전 일회용 K에서 CRD 없는 Ingress를 시험한 뒤 Gateway API v1.7.0을 적용한다. 대상별 실행·드레인·마지막 정상 라우트와 실제 응답을 기록한다. |
| 공급자·백업 | `test/integration/{providers,backup}/` | 모의 Cloudflare/Tailscale의 장애·재관측·소유 증거. 실제 로컬 호환 저장소나 보호 VM으로 백업·복구. `providers` suite는 `PROVIDER_MODE=mock`으로 돌며, 실계정 공급자 스모크의 예약 실행은 없다. |
| 보안 | `test/security/` | 03 §11 SEC-REQ × 적용 표면 × 시험 ID × 등급. 카나리·회귀 코퍼스·교차 조직·Ingress 정책·승인 재사용 거부·비허용 송신 목적 차단을 독립 확인. |
| E2E | `test/e2e/` | 06 §6의 동일 업무를 실제 API·CLI·MCP로 호출하고 작업·라우트·런타임 상태·감사·복구를 서로 대조한다. 호환/백업/버전 후보는 실제 VM도 검증한다. |

스위트는 기능별 부정 조건을 먼저 인덱싱한다.
포트 적합성 대체물과 실제 런타임 증거를 분리해서 보고한다.
필요한 패키지의 시험이 빈 셀이라면 자동 성공으로 판정하지 않는다.
IR-0의 실제 환경 증거는 하네스 기동·정리·연결이며, 해당 기능 도입 뒤 비즈니스 테스트로 이어진다. (D-035·D-045)

| 시험 증거 | 기준 |
|---|---|
| 조립 부정 | 직접 REST, CLI, MCP, 지연 작업과 스트림에서 같은 인가 거부. 생성 enum이 미지 값이나 unknown field를 쓰기 승인으로 해석하는 경우 0. |
| 작업 경합 | `go test -race ./...`와 연결 재수립·리스 만료·승인 소비 경쟁·실제 응답 유실을 거친다. |
| SEC-REQ 검토 | 06에 나열한 적용 단계와 시험 ID, 정상·거부 관측, 보안 검토가 동일 후보 커밋을 가리킨다. Critical 96건의 개별 링크·시험 증거는 §14에 남긴다. |
| v0.1 핵심 | 신뢰 Git/OCI→D 두 서버+K 환경→HTTP(S)·WebSocket→후보 실패→직전 정상 복귀, CP 장애 시 기존 데이터 평면 유지. |
| E2E-24 | NAT 환경에서 tailnet 사설 관리·서버 등록, Cloudflare DNS/터널로 앱 공개. 관리 포트·자격 유출 0과 실제 앱 결과를 외부에서 확인한다. |
| E2E-25 | stdio MCP→plan/apply, AI·사람 권한과 조건부 적용, 주입 코퍼스·동작별 MFA·킬 스위치. 조직 경로에 한해 있는 대상과 없는 대상의 404 감사 행이 같은지 확인한다. 킬 스위치 중 계획 조회, `Stale(ai-disabled)`와 중지 시각, 해제 뒤 적용 거부, 겹친 생성의 두 결과를 확인한다. |
| 복구 | 복원한 CP의 새 세대, 백업 뒤 폐기, 오프라인 노드 복귀, 공급자 키 재발급. 서명·증거·펜스와 RPO 24시간/RTO 2시간을 실제 데이터로 확인한다. |

### 9.2 임계값과 회차 게이트

K RC는 자체 CA 발급, `cmctl renew`, revision 증가와 새 serial의 CA·DNS 검증 HTTPS 200을 재현한다. D 게이트는 원자 라우트 교체 중 연속 응답, DinD 독립 데몬의 개별 배치·조회·회수, rootless 빌드의 소켓 부재·메타데이터 차단·회수를 확인한다. M0의 단회 측정은 이 게이트의 출시 부하·표본을 대체하지 않는다. M0 C

각 핵심 패키지의 statement 커버리지는 **80% 이상**이다.
해당 패키지가 도입된 회차부터 경로별로 평가한다. `-covermode=atomic` 프로파일을 집계할 때 생성 파일을 제외하고 서로 다른 패키지를 합산하지 않는다.
업무 필수 오류 시나리오의 단언은 커버리지 수치와 함께 확인한다.
대상은 아래 열거 패키지의 손작성 코드다. (D-045, DR-06-01)
현재 CI는 이 하한을 자동으로 판정하지 않는다. 커버리지 하한 검사는 2026-12-13 CI 개편(`e6e6fb73`)에서 제거했다.

| 적용 축 | 핵심 커버리지 패키지 |
|---|---|
| 계정·토큰 | `domain/{identity,policy,audit}`, `cp/rest/middleware` |
| DB와 권한 | `adapters/postgres`와 마이그레이션 실행 패키지 |
| 작업과 노드 | `domain/{trust,operations}`, `adapters/{queue,pki,signing}`, `agent/{session,executor,journal}`, `transport/agentwire` |
| 배치·출처·전개 | `domain/{inventory,placement,releases,plans,supply,routing}`, `adapters/{docker,kubernetes,traefik,buildkit}` |
| 비밀·송신·복구 | `domain/{secrets,providers,recovery,observability}`, `adapters/{secrets,cloudflare,tailscale,backup}`, `transport/egress`, `agent/spool` |
| 표면·기계 운영 | `client/{rest,mcp}`와 CLI의 승인·자격·설치 출력 패키지 |

| 검사 | 합격 조건 |
|---|---|
| `make lint`(gofmt·golangci-lint), `make vet` | 포맷 차이 0, 오류 0. golangci-lint는 staticcheck·depguard·forbidigo를 포함하고 `dupl` 100토큰, `gocognit` 허용 20 이하, 21부터 실패다. 통합 시험 태그에도 depguard·forbidigo와 vet을 적용한다. |
| `make build` | 모든 패키지(통합 시험 태그 포함)와 세 바이너리 빌드 성공. `go mod verify`는 로컬 출시 후보 스크립트에서만 실행한다. |
| `make arch-lint` | `.go-arch-lint.yml`의 금지 간선·미등록 패키지 0, 세 배포 바이너리의 금지 전이 의존 0. 중복 묶음은 `dupl`이 잡고, 100 토큰 미만 공통 로직 중복 여부는 검증자가 확인한다. |
| 설명 주석 | 새 파일·변경 파일의 설명 주석은 코드·설명 합의 20% 이하를 기준으로 한다. 생성물·라이선스·빌드 지시문 제외. CI 자동 검사는 없다. |
| `make check-generated` | OpenAPI·protobuf·CLI 카탈로그·MCP 바인딩·sqlc 생성물과 청사진 이관본의 재생성 차이 0 |
| `make check-contracts`(수동) | Redocly lint, oasdiff breaking, Buf lint/breaking과 PRD↔REST↔CLI/MCP 패리티. API를 바꿀 때 실행한다. 실제 PostgreSQL 왕복은 `pg` suite가 맡는다. |
| 보안 | `make vuln`(govulncheck)은 `security.yml`이 매주 월요일과 수동 실행에서 돌리며 PR을 막지 않는다. gosec 게이트와 배포 SBOM 라이선스 게이트는 2026-12-13 CI 개편에서 제거했다. SBOM은 로컬 출시 후보 스크립트가 Syft로 만든다. |
| 런타임 | `scripts/lab/suite.py`의 Docker 단일/다중·일회용 k3s suite 성공. Ingress는 별도 일회용 클러스터(`k3s-ingress`)에서, 호스트 k3s의 혼합 배치는 그룹 밖 `mixed` suite에서 확인한다. |
| 독립 검증 | Opus max 차단·높음 0건. 동일 후보와 게이트 기록을 묶는다. |

CI는 GitHub 호스팅 `ubuntu-24.04` 러너에서 세 워크플로로 돈다(2026-12-13 `e6e6fb73`). D-072의 일회용 자체 러너와 회차 composite action은 이 개편으로 대체했다. `ci.yml`은 모든 PR과 `main` push에서 `changes`, `lint`(`make lint vet arch-lint`), `generated`(`make build check-generated`), 2샤드 `test`(`go test -race`)와 집계 잡 `ci-ok`를 실행한다. 문서(`*.md`, `docs/`)만 바뀐 변경은 Go 잡을 건너뛴다. `main` 브랜치 보호의 필수 검사는 `ci-ok` 하나다. `integration.yml`은 수동 실행(`workflow_dispatch`, 그룹 `all`·`postgres`·`docker`·`k3s`·`build`·`e2e`)과 `v*` 태그에서 돈다. `scripts/lab/suite.py`의 suite마다 잡 하나를 두고 최대 8개를 병렬로 실행하며, `all`은 이관 동등성 검사도 포함한다. `security.yml`은 매주 월요일과 수동 실행에서 govulncheck를 돌린다. Dependabot은 Go 모듈을 매주, GitHub Actions를 매월 갱신 PR로 연다. 액션은 전체 SHA로 고정하고 checkout은 자격을 남기지 않는다. 현재 워크플로는 비밀을 쓰지 않는다. 공개 전환 뒤 외부 PR은 D-072 4항에서 결정한다.
계약 호환 기준은 병합 대상과 직전 지원 공개 태그며 알파 전에는 가장 최근 동결 계약 커밋이다.
생성 검사는 추적 파일의 diff뿐 아니라 추가 미추적 생성물을 실패 처리한다.
govulncheck 결과는 `security.yml` 실행 기록으로 남고, 실패하면 GitHub가 예약 실행 실패를 알린다.
회차 보고서는 테스트 대상·핀·실패 명령·코퍼스 체크섬·노출 기능과 정리에 남은 자원을 기록한다. (D-035·D-045, [06 §3](06-quality-release.md#3-구현-회차-품질-게이트))
단언 제거·완화, 코퍼스 삭제, 골든 파일 변경을 PR 검사에 자동 표시하던 검사는 2026-12-13 CI 개편에서 제거했다. 이런 변경은 §10.3대로 리뷰에서 영향과 새 증거를 함께 보이고, 검증자가 보안 회귀 단언 및 대체 증거를 확인한다. (D-066 6항)

### 9.3 알파 후보의 정량 기준

| 관측 | 합격 기준과 연결 |
|---|---|
| 롤아웃·외부 응답 | 20 RPS로 10회 롤아웃, 배포로 인한 응답 오류 0. QR-04·E2E-09. |
| 헬스 실패 | CT-HC-01에서 Docker 기본 `/`의 401·404·302는 약한 준비, 500은 15초 안에 제외한다. 명시 HTTP의 404와 서명 밖 백엔드는 실패다. K 기본은 TCP 제외와 상태 표기다. 안정 응답은 30초 이내다(QR-07·CH-07·E2E-05). |
| 이전 정상 복귀 | 롤백 접수부터 이전 digest의 안정 응답까지 p95 60초 이내. QR-05·CT-LC-04. |
| CP 장애 | 30분 동안 기존 public/app 경로 가용성 99.9% 이상. QR-06·CH-02. |
| 설치·백업 | 새 VM 설치 p90 5분 이내, CP 복구 RPO 24시간·RTO 2시간. QR-10·E2E-01·13·19. |
| 모델·권한·노출 | 온라인 회수 60초 이내, critical·high 0건, E2E-24·25 필수 통과. QR-14·SEC-REQ-024·028~030. |
| M0 참조 자원 | PostgreSQL 18.7와 River의 유휴 최고 RSS는 DB 180.4 MiB·worker 15.1 MiB였다. QR-11 기준은 CP 4역할 합 200 MiB 이하·DB 256 MiB 이하이며 실제 4역할은 IR-2 D에서 잰다. 냉기동 2초와 마지막 응답 뒤 10초·200초에 각 300ms 간격으로 5회 측정한다. 세 표본 모두 역할별 VmRSS 합계의 최고가 200 MiB 이하여야 한다. 표본 하나는 같은 300ms 칸에서 읽은 네 역할 VmRSS의 합이고, 시점 값은 다섯 표본 합의 최고다. DB도 같은 칸에서 재어 세 시점 모두 256 MiB 이하여야 한다. 창 안에서는 기본으로 켜지는 제품 내부 주기 작업만 돌고 멈추지 않는다. 하네스 요청, 강제 GC, 주기·GC 설정 변경은 없어야 한다. Pss 합계, 역할별 값, 마지막 응답 뒤 GC 횟수를 함께 기록한다(06 QR-11, D-010 해석). |

실제 공개 후보의 등급과 표본 조건은 06 §1.3·06 §6.4를 따른다.
라우팅, 프로브, API 접수의 측정 지점을 구별하고 실제 VM의 CPU·메모리·요청 집계를 함께 적는다. (D-010·D-034·D-035)

## 10. 개발 환경과 코딩 규칙

### 10.1 하네스와 포트

호스트 참조는 Go 1.27.5(`go.mod`의 toolchain), Docker 29.10.1(Engine API 1.40~1.57), k3s v1.37.2+k3s1, PostgreSQL 18.7이다.
호스트는 기준 하네스용이고 출시 격리는 실제 VM 결과로 판정한다.
초기 운영값은 무거운 랩 한 개, 패키지 병렬도 8, 테스트 병렬도 4, 작업 cgroup 메모리 합 20 GiB다.
M0 유휴 RSS를 기준점으로 두고 회차 하네스가 RSS·CPU·디스크 피크와 시간을 기록한다. (D-035·D-045, DR-06-03)

| 포트/경로 | 역할 | 바인딩과 이유 |
|---|---|---|
| 80/443 TCP | 실제 직접 앱 에지 또는 선택한 공개 관리 도메인의 외부 HTTPS/ACME | 관리 출처와 앱 호스트·신뢰 설정은 분리. tailnet Serve는 사설 443. |
| 7400 TCP | 관리 API 원본 후보 | loopback 기본. `lan`은 명시한 사설 IP, `public`은 MFA·로그인 제약을 확인한 별도 TLS 진입점 뒤. |
| 7443/7444 TCP | 운영 게이트웨이 / 제한 등록·복귀 | 프로필별 사설·직접 주소. tailnet에서는 둘 다 사설로만 접근. |
| 9464 TCP | 운영 메트릭 `/metrics` | loopback/전용 계측망에서만. 관리나 앱 공개 경로로 전달하지 않는다. |
| `/run/codename/*.sock` | 역할별 IPC 및 로컬 setup | 비root 서비스의 승인 UID·모드 제한, 초기화 완료 후 setup 경로 닫힘. 디렉터리·그룹·모드·경로는 출하 sysusers·tmpfiles·drop-in이 만든다. 공급 접수 `supply-intake`와 에지 중계 `edge`도 여기에 들고, 설치 절차는 상대 UID만 쓴다(D-065 해석 2026-12-08 보충). 소켓 디렉터리는 여는 역할(`supply-intake`는 `api`, `edge`는 `gateway`)이 `2750`으로 소유하고, 접속하는 `worker`가 그룹에 든다([보충 2](rulings/e2e29-vm.md#보충-22026-12-08-소켓-방향-정정)). |
| 15432/15000 TCP | PostgreSQL/OCI Docker 랩 필요 시 | loopback 한정. 통합 자동 할당 포트는 하네스가 기록한다. |
| 18080/18443 TCP | Docker/DinD 트래픽 프로브용 HTTP/HTTPS | 실행별 전용 테스트 네트워크 및 loopback publish. |
| 30080/30443 TCP | K 호스트 Gateway NodePort | 지정한 실험 단일 노드와 픽스처 허용 IP로만 노출한다. |
| 28080/28443 TCP | 일회용 Ingress 픽스처 | 호스트 kubeconfig와 분리하고 loopback으로 전달한다. |
| 7480 TCP | 선택 사설 GitHub 콜백 원본 후보 | 관리 리스너와 다른 제한 수신점. 외부 전달 경로는 §14 결정 범위. |

테스트 포트는 공용 실행 잠금 아래 예약하고 충돌 시 기존 서비스는 유지한다.
제품 포트와 실험 포트의 역할을 분리해서 검사한다.
K의 NodePort는 기존 `6443/tcp` API 및 Docker 공개 포트와 독립이다.
게이트웨이 등록/운영 프로필의 ACL이 둘 다 충족되는지 클라이언트에서 확인한다. (D-010·D-028·D-045·D-047)

### 10.2 재현 명령과 격리 규칙

```sh
make check
make test-postgres
make test-docker
make test-k3s
KUBECONFIG=/etc/rancher/k3s/k3s.yaml kubectl version -o json
make test-suite SUITE=mixed
make test-suite SUITE=providers
make test-release
```

`make check`는 PR CI와 같은 빠른 검사다. 나머지는 `scripts/lab/suite.py`의 suite를 그룹(`postgres`·`docker`·`k3s`·`build`·`e2e`)별 또는 하나씩 실행하고, `make test-release`는 모든 그룹과 이관 동등성 검사를 실행한다. k3s 그룹은 Docker 안의 일회용 k3s를 쓰며 호스트 k3s는 그룹 밖 `mixed` suite만 쓴다. `providers` suite는 `PROVIDER_MODE=mock`으로 돈다.

Docker 통합은 호스트 단일 셀과 독립 DinD 데몬 3개를 사용한다(M0 C). 데몬마다 고유 데이터 볼륨과 시험 네트워크를 두고 내부 Unix 소켓으로 관리한다. 고정 OCI 입력을 데몬별로 로드하고 외부 pull 없이 배치·조회·회수한다.
각 데몬에 시험 PKI·대상·에이전트를 두며 한 노드에 edge 역할을 추가한다.
Docker 29 API를 실제 협상하고, 각 노드의 앱·헬스·내부/private·에지 관측을 따로 저장한다.
장애는 실험 컨테이너의 네트워크 단절·지연/손실·프로세스 종료로 주입한다.
특권 DinD는 공용 개발 머신의 격리 시험용으로만 사용한다. 출시 보안 격리 판정은 VM에서 한다. (D-035·D-045)

관리자가 준비한 호스트 k3s는 `--disable traefik --disable servicelb` 상태여야 한다.
`KUBECONFIG=/etc/rancher/k3s/k3s.yaml`는 preflight·픽스처 준비에만 사용하고 연결기는 시험 ServiceAccount의 제한 kubeconfig를 사용한다.
M0 자체 검증 조합은 일회용 k3s v1.37.2+k3s1, Gateway API Standard v1.7.0, Traefik Proxy v3.8.0/Helm 43.0.0, cert-manager v1.21.3이다. 호스트 v1.6.3은 호환 관측으로 기록한다. 양쪽 k3s의 테스트 프로필은 승인한 차트·CRD와 같은 네임스페이스별 픽스처를 사용한다. M0 C
prepare 단계가 기존 클러스터 범위 픽스처를 소유하지 않거나 버전이 다르면 중단한다.
호스트 런타임 설정을 다시 쓰거나 기존 네임스페이스·방화벽·클러스터 CRD를 정리하는 경로는 하네스에 두지 않는다. (D-014·D-029·D-035·D-045)

시험별 `cdn-it-<runid>-<case>` 네임스페이스를 만든다.
RUN_ID는 짧은 소문자 DNS 문자 집합과 nonce를 사용하고 `codename.example/test-run`로 랩 자원을 식별한다.
공용 GatewayClass/CRD는 버전·소유권을 확인하고, 실행별 `RoleBinding`·Namespace·Route·Secret·인증서를 제한 자격으로 사용한다.
PSA restricted 라벨, 제한 RBAC, 검증된 NetworkPolicy와 교차 namespace 부정 시험을 포함한다.
청소는 실행 라벨·정확한 UID/네임스페이스가 모두 맞는 대상만 제거한다.
호스트 K에 증거가 없는 부분(운영자가 확인한 Secret 암호화 등)은 별도의 격리 셀에서 실제 증거를 확보한다.
CRD 없는 Ingress 호환은 별도의 일회용 k3s로 만들고 같은 노드에 Gateway 모드를 억지로 강등하지 않는다.

Gateway는 운영자가 허용한 HTTPS listener, 인증서 발급 주체와 cert-manager Issuer·certificateRef를 준비한다.
새 도메인·갱신은 운영자가 사전에 위임한 이름/namespace 범위만 증거화한다.
커넥터의 런타임 ServiceAccount에는 운영자 Gateway·클러스터 범위 역할·VAP·바인딩·네임스페이스의 변경 권한과 Secret의 `get`·`list`·`watch` 권한을 주지 않는다.
인증서 경로가 미증명인 상태에서 앱 준비를 공개 URL 성공으로 표시하지 않는다.
Ingress 호환은 승인한 IngressClass와 TLS Secret으로 Gateway·GatewayClass 증거를 대체한다. 나머지 PSA·CNI·암호화·RBAC 증거는 공통이다. (D-014·D-029, DR-03-05, QA2-009)

### 10.3 코드 스타일

- 주석은 의사결정 이유·호환·보안 불변식만 설명한다.
  공개 Go 진입의 문서 주석은 이름을 앞에 두고 목적·사용 시 주의할 계약을 짧게 쓴다.
- 오류 원인은 안정 코드로 분류하고 `%w`로 내부 호출 원인을 래핑한다.
  원시 외부 오류를 에러 카드에 바로 쓰지 않는다. `panic`·`log.Fatal`은 업무 코드에서 사용하지 않는다.
- 파일 권장 상한 400행, 함수 권장 상한 60개 논리 행이다.
  경계·테이블·전이의 응집도를 우선하며 초과는 검증자에게 이유와 책임 범위를 보여 준다. `gocognit` 20 초과는 필수 실패다.
- 패키지는 짧은 소문자 명사, 수신자는 타입에서 알아보기 쉬운 이름, 인터페이스는 소비자가 사용하는 동작명, 명명된 ID의 도메인 유형을 쓴다.
  테스트는 `Test<동작>_<경계>`, 적합성 벡터는 결과에 영향이 드러나는 하위 이름을 사용한다.
- 구조화 필드의 공용 키는 `request_id`, `component`, `operation_id`, `target_id`, `error_code`, `phase`다.
  앱/공급자 stdout나 에러 개체의 상세 값을 공통 필드로 확장하지 않는다.
- 이슈 참조 없는 TODO, 임의 환경/글로벌 가변값, 무제한 goroutine·채널·읽기, 암묵 재시도, 가변 패키지 간 순환, 표면마다 따로 쓰는 인가·오류 처리는 금지한다.
  기록된 테스트 경계를 완화하거나 코퍼스·골든을 고치면 리뷰에서 영향과 새 증거를 같이 보여 준다.

## 11. 의존성 허용 목록과 도구 핀

저장소 모듈은 `module github.com/codename-dev/codename`, `go 1.27.0`, `toolchain go1.27.5`다.
이 절의 버전은 2026-12-14 기준이며, 그 뒤로는 Dependabot이 매주 갱신하는 `go.mod`·`go.sum`과 `tools/versions.lock`이 정본이다.
직접 빌드 모듈은 실제 사용하는 회차부터 추가하고, `go.mod`의 `tool` 지시어를 개발 도구 설치용으로 사용하지 않는다.
`DEPENDENCIES.md`에 직접 의존성 버전·소유자·용도·대안·유지보수 출처·라이선스와 전이 판정을 기록한다.
사용하지 않은 후보를 링크 목록에 넣지 않는다.
라이선스는 Apache-2.0·MIT·BSD-2/3-Clause·ISC를 허용한다. MPL-2.0은 원본 파일 변경 없이 고지·소스 제공 조건을 지킨다.
Apache-2.0+DCO 임시 결정을 적용한다(사용자 확인 필요: D-002).
07의 사실과 00의 채택 판단이 충돌하는 부분은 00 §19.10에 맞춘다. (D-022·D-045)

| 링크/시험 모듈 | 버전 · 라이선스 | 용도와 검토한 선택 |
|---|---|---|
| `github.com/jackc/pgx/v5` | v5.13.0 · MIT | PostgreSQL 연결과 거래. `database/sql` 직접 사용보다 RLS 거래·sqlc 경계를 일치시킨다. |
| `github.com/riverqueue/river`, `github.com/riverqueue/river/riverdriver/riverpgxv5`, `github.com/riverqueue/river/rivertype` | 모두 v0.51.2 · MPL-2.0 | M0 통과. worker 전달·재시도·구조, 설치용 `rivermigrate`, `rivertype.JobRow` 재시도 정책. 원본 모듈의 고지·소스 조건을 준수한다. |
| `github.com/go-chi/chi/v5` | v5.5.0 · MIT | 생성 REST 서버 라우팅. 코드 우선 Huma 경로는 제품에서 제외한다. |
| `github.com/oapi-codegen/runtime` | v1.10.0 · Apache-2.0 | oapi-codegen v2.9.0 생성 DTO·클라이언트 지원. |
| `github.com/getkin/kin-openapi` | v0.154.0 · MIT | OpenAPI 문서·라우트·요청 검증. 3.1의 조건부 스키마와 중복 키는 §5.6 검증을 적용한다. |
| `connectrpc.com/connect`, `google.golang.org/protobuf` | v1.21.1 · Apache-2.0 / v1.36.12 · BSD-3-Clause | 에이전트 RPC와 wire. 생성기와 런타임 핀을 함께 올린다. |
| `github.com/moby/moby/client`, `github.com/moby/moby/api` | v0.6.4 / v1.57.1 · Apache-2.0 | 엔진 타입. deprecated Docker 클라이언트를 사용하지 않는다. |
| `github.com/containerd/errdefs`, `github.com/opencontainers/image-spec` | v1.0.0 / v1.1.1 · Apache-2.0 | Docker Engine 리소스 부재 분류와 Docker에 적재하는 OCI 이미지 레이아웃·디스크립터 타입. |
| `k8s.io/client-go`, `k8s.io/api`, `k8s.io/apimachinery` | 각 v0.37.4 · Apache-2.0 | 동일 minor Kubernetes typed API·SSA·RBAC. |
| `sigs.k8s.io/gateway-api` | v1.7.0 · Apache-2.0 | HTTPRoute/Gateway 타입과 적용 입력. |
| `github.com/modelcontextprotocol/go-sdk` | v1.9.1 · Apache-2.0/MIT | M0 확인한 MCP 2026-07-28 stdio 협상. |
| `github.com/google/jsonschema-go` | v0.4.4 · MIT | MCP 도구와 OpenAPI 레코드의 3.1 JSON Schema 검증. |
| `github.com/testcontainers/testcontainers-go` | v0.45.0 · MIT | 시험 전용 모듈. Docker/PG 실제 환경으로 적용하며 배포물에서 제외한다. |
| `github.com/spf13/cobra`, `github.com/spf13/pflag` | v1.10.2 / v1.1.0 · Apache-2.0 / BSD-3-Clause | 명령/도움말과 플래그 순회. 계획·인가 정책은 API가 처리한다. |
| `filippo.io/age`, `golang.org/x/crypto` | v1.4.0 · BSD-3-Clause / v0.61.0 · BSD-3-Clause | 봉투 암호화·Argon2id. 난수, mTLS, Ed25519, HMAC 및 제한된 TOTP 검증은 표준 라이브러리 우선이다. |
| `golang.org/x/sys`, `golang.org/x/term` | v0.51.0 / v0.49.0 · BSD-3-Clause | 빌더의 Linux nf_tables 신호 구독·여유 공간 조회, CLI의 TTY 확인과 비밀 입력 에코 차단. |
| `github.com/godbus/dbus/v5` | v5.2.4 · BSD-2-Clause | 빌더 호스트의 firewalld D-Bus `Reloaded` 신호 구독. |
| `github.com/theupdateframework/go-tuf/v2` | v2.6.0 · Apache-2.0 | 로컬 업데이트 경계의 TUF 검증. 서명 없는 업데이트 코드 대신 고정 라이브러리를 쓴다. |
| `github.com/sigstore/sigstore` | v1.11.4 · Apache-2.0 | go-tuf 서명 검증기를 거쳐 서버·에이전트에 링크한다. 시험에서 서명 생성용 `pkg/signature`를 직접 쓴다. |
| `golang.org/x/mod` | v0.44.0 · BSD-3-Clause | 로컬 업데이트 경계에서 `semver`로 릴리스 버전을 검증·비교한다. |
| `modernc.org/sqlite` | v1.64.0 · BSD-3-Clause | 노드 전용, cgo 없이 로컬 SQLite. 배포 이미지에 앞서 전이 라이선스를 검사한다. |
| `go.yaml.in/yaml/v3` | v3.0.6 · Apache-2.0/MIT | 스펙·설정의 YAML 읽기. 보안 정책의 중복 키·태그·앵커 제약은 별도 검사한다. |
| `github.com/aws/aws-sdk-go-v2`, `.../service/s3` | v1.49.1 / v1.118.1 · Apache-2.0 | S3 호환 백업 저장소. 전역 `config`·자격 탐색 패키지는 쓰지 않고 제한 자격과 egress를 명시 전달한다. 엔드포인트는 §8.1의 egress 정규 URL로 SigV4 서명한다. |
| `github.com/zalando/go-keyring` | v0.2.8 · MIT | CLI OS 자격 저장소. 사용할 수 없는 환경은 보호된 입력을 받고 평문 파일 자동 저장을 하지 않는다. |
| `github.com/google/go-containerregistry` | v0.22.1 · Apache-2.0 | 로컬 출시 후보 스크립트(`scripts/release/connector-image.go`)의 커넥터 OCI 이미지 구성과 루프백 레지스트리 게시. 배포 바이너리에는 링크하지 않는다. |

07에 있는 도구 핀은 검증 스냅숏을 인용한다.
표의 버전은 2026-12-14 기준 `go.mod`의 요구 버전과 같다. go-tuf의 전이 모듈(sigstore/protobuf-specs, genproto api, youmark/pkcs8, go-securesystemslib, cenkalti/backoff/v5)은 `DEPENDENCIES.md`에 적고 버전은 `go.mod`를 따른다. go-containerregistry는 위 표의 직접 모듈이기도 하다. [모듈 핀 검사](blueprint/verification/check-module-pins.sh)는 `tools/versions.lock`의 `module` 행을 `go.mod`의 요구 버전과 비교한다. 현재 구현 저장소의 CI는 이 검사를 실행하지 않는다. 2026-12-14 기준 `module` 행의 sigstore v1.11.3·x/mod v0.42.0은 `go.mod`의 v1.11.4·v0.44.0보다 낮다. 모듈 갱신 PR은 Dependabot이 매주 연다.
goose는 배포 바이너리에서 라이브러리로 링크하지 않고 설치/CI에 별도 라이선스 확인된 고정 도구로 사용한다.
BuildKit은 독립 빌더의 rootless buildkitd/buildctl 고정 argv를 쓰고, §7의 범위별 `--root`를 적용한다. M0는 UID/GID 1000:1000, 소켓 부재·네트워크 차단·OCI 내보내기를 관측했다. 알파의 buildkitd 이미지 pull과 `RUN`은 모두 빌드 전용 송신 경로를 탄다. 첫째 층은 빌드 네트워크 네임스페이스의 기본 거부 필터다. 관리 주소·CP·노드 수신기·메타데이터·사설·링크 로컬 차단을 허용보다 먼저 평가한다. 공개 송신과 별도 승인한 사설 레지스트리의 제한된 주소·포트만 연다.
둘째 층은 빌드 전용 네트워크가 빌더 VM 호스트에 연결되는 호스트 측 인터페이스의 금지 대역 필터다. 호스트 관리자가 별도 규칙을 유지하고 로컬 전달과 외부 전달이 갈라지기 전에 검사한다. rootless 네트워크의 주소 변환을 거친 pull과 `RUN` 모두 이 지점을 지나게 하고 나머지 경로는 닫는다. 한 층을 잃어도 다른 층이 금지 목적지를 차단한다.
빌드 직전과 실행 중 엔진·방화벽 재적재 이벤트 및 30초마다 두 층을 확인한다. 유휴 점검은 5분이다. 한 층이라도 확인할 수 없거나 기대와 다르면 새 빌드를 보류하고 진행 중 빌드를 취소해 송신을 끊는다. 취소는 사용자 빌드 실패 집계에서 제외하고 두 층 재검증 뒤 재개한다. `--network=none`·`force-network-mode=none`은 Later의 비신뢰 빌드 격리에 둔다. IR-4 A와 RC는 실제 pull·`RUN` 각각에 한 층씩 규칙 교체·플러시·정책 변경·표/체인 삭제를 주입해 금지 수신기 도달 0, 취소와 정상 재개를 확인한다. (D-019)
알림은 확인을 앞당기는 신호이고, 진행 중 빌드는 그 확인이 실패할 때만 취소한다. 알림 원천은 Docker 이벤트(`network`·`daemon` 사건), nf_tables 넷링크 규칙 변경, firewalld가 있으면 D-Bus `Reloaded`다. 구독이 끊기면 다시 구독하고 확인을 통과할 때까지 보류하며 진행 중 빌드를 취소한다. 빌더 에이전트는 systemd가 다시 띄우고, 기동할 때마다 보류로 시작해 이전 실행이 남긴 빌드 세션을 지운 뒤 두 층 확인을 통과해야 빌드를 받는다. 보류 중에 받은 빌드는 `Rejected`·`E-RUN-002`, 확인 실패로 취소한 빌드와 재기동으로 끊긴 빌드는 `Completed`·`E-RUN-002`다. worker는 이를 사용자 빌드 실패로 세지 않고 5분 뒤 다시 보낸다. 빌더 호스트의 여유 공간이 빌드 하나의 최대 사용량(출력 상한과 그 범위의 캐시 예산의 합)보다 적으면 새 빌드를 시작 전에 `Rejected`·`E-RUN-002`로 거부하고 진행 중 빌드는 취소하지 않는다. 빌더 보류를 서버 조건으로 보이게 하는 일(관측 필드, 02 A.7·A.11 등록)은 v1 뒤 후속이다. (D-019 해석)
Cloudflare REST와 Tailscale OAuth/키 API는 D-022의 제한 HTTP 어댑터를 쓴다.
`cloudflare-go/v7@v7.15.0`·Tailscale 관리 SDK `v2.12.0`는 외부 API 참고 핀이다. CP의 `tsnet` 내장은 제외한다. (D-022, 기술 검증 §12)

| 도구 또는 참조 구성 | 고정 버전과 용도 | 지원 근거 |
|---|---|---|
| OpenAPI 생성·비교 | OpenAPI 3.1.0 + oapi-codegen v2.9.0, oasdiff v1.41.0, Redocly CLI v2.87.0(계약 검사). | M0 B에서 strict 서버·클라이언트 왕복과 스트리밍 통과. ogen v1.27.0과 OpenAPI 3.0.3 투영은 비교 후 기각. |
| Proto 생성 | Buf v1.75.0, protoc-gen-go v1.36.12, protoc-gen-connect-go v1.21.1. | 상위 핀은 review/07, 실제 조합은 §9 검증. |
| DB | sqlc v1.31.1(`pgx/v5`), goose v3.30.2, PostgreSQL 주 버전 18. 번들 `docker.io/library/postgres:18.7@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328`(Debian). | M0 A DDL·River 적합성. 외부 DSN 주 버전 18. |
| 검사 | golangci-lint v2.15.0(내장 dupl·gocognit), go-arch-lint v1.19.3, staticcheck 모듈 v0.8.2, govulncheck v1.10.0. | 상위 핀은 review/07, 실제 조합은 §9 검증. |
| 공급망 | Cosign v3.1.6, Syft v1.57.2, TUF/서명·SLSA 증거(동일 digest). | 상위 핀은 review/07, 실제 조합은 §9 검증. |
| Gateway·클러스터 | Traefik v3.8.0/Helm 43.0.0, Gateway API Standard v1.7.0, k3s v1.37.2+k3s1. Kubernetes 하한 1.30(VAP v1). | M0 자체 검증 k3s는 하한을 충족한다. 호스트 Gateway API v1.6.3 호환 관측. Tier 2는 출시 때 업스트림이 유지하는 마이너만 올린다(D-015). |
| 노드·공급자 | Docker Engine/DinD 29.10.1, buildkitd/buildctl v0.35.1-rootless(내장 RootlessKit 3.2.0), cloudflared 2026.11.2, tailscale v1.106.3. | M0 C DinD·rootless 빌드 실증. 공급자 실계정 게이트는 §12. |
| cert-manager | 운영자 제공 v1.21.3, 시험용 `cmctl v2.6.2`. | 공식 Kubernetes 1.33~1.36. k3s 1.37.2는 M0 자체 검증 통과, 매 K RC 발급·강제 갱신·HTTPS 재실행. |
| ACME 시험 | Pebble v2.10.3, `pebble-challtestsrv` 2.10.3. | IR-5 B의 Docker 에지 HTTP-01 발급·갱신·실패 시험. `pebble-challtestsrv`는 격리된 시험 DNS 응답을 제어한다. |

M0 실증 이미지와 IR-5 B ACME 시험 이미지의 digest를 `tools/versions.lock`에 고정한다. 표의 해시는 `sha256:`이다. M0 C BOM

| 이미지 | OCI 인덱스 SHA-256 | linux/amd64 매니페스트 SHA-256 |
|---|---|---|
| `docker.io/library/traefik:v3.8.0` | `00c9734983e74ae35a1fc18eaee9e9da13f3dde95c4e45b3b8c3b60e0dbd2d17` | `2e288bd466b23d4c62a76c89ddddb2965798b7a3f925aaa4400982b5028e7f92` |
| `docker.io/library/busybox:1.37.0` | `a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec` | `66a6306db78bf2dbf3487f293aa8d6990d8e506fdffab9cc43fe422becf886e4` |
| `docker.io/library/docker:29.10.1-dind` | `788c403e819858c41171119a6fa32ac79431d3ea5b50596a9712a5a7db5a1679` | `d367ae4192b30dd0559d1d21cfe7a9465c5b03344960eb51cdfcb5479e765d79` |
| `docker.io/moby/buildkit:v0.35.1-rootless` | `7d02292556e66feea6d2d89b7ec143503b57e4f59a4efc6b7ece8547e4d3e5be` | `6f24907d444607e49a0049e4a117c76b6daf928e528248c5e43fa2db74bc8624` |
| `docker.io/rancher/k3s:v1.37.2-k3s1` | `21ea6e0fac4e3930c2ce8aa40ddd41a8b18cb3e9a0222c030dc005e7e88c4332` | `bc340b84540f351ae23a1cef63b93d05bab20e12318d8186d60ce127c10d2124` |
| `quay.io/jetstack/cert-manager-controller:v1.21.3` | `9f4f96a33c7774cef24466fcd85031997531a03a8d117f151126baa8d1290dcc` | `9b262e9493ab3e0daebc2c9cfbddc6df68b9ac91afc036a759584f3d49d607e5` |
| `quay.io/jetstack/cert-manager-webhook:v1.21.3` | `055ac8e9de6a0ba6763794838fe38944acc650f68ebe1b01dd8be079e580f458` | `fc2845cc042ab57c8b98c5ff62462d50dcd5d8d3302f9e6875cd05042ce1020b` |
| `quay.io/jetstack/cert-manager-cainjector:v1.21.3` | `083d0e906f8eb44e255fe4ff817ae54e49f9ed82e22f1011bb4e9e4f4b8a641f` | `165691f631d61931a27e4fbbb82bbed8205431d0446b3c14d170081aeff75f0a` |
| `quay.io/jetstack/cert-manager-startupapicheck:v1.21.3` | `1c519d4afca1413d1e4ccd78bdc756184418ab55a34569a3b3de39d32f9974e1` | `6b9e17adc075c80c0c5cb1f901654f0efa4c5d4b1a8b369985ac67f5bbb0b8d2` |
| `ghcr.io/letsencrypt/pebble:2.10.3` | `0c81f05db371f436c97fb894bd6d2ab8fc9c8e2ce40f8bef8a8e15941bcd75ef` | `b436c398c723ca209129218e907a3c3fdcaeab71bc42e5bdef819645ad94ac37` |
| `ghcr.io/letsencrypt/pebble-challtestsrv:2.10.3` | `0152c8cb506e2ecba2900ed47d23932e27e3e6575a7d2c8ef93c7719ee3dea4c` | `c390a96cc878a7d5bf5e27aaf99af532c46c4b38416d72f7219ab9ded51bb79f` |

2026-12-03 KST에 Pebble 최신 안정 릴리스 `v2.10.3`을 확인했다. 두 이미지의 OCI 인덱스와 `linux/amd64` 매니페스트는 공식 GHCR 패키지와 `docker buildx imagetools inspect` 결과를 대조했다. [Pebble 릴리스](https://github.com/letsencrypt/pebble/releases/tag/v2.10.3) · [Pebble 이미지](https://github.com/letsencrypt/pebble/pkgs/container/pebble/1540071955?tag=2.10.3) · [pebble-challtestsrv 이미지](https://github.com/letsencrypt/pebble/pkgs/container/pebble-challtestsrv/1540072335?tag=2.10.3)

| 설치 아티팩트 | OCI manifest SHA-256 | 다운로드 파일 SHA-256 |
|---|---|---|
| Traefik Helm 43.0.0 | `304dd81e4a9b6a942ad64ea0171579f4caff61d93cf91a722a248291777be8d7` | `fe6468c289d9128b5d68c587d337630f04c28a8c0e4ad466add1134f91d21ba5` |
| cert-manager Helm v1.21.3 | `e482675aec32862d323a9218293ff7de81192337998615e4378c56498473f240` | `9ec67938b2981d8b333af61b3fcf53e26b4f6f5deb7ccda3de4ea116bb373a17` |
| Gateway API v1.7.0 Standard YAML | 해당 없음 | `4e2602c4cbe1afbc394d86f4ac6522e1a5263b01133bba1e40a6d1a549e753a1` |
| cert-manager v1.21.3 설치 YAML, BOM 대조용 | 해당 없음 | `c04a51295adda2b1a775146751f973e787190778c7f35180861d9678876e5c74` |

배포 코드에 GPL·AGPL·LGPL·SSPL·BSL·SUL·Commons Clause류, River Pro·Atlas MSA를 포함하지 않는다.
개발 전용 golangci-lint/depguard는 배포 링크·세트와 분리하는 고정 바이너리로 쓸 수 있다.
Huma·구 `github.com/docker/docker`·엔진 구현 `moby/v2`·구 Tailscale 관리 클라이언트·CertMagic/libdns의 별도 에지 스택은 이 청사진의 알파 추가 목록에 없다.
Compose·WebAuthn 구현은 각각 v0.3 후속 계약에서 고정한다.
알파는 ASCII 호스트만 받으므로 `golang.org/x/net/idna` 직접 도입은 유니코드 입력을 여는 후속 계약에서 다룬다.
도구 소스와 실행 파일은 릴리스 SBOM의 링크/포함 판정에서 별도 도구 BOM으로 추적한다. (D-022·D-045)

## 12. MCP 카탈로그와 외부 공급자 계약

### 12.1 생성 카탈로그와 정책 연결

알파 `codename mcp serve`는 Go SDK v1.9.0의 `mcp.StdioTransport`으로 MCP 2026-07-28을 협상한다. `ServeStdio(ctx context.Context, spec io.Reader, api *openapi.ClientWithResponses, toolsets []string) error`에서 OpenAPI와 생성 클라이언트를 조립한다. 입력 프레임에 상한을 두고 stdout에는 JSON-RPC만 쓴다. M0 B

1. `tools/parity`는 OpenAPI의 모든 `operationId`, `x-stability`, `x-codename-cli`, `x-codename-mcp`, `x-codename-risk`를 읽는다.
   `x-codename-feature-ids`는 각 Operation Object의 통합 PRD 기능 ID 배열이다. 생성 작업표에 각 ID를 기록하고 PRD·출시 여정과 대조해 작업 또는 기능의 연결 누락을 차단한다.
2. `exposure=tool`인 작업의 이름은 `[a-z0-9_]{1,64}`로 제한하고 1:1로 등록한다.
   `excluded`에는 권한·로컬·공급자·전송 경계의 사유가 있어야 한다.
   `toolset`은 `read`, `deploy`, `config`, `routes`, `servers`, `backups`로 초기 카탈로그를 제한한다.
3. `inputSchema`는 `additionalProperties: false`로 생성한다. 경로·쿼리·`If-Match`·`Idempotency-Key`는 OpenAPI의 철자 그대로 최상위에 놓고, 요청 본문은 `body` 아래 같은 OpenAPI 스키마를 사용한다. 같은 이름이 두 위치에 생기면 생성을 실패시킨다. 제외 표의 사유와 요청 본문 스키마·필수 필드·경로/쿼리/헤더 이름의 일치 여부를 `tools/parity`가 검사한다.
4. MCP 도구의 정상 결과는 동일 OpenAPI JSON 스키마를 `structuredContent`로 반환한다.
   업무 거부는 Problem과 대응 오류 플래그, 전송 이상은 MCP 프로토콜 오류로 응답한다.
   같은 작업에서 공개 CLI JSON의 동일 JSON 필드를 검사한다.
5. `readOnlyHint`는 기본 위험 `read`, `destructiveHint`는 동작이 파괴/위험 상승할 수 있는 경우에 대해 보수적으로 생성한다.
   `plan_apply`는 동적 위험을 상속하며 파괴형 계획의 적용도 처리하므로 `destructiveHint=true`다.
   서버는 주석이나 클라이언트의 자기 확인을 인가 근거로 사용하지 않는다.
6. 기본 toolset은 read + deploy다. AI 토큰의 기본 위험은 read다.
   계획 조회·적용은 원 작업의 스코프 및 toolset 위임을 재검사한다.
   `secrets:write-value`는 명시 위임을 받은 토큰에만 등록한다.
7. 모든 적용·검증의 요청은 생성 클라이언트를 거친다.
   `plan_apply`가 다른 업무 API나 Git·Cloudflare 등의 클라이언트를 직접 호출할 수 없게 한다.
   토큰·승인·step-up·설치/복구·exec·시크릿 값 읽기는 해당 권한 경계를 적용한다. (D-046)

| MCP 입력 제외 | 적용과 이유 |
|---|---|
| 서버 파생 `scope`·주체·위험도 | 자격과 대상에 따라 서버가 결정한다. 업무 경로와 쿼리의 기존 식별자는 유지한다. |
| 사람 전용 헤더(`Codename-Step-Up`, `Codename-Confirmation` 등) | 사람이 별도 채널과 새 MFA로 확인한다. |
| `applyChangePlan`의 `body.approvalRef` | 도구가 사람의 증거를 선택하거나 전달할 수 없다. 서버가 자격과 계획에 이미 결속한 증거를 검증한다. |
| 로그의 `follow` | MCP는 상한 있는 JSON 조회만 수행한다. |

로그는 MCP에서 JSON 투영만 허용한다.
기본 100개/최근 15분, 최대 200개/요청한 권한 허용 시간으로 제한한다.
비신뢰 텍스트 합이 기본 16 KiB, 설정 최대 64 KiB다.
오염 가능 필드는 `untrusted: true`, 정규 `source`, `text`, `truncated`의 블록으로 감싸고 작게 유지한다.
ANSI·제어문자 제거와 카나리/시크릿 마스킹 뒤 UTF-8 경계에서 잘라낸다.
잘린 결과에는 커서를 남기되 조회 권한을 넓히지 않는다.
이 블록은 길이·권한을 그대로 둔 CLI JSON 조회와 구조를 대조한다.
NDJSON은 같은 레코드 구성 요소와 런타임 제한을 쓰되 이어 읽기를 위한 `gap`, `progress`, `heartbeat`, `end`가 있다. (D-046, F-MCP-002·006)

stdio 런타임의 검증 실패·알 수 없는 도구명·전송 끊김은 로컬에서 비신뢰 값을 정제해 별도 진단한다.
CP에 실제 전달된 요청의 업무 감사만 CP가 신뢰한 `operationId`·세션·토큰 ID·계획 ID·입력 digest·호출 결과에 맵핑한다.
클라이언트가 붙인 도구 식별자는 서버의 정적 매핑으로 유도하거나 비신뢰 진단으로만 기록한다.
로컬 진단과 서버 사건은 별도 상관 ID로 대조하고 시크릿 원문·미식별 입력을 저장하지 않는다.
보호 환경의 안전 분류는 최근 정상 및 현재 동일한 자격·데이터 경계를 확인하며 scale-to-zero나 외부 전송 능력이 달라지는 변경은 위험을 올린다.
같은 브랜치의 새 코드라도 시크릿·비공개 데이터 접근과 송신을 실질적으로 새로 결합하는 경우 RT-001 후속 정책을 적용한다. (D-046, QA2-013, RT-001·010)

원격 MCP는 v0.7 작업이다.
후속 `Streamable HTTP`는 관리 Origin의 OAuth 2.1 대상과 PKCE를 검증하고, 검증된 주체·대상·toolset을 같은 api 프로세스의 메모리 컨텍스트로 넘긴다.
원격 bearer를 REST로 그대로 통과시키지 않고 별도 위임 자격증명을 발급하지 않는다.
내부 위임에서 역할·toolset·인수·시크릿 권한을 늘릴 수 없도록 v0.7 계약과 시험에서 확정한다. (D-046, DR-02-03·05-04)

생성기는 v0.1 작업의 기능 ID·인가·CLI/MCP·제외 사유·최초 버전을 02 A.9.1 행과 양방향 대조한다. 후속 버전은 최초 버전 토큰·기능 ID 존재·v0.1 중복 0의 형식을 검사하고, 작업 짝은 해당 버전의 계약 동결 회차부터 검증한다. 웹 열은 v0.2까지 형식만 확인한다. 입출력과 오류 정본은 OpenAPI 요청·응답 스키마와 02 A.9.3이다. v0.1 양방향 대조는 IR-0 게이트이며 고정 토큰·후속 형식 검사와 CT-GEN-01 실행 인수는 IR-2 종료까지 확정한다. (D-061)
초안 이름은 02 등록 후 공개한다. `Codename-Step-Up`·`Codename-Confirmation` 및 현재 청사진의 등록 작업은 02 부록 A의 명칭을 따른다.
v0.1 일괄 승인·Held 해제는 §5.3의 사람 전용 정책 및 MCP 제외 사유와 대조한다. `Codename-Step-Up`과 사람 확인 자격은 도구 스키마에서 제외한다.
읽기 등급의 등록 도구는 업무별 묶음과 기본 `read`에 함께 속한다. 활성 묶음 중 하나와 일치하면 도구를 한 번만 등록하고, 토큰·스코프·데이터 한도는 도구별로 적용한다. 알파의 실제 소속은 §5.3에서 대조한다. 후속 버전의 읽기 도구도 기본·선택 묶음 양쪽의 이름 집합과 중복 등록 0건을 검사한다(QA9-003, 부록 D). (D-046 해석)
`plan_show`는 기본 `read`와 계획의 원래 묶음에서 볼 수 있다. `plan_apply`는 계획의 쓰기 묶음에 위임된 경우만 실행한다.

템플릿 인덱스(v0.4)는 OCI artifact type `application/vnd.codename.template-index.v1+json`을 사용한다.
신뢰 신원은 §8.3의 릴리스 신원 `https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main`, issuer `https://token.actions.githubusercontent.com`의 정확 일치다. 릴리스 워크플로는 태그에서 실행하지 않으므로 태그 ref 신원은 쓰지 않는다(D-058 보강 2026-12-05, 원장 검증 V2).
첫 공개 전 D-001 치환표를 적용한다. 검증한 릴리스 digest와 단조 버전·만료·철회 확인을 함께 수행한다.
하루 1회 이상 갱신하고 철회 24시간 안 전파를 검증한다. (사용자 확인 필요: D-039)

### 12.2 Cloudflare Tunnel과 DNS

수동 DNS 호스트의 첫 결속에서만 TXT 소유 증명을 요구한다. 이름은 `_codename-verify.<정규 호스트>`이며 전체가 253바이트를 넘으면 `E-REQ-006`이다. 값은 조직 정보나 접두사를 붙이지 않은 128비트 이상 무작위 대문자 base32 토큰이다. 개별 TXT 레코드의 문자열 조각을 이은 값이 정확히 일치해야 하며 같은 이름의 다른 TXT 레코드는 무시한다. 권한 이름 서버와 공용 리졸버 양쪽에서 일치하지 않으면 `E-ROUTE-002`다. 관리 DNS의 소유 증명은 승인한 계정의 해당 존 관리 권한으로 확인한다.

대기 토큰은 7일 동안 유효하며 같은 조직·호스트에는 살아 있는 값을 다시 준다. `ChangePlanStatus.ownershipChallenge`와 같은 조직의 첫 결속 대기 `RouteStatus.ownershipChallenge`에 `txtName`·`txtValue`·`expiresAt`을 표시한다. 첫 결속 apply는 두 DNS 관측의 토큰과 DB의 현재 토큰·만료를 비교하고, 성공한 예약 거래에서 대기 값을 소비한다. 다른 조직이 이미 결속한 호스트와 관리·예약 이름은 `E-ROUTE-001`이다. 결속된 예약은 해제까지 유효하다. 알파는 주기적으로 소유 증명을 다시 요구하지 않고 운영자는 결속 뒤 TXT를 지울 수 있다.

- Cloudflare adapter는 `TunnelProvider`와 `DNSProvider`를 제공한다.
  필요한 권한은 승인 계정·존·공개 경로·DNS 모드로 계산한다. `tunnel` + `manual`은 터널 권한만으로 공개 검증하고 DNS 쓰기는 0건이다. `managed`는 승인 존의 DNS 쓰기 권한을 확인한다.
  확인된 과다 권한은 표시하며, 어댑터는 관리자가 승인한 계정·존에서만 요청한다.
- 터널은 Docker 그룹당 하나다.
  원하는 원격 터널 ID·계정·소유를 확인하고 정규 호스트의 원본 경로를 순서대로 적용한다.
  ingress 규칙의 마지막은 catch-all 404이고 관리 API·gateway가 원본이 되지 않도록 막는다.
- 커넥터는 에지 노드에만 배치한다.
  고정 digest·읽기 전용 루트·비root·host network 없음·커넥터 token 파일을 적용한다.
  에지 Traefik까지는 해당 노드의 내부 네트워크에서 연결한다.
- 보기에서 TLS 실제 종단·인증서 소유와 에지의 ACME 유무를 제공한다.
  `edge`는 에지 ACME, Cloudflare proxy 앞의 `edge`는 Full(strict)와 에지 ACME, `tunnel`은 Cloudflare 종단과 에지 ACME 미사용이다.
  Tailscale 관리 Serve는 노드의 `*.ts.net`이다. 후속 `external`은 외부 운영자의 신뢰 프록시와 TLS 계약을 따른다. (D-014·D-047)
- 관리 DNS는 edge A/AAAA, 터널 proxy CNAME을 타깃으로 쓴다. K 연결기는 승인된 Gateway의 `status.addresses`(v0.3 Ingress의 `status.loadBalancer.ingress`)를 읽어 객체 이름·UID·세대·공인 IP를 `RouteAddressEvidence`에 넣고 노드 관찰과 함께 서명한다. API는 검증한 초기 주소를 계획에 표시하고 apply에서 `routes.approved_origin_addresses`로 기록한다. 응답은 `Route.status.dnsRecords[].approvedOriginAddress`로 투영한다.
  worker와 signer는 최신 노드 서명·객체 범위·승인 주소를 대조한다. 호스트 이름만 있거나 사설·CGNAT·링크 로컬이면 관리 쓰기를 거부하고 `manual`을 안내한다. 현재 값이 다르면 쓰기 보류·경고를 기록하고 새 계획을 적용한 뒤 바꾼다. (D-047 10항)
  `codename:<설치 ID 앞 8자>:<라우트 ID>` comment·remote ID·존·호스트·예상 값을 함께 확인한다.
  표식이 없거나 다른 소유면 변경하지 않고 충돌을 반환한다.
  A/AAAA와 프록시 CNAME처럼 타입이 바뀌는 교체는 `ReplaceOwned`에서 Cloudflare `POST /zones/{zone_id}/dns_records/batch` 한 요청으로 기존 소유 레코드 삭제와 같은 소유 표식의 새 레코드 생성을 묶는다.
- 공급자 API의 원본 레코드·소유 확인과 권위 DNS·공용 리졸버·TLS/HTTP probe를 별개 결과로 저장한다.
  프록시된 CNAME은 공용 답이 원본 CNAME과 같다는 전제를 사용하지 않는다.
  전파 대기에는 최신 조회 조건·시간 상한·시도 기록을 두고 활성 여부를 실제 호스트·인증서·백엔드 응답으로 판정한다.
- 의도한 철거는 §4.4의 승인 Operation에 결속한다. 앱·라우트 삭제와 `managed → manual` 또는 계정 전환에서 기존 소유 레코드를 회수한 뒤 API가 거래를 마무리한다. 수동 모드 완료 뒤 DNS 쓰기는 0건이다. 터널 삭제는 소유 라우트·DNS와 커넥터 정리 확인 뒤 원격 터널을 제거한다.
  부분 성공·429·DNS 캐시 미수렴·실패는 재시도와 전파 지연을 분리해 표시한다.
  터널 일시 장애에는 이전 정상 경로와 원하는 레코드를 보존한다.
  없어졌다고 확인된 제품 소유 터널 레코드의 정리와 1016 관측을 검증한다. (D-047, QA2-011)
- 토큰 회전은 공급자에서 이전 버전으로 신규 연결이 불가해지는 시점을 관측한다.
  기존 연결 잔존 여부와 새 커넥터의 공개 관측을 각자 완료 요건에 넣는다.
  침해로 회전하는 경로는 예전 연결 종료를 확인하고, 무중단을 보장할 수 없는 단일 커넥터의 영향은 계획에 표시한다. (QA2-010, [Cloudflare 토큰 회전](https://developers.cloudflare.com/tunnel/reference/tunnel-tokens/#rotate-a-token))

§4.4에서 승인한 Docker 노출 전환은 아래 단계를 거친다.

1. 에지→터널은 호스트 ingress를 추가하고 등록 커넥터의 연결과 커넥터 망에서의 Host 탐침을 확인한다. 해당 터널 경로에서 지원하지 않는 2단계 이름은 계획에서 거부한다. 터널→에지는 기존 터널이 HTTP-01 챌린지를 에지로 전달하는 동안 에지 인증서를 먼저 발급한다. 공인 에지 주소의 SNI·Host 탐침까지 준비되어야 진행한다. 준비 실패는 `E-ROUTE-002`이며 새 경로만 정리한다. 준비 단계의 DNS 쓰기는 0건이다.
2. 관리 DNS는 같은 계정·존에서 이전 소유 레코드와 새 레코드를 한 batch로 교체한다. 전파 중에는 두 경로를 유지한다. D-053 5항의 관리값 재조회·권한 서버·공용 리졸버·프록시 CNAME HTTPS와 외부 앱 응답을 10분 안에 검증한다. 수동 DNS는 사용자에게 이전→새 값을 알려 주고 준비 완료부터 최대 24시간 관측한다. PostgreSQL 거래나 worker 리스를 대기 내내 잡지 않는다. 수동 모드의 공급자 DNS 쓰기는 0건이다.
3. 성공을 확인한 뒤 이전 레코드의 TTL만큼 두 경로를 유지한다(프록시 레코드 300초). 에지→터널은 이전 에지 HTTPS 라우터·ACME 갱신을, 터널→에지는 이전 터널 규칙을 걷고 API가 마무리한다. 교체 결과가 불명확하면 재조회한다. 관리 검증 실패 시 같은 batch로 이전 레코드를 복원하고 관측한 뒤 새 경로만 걷는다. 결과나 복원을 확인할 수 없으면 두 경로를 유지한 채 `Held`에 둔다. 수동 모드 취소·만료 시에는 이전 경로가 현재 유효함을 확인한 뒤 새 경로를 정리한다.

승인된 worker 단계의 `WithProviderCredential`가 계정·존·tailnet·태그를 검증한다. 제한 HTTP는 요청 10초, 응답 1 MiB다. 같은 호스트를 포함한 모든 3xx는 따라가지 않고 `E-PROVIDER-002`로 분류한다. `Location`은 오류·로그에 남기지 않고 상태·Retry-After·결과 불명만 정제한다.
Cloudflare DNS는 `name.exact`로 찾는다. 터널 ingress 적용은 계정·원격 ID·구성 버전·허용 호스트를 결속해 `config.ingress` 전체를 교체한다. 연결은 전용 connections API로 관측하고, 고유 이름만으로 원격 ID의 소유를 확정하지 않는다. M0 B

시간 기준은 커넥터 감시 5분, DNS 전파 10분이다.
감시는 등록 에지와 공급자 `client_id`·`origin_ip`를 대조하고 낯선 연결을 경보한다.
DNS는 `Pending → Written → Propagating → Verified | Failed | Orphaned`다.
429/5xx는 최초 포함 5회 이내, 1·2·4·8초 full jitter와 Retry-After 하한을 적용한다. 쓰기 응답 손실은 값과 소유권 재조회 후 판정하며 다른 경로로 대체하지 않는다.
정상 회전은 새 토큰·재시작·예상 연결 수 확인 후 이전 연결 정리다.
`tunnel rotate --compromised`는 서비스 영향 확인 → 토큰 교체 → 기존 연결 전체 종료 → 재배포 → 낯선 연결 0 확인이다.
전용 존을 권하고 MX 존재를 경고한다. 다단계 호스트의 충분한 인증서 증거가 없으면 계획을 거부한다. (D-053)

### 12.3 Tailnet 관리·사설 Git/CI와 모의 계약

`TailnetProvider`는 worker의 OAuth 클라이언트로 최소 `auth_keys` 범위를 확인한다.
승인한 `tag:codename-server`로 1회용·사전 승인·10분 키를 발급하고 대상 작업·노드에만 결속한다.
키는 승인한 등록 단위의 한 번 쓰는 입력 경로로만 전달한다.
일회 키 생성과 노드 CA 등록은 별도 자격이다.
CP의 `tag:codename-cp` 관리 가입 및 Serve는 호스트 `tailscaled`로 동작한다.
사용자 tailnet 정책을 직접 수정하지 않는다. (D-047)

권장 ACL은 운영자 → 관리 Origin/Tailscale Serve, 노드 → CP 운영·등록 두 포트, 같은 그룹에 승인한 데이터 플레인 포트만 허용한다.
워크로드에서 관리 주소, 임의 tailnet 주소, 공급자 자격 경계로 가는 송신은 런타임 필터와 네트워크 정책에서 기본 거부한다.
관리자 및 노드 태그의 지나치게 넓은 권한은 인벤토리·제한 도달성 증거로 보고하고 보안 정책에 따라 활성화를 보류한다.
수동 BYO에서도 앱/게이트웨이 도달을 따로 확인한다.
Personal 무료 조건은 D-047의 2026-12-03 확인 값을 설치에서 표시한다. (D-013·D-047, RT-003)

Docker 네트워크의 컨테이너→tailnet 송신은 tailnet 인터페이스 및 `100.64.0.0/10`·`fd7a:115c:a1e0::/48`에서 기본 거부한다.
같은 그룹의 승인된 피어·포트만 예외로 둔다. 엔진 재시작·네트워크 생성·방화벽 재적재 또는 5분마다 확인한다.
자동 가입 전 호스트 격리를 적용하고 승인 피어·포트의 호스트 허용 목록 설치와 자체 검증을 편입 조건으로 둔다. 편입 후 임시 격리를 풀 때도 호스트에 이 목록을 유지한다. 실패·중단이면 로그아웃하고 미완료 피어를 표시한다. 허용된 경우 공급자 장치를 삭제하고 삭제·접근 해제를 확인한다. 규칙 미충족 시 `IsolationDegraded` 및 경보, 새 배포 차단과 기존 워크로드 fail-static을 적용한다. (D-052 9·10·12항)
서버/CP 가입 점검은 노드가 토큰 불필요한 단기 탐침 포트를 열고 CP가 최소 권한 정책에서 차단돼야 할 포트의 도달 여부를 확인한다.
도달하면 설치·가입을 거부한다. `--accept-open-tailnet` 승인 시 감사 및 지속 상태 표시를 적용한다. (D-052)

사설 Git 기본은 worker의 ETag 조건부 폴링 60초다. public은 웹훅과 누락 보정 폴링을 쓴다.
api의 public 전용 리스너는 훅 ID를 조회하고 제한된 원문·서명 헤더·전달 ID를 INSERT한다.
소스 조회(`getSource`·`listSource`)는 웹훅 리스너가 켜진 설치에서만 읽기 전용 `webhookPath`(`/api/v1/hooks/github/<훅 ID>`)를 싣는다. 훅 ID는 소스 UID와 같고 비밀이 아니다. 웹훅 시크릿은 값·버전 ID 모두 응답·CLI·MCP·로그에 내지 않는다. 절대 URL은 운영자가 정한 public 웹훅 입구 origin에 이 경로를 붙인 것이다(D-051 해석).
라우터는 생성 헤더·응답 계약을 쓰고 본문은 JSON 디코딩에 앞서 원시 바이트로 보존한다.
202는 원문 프레임의 내구 접수를 뜻한다. 서명은 본문을 덮고 시각은 담지 않으므로 수신 시간 창을 거부 조건에 쓰지 않는다. worker만 비밀을 복호화하고 HMAC·등록 저장소·브랜치를 대조한다.
검증 후 훅별 본문 digest와 전달 ID를 7일 동안 중복 제거에 쓴다. 같은 ID·같은 본문과 다른 ID·같은 본문은 기존 사건이며, 같은 ID·다른 본문은 거부한다. 원시 프레임의 중복과 검증 사건의 유일성을 분리하여 검증되지 않은 제출이 정당한 사건을 선점하지 못하게 한다.
웹훅과 폴링 worker는 같은 역할 IPC로 API에 펜스 발급을 요청한다. API는 승인 소스·참조·정책을 재검사하고 조직 거래에서 `(org_id, source_id, source_ref)`의 `trigger_observation_heads`를 만들거나 잠근다. 첫 관측 전에는 SHA·전이 번호·ETag가 비어 있다. 동시에 처음 만들 때는 유일키를 기준으로 한 행을 얻는다.
1. `IssueTriggerLookup`은 해당 키에 유효한 펜스가 있으면 `lookup_pending`을 기록하고 조회를 배정하지 않는다. 없거나 만료됐으면 `lookup_fence_no`를 1 올리고 DB 시각으로 30초 만료를 설정한다. 인수한 조회가 대기 신호까지 소비한다. API가 돌려준 마지막 접수 ETag로 worker가 공급자를 조건부 조회하며 호출 기한은 20초다.
2. `AcceptTriggerLookup`은 키·펜스 번호·관측 결과를 받고, API가 승인 문맥을 재검사한 뒤 같은 행을 잠근다. 현재 번호와 일치하고 접수 시점에 만료되지 않았을 때만 SHA·ETag를 처리한다. 만료됐거나 지나간 결과는 head·전이·ETag를 바꾸지 않는다. 304는 펜스 발급 시 넘긴 마지막 접수 ETag의 관측과 같다. 같은 SHA는 전이를 만들지 않고 접수한 ETag만 갱신할 수 있다.
3. 첫 SHA는 전이 1이다. SHA가 바뀌면 `transition_no`를 1 올리고 새 전이·head·ETag·대상별 Operation을 같은 거래에서 기록한다. 펜스를 풀 때 재조회 표시가 켜져 있으면 같은 거래에서 다음 조회 신호 하나를 내구 접수한다. 신호는 다음 펜스가 소비하며, 이미 다른 조회가 인수했으면 중복 실행하지 않는다.

`trigger_observations`의 멱등 키는 `(org_id, source_id, source_ref, transition_no)`이며 같은 전이의 대상별 Operation은 한 번 접수한다. head는 해당 불변 전이를 복합 FK로 참조하고 `head_sha`도 그 전이와 같은 값으로 쓴다. 두 표는 조직 RLS·FORCE를 적용한다. head 쓰기는 API만 수행하며 백업 역할은 덤프용으로 읽는다. A→B→A는 전이 세 번이다. 7일 밖의 재전달도 같은 펜스를 거쳐 확인하며 현재 head와 같으면 새 접수 0건이다.

대상 앱에 진행 중인 앱 작업(§7 «앱 작업 직렬화»)이 있으면 그 앱의 Operation은 만들지 않고 미룬다. 전이·head·멱등 키는 그대로이고 감사 `trigger.deferred`를 남긴다. 앱마다 미룬 전이는 가장 새 것 하나다. 밀려난 전이는 배포하지 않고 `trigger.superseded`로 남긴다.
`AcceptTriggerLookup`은 SHA가 같아도 그 (소스, 참조)의 미룬 앱을 다시 본다. 앱이 비었으면 미룬 전이로 현재 앱 세대의 트리거 계획·Operation을 접수한다. 미룬 뒤 그 앱에 사람·AI의 배포·롤백(보류 해제의 되돌리기 포함)이 접수됐으면 미룸을 버린다.
미룸은 `deferred_github_triggers`에 앱마다 한 행(PK `(org_id, application_id)`)으로 둔다. 열은 소스·참조·전이 번호(`source_id`·`source_ref`·`transition_no`), 관측 ID(`observation_id`), 막은 작업(`blocking_operation_id`), 미룬 시각(`deferred_at`)이다. 전이 열과 관측 ID는 같은 `trigger_observations` 행에서 한 문장으로 복사한다. 앱이나 관측 전이가 지워지면 행도 지워진다(`ON DELETE CASCADE`). 재평가는 `(org_id, source_id, source_ref)` 색인으로 찾는다. API만 읽고 INSERT·UPDATE·DELETE하며 조직 RLS(`tenant_scope`)·FORCE를 적용한다. 백업 역할은 덤프용으로 읽는다. 표는 미출시 0155에 포함한다. (D-051 해석, D-056 해석)

트리거·AI 빌드의 커밋과 출력 이미지를 확정할 때는 §4.3의 빌더 서명 증거를 적용한다.
사설 웹훅 릴레이는 Next다. public/lan은 범위 CI 토큰을 직접 사용하며, tailnet은 `tag:codename-ci` 임시 노드에서 관리 접속만 허용한다.
local은 외부 CI를 지원하지 않는 상태를 문서와 오류 카드에 표시한다. IR-4 A는 모의 폴링·웹훅·`cdn_ci_` 계약과 독립 빌더 확인을, IR-5 C는 실제 tailnet CI 허용·거부와 임시 노드 회수를 맡는다. (D-051)

| 모의 공급자 입력 | 필요한 답과 시험 |
|---|---|
| 승인한 계정/존에서 access 확인 | 읽을 권한, 필요 scope, 초과 권한·미확인 범위를 구조화한다. 미확인 필수 scope면 쓰기를 차단한다. |
| 고유 그룹 터널 생성과 ingress | 생성/선택·경로 반영·404 끝 규칙, 성공 응답 손실 후 오직 본인 터널만 재선택한다. |
| 소유 표식 다름·없음 / DNS 부분 성공 | 기존 레코드 불변, 같은 id와 comment를 다시 확인하고 허용된 재시도만 적용한다. `DELETE` 실패가 숨겨지지 않는다. |
| 인증서·권위 DNS·공용 재귀 결과 차이 | 프록시와 캐시의 차이·전파 대기·실제 앱 응답을 분리한다. |
| 회전·등록된 커넥터 중단 | 기존 신규연결 실패와 연속 기존 연결의 종료, 새 연결·앱 응답을 관측한다. |
| 429·502·timeout·잘못된 응답·3xx | 실패 분류·10초 예산·응답 크기 상한, 같은 호스트를 포함한 모든 3xx 미추종, `Location` 비기록. |
| tailnet 승인된 태그 · 잘못된 태그 | 정확한 tag, preauthorized·nonreusable·600초 이하. 오류·응답·로그에서 키를 가린다. |
| CP 탐침 결과가 같고 무관한 피어의 접근만 다른 두 tailnet 정책 | 호스트 허용 목록을 설치한 뒤 두 정책 모두 서버↔무관한 피어 접근 0건, 승인한 통신은 유지한다. |
| worker 단계가 없이 접근 / 다른 계정·공급자 | 권한 거부와 효과 0. cp/gateway와 다른 노드의 키 범위가 유지된다. |

PR은 합성 계정과 동작별 요청·응답을 교차 시험한다.
야간/RC 실계정은 운영 자격과 분리하며 허용된 작은 테스트 존/태그로 한정한다.
외부 계정 한도나 TLS/권한 동작은 해당 증거와 함께 릴리스에 기록한다. (D-035·D-047)

## 13. IR-0~IR-6 작업 분할과 게이트

IR 번호는 진행 기록의 R0~R6과 동일하다.

| 게이트 | 합격 증거 |
|---|---|
| 청사진 v1 동결 합격 시험 · D-059 9항 (가) | 실제 PostgreSQL DDL 왕복·역할별 거부/성공, 덤프 로그인의 쓰기·DDL·TRUNCATE·타 역할 전환 거부, 기본 `pg_dump` 전체 조직 덤프와 새 DB 복원의 표별 행 수 일치. OpenAPI·Buf·린트와 D-054·D-057·D-069·D-071의 정적 서명 벡터를 확인한다. |
| IR-n 제품 통합 시험 · D-059 9항 (나) | IR-1은 이관 완료 DB와 새 설치의 카탈로그 동등성(권한 포함), 실제 인가·HTTP를 검증한다. IR-2는 독립 서명과 수신함 검증 뒤 작업 전진을 검증한다. IR-5 E가 로컬 제품 경로의 덤프 역할 전환·암호화·복원·단계 재개를 실제 실행한다. |

D-059 9항의 DB 합격 증거와 서명 벡터는 동결 전에 확보한다. 실제 실행·서명 거부·수신함 커밋 증거의 적용 시점은 해당 기능을 맡는 회차다(QA10-001).
단위 하나는 작업자 한 명과 고유 worktree 하나다.
단위의 경로는 같은 라운드에서 겹치지 않는다.
점 나열로 범위를 표시한 곳은 각 정확한 파일·하위 패키지를 가리킨다.
같은 파일을 수정할 C/A/D 후속 요구는 해당 라운드의 지정 소유자에게 전달하고 계약 PR에서 먼저 합친다. (D-045, [09 §6](09-mvp-plan.md#6-구현-회차-ir-0ir-6))

모든 라운드는 §9.2의 PR CI(`ci.yml`의 `ci-ok`)를 통과하고, 해당 회차의 실환경 suite를 `integration.yml` 또는 `make test-suite`로 실행하며 독립 검증을 거친다.
이전 라운드의 검증과 다음 조각을 겹칠 때 다음 라운드는 동결된 타입·테스트 더블·정적 계약만 사용한다.
병합은 IR 순서로 한다.
공개 조건과 설계 검증은 각각 증거가 있어야 한다. (D-035·D-045)

### IR-0 · 골격·계약·게이트

09의 A~D를 작업자 두 명으로 묶는다.
계약·공통 모델(A)과 빌드·공통 모듈·하네스(B)의 파일 소유권은 분리한다.

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A 계약·타입 | `api/`, `internal/gen/{openapi,agent}/`, `internal/{model,ports,workcodec}/`, `platform/{work,secretvalue}/`, `tools/parity/`, `test/contract/` | 계약 원천 이관, 고정 생성기, 엄격 DTO·정규 입력·초기 모의 포트, 명세 파서·예제·Buf·패리티와 생성 차이 0. |
| B 공통·게이트 | `go.mod`, `go.sum`, `DEPENDENCIES.md`, `.github/`의 CI 워크플로·`actions/setup-go`·`dependabot.yml`, Make·두 lint 설정, `cmd/`, `cp/bootstrap/`, `agent/bootstrap/`, `internal/testkit/`, 나머지 `platform/`, `transport/egress` 초기 어댑터, `deploy/`, `scripts/lab/`, `tools/{versions.lock,quality}/`, `test/{fixtures,security}/` 러너 | 공통 오류·시간·ID·로그·argv·검증, 경계 부정 사례, 실환경 suite 러너와 실제 DinD·호스트 K 접근 및 정리, 역할 부팅·빌드. |

- M0 확정 증거와 청사진 v1 동결 합격을 받아 시작한다. 생성 타입, 오류·시계·ID·인가·감사·RLS 경계와 시험 러너를 고정한다.
- 검증자는 재생성·게이트 실패 주입과 세 바이너리 의존 간선을 확인한다.
- HTTP나 protobuf에 신규 기능이 생겨도 실제 업무가 연결될 회차 전에는 지원으로 노출하지 않는다.

### IR-1 · PostgreSQL·권한·REST

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A 영속 | `db/{roles.sql,database-access.sql,new-install-schemas.sql,migrations,queries,sqlc.yaml}`, `internal/gen/sql/`, `adapters/postgres/`, `test/integration/postgres/` | DDL·RLS, 각 역할의 CRUD 권한과 복합 FK, migrate Up/Down/Up, scope 누락·다른 조직·잘못된 FK·롤백/풀 재사용. IR1-A-01 회차 종료에서 이전 DB의 이관 완료 카탈로그(권한 포함)와 새 설치 카탈로그를 대조한다. |
| B 신원·정책 | `domain/{identity,policy,audit,plans}/`의 공통 계획 핵심, `test/integration/identity/`, `test/security/identity/` | 초기 관리자·암호·TOTP·복구·세션·목적 토큰·step-up, 거부·만료·회수·MFA 경쟁 입증. |
| C REST·설치 조립 | `api/openapi/`·REST 생성물, `cp/rest/`의 기반(후속 하위 경로 제외), `cp/local/bootstrap/`, `cp/bootstrap/api.go`, `test/integration/api/` | chi·엄격 핸들러, 관리·Unix 리스너, `getAccess`·`getOnboardingStatus`·공개 경고의 동등성, Origin·인가·Problem·HTTP 계약. |

- IR-0의 DTO·오류·포트에 의존한다. 조직 거래·역할·주체 검증·설치 운영 scope·보안 감사가 동결 대상이다.
- D-059 9항의 실제 로그인 시험으로 worker H1·H2·H7·H9·H15·H16, API H8·H12, gateway 읽기·수정·삭제·업무 접근·교차 조직을 거부한다. H4·H5·H6·H13·수신함 INSERT·조직 힌트 없는 유효 토큰을 성공시킨다. v1의 DDL 증거를 기준으로 삼고 IR-1 A에서 실제 저장소 거래, IR-1 C에서 사용자 HTTP 인가와 업무 응답을 확인한다.

### IR-2 · 에이전트·서명·큐

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A 신뢰·서명 | `domain/trust/`, `cp/signer/`, `adapters/{pki,signing}/`, `test/integration/pki/` | 봉인 소유 증명·신원 결속 누락 거부, 제한 등록·회전·만료 복귀, 인증서 재인수와 수신 확인 뒤 교대, 독립 승인·대상 재계산·서명, 이전 키·세대와 교대 종료 뒤 구 인증서 거부. |
| B 작업·영속 | `domain/operations/`, `cp/worker/` 기본 패키지, `adapters/queue/`, `adapters/postgres/`의 IR-2 작업·수신함·큐 파일, `db/{river-access.sql,migrations,queries}`와 SQL 생성물, `test/integration/queue/` | 거래 큐·outbox·lease CAS·펜스·영수증, 실행 중 SIGKILL과 긴 단계의 재전달 시간, 재시작·낡은 펜스·중복·취소·효과 불명. |
| C 연결·레지스트리 | `cp/gateway/`, `agent/{session,executor,journal}/`, `transport/agentwire/`, `api/proto/`와 해당 생성물·`workcodec/`, `test/integration/agent/` | 아웃바운드 mTLS, 등록 접수 포트, 갱신 응답 유실 뒤 같은 serial로 재연결, N/N-1, 보고 서명·저널 복원/복제·D-071 hello 이력 대조. 이전 봉투만의 역행을 받고 다른 자원·세대의 서명 봉투는 거부한다. 회수 60초. |
| D 배선·권한 | `cp/bootstrap/{gateway,worker,signer}.go`, `transport/cpipc/`, `deploy/roles/`, `test/integration/roles/` | 역할별 UID·DB·CA·키·소켓 분리. gateway는 영수증 수신함 INSERT뿐이다. QR-11 실제 CP 4역할 합과 DB 유휴 RSS를 측정한다(`opt/idle-rss` 병합 뒤 통합 후보, 06 QR-11의 세 표본). |

- IR-1의 거래·권한·감사·공통 계획 포트와 M0 큐 결정을 받는다.
D-054 10항의 IR-2 시작 게이트에서 1~9항과 11~14항을 02·03·12에 선동결한다. D-069 2~4항의 발급·봉인 필드와 D-071 2항의 에이전트 hello 대조도 포함한다. §6 대응표·서명 벡터·와이어 호환을 검증한 뒤 IR-2를 시작한다. [09 부록 C](09-mvp-plan.md#부록-c-설계-qa-1차-변경-이력)
- `ApprovedStepRef`, 봉투·보고 포맷·세대, 런타임 입출력과 영수증이 동결 대상이다.
- IR-2 A는 폐기된 주체·그룹 밖 제안의 서명 0건, worker 관측 열만 바꾼 경우 서명 입력·권위 판정 불변을 입증한다. 새 MFA 없는 운영 스트림 교체, 다른 challenge·키·대체된 전이, 다른 세션의 갱신 증명·CSR 공개키 불일치·다른 키의 poll은 거부한다. 복귀·교체 결과 유실 뒤 같은 challenge와 키로 같은 결과를 받고 노드와 신원 표의 현재 키가 일치한다.
- IR-2 A·C는 갱신 발급 커밋 직후 응답을 끊는다. 30초 이후에도 유효한 이전 인증서로 연결해 현재 challenge로 같은 serial을 받고 새 Hello에 도달한다. 발급 serial은 하나다. 인수 커밋부터 겹침을 세고 겹침이 끝나면 이전 연결 종료와 재연결 거부를 확인한다. 다른 challenge·폐기·세대 변경의 재인수는 거부한다.
- RT-007은 같은 영속 저장소의 두 gateway로 재시작 뒤 격리 유지, 사건 ID 불일치 및 MFA 없는 해제 거부, 해제 뒤 새 중복의 새 사건, gateway DB 읽기 0건을 확인한다.
- IR-2 B·C는 정상 수신함 → 노드 서명 검증 뒤 전진, 위조·변조의 전진 0건, 처리 뒤 보존 기간에 맞춘 삭제와 정규 영수증 재검증을 입증한다. 검증자는 실행 직전 회수, 순서 역전, ACK 유실과 IPC 폐기 전달도 실제 전송으로 확인한다. (D-059 9항)

### IR-3 · Docker ∥ k3s, 라우팅

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A Docker | `runtimeplan/docker/`, `adapters/docker/`, `test/integration/docker/`, `deploy/lab/docker/` | Docker 29 typed SDK, DinD 3개. 서명된 `RetireRevision`의 드레인·정지·제거·빈 소유 네트워크 제거, 타 환경/비소유 네트워크 및 볼륨 보존. 재시작 순번별 생성·공존·은퇴 및 0 호환, 금지 마운트와 서명 없는 실행 효과 0. |
| B Kubernetes | `runtimeplan/kubernetes/`, `adapters/kubernetes/`, `test/integration/kubernetes/`, `deploy/helm/kubernetes/`의 기능 픽스처 | §3.1 리비전별 Deployment·고정 Service 전환, 포트 이름·롤백. `RESTART` 템플릿 갱신·되돌림과 VAP 허용. Gateway v1.7.0의 위임 호스트와 승인 HTTPS listener 결속. 환경 밖 운영자 Gateway 허용, 환경과 같은 Gateway 네임스페이스 거부. `verifyCluster` 버전·집행·권한·실제 거부. RBAC·PSA·CNI 실패와 K F-PLC-009의 배포 효과 0. |
| C 에지·사설 | `adapters/{traefik,network}/`, `test/integration/edge/`, `deploy/lab/edge/` | file provider 원자 갱신·rollback과 에지 호스트의 백엔드별 탐침. 서명 집합 안에서 제외·복귀하고 Traefik 자체 `healthCheck`를 사용하지 않는다. 관리와 데이터 연결은 별도 관측한다. |
| D 적합성·조립 | `domain/inventory/`, `runtimeplan/swarm/`, `adapters/swarm/`, `agent/bootstrap/runtime.go`, `test/integration/runtime/` | D/K 둘 다 같은 capability, 적용·관측/오류에 대해 적합. Swarm 미지원 플래그와 무효 Apply. |

- A/B는 동결된 `RuntimePlanner`와 `RuntimeExecutor` 포트를 기준으로 동시 착수한다.
- B는 §3.1의 각 금지 필드와 Service 유형을 담은 같은 픽스처로 계획기와 커넥터 신원의 서버 dry-run 거부를 확인한다. VAP·바인딩·네임스페이스 변경과 Secret 읽기 권한은 0이다. VAP v1 미발견·하한 미달·탐침 실패는 각각 `E-RUN-002`다.
- 능력과 대상 결속·라우트 반영·준비/결손 상태를 IR-4에 넘긴다.
- 검증자는 동일 OCI digest의 실제 응답, 단절·소유 외 자원 보호, 비공개 Ingress 적합성 및 공개 출시 범위 차이를 확인한다.

### IR-4 · 소스·빌드·다중 배치·계획

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A 빌드·OCI | `domain/supply/`, `adapters/{github,registry,buildkit}/`, `internal/builder/`, `cp/worker/supply/`, `cp/rest/webhook*.go`, `transport/egress/`, `test/integration/supply/` | 모의 폴링·서명 웹훅의 관측 전이별 접수, A→B→A와 `cdn_ci_` 범위. §7의 범위별 `--root`와 데몬 수명을 적용한다. 공개 베이스 이미지 pull·패키지 접근 성공. pull·`RUN` 중 필터 교체·유실을 주입해 금지 목적지 연결 0, 진행 중 취소·새 빌드 보류·복구 뒤 재개를 확인한다. |
| B 배치·릴리스 | `domain/{placement,releases}/`, `cp/worker/rollout/`, `test/integration/rollout/` | 슬롯 예약·pin·호스트 순차 교체, 롤백·GC 보호. K 후보 준비·고정 Service 전환·복귀·드레인 단계, 동일 순번 재적용의 수렴. 재시작의 배치별 발급·대상별 적용 순번과 실패 복귀를 검증한다. |
| C 계획·승인 | `domain/plans/deploy/`, `test/integration/plans/` | 세대 벡터·digest, 확인 증거 1회, apply 재인가와 동일 계획 경합. 재시작 범위·능력·동시 작업·중단에 따른 위험 분류. worker의 단계 재등급과 `Held` 사유 우선순위, 재시도 해제 계획의 승인 하한과 효과 0 검증. |
| D REST·합류 | `cp/rest/release/`, `cp/bootstrap/releases.go`, `test/integration/mixed/`, 공통 계약의 단독 변경(아래 행렬) | 의존 포트 연결과 꼭 필요한 OpenAPI/SQL 단독 이관, 혼합 D+K에서 일부 전환·실패·복귀 경로. |

- IR-2의 서명·큐와 IR-3 관측을 사용한다. 실값 전달 대신 IR-5 시크릿 포트의 대역을 사용한다.
- Revision·Release·PlacementGroup, Git/OCI 출처, 계획 승인·동적 위험·내구 작업 경로를 IR-5에 동결한다.
- 검증자는 대상별 실제 현재 상태와 상위 작업 리비전을 비교하고 중복 적용·직전 정상 보호·만료·등급 오판을 확인한다.

### IR-5 · 비밀·공개 경로·공급자·관측·DR

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A 비밀 | `domain/secrets/`, `adapters/secrets/`, `cp/rest/supply_{plans,reads}.go`의 비밀 작업, `agent/secretfiles/`, 노드 전달 조립 `agent/bootstrap/{docker_secrets,image_pull,builder_material}.go`와 `agent/executor/{docker,build}.go`의 `DeliverSecret` 결합, `test/integration/secrets/` | apply 커밋 전후 중단, 만료 직전 접수 뒤 지연 실행, 중복 소비 0과 worker 소비 거부. D-069 현재 키의 정상 전달, 이전·다른 키 ID의 서명 0, 잘못 봉인한 값·폐기된 노드의 개봉과 효과 0, 비밀 카나리 0. |
| B TLS·관리 접속 | `domain/routing/`, `cp/rest/routing/`, `cp/bootstrap/access.go`, `deploy/lab/access/`, `test/integration/routing/` | Docker 에지에서 Pebble HTTP-01 발급·갱신·실패를 검증한다(CT-CERT-01·CH-13). K 인증서 소유, 공개/사설 프로필·포트·출처 증거와 라우트의 이전 정상 상태도 확인한다. |
| C 터널·DNS·tailnet | `domain/providers/`, `adapters/{cloudflare,tailscale}/`, `cp/{worker,rest}/providers/`, `transport/cpipc/provider_material.go`, `test/integration/providers/` | DNS 소유 TXT 집행과 `edge`↔`tunnel` 전환의 단독 소유. B의 라우트 상태·에지 ACME·탐침을 사용한다. 배치 교체·복원, 수동 쓰기 0, 모든 3xx 미추종, 암호문 IPC 및 피어·CI의 허용·거부·회수. |
| D 관측·알림 | `domain/observability/`, `cp/rest/{streaming,history,notifications}.go`, `agent/spool/`, `test/integration/observability/` | 정제된 NDJSON·커서·스풀 gap, 작업과 외부 알림의 분리, 느린 클라이언트·재접속/인가. |
| E 백업·복구 | `domain/recovery/`, `adapters/backup/`, `cp/rest/backup*.go`, `cp/local/recovery/`, `test/integration/backup/`, 공통 계약의 단독 변경(아래 행렬), 복구 IPC는 `transport/cpipc/{backup,backup_archive,recovery_node}.go`(백업 위치 탐침·root 아카이브 실행기·복귀 노드 서명), 조립은 `cp/bootstrap/`의 `{recovery,restore,backup,checkpoint}_*.go`·`checkpoints.go` | 표준 새 설치 → 위치·별도 자격 검증 → 격리된 전체 덤프와 복원 → 업그레이드 사전 점검. 재시작 뒤 복구 단계 보존, 정규 주체로 폐기 재적용, CH-26, S3 정규 권한의 PUT·GET. |

- IR-4의 계획·릴리스·업무, IR-3의 진입점, IR-2의 복구 세대를 받는다.
- B의 ACME 셀은 §11의 Pebble과 DNS 픽스처를 격리 네트워크에 두고 `pebble.httpPort`를 Traefik의 실제 HTTP-01 진입점 포트와 맞춘다. `PEBBLE_AUTHZREUSE=0`으로 갱신 주문에서도 챌린지를 실행한다. Traefik은 ACME 디렉터리의 시험 TLS CA를, HTTPS 탐침은 Pebble이 그 실행에서 생성한 발급 루트를 각각 신뢰한다. [Pebble 시험 설정](https://github.com/letsencrypt/pebble/blob/v2.10.3/README.md) · [Traefik ACME 설정](https://doc.traefik.io/traefik/reference/install-configuration/tls/certificate-resolvers/acme/)

  1. 신규 발급은 새 호스트의 HTTP-01 검증과 주문 완료를 확인한다. 해당 SNI에서 Pebble 발급 체인·SAN·일련번호와 실제 앱 응답을 확인한다.
  2. 갱신 시험은 `pebble.profiles.default.validityPeriod=900`(초)과 `acme.certificatesDuration=1`(시간)을 사용한다. Traefik v3.8.0은 만료 20분 전 구간에서 1분마다 갱신을 검사한다. 같은 ACME 저장소로 갱신한 인증서의 새 일련번호·연장된 만료·유효한 체인과 갱신 중 기존 HTTPS·WebSocket 요청의 연속성을 확인한다. [Pebble 유효기간 설정](https://github.com/letsencrypt/pebble/blob/v2.10.3/test/config/pebble-config.json) · [Traefik v3.8.0 갱신 주기](https://github.com/traefik/traefik/blob/v3.8.0/pkg/provider/acme/provider.go#L744-L761)
  3. 잘못된 시험 DNS 응답으로 신규 발급이 실패하면 공개 준비 판정을 보류하고 원인을 표시한다. 갱신 실패 중에는 기존 유효 인증서와 마지막 정상 라우트로 HTTPS 응답을 유지한다. 정상 DNS를 복원한 뒤 갱신과 실제 서비스 인증서 교체를 확인하고 로그에 비밀 값이 없는지 검사한다.

- B·C는 D-059 9항 (나)에 따라 다른 작업 ID·세대의 마무리 효과 0과 같은 작업의 반복 마무리 멱등을 확인한다.
- E의 `IR5-E-01`은 worker의 체크포인트 항목·위치 조회, signer의 항목 읽기·추가와 위치 조회 `42501`, API의 `verified_at` 조회와 `drEvidenceConfigured` 반영 및 `endpoint`·`bucket` 조회 `42501`을 확인한다. 런타임 역할 중 worker UID만 자격 파일을 읽고 CP 백업·DB 덤프·내보내기에는 자격 문자열이 0건이어야 한다.
- E의 회전 시험은 새 자격의 쓰기 실패나 백업 자격 재사용 때 이전 파일과 `verified_at`으로 복제가 이어짐을 확인한다. 정상 교체 뒤 worker 재시작 없이 새 자격을 읽고, `verify`가 DB·원격 끝 순번 일치를 보고한다. 삭제가 가능한 자격이면 `verify`가 경고한다.
- E의 복제 시험은 원격을 막아 60초를 넘겼을 때 지연 감사 1건과 연결 회복 뒤 회복 감사 1건을 확인한다. 같은 순번의 원격 항목이 다르면 기존 객체가 유지되고 복제가 중단되며 분기 감사가 남아야 한다.
- E의 새 호스트 복원 시험은 자격 재입력 → 원격 검증 → 폐기 재적용과 원격 뒷부분의 DB 로그 추가를 실행한다. 같은 거래의 커밋 뒤 DB 끝이 원격 끝과 같고 새 신뢰 세대는 다음 순번에 기록돼야 한다. (D-057)
- IR-6이 REST DTO·오류·스풀·승인·관리 노출·가입을 재생성 가능한 계약으로 받는다.
- 검증자는 공인 관리 포트 0개의 앱 공개, 정상 공급자 고갈/부분 성공, CLI 증거와 노드 비밀 격리, 외부 신뢰 증거가 사라졌을 때의 거부를 확인한다.

### IR-6 · CLI + 로컬 MCP + E2E

| 단위 | 단독 편집 범위 | 필수 산출물·시험 |
|---|---|---|
| A CLI | `internal/client/cli/`, `test/contract/cli/` | 명령·alias·ko/en·stdout/NDJSON·종료 코드·컨텍스트와 비대화식. 로컬 호스트 명령은 해당 조립이 실행한다. |
| B 로컬 MCP | `internal/client/mcp/`, `test/contract/mcp/`, `test/security/mcp/` | stdio 프레임·서버 사양·도구 생성/검사·출력 스키마·잘림·Step-Up 거부와 주입 회귀. |
| C E2E·성능 | `test/e2e/` | D/K 혼합·NAT·관리·DNS·DNS 회전/철거·새 CP 복원, SLO·보안 회귀 원장, 실제 VM 및 전 회차 재실행. 첫 버전이 후보 버전 이하인 필수 셀을 판정하고 범위 밖 셀을 표시한다(아래 원장 규칙). |
| D 배선·업데이트 | `internal/client/{bootstrap,rest}/`, `cmd/codename/`, `cp/local/upgrade/`, `deploy/{install,systemd}/`의 출시 파일, 공통 계약의 단독 변경(아래 행렬) | CLI/MCP 공통 클라이언트, 로컬 독립 업데이트, 설치·서명·게이트 증거를 후보 SHA에 결속. |

- IR-5 공개 계약, IR-4 계획과 IR-1 인증 범위를 받는다.
- M2의 좁은 CLI 조각은 동결된 최소 프리뷰 API만 쓰는 별도 후보에서 실증한다. 본회차의 병합 순서를 바꾸지 않는다.
- 검증자는 전 회차의 보안·통합과 실제 VM E2E를 재실행한다. 보안 회귀 원장은 첫 버전이 후보 버전 이하인 셀을 필수로 판정한다. 나머지 셀은 원장에 남기고 `이번 RC 범위 밖(첫 RC vX.Y)`으로 표시한다. 미매핑·필수 미실행·필수 실패 0건은 범위 안 셀로 센다. 고유 회귀 ID마다 v0.1 RC의 공통 경계 또는 미노출 증거를 결속한다(D-066, 06 §5).
- 종료는 구현 목표의 독립 검증 차단·높음 0과 전체 게이트 통과이며, 제품 공개·후속 단계 결정은 00의 게이트에 따른다.

| 공유 파일·계약 | IR-0 | IR-1 | IR-2 | IR-3 | IR-4 | IR-5 | IR-6 |
|---|---|---|---|---|---|---|---|
| `api/openapi/`·REST 생성물·노출 목록 | A¹ | C | D | D | D | E | D |
| `api/proto/`·에이전트 생성물·`internal/workcodec/` | A | C | C | D | D | E | D |
| PostgreSQL 어댑터·DB 소스와 SQL 생성물 | — | A | B | D | D | E | D |
| 공통 모델·포트 | A | C | D | D | D | E | D |
| 공통 송신 `transport/egress/` | B | — | — | — | A | E | — |
| 공통 빌드·구조·품질 설정 | B | C | D | D | D | E | D |

¹ `cp/rest/exposure.yaml`은 IR-1 C에서 도입한다. 작업표의 조립 파일 소유권은 구체 경로를 그대로 따른다.
후속 단위가 필요한 공통 변경은 이 표의 같은 회차 소유자가 단일 계약 변경으로 처리하고 재생성한다. (D-045, [09 회차 작업표](09-mvp-plan.md#6-구현-회차-ir-0ir-6))

### 단위별 인수 시험과 원장 행

| 단위 | 필수 시험 | 회귀 원장 추가 또는 갱신 |
|---|---|---|
| IR-0 A | IR0-A-01 정규 코덱·생성 노출·양방향 카탈로그, 생성 CLI 경로와 렌더된 05 §3.1 명령 트리 대조 | SEC-REQ-027 계약/생성 |
| IR-0 B | IR0-B-01 구조·보안 린트 부정 픽스처와 자원 측정 하네스 | SEC-REQ-001·027 하네스 |
| IR-1 A | IR1-A-01 DB 왕복·H1~H17과 자격 조회·독립 권한. 이전 DB에 이관 사슬을 적용한 카탈로그(표·열·타입·제약, 역할별 권한, RLS·FORCE와 정책)가 새 설치와 일치해야 한다 | SEC-REQ-002·005 DB 권한 |
| IR-1 B | E2E-25의 인가·MFA, IR1-B-01 슬롯·소비·공통 계획 | SEC-REQ-014·030 |
| IR-1 C | IR1-C-01 strict 생성 노출과 미노출·Origin | SEC-REQ-012·028 |
| IR-2 A | E2E-02·23, IR2-A-01 노드·작업의 독립 서명·폐기 | SEC-REQ-004·005 |
| IR-2 B | CH-01·08·21, QR-02, IR2-B-01 Dispatcher 교체 적합성. H17 (나)는 수신함 → worker의 노드 서명 검증 → 작업 전진과 검증 전·위조·변조 시 전진 0을 확인한다. | SEC-REQ-005·027 |
| IR-2 C | E2E-02·23, IR2-C-01 및 CT-GEN-01 D-054 서명·저널·세대·스큐와 런타임별 실행 인수. 이전 서명 봉투만 남은 실제 보고의 역행을 검증하고 다른 자원·세대의 봉투는 거부한다. | SEC-REQ-003~005 |
| IR-2 D | IR2-D-01 수신함 최소 권한·역할/소켓 실증, QR-11 CP 4역할 합 측정(`opt/idle-rss` 병합 뒤 통합 후보, 06 QR-11의 세 표본) | SEC-REQ-001·005 |
| IR-3 A | IR3-A-01 Docker 삭제·정책 계약, CT-VOL-01, CT-GEN-01 재연결 뒤 Docker digest, E2E-05, CT-LC-06 순번별 이름·소유·은퇴와 기존 순번 0 | SEC-REQ-006 Docker |
| IR-3 B | E2E-04, IR3-B-01 두 프로필·VAP 집행·변경 권한 0·환경 안 Gateway 거부·1.30 하한. 다중 listener에서 HTTPS 성공, HTTP listener를 거친 앱 도달 0, 상태의 고른 부모 한 항목과 잘못된 listener·TLS 모드의 `E-RUN-002`를 확인한다. CT-SCALE-01 라벨이 다른 두 노드 중 실제 Pod가 필수 라벨을 만족하는 노드에 올라가는지 확인하고, 미지원 제약은 계획 거부·런타임 변화 0을 확인한다. CT-GEN-01 K digest·라우트, CT-LC-06 같은 Deployment의 새 Pod UID·안정 Service/HTTPRoute 보존·실패 복귀 CT-LC-03에서 빈 슬라이스·이전 리비전 200은 미확정, 후보 Pod 재생성과 분할 슬라이스 갱신 교차는 기한 안 재관측, 관리 주체나 안정 Service 소유가 다른 슬라이스는 기한 뒤 되돌림·도달 확인. | SEC-REQ-006·007·016 K |
| IR-3 C | CT-HC-01, CH-07, E2E-05 | SEC-REQ-006·016 에지 |
| IR-3 D | IR3-D-01 D/K 공통 적합성, Swarm 미지원 보고와 적용 거부 | SEC-REQ-027 지원 셀 |
| IR-4 A | E2E-03·24, CH-12 A→B→A 전이당 배포 하나, 공급자 응답 순서와 도착 순서를 엇갈리게 한 QA16 순서에서 가짜 전이 0·최종 head B, 만료 펜스 결과 버림, 펜스 중 웹훅·폴링 신호의 재조회 한 번, 7일 밖 같은 head 재전달. IR4-A-01 폴링·빌드·서명 접수, pull·`RUN` 중 필터 교체·유실의 차단·취소·재개 다른 프로젝트의 빌드는 운영 빌드의 캐시 마운트를 읽을 수 없고 같은 프로젝트의 다음 빌드는 캐시를 재사용한다. | SEC-REQ-015·017·018 |
| IR-4 B | E2E-09, CT-LC-02 동일 순번의 컨테이너·라벨 보존, CT-LC-03 K 후보 전환·복귀. 같은 라벨을 단 비소유 Pod는 후보 집합에서 제외하고, EndpointSlice가 확정 조건을 충족하지 못하면 IR-3 B의 기한 안 재관측과 복귀 기준을 적용한다. CT-LC-04, CT-LC-06 같은 리비전의 새 인스턴스·실패 순번 미재사용·단일 writer 복귀·빌드와 릴리스 명령 0회 | SEC-REQ-005·018 |
| IR-4 C | E2E-25, CH-23 같은 정책 세대의 상향은 `risk-escalated`·효과 0, 정책 변경이 겹치면 `policy-changed`. IR4-C-01 새 등급 승인 없는 재시도 적용 0, 건너뛰기·되돌리기 `sensitive`, Held 권한·다른 주체 계획의 Superseded 방지 | SEC-REQ-030 |
| IR-4 D | E2E-11, QR-02·04 | SEC-REQ-027 혼합 |
| IR-5 A | E2E-25, IR5-A-01 비밀 값/파생 정보 카나리, 수신 키 파일 소유·0400 위반 거부와 IPC 상대 UID·활성/은퇴/침해 키 전이, 공급자 암호문의 실제 개봉과 다른 단계·버전 거부. 접수 전후 worker 중단을 구분한다. 커밋 전 Cloudflare는 같은 버전으로 덮어쓰고 Tailscale은 시도 시작 + 10분 + 60초 뒤 같은 버전으로 재발급한다. 커밋 후에는 이미 접수한 버전으로 재개한다 | SEC-REQ-009 |
| IR-5 B | E2E-04·24, CT-CERT-01·CH-13 Pebble HTTP-01 발급·갱신·실패 및 이전 정상 유지 | SEC-REQ-016·028 |
| IR-5 C | E2E-24, IR5-C-01 TXT 검증과 실제 발급 재료 개봉·응답 유실 뒤 동일 버전·다른 단계/버전 거부·다른 암호문의 `Held(result-unknown)`. 접수 커밋 전에 중단되면 Cloudflare는 같은 버전으로 덮어쓰고 Tailscale은 시도 시작 + 10분 + 60초까지 기다린다. 커밋 후 중단은 같은 접수 결과를 사용하며 두 공급자 모두 최종 발급 값 하나만 쓴다. CT-EDGE-01 양방향 전환·준비 실패 DNS 변경 0·batch 복원·두 경로 `Held`·수동 전환 | SEC-REQ-006·029 |
| IR-5 D | CT-LOG-01, E2E-15 | SEC-REQ-003·024 |
| IR-5 E | E2E-13·19, CH-26 이전 봉투만으로 확인한 역행 보고와 다른 자원·등록/신뢰 세대 봉투의 거부. 잠금 커밋 뒤 승인 0건·10초 뒤 공급자 송신 시작 0건, 30초 뒤 노드의 새 런타임 호출 0건, 호출 직전에 지연된 에이전트의 만료 재확인을 검증한다. IR5-E-01 덤프 자격 경계·복구 단계 재개·강등된 권한 폐기·부재 행 감사·일반/비상 복구. 체크포인트 시험(06 §3.4)은 폐기 열 열한 곳과 제외 표시의 일회 전이, 재적용 뒤 상태 확인, 비밀 열 읽기와 미인가 INSERT·DELETE 거부, 잠금 중 단계·세대 대조, 비-superuser 외부 PostgreSQL 복원과 CREATE만 위임받은 자격·구 로그인 거부, 자격 전환 ①~⑥과 동시 `set`, A→B→A→C 인계, 강제 이전과 즉시 백업, 재발급 접수 전 전진·제외 거부를 확인한다. 지연·분기 감사, 복원 뒤 로그 잇기, 삭제 권한 경고도 확인한다. S3 `https://h`와 `:443`의 URL/Host/서명 동일, `:9000`과 IPv6 대괄호 유지, 시험 서버 PUT·GET 성공 | SEC-REQ-020·021 |
| IR-6 A | E2E-01·25, QR-15 | SEC-REQ-013·014 |
| IR-6 B | E2E-25, IR6-B-01 세 표면·이벤트 ID 패리티 | SEC-REQ-024·030 |
| IR-6 C | QR-02·04~08·10·12·14, E2E-24·25 | 96건 권고-시험-실행 SHA 전체 |
| IR-6 D | E2E-18, UP-INV-06, UP-F-09~11. D-058 키 배치(키 2개·root 정족수 1, 2026-12-07 개정)를 UP-F-09에서 리허설한다. 기존 클라이언트가 분실 키 없이 남은 키 하나로 서명한 새 root를 두 세대의 정족수를 검증해 인수한다. 어느 세대의 정족수도 채우지 못한 root, 정책 하한(키 2개 이상, 정족수 1 이상·키 수 미만)을 벗어난 root, 제거한 키만 서명한 targets는 거부한다. | SEC-REQ-022·027 |

IR 시험 ID의 정본은 06 §3.4의 ‘단위별 시험 ID’ 원장이다.
IR-5는 B가 `cp/bootstrap/access.go`, E가 `cp/bootstrap/`의 `{recovery,restore,backup,checkpoint}_*.go`·`checkpoints.go`만 쓴다. 같은 패키지의 공용 헬퍼 신설·수정은 IR-5 E가 단독으로 처리한다.

### 구조 변경 절차

1. 변경 포트·소유 경로·생성물·호환·보안 영향과 실패 사례를 청사진과 계약 초안에 먼저 제안한다.
2. 기존 D 결정과 공개 이름이 달라지는 제안은 00 부록 B와 02 A.13으로 올린다.
3. 오케스트레이터가 영향 회차·worktree·검증자에게 알려 같은 기준 커밋을 쓰게 한다.
4. 승인된 계약 PR을 먼저 병합한 뒤 생성·구현한다. 청사진의 최신 경로를 같은 변경 묶음에 넣는다.
5. 호환·생성물·전체 회차 게이트와 영향 단원의 계약 검사를 재실행한다.

## 14. 열린 결정과 확정 결과

D-048~D-072를 기준으로 한다. PostgreSQL 18·River v0.51.2·OpenAPI 3.1.0/oapi-codegen v2.9.0·로컬 MCP SDK v1.9.0 및 K 자체 검증 조합은 M0에서 확정했다. 근거와 핀은 §11, 제품 시험은 §9·13에 있다.
D-059의 역할과 실DB 동결 시험은 §4·§13, D-057의 독립 복구 로그·신뢰 세대·로컬 해제는 §8에 적었다.

| 결정 | 공개·구현 범위 | 동결 또는 확인 |
|---|---|---|
| D-069 | v0.1 봉인 키 결속·교체·폐기. | §6 필드를 IR-2 전에 선동결한다. IR-2 A는 등록 요건, IR-5 A는 정상 전달·교체·폐기·다른 문맥을 검증한다. |
| D-070 | 프리뷰 라우트의 백엔드는 같은 호스트 에지 에이전트의 루프백 프록시다. 프록시가 증표를 검증하고 쿠키·증표를 제거한 뒤 앱으로 잇는다. 열린 WebSocket·SSE·진행 중 요청은 세션·링크·환경과 환경·설치 신뢰 세대에 묶는다. 세션·링크·주체 회수, 회수 상태 만료, 세대 변경 또는 세션 만료 때 해당 연결을 양방향으로 끊고 같은 세션의 새 요청과 업그레이드를 거부한다. 회수 상태는 발급·수신 중 이른 시각부터 60초 유효하며 열린 연결도 회수 뒤 최대 60초다. 회수 상태는 조직별로 (신뢰 세대, 그 조직의 최신 `revocations.sequence`, 내용 digest)를 서명한다. 프리뷰 회수 목록을 바꾸는 거래에서 조직 폐기 행도 기록한다. 설치 폐기 순번 `installations.revocation_sequence`는 이 상태의 순번으로 쓰지 않는다. 조직 순번은 신뢰 세대가 바뀌어도 다시 시작하지 않는다. 에지는 조직별 (세대, 순번) 하한과 비교용 digest를 저널에 영속하고 재시작 시 읽는다. (세대, 순번)을 사전식으로 비교해 하한보다 낮은 상태는 버리고 같은 세대·순번의 다른 digest는 거부·감사·경보한다. 60초 유효기간은 하한 이상의 상태에 적용한다. 저널을 읽지 못하면 유효한 새 상태를 받을 때까지 프리뷰를 닫는다. 멤버 교환 코드는 60초·1회이고 세션은 최대 12시간이다. | IR-3은 연결 위치를 두며 회수 상태 순서는 v0.4 ADD-PRV 계약에서 동결한다. E2E-07은 회수·동기화 단절·세대 변경·세션 만료 때 열린 양방향 전달 0과 새 접속 거부, 회수하지 않은 대조군의 연결 유지를 확인한다. 이전 순번의 지연 도착, 같은 순번의 다른 digest, 에지 재시작 뒤 하한 유지와 복원으로 조직 순번이 낮아지고 세대가 오른 상태의 수락도 시험한다. |
| D-071 | v0.1 외부 DSN 무손실 전환 전제와 CP 이력 역행 시 읽기 유지. | §6 hello 대조는 IR-2 선동결, 설치 보류·CH-26·D-057 해제는 IR-5 E다. |
| D-047·D-052 | v0.1 합성 공급자 계약 검증. | 최소 권한·실계정·실제 방화벽/가입·회수는 IR-5 C와 야간/RC 증거에 연결한다. |
| D-064 | IR-3 두 런타임 실증. | Gateway v0.1, Ingress 공개 v0.3. 매 K RC 발급·갱신·HTTPS를 재검증한다. |
| D-072 | IR-0 B부터 비공개 CI의 Runquill 일회용 실행과 회차 composite action. | PR·야간·RC의 실행별 라벨과 비밀 job 분리를 검증한다. |
| D-012 | 지속 준비·drain 값은 앱 스펙의 배치 `rollout`(기본 10초·10초)이고 앱 세대로 결속한다. v0.1 Docker의 `drainTimeout`은 1~15초이고 16~300초는 계획 단계 422 `E-REQ-006`이다. K는 1~300초다. OpenAPI 범위(0~600초·1~300초)는 줄이지 않는다. 지속 준비는 Docker와 K 모두 CP(worker 판정 + `signer` 독립 확인)가 현재 세션에 결속된 노드 서명 관측과 CP가 서명한 유효 세션 시간으로 판정한다. 후보가 Ready 보고로 `minReadySeconds`를 끊김 없이 채운 뒤에만 다음 단계(K `SHIFT`)를 발급하고, Ready가 아닌 보고·8초 넘는 간격·세션 변경은 시계를 다시 시작한다. K는 `Deployment.spec.minReadySeconds`를 렌더하지 않고 새 proto 필드를 쓰지 않으며, 가장 새로운 관측의 순번이 `signer`의 하트비트 관측 순번 하한(§6.2, K-3) 이상이어야 한다. | Docker 장기 drain을 열 때 수락 기한과 효과 종료 기한을 나누고, 리스 갱신과 rollout 전체 10분 예산을 함께 검증한다. |

출시 알파의 플랫폼 생성 시크릿·앱 단위 자동 회전·사설 webhook 릴레이·릴리스 명령은 상위 결정의 후속 단계에 둔다. 남은 설계 결정 요청은 없다.

## 부록 A. 결정 요청

| 요청 | 처리 | 반영 |
|---|---|---|
| DR-12-07 | 확정(D-045 8항) | IR-1 B가 공통 plan/apply 핵심, IR-4 C가 배포 확장. M1 W17. |
| DR-12-08 | 확정(D-059·D-010 3항) | 전역 다섯 경로·RLS/FORCE·역할별 허용표. gateway는 영수증 수신함 INSERT만 할 수 있고 DB 읽기 권한은 0이다. 폐기 상태는 역할 IPC로 받는다. |
| DR-12-09 | 확정(D-046 해석) | 업무별 읽기 도구를 공통 `read`에도 등록한다. |
| DR-12-10 | 확정(D-061·D-049·D-055) | A.9.1에 등록된 일괄 승인·Held 해제를 v0.1 REST/CLI 및 사람 정책으로 공개한다. MCP는 제외한다. |
| DR-12-11 | 확정(D-059 8항 보강, 00 B.4) | worker는 공급자 발급 값을 즉시 봉인하며 API가 승인 단계와 목적을 대조해 내부 IPC로 멱등 접수한다. IR-5 A/C가 경계를 확인한다. |
| BP3-001·002 · D-059 8항 마무리 문구 | 확정(D-059 8항 보강: 승인 Operation 결속 거래. 선택지 A 채택, B 기각) | §4.4에서 같은 승인 작업의 API 마무리로 라우트·예약을 반납하고 터널을 삭제하거나 전환한다. |

DR-12-01~06의 처리 결과는 00 B.4와 §5·6·8·11·12에 반영했다.
DR-12-04는 cert-manager v1.21.3의 자체 CA 발급·강제 갱신·CA/DNS 검증 HTTPS로 M0에서 통과했다. 매 K RC 재현 조건은 §9.2다.

## 부록 B. 근거 추적표

| 결정·검토 | 수용 위치 |
|---|---|
| D-001·D-002·D-045 | §1·§2·§9~13 모듈 경계와 게이트 |
| D-007·008·009·010·059 | §2~5·§7 범위·전달·독립 서명. gateway는 영수증 수신함 INSERT뿐이다. |
| D-011·D-021·D-023·D-028 | §3·§4·§6~8 envelope/등록/복구 |
| D-012~019·D-029·030 | §3·§6·§7·§10·§12~13 런타임과 정책 |
| D-022·D-024·D-027 | §5·§6·§8·§11 도구·CLI·값 취급 |
| D-031·034·035·036 | §8~11·§13 시험·보안·설치·릴리스 |
| D-046·047 | §5·§7~8·§10·§12~14 계약·AI·공급자 |
| 리뷰 01 A-01·02, 리뷰 03 G-001~004 | RLS·역할·큐 및 신뢰 계약 |
| 리뷰 05 SEC-REQ-001·002·005·009·024·028~030 | §2·§4·§6·§8~9·§12의 방어 및 판정 |
| 기술 검증 review/07 §1~12 | §10·11과 계약 시험 |
| QA1·QA2·레드팀 RT-001~010 | §14 요구 에스컬레이션 및 §6·8·12 설계 |
| final/01의 통합 기능 원장 | §5.3 작업표, §9 여정, §13 라운드 |

## 부록 C. 계약 초안 검증 결과

독립 QA4-R3 회귀는 192건이다. BP3-003·BP3-008의 두 설계 변경에 맞춰 `adapt-qa4-r3.py`로 기대값을 조정했다. 원래 기대값 그대로는 OK 190·NG 2였다. 독립 QA 보고 · [재검증 러너](blueprint/verification/recheck-qa4-r3.sh)

```sh
bp=final/blueprint/verification
export PATH="$QA_TOOLS:$PATH"
bash "$bp/recheck-postgres.sh"
bash "$bp/recheck-qa4-r2.sh" "$QA_EVIDENCE" "$QA_TOOLS" "$QA_VENV" "$QA_REDOCLY"
bash "$bp/recheck-qa4-r3.sh" "$QA_EVIDENCE" "$QA_TOOLS" "$QA_VENV" "$QA_REDOCLY"
"$QA_VENV/bin/python" -I "$bp/check-suppressions.py" backend
"$QA_VENV/bin/python" -I "$bp/openapi-contract.py"
"$QA_VENV/bin/python" -I "$bp/go-boundaries.py" --fixtures-only
"$QA_VENV/bin/python" -I "$bp/go-boundaries.py" "$QA_GO_SOURCE"
PYTHONPATH="$QA_PROTO_PYTHON" "$QA_VENV/bin/python" -B "$bp/agent-vectors.py"
"$QA_VENV/bin/python" -I "$bp/checkpoint-vectors.py"
```

`recheck-postgres.sh`가 같은 격리 클러스터에서 `recheck-db-upgrade.sh`의 `--bp4`(인자를 주면 `--round6`도), `recheck-db-dump.sh`, 실측 TSV와 River 표 목록을 인자로 받는 `check-db-registry.py`를 실행한다. 이관 러너에 모드를 생략하면 BP4만 확인하고 종료 코드 3을 반환한다. `--round6 41548a1d…`와 이관 목록·허용 차이 인자는 6차 비교의 기록이다. 작업 C-3 뒤의 `0001_init.sql`에는 쓰지 않는다. `QA_PROTO_PYTHON`은 청사진 proto를 `protoc --python_out`으로 생성한 위치다. 전체 Go 경계 대조의 `QA_GO_SOURCE`는 수용한 `lint/go-boundaries` 판본 `6757acba`다.

| 검증 | 2026-12-03 KST, 5차 설계 반영 결과 |
|---|---|
| PostgreSQL 18.7 | 고정 digest와 goose v3.30.2로 Up→Down→Up. 업무 표 112개 모두 RLS·FORCE, 복합 FK 187개 중 지연 FK 2개, 마이그레이션 소유권 위반 0, [ACL 회귀 목록](blueprint/verification/db-registry.tsv) 차이 0. 02 A.5.1의 업무 112개·River 5개 이름을 대조했다. |
| D-059 실제 로그인 | 독립 QA4-R3 OK 192·NG 0. 이 중 2건은 BP3-003·BP3-008의 기대값을 `adapt-qa4-r3.py`로 조정했다(원래 기대값 OK 190·NG 2). [수명주기 판정](blueprint/verification/db-lifecycle.sql)의 TRG는 현재 펜스에만 접수하고 만료·이전 펜스의 SHA·ETag를 버린다. A→B→A의 전이와 Operation 각 3개, 재조회 표시·교차 조직 거부와 W-1~9 웹훅 권한을 확인했다. |
| 복구 역할·조건부 쓰기 | [권한 경계 검사](blueprint/verification/db-boundaries.sql)에서 UPDATE·DELETE 역할과 표 111개 쌍의 SELECT ACL과 RLS를 확인했다. 복구 역할의 세 폐기 열과 시각 보존, NULL 되돌리기·비밀 열 읽기·INSERT·DELETE 거부가 통과했다. [추가 DB 판정](blueprint/verification/db-round4.sql)은 단계 밖·세대 불일치에서 조회 결과 0행, 설치별 읽기 제한, 검증한 로그 뒷부분의 INSERT 및 기존 로그 UPDATE·DELETE 거부를 확인했다. 제품의 복구 효과는 IR5-E-01에서 검증한다. |
| BP4 이관 재현 | 초기 DDL만 쓴 DB에서 커넥터·tailnet 가입의 `provider_ciphertext_digest`를 접수하고 다른 용도·잘못된 길이를 거부했다(BP4-001, 기존 구현 0004와 같은 정의). `c4dee239` DDL의 별도 DB에 기존 구현 0002~0004와 [가산 이관](blueprint/verification/db-round5-upgrade.sql)을 적용했다. BP4-002의 체크포인트 권한 4건과 기존 위치의 자격 세대 보존을 확인했고, 표·열·형식·제약·ACL·RLS/FORCE·정책이 새 설치와 일치했다. [이관 재검증](blueprint/verification/recheck-db-upgrade.sh) |
| 로컬 백업 도구 | [덤프·복원 하네스](blueprint/verification/recheck-db-dump.sh)에서 실제 `backup_login`의 쓰기·DDL·TRUNCATE·다른 역할 전환 등 10건 모두 `42501`. 두 조직을 덤프해 번들과 SET 멤버십이 있는 비-superuser 외부 DB 셀에 복원했다. 두 셀 모두 표 118개의 행 수, 조직별 행 수, 객체 소유, ACL·RLS/FORCE·정책이 일치했다. |
| River ACL/RLS | River v0.51.2 순번 SQL과 [river-access.sql](blueprint/schema/river-access.sql)을 적용했다. 독립 판정 10건·NG 0, 비worker ACL 확인 80건 거부. worker는 올바른 설치에서 쓰기·조회에 성공하고 다른 설치·미설정 문맥에서는 조회 0행이었다. |
| OpenAPI 3.1.0 | `openapi-spec-validator`와 Redocly 오류·경고 0(기존 `StreamRecord` 예외 1건). 경로 127·작업 128·스키마 271, 예제 7개·MCP 입력 99개. `PlacementExplanation`의 세 응답 형태와 `StreamCursorGone`의 두 410에서 커서 누락과 `E-PLAN-002` 거부가 통과했다. [계약 파서](blueprint/verification/openapi-contract.py) |
| REST 생성·호환 | oapi-codegen v2.9.0의 서버·클라이언트 생성, Go 빌드·vet, strict 메서드 128개와 양쪽 `StreamRecord` 확인. 5차 직전판 대비 `oasdiff`는 ERR 0, 410의 `allOf` 합성에서 WARN 24건을 보고했다. `Problem` 상속과 필수 필드는 JSON Schema 양성·부정 시험으로 확인했다. |
| protobuf·서명 | `protoc`, Buf v1.75.0 lint·build·generate와 생성 Go 빌드·vet. 5차 직전판의 `FILE`·`WIRE_JSON` 통과. QA4-R3 보관판은 기존 증명 필드 83·84행의 예약 2건을 보고했고 `WIRE_JSON`은 통과했다. 독립 Go·Python 전상 33건과 [복구 인코더](blueprint/verification/checkpoint-vectors.py)의 전상 10건이 일치했다. |
| 구조·보안 린트 | [go-boundaries.py](blueprint/verification/go-boundaries.py)의 구조 8건·경로 5건·설정 4건·시스템 호출 34건 통과. 백엔드 `3a8ce92`의 설정은 PostgreSQL의 도메인 계열 8개를 허용하며 실제 그래프에는 10개가 있었다. 실제 대조는 어댑터 내부 교차 참조, 설정에 없는 간선, 시스템 import·파일·소켓 규칙 누락과 미등록 파일 경로를 보고해 실패했다(13개 진단, 네이티브 go-arch-lint 통지 6건 포함). 과거 독립 린트 픽스처는 QA 보관판의 설정을 쓴다. [예외 검사](blueprint/verification/check-suppressions.py) |
| Make·정리 | Makefile 21개 타깃의 위임 일치와 `shellcheck`를 확인했다. 러너별 시험 컨테이너는 종료 때 정리한다. |
| 런타임 참조 증거 | M0 B의 REST 왕복·stdio·제한 HTTP·mTLS Hello, M0 C의 원자적 라우트 교체·DinD 3개·rootless BuildKit·K 발급 및 갱신을 §9~13에 연결했다. |

백엔드 `069d81e`의 명세에서 청사진으로 `oasdiff breaking`을 실행했다. 저장소의 심각도 설정에서 재인증과 step-up의 ERR 5건·WARN 3건이 해소됐다. ERR 1건은 D-029·B.6.12 106행의 `gatewayListener` 필수화다. WARN 2건은 BP3-001과 D-059 마무리 거래의 터널 `Deleted` 상태가 목록·단건 응답에 추가된 항목이다. `oasdiff` 기본 심각도에서는 이 열거 추가도 ERR로 집계된다. [심각도 설정](blueprint/oasdiff-severity.txt) · [백엔드 명세](../../api/openapi/openapi.yaml) · [마무리 거래](00-decisions.md#d-059-프로세스별-db-권한과-rls-잔여-경로-d-008-보강)

6차 반영분은 다음 검사와 회차 시험으로 대조한다.

6차 반영 당시(2026-12-03) PostgreSQL 18.7의 새 클러스터에 다섯 정본 DDL을 적용했다. Up→Down→Up 뒤 업무 표 121개 모두에 RLS·FORCE가 적용됐고 복합 FK는 209개였다. 등록 TSV 차이는 0이었다. 번들과 기반 역할을 사전 준비한 외부 DB에서 127개 표의 행 수·조직별 행 수·ACL·RLS 카탈로그가 일치했다. 외부 DB의 복구 로그인은 잠금과 초기 단계를 커밋해 재조회한 뒤 다른 로그인에 CONNECT를 열었다.

6차 이관 동등성은 `41548a1d`의 실제 이관을 적용해 통과했다. ACL 차이는 0이었다. 카탈로그 차이는 등록 ID 조회의 조직 조건과 복구 역할의 자격 폐기 일회 쓰기·공급자 계정 비활성화 정책 세 곳이었다. [이관 목록](blueprint/verification/db-round6-migrations.tsv) · [허용 차이](blueprint/verification/db-round6-allowed.tsv)

v1 후속(2026-12-04, 00 B.13.10 정본 반영 3차)에서 같은 고정 digest의 PostgreSQL 18.7과 goose v3.30.2로 `recheck-postgres.sh`(모드 인자 없음)를 다시 실행했다. 작업 C-3이 구현 이관 전체를 흡수한 `0001_init.sql`의 Up→Down→Up 뒤 업무 표 140개 모두 RLS·FORCE였고 복합 FK는 237개였다. 조건부 쓰기 역할·표 132쌍, 등록 TSV 차이 0, 02 A.5.1의 업무 140개·River 5개 대조, BP4 이관 재현, 덤프·복원 146표의 행 수 일치, River 판정이 통과했다. [권한 경계 검사](blueprint/verification/db-boundaries.sql)에 레지스트리 수집 예약의 사례 넷(수집 중 참조의 `23514`, 살아 있는 행 삭제 0행, 수집 완료 행 삭제, 완료 뒤 재제출과 재수집)을 더했다. C-3 뒤 정본 DDL에서 실패하던 두 검증기도 고쳤다. 멤버십 폐기 사례는 폐기 원본 트리거가 요구하는 설치 문맥을 주고, [수명주기 판정](blueprint/verification/db-lifecycle.sql)의 G-7은 등록부대로 `signer`의 클러스터 폐기 열 읽기를 허용하고 그 밖의 열을 거부한다. 6차 이관 동등성은 기록으로 남고, 지금의 이관 동등성은 구현 저장소의 `sync-blueprint equivalence-all`이 판정한다.

배포 직렬화 판정 R-T2(2026-12-05)가 미룬 트리거 표 `deferred_github_triggers`를 미출시 0155로 더했다. 같은 조건의 `recheck-postgres.sh`에서 Up→Down→Up 뒤 업무 표 141개 모두 RLS·FORCE였고 복합 FK는 241개였다. 조건부 쓰기 역할·표 133쌍, 등록 TSV 차이 0, 02 A.5.1의 업무 141개·River 5개 대조, BP4 이관 재현, 덤프·복원 147표의 행 수 일치가 통과했다. 구현 `780f0ca1`(0001–0155, 87개)의 `recheck-all-migrations.sh`도 통과했다. [판정 보강](rulings/deploy-serialization.md#보강2026-12-05-r-t2-이관-0155-대조)

보류 해제 판정의 보강(2026-12-05)이 미수락 입증의 저널 일치 기록을 미출시 0156으로 더했다. `agent_progress_checkpoints`의 두 열과 CHECK, api 열 읽기 세 건이다. 같은 조건의 `recheck-postgres.sh`에서 Up→Down→Up 뒤 업무 표 141개 모두 RLS·FORCE였고 복합 FK는 241개였다. 조건부 쓰기 역할·표 133쌍, 등록 TSV 차이 0, 02 A.5.1의 업무 141개·River 5개 대조, BP4 이관 재현, 덤프·복원 147표의 행 수 일치가 통과했다. 일회용 DB에서 CHECK와 열 권한도 확인했다. 일치 카운터가 카운터를 넘거나, 한 열만 있거나, 비우지 않고 카운터를 0으로 되돌리면 `23514`였다. api는 읽기만, signer는 쓰기, worker는 읽기만 됐다. 구현 쪽 이관과 동등성 검사는 아직 없다. [판정 보강](rulings/held-resolution.md#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)

| 반영 항목 | 현재 검사와 회차 검증 |
|---|---|
| 복원 대상·폐기 정책·격리·AI 계획 | 업무 표 141개와 River 표 5개의 분류를 02 A.5.1과 대조하고 업무 표의 조건부 쓰기 역할·표 133쌍을 검증한다. [ACL TSV](blueprint/verification/db-registry.tsv)는 `recovery_targets`를 ③, `agent_identity_quarantines`를 조직 범위로 등록하고 복구 조회 열과 계획 갱신 열을 포함한다. [권한 경계 검사](blueprint/verification/db-boundaries.sql)는 복구 폐기 열 열한 곳의 정책과 폐기 시각 보존을 검사한다. [이관 검증](blueprint/verification/recheck-db-upgrade.sh)의 BP4 단독에서 체크포인트 권한 4건과 자격 세대 보존이 통과했다. 6차는 위 명령의 기준 커밋·이관 목록·허용 차이로 실제 이전 DB와 새 설치의 ACL·정책·함수·색인·확장 통계를 비교한다. 정적 등록부의 일치는 실행 결과를 대신하지 않는다. 실제 역할·회차 판정은 IR1-A-01·IR5-E-01·RT-007·E2E-25에서 한다. REST-E의 `tunnel_work`·`tailnet_claim`·`spec_inventory_retirement`·`spec_route_work`·`provider_attempts`·`provider_account_verification`과 R2의 `agent_certificate_activation`·`agent_replacement_approvals`·`agent_registration`·`mfa_consumption_intent`를 이름으로 대조한다(B.13.3). |
| 체크포인트 인계·DB 자격 | [복구 인코더](blueprint/verification/checkpoint-vectors.py)로 체크포인트 전상 11건, 인계 의도 1건, 별도 위임 벡터 3건을 검증한다. 고정 JSON이 정본이며 구현은 그대로 복사해 검증한다. [덤프·복원 하네스](blueprint/verification/recheck-db-dump.sh)는 기반 역할이 없는 클러스터의 준비 자격 거부, 기반 역할을 사전 준비한 외부 DB의 복원, 복구 로그인에 먼저 CONNECT를 주는 순서를 확인한다. 실제 원격 인계·동시 `set`·호스트 손실에는 IR5-E-01을 사용한다. |
| OpenAPI·Go 경계 | OpenAPI 133경로·134작업·278스키마에서 [계약 파서](blueprint/verification/openapi-contract.py)가 양쪽 스트림 410과 격리 승인 입력, K 노드별 배치 판정을 검사한다. 생성 서버·클라이언트의 `StreamCursorGone` 타입 단언과 두 HTTP 410 왕복은 REST-A의 `02092c8`에 있다. [Go 경계 검사](blueprint/verification/go-boundaries.py)는 정확 일치·접두 일치·목록 모드, `go-boundaries.py --fixtures-only`의 시스템 호출 경로별 정상·부정 46건과 소유자 모드 상수, 연결·멀티캐스트 기호의 거부를 판정한다. 실제 그래프와 deep scan은 통합 태그를 적용한다. |

검증 범위는 청사진 v1의 DDL·실제 DB 역할 권한·정적 서명 및 생성 계약이다. §13의 제품 회차는 갱신 응답 유실·실제 역행 보고, K 다중 listener, 웹훅·폴링 경합, 빌더 규칙 유실, 공급자 값 실제 개봉, 마무리 결속과 체크포인트 원격 복제·복원을 검증한다. D-058의 키 리허설은 IR-6 D, 프리뷰 회수는 v0.4 시험이다.

## 부록 D. QA 수정 추적

| QA4 | 처리 위치 | 검증 근거 |
|---|---|---|
| BP-001 | §4.3 승인 분리·등록 지문/MFA FK, DDL | C worker H1·H2·H15, signer 승인 수정 거부 |
| BP-002 | §4.3 API 접수·Revision/빌더 증거, DDL · BP2-001 | C H7·H9·H16, 터널·백업·아티팩트 역할 양성/음성. 노드 서명 대조는 IR-2/4 |
| BP-003 | §4.3·6.3 signer 독립 읽기와 노드 체크포인트 · BP2-002 | C signer 19개 원하는 상태와 설치 조회, worker 쓰기 거부. 실제 서명 거부는 IR-2 A |
| BP-004 | §4.2~4.3 전역 예약·라우트 양방향 FK · BP2-003 | C H4·H4X 관리 예약 성공, 우회 라우트와 활성 예약 삭제·재예약 거부 |
| BP-005 | §2의 도메인 DAG·하위 패키지, arch-lint | C 정상·역방향·누락 검출 |
| BP-006 | §2·8·9 및 golangci 설정 · BP2-009·014 | C 셸·URL·직접 HTTP·원시 연결·직접 시작 거부, G204 한 지점과 억제 주석 검사 |
| BP-007 | §3.5·6.2 단일 workcodec·규범 인코딩 | C 구조 그래프·서명 벡터 |
| BP-008 | §3.2·4.4 전달과 업무 권위 분리 | C River 소스·권한. 소비자 경합은 M0/IR-2 |
| BP-009 | §13 IR-1 B 공통 계획, 부록 A | D-045 확정, M1 W17 |
| BP-010 | §6.2·6.3 서명된 대상별 리비전·단계 키·세대·조건 | C protobuf·관찰 벡터 |
| BP-011 | §6·13 D-054 선동결과 네 독립 서명 형식 | C Buf lint/breaking/generate·합성 벡터 |
| BP-012 | §5·7·8.2, OpenAPI·DDL 상태와 보호/MFA | C OpenAPI·DDL 검증, D-048·055·056·049 |
| BP-013 | §4.3·4.4 gateway·전역 RLS·표 등록 · BP2-008 | C 표 이름 실제 대조, 권한 회귀 diff 0, 수신함 UPDATE/DELETE 경계 |
| BP-014 | §8.3 순서·잠금·체크포인트·명령 | D-057 대응·DDL 왕복. 복구 리허설 IR-5 |
| BP-015 | §5.6 strict 조립·회차별 노출 목록 | C strict 생성 확인, IR1-C-01 제품 노출 시험 |
| BP-016 | §3.1·13의 planner/executor 분리 | C 런타임 계획기 간선 |
| BP-017 | §3.5 타입 소속·노드 포트 분리 | C 노드→CP 포트 거부 |
| BP-018 | §2·9 testkit·통합 시험 경계 | C 단위/통합 정상·배포 대역 거부 |
| BP-019 | §12.3·13, OpenAPI 전용 리스너 | C API 훅 조회·원문 INSERT·읽기 거부 |
| BP-020 | §4.3 전역 경로 ③ | C H5 고정 설치 소유 조회 |
| BP-021 | §13 단위별 시험 ID·보안 원장 | 06 연결 및 새 ID 등록 목록 |
| BP-022 | §4.3 확인·MFA 소비 append-only | C H12 UPDATE·DELETE 거부 |
| BP-023 | §4.3 전역 경로 ⑤ | C H8과 조직 힌트 없는 토큰 검증 |
| BP-024 | OpenAPI 라이선스·미사용 요소·Unix 서버 구분 | C OpenAPI validator·생성 |
| BP-025 | releases.phase·Mixed | C goose 왕복·OpenAPI |
| BP-026 | §2 기성 린터·Make `generate` | C 정상/부정 그래프·21개 타깃 |
| BP-027 | §12.1 업무 묶음과 기본 read 중복 등록 | C 묶음 및 고유 이름, D-046 확정 |
| BP-028 | §8.3 `--auto` 48시간·실패 잠금 | D-058과 IR-6 D 업그레이드 시험 |
| BP-029 | §13 IR-5 B/E의 조립 파일 단독 소유 | `access.go`·복구 조립 파일(`{recovery,restore,backup,checkpoint}_*.go`·`checkpoints.go`) 경계 대조 |

| B.6.12 | 계약 위치 | 검증 근거 |
|---|---|---|
| 1 | §5.1·2·5, §7 오류·커서·멱등·NDJSON | C OpenAPI·작업표 |
| 2 | §6 봉투·보고·정규화 | C Buf·벡터 |
| 3 | §12.2 DNS 전파 10분·커넥터 5분·재시도 | D-053과 상태 schema |
| 4 | §8.3 추가 전용 로그·복제·복원 잠금 | PostgreSQL 계약, IR5-E-01 |
| 5 | §4 DB 역할·마이그레이션 검사 | C H1~H17 관련 RBAC·RLS 표본 |
| 6 | §9·10 수치·러너·시험 변경 자동 표시 | C 린트 및 IR0-B-01 |
| 7 | §12.1 A.9.1의 생성과 양방향 대조 | C 작업표 및 IR0-A-01 |
| 8 | §12.1 원격 MCP audience와 내부 인가 값 | D-061·v0.7 시험 |
| 9 | §8.2 키 패턴·등급·HMAC | C 보호 기본값, IR5-A-01 |
| 10 | §3.3·8.2 작업별 MFA·소비 | C H12, IR1-B-01 |
| 11 | §8.3 업그레이드 도구 | D-058·IR-6 D |
| 12 | §12.3 기본 거부·5분 재검사·도달성 | D-052·IR5-C-01 |
| 13 | §12.1 서명 템플릿 미디어 타입·신원 | D-039·v0.4 계약 |
| 14 | §5.6·12.1 미등록 작업 비노출 | C 작업표·DR-12-10 |
| 15 | §6·8.3 D-054·057·058 정렬 | C 벡터·IR5-E-01·IR-6 D |
| 16 | §11 BOM 증거·cert-manager 핀 | C 체크섬, 지원 실증 M0·RC |
| 17 | §4.3·13 역할 쓰기·gateway 권한 | C worker·gateway 거부 |
| 18 | §13·C 실제 런타임 로그인 및 게이트 | DDL·권한/정적 벡터 동결 후 IR-1·IR-2 제품 통합 |
| 19 | §4.3·6.2·12.3 빌더 독립 확인 | C protobuf·빌더 근거 ACL, IR-4 A 작업 |
| 20 | §5.6·12.3 raw webhook과 worker HMAC | C public 경로·H6/H13 |
| 21 | §4.3·4.4 FORCE·표 등록·소비 기록 | C 업무 109표·River 5표, 권한 diff 0, H8/H12 |
| 22 | §6 D-054 11~14와 잔여 오차 | C 합성 벡터·Buf, IR2-C-01 |
| 23 | §7 인정된 권한 효력·부분 실패 | IR2-A-01·IR4-C-01·혼합 E2E-11 |
| 24 | §5·8.2 보호·일괄/대기·공개 필드 | C OpenAPI·DDL 및 IR1-B-01 |
| 25 | §3.2·4.4 세 큐/거래 포트 | C River API 및 IR2-B-01 |
| 26 | §3.5·6.2 코덱 단일 위치 | C 그래프·정규 벡터 |
| 27 | §2·8·9 지정 보안 규칙 | C lint 부정 픽스처 |
| 28 | §12.1 원격 내부 위임 | D-061·v0.7 계약 |
| 29 | §12.1·부록 A/D MCP 기본 read | C 기본/업무 묶음 |
| 30 | §13·부록 A의 공통 계획 및 DR 종결 | D-045·D-059·D-046·D-061 |

### QA4-R2 신규와 이월 항목

| 발견 | 처리 위치 | 검증 근거 |
|---|---|---|
| BP2-001 | §4.3 및 DDL의 터널·백업 목적지·아티팩트 권한 | C H16f~i, A-X1·X2·A-H16-artifact·W-H16-artifact·W-artifact-observed |
| BP2-002 | §4.3 signer 열 최소 권한 | C S-need 19·H5-signer·S-rev, H14의 표시 사본 읽기 거부 |
| BP2-003 | §4.2~4.3 라우트와 전역 호스트 예약의 지연 복합 FK | C H4-3 제약 즉시 검사 및 H4X의 두 역할 중복 거부·활성 행 유지 |
| BP2-004 | §4.2~4.3 활성 할당 복합 FK·단계 대상 불변과 signer 대상 재계산 | C W-X1 FK 거부·W-X2 ACL 거부. 실제 signer 재계산은 IR2-A-01 |
| BP2-005 | §3.4·8.2 암호문 접수, DDL, DR-12-11 | C worker 암호문·가입 기록 쓰기 거부. IPC 통합은 IR-5 A/C |
| BP2-006 | §6.2 모든 repeated 키와 정렬·중복 판정 | C 다중 슬롯·두 조건 비정렬과 중복 벡터 |
| BP2-007 | §13 회차별 단독 편집자, IR-2 B PostgreSQL 파일 | 경로별 소유 행렬 대조 |
| BP2-008 | §4.3~4.4·6.3 수신 처리 표시, 보고 원문, 자격 열, 02 대조 | C 처리 표시 일회·BP3-003의 조건부 정리·자격 해시 거부, 표 114개 대조 |
| BP2-009 | §8.1 및 golangci 지정 원시 연결·직접 프로세스 규칙 | C Dial/DialContext·SMTP/RPC/proxy·StartProcess·Exec 계열 부정 |
| BP2-010 | §5.5 CLI와 OpenAPI 별칭 | C 계약 검사가 다단계 3개만 허용. status는 getAccess |
| BP2-011 | §6 proto 단일 등록·서명 대응표 및 아래 02 A.11 인계 | C Buf descriptor/생성과 필드 인벤토리. 02 등록은 IR-2 시작 전 |
| BP2-012 | §5.6 생성·Redocly 설정 파일 | C strict 생성·빌드, 양쪽 StreamRecord, 컨텍스트 한 곳만 미사용 제외 |
| BP2-013 | §6.2 입력/서명 전상 구분, 고정 hex | C 22개 고정 전상·digest/서명 검증 |
| BP2-014 | §8.1·9.2 단일 G204 예외와 주석 검사 | C 예외 승인/누락/다른 파일/블록/지시문 대조 |
| BP2-015 | §4.3 멤버십 revoke 거래, API 열 권한 | C 폐기 시각과 revocations 원자 기록, 역할 변경·DELETE 거부 |
| BP2-016 | §1·3.3·3.5·4.1 시계·ID·대역·enum·코덱 소유 | C 구조 게이트 및 선언 소유 대조 |
| BP2-017 | §5.6 oasdiff 심각도, 조회 클라이언트 미지 enum 처리 | C 응답 enum 추가 WARN·기준 대비 ERR 0 |
| QA5-002 | §5.5 CLI 공통 명령 | BP2-010과 같은 계약 패리티 및 유일성 |

### B.6.12 31~52행과 QA3 후속

| 결정/발견 | 계약 위치 | 검증 근거 |
|---|---|---|
| 31 · QA5-001 | §6 hello·서명 메시지 정본 proto | C Buf와 D-054 대응표, 02 A.11 인계 |
| 32 · QA5-002 | §5.5 status 별칭 분리 | C CLI 작업 유일성 검사 |
| 33 · QA6-001 | §5.1·5.3 OpenAPI AccessStatus/getAccess | C 필수 7개 필드·관리 상태 명령 |
| 34 · QA6-003 | §5.3 getOnboardingStatus/OnboardingStatus | C Unix 정책·MCP 제외 |
| 35 · QA6-004 | §5.3·12.1 toolset 교차 소속과 한 번 등록 | C 생성 작업표와 99개 고유 이름 |
| 36 · QA6-005 | OpenAPI Scope와 02 A.5 | C 33개 값 양방향 대조 |
| 37 · QA6-007 | §5.2 CLI·MCP 열과 호스트 전용 오류 | C 표 구조 검사 |
| 38 · QA6-009 | §5.5·12.1 레코드·기능 ID 확장 | C JSON Schema/NDJSON 예제와 작업표 |
| 39 · QA6-008 | §5.5 secret set/--from-stdin | 02·05 등록 철자와 명세 요청 대조 |
| 40 · D-069 | §6·13 봉인 키/전달/교체 | C DDL·Buf·정적 결속 벡터, IR-2 A와 IR-5 A 통합 |
| 41 · D-071 | §4.2·6·8.3과 IR-5 E | C Held 응답/ACK 정적 증거, CH-26·D-057 |
| 42 · D-052 | §12.3·13 tailnet 격리 가입·실패 정리 | IR-5 C 방화벽·탐침·로그아웃·피어 회수 |
| 43 · QA9-010 | §8.2 Superseded 요청 주체·종류·범위 | IR4-C-01 다른 주체 대기 계획 유지 |
| 44 · D-047·D-015 | §6·12.2 서명 K 주소, OpenAPI·DDL 승인된 주소, §13 K 배치 미지원 | C 서명·권한 벡터, IR-3 B와 IR-5 C의 주소 판정 및 F-PLC-009 효과 0 |
| 45 · D-051 | §12.3·13 모의 Git/CI와 실제 tailnet CI | IR-4 A 모의 범위, IR-5 C 실제 노드 회수 |
| 46 · D-070 | §3.1·14 라우트별 연결 지점, v0.4 공개 | C v0.1 경로/표 등록에서 증표 제외 |
| 47 · M0 A | §4.2·11 PostgreSQL 18, 18.7 digest | C 실DB 버전과 DDL 왕복 |
| 48 · M0 A | §3.2·4.4·7·11·14 River 확정 및 구조 예산 | C 큐 역할/표 시험, IR2-B-01 강제 종료 실측 |
| 49 · M0 B | §5.5~5.6·11 OpenAPI 3.1.0 및 strict 생성기 | C 생성·빌드·예제, M0 flush 증거 |
| 50 · M0 C | §3.1·9·10·11·부록 A 자체 검증 조합 | M0 발급/갱신·HTTPS·digest, 각 K RC 재현 |
| 51 · M0 A | §9.3·13 DB/worker 측정과 4역할 QR-11 | M0 기존 측정·IR-2 D 신규 실측 |
| 52 · M0 B | §2·11 제한 HTTP 및 공급자 어댑터 경계 | C arch/보안 린트, M0 합성 재생 |
| B.7.12 · QA9-009 | 머리말·§14 D-069~071 적용/동결 시점 | 00 D-001~071·B.6.12 대조 |
| QA9-005 | §5.3·12.1·부록 A v0.1 일괄 승인/Held 해제 | C OpenAPI 두 경로·사람 정책·MCP 제외 |
| QA9-006 | §5.3 `local-operator` | C Unix 전용 상태 작업·관리 소켓 제외 |
| QA9-008 | OpenAPI·DDL `cp-history-regressed`, §8.3 | C 실제 응답 예제·잘못된 상태 조합 검사, CH-26 |
| QA9-011 | §3.2·4.2·4.4·11·12.1·14 | M0 A/B/C 확정 핀과 생성·권한 재검증 |
| QA10-001 | §13 v1 동결과 IR-n 제품 시험 게이트 | C 실제 DB/정적 벡터, 후속 IR-1·2 시험 식별자 |

### QA4-R3와 결정 로그 후속

| 발견 | 처리 위치 | 검증 근거 |
|---|---|---|
| BP3-001 | §4.4·12.2, DDL `tunnels`, OpenAPI `TunnelStatus` | T-1~12. 완료 전 삭제·교차 조직·worker 삭제·잔여 라우트 거부, API 마무리·같은 그룹 재생성 |
| BP3-002 | §4.4·12.2, DDL `routes`·`dns_records`·호스트 예약, OpenAPI `RouteStatus` | R-1~14. 기존 소유 기록이 있으면 삭제·모드 전환 거부, 소유 DNS 정리 뒤 전환·호스트 재사용 |
| BP3-003 | §4.3~4.4·6.3, DDL 수신함 처리·보존 정책 | I-4·9~16. 24시간 지난 처리 행만 삭제, 최근·미처리·다른 조직 및 검증 영수증 보존 |
| BP3-004 | §3.5 모델의 IR-1 C 편집권과 §13 공유 파일 행렬 | 계획 로직 IR-1 B와 공통 모델 IR-1 C의 소유 대조 |
| BP3-005 | §1 초안 이관표, §5.6 생성 | 서버·클라이언트 생성 설정의 이름과 실제 빌드 대조 |
| BP3-006 | §2·8.1, arch-lint·golangci·예외 검사 | main의 `6a42773`·`df31792`·`027447d`·`46dec98` 대조. 통합 적합성·공급자 송신 포트·PostgreSQL 허용과 signer 직접 생성물/통합 교차 거부 |
| BP3-007 | §8.1, golangci 패킷·시스템 호출 규칙 | `ListenPacket` 두 경로와 `syscall.Socket`·`unix.Connect` 부정 픽스처 |
| BP3-008 | §4.3 signer 동작별 열, §13 IR-2 A, DDL 열 권한 | S-need와 G-1~9 실제 역할. 실행 관측이 서명 권위를 바꾸지 않는 시험은 IR-2 A |
| BP3-009 | §6.2 합성 X25519·재봉인 입력과 벡터 | Go 독립 정규 인코더의 두 봉인 키·RETURN·DeliverSecret 재현 |
| BP3-010 | §3.3 별도 선언, §3.5 타입 소속 | backend의 `ports` 타입 별칭 및 `platform/{clock,id}` 원본과 명세 대조 |
| IR-1 통합 저장소 포트 | §2 의존 도식·표 | QA4-R3 보관판의 정상·역방향 픽스처를 당시 설정으로 확인했다. 현재 원칙 대조는 B.6.12 132행을 따른다. |
| R1·R4 인증 계약 이관 대조 | §5.1·8.2, `SessionRotated`·`StepUpIntent` | R1 `4e9c51e`·`7a65a86`의 세션 회전과 D-050 공개 경고, D-049 3·5항과 D-061·B.6.12 63행의 일괄 승인 MFA. 백엔드 대비 인증 차이 0과 JSON Schema 양성·음성을 확인했다. |
| IR-5 E 복구 쓰기 권한 | §4.3~4.4·8.3, `0001_init.sql`·ACL 등록부 | 복구 상태의 설치 범위 SELECT와 조건부 전진, 네임스페이스 예약 충돌 갱신, 폐기·상태 열의 WHERE·RETURNING 검증. 재발급 판정 읽기는 단계·세대·대상 밖 0행이다. 비상 해제 단계 밖과 공급자 계정이 가리키지 않는 버전의 폐기는 0행이고 폐기한 버전은 시각을 유지한다. |

| B.6.12 행 | 계약 위치 | 검증 근거 |
|---|---|---|
| 53·54 | §13 (가)/(나), §4.3 원하는 상태 | QA4-R3 실제 DB worker H16·API 양성, 제품 통합 게이트 |
| 55·56·57 | §4.3~4.4·6.3, BP3-001~003·008 | signer G, 라우트/예약 R, 수신함 I 및 실제 ACL |
| 58·59 | 부록 A DR-12-11, §4.3·8.2 gateway IPC 및 공급자 접수 | gateway DDL 외부 접근 거부와 worker 발급 자료 쓰기 거부 |
| 60 | §6.1·13, `agent_return_challenges` | 복귀·교체 정적 벡터, IR-2 A 재전송·대체 확인 |
| 61·62 | §4.4·6.3·8.2~8.3, DDL 발급 잠금과 임시 소비 | L-1~5·S-1~11, 이전 CP 봉투·ACK 벡터, CH-26 |
| 63·64·65·66·67 | §5.3·12.1·14, 부록 A/D | 현재 작업·정책·교차 묶음과 등록 인계 |
| 68 | §5.2·8.3·13, 체크포인트 위치 DDL | 새 오류·호스트 명령 대조, IR-5 E 첫 백업·업그레이드 |
| 69·70·71 | §7·12.2~12.3·13~14 | v0.3 실행 원장, IR-5 C DNS·피어 격리, v0.4 회수/교환 경계 |
| 72·73·74 | §2·4.1·8.1·9.2·11·13, arch-lint | Runquill 라벨과 회차 action, testkit 허용 간선, ASCII 검증 |
| 75·76·77·78 | §3.1·5.2·6.2·8.1·9.3·13, proto·OpenAPI | 서명 헬스 벡터, CT-HC-01·CT-VOL-01·런타임 거부 분류 |
| 79·80 | §5.5·7·12.1, OpenAPI·DDL | 128개 CLI 흐름, 이름 조건부 응답과 승인 digest, IR-6 확인 불일치 |
| 81·82 | §3.1·12.2~12.3·13 | IR3-B-01 다른 네임스페이스 부착·거부, 공급자 3xx/Location 합성 재생 |
| 83·84·85 | §6.1~6.2·12.1, proto의 예약 필드 | 갱신·poll·복귀 정적 증명, MCP 99개 투영과 충돌 0 |
| 86·87 | §5.2·5.5, OpenAPI | 길이 0 값과 `firstAvailableCursor`의 코드별 조건 |
| 88 | §4.4·12.3·13, 웹훅 DDL | W-1~9 검증 전후 중복·7일 정리·관측 전이 멱등. IR-4 A 실제 HMAC·head 대조 |
| 89·90 | §11~13 | 공개 pull·사설 차단 준비 기준, IR0-A-01·IR1-C-01·CT-GEN-01의 회차 대조 |
| 91 | §4.3·5.2·12.2, `route_dns_challenges`, OpenAPI `RouteOwnershipChallenge` | TXT-1~9 실제 역할 및 대기/결속 응답 형태. 권한·공용 DNS 검증은 IR-5 C |
| 92 | §3.4·4.4·12.2·13, `routes.pending_*`와 `RouteStatus.pendingExposure` | EDGE-1~6 역할·계정·이전 경로 유지. CT-EDGE-01은 IR-5 C에서 batch·TTL·복원 확인 |
| 93 | §3.1·13, `work.proto`의 K 단계·기대 기존 리비전 | 독립 정규 입력 벡터 2개 및 IR-3 B/IR-4 B의 CT-LC-03 |
| 94 | §6.3·D-054 대응표·13, `agent.proto`의 관찰·영수증 설명 | 생성 라벨과 마지막 성공 저널의 구별. IR-4 B CT-LC-02에서 컨테이너·라벨 유지와 서명 상태 전진 |
| 95 | §4.2~4.4·8.3·13, `roles.sql`·`0001_init.sql`·카탈로그/ACL | 실제 백업 로그인과 `pg_dump`·격리 복원, 권한·부정 판정. 제품 리허설은 IR-5 E |
| 96 | §8.3, `recovery_checkpoint_entries.subject_ref`·형식 CHECK | [고정 전상](blueprint/verification/checkpoint-preimages.json) 10건, 실제 DB CP-1~3. 전체 키로 재적용·부재 행 감사 시험은 IR-5 E |
| 97 | §4.3~4.4·8.3, `recovery_states` RLS·ACL과 `AccessStatus` | DR-1~21 설치 범위 조회·조건부 전진·역할 거부·잠금. 제품 재시작과 CH-26은 IR-5 E |
| 98 | §8.1·11·13, egress 권한·S3 SigV4 | IR5-E-01의 권한·다이얼 및 서명 동등성, 시험 S3 PUT·GET |
| 99 | §5.3·7·13, `OperationStatus.reason` 및 `operations.reason` | HLD-1~3, JSON Schema 양성·음성, 새 enum은 oasdiff WARN. CH-23·IR4-C-01에서 재등급·우선순위·해제 승인 확인 |
| 100 | §3.1·10.2·13, Deployment·Service 계획기와 VAP | IR3-B-01의 동일 금지 픽스처, 권한 0, 환경에 있는 Gateway·TLS Secret 거부 |
| 101 | §3.1·5.2·11·13, `verifyCluster` | OpenAPI 422 응답, IR3-B-01에서 하한·VAP v1·정상성·권한·서버 dry-run 확인 |
| 102 | §4.3~4.4·13~14·부록 A, 승인 Operation 결속 거래 확정 | H4-4b·R-1·4·10·12~16·T-5·6·11~12. IR-5 B·C는 다른 작업·세대의 효과 0과 같은 작업의 반복 마무리를 검증 |
| 103 | §4.3·6.1~6.2, `agent.proto`와 `work.proto` | `rollout.restart`, 새 필드 13·8과 `RESTART` 3, Buf FILE·WIRE_JSON과 독립 전상 32건 |
| 104 | §3.1·6.3·13, Docker 인스턴스 선택과 K 템플릿 교체 | IR-3 A·B의 CT-LC-06 정상·실패 어댑터 사례 |
| 105 | §4.4·5.3·7·13, `RestartPlan`, 발급·적용 순번 DDL | RS-1~9 역할·형식과 OpenAPI 위험 설명. 제품 직렬화·위험 재평가·교체 증거는 IR-4 B·C의 CT-LC-06·CH-23 |
| 106 · QA13-002 | §3.1·13 및 OpenAPI `ClusterPlan.gatewayListener`와 `verifyCluster` | C 필수 `SectionName`·생성 및 의도한 동결 전 호환 변경 1건. IR3-B-01 다중 listener의 HTTPS 성공·HTTP 앱 도달 0 |
| 107 · QA13-003 | §6.3·13, `HistoryRegression.previous_envelope = 6` | C 기존 wire와 원본 CP 봉투 서명·범위·자원 세대 벡터. IR2-C-01·CH-26의 실제 보고 검증과 다른 자원·세대 거부 |
| 108 · QA13-004 | §6.1~6.3·13, 미인수 재전송과 인수 확정부터 30초(B6-04 보강) | C 정적 `certificate-renewal` 서명. IR-2 A·C는 발급 직후 단절·동일 serial·잘못된 challenge를 실제로 시험한다. |
| 109 · QA13-005 | §3.4·4.4·8.2·13, apply의 공급자 재료 버전 사전 결속 | IR5-A-01·IR5-C-01 실제 개봉·재접수·다른 단계/버전·다른 암호문 보류 |
| 110 · QA13-006 | §4.3~4.4·12.3·13 및 `trigger_observations`·`trigger_observation_heads` | W-1~9·TRG-1~15의 실제 DB 경계, 전이 3개와 Operation 3개, 02 A.5.1 이름 대조. CH-12가 실제 웹훅·폴링 경합을 시험한다. |
| 111 · QA13-007 | §11·13, 네임스페이스 필터와 별도 VM 호스트 송신 경계 | IR4-A-01·RC pull과 `RUN`의 규칙 교체·유실 주입, 금지 수신기 도달 0·취소·정상 재개 |
| 112 · QA13-008 | §8.3·13, D-058 키 배치 임시안 | 사용자 확인 뒤 IR-6 D 착수 전 확정. UP-F-09의 분실·침해 리허설 |
| 113 · QA13-001 | §14, 에지 프리뷰 프록시의 열린 연결 회수 | v0.4 ADD-PRV 동결 범위. E2E-07 기존 연결과 새 접속을 검증한다. |
| 114 · QA12-003·004 | §4.3~4.4, 노드 결속과 설치 세대 전이 | 기존 역할 GRANT와 W-1~7 웹훅 보존 판정 |
| 115 · QA11-002·QA12-001·002·006 | §13 단위별 인수 시험 | 06 §3.4의 H17 (나)·IR0-A-01·IR3-A-01 대조, IR3-D-01 공통 셀 유지 |
| 116 · QA9-007 | §5.1 `AccessStatus` | C OpenAPI 필수 9개 중 D-050 비교 키 7개를 02 A.3과 대조 |
| 117 · 구현 질의 28 | §4.3·8.3·13, `0001_init.sql`과 ACL 등록표 68·69행 | CP-4~18의 실행 역할 판정과 ACL 차이 0. IR5-E-01에서 원격 분기·자격 회전·복원 뒤 로그 잇기를 제품 경로로 확인한다. |
| 118 · 구현 질의 31 | §14 D-070 행의 시험 범위 | E2E-07에서 회수·동기화 단절·세대 변경·세션 만료 때 열린 연결의 양방향 전달 0건을 확인한다. |

### 설계 QA 5차와 구현 질의 33

| B.6.12 행 | 처리 위치 | 검증 근거 |
|---|---|---|
| 119 · QA16-001 | §4.3·§8.3, `0001_init.sql`·`db-registry.tsv` | 실제 복구 역할의 세 폐기 열·범위·시각 보존과 NULL·비밀 열·INSERT·DELETE 거부 |
| 120 · QA16-002 | §4.3·§4.4·§8.2~8.3, `recovery_states` | DB 역할의 단계·세대 대조와 읽기 경계. IR5-E-01에서 제품의 단계별 제한 실행을 확인한다. |
| 121 · QA16-003 | §1·§4.2·§4.4·§8.3, 설치 SQL ①~③ | SET 사전 점검과 비-superuser 외부 복원, 역할·ACL·RLS/FORCE·조직별 행 수 |
| 122 · QA16-004 | §4.4·§6.2·§8.3·§13 | CH-26의 발급 즉시 정지, 최대 30초 안의 실행 정지와 호출 직전 지연 |
| 123 · QA16-005 | §4.3·§12.3·§13, 관측 head DDL | TRG의 펜스 발급·만료·인수·재조회·ETag 보존·A→B→A, CH-12 제품 경합 |
| 124 · QA16-006 | §8.2·§13, `operation_steps.provider_attempt_started_at` | IR5-A-01·IR5-C-01 접수 커밋 전후 중단과 어댑터별 재발급 |
| 125 · QA16-007 | §14 D-070, v0.4 ADD-PRV | E2E-07 이전 순번·다른 digest·에지 재시작 |
| 126 · QA16-008 | §3.1·§6.2·§13, `work.proto`와 벡터 | K 필수 라벨 결속, CT-SCALE-01의 실제 노드와 제약 계획 거부 |
| 127 · QA16-009·32-1 | §5 배치 설명, OpenAPI와 MCP·CLI 투영 | Docker·K·Swarm 응답 형태와 CT-SCALE-01의 세 표면·슬롯 순서 |
| 128 · QA16-010 | §4.3·§8.3·§13, 자격 세대 DDL·ACL | IR5-E-01 자격 전환 경계, worker 세대 조회와 API 제한 |
| 129 · QA15-002·007·QA14-004·005·BP4-003 | §4.3의 ③행, §5.4, §13과 부록 C | 릴리스 발췌, IR3-D-01·IR5-E-01, 독립 QA 기대값 기록과 복구 로그 추가 전용 시험 |
| 130 · QA15-003·32-2 | §5.5, OpenAPI `StreamCursorGone` | 로그·진행 스트림 양쪽 410의 다른 코드·커서 누락 거부 |
| 131 · BP4-001·002 | §4.4·§8.2·§13과 부록 C, DDL·[이관 픽스처](blueprint/verification/db-round5-upgrade.sql) | 공급자 암호문 digest 접수, 구현 0004 대응, 체크포인트 역할 권한 가산 이관 및 카탈로그 동등성 |
| 132 · QA14-001·002 | §1·§2·§8.1과 부록 C, `go-boundaries.py` | 실제 설정과 Go 그래프, 상수·파일·소켓 판정. 두 설정의 정본은 구현 저장소에 있다. |
| 133 · 32-3 | §1·§8.2~8.3·§13 | CP 비밀 키 생성·회전·백업, IR5-A-01 파일 권한, E2E-13 복원한 키로 값 개봉 |
| 134 · 33 | §1·§3.1·§4.1·§13 | CT-LC-03 소유 UID와 EndpointSlice 집합, 서명 관측 및 참조 픽스처 응답 대조 |

### 설계 QA 6차

B.13의 축소 재QA가 v1 동결 조건이다. B.13.1 54행의 이전 지시는 §4·§5·§8에, 55행의 새 지시는 이 본문과 부록 C의 파일별 검사에 반영했다.

| B.13.7·B.13.8 행 | 반영 위치 |
|---|---|
| 1 · R6DV-011 | §8.3 백업 전 펜스, 종료 커밋, 진행 파일의 갱신·정리 |
| 2 · R6DV-011 | §8.3 잠금 원인의 우선순위와 실패·진행 중 표시 |
| 3 · R6DV-016 | §8.3 검증한 릴리스 알림 파일과 API 투영 |
| 4 · R6DV-005 | §8.3 자동 적용 보류, 서명된 회수, 수정 릴리스 |
| 5 · R6DV-008 | §8.3 후보 digest 재확인, 고정 명령과 내장 이관 SQL |
| 6 · R6DV-017 | §8.3 보호 브랜치의 릴리스 신원·OIDC 발급자 정확 일치 |
| 7 · R6DV-010 | §4.4 업그레이드 보류 중 API 허용 쓰기와 복구 게이트 이관 순서 |
| 8 · R6DV-015 | §11 sigstore v1.11.3·x/mod v0.42.0 |
| 9 · R6DV-015 | §11 전이 모듈 대조, [모듈 핀 검사](blueprint/verification/check-module-pins.sh)와 CI 이관 |
| 10 · R6DV-011·016 | [AccessStatus](blueprint/openapi.yaml)의 버전 알림 쌍과 진행 중 잠금, [계약 검사](blueprint/verification/openapi-contract.py)의 동시 제공·길이 검증 |
| 21 · R6CR2-002, RSSR-001·002 | §8.2 Argon2id 작업 영역의 유휴 반환과 동시 해시 상한 |
| 22 · R6CR2-002 | §9.3 「M0 참조 자원」의 세 표본 판정, §13 IR-2 D의 QR-11 측정 조건 |
| 26 · AUDR-003 | §5.1 폐기 자격 401의 창별 첫 사건·나머지 행, 1분 요약의 유실과 기동·종료 행·유실 표지 |
| B.13.8 2행 · QR-11 유휴 질의 | §9.3 「M0 참조 자원」의 300ms 표본·시점 최댓값·DB 256 MiB 합격 조건과 주기 작업 제한. 주기 작업의 허용·꺼짐·금지 분류와 금지 활동이 기록된 실행의 무효 판정은 D-010의 유휴 창 해석을 따른다. |
| B.13.8 5행 · RESTBR2-006 | [OpenAPI](blueprint/openapi.yaml)의 `PlacementExplanation.available`, `PlacementDelegation.nodes`, `PlacementNodeDecision` |
| B.13.8 6행 · RESTBR2-006 | [계약 검사](blueprint/verification/openapi-contract.py)의 관측 없음·상한·이름순·적격 사유 양성·부정 사례 |
| B.13.8 7행 · RESTBR2-006 | §5.5 배치 설명의 K `delegated` 출력과 `available`·`eligibleNodeCount` 정의 |
| B.13.8 11행 · 9행 반영 관찰 | §3.1 K의 필수 라벨 계획 검사와 Ready·cordon·taint의 배치 설명 사유 |

### 구현 이관 영향 파일

| 단위 | 기준 파일·이관 위치 | 동반 확인 |
|---|---|---|
| R1-A | [역할](blueprint/schema/roles.sql)·[DB 권한](blueprint/schema/database-access.sql)·[빈 스키마](blueprint/schema/new-install-schemas.sql) → `backend/db/`, [새 설치 정본](blueprint/schema/0001_init.sql)·[가산 이관 픽스처](blueprint/verification/db-round5-upgrade.sql) → 기존 DB 마이그레이션의 동등성 기준, [카탈로그 SQL](blueprint/verification/db-registry.sql)·[ACL TSV](blueprint/verification/db-registry.tsv)·[권한 경계](blueprint/verification/db-boundaries.sql)·[수명주기](blueprint/verification/db-lifecycle.sql)·[추가 DB 판정](blueprint/verification/db-round4.sql)·[백업 ACL](blueprint/verification/db-backup-acl.sql) → `backend/test/integration/postgres/testdata/` | 이미 적용한 DB는 §4.4의 가산 이관을 사용한다. 기존 구현 0004의 공급자 암호문 digest 정의는 청사진 정본에 포함한다. |
| R2-B | `backend/db/queries/steps.sql`·`backend/internal/gen/sql/` 및 발급 잠금 계약을 읽는 PostgreSQL 어댑터·역할 시험 | 이전 영수증/큐 변경과 함께 `writes_locked` 판정을 이관한다. |
| R2-C/IR-3 A·B/IR-4 B | [agent.proto](blueprint/proto/codename/agent/v1/agent.proto)·[work.proto](blueprint/proto/codename/agent/v1/work.proto) → `backend/api/proto/codename/agent/v1/`, [에이전트 전상](blueprint/verification/agent-preimages.json) → 에이전트 계약 시험, `backend/internal/gen/agent/v1/`·`backend/internal/workcodec/` | K 준비·전환·재시작 단계와 Docker 인스턴스 교체·은퇴를 생성물과 런타임/롤아웃 픽스처에 반영한다. |
| IR-2 A·C / IR-5 E | [agent.proto](blueprint/proto/codename/agent/v1/agent.proto)의 기존 `previous_envelope = 6`, `backend/api/proto/`·생성물·`backend/internal/workcodec/`·`backend/internal/cp/signer/` | signer가 보고 범위·자원 세대를 비교한다. IR2-C-01과 CH-26의 실제 보고를 연결하고 인증서 재인수를 §6.1대로 검증한다. |
| IR-3 B | `backend/internal/{runtimeplan,adapters}/kubernetes/`, `backend/deploy/helm/kubernetes/connector/`, `backend/test/integration/kubernetes/` | D-029의 계획기·VAP 공통 판정, 승인 `gatewayListener`와 `sectionName` 결속, `cluster verify` 하한·TLS·권한·다중 listener를 확인한다. |
| IR-4 A | [0001_init.sql](blueprint/schema/0001_init.sql), `backend/internal/{domain/supply,cp/rest/hooks,adapters/buildkit}/` | 웹훅·폴링을 `trigger_observation_heads` 접수로 합치고 CH-12와 별도 VM 호스트 송신 경계의 IR4-A-01·RC를 연결한다. |
| IR-4 B·C / 계약 소유 D | `backend/internal/domain/{releases,plans/deploy}/`, `backend/test/integration/{rollout,plans}/`, `backend/internal/gen/{sql,openapi}/` | 재시작 발급·적용 순번과 위험 하한, 단계 재등급·해제 등급을 구현하고 DB·REST 계약을 재생성한다. |
| IR-3 D·IR-4 D·IR-5 E | [openapi.yaml](blueprint/openapi.yaml) → `backend/api/openapi/openapi.yaml` | §13 소유 순서에 따라 `ClusterPlan.gatewayListener`·`verifyCluster`·보류 사유·TXT·노출 전환·복구 DTO를 같은 계약에서 생성한다. |
| IR-5 A·B·C | `backend/internal/{domain/routing,domain/providers,adapters/secrets,adapters/cloudflare,transport/cpipc}/`, `backend/test/integration/{secrets,routing,providers}/` | 공급자 재료의 승인 버전 접수, ACME·탐침·노출 전환과 승인 Operation의 API 마무리를 제품 경로로 시험한다. |
| IR-5 E | [복구 체크포인트 전상](blueprint/verification/checkpoint-preimages.json)·[덤프/복원 검증](blueprint/verification/recheck-db-dump.sh) → `backend/test/integration/backup/`, `backend/internal/domain/recovery/`·`backend/internal/adapters/backup/`·`backend/internal/transport/egress/`·`backend/internal/cp/local/recovery/` | root 백업 실행·격리 복원, 단계 영속화, 정규 주체 참조, SigV4 권한 일치 증거를 제품 경로로 연결한다. |
| IR-1 A·IR-2 A·IR-5 E · B.13 | [DDL](blueprint/schema/0001_init.sql)·[ACL TSV](blueprint/verification/db-registry.tsv) → 가산 이관과 역할 시험. `backend/deploy/roles/README.md`는 §1·§4의 로그인·권한 계약을 이관한다. | ③의 `recovery_targets`·열 읽기와 폐기 정책, D-054의 `agent_identity_quarantines` 권한, 키 파일·복구 로그인 적용을 대조한다. |
| IR-5 E · 질의 28 | [초기 DDL](blueprint/schema/0001_init.sql)·[ACL 등록표](blueprint/verification/db-registry.tsv)·[역할 시험](blueprint/verification/db-round4.sql)을 이관한다. `backend/internal/domain/recovery/{replication,restore}.go`, `backend/internal/adapters/backup/s3.go`, 로컬 체크포인트 명령과 worker 조립을 맞춘다. | `Replicate`는 worker에 연결하고 진행 위치는 ③ 밖에 둔다. `PutCheckpoint`는 기존 순번 확인 또는 조건부 쓰기를 사용한다. `Replay`의 거래 포트에 검증한 항목 쓰기를 추가한다. 로컬 `set`·`verify`는 위치와 자격의 한 거래 세대 전환, 끝 순번·digest 대조, 삭제 권한 경고를 §8.3대로 수행한다. |

DDL의 검증 호출부는 [recheck-postgres.sh](blueprint/verification/recheck-postgres.sh), [recheck-db-upgrade.sh](blueprint/verification/recheck-db-upgrade.sh), [recheck-db-dump.sh](blueprint/verification/recheck-db-dump.sh), [recheck-qa4-r2.sh](blueprint/verification/recheck-qa4-r2.sh), [recheck-qa4-r3.sh](blueprint/verification/recheck-qa4-r3.sh)다. 부록 C의 6차 명령은 새 PostgreSQL 18.7의 다섯 정본 DDL에 대해 설치 왕복과 카탈로그·등록부 대조, 덤프 복원을 실행한다.

### 타 문서 반영 필요

| 근거 | 타 문서에 남은 조치 |
|---|---|
| BP2-008 · BP3-001~003·008 | 02 A.5.1에 마무리·보존·잠금·임시 소비·웹훅·signer 열 권한을 실제 TSV에 맞춰 기록한다. 03·05·06·09에 정리·호스트 재사용·앱 이름 보존과 IR-2/5 통합 기준을 연결한다. |
| BP2-011 · D-054·D-069·D-071 | 02 A.11의 와이어 인벤토리를 proto descriptor와 대조한다. `CertificateRenewal`, `EnrollmentPoll`, `SealingKeyBinding`, `HistoryRegression.previous_envelope`와 `BackendHealth`는 02에서 확인했다. IR-2 선동결에 데이터 스트림의 양방향 프레임과 등록·갱신 예약 번호를 포함한다. |
| DR-12-11 · BP2-005 | D-059 8항 확정의 암호문 IPC와 역할별 합격 조건을 02·03·09에 대조한다. |
| QA9-001·005 | 현재 02 A.9.1의 일괄 승인·Held 해제는 v0.1 등록이다. 06은 사람 전용 두 작업의 MCP 제외와 라우터 정책을 대조한다. |
| QA9-003 | 02 A.9.1에 후속 v0.2~0.7 조회 도구 9개의 기본 `read` 소속을 적는다. 06은 기본·선택 합집합 및 중복 등록 0을 확인한다. |
| QA9-006 | 02 A.5의 `local-operator`와 Unix peer 자격은 등록됐다. 05·06의 설치 호스트 상태와 관리 라우터 노출을 대조한다. |
| QA9-008 · D-071 | 06 CH-26에 Held 응답 스키마·조회 가능 여부·잠금 해제, ACK 전 단절/커밋 보전 전환/실제 역행을 구분해 검증한다. 02·03은 이미 CP가 서명해 확인한 워터마크와 미전송 저널의 차이를 §6에 맞춘다. |
| QA10-001 | 00 D-059 9항은 (가)/(나)로 확정됐다. 06·09에서 같은 합격 시점과 원장 행을 연결한다. |
| B.6.12 74~90 | 02 A.3에 라우트·터널의 `pendingOperationRef`·`pendingChange`·`deleteOperationRef`와 `Deleted`를 등록한다. 03·05·06·09의 헬스/마운트·타 네임스페이스·3xx·갱신·MCP·커서·웹훅·빌더·CT-GEN-01은 00 B.8 해당 행으로 대조한다. |
| B.6.12 91~98 | 02 A.3에 TXT·대기 노출·복구 표시 필드, A.5.1에 `route_dns_challenges`·`recovery_states`와 백업 역할, A.6에 Docker 펜스 라벨, A.9에 `codename-server backup run`, A.11에 K 준비·전환 필드를 등록한다. 06의 CT-EDGE-01·CT-LC-02/03·IR5-E-01과 09 회차 분담은 00 B.8에 연결한다. |
| B.6.12 99~102 | 02 A.7·03·05·08의 새 보류 사유와 01·02·03·06의 K 하한·VAP를 00 B.8과 대조한다. 06 회귀 원장에 CH-23·IR4-C-01·IR3-B-01과 D-059 마무리 거래의 (가)/(나) 증거를 연결한다. |
| IR-5 E 상태 저장 정정 | 00 D-059 질의 22와 02 A.5.1의 ③ 조회 권한에 로컬 복구 도구의 설치 범위 전체 읽기와 API의 표시 3열을 적는다. ①의 API 예약 열 및 복구 재적용 열은 권한 등록 TSV와 대조한다. |
| B.6.12 103~105 | 02 A.6·A.7·A.11의 `codename.example/instance`, `rollout.restart`, 서명 필드와 단계, 05의 재시작 위험·결과, 06의 CT-LC-06을 00의 질의 26 반영표와 대조한다. |
| B.6.12 149 · D-054 | 02의 작업·이름 등록부에 가산 `releaseAgentQuarantine`(v0.1, CLI `agent release-quarantine`, 사람의 동작별 MFA, MCP 제외), 조회 필드와 `quarantineIncidentId`를 연결한다. 만료 복귀는 기존 `approveEnrollment`를 참조한다. |
| QA6-001·003·004·007·009, BP-021 | 06은 관리·Unix 상태와 공개 경고, 작업표/도구 조회, 오류 표 열, NDJSON, 새 IR 접두어 시험 ID를 원장과 대조한다. QA6의 알파 묶음·Scope·확장 이름은 현재 02·05 등록과 일치한다. |

QA6-005의 지적 대상 리터럴은 02 A.5에 등록됐다. `organizations:read`, `projects:read`, `projects:write`, `environments:read`, `environments:write`, `routes:read`, `providers:read`, `backups:read`, `notifications:read`, `notifications:write`, `registries:read`, `registries:write`, `sources:read`, `sources:write`, `audit:read`.

| 기존 업무별 묶음 | 기본 `read`에도 들어가는 알파 도구 |
|---|---|
| backups | `volume_claim_list`, `volume_claim_show`, `backup_policy_list`, `backup_policy_show`, `backup_list`, `backup_show`, `backup_destination_list`, `backup_destination_show`, `backup_destination_verify` |
| config | `spec_validate`, `spec_diff`, `spec_export`, `secret_list`, `secret_show`, `source_list`, `source_show`, `registry_list`, `registry_show`, `notification_list`, `notification_show` |
| routes | `route_list`, `route_show`, `route_verify`, `provider_account_list`, `provider_account_show`, `provider_account_verify`, `tunnel_list`, `tunnel_show` |
| servers | `placement_explain`, `cluster_verify` |
