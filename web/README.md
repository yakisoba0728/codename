# 웹 UI (v0.2)

v0.2 웹 1차(설치·서버·앱·배포·로그)의 React 앱이다. 조회 전용이고, 변경은 CLI·MCP의 계획 → 검토 → 적용으로 한다.

- 규칙의 근거는 [웹 UI v0.2 판정](../docs/design/rulings/web-ui-v02.md)이다. React 채택은 같은 문서의 「보충(2026-12-14): React 채택」이다.
- 화면 목록은 [05 §9](../docs/design/05-ux.md#9-웹-ui-정보-구조와-핵심-화면), 보안 규칙은 [03 §3.3·§3.5](../docs/design/03-security.md#35-관리-origin과-웹훅)다.
- **지금은 개발 도구다.** 판정 R-6을 채우기 전에는 CP가 이 번들을 제공하지 않는다. Go 코드에 `go:embed`도 없다.

## 구성

- **런타임 의존성.** `react`, `react-dom`뿐이다(`scheduler`는 `react-dom`이 끌어온다). 라우터·상태 관리·데이터 패칭·CSS-in-JS 라이브러리는 쓰지 않는다.
- **빌드·시험 도구.** Vite 7, TypeScript, Vitest, happy-dom, openapi-typescript를 `devDependencies`에 정확한 버전으로 고정한다. 목록과 라이선스는 [`DEPENDENCIES.md`](../DEPENDENCIES.md)에 있다.
- **Node.** `.nvmrc`의 정확한 버전을 쓴다. 다르면 `npm run check`가 실패한다(재현 빌드, R-11).
- **`go.mod`.** 울타리일 뿐이다. `node_modules` 안의 `.go` 파일을 최상위 `go build ./...`·`go vet ./...`·golangci-lint가 읽지 않게 한다.

## 명령

```console
$ cd web
$ npm ci --ignore-scripts
$ npm run dev          # 개발 서버(127.0.0.1:5173), /api를 CP로 프록시
$ npm run check        # 생성 타입 차이, 라이선스, 소스 규칙, tsc, vitest
$ npm run build        # dist/ 출하 번들과 산출물 검사(check-dist)
$ npm run generate     # api/openapi/openapi.yaml → src/api/schema.d.ts
```

CI의 `web` 잡도 같은 명령을 돈다. 추가로 다시 빌드해 두 결과의 해시가 같은지 본다.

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
- **출하 빌드.** 쿠키 세션만 쓴다(`src/session/cookie.ts`). `finishLogin`에 `sessionTransport: cookie`를 보내고, 응답의 `csrfToken`을 상태 변경 요청의 `X-CSRF-Token`으로 보낸다. 이 필드들은 아직 OpenAPI에 없다(R-6 1, `src/api/pending-contract.ts`). 그래서 지금 CP에서는 출하 빌드로 로그인할 수 없다.

## 폴더 구조

```text
web/
├── index.html              # 스크립트 하나(/src/main.tsx)만. 인라인 스크립트·스타일 금지
├── vite.config.ts          # 개발 프록시, vendor 청크 분리, 번들 가드
├── scripts/
│   ├── check-generated.mjs # schema.d.ts가 OpenAPI와 같은지
│   ├── check-licenses.mjs  # 런타임 의존성·라이선스·버전 고정·Node 버전
│   ├── check-source.mjs    # CSP·Trusted Types·세션 규칙(소스)
│   └── check-dist.mjs      # 같은 규칙(산출물)
├── src/
│   ├── main.tsx            # 진입점. 세션을 만들고 App을 그린다
│   ├── api/                # 생성 타입, 타입 있는 클라이언트, 오류, NDJSON, 페이지 넘김
│   ├── session/            # cookie(출하) / dev-bearer(개발 전용)
│   ├── router/             # 해시 라우트 표, useRoute, navigate, <Link>
│   ├── app/                # App(인증 흐름), Shell·Frame·Nav, 공개 상태 표지, 화면 표
│   ├── components/         # 공통 표시 부품(오류 카드, 빈 상태, 상태 배지, 시각, IME 안전 폼 …)
│   ├── hooks/useApi.ts     # 로딩·오류·완료 상태와 요청 취소
│   ├── i18n/               # 한국어·영어 문구
│   ├── lib/                # 순수 함수(상태 색)
│   ├── styles/base.css     # 공통 스타일과 디자인 토큰
│   └── pages/
│       ├── sc01-overview/  # 참조 화면(완성): Page, CSS 모듈, 순수 집계, 시험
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
   - `XxxPage.tsx`: 컴포넌트. `PageProps<"라우트 이름">`을 받는다.
   - `xxx.ts`: 불러오기·집계 같은 순수 함수.
   - `XxxPage.module.css`: 그 화면에만 쓰는 스타일.
   - `XxxPage.test.tsx`: 시험.
4. **문구.** `src/i18n/messages.ts`의 `ko`에 키를 더하면 `en`에도 같은 키가 필요하다(tsc가 막는다). 한국어·영어를 함께 쓴다. phase·kind·오류 코드·명령·시각 같은 기계 값은 번역하지 않는다.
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
- **모양.** 디자인 토큰과 공통 부품은 `src/styles/base.css`에 있다. 어두운 테마가 기본이고, 밝은 테마는 시스템 설정이나 상단 전환 버튼을 따른다. 색은 토큰(`--card`, `--border`, `--text-muted`, `--ok` …)만 쓰고 값을 직접 적지 않는다.
  - 머리: `PageHeader`에 `icon`·`description`·`actions`(새로 고침은 `button.secondary` + `Icon name="refresh"`)를 준다.
  - 묶음: 정보 묶음은 `section.card`(머리는 `card__header`), 목록 표는 `table-wrap` 안의 `table`, 이름·값 목록은 `Facts`, 숫자 요약은 SC-01의 `stats` 카드를 따른다.
  - 아이콘: `src/components/Icon.tsx`에서 고른다. 필요한 아이콘은 같은 파일에 24×24 선 아이콘으로 그려 넣는다. 아이콘 패키지는 런타임 의존성이 되므로 쓰지 않는다.
  - 버튼: 기본(주요 동작), `secondary`(보조), `ghost`(도구 막대), `icon-button`(아이콘만, `visually-hidden` 글자 필수).
- **시험.** `test/render.tsx`의 `renderPage`에 가짜 API 경로(`"GET /api/v1/…"`)를 주고 로딩·완료·빈 상태·오류(코드 표시와 다시 시도)를 확인한다. 픽스처는 `test/fixtures.ts`의 생성 타입 기반 함수로 만든다.

### 깨면 안 되는 보안 규칙

`npm run check`(소스)와 `npm run build`(산출물, 번들 가드)가 대부분을 막는다. 검사를 끄거나 예외를 더하지 말고, 막히면 설계를 바꾼다.

1. **HTML 문자열을 DOM에 넣지 않는다.** `dangerouslySetInnerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `DOMParser`를 쓰지 않는다. 출하 CSP는 `require-trusted-types-for 'script'`이므로 실행 중에도 막힌다.
2. **코드를 문자열로 만들지 않는다.** `eval`, `new Function`, 문자열을 넘기는 `setTimeout`을 쓰지 않는다.
3. **인라인 스크립트·스타일이 없다.** JSX에 `<script>`·`<style>`·`<link>`·`<iframe>`을 쓰지 않는다. CSS-in-JS도 `<style>`을 넣으므로 쓰지 않는다. 스타일은 CSS 파일(`base.css`, CSS 모듈)로만 둔다. `style={…}` 속성은 CSSOM이라 CSP에 걸리지 않지만, 되도록 클래스를 쓴다.
4. **폼 `action`에 함수를 넘기지 않는다.** React 19가 `javascript:` URL을 넣는다. `ImeSafeForm`과 `onSubmit`을 쓴다.
5. **API가 준 값은 텍스트로만 그린다.** 앱 로그·빌드 출력 같은 `UntrustedBlock`은 `<UntrustedText>`로만 그리고, 링크·명령·마크업으로 해석하지 않는다(SEC-REQ-012). URL처럼 보여도 링크로 만들지 않는다.
6. **세션 자료를 스크립트가 읽는 저장소에 두지 않는다.** `localStorage`, `sessionStorage`, `indexedDB`, `document.cookie`를 쓰지 않는다. 출하 세션은 `HttpOnly` 쿠키다.
7. **네트워크는 API 클라이언트로만 한다.** `fetch`는 `src/api/client.ts`에서만 부른다. `X-Codename-Client: web`, `credentials: same-origin`, `mode: same-origin`, 상태 변경의 `X-CSRF-Token`이 거기서 붙는다. `WebSocket`·`EventSource`는 일회 티켓이 생길 때까지 쓰지 않는다(R-4).
8. **개발 Bearer를 출하하지 않는다.** `dev-bearer.ts`는 `src/session/index.ts`의 `import.meta.env.DEV` 분기에서만 가져온다. 번들 가드와 `check-dist`가 출하 번들에서 이를 찾으면 실패한다.
9. **부트스트랩 작업을 부르지 않는다.** SC-11은 정적 안내다. `bootstrapBegin`·`bootstrapComplete`·`getOnboardingStatus`와 `/api/v1/bootstrap`은 웹에서 부르지 않는다(R-3).
10. **런타임 의존성을 더하지 않는다.** `dependencies`는 `react`·`react-dom`뿐이다. 더하려면 새 판정이 필요하다. 개발 도구를 더할 때도 라이선스 검사를 통과해야 하고, `DEPENDENCIES.md`에 적는다.
11. **산출물은 결정적이어야 한다.** 빌드에 시각·절대 경로·난수를 넣지 않는다. 같은 소스면 같은 바이트가 나와야 한다(R-11).
