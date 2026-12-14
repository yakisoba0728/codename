# 웹 UI (v0.2)

v0.2 웹 1차(설치·서버·앱·배포·로그)의 React 앱이다. 조회 전용이고, 변경은 CLI·MCP의 계획 → 검토 → 적용으로 한다.

- 규칙의 근거는 [웹 UI v0.2 판정](../docs/design/rulings/web-ui-v02.md)이다. React 채택은 같은 문서의 「보충(2026-12-14): React 채택」, UI 부품(shadcn/ui·Tailwind CSS·Pretendard)과 CSP `style-src` nonce는 「보충(2026-12-14, 2차): UI 컴포넌트 라이브러리 채택」이다.
- 화면 목록은 [05 §9](../docs/design/05-ux.md#9-웹-ui-정보-구조와-핵심-화면), 보안 규칙은 [03 §3.3·§3.5](../docs/design/03-security.md#35-관리-origin과-웹훅)다.
- **번들은 바이너리에 내장된다.** `npm run build`의 결과를 `make web-dist`가 `internal/cp/webui/dist/`로 옮기고, CP가 관리 출처에서 `go:embed`로 제공한다(아래 「번들이 바이너리에 들어가는 길」). 쿠키 세션 등 R-6의 나머지 조건은 판정 문서를 따른다.

## 구성

- **런타임 의존성.** React, 화면 부품용 Radix Primitives 개별 패키지, `lucide-react`, `class-variance-authority`·`clsx`·`tailwind-merge`, `get-nonce`, 글꼴 `pretendard`다. 목록의 원본은 `scripts/runtime-packages.json`이고, 검사 셋이 이 파일을 읽는다. 라우터·상태 관리·데이터 패칭·CSS-in-JS·테마 라이브러리는 쓰지 않는다.
- **화면 부품.** [shadcn/ui](https://ui.shadcn.com)의 `new-york-v4` 소스를 `src/components/ui/`에 복사해 우리 코드로 둔다. shadcn/ui는 패키지가 아니다.
- **스타일.** Tailwind CSS v4가 `src/styles/globals.css`에서 해시 이름 스타일시트 하나를 만든다. 글꼴은 번들에 넣은 Pretendard다.
- **빌드·시험 도구.** Vite 7, Tailwind CSS, TypeScript, Vitest, happy-dom, openapi-typescript를 `devDependencies`에 정확한 버전으로 고정한다. 목록·라이선스·예외(`lightningcss`·`tslib`·`pretendard`)는 [`DEPENDENCIES.md`](../DEPENDENCIES.md)에 있다.
- **Node.** `.nvmrc`의 정확한 버전을 쓴다. 다르면 `npm run check`가 실패한다(재현 빌드, R-11).
- **`go.mod`.** 울타리일 뿐이다. `node_modules` 안의 `.go` 파일을 최상위 `go build ./...`·`go vet ./...`·golangci-lint가 읽지 않게 한다.

## 명령

```console
$ cd web
$ npm ci --ignore-scripts
$ npm run dev          # 개발 서버(127.0.0.1:5173), /api를 CP로 프록시
$ npm run dev:mock     # 같은 개발 서버, /api를 CP 없이 목 데이터로 응답(아래 「개발용 목 API」)
$ npm run check        # 생성 타입 차이, 라이선스, 소스 규칙, tsc, vitest
$ npm run build        # dist/ 출하 번들, 라이선스 고지 파일, 산출물 검사(check-dist)
$ npm run generate     # api/openapi/openapi.yaml → src/api/schema.d.ts
```

CI의 `web` 잡도 같은 명령을 돈다. 추가로 다시 빌드한 결과를 커밋된 내장 번들과 바이트 단위로 대조한다.

## 번들이 바이너리에 들어가는 길

판정 R-2·R-11대로, 릴리스 빌드는 Node 없이 **커밋된** 번들을 `go:embed`한다.

```console
$ make web-dist        # 저장소 루트에서: npm ci, npm run build, internal/cp/webui/dist 갱신, dist.sha256 쓰기
```

- **언제.** `web/src`나 `web/package-lock.json`(그리고 번들에 영향을 주는 `index.html`·`vite.config.ts`·`scripts/`)을 바꾼 커밋은 **같은 커밋에서** `make web-dist`를 돌려 `internal/cp/webui/dist/`와 `dist.sha256`을 함께 커밋한다. 빠뜨리면 CI `web` 잡이 대조에서 실패한다.
- **손으로 고치지 않는다.** `internal/cp/webui/dist/`와 `dist.sha256`은 생성물이다. 한 파일만 고치면 대조와 Go 시험(`internal/cp/webui`)이 실패한다.
- **대조만 하려면.** `npm run build` 뒤에 `node scripts/embed-dist.mjs --check`(루트의 `make check-web-dist`)를 돌린다.
- **서빙.** `GET /`는 응답마다 새 nonce를 진입 `<script>`와 CSP(`script-src`·`style-src`)에 넣어 `index.html`을 내보내고, `GET /assets/<이름>`은 해시 이름 파일을 `immutable`로 내보낸다. 관리 리스너와 관리 출처에서만 열린다(`internal/cp/rest/webui.go`). `index.html`에 인라인 스크립트를 넣으면 서버가 기동하지 않는다. 진입 스크립트를 `src`로만 불러야 한다.

## 로컬 API에 붙여 개발하기

1. [컨트롤 플레인 설치](../docs/control-plane-install.md)와 [첫 관리자 등록](../docs/first-admin.md)을 마친다. 관리 API는 `https://127.0.0.1:7400`이다.
2. 관리 CA를 읽을 수 있는 곳에 복사한다.

   ```console
   $ sudo install -m 0644 /etc/codename/management-ca.pem ~/codename-management-ca.pem
   ```

3. 관리 출처와 CA를 주고 개발 서버를 띄운다.

   ```console
   $ NODE_EXTRA_CA_CERTS=~/codename-management-ca.pem \
     CODENAME_API_ORIGIN=https://127.0.0.1:7400 npm run dev
   ```

4. 브라우저에서 `http://127.0.0.1:5173/`을 열고 관리자 계정과 TOTP로 로그인한다.

알아 둘 점은 다음과 같다.

- **프록시.** CP는 관리 출처와 같은 Host·Origin만 받는다(`internal/cp/rest/middleware/origin.go`). 개발 프록시가 Host와 Origin을 `CODENAME_API_ORIGIN`으로 바꿔 보낸다. `X-Forwarded-*`는 붙이지 않는다.
- **개발 세션.** 개발 서버에서는 세션 토큰을 탭 메모리에 두고 `Authorization: Bearer`로 보낸다(`src/session/dev-bearer.ts`). 새로 고치면 다시 로그인한다.
- **코드 수정.** React Fast Refresh 플러그인은 쓰지 않는다. 대신 `main.tsx`가 수정된 모듈 아래의 앱을 다시 그린다. 세션 객체는 React 밖에 있으므로 로그인이 유지되고, 화면 상태만 초기화된다.
- **출하 빌드.** 쿠키 세션만 쓴다(`src/session/cookie.ts`, 판정 R-1).
  - `finishLogin`에 `sessionTransport: cookie`를 보낸다. CP는 `__Host-codename-session` `HttpOnly` 쿠키를 설정하고, 본문에는 세션 토큰 대신 `csrfToken`만 싣는다.
  - 모든 요청에 `X-Codename-Client: web`과 `credentials: same-origin`이 붙는다. 상태 변경 요청(로그아웃 포함)에는 `X-CSRF-Token`이 붙는다.
  - 새로 고치면 쿠키는 남고 메모리의 CSRF 토큰은 사라진다. 앱이 처음 부르는 `getSession`이 쿠키 세션에만 `csrfToken`을 다시 돌려준다.
  - CP는 관리 출처의 같은 출처 요청에서만 쿠키를 발급하고 받는다. 그래서 출하 빌드는 CP가 관리 출처에서 서빙할 때 로그인된다. 개발 프록시(`npm run dev`)와 목 API는 개발 Bearer를 쓴다.

## 개발용 목 API

CP 없이 화면을 만들고 볼 때 쓴다. `npm run dev:mock`(`vite --mode mock`)은 같은 개발 서버를 띄우되, `/api/v1/*`를 프록시하지 않고 `dev/mock`의 메모리 데이터로 응답한다. `npm run dev`(CP 프록시)는 그대로다.

```console
$ cd web
$ npm run dev:mock                                   # http://127.0.0.1:5173/
$ npm run dev:mock -- --host 0.0.0.0                 # 다른 기기에서 볼 때
$ CODENAME_MOCK_SCENARIO="latency=800&exposure=public" npm run dev:mock
```

- **로그인.** 계정·비밀번호·TOTP는 아무 값이나 된다. 오류 화면을 보려면 비밀번호 `wrong`, TOTP `000000`을 넣는다(`E-AUTH-001`). 세션은 개발 Bearer(`mock-session-…`)이고, 새로 고치면 다시 로그인한다. 목은 관리 출처가 아니므로 `sessionTransport: cookie`는 CP처럼 `E-AUTH-002`로 거부한다.
- **계약.** 경로·쿼리·페이지 넘김(`pageSize` 1~100, `pageToken`/`nextPageToken`, 목록·필터에 묶인 토큰, 다른 목록의 토큰은 `E-REQ-002`)·응답 본문·problem+json(`type`·`title`·`code`·`requestId`·`retryable`, 401의 `WWW-Authenticate`, 429·503의 `Retry-After`)·NDJSON(LF로 끝나는 `StreamRecord`, `end` 레코드)을 OpenAPI대로 따른다. 없는 대상과 목에 없는 작업은 404 `E-RES-001`이다.
- **고쳐도 끊기지 않는다.** `dev/mock`을 고치면 Vite가 서버를 다시 띄운다. 목이 발급한 토큰은 재시작 뒤에도 받으므로 로그인이 유지된다. 시나리오는 시작값으로 돌아간다.
- **출하되지 않는다.** `vite.config.ts`가 mock 모드의 `vite serve`에서만 `dev/mock/plugin.ts`를 불러온다. `src/`·`test/`에서 `dev/mock`을 가져오면 `check-source`가, 번들에 들어가면 번들 가드와 `check-dist`가 실패한다.

### 목이 답하는 작업

| 묶음 | 작업 |
|---|---|
| 세션·접속 | `startLogin`, `finishLogin`, `logout`, `getSession`, `getAccess` |
| 조직·프로젝트·환경 | `listOrg`, `getOrg`, `listProject`, `getProject`, `listEnv`, `getEnv` |
| 인벤토리 | `listServer`(`role`·`runtime`·`groupRef`), `getServer`, `listCluster`, `getCluster`, `listTarget`, `getTarget`, `listPlacementGroup`, `getPlacementGroup`, `listAssignment`, `getAssignment` |
| 앱 | `listApp`, `getApp`, `listRevision`, `getRevision`, `listRelease`, `getRelease`, `listRoute`, `getRoute` |
| 작업·로그·계획 | `listOperations`(`organizationRef`·`projectRef`·`environmentRef`·`applicationRef`·`targetRef`·`phase`·`from`·`until`), `getOperation`, `streamOperation`(NDJSON, `cursor`·`includeLogs`·`limit`), `getAppLogs`(JSON 또는 NDJSON, `service`·`from`·`until`·`limit`·`cursor`·`follow`), `getChangePlan` |

### 데모 데이터

ID는 `00000000-0000-4000-8000-000000000<종류><번호>` 꼴이다. 종류 한 자리는 조직 `0`, 서버 `1`, 클러스터 `2`, 프로젝트 `3`, 환경 `4`, 앱 `5`, 리비전 `6`, 릴리스 `7`, 작업 `8`, 변경 계획 `9`다(`dev/mock/fixtures.ts`의 `KINDS`·`ID`). 아래 표는 끝 세 자리만 적는다.

| 대상 | 내용 |
|---|---|
| 조직 | `0a1` hanbit-labs(데이터 전부), `0a2` sandbox(빈 조직: 빈 상태) |
| 서버 | `101`~`103` Ready(workload·builder, workload, edge), `104` Degraded(디스크), `105` Unknown, `106` Pending, `107` Lost, `108` Decommissioned |
| 클러스터 | `201` prod-k3s Ready, `202` staging-k3s Progressing, `203` analytics-k8s Degraded |
| 프로젝트·환경 | `301` storefront(`401` production, `402` staging), `302` internal-tools(`403` production, `404` staging), `303` batch-jobs(`405` production, 앱 없음) |
| 앱 | `501` web Ready, `502` api Progressing(배포 중), `503` admin Degraded(OOMKilled), `504`·`505` staging의 web·api(`505`는 마지막 배포가 빌드 실패), `506` wiki, `507` status-page Mixed, `508` wiki Pending(첫 배포 전) |
| 작업 | `801` Shift(진행 중: 스트림이 열린 채 줄이 이어진다), `802` Succeeded, `803` Failed(`E-BUILD-001`), `804` RetryWait, `806` Queued, `807` PartiallyApplied, `808` Cancelled |
| 변경 계획 | `901` Applied(`801`의 계획), `902` AwaitingApproval(`508`의 첫 배포), `903` Expired(파괴적 서버 제거), `904` Planned(도메인 소유권 TXT) |
| 로그 | 앱마다 간격·서비스가 다르다. `503`에는 여러 줄·잘린 줄·가린 값·HTML/URL처럼 보이는 줄, `505`에는 관측 공백(`gap`)이 있다 |

예: SC-03 `#/orgs/00000000-0000-4000-8000-0000000000a1/projects/00000000-0000-4000-8000-000000000301/envs/00000000-0000-4000-8000-000000000401/apps/00000000-0000-4000-8000-000000000502`, SC-05 `#/operations/00000000-0000-4000-8000-000000000801`, SC-08 `#/change-plans/00000000-0000-4000-8000-000000000902`.

### 시나리오 전환

화면이 처리할 상태를 코드 수정 없이 고른다. 실행 중인 목은 브라우저나 `curl`로 `/__mock/scenario?키=값&…`을 열어 바꾸고, 앱을 새로 고친다. `/__mock/scenario`는 지금 값과 도움말을, `?reset`은 시작값을 돌려준다. 시작값은 같은 형식의 `CODENAME_MOCK_SCENARIO`로 준다.

| 키 | 값 | 보는 상태 |
|---|---|---|
| `latency` | 밀리초(기본 120) | 모든 `/api/v1` 응답 지연 |
| `slow`, `slowMs` | operationId 목록 또는 `*`, 밀리초(기본 3000) | 한 화면의 로딩 |
| `empty` | 목록 operationId 목록 또는 `*` | 빈 상태(`getAppLogs`는 레코드 없음) |
| `fail`, `failCode` | operationId 목록 또는 `*`, 코드(기본 `E-PLATFORM-002` 503 재시도 가능) | 오류 카드·다시 시도. `E-PLATFORM-001`·`E-AUTH-002`·`E-RES-001`·`E-AUTH-004`·`E-AUTH-001`(로그아웃됨) 등 |
| `exposure` | `private`(기본) · `public` | 공개 상태 표지, 로그인 응답의 `publicExposure` |
| `alerts` | `write-lock`, `recovery`, `upgrade`, `evaluation`(쉼표) 또는 `none` | 인스턴스 알림 띠 |
| `pageCap` | 1~100, 0은 제한 없음 | 작은 페이지로 `nextPageToken`·`collectPages` 확인 |
| `streamSec` | 초(기본 300, 계약값) | NDJSON 연결 상한 뒤 `end{reason: deadline}`과 재연결 |

```console
$ curl 'http://127.0.0.1:5173/__mock/scenario?fail=listServer,listCluster'
$ curl 'http://127.0.0.1:5173/__mock/scenario?empty=*&exposure=public&alerts=write-lock'
$ curl 'http://127.0.0.1:5173/__mock/scenario?reset'
```

### 목에 데이터·작업 더하기

화면을 구현하다 목에 없는 데이터나 작업이 필요하면 다음을 따른다.

1. **OpenAPI가 기준이다.** 목에 맞춰 계약을 바꾸지 않는다. 경로·쿼리·본문은 `api/openapi/openapi.yaml`과 `src/api/schema.d.ts`대로 쓴다.
2. **작업.** `dev/mock/api.ts`에 `route("get", "<OpenAPI 경로 문자열>", "<operationId>", (ctx) => …)`를 더한다. 경로와 operationId가 맞지 않거나 반환값이 그 작업의 200 본문 타입과 다르면 `tsc`가 막는다. 쿼리는 `ctx.query("이름")`으로 읽는다(계약에 없는 이름은 컴파일되지 않는다). 목록은 `ctx.page(items)`로 돌려준다. 없는 대상은 `throw notFound("…")`, 그 밖의 오류는 `throw new MockProblem("E-…", "detail")`이다. 스트림은 `new NdjsonReply(async generator)`다.
3. **데이터.** `dev/mock/fixtures.ts`의 `buildWorld`에 생성 타입(`Schemas[…]`)으로 더한다. 시각은 `at(초 전)`으로 `now`에 상대적으로 쓴다. ID는 그 종류의 다음 번호를 쓰고, 부모(`org`·`project`·`environment`)와 참조(`groupRef`·`revisionRef`·`releaseRef`·`subjectRef` …)는 이미 있는 대상을 가리킨다. `dev/mock/api.test.ts`가 참조를 검사한다.
4. **시험.** 새 작업은 `dev/mock/api.test.ts`에 실제 클라이언트로 부르는 시험을 하나 더한다. 화면 시험은 지금처럼 `test/fixtures.ts`와 가짜 fetch로 쓴다. 화면 시험에서 `dev/mock`을 가져오지 않는다.
5. **확인.** `npm run check`(`tsc -p tsconfig.node.json`이 `dev/`를 검사한다)와 `npm run build`를 돌린다.

## 폴더 구조

```text
web/
├── index.html              # 스크립트 하나(/src/main.tsx)만. 인라인 스크립트·스타일 금지
├── vite.config.ts          # 개발 프록시, Tailwind, 청크 분리(vendor·ui·index), 번들 가드, 고지 파일
├── dev/mock/               # 개발용 목 API(npm run dev:mock 전용, 출하 안 함)
│   ├── plugin.ts           # Vite 개발 서버 미들웨어
│   ├── api.ts              # 작업별 route, 페이지 넘김, NDJSON 스트림, problem+json
│   ├── fixtures.ts         # 생성 타입으로 쓴 데모 데이터(buildWorld, ID)
│   ├── scenario.ts         # 시나리오 전환(/__mock/scenario, CODENAME_MOCK_SCENARIO)
│   └── api.test.ts         # 실제 클라이언트로 부르는 시험
├── scripts/
│   ├── runtime-packages.json # 런타임 패키지 목록(직접·React·UI 키트·글꼴)
│   ├── check-generated.mjs # schema.d.ts가 OpenAPI와 같은지
│   ├── check-licenses.mjs  # 런타임 목록·라이선스·예외·버전 고정·Node 버전
│   ├── check-source.mjs    # CSP·Trusted Types·세션·CSS 규칙(소스)
│   └── check-dist.mjs      # 같은 규칙(산출물), 글꼴·고지 파일
├── src/
│   ├── main.tsx            # 진입점. nonce를 넘기고 세션을 만들고 App을 그린다
│   ├── api/                # 생성 타입, 타입 있는 클라이언트, 오류, NDJSON, 페이지 넘김
│   ├── session/            # cookie(출하) / dev-bearer(개발 전용)
│   ├── router/             # 해시 라우트 표, useRoute, navigate, <Link>
│   ├── app/                # App(인증 흐름), Shell·Frame·AppSidebar·Breadcrumbs, 공개 상태 표지, 테마·언어 전환, 화면 표
│   ├── components/
│   │   ├── ui/             # shadcn/ui 소스(button, card, sidebar, sheet, dropdown-menu, table …)
│   │   └── *.tsx           # 우리 공통 부품(PageHeader, ProblemCard, EmptyState, NextStep, PhaseBadge, Facts, Command …)
│   ├── hooks/              # useApi(로딩·오류·완료와 요청 취소), use-mobile(sidebar용)
│   ├── i18n/               # 한국어·영어 문구(screens/에 화면별 문구)
│   ├── lib/                # cn(utils), CSP nonce 전달(csp-nonce), 상태 색(phase)
│   ├── styles/globals.css  # Tailwind 진입점과 디자인 토큰(밝은·어두운 테마)
│   └── pages/
│       ├── sc01-overview/  # 참조 화면(완성): Page, 순수 집계, 시험
│       ├── sc02-projects/ … sc08-change-plan/   # 스텁
│       ├── sc11-setup/     # 정적 설치 안내(API 호출 0)
│       ├── login/
│       └── not-found/
└── test/                   # 시험 도우미: 가짜 fetch, 픽스처, 렌더링
```

v0.2 화면과 상태는 다음과 같다.

| 화면 | 경로 | 상태 | 부르는 작업 |
|---|---|---|---|
| SC-01 개요·인벤토리 | `#/` | **완성(참조 화면)** | `listOrg`·`getAccess`(셸), `listServer`, `listCluster` |
| SC-02 프로젝트·환경 | `#/orgs/:org/projects`, `…/projects/:project/envs/:env` | 스텁 | `listProject`, `listEnv`, `getEnv`, `listApp` |
| SC-03 앱·서비스 상세 | `…/envs/:env/apps/:app`, `…/releases/:release` | 스텁 | `getApp`, `listRelease`, `listAssignment`, `getRelease` |
| SC-04 서버·클러스터 | `#/orgs/:org/servers[/:server]`, `#/orgs/:org/clusters/:cluster` | 스텁 | `listServer`, `listCluster`, `getServer`, `getCluster` |
| SC-05 배포 진행 | `#/operations[?org=&app=]`, `#/operations/:operation` | 스텁 | `listOperations`, `getOperation`, `streamOperation` |
| SC-06 로그 | `…/apps/:app/logs` | 스텁 | `getAppLogs` |
| SC-08 변경 차이 검토 | `#/change-plans/:plan` | 스텁 | `getChangePlan` |
| SC-11 설치 안내 | `#/setup` | 완성(정적) | 없음(R-3) |
| SC-07 공개 상태 표지 | 공통 틀 | 완성 | `getAccess`(이동할 때마다 다시 읽음) |

## 화면 추가 규칙

스텁 화면을 구현하거나 새 화면을 더할 때 이 절을 따른다. `src/pages/sc01-overview`가 본보기다.

### 파일 위치

1. **라우트.** `src/router/routes.ts`의 `ROUTES`에 패턴을 더한다(`/orgs/:org/...`). 매개변수 타입은 패턴에서 자동으로 나온다.
2. **화면 표.** `src/app/screens.tsx`의 `SCREENS`에 한 줄을 더한다. 화면 ID(05 §9), 제목 키, 왼쪽 메뉴 항목, 페이지 컴포넌트를 적는다.
3. **페이지 폴더.** `src/pages/scNN-이름/`에 다음을 둔다.
   - `XxxPage.tsx`: 컴포넌트. `PageProps<"라우트 이름">`을 받는다. 스타일은 Tailwind 클래스로 쓴다.
   - `xxx.ts`: 불러오기·집계 같은 순수 함수.
   - `XxxPage.test.tsx`: 시험.
4. **문구.** 한 화면에서만 쓰는 문구는 `src/i18n/screens/<화면>.ts`에, 여러 화면이 함께 쓰는 문구는 `src/i18n/messages.ts`에 둔다. 화면 파일의 키는 그 파일의 `PREFIXES` 중 하나로 시작해야 하고, 다른 표의 키와 겹치면 안 된다(`messages.test.ts`가 막는다). `ko`에 키를 더하면 `en`에도 같은 키가 필요하다(tsc가 막는다). 한국어·영어를 함께 쓴다. phase·kind·오류 코드·명령·시각 같은 기계 값은 번역하지 않는다.
5. **링크.** 화면 사이 이동은 `<Link to={{ name: "server", params: { org, server } }}>`로만 한다. 문자열 `href`는 쓰지 않는다.

### API 부르기

- **클라이언트.** `useAppContext().client`를 쓴다. 경로는 OpenAPI 경로 문자열 그대로이고, 경로·쿼리·본문·응답 타입이 `schema.d.ts`에서 나온다. 계약과 다르면 컴파일되지 않는다.

  ```ts
  const { client } = useAppContext();
  const servers = useApi(
    (signal) =>
      client.get("/api/v1/organizations/{orgId}/servers", {
        path: { orgId: params.org },
        query: { pageSize: 100 },
        signal,
      }),
    [client, params.org],
  );
  ```

- **목록.** 여러 페이지를 합칠 때는 `collectPages`를 쓴다. 상한에 걸려 `complete: false`이면 화면에 「일부만 집계」를 밝힌다.
- **스트림.** NDJSON(`streamOperation`, `getAppLogs`)은 `client.stream(path, { path, query, signal })`을 `for await`로 읽는다. `end` 레코드에서 멈춘다. `end` 없이 끊기면 `ApiError(kind: "protocol")`가 난다. `reason: revoked`는 세션 회수나 대상 교체이므로 그 사유를 보여 준다.
- **스키마 타입.** `src/api/types.ts`에서 가져온다. `schema.d.ts`는 손으로 고치지 않는다. OpenAPI가 바뀌면 `npm run generate`를 돌리고 결과를 같은 커밋에 넣는다.
- **세션과 헤더.** 클라이언트가 처리한다. 화면은 세션·토큰·헤더를 다루지 않는다. 401은 클라이언트가 셸에 알리고, 셸이 로그인 화면으로 돌린다.

### 처리할 상태

모든 요청은 `useApi`로 시작해 `<AsyncContent>`로 그린다. 그러면 다음 넷이 같은 모양으로 나온다.

| 상태 | 표시 |
|---|---|
| 로딩 | `<Loading>`(`role="status"`) |
| 오류 | `<ProblemCard>`. 제목, 안정 코드(`E-…`), HTTP 상태, 요청 ID, 서버가 준 다음 조치, 다시 시도 버튼 |
| 빈 상태 | `<EmptyState command="codename …">`. 왜 비었는지와 다음에 할 일(05 §1) |
| 완료 | 데이터 |

- **경로 바뀜.** `useApi`가 이전 요청을 취소하고, 늦게 온 응답을 버린다. 페이지는 경로마다 새로 마운트된다.
- **접근성.** `PageHeader`의 `h1` 하나, 표에는 `caption`과 `th scope="col"`, 상태는 글자와 색을 함께 쓴다(`PhaseBadge`). 폼은 `ImeSafeForm`을 쓴다. 한국어 조합 중 Enter로 제출되지 않는다.
- **모양.** 디자인 규칙은 아래 「디자인 규칙」을 따른다.
- **시험.** `test/render.tsx`의 `renderPage`에 가짜 API 경로(`"GET /api/v1/…"`)를 주고 로딩·완료·빈 상태·오류(코드 표시와 다시 시도)를 확인한다. 픽스처는 `test/fixtures.ts`의 생성 타입 기반 함수로 만든다.
- **눈으로 확인.** `npm run dev:mock`으로 네 상태를 직접 본다. 로딩은 `slow`, 빈 상태는 `empty`(또는 sandbox 조직), 오류는 `fail` 시나리오다(「개발용 목 API」). 목에 없는 데이터가 필요하면 「목에 데이터·작업 더하기」를 따른다.

### 디자인 규칙

어두운 관리 콘솔(안쪽 사이드바, 빵부스러기 상단 막대, 카드, 표)이 기본 모양이다. SC-01 개요가 본보기다.

- **테마.** 어두운 테마가 기본이다(`index.html`의 `<html class="dark">`). 밝은 테마는 상단 버튼으로 바꾸고, 선택은 탭 메모리에만 둔다(`src/app/theme.ts`). 시스템 설정과 저장소는 쓰지 않는다.
- **색.** `globals.css`의 토큰 클래스만 쓴다. `bg-card`, `text-muted-foreground`, `border` 같은 shadcn 토큰과 상태 토큰 `success`·`warning`·`info`·`destructive`다. `text-zinc-400`, `#…` 같은 값을 직접 적지 않는다. 두 테마에서 함께 확인한다.
- **글꼴.** 본문은 Pretendard(`font-sans`), 기계 값(ID·phase·명령·경로)은 `font-mono`다. 한국어 줄바꿈은 `globals.css`의 `word-break: keep-all`이 맡는다.
- **머리.** 화면은 `PageHeader`로 시작한다. `icon`(lucide 아이콘), `screen`(화면 ID), `description`, `actions`(새로 고침은 `Button variant="outline" size="sm"` + `RefreshCw`)를 준다.
- **묶음.**
  - 정보 묶음은 `Card`(`CardHeader`·`CardTitle`·`CardDescription`·`CardContent`)다. 이름·값 목록은 `Facts`다.
  - 목록은 `Card` 안의 `Table`이다. `caption`(필요하면 `sr-only`)과 `th scope="col"`을 둔다.
  - 숫자 요약은 SC-01의 `StatCard`, 상태는 `PhaseBadge`, 수는 `Badge`다.
  - 빈 상태는 `EmptyState`, 다음 할 일은 `NextStep`(명령이 있으면 `command`), 오류는 `ProblemCard`(`Alert variant="destructive"`)다. 로딩은 `Loading`(스피너 + 뼈대)이다.
- **아이콘.** `lucide-react`에서 이름으로 가져온다(`import { Server } from "lucide-react"`). 글자 없이 아이콘만 있는 버튼에는 `sr-only` 글자를 넣는다. 장식 아이콘은 lucide가 `aria-hidden`을 붙인다.
- **버튼.** `Button`의 `variant`로 고른다. 주요 동작은 `default`, 보조는 `outline`, 도구 막대는 `ghost`, 아이콘만은 `size="icon-sm"`이다. 화면 이동은 `<Button asChild><Link …/></Button>`이다.
- **간격.** 화면 본문은 `Shell`이 `max-w-6xl`과 여백을 준다. 화면 안의 묶음은 `gap-6`, 카드 안은 shadcn 기본 간격을 그대로 쓴다.
- **좁은 화면.** 768px 아래에서 사이드바는 시트가 된다. 표는 가로로 스크롤된다. 카드 격자는 `sm:`·`xl:` 열 수와 `@container`로 크기를 맞춘다.

### shadcn/ui 부품 더하기

shadcn CLI의 `add`는 쓰지 않는다. CLI는 패키지를 설치하고 `radix-ui` 묶음 패키지를 가져오며, 런타임 목록은 판정으로만 바뀐다. 레지스트리 JSON에서 소스를 가져와 다음 순서로 옮긴다.

1. **소스.** `https://ui.shadcn.com/r/styles/new-york-v4/<이름>.json`의 `files[].content`를 `src/components/ui/<이름>.tsx`에 둔다. `registryDependencies`에 적힌 부품이 없으면 함께 옮긴다.
2. **가져오기 고치기.**
   - `import { X as XPrimitive } from "radix-ui"`를 `import * as XPrimitive from "@radix-ui/react-x"`로 바꾼다.
   - `@/registry/…/lib/utils`는 `@/lib/utils`, `@/registry/…/ui/…`는 `@/components/ui/…`로 바꾼다.
   - `"use client"`를 지운다.
3. **의존성.**
   - 새 `@radix-ui/react-*` 패키지가 필요하면 런타임 목록이 바뀌는 것이다. 판정을 받은 뒤 `package.json`에 정확한 버전으로 넣고, `scripts/runtime-packages.json`의 `direct`·`ui`에 그 패키지와 새 전이 패키지를 더한다. `npm run check`가 빠진 것을 알려 준다.
   - 이미 목록에 있는 패키지만 쓰는 부품(`card`, `badge`, `table` 같은 순수 마크업)은 판정 없이 더한다.
4. **CSP 확인.** 소스에 `dangerouslySetInnerHTML`, `<style>`, `document.cookie`·`localStorage`, `Math.random()`(렌더링 중)이 있으면 들이지 않거나 그 부분을 지운다. 지운 곳에는 `Codename:`으로 시작하는 주석을 남긴다(`sidebar.tsx` 참고).
   - 들이지 않는 부품: `chart`, `select`, `scroll-area`, `sonner`, `drawer`, 그리고 `next-themes`를 쓰는 예제.
5. **모양.** shadcn 기본 클래스는 되도록 그대로 둔다. 바꿀 때는 부르는 쪽에서 `className`으로 덮는다.
6. **확인.** `npm run check`, `npm run build`를 돌리고 두 테마에서 화면을 본다.

### 깨면 안 되는 보안 규칙

`npm run check`(소스)와 `npm run build`(산출물, 번들 가드)가 대부분을 막는다. 검사를 끄거나 예외를 더하지 말고, 막히면 설계를 바꾼다.

1. **HTML 문자열을 DOM에 넣지 않는다.** `dangerouslySetInnerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `DOMParser`를 쓰지 않는다. 출하 CSP는 `require-trusted-types-for 'script'`이므로 실행 중에도 막힌다.
2. **코드를 문자열로 만들지 않는다.** `eval`, `new Function`, 문자열을 넘기는 `setTimeout`을 쓰지 않는다.
3. **인라인 스크립트·스타일이 없다.** JSX에 `<script>`·`<style>`·`<link>`·`<iframe>`을 쓰지 않는다. CSS-in-JS도 `<style>`을 넣으므로 쓰지 않는다. 스타일은 Tailwind 클래스와 `globals.css`로만 둔다. `style={…}` 속성은 CSSOM이라 CSP에 걸리지 않지만, 되도록 클래스를 쓴다. 실행 중 `<style>`은 Radix 스크롤 잠금이 nonce를 달고 넣는 하나뿐이다(`src/lib/csp-nonce.ts`). 출하 CSP는 `style-src 'self' 'nonce-…'`이고 `'unsafe-inline'`은 없다.
4. **폼 `action`에 함수를 넘기지 않는다.** React 19가 `javascript:` URL을 넣는다. `ImeSafeForm`과 `onSubmit`을 쓴다.
5. **API가 준 값은 텍스트로만 그린다.** 앱 로그·빌드 출력 같은 `UntrustedBlock`은 `<UntrustedText>`로만 그리고, 링크·명령·마크업으로 해석하지 않는다(SEC-REQ-012). URL처럼 보여도 링크로 만들지 않는다.
6. **세션 자료를 스크립트가 읽는 저장소에 두지 않는다.** `localStorage`, `sessionStorage`, `indexedDB`, `document.cookie`를 쓰지 않는다. 출하 세션은 `HttpOnly` 쿠키다. 사이드바 열림·테마 같은 화면 상태도 메모리에만 둔다.
7. **네트워크는 API 클라이언트로만 한다.** `fetch`는 `src/api/client.ts`에서만 부른다. `X-Codename-Client: web`, `credentials: same-origin`, `mode: same-origin`, 상태 변경의 `X-CSRF-Token`이 거기서 붙는다. `WebSocket`·`EventSource`는 일회 티켓이 생길 때까지 쓰지 않는다(R-4).
8. **개발 Bearer를 출하하지 않는다.** `dev-bearer.ts`는 `src/session/index.ts`의 `import.meta.env.DEV` 분기에서만 가져온다. 번들 가드와 `check-dist`가 출하 번들에서 이를 찾으면 실패한다. 개발용 목 API(`dev/mock`)도 같다. `src/`·`test/`에서 가져오지 않는다.
9. **부트스트랩 작업을 부르지 않는다.** SC-11은 정적 안내다. `bootstrapBegin`·`bootstrapComplete`·`getOnboardingStatus`와 `/api/v1/bootstrap`은 웹에서 부르지 않는다(R-3).
10. **런타임 의존성을 더하지 않는다.** `dependencies`는 `scripts/runtime-packages.json`의 목록뿐이다. 더하려면 새 판정이 필요하다. 개발 도구를 더할 때도 라이선스 검사를 통과해야 하고, `DEPENDENCIES.md`에 적는다. Dependabot이 Tailwind·Radix 등을 올려 전이 패키지나 예외 버전(`lightningcss`·`tslib`·`pretendard`)이 바뀌면 `check-licenses`가 실패한다. 그때 목록과 예외를 다시 심사한다.
11. **산출물은 결정적이어야 한다.** 빌드에 시각·절대 경로·난수를 넣지 않는다. 같은 소스면 같은 바이트가 나와야 한다(R-11).
