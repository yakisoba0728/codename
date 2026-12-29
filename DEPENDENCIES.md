# 의존성

Go 직접 모듈의 버전은 `go.mod`가 기준이다. Dependabot이 매주 올리므로 이 표에는 버전을 적지 않고, 모듈을 추가하거나 뺄 때만 표를 고친다. 데이터베이스·Docker·Kubernetes SDK의 제품 어댑터 사용 범위는 회차별로 늘어난다.

| 직접 모듈 | 유지보수 | 용도와 대안 | 라이선스 |
|---|---|---|---|
| `connectrpc.com/connect` | ConnectRPC | 에이전트 RPC와 표준 HTTP 통합. 별도 gRPC 런타임을 두지 않는다. | Apache-2.0 |
| `filippo.io/age` | Filippo Valsorda | 비밀값 봉투 암호화와 노드 봉인 키 재봉인. 자체 암호 구성을 만들지 않는다. | BSD-3-Clause |
| `github.com/aws/aws-sdk-go-v2` | AWS | 명시 자격과 SigV4 서명. 전역 config·자격 탐색 패키지는 쓰지 않는다. | Apache-2.0 |
| `github.com/aws/aws-sdk-go-v2/service/s3` | AWS | S3 호환 백업 저장소 요청. 제한 자격·endpoint·egress를 명시 전달한다. | Apache-2.0 |
| `github.com/containerd/errdefs` | containerd | Docker Engine이 반환한 리소스 부재를 분류한다. | Apache-2.0 |
| `github.com/coreos/go-oidc/v3` | go-oidc | 등록한 issuer의 메타데이터와 공개 키를 읽고 ID 토큰의 서명·발급자·대상·만료를 검증한다. | Apache-2.0 |
| `github.com/getkin/kin-openapi` | kin-openapi | OpenAPI 계약·예제 검증. 제품 생성 코드와 별도로 스키마를 읽는다. | MIT |
| `github.com/go-chi/chi/v5` | go-chi | strict API 생성기의 라우터. 수동 `net/http` 경로 등록을 피한다. | MIT |
| `github.com/go-webauthn/webauthn` | go-webauthn | 관리자 패스키 등록과 동작별 사용자 확인, RP ID·출처·서명 검증에 사용한다. | BSD-3-Clause |
| `github.com/godbus/dbus/v5` | godbus | 빌더 호스트의 firewalld 재적재 신호 구독. D-Bus 인증과 프레이밍을 재사용한다. | BSD-2-Clause |
| `github.com/golang-jwt/jwt/v5` | golang-jwt 프로젝트 | 원격 MCP의 액세스 토큰을 파싱하고 등록한 키로 서명과 클레임을 검증한다. JWT 구문과 검증 절차를 직접 구현하지 않는다. | MIT |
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
| `go.yaml.in/yaml/v3` | YAML 프로젝트 | YAML 계약·픽스처 파싱. JSON 사전 변환 단계를 줄인다. 사용자 Compose 파일은 노드 트리로만 읽고 별칭을 펼치지 않는다(`internal/domain/compose`). | MIT / Apache-2.0 |
| `golang.org/x/crypto` | Go 프로젝트 | Argon2id 암호 해시. 표준 라이브러리에 없는 KDF만 쓰고 나머지 암호는 표준 라이브러리를 우선한다. | BSD-3-Clause |
| `golang.org/x/sys` | Go 프로젝트 | 빌더의 Linux nf_tables 신호 구독과 파일시스템 여유 공간 조회. | BSD-3-Clause |
| `golang.org/x/term` | Go Authors | CLI의 TTY 확인과 비밀번호·MFA 입력의 화면 에코 차단 | BSD-3-Clause |
| `golang.org/x/mod` | Go 프로젝트 | 서명된 릴리스 버전과 최소 안전 버전의 SemVer 비교. | BSD-3-Clause |
| `golang.org/x/oauth2` | Go 프로젝트 | OIDC 인가 코드 교환과 S256 PKCE를 제공하며 설치의 HTTPS 송신 제한을 적용한 클라이언트를 사용한다. | BSD-3-Clause |
| `google.golang.org/protobuf` | Go Protobuf | 에이전트 생성 타입·리플렉션·정규 인코딩. 수작업 프로토콜 타입을 피한다. | BSD-3-Clause |
| `k8s.io/api` | Kubernetes | Kubernetes 리소스 타입. 수동 JSON 선언을 대체한다. | Apache-2.0 |
| `k8s.io/apimachinery` | Kubernetes | 메타데이터·UID·오류·직렬화. 런타임의 API 공통 규칙을 재사용한다. | Apache-2.0 |
| `k8s.io/client-go` | Kubernetes | 제한된 자격 및 타입 기반 리소스 왕복. 제품에서 kubectl 호출을 피한다. | Apache-2.0 |
| `modernc.org/sqlite` | modernc | 노드 로컬 저널·스풀의 cgo 없는 SQLite. 에이전트 정적 빌드를 유지한다. | BSD-3-Clause. SQLite 원본은 public domain이며 전이 고지·시험 픽스처는 파일별로 SBOM에서 분류한다. |
| `sigs.k8s.io/gateway-api` | Kubernetes SIG Network | HTTPRoute·Gateway 타입과 적용 입력. 수동 비정형 객체를 피한다. | Apache-2.0 |

전이 모듈의 해결 버전과 체크섬은 `go.mod`와 `go.sum`이 기록한다. 실제 제품에서 사용하는 범위와 라이선스는 바이너리별 SBOM으로 판정하고, 통합 시험 전용 라이브러리의 합류는 배포 의존 경계에서 검사한다. Go 도구와 Redocly는 개발 도구 BOM에 속한다.

웹 UI의 실제 브라우저 시험(`internal/testkit/browser`, 판정 web-ui-v02 R-6 5~7)은 새 모듈 없이 표준 라이브러리로 DevTools 프로토콜을 파이프에 주고받는다. 브라우저는 시험 의존성으로 받지 않는다. GitHub Ubuntu 러너에 깔린 Chrome(`/opt/google/chrome/chrome`)이나 `CODENAME_TEST_BROWSER`가 가리키는 실행 파일을 쓴다. Playwright와 시험 중 브라우저 다운로드는 쓰지 않는다.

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

웹 UI(`web/`)의 npm 패키지 버전은 `web/package.json`과 `web/package-lock.json`이 기준이다. 버전은 정확히 고정하고, Dependabot이 매주 갱신 PR을 연다. 이 표에도 버전을 적지 않는다(라이선스 예외만 버전으로 심사한다). `web/scripts/check-licenses.mjs`가 잠금 파일 전체를 허용 목록(Apache-2.0·BSD-2-Clause·BSD-3-Clause·ISC·MIT)과 대조한다. 런타임 패키지 목록의 원본은 `web/scripts/runtime-packages.json`이다. 런타임 의존성을 더하려면 새 판정이 필요하다([React 채택](docs/design/rulings/web-ui-v02.md#보충2026-12-14-react-채택), [UI 컴포넌트 라이브러리 채택](docs/design/rulings/web-ui-v02.md#보충2026-12-14-2차-ui-컴포넌트-라이브러리-채택)).

| 런타임 의존성 | 유지보수 | 용도와 대안 | 라이선스 |
|---|---|---|---|
| `react` | Meta | 화면 구성 요소와 상태 갱신. 라우터·상태 관리·데이터 패칭 라이브러리는 두지 않는다. | MIT |
| `react-dom` | Meta | 브라우저 DOM 렌더링. `dangerouslySetInnerHTML`은 쓰지 않는다. | MIT |
| `@radix-ui/react-dialog` | WorkOS(Radix) | 좁은 화면의 사이드바 시트. 포커스 가두기·스크롤 잠금·Escape 처리를 직접 만들지 않는다. | MIT |
| `@radix-ui/react-dropdown-menu` | WorkOS(Radix) | 조직 전환 메뉴. 키보드 탐색과 ARIA 메뉴 역할을 맡는다. | MIT |
| `@radix-ui/react-tooltip` | WorkOS(Radix) | 접은 사이드바와 아이콘 버튼의 설명. | MIT |
| `@radix-ui/react-label`·`react-separator`·`react-slot` | WorkOS(Radix) | 폼 이름표, 구분선, `asChild`(링크를 버튼 모양으로). | MIT |
| `lucide-react` | Lucide | 선 아이콘. 쓰는 아이콘만 번들에 들어간다. 손으로 그린 아이콘 파일을 대체한다. | ISC |
| `class-variance-authority` | Joe Bell | shadcn/ui 부품의 변형 클래스. | Apache-2.0 |
| `clsx`·`tailwind-merge` | Luke Edwards, Dany Castillo | 클래스 조합과 겹치는 Tailwind 클래스 정리(`cn`). | MIT |
| `get-nonce` | Anton Korzunov | Radix 스크롤 잠금이 넣는 `<style>`에 CSP nonce를 넘긴다. Radix가 이미 끌어오는 패키지를 직접 지정한다. | MIT |
| `pretendard` | Kil Hyung-jin | 한국어 글꼴. 패키지의 가변 글꼴 동적 서브셋(woff2)과 `@font-face` CSS를 고치지 않고 번들에 넣는다. 외부 글꼴 CDN을 쓰지 않는다. | OFL-1.1 |

`scheduler`(`react-dom`), Radix 내부 패키지, `@floating-ui/*`, `react-remove-scroll` 계열, `tslib`는 위 패키지가 끌어오는 전이 런타임 의존성이다. 직접 가져오지 않는다. 빌드가 번들에 들어간 패키지의 라이선스 원문을 `dist/assets/third-party-licenses-<hash>.txt`에 모은다.

| 개발 도구 | 유지보수 | 용도와 선택 근거 | 라이선스 |
|---|---|---|---|
| `vite` | Vite | 개발 서버·API 프록시와 출하 번들 빌드. 내장 esbuild JSX 변환을 쓰고 React 플러그인은 두지 않는다. 7을 유지하고 8은 따로 심사한다. | MIT |
| `tailwindcss`·`@tailwindcss/vite` | Tailwind Labs | `src/styles/globals.css`에서 해시 이름 스타일시트 하나를 만든다. 실행 중 CSS-in-JS를 대체한다. 기본 스타일 일부가 출하 CSS에 들어가므로 고지 파일에 적는다. | MIT |
| `tw-animate-css` | Luca Bosin | shadcn/ui 부품의 열기·닫기 애니메이션 CSS. 출하 CSS에 들어가므로 고지 파일에 적는다. | MIT |
| `typescript` | Microsoft | `tsc` 타입 검사. `openapi-typescript`의 피어 의존성 범위(5.x)에 맞춘다. | Apache-2.0 |
| `vitest` | Vitest | 단위·화면 시험. Vite 설정과 변환을 그대로 쓴다. | MIT |
| `happy-dom` | happy-dom | vitest의 DOM 환경. jsdom보다 의존성이 적다. | MIT |
| `openapi-typescript` | openapi-ts | `api/openapi/openapi.yaml`에서 `web/src/api/schema.d.ts`를 생성한다. | MIT |
| `@types/react`·`@types/react-dom`·`@types/node` | DefinitelyTyped | React와 Vite 설정 파일의 타입 정의. | MIT |

허용 목록 밖은 다음뿐이다. `check-licenses.mjs`가 이름과 정확한 버전으로 허용하고, 버전이 바뀌면 실패한다. 그때 다시 심사한다. 빌드 전용 예외는 `check-dist.mjs`가 산출물에 없음을 확인한다([웹 UI 판정 5](docs/design/rulings/web-ui-v02.md#판정-5-생성기-전용-라이선스-예외), [2차 보충](docs/design/rulings/web-ui-v02.md#보충2026-12-14-2차-ui-컴포넌트-라이브러리-채택)).

| 패키지 | 끌어오는 도구 | 자리 | 라이선스와 판정 |
|---|---|---|---|
| `argparse@2.0.1` | `openapi-typescript` → `@redocly/openapi-core` → `js-yaml` | 생성기 전용 | Python-2.0. 허용형 PSF 조건이고 카피레프트가 아니다. |
| `type-fest@4.41.0` | `openapi-typescript` → `parse-json` | 생성기 전용 | MIT OR CC0-1.0. MIT를 고른다. |
| `lightningcss@1.33.0`과 플랫폼별 바이너리 11개 | `@tailwindcss/vite` → `@tailwindcss/node` | 빌드 전용 | MPL-2.0. 파일을 고치지 않고 배포물에 넣지 않는다. 만들어진 CSS는 이 도구의 파일이 아니다. |
| `tslib@2.9.1` | `@radix-ui/react-dialog` → `react-remove-scroll` 계열 | 런타임 | 0BSD. 고지 의무도 없는 BSD 계열 허용형이다. 고지 파일에는 적는다. |
| `tslib@2.8.1` | `@tailwindcss/oxide-wasm32-wasi`(묶음 안) | 빌드 전용, 선택 | 0BSD. Tailwind의 WASM 대체 경로다. |
| `pretendard@1.3.9` | 직접 | 런타임(글꼴) | OFL-1.1. 글꼴 파일을 고치지 않으므로 예약 글꼴 이름 조건에 걸리지 않는다. 글꼴만 따로 팔지 않고, 고지를 스타일시트 주석과 고지 파일에 둔다. |

`graceful-fs`는 4.2.12부터 BlueOak-1.0.0이다. Tailwind 빌드 도구(`enhanced-resolve`)가 끌어오므로 `web/package.json`의 `overrides`로 4.2.11(ISC)에 고정한다.
