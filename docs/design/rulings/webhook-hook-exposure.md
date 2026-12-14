# 웹훅 훅 ID와 수신 경로의 노출 판정

입력은 integ/advisory-ledger 독립 검증의 「낮음(기존)」 F3과 오케스트레이터의 판정 요청이다. 구현 줄 번호는 `integ/advisory-ledger` `72e8b708` 기준이다. 그 뒤의 `f90d3f14`·`59f878f8`은 시험만 바꿨고, 아래에 적은 줄은 두 커밋에서도 같다.

## 결론

1. **정본은 훅 ID를 무엇으로 정하는지와 어디서 알리는지를 정하지 않았다.** 정본이 정한 것은 두 가지다. 하나는 「훅 ID는 비밀이 아니고 수신 조직만 식별한다」이고, 다른 하나는 수신 경로와 서명 인증이다. 02 A.3·A.9, 05, OpenAPI 어디에도 훅 ID의 값 규칙이나 운영자가 수신 URL을 확인하는 곳이 없다. 이 문서는 그 공백을 채운다.
2. **훅 ID는 소스 연결 UID다.** 소스 연결 apply 거래가 소스 행과 함께 색인 행(`source_hook_index`, `hook_id = source_id`)을 쓴다.
   - 소스를 고쳐도 훅 ID는 바뀌지 않는다.
   - 소스가 지워지면 색인 행도 FK CASCADE로 지워진다.
   - 알파에는 훅 ID 교체가 없다.
   - DDL·RLS·권한은 바꾸지 않는다.
3. **수신 경로는 소스 조회 응답의 읽기 전용 선택 필드 `webhookPath`로 알린다.** 값은 `/api/v1/hooks/github/<훅 ID>`다.
   - 이 설치가 웹훅을 받을 때만 싣는다. 조건은 `public` 프로필이면서 웹훅 리스너가 켜져 있는 것이다.
   - 절대 URL은 돌려주지 않는다. 운영자가 정한 public 웹훅 입구의 origin에 이 경로를 붙인다.
   - CLI는 일반 출력이라 새 필드를 그대로 보여 준다. MCP는 동기화된 내장 명세로 새 필드를 받는다.
4. **웹훅 시크릿은 어디에도 내지 않는다.** 값과 버전 ID 모두 응답·CLI·MCP·로그에 나오지 않는다. 훅 ID와 경로는 비밀이 아니다. 수신 인증은 `worker`의 HMAC 검증이 맡는다.

사용자 결정을 바꾸는 항목은 없다. D-051 1~4항, D-059 ⑤, 요약표 #1~#22는 그대로다.

## 근거

| 정본 | 내용 |
|---|---|
| 02 §4.1, D-059 ⑤ | 초기 탐색은 거래 한정 키 하나로 한다. 「훅 ID는 비밀을 읽지 않고 수신 조직만 식별하며 HMAC 검증은 worker가 한다.」 |
| 01 `F-SEC-018`, 03 §3.5 | URL의 비밀만으로 수신을 허용하지 않는다. 웹훅 키가 없으면 인증 경로를 닫고 URL 토큰으로 대체하지 않는다. 그래서 훅 ID를 알려도 보안 경계는 그대로다. |
| D-051 1~4항, 보강(QA4 BP-019) | 사설 프로필은 60초 조건부 폴링을 쓴다. `public`은 웹훅을 쓰고 같은 폴링으로 누락을 보정한다. api는 관리 라우터와 분리한 수신 경로에서 훅 ID로 조직을 찾고 INSERT만 한다. |
| OpenAPI `receiveGitHubWebhook` | `POST /api/v1/hooks/github/{hookId}`. `servers`는 「선택한 public 접속 전용 콜백 리스너」다. 보안은 `GitHubWebhookSignature`이고 CLI·MCP에서 제외한다. |
| OpenAPI `GitHubSourcePlan`·`GitHubSourceSummary`(변경 전) | 계획 입력은 `webhookSecretRef`(UID, 입력 전용)를 받는다. 조회 응답은 `uid`·`name`·`repositoryId`·`approvedBranch`뿐이다. |
| 청사진 DDL `source_hook_index` | `hook_id`가 PK이고 `UNIQUE(org_id, source_id)`이며 소스 FK는 CASCADE다. RLS는 `hook_id::text = app.lookup_id` 한 정책뿐이고 일반 테넌트 정책에서 빠진다. `codename_api`는 SELECT·INSERT만 갖는다. |

마지막 행 때문에 api는 조직 범위에서 「이 소스의 훅 ID」를 거꾸로 찾을 수 없다. 훅 ID를 소스 UID로 못박으면 DDL을 바꾸지 않고도 경로를 낼 수 있다.

## 판정 1. 정본이 노출을 정했는가

정하지 않았다. 확인한 곳은 다음과 같다.

- **02**: A.3에는 소스 연결 응답의 필드 행이 없다. A.9의 `source list`·`source show`·`source connect` 행은 작업 대응만 적는다. 수신 행은 `receiveGitHubWebhook`을 CLI·MCP 제외로 적는다.
- **05**: §6.1의 프로필 표는 `public`의 Git push를 「서명 웹훅과 누락 보정 폴링」으로만 적는다. 운영자가 GitHub App에 넣을 URL을 어디서 아는지에 대한 안내가 없다.
- **OpenAPI**: `HookId`는 「불변 리소스 ID」라고만 적는다. 소스 조회 응답에는 훅 ID나 경로가 없다.
- **12**: §4.3 ⑤ 행과 §12.3은 훅 ID의 조회와 INSERT만 적는다.

구현은 이 공백을 메우려고 「새 소스의 훅 ID = 소스 UID」를 썼다(`internal/adapters/postgres/supply_plan.go:276`~`:283`, `db/queries/supply.sql:146`~`:149`). 그러나 이 규칙은 계약이 아니라 암묵적 약속이었다. 또 수정 때 「다른 값의 기존 훅 ID를 보존한다」는 시험(`test/integration/postgres/api_supply_test.go:426`~`:433`)이 계약 밖 상태를 지원 상태처럼 다룬다.

## 판정 2. 알파 범위

### 훅 ID = 소스 연결 UID

- 제품에서 색인 행을 쓰는 곳은 소스 연결 apply 하나다. 늘 `hook_id = source_id`로 쓴다.
- 원격 main `26ae3d3e`의 제품은 색인 행을 쓰지 않았다(`test/e2e/faults_test.go:243` 주석). 그래서 다른 값의 훅 ID는 시험 시드에만 있다. 수정 때의 `ON CONFLICT (org_id, source_id) DO NOTHING`은 같은 값을 다시 쓰지 않는 것일 뿐이다.
- `26ae3d3e`로 만든 소스(출시 전 개발 데이터)에는 색인 행이 없다. 같은 이름으로 수정 계획을 적용하면 `DO NOTHING`이 충돌 없이 행을 만든다. 별도 이관은 두지 않는다.

### 노출 형태

- `GitHubSourceSummary.webhookPath`: 읽기 전용, 선택, `maxLength` 64, 패턴 `^/api/v1/hooks/github/<소문자 UUID>$`.
  - 같은 스키마를 쓰는 `getSource`와 `listSource` 항목 모두에 같은 규칙으로 싣는다.
- 싣는 조건은 「이 api 프로세스가 수신 작업을 웹훅 리스너로 내보내는가」다.
  - 구현에서는 웹훅 주소 설정(`CODENAME_WEBHOOK_ADDRESS`)과 `configuredWebhookRouter`의 수신기 조건(`public`, 수신 작업이 웹훅 표면, 수신 저장소 있음)을 함께 만족할 때다.
  - 사설 프로필과 리스너 없는 `public`에서는 싣지 않는다. 이때 그 소스는 폴링으로 반영한다.
- 절대 URL(`webhookUrl`)은 두지 않는다.
  - CP는 public 웹훅 입구의 외부 origin을 기록하지 않는다. 리스너의 수신 주소는 외부 URL이 아니다.
  - 운영자가 origin을 붙인다. origin 설정을 새로 만드는 것은 Next로 둔다.
- 별도의 `hookId` 필드는 두지 않는다. 경로 하나면 충분하다.
  - 클라이언트는 UID로 경로를 조립하지 않고 받은 값을 쓴다. 그래야 훗날 훅 ID 교체를 더해도 클라이언트를 바꾸지 않는다.
- ETag는 소스 세대 그대로다. `webhookPath`는 설치 구성에서 오는 파생 값이라 리소스 버전에 넣지 않는다. `getSource`에는 조건부 조회(304)가 없다.

### 시크릿

- 웹훅 시크릿은 계획 입력의 참조(`webhookSecretRef`)로만 받는다.
- 값, `webhook_secret_version_id`, 개인 키 버전 ID는 소스 응답·CLI·MCP·로그에 내지 않는다.
- 운영자는 App에 넣은 시크릿을 자기 쪽에서 보관한다. CP는 다시 보여 주지 않는다.

### GitHub App 하나에 Webhook URL 하나

- GitHub App의 Webhook URL은 App마다 하나다.
- 같은 App을 쓰는 소스가 여럿이면 경로를 넣은 소스만 웹훅을 받는다.
- 다른 저장소의 전달은 `worker`가 등록 저장소 대조에서 거른다. 나머지 소스는 폴링(기본 60초)으로 반영한다.
- 소스마다 웹훅을 받으려면 소스마다 App을 둔다. 05 §6.1에 적었다.

### 버린 안

- **조회마다 색인 행을 확인하는 안**: 소스마다 `app.lookup_id`를 바꿔 가며 색인을 읽는다. 목록이 N번 읽기가 되고, 등식이 성립하면 얻는 정보가 없다.
- **조직 범위의 색인 SELECT를 여는 안**: RLS와 권한을 바꾼다. D-059 ⑤의 단일 키 탐색을 넓힌다.
- **설치 설정에 웹훅 origin을 두고 절대 `webhookUrl`을 돌려주는 안**: 새 설정과 검증이 늘어난다. Next로 둔다.

## 바뀐 정본 파일과 해시

| 정본 파일 | 구현 고정값 | 새 sha256 | 구현의 고정 위치 | 바뀐 내용 |
|---|---|---|---|---|
| `blueprint/openapi.yaml` | `0aae9be03e3393fbb27d14feca108f4595b39f4d7c20f37459e14900bea385e4` | `2e5f1274905b029fa0f2cdfbfd8b4b85a8e2277004d19e3e8504b9ffdea9bed9` | `api/blueprint.sha256` 1행(`api/openapi/openapi.yaml`) | `GitHubSourceSummary`에 선택 필드 `webhookPath`를 더하고 `HookId` 설명을 바꿨다. 작업·경로·필수 속성은 그대로다. 3차 변경(`d628513b…`, [동기화 요청](blueprint-followup-sync.md))과 4차 변경(`b90acc9d…`, [빌드 오류 코드](build-error-codes.md))도 이 값에 들어 있다. |

`agent-preimages.json`은 이번에 바뀌지 않았다. 7행은 4차 값 `bd0ee9c2b290083fbe7480eb1102dd508492c290f09a31019d8d118ed4b0f917`이다.

구현 `26ae3d3e` 스냅샷에서 `./api/blueprint-pins check <ROOT>/final/blueprint`를 돌렸다. 다르다고 보고한 파일은 `openapi.yaml`과 `agent-preimages.json` 두 개뿐이다. 3차·4차 동기화가 아직이면 `./api/sync.sh`를 한 번 돌릴 때 함께 들어온다.

## 구현 수정 요청

### R1. 소스 조회의 `webhookPath`(필수)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/cp/rest/handlers.go:16`~`:23`(`Config`) | 웹훅 리스너가 켜졌는지 모른다. | 웹훅 리스너 여부 필드를 더한다(예: `WebhookListener bool`). |
| `internal/cp/bootstrap/api.go:87`~`:91` | `rest.Config`에 웹훅 주소를 넘기지 않는다. | `config.WebhookAddress != ""`이면 위 필드를 참으로 넘긴다. `:173`~`:178` 검증이 이미 `public`만 허용한다. |
| `internal/cp/rest/register.go:85`~`:94` | `configuredWebhookRouter`가 수신기 조건을 혼자 판단한다. | 수신기 조건과 위 필드를 한 함수로 묶는다. 수신기 조건은 `public`, 수신 작업이 웹훅 표면, `deps.ReceiveWebhook`이 있음이다. 라우터와 `strictServer`가 같은 결과를 쓰게 한다. 조건을 두 곳에 따로 쓰지 않는다. |
| `internal/cp/rest/supply_views.go:55`~`:58`(`sourceView`) | 네 필드만 채운다. | 수신이 켜졌으면 `WebhookPath`를 채우고, 꺼졌으면 필드를 생략한다. 값은 `webhook.go:23`의 `webhookPath`에서 `{hookId}`를 소스 UID의 소문자 정규형으로 바꾼 것이다. |
| `internal/cp/rest/supply_reads.go:82`~`:94` | `sourceView(row)` | 수신 여부를 넘긴다. ETag(`supplyETag`)는 그대로다. |

api는 이 값을 만들려고 `source_hook_index`를 읽지 않는다. 등식(R2)이 근거다.

### R2. 훅 ID 불변식(필수)

- `internal/adapters/postgres/supply_plan.go:276`~`:283`과 `db/queries/supply.sql:146`~`:149`는 그대로 둔다.
- `:276`~`:277` 주석을 고친다. 「An existing locator keeps its value when a source is edited」 대신 「훅 ID는 소스 UID다(D-051 해석). 수정 때 이미 있는 행은 다시 쓰지 않는다」의 뜻으로 적는다.
- `64447c78`(색인 쓰기)부터 `72e8b708`까지를 main에 합친다. 원격 main `26ae3d3e`와 로컬 main `4a08efc4`에는 아직 없다. 합치지 않으면 R1의 경로가 404로 끝난다.

### R3. 시험 시드(필수 2건, 권장 4건)

- **필수**: `test/integration/postgres/api_supply_test.go:426`~`:433`의 「다른 locator를 심고 수정 때 보존」 시나리오는 계약 밖 상태다.
  - 수정 계획(브랜치 변경)을 적용한 뒤 훅 ID가 소스 UID 그대로인지 보는 시험으로 바꾼다.
  - 같은 자리에서 `getSource`의 `webhookPath`가 수정 전후로 같은지도 본다(R5-2).
- **필수**: `test/e2e/r6_webhook_advisories_test.go:117`~`:122`는 경로를 UID로 조립한다(`path := "/api/v1/hooks/github/" + r.source.String()`). `getSource`의 `webhookPath`를 받아 쓰도록 바꾼다(R5-2).
- **권장**: 제품 경로를 흉내 내는 시드는 훅 ID를 소스 UID로 쓴다.
  - `internal/adapters/postgres/webhooks_live_test.go:212`
  - `test/e2e/faults_test.go:265`. 같은 파일 `:243`의 주석 「Nothing in the product writes source_hook_index … yet」도 고친다.
  - `test/e2e/tenant_test.go:204`
  - `test/integration/postgres/api_webhooks_test.go:264`
- **그대로 둔다**:
  - RLS 경계 시험은 임의 값을 유지한다. `test/integration/postgres/testdata/db-boundaries.sql:192`·`:444`, `migrated/db-boundaries.sql:154`·`:430`이 해당한다.
  - `testdata/seed.sql:47`~`:48`은 `WHERE false`라 행을 넣지 않는다.

### R4. CLI·MCP(필수 1건)

- `./api/sync.sh <ROOT>/final/blueprint` 뒤 생성 코드(`internal/gen/openapi/server`·`client`)의 `GitHubSourceSummary`에 선택 필드 하나가 생긴다.
  - 다른 생성 타입과 함수 서명은 바뀌지 않아야 한다.
  - `internal/client/mcp/bindings.gen.go`는 작업이 늘지 않으므로 그대로다.
- CLI는 응답을 일반 값으로 출력한다(`internal/client/cli/output.go:326`~`:350`). 코드를 바꾸지 않는다. 출력 보호기(`:262`~`:298`)는 이 경로를 막지 않는다.
- **필수**: MCP는 클라이언트에 내장한 명세(`openapi.JSON()`, `internal/client/bootstrap/run.go:311`)로 출력 스키마를 만든다. 응답은 그 스키마로 검사한다(`internal/client/mcp/result.go:87`).
  - `additionalProperties: false`이므로 새 필드를 내는 서버와 옛 명세의 MCP를 섞으면 `source_show`·`source_list`가 내부 오류가 된다.
  - 서버와 CLI·MCP를 같은 동기화 값으로 함께 빌드한다. 알파 출시 전이라 이미 배포된 클라이언트는 없다.

### R5. 시험 요구

1. **노출 조건**
   - `public` 프로필과 웹훅 리스너로 띄운 설치를 쓴다. 여기서 `getSource`와 `listSource`의 각 항목에 `webhookPath`가 있고, 값은 `/api/v1/hooks/github/<소스 UID>`다.
   - 같은 설치를 리스너 없이 띄울 때와 `local` 프로필일 때는 필드가 없다.
   - 응답은 OpenAPI 스키마로 검증한다.
2. **왕복**
   - `getSource`가 준 `webhookPath`로 서명한 전달을 웹훅 리스너에 POST하면 202다. 접수는 그 소스의 조직·소스 ID로 기록된다.
   - 소스를 수정 적용한 뒤에도 `webhookPath`가 같고, 같은 경로로 다시 202다.
   - 경로의 UUID를 다른 값으로 바꾸면 기존 계약대로 404(`E-RES-001`)다.
3. **불변식**: 소스 연결 적용 뒤와 수정 적용 뒤에 그 소스의 색인 행이 하나이고 `hook_id = source_id`다.
4. **시크릿 비노출**
   - 대상: `getSource`·`listSource` 응답 원문, `codename source show`의 json·yaml·table 출력, MCP `source_show` 결과.
   - 웹훅 시크릿 값, `webhook_secret_version_id`, 개인 키 버전 ID가 나오지 않는다.
   - 응답 객체의 키는 `uid`·`name`·`repositoryId`·`approvedBranch`·`webhookPath` 안에서만 나온다.
5. **CLI·MCP**
   - `codename source show`가 세 출력 형식 모두에서 `webhookPath`를 보여 준다.
   - MCP `source_show`가 출력 스키마 검증을 통과하고 `webhookPath`를 돌려준다.
6. **계약**: `test/contract`의 청사진 핀과 parity(134개 작업)가 통과한다.

## 정본 반영

새 결정 번호는 없다. DDL과 `db-registry.tsv`는 바꾸지 않았다.

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-051 해석(2026-12-05)·상태 줄, 결정 색인 D-051 행, B.3 변경 이력 | 정본 확인, 훅 ID = 소스 UID, `webhookPath` 노출, 시크릿 비노출, App 하나의 URL, 영향 |
| 02 | §4.1 훅 ID 문장, §7.2 public 웹훅 문장, A.3 `GitHubSourceSummary.webhookPath` 행 | 값 규칙과 노출 위치 |
| 05 | §6.1 프로필 표 아래 문단 | `public` 웹훅 설정 순서, 경로가 없을 때의 폴링, 시크릿을 다시 보여 주지 않음, App 하나의 URL |
| 12 | §4.3 ⑤ 행, §12.3 웹훅 문단 | 색인 행을 쓰는 거래, 소스 조회의 `webhookPath`와 시크릿 비노출 |
| 청사진 | `openapi.yaml`(`GitHubSourceSummary.webhookPath`, `HookId` 설명), `verification/openapi-contract.py` | 스키마와 계약 검사 |

### 검증

- 계약 검사(`openapi-contract.py`)·`openapi-spec-validator`·Redocly lint가 통과했다.
- 계약 검사의 새 단언을 표본 무력화로 확인했다. 패턴 완화, 필수 전환, 시크릿 필드 추가, 12 문장 삭제의 네 경우 모두 실패로 반응했다.
- 구현 스냅샷의 `tools/parity`(134개 작업)는 통과했고 출력이 4차 뒤와 같다.
