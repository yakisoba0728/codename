# 의존성

Go 직접 모듈의 버전은 `go.mod`가 기준이다. Dependabot이 매주 올리므로 이 표에는 버전을 적지 않고, 모듈을 추가하거나 뺄 때만 표를 고친다. 데이터베이스·Docker·Kubernetes SDK의 제품 어댑터 사용 범위는 회차별로 늘어난다.

| 직접 모듈 | 유지보수 | 용도와 대안 | 라이선스 |
|---|---|---|---|
| `connectrpc.com/connect` | ConnectRPC | 에이전트 RPC와 표준 HTTP 통합. 별도 gRPC 런타임을 두지 않는다. | Apache-2.0 |
| `filippo.io/age` | Filippo Valsorda | 비밀값 봉투 암호화와 노드 봉인 키 재봉인. 자체 암호 구성을 만들지 않는다. | BSD-3-Clause |
| `github.com/aws/aws-sdk-go-v2` | AWS | 명시 자격과 SigV4 서명. 전역 config·자격 탐색 패키지는 쓰지 않는다. | Apache-2.0 |
| `github.com/aws/aws-sdk-go-v2/service/s3` | AWS | S3 호환 백업 저장소 요청. 제한 자격·endpoint·egress를 명시 전달한다. | Apache-2.0 |
| `github.com/containerd/errdefs` | containerd | Docker Engine이 반환한 리소스 부재를 분류한다. | Apache-2.0 |
| `github.com/getkin/kin-openapi` | kin-openapi | OpenAPI 계약·예제 검증. 제품 생성 코드와 별도로 스키마를 읽는다. | MIT |
| `github.com/go-chi/chi/v5` | go-chi | strict API 생성기의 라우터. 수동 `net/http` 경로 등록을 피한다. | MIT |
| `github.com/godbus/dbus/v5` | godbus | 빌더 호스트의 firewalld 재적재 신호 구독. D-Bus 인증과 프레이밍을 재사용한다. | BSD-2-Clause |
| `github.com/google/go-containerregistry` | Google | 로컬 출시 후보의 커넥터 OCI 이미지 구성과 루프백 레지스트리 게시. | Apache-2.0 |
| `github.com/google/jsonschema-go` | Google | MCP 도구 입출력과 OpenAPI 레코드의 JSON Schema 2020-12 검증. 자체 스키마 검증기를 두지 않는다. | MIT |
| `github.com/jackc/pgx/v5` | jackc | PostgreSQL의 트랜잭션·타입 및 실환경 왕복. `database/sql`보다 직접 드라이버 API를 쓴다. | MIT |
| `github.com/moby/moby/api` | Moby | Docker Engine 타입. 수작업 JSON 계약을 대체한다. | Apache-2.0 |
| `github.com/moby/moby/client` | Moby | Docker Engine 협상·수명 주기. 제품에서 Docker CLI 파싱을 피한다. | Apache-2.0 |
| `github.com/modelcontextprotocol/go-sdk` | MCP 프로젝트 | 로컬 MCP stdio 협상·도구 등록. JSON-RPC 프레이밍을 직접 구현하지 않는다. | Apache-2.0 / MIT |
| `github.com/oapi-codegen/runtime` | oapi-codegen | 생성 서버·클라이언트의 직렬화·바인딩. 바인딩 코드를 직접 유지하지 않는다. | Apache-2.0 |
| `github.com/opencontainers/image-spec` | Open Container Initiative | Docker에 적재할 OCI 이미지 레이아웃·매니페스트·디스크립터 타입. | Apache-2.0 |
| `github.com/riverqueue/river` | River | PostgreSQL 거래 큐의 전달·재시도·작업자. M0 A 적합성 통과, 최소 SKIP LOCKED 구현은 적합성 기준으로만 유지한다. | MPL-2.0 (원본 파일 무수정, 고지 준수) |
| `github.com/riverqueue/river/riverdriver/riverpgxv5` | River | River의 pgx v5 드라이버. 제품 거래와 같은 연결 풀을 쓴다. | MPL-2.0 (원본 파일 무수정, 고지 준수) |
| `github.com/riverqueue/river/rivertype` | River | 작업 행·재시도 정책 타입. | MPL-2.0 (원본 파일 무수정, 고지 준수) |
| `github.com/sigstore/sigstore` | Sigstore | TUF 시험의 메타데이터 서명 생성. 제품에도 go-tuf 전이 의존으로 포함된다. | Apache-2.0 |
| `github.com/spf13/cobra` | spf13 | CLI 명령 트리·도움말·플래그. 계획·인가 판단은 API가 하고 CLI는 표면만 맡는다. | Apache-2.0 |
| `github.com/spf13/pflag` | spf13 | cobra 플래그 타입. CLI 도움말이 명령의 플래그 목록을 순회해 출력한다. | BSD-3-Clause |
| `github.com/testcontainers/testcontainers-go` | Testcontainers | 통합 시험에서 이미지·컨테이너 프로비저닝을 공유한다. 개별 Docker CLI 설정을 대체한다. | MIT |
| `github.com/theupdateframework/go-tuf/v2` | The Update Framework | 플랫폼 릴리스 메타데이터 검증과 신뢰 루트 교체. | Apache-2.0 |
| `github.com/zalando/go-keyring` | Zalando | 운영체제 키링에 CLI 자격을 보관한다. 키링을 사용할 수 없으면 보호된 프로세스 입력을 사용한다. | MIT |
| `go.yaml.in/yaml/v3` | YAML 프로젝트 | YAML 계약·픽스처 파싱. JSON 사전 변환 단계를 줄인다. | MIT / Apache-2.0 |
| `golang.org/x/crypto` | Go 프로젝트 | Argon2id 암호 해시. 표준 라이브러리에 없는 KDF만 쓰고 나머지 암호는 표준 라이브러리를 우선한다. | BSD-3-Clause |
| `golang.org/x/sys` | Go 프로젝트 | 빌더의 Linux nf_tables 신호 구독과 파일시스템 여유 공간 조회. | BSD-3-Clause |
| `golang.org/x/term` | Go Authors | CLI의 TTY 확인과 비밀번호·MFA 입력의 화면 에코 차단 | BSD-3-Clause |
| `golang.org/x/mod` | Go 프로젝트 | 서명된 릴리스 버전과 최소 안전 버전의 SemVer 비교. | BSD-3-Clause |
| `google.golang.org/protobuf` | Go Protobuf | 에이전트 생성 타입·리플렉션·정규 인코딩. 수작업 프로토콜 타입을 피한다. | BSD-3-Clause |
| `k8s.io/api` | Kubernetes | Kubernetes 리소스 타입. 수동 JSON 선언을 대체한다. | Apache-2.0 |
| `k8s.io/apimachinery` | Kubernetes | 메타데이터·UID·오류·직렬화. 런타임의 API 공통 규칙을 재사용한다. | Apache-2.0 |
| `k8s.io/client-go` | Kubernetes | 제한된 자격 및 타입 기반 리소스 왕복. 제품에서 kubectl 호출을 피한다. | Apache-2.0 |
| `modernc.org/sqlite` | modernc | 노드 로컬 저널·스풀의 cgo 없는 SQLite. 에이전트 정적 빌드를 유지한다. | BSD-3-Clause. SQLite 원본은 public domain이며 전이 고지·시험 픽스처는 파일별로 SBOM에서 분류한다. |
| `sigs.k8s.io/gateway-api` | Kubernetes SIG Network | HTTPRoute·Gateway 타입과 적용 입력. 수동 비정형 객체를 피한다. | Apache-2.0 |

전이 모듈의 해결 버전과 체크섬은 `go.mod`와 `go.sum`이 기록한다. 실제 제품에서 사용하는 범위와 라이선스는 바이너리별 SBOM으로 판정하고, 통합 시험 전용 라이브러리의 합류는 배포 의존 경계에서 검사한다. Go 도구와 Redocly는 개발 도구 BOM에 속한다.

go-tuf와 sigstore가 끌어오는 전이 모듈 `github.com/sigstore/protobuf-specs`, `google.golang.org/genproto/googleapis/api`, `github.com/youmark/pkcs8`, `github.com/secure-systems-lab/go-securesystemslib`, `github.com/cenkalti/backoff/v5`는 표에 올리지 않는다. 버전은 `go.mod`가 기준이고 Dependabot이 주간 갱신 PR을 연다.

| 도구 | 유지보수 | 용도와 선택 근거 | 라이선스 |
|---|---|---|---|
| golangci-lint | golangci | 한 구성으로 dupl, gocognit, staticcheck 등 분석기를 실행한다. 개별 실행 설정의 불일치를 줄인다. | GPL-3.0, 개발 도구 예외 |
| go-arch-lint | fe3dback | 패키지 허용 간선을 선언한다. 바이너리 전체 전이 의존은 표준 Go의 `go list` 출력으로 추가 검증한다. | MIT |
| govulncheck | Go 프로젝트 | 알려진 취약 심벌의 도달 여부를 주 1회 예약 실행으로 검사한다(PR 비차단). | BSD-3-Clause |
| Syft | Anchore | 로컬 출시 후보(`scripts/release/local-candidate.sh`)의 바이너리 SBOM을 만든다. | Apache-2.0 |

`tools/versions.lock`에 청사진 §11의 도구, 런타임과 설치 아티팩트 핀을 기록한다. Go 도구는 `scripts/lab/install-tool`이 체크섬 DB를 사용하는 `go install 경로@버전`으로 설치한다. 설치 위치 `bin/tools/`는 Git 추적에서 제외된다. 레지스트리 이미지와 외부 설치 아티팩트의 다운로드는 환경 하네스가 맡는다.

MinIO 커뮤니티 포크 이미지 `pgsty/minio`(`RELEASE.2026-08-04T00-00-00Z`, AGPL-3.0)는 S3 SigV4 PUT·GET 통합 시험에서 서명을 검증하는 전용 컨테이너다. [릴리스](https://github.com/pgsty/silo/releases/tag/RELEASE.2026-08-04T00-00-00Z)

MPL-2.0 의존을 도입할 때는 고지 및 소스 제공 조건을 함께 확인한다.

웹 UI(`web/`)의 npm 패키지 버전은 `web/package.json`과 `web/package-lock.json`이 기준이다. 버전은 정확히 고정하고, Dependabot이 매주 갱신 PR을 연다. 이 표에도 버전을 적지 않는다. `web/scripts/check-licenses.mjs`가 잠금 파일 전체를 허용 목록(Apache-2.0·BSD-2-Clause·BSD-3-Clause·ISC·MIT)과 대조한다. 런타임 의존성을 더하려면 새 판정이 필요하다([웹 UI 판정 보충](docs/design/rulings/web-ui-v02.md#보충2026-12-14-react-채택)).

| 런타임 의존성 | 유지보수 | 용도와 대안 | 라이선스 |
|---|---|---|---|
| `react` | Meta | 화면 구성 요소와 상태 갱신. 직접 만든 DOM 계층을 대체한다. 라우터·상태 관리·데이터 패칭 라이브러리는 두지 않는다. | MIT |
| `react-dom` | Meta | 브라우저 DOM 렌더링. `dangerouslySetInnerHTML`은 쓰지 않는다. | MIT |
| `scheduler` | Meta | `react-dom`의 전이 의존성. 직접 가져오지 않는다. | MIT |

| 개발 도구 | 유지보수 | 용도와 선택 근거 | 라이선스 |
|---|---|---|---|
| `vite` | Vite | 개발 서버·API 프록시와 출하 번들 빌드. 내장 esbuild JSX 변환을 쓰고 React 플러그인은 두지 않는다. Vite 8은 `lightningcss`(MPL-2.0)를 끌어오므로 7을 쓴다. | MIT |
| `typescript` | Microsoft | `tsc` 타입 검사. `openapi-typescript`의 피어 의존성 범위(5.x)에 맞춘다. | Apache-2.0 |
| `vitest` | Vitest | 단위·화면 시험. Vite 설정과 변환을 그대로 쓴다. | MIT |
| `happy-dom` | happy-dom | vitest의 DOM 환경. jsdom보다 의존성이 적다. | MIT |
| `openapi-typescript` | openapi-ts | `api/openapi/openapi.yaml`에서 `web/src/api/schema.d.ts`를 생성한다. | MIT |
| `@types/react`·`@types/react-dom`·`@types/node` | DefinitelyTyped | React와 Vite 설정 파일의 타입 정의. | MIT |

개발 도구의 전이 의존성 중 허용 목록 밖은 다음 두 건뿐이다. 둘 다 `openapi-typescript` 생성기만 끌어오고, `web/dist/`에 들어가지 않는다. `check-licenses.mjs`가 경로와 정확한 버전으로 허용하고, `check-dist.mjs`가 산출물에 없음을 확인한다. 버전이 바뀌면 다시 심사한다([웹 UI 판정 5](docs/design/rulings/web-ui-v02.md#판정-5-생성기-전용-라이선스-예외)).

| 패키지 | 끌어오는 도구 | 라이선스와 판정 |
|---|---|---|
| `argparse@2.0.1` | `openapi-typescript` → `@redocly/openapi-core` → `js-yaml` | Python-2.0. 허용형 PSF 조건이고 카피레프트가 아니다. |
| `type-fest@4.41.0` | `openapi-typescript` → `parse-json` | MIT OR CC0-1.0. MIT를 고른다. |
