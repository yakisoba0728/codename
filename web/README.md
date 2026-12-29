# 웹 UI (v0.2·v0.3)

웹 1차(v0.2: 설치·서버·앱·배포·로그)와 v0.3 화면(보안·감사, 도메인·터널, 백업·복원, 승인함, 시크릿·알림 설정, 명령 팔레트)의 React 앱이다. 관리 화면에서 변경 계획을 만들고 검토·승인·적용한다. 호스트에서 실행하는 작업은 CLI 명령으로 안내한다.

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
$ npm run test:unit    # Node에서 API, 세션, CLI 안내, 상태 계산, 개발용 모의 API 시험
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
| v0.3 보안·감사(`dev/mock/v03/security.ts`) | `listTokens`, `listAudit` |
| v0.3 도메인·터널(`v03/domains.ts`) | `listTunnel`, `getTunnel`, `listProviderAccount`, `getProviderAccount`. 라우트는 위 `listRoute`·`getRoute`가 `fixtures.ts`의 데이터로 답한다 |
| v0.3 백업(`v03/backups.ts`) | `listBackupPolicy`, `getBackupPolicy`, `listBackup`, `getBackup`, `listBackupDestination`, `getBackupDestination` |
| v0.3 승인(`v03/approvals.ts`) | `listApproval`, `getApproval`. 승인이 가리키는 계획은 `fixtures.ts`에 있다 |
| v0.3 설정(`v03/settings.ts`) | `listSecrets`, `getSecret`, `listNotification`, `getNotification` |

v0.3 모듈은 `api.ts`가 넘기는 `route()`로 자기 작업만 등록한다(같은 계약 검사). 먼저 등록한 작업이 이기므로 `api.ts`가 답하는 작업(라우트·계획)의 데이터는 모듈이 아니라 `fixtures.ts`에 둔다. 그래야 시간이 지나 목 세계를 다시 만들어도 사라지지 않는다.

### 데모 데이터

ID는 `00000000-0000-4000-8000-000000000<종류><번호>` 꼴이다. 종류 한 자리는 조직 `0`, 서버 `1`, 클러스터 `2`, 프로젝트 `3`, 환경 `4`, 앱 `5`, 리비전 `6`, 릴리스 `7`, 작업 `8`, 변경 계획 `9`다(`dev/mock/fixtures.ts`의 `KINDS`·`ID`). 아래 표는 끝 세 자리만 적는다.

| 대상 | 내용 |
|---|---|
| 조직 | `0a1` hanbit-labs(데이터 전부), `0a2` sandbox(빈 조직: 빈 상태) |
| 서버 | `101`~`103` Ready(workload·builder, workload, edge), `104` Degraded(디스크), `105` Unknown, `106` Pending, `107` Lost, `108` Decommissioned |
| 클러스터 | `201` prod-k3s Ready, `202` staging-k3s Progressing, `203` analytics-k8s Degraded. 노드 값은 서버 UID가 아니다(설계는 Kubernetes 노드를 서버 인벤토리와 따로 본다). 서버와 클러스터 화면은 서로 링크하지 않는다 |
| 프로젝트·환경 | `301` storefront(`401` production, `402` staging), `302` internal-tools(`403` production, `404` staging), `303` batch-jobs(`405` production, 앱 없음) |
| 앱 | `501` web Ready, `502` api Progressing(배포 중), `503` admin Degraded(OOMKilled), `504`·`505` staging의 web·api(`505`는 마지막 배포가 빌드 실패), `506` wiki, `507` status-page Mixed, `508` wiki Pending(첫 배포 전) |
| 작업 | `801` Shift(진행 중: 스트림이 열린 채 줄이 이어진다), `802` Succeeded, `803` Failed(`E-BUILD-001`), `804` RetryWait, `806` Queued, `807` PartiallyApplied, `808` Cancelled |
| 변경 계획 | `901` Applied(`801`의 계획), `902` AwaitingApproval(`508`의 첫 배포), `903` Expired(파괴적 서버 제거), `904` Planned(도메인 소유권 TXT), `905` Superseded·`906` Denied·`907` Ready(SC-14 승인용) |
| 라우트(SC-12) | storefront production의 `f21` shop·`f22` api(정상), `f23` wiki(터널), `f24` beta(소유권 TXT 대기), `f25` admin(소유권 실패), `f26` partners(인증서 발급 실패), `f27` static(인증서 곧 만료·DNS 관측값 차이) |
| v0.3 기타 | 터널 `f30`~`f33`, 공급자 계정 `f40`·`f41`, 승인 `f71`~`f77`(대기·대체됨·승인됨·거부됨·사용됨·만료됨). 백업·토큰·감사·시크릿·알림은 각 `v03` 모듈의 상수를 본다 |
| 로그 | 앱마다 간격·서비스가 다르다. `503`에는 여러 줄·잘린 줄·가린 값·HTML/URL처럼 보이는 줄, `505`에는 관측 공백(`gap`)이 있다 |

예: SC-03 `#/orgs/00000000-0000-4000-8000-0000000000a1/projects/00000000-0000-4000-8000-000000000301/envs/00000000-0000-4000-8000-000000000401/apps/00000000-0000-4000-8000-000000000502`, SC-05 `#/operations/00000000-0000-4000-8000-000000000801`, SC-08 `#/change-plans/00000000-0000-4000-8000-000000000902`, SC-12 `#/orgs/…a1/projects/…301/envs/…401/domains`, SC-14 `#/orgs/…a1/approvals/00000000-0000-4000-8000-000000000f71`.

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
│   ├── api.test.ts         # 실제 클라이언트로 부르는 시험
│   └── v03/                # v0.3 화면의 작업(security, domains, backups, approvals, settings)과 그 시험
├── scripts/
│   ├── runtime-packages.json # 런타임 패키지 목록(직접·React·UI 키트·글꼴)
│   ├── check-generated.mjs # schema.d.ts가 OpenAPI와 같은지
│   ├── check-licenses.mjs  # 런타임 목록·라이선스·예외·버전 고정·Node 버전
│   ├── check-source.mjs    # CSP·Trusted Types·세션·CSS 규칙(소스)
│   └── check-dist.mjs      # 같은 규칙(산출물), 글꼴·고지 파일
├── src/
│   ├── main.tsx            # 진입점. nonce를 넘기고 세션을 만들고 App을 그린다
│   ├── api/                # 생성 타입, 타입 있는 클라이언트, 오류, NDJSON, 페이지 넘김, UID→이름 목록(names)
│   ├── session/            # cookie(출하) / dev-bearer(개발 전용)
│   ├── router/             # 해시 라우트 표, useRoute, navigate, <Link>
│   ├── app/                # App(인증 흐름), Shell·Frame·AppSidebar·Breadcrumbs·names(대상 이름), 공개 상태 표지, 테마·언어 전환, 화면 표
│   │   ├── navigation.ts   # 메뉴 목록 하나(사이드바 묶음과 팔레트의 화면 항목이 여기서 나온다)
│   │   └── palette/        # 명령 팔레트(SC-09): 항목·검색 순수 함수(items), Dialog 안의 목록(CommandPalette)
│   ├── components/
│   │   ├── ui/             # shadcn/ui 소스(button, card, sidebar, sheet, dialog, dropdown-menu, table …)
│   │   └── *.tsx           # 우리 공통 부품(아래 「공통 부품」)
│   ├── hooks/              # useApi(로딩·오류·완료와 요청 취소), use-mobile(sidebar용)
│   ├── i18n/               # 한국어·영어 문구(screens/에 화면별 문구)
│   ├── lib/                # cn(utils), CSP nonce 전달(csp-nonce), 상태 색(phase), 화면에 보이는 모든 CLI 명령(cli)
│   ├── styles/globals.css  # Tailwind 진입점과 디자인 토큰(밝은·어두운 테마)
│   └── pages/
│       ├── sc01-overview/ … sc08-change-plan/   # 화면마다 Page, 순수 함수, 시험
│       ├── sc11-setup/     # 정적 설치 안내(API 호출 0)
│       ├── sc07-security/ sc12-domains/ sc13-backups/ sc14-approvals/   # v0.3 화면
│       ├── settings-secrets/ settings-notifications/                     # 조직 설정(v0.3)
│       ├── login/
│       └── not-found/
└── test/                   # 시험 도우미: 가짜 fetch, 픽스처(fixtures.ts 하나), 렌더링
```

v0.2 화면과 상태는 다음과 같다.

| 화면 | 경로 | 상태 | 부르는 작업 |
|---|---|---|---|
| SC-01 개요·인벤토리 | `#/` | 완성 | `listOrg`·`getAccess`(셸), `listServer`, `listCluster` |
| SC-02 프로젝트·환경 | `#/orgs/:org/projects`, `…/projects/:project/envs/:env` | 완성 | `listProject`, `listEnv`, `getProject`, `getEnv`, `listApp`, `listRelease` |
| SC-03 앱·서비스 상세 | `…/envs/:env/apps/:app`, `…/releases/:release` | 완성 | `getApp`, `listRelease`, `listRevision`, `listAssignment`, `getRelease`, `listTarget`, 이름용 `listServer`·`listPlacementGroup` |
| SC-04 서버·클러스터 | `#/orgs/:org/servers[/:server]`, `#/orgs/:org/clusters/:cluster` | 완성 | `listServer`, `listCluster`, `getServer`, `getCluster` |
| SC-05 배포 진행 | `#/operations[?org=&app=]`, `#/operations/:operation` | 완성 | `listOperations`, `getOperation`, `streamOperation`, `getApp`, `getRelease`, `listRoute`, 이름용 `listTarget` |
| SC-06 로그 | `…/apps/:app/logs` | 완성 | `getApp`, `getAppLogs` |
| SC-08 변경 차이 검토 | `#/change-plans/:plan` | 완성 | `getChangePlan`, 대상·범위 이름용 `getApp`·`getServer`·`getCluster`·`getProject`·`getEnv`. 차이의 `before`/`after`가 보이는 「출처」는 `UntrustedBlock.source`(글의 출처 표식)이며 변경의 근거가 아니다 |
| SC-11 설치 안내 | `#/setup` | 완성(정적) | 없음(R-3) |
| SC-07 공개 상태 표지 | 공통 틀 | 완성 | `getAccess`(이동할 때마다 다시 읽음) |
| 빵부스러기 | 공통 틀 | 완성 | `getProject`·`getEnv`·`getApp`·`getServer`·`getCluster`(이름 표시, 클라이언트마다 캐시) |

v0.2 화면은 모두 구현했다. 화면을 만들 동안 쓰던 스텁(`StubPage`, `stub.*` 문구)은 지웠다.

v0.3 화면은 다음과 같다. 변경 화면은 공통 계획 대화상자와 승인·적용 경로를 사용한다.

| 화면 | 경로 | 부르는 작업 |
|---|---|---|
| SC-07 보안·접속 | `#/orgs/:org/security` | `getAccess`, `listTokens` |
| SC-07 감사 기록 | `#/orgs/:org/audit[?action=&from=&until=]` | `listAudit`(필터는 URL 쿼리, 날짜는 UTC) |
| SC-12 도메인 | `…/envs/:env/domains[?route=]` | `listRoute`, 이름용 `listApp`·`listTunnel` |
| SC-12 터널 | `#/orgs/:org/tunnels[/:tunnel]` | `listTunnel`, `getTunnel`, `listProviderAccount`, `getProviderAccount`, 이름용 `listProject`·`listEnv`·`listRoute` |
| SC-13 백업·복원 | `#/backups[?backup=]` | `listBackupPolicy`, `listBackup`, `listBackupDestination`, `getBackup`(설치 범위, 조직 없음) |
| SC-14 승인함 | `#/orgs/:org/approvals[/:approval]` | `listApproval`, `getApproval`, 승인이 가리키는 `getChangePlan` |
| 설정: 시크릿 | `#/orgs/:org/secrets` | `listSecrets`(메타데이터만, 값 없음), 이름용 `listProject`·`listEnv`·`listApp` |
| 설정: 알림 | `#/orgs/:org/notifications` | `listNotification`(목적지 URL·자격 없음) |
| SC-09 명령 팔레트 | 공통 틀(`Ctrl K`·`⌘K`) | 메뉴 화면(`navigation.ts`), 최근 방문, 조직의 `listServer`·`listCluster`·`listProject`·`listEnv`·`listApp`·`listOperations` 앞쪽. 이동만 한다 |

## 화면 추가 규칙

새 화면을 더하거나 화면을 고칠 때 이 절을 따른다. 요약 화면은 `src/pages/sc01-overview`, 상세 화면은 `sc03-app`, 목록·스트림 화면은 `sc05-operations`가 본보기다.

### 파일 위치

1. **라우트.** `src/router/routes.ts`의 `ROUTES`에 패턴을 더한다(`/orgs/:org/...`). 매개변수 타입은 패턴에서 자동으로 나온다.
2. **화면 표.** `src/app/screens.tsx`의 `SCREENS`에 한 줄을 더한다. 화면 ID(05 §9), 제목 키, 왼쪽 메뉴 항목, 페이지 컴포넌트를 적는다. 메뉴에 새 항목이 필요하면 `src/app/navigation.ts`의 `navGroups`에만 더한다. 사이드바와 명령 팔레트가 같은 목록을 쓴다.
3. **페이지 폴더.** `src/pages/scNN-이름/`에 다음을 둔다.
   - `XxxPage.tsx`: 컴포넌트. `PageProps<"라우트 이름">`을 받는다. 스타일은 Tailwind 클래스로 쓴다.
   - `xxx.ts`: 불러오기·집계 같은 순수 함수.
   - `XxxPage.test.tsx`: 시험.
4. **문구.** 한 화면에서만 쓰는 문구는 `src/i18n/screens/<화면>.ts`에, 여러 화면이 함께 쓰는 문구는 `src/i18n/messages.ts`에 둔다. 화면 파일의 키는 그 파일의 `PREFIXES` 중 하나로 시작해야 하고, 다른 표의 키와 겹치면 안 된다(`messages.test.ts`가 막는다). `ko`에 키를 더하면 `en`에도 같은 키가 필요하다(tsc가 막는다). 쓰는 법은 아래 「문구 규칙」이다.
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
- **스키마 타입.** `src/api/types.ts`에서 가져온다(v0.3: `TokenMetadata`, `AuditEntry`, `Tunnel`, `ProviderAccount`, `Backup`, `BackupPolicy`, `BackupDestinationSummary`, `Approval`, `SecretRef`, `NotificationSummary`, `SubjectRef` 등). 화면 폴더에 같은 타입의 별칭(`type X = components["schemas"]…`)을 따로 두지 않는다. 필요한 타입이 없으면 `types.ts`에 더한다. `schema.d.ts`는 손으로 고치지 않는다. OpenAPI가 바뀌면 `npm run generate`를 돌리고 결과를 같은 커밋에 넣는다.
- **세션과 헤더.** 클라이언트가 처리한다. 화면은 세션·토큰·헤더를 다루지 않는다. 401은 클라이언트가 셸에 알리고, 셸이 로그인 화면으로 돌린다.

### 처리할 상태

모든 요청은 `useApi`로 시작해 `<AsyncContent>`로 그린다. 그러면 다음 넷이 같은 모양으로 나온다.

| 상태 | 표시 |
|---|---|
| 로딩 | `<Loading>`(`role="status"`) |
| 오류 | `<ProblemCard>`. 제목, 안정 코드(`E-…`), HTTP 상태, 요청 ID, 서버가 준 다음 조치, 다시 시도 버튼 |
| 빈 상태 | `<EmptyState command={cli.…}>`. 왜 비었는지와 다음에 할 일(05 §1) |
| 완료 | 데이터 |

- **경로 바뀜.** `useApi`가 이전 요청을 취소하고, 늦게 온 응답을 버린다. 페이지는 경로마다 새로 마운트된다.
- **접근성.** `PageHeader`의 `h1` 하나, 표에는 `caption`과 `th scope="col"`, 상태는 글자와 색을 함께 쓴다(`PhaseBadge`). 폼은 `ImeSafeForm`을 쓴다. 한국어 조합 중 Enter로 제출되지 않는다.
- **모양.** 디자인 규칙은 아래 「디자인 규칙」을 따른다.
- **시험.** `test/render.tsx`의 `renderPage`에 가짜 API 경로(`"GET /api/v1/…"`)를 주고 로딩·완료·빈 상태·오류(코드 표시와 다시 시도)를 확인한다. 픽스처는 아래 「시험 픽스처」를 따른다.
- **눈으로 확인.** `npm run dev:mock`으로 네 상태를 직접 본다. 로딩은 `slow`, 빈 상태는 `empty`(또는 sandbox 조직), 오류는 `fail` 시나리오다(「개발용 목 API」). 목에 없는 데이터가 필요하면 「목에 데이터·작업 더하기」를 따른다.

### 디자인 규칙

어두운 관리 콘솔(안쪽 사이드바, 빵부스러기 상단 막대, 카드, 표)이 기본 모양이다. 모든 화면이 아래 「공통 부품」으로 같은 모양을 낸다.

- **테마.** 어두운 테마가 기본이다(`index.html`의 `<html class="dark">`). 밝은 테마는 상단 버튼으로 바꾸고, 선택은 탭 메모리에만 둔다(`src/app/theme.ts`). 시스템 설정과 저장소는 쓰지 않는다.
- **색.** `globals.css`의 토큰 클래스만 쓴다. `bg-card`, `text-muted-foreground`, `border` 같은 shadcn 토큰과 상태 토큰 `success`·`warning`·`info`·`destructive`다. `text-zinc-400`, `#…` 같은 값을 직접 적지 않는다. 두 테마에서 함께 확인한다.
- **글꼴.** 본문은 Pretendard(`font-sans`), 기계 값(ID·phase·명령·경로)은 `font-mono`다. `--font-mono`는 일반 `monospace`를 Pretendard보다 앞에 둔다. 이름 있는 고정폭 글꼴이 없는 기기에서도 라틴 문자는 고정폭으로, 한글만 Pretendard로 그린다. 한국어 줄바꿈은 `globals.css`의 `word-break: keep-all`이 맡는다.
- **머리.** 화면은 `PageHeader`로 시작한다. `icon`(lucide 아이콘, 메뉴에 있는 화면은 `navigation.ts`의 같은 아이콘), `screen`(화면 ID), `description`, `actions`(`RefreshButton`, 보조 화면은 `HeaderLink`)를 준다. 대상 하나를 보는 화면(환경·앱·릴리스·로그·서버·클러스터·작업·계획)은 제목이 대상 이름이고, 상태는 `badges`, 상위 화면은 `back`이다.
- **빵부스러기.** 상단 막대는 조직 › 프로젝트 › 환경 › 앱, 또는 조직 › 서버·클러스터 › 대상을 이름으로 보인다(`src/app/Breadcrumbs.tsx`). 이름은 API 클라이언트마다 캐시하고(`src/app/names.ts`, SC-08의 대상·범위 이름도 같은 캐시), 읽지 못하면 줄인 ID를 보인다.
- **UID만 주는 참조의 이름.** 계약은 서버·배치 그룹·대상을 UID로만 가리키지만(`AssignmentSpec.serverRef`, `Placement.groupRef`, 릴리스 끝점의 `targetRef`, 파드의 `nodeRef`) 이름은 같은 범위에서 읽힌다. 화면은 UID마다 요청하지 않고 목록을 한 번씩만 읽어(`src/api/names.ts`의 `loadServerNames`·`loadGroupNames`·`loadTargets`, 쪽 수 상한 3) 이름을 `NamedRef`로 보인다. UID는 이름 아래에 그대로 남아 복사할 수 있고, 목록을 읽지 못하면 UID만 보인다.
- **배치 이름.** 릴리스·배정의 `placementRef`는 UID다. 이름은 `getApp`의 `ApplicationStatus.placements[]`(`{name, placementRef}`)에서 읽는다. 배정 이름(실제 서버에서는 UUID)으로 추측하지 않는다. 앱이 더는 선언하지 않는 배치는 이름이 없어 `PlacementRef`가 「배치」+줄인 UID로 보인다.
- **목록 순서와 필터.** `listRelease`·`listRevision`은 최신순(`createdAt` 내림차순, 같으면 `uid` 내림차순)을 계약으로 약속한다. 화면은 다시 정렬하지 않고, 최신 하나만 필요하면 `pageSize=1`로 읽는다(SC-02). 앱 화면의 배정은 `listAssignment?applicationRef=`로 그 앱 것만 읽는다(SC-03).
- **관측하지 않은 값.** 실제 서버는 `Server.status`의 `architecture`·`dataReachable`·`ports`를 채우지 않는다. `capabilities`는 연결된 에이전트 세션이 확인한 키만 `supported: true`로 준다(지금은 `rollout.restart`뿐이다). 이 값이 없으면 빈 표나 기본값 대신 「관측 없음」(`NotObserved`)을 보인다. 서버의 런타임은 `runtime.*` 능력이 아니라 상수 docker다(서버는 Docker 호스트, 클러스터가 Kubernetes).
- **묶음.**
  - 정보 묶음은 `Section`이다. 이름·값 목록은 `Facts`다. `Card`를 직접 쓰는 곳은 묶음이 아닌 SC-01 `StatCard`, SC-06 조회 조건, SC-11 안내, 로그인뿐이다.
  - 목록은 `Section flush` 안의 `DataTable`이다. 수는 `Section`의 `count`(읽을 글자는 `countLabel`)다.
  - 숫자 요약은 SC-01의 `StatCard`, API phase는 `PhaseBadge`, phase가 아닌 상태는 `ToneBadge`다.
  - 빈 상태는 `EmptyState`, 다음 할 일은 `NextStep`(명령은 `cli.*`), 오류는 `ProblemCard`(`Alert variant="destructive"`)다. 로딩은 `Loading`(스피너 + 뼈대)이다.
- **묶음 순서.** 요약 → 표 → 조건(`ConditionsSection`) → 다음 할 일(`NextSteps`, CLI 명령) 순이다. 화면 첫머리의 다음 할 일은 호스트에서 필요한 조치처럼 화면 전체 안내 하나만 둔다(SC-04·SC-14).
- **아이콘.** `lucide-react`에서 이름으로 가져온다(`import { Server } from "lucide-react"`). 글자 없이 아이콘만 있는 버튼에는 `sr-only` 글자를 넣는다. 장식 아이콘은 lucide가 `aria-hidden`을 붙인다.
- **버튼.** `Button`의 `variant`로 고른다. 주요 동작은 `default`, 보조는 `outline`, 도구 막대는 `ghost`, 아이콘만은 `size="icon-sm"`이다. 화면 이동은 `<Button asChild><Link …/></Button>`이다.
- **간격.** 화면 본문은 `Shell`이 `max-w-6xl`과 여백을 준다. 화면 안의 묶음은 `gap-6`, `Section` 안은 `SectionBody`(`p-5`, `gap-4`)가 맞춘다.
- **좁은 화면.** 768px 아래에서 사이드바는 시트가 된다. 표는 가로로 스크롤된다. 카드 격자는 `sm:`·`xl:` 열 수와 `@container`로 크기를 맞춘다.

### 공통 부품

`src/components/*.tsx`에 있다. 화면 폴더에 같은 역할의 부품을 새로 만들지 않는다. 변형이 필요하면 공통 부품에 prop을 더한다.

| 부품 | 언제 쓰나 |
|---|---|
| `PageHeader` | 모든 화면의 머리. `title`, `screen`, `description`, `icon`, `badges`, `back`(상위 화면), `actions` |
| `HeaderLink`, `RefreshButton` | 머리의 보조 화면 링크(로그, 배포 작업 등)와 새로 고침 |
| `Section`, `SectionBody`, `SectionNote` | 화면 안의 묶음. 제목·설명·`icon`·`count`·`aside`(묶음 오른쪽의 상태 표시)를 받는다. 표만 담으면 `flush`, 안쪽 묶음은 `level={3}`. 덧붙이는 한 줄 설명은 `SectionNote` |
| `DataTable` | 모든 표. `caption`(화면에서는 숨김), `columns`(`label`, `align`, `hidden`=`sr-only` 열 제목). 묶음 밖이나 `SectionBody` 안의 표는 `framed`, 좁은 화면 가로 스크롤 기준은 `minWidth` |
| `Facts` | 이름·값 목록(요약 묶음) |
| `ConditionsTable`, `ConditionsSection` | API `conditions`. 비어 있고 `none` 문구가 없으면 묶음을 그리지 않는다 |
| `PhaseBadge`, `ToneBadge` | API phase는 글자 그대로 `PhaseBadge`로 보인다(색·아이콘은 `src/lib/phase.ts`의 한 표). 「확인 필요」「실시간」「되돌릴 수 없음」처럼 phase가 아닌 상태는 `ToneBadge tone="ok\|progress\|warn\|bad\|neutral"` |
| `TextLink`, `RowLink` | 본문 링크, 표 행 끝의 「… 보기」 링크. 둘 다 `<Link>` 위에 있다 |
| `Code`, `Dash`, `NotObserved`, `YesNo`, `Ident`, `Time` | 기계 값(`font-mono`), 값 없음(—), 관측하지 않음(「관측 없음」), 예·아니요(글자+아이콘), UID(줄여 보이고 전체는 `title`), 시각(절대·상대·둘 다, 시간대 포함) |
| `NamedRef`, `PlacementRef` | UID로만 받은 서버·그룹·대상·배치의 이름(아래에 UID). 이름을 모르는 배치는 「배치」+줄인 UID |
| `UntrustedText` | API가 준 이름·메시지·로그. 텍스트로만 그린다 |
| `EmptyState`, `NextStep`, `NextSteps`, `Command` | 빈 상태, 다음 할 일(여럿이면 `NextSteps`로 묶는다), 복사할 명령. 명령 문자열은 아래 「CLI 명령」을 따른다 |
| `PartialNote` | `collectPages`가 상한에 걸려 일부만 읽은 목록 |
| `AsyncContent`, `Loading`, `ProblemCard` | 요청의 로딩·오류·빈 상태·완료 |

### 문구 규칙

- **말투.** 한국어는 「…합니다」체로 쓴다. 안내는 주어 없이 할 일을 쓴다(「CLI에서 계획을 만들어 검토한 뒤 적용합니다」). 영어는 같은 뜻의 평서문이다.
- **용어.** operation은 작업, placement는 배치, target은 대상, release는 릴리스, revision은 리비전, change plan은 계획이다. 화면 이름(`screen.*`)도 이 용어를 따른다.
- **같은 자리는 같은 말.** phase 열 제목은 「상태」(영어 `Phase`), 다른 화면으로 가는 링크는 「… 보기」(영어 `Open …`), 상위 화면으로 돌아가는 링크는 그 화면 이름이다.
- **기계 값은 번역하지 않는다.** phase·kind·reason·오류 코드·명령·경로·ID는 원문 그대로다. 시각은 절대 시각과 시간대를 함께 보인다(05 §10).
- **쓰지 않는 키는 지운다.** 화면을 고쳐 키가 남으면 `ko`·`en`에서 함께 지운다. `src/i18n/completeness.test.ts`가 `ko`·`en`의 자리표시자(`{name}`) 일치, 쓰지 않는 키, 말투(`ko` 문장은 「…다.」로 끝남, 같은 값은 기계 값만, 빈 문구·앞뒤 공백 금지)를 검사한다. 기계 값이라 `ko`·`en`이 같은 키는 그 시험의 `MACHINE_VALUES`에 이유와 함께 더한다.

### CLI 명령

호스트에서 직접 실행하는 단계와 CLI로 진행할 수 있는 작업에는 복사할 명령을 제공한다. 공용 명령은 `src/lib/cli.ts`에서 만든다. v0.2 화면은 `cli.*`, v0.3은 영역별 객체(`securityCli`, `domainCli`, `backupCli`·`restoreCli`, `approvalCli`, `secretCli`, `notificationCli`)와 본문 도우미(`rotateBody`, `bindBody`·`revokeBody`, `setBody`·`testBody`, `rollbackBody`)다. 화면 폴더에 `commands.ts`를 두거나 명령 문자열을 직접 쓰지 않는다. 공용 명령은 `cli.test.ts`에서, 기능별 조합과 노출 범위는 각 화면 시험에서 확인한다.

- **근거는 구현이다.** 명령 형식은 `internal/client/cli`를 따른다. ID는 UUID이고 마지막 경로 ID는 위치 인자, 범위는 `--org`·`--project`·`--environment`다. `--dry-run`으로 계획만 만든다. 승인 대기 중에는 계획 검토와 승인 목록을 안내한다. `approval approve`·`approval deny`·`plan apply`는 모두 `--plan-digest <digest>`를 쓰고, 승인 상세의 적용 명령에는 `--approval-ref <approval-id>`도 넣는다. 앱이 없는 환경의 첫 단계는 `spec apply`다(`app deploy`는 있는 앱만 받는다).
- **화면 값은 검사해서 넣는다.** 형식이 맞지 않는 ID·digest·서비스 이름은 `<org-id>` 같은 자리표시자가 된다. URL이나 API가 준 글자가 복사한 명령을 타고 셸에 들어가지 않는다.
- **새 명령.** `cli.ts`에 빌더를 더하고 `cli.test.ts`에 시험을 더한다. 빌드한 `codename`으로 실행해 사용법 오류(종료 2)가 나지 않는지 확인한다.

### 시험 픽스처

- **한 파일.** 화면 시험의 픽스처는 모두 `test/fixtures.ts`에 둔다. 화면 폴더에 `testdata.ts` 같은 파일을 만들지 않는다.
- **고정값.** 시각은 `T0`·`T1`, ID는 `ORG_ID`·`PROJECT_ID`·`ENV_ID`·`APP_ID`·`OP_ID`·`PLAN_ID` 같은 상수, 경로는 `ENV_PATH`·`APP_PATH`·`OP_PATH`를 쓴다.
- **빌더.** `server`, `cluster`, `project`, `environment`, `application`, `release`, `operation`, `logRecord` 같은 함수가 생성 타입을 돌려준다. 바꿀 값만 인자나 `…With` 변형으로 준다. 새 빌더도 생성 타입을 돌려주고 기본값은 최소로 둔다.
- **v0.3 빌더.** `routeWith`·`tunnelWith`·`accountWith`(SC-12), `approval`·`changePlan`과 `APPROVAL_NOW` 기준 시각(SC-14), `token`·`auditEntry`(SC-07), `backupPolicy`·`backup`·`backupDestination`(SC-13), `secretRef`·`notification`(설정). 화면 시험은 필요하면 이를 감싸는 한 줄 도우미만 둔다.
- **가짜 API.** 응답은 `test/fake-fetch.ts`의 `json`·`problem`·`ndjson`, 렌더링은 `test/render.tsx`의 `renderPage`·`renderApp`·`click`·`settle`이다. 등록하지 않은 경로는 404 `E-TEST-404`다.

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
