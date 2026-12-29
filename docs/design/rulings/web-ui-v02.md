# 웹 UI v0.2 1차 판정

- **날짜**: 2026-12-08
- **근거 브랜치**: `feat/web-ui` `dca3279a`
  - `web/`의 정적 번들이다. 조회 전용이고 런타임 의존성이 없다.
  - 사람 세션 토큰은 탭 메모리에 두고 `Authorization: Bearer`로 보낸다.
  - 개발 서버 프록시로만 쓴다.
- **정본 근거**: [03 §3.5](../03-security.md#35-관리-origin과-웹훅), [03 §3.3](../03-security.md#33-지연-실행과-스트림), [D-047](../00-decisions.md#d-047-터널사설-접속도메인-자동화), [D-045](../00-decisions.md#d-045-구현-착수-방식), SEC-REQ-004·012·013·028, 06 UI-12, 12 §5.1(부트스트랩 작업은 Unix 소켓 전용)

## 결론

1. **① 웹 세션은 정본대로 `__Host-` `HttpOnly` 쿠키다.**
   - 메모리 Bearer는 XSS 한 번이면 토큰이 밖으로 나간다. 그래서 개발 프록시에서만 허용하고 출하하지 않는다.
   - API 변경 범위는 셋이다: 쿠키 보안 방식, `finishLogin`의 쿠키 전달, CSRF 토큰(R-1).
   - CLI·MCP·자동화의 Bearer는 그대로다.
2. **② 서빙은 `api`가 관리 출처에서 제품 바이너리에 내장한 정적 번들로 한다.**
   - 별도 출처는 쓰지 않는다. CORS와 교차 출처 쿠키가 생기기 때문이다.
   - `index.html`마다 nonce CSP를 붙이고, `frame-ancestors 'none'`과 Trusted Types를 쓴다(R-2).
3. **③ SC-11 웹 첫 관리자 등록은 허용하지 않는다.**
   - 원격 첫 관리자는 위협 모델이 막는 경로다(03 위협 표 「최초 등록」, SEC-REQ-004·013).
   - 웹 SC-11은 API를 부르지 않는 정적 안내다(R-3).
4. **④ NDJSON에는 티켓을 두지 않는다.**
   - 쿠키 세션과 Fetch Metadata(`Sec-Fetch-Site: same-origin`), 웹 전용 요청 헤더로 지킨다.
   - 일회 티켓은 헤더를 붙일 수 없는 WebSocket·EventSource에만 쓴다.
   - 연결 중 회수·만료 때 끊는 규칙은 03 §3.3 그대로다(R-4).
5. **⑤ 생성기 전용 devDependency 예외 2건을 허용한다.**
   - `argparse@2.0.1`(Python-2.0)
   - `type-fest@4.41.0`(MIT OR CC0-1.0, MIT 선택)
   - 조건은 `dist/`에 들어가지 않는 것이다(R-5).
6. **main 승격 조건은 R-6이다.**

## 판정 1. 웹 세션 방식과 API 변경 범위

- **정본.** 03 §3.5는 v0.2 웹의 관리 세션에 다음을 요구한다.
  - `__Host-` 쿠키
  - `Secure`·`HttpOnly`
  - CSRF와 Origin 검사
  - 같은 이름 쿠키가 둘 이상이면 거부
- **1차 구현.** 토큰을 탭 메모리에 둔다. Web Storage보다는 낫다. 하지만 스크립트가 읽을 수 있어서, 렌더링 결함 한 번에 세션이 밖으로 나간다.
- **판정.** 정본을 바꿀 근거가 없다. 1차의 메모리 Bearer는 개발 프록시 전용이다.

### R-1. 쿠키 세션(필수)

- **로그인.**
  - `finishLogin`에 선택 입력 `sessionTransport: cookie|bearer`를 둔다. 기본은 `bearer`라 CLI는 바뀌지 않는다.
  - `cookie`는 관리 출처의 같은 출처 요청에서만 받는다. 조건은 Origin이 일치하고 `Sec-Fetch-Site: same-origin`인 것이다.
  - 응답은 `Set-Cookie: __Host-codename-session=…; Path=/; Secure; HttpOnly; SameSite=Strict`다.
  - 본문에는 토큰을 싣지 않고, 세션에 결속한 `csrfToken`을 싣는다. 그래서 `SessionIssued.token`은 선택이 된다. (2026-12-15 보충: 필드 이름은 `sessionToken`이다)
- **보안 방식.**
  - OpenAPI `securitySchemes`에 `HumanCookie`(`apiKey`, `in: cookie`, `name: __Host-codename-session`)를 더한다.
  - 사람 세션 작업은 `HumanBearer`와 `HumanCookie` 중 하나를 받는다.
  - 자동화·AI·설치 작업에는 쿠키를 허용하지 않는다.
- **거부 조건.** 다음 경우 요청을 거부한다.
  - 쿠키와 `Authorization`이 함께 옴
  - 같은 이름 쿠키가 둘 이상임
  - 쿠키 세션의 상태 변경 요청에 `X-CSRF-Token` 불일치나 Origin 불일치가 있음. 로그아웃도 상태 변경 요청이다.
- **기존 규칙은 그대로다.**
  - 승인·MFA 같은 쓰기는 이 단계의 웹 범위가 아니다(조회 전용).
  - 쿠키 세션도 HumanBearer와 같은 세션 저장소·만료·회수를 쓴다.
  - 관리 출처가 바뀌면 이전 세션을 무효로 한다(SEC-REQ-028).
- **새 오류 코드는 없다.** 인증 실패는 `E-AUTH-001`, CSRF·Origin 실패는 기존 인가 거부 코드다.

## 판정 2. 서빙 방식과 CSP

- **판정.** `api`가 관리 출처에서 번들을 제공한다.
  - 같은 출처이므로 CORS가 없고, `SameSite=Strict` 쿠키가 그대로 동작한다.
  - 번들은 제품 바이너리에 내장한다(`go:embed`). 그래서 릴리스 서명·SBOM 범위에 들어가고, 실행 중에 밖에서 받아 오지 않는다.
- **별도 출처를 버린 이유.** 별도 출처는 CORS 허용, 교차 사이트 쿠키, 두 번째 TLS 종단을 만든다. SEC-REQ-012의 공격면이 넓어진다.

### R-2. 서빙과 헤더(필수)

- **경로.**
  - `GET /`는 `index.html`, `GET /assets/<해시 이름>`은 정적 파일이다.
  - 라우팅은 해시 경로(`#/…`)다. 그래서 서버 쪽 fallback이 없다.
  - 앱 호스트·업로드 출처·프리뷰 호스트에서는 제공하지 않는다.
  - Host·Origin이 관리 출처가 아니면 지금 미들웨어(`origin.go`)대로 거부한다.
- **`index.html` 응답.**
  - 요청마다 새 nonce(128비트 이상)를 만들고, `Cache-Control: no-store`를 보낸다.
  - `Content-Security-Policy`는 다음과 같다.

    ```
    default-src 'none'; script-src 'nonce-<n>' 'strict-dynamic'; style-src 'self'; img-src 'self'; font-src 'self';
    connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none';
    require-trusted-types-for 'script'
    ```

  - (2026-12-14 2차 보충으로 개정: `style-src 'self' 'nonce-<n>'`. `<n>`은 같은 응답의 `script-src` nonce다.)
  - 함께 보내는 헤더는 다음과 같다.
    - `X-Frame-Options: DENY`
    - `X-Content-Type-Options: nosniff`
    - `Referrer-Policy: no-referrer`
    - `Cross-Origin-Opener-Policy: same-origin`
    - `Cross-Origin-Resource-Policy: same-origin`
- **정적 파일.**
  - 해시 이름이므로 `immutable` 캐시를 쓴다.
  - API 응답과 정적 응답 모두 `frame-ancestors 'none'`(또는 `X-Frame-Options: DENY`)을 싣는다.
- **번들 규칙.** 인라인 스크립트·스타일·`eval`이 없어야 한다. 빌드 산출물 검사로 확인한다. (2026-12-14 2차 보충으로 개정: 실행 중에 nonce를 달고 들어가는 Radix의 `<style>` 하나만 예외다)

## 판정 3. SC-11 웹 첫 관리자 등록

- **정본.**
  - 03 위협 표는 「원격 첫 관리자」를 로컬 일회 승인으로 막는다.
  - 12 §5.1은 첫 관리자 쓰기와 설치 상태 조회를 Unix 소켓 전용으로 생성한다. 관리 라우터 허용 목록에는 넣지 않는다.
  - 「v0.2 웹의 상태 조회는 인증 경계를 등록한 후 노출」한다.
- **판정.** 웹에서 첫 관리자를 만들지 않는다. 관리자가 생기기 전의 웹 요청에는 인증 주체가 없다. 그래서 그 요청을 받는 순간 원격 첫 관리자 경로가 된다.

### R-3. SC-11(필수)

- 웹 SC-11은 API를 부르지 않는 정적 안내다. 1차의 `getOnboardingStatus` 호출은 지운다. 그 작업은 Unix 소켓 전용이라 관리 라우터에서는 닿지 않는다.
- 안내 내용은 다음 넷이다.
  - 설치 호스트에서 `codename-server init`
  - MFA 등록
  - 복구 키트 보관
  - 비공개 접속(05 SC-11)
- 로그인 뒤의 설치·접속 상태는 `getAccess`로 보인다.
- 부트스트랩 작업(`bootstrapBegin`·`bootstrapComplete`·`getOnboardingStatus`)을 관리 라우터에 여는 변경은 이 판정이 허용하지 않는다.

## 판정 4. NDJSON 스트림의 티켓과 Origin

- **정본.**
  - 03 §3.3은 WebSocket에 「단기 일회 티켓과 관리 Origin」을 요구한다.
  - NDJSON에는 「초기 인가와 연결 유지 중 회수」를 요구한다.
- **티켓을 두지 않는 이유.**
  - 브라우저의 같은 출처 `fetch` GET은 `Origin`을 보내지 않을 수 있다. 그래서 Origin만으로는 확인할 수 없다.
  - 대신 Fetch Metadata와 웹 전용 헤더를 쓴다. 웹 전용 헤더는 교차 출처라면 사전 요청을 강제한다.
  - 티켓은 헤더를 붙일 수 없는 전송(WebSocket·EventSource)에만 필요하다. v0.2 1차에는 둘 다 없다.

### R-4. 스트림(필수)

- **쿠키 세션의 조회·스트림 요청이 지켜야 할 것.**
  - `Sec-Fetch-Site: same-origin`이어야 한다. `cross-site`·`same-site`·값 없음은 거부한다.
  - `X-Codename-Client: web`이 있어야 한다.
- **Bearer 요청.** 지금 그대로다. CLI는 브라우저가 아니므로 Fetch Metadata를 요구하지 않는다.
- **`getAppLogs`·`streamOperation`의 NDJSON.**
  - 시작할 때 주체·대상·세대를 확인한다.
  - 세션 회수·만료·대상 교체 때 스트림을 끝낸다(03 §3.3, `StreamEnd.reason: revoked`).
- **후속 WebSocket·EventSource.**
  - 도입할 때 관리 출처에서 발급하는 단기 일회 티켓을 쓴다(30초 이하, 대상·목적 결속).
  - Origin 검사도 함께 한다.
  - 이 판정은 그 API를 정하지 않는다.

## 판정 5. 생성기 전용 라이선스 예외

- **판정.** 두 건 모두 허용한다.
  - `argparse@2.0.1`(Python-2.0)은 js-yaml이 끌어오는 CLI 파서다. PSF 조건은 허용형이고 카피레프트가 아니다.
  - `type-fest@4.41.0`은 이중 라이선스에서 MIT를 고른다.
  - 둘 다 `openapi-typescript` 생성기만 쓴다. 배포물에 들어가지 않는다.
- **선례.** 11 §3.2의 CI 전용 도구(golangci-lint)와 같은 틀이다.

### R-5. 예외 조건(필수)

- `check-licenses.mjs`의 `REVIEWED`는 경로와 정확한 버전으로 둔다. 지금 그대로다. 버전이 바뀌면 다시 심사한다.
- `dist/` 산출물과 소스맵에 `argparse`·`type-fest` 코드나 경로가 없어야 한다. 빌드 뒤 검사로 확인한다.
- 런타임 `dependencies` 0을 유지한다. (2026-12-14 보충으로 개정: 정확히 `react`·`react-dom`·`scheduler`. 같은 날 2차 보충으로 다시 개정: `web/scripts/runtime-packages.json`의 목록)
- 빌드 도구 목록(`DEPENDENCIES.md`)에 두 예외와 사유를 적는다.

## main 승격 조건

### R-6. 승격 조건(필수)

1. **OpenAPI·청사진.**
   - R-1의 변경을 `api/openapi/openapi.yaml`에 넣는다: `HumanCookie`, `finishLogin.sessionTransport`, `SessionIssued.csrfToken`과 `token` 선택화.
   - 같은 변경을 `final/blueprint/openapi.yaml`과 `api/blueprint.sha256`에 동기화한다.
   - 웹 생성 타입(`schema.d.ts`)의 차이 검사가 통과해야 한다.
2. **CP 서빙.** R-2의 내장 번들 서빙과 헤더, R-4의 요청 검사가 `api`에 들어간다.
3. **웹 세션.** 웹 번들이 쿠키 세션만 쓴다. 메모리 Bearer 코드는 개발 프록시 빌드에만 남긴다. 출하 빌드에는 없어야 한다.
4. **CI 잡(Runquill, D-072).** `web` 잡을 더하고, 필수 검사로 둔다. 잡이 하는 일은 다음과 같다.
   - `npm ci --ignore-scripts`
   - `npm run check`: 생성 타입 차이, 라이선스, `tsc`, `vitest`
   - `npm run build`
   - R-2·R-5의 산출물 검사: 인라인 스크립트·`eval` 0, 예외 패키지 0
   - 내장 번들과 `dist/`의 해시 일치
5. **SEC-REQ-012 시험(UI-12, 브라우저 자동화).** 실제 브라우저로 내장 번들을 연다.
   - 합성 이름·로그·이미지에서 스크립트 실행 0건이어야 한다.
   - 다른 출처와 같은 사이트의 다른 출처에서 다음이 모두 0건이어야 한다.
     - 상태 변경
     - NDJSON 읽기
     - 프레임 삽입
   - CSRF 토큰 없는 로그아웃은 거부돼야 한다.
   - 쿠키와 Bearer를 함께 보내면 거부돼야 한다.
   - 같은 이름 쿠키 두 개는 거부돼야 한다.
   - nonce가 응답마다 달라야 한다.
   - 세션 회수 뒤 열린 NDJSON이 끝나야 한다.
6. **SEC-REQ-028 시험.**
   - 웹 공통 틀의 공개 상태 표지가 `getAccess`의 공개 값과 같아야 한다.
   - 관리 출처를 바꾼 뒤 이전 쿠키 세션은 거부돼야 한다.
   - 기본 설치에서 외부 관리 포트는 0이어야 한다. 웹 서빙이 새 리스너를 열지 않는다.
7. **SC-11.** 정적 안내만 보이고, 부트스트랩 작업 호출이 0건이어야 한다.

조건을 채우기 전에는 `web/`를 main에 넣지 않는다. 넣더라도 CP가 서빙하지 않는 개발 도구로만 둔다.

## 버린 안

- **메모리 Bearer 출하.** XSS 한 번이면 세션이 밖으로 나간다. 03 §3.5와 어긋난다.
- **별도 출처 서빙.** CORS와 교차 사이트 쿠키가 필요하다.
- **웹 첫 관리자 등록.** 원격 첫 관리자 경로가 열린다.
- **NDJSON 일회 티켓.** 헤더를 붙일 수 있는 `fetch`에는 쿠키와 Fetch Metadata로 충분하다. 티켓 발급 API만 늘어난다.
- **예외 2건 거부와 생성기 교체.** 배포물 영향이 없는데 생성 계약을 바꾸게 된다.

## 정본 반영

| 파일 | 위치 | 내용 |
|---|---|---|
| `final/00-decisions.md` | D-047 | 해석(2026-12-08, 웹 UI v0.2 1차) 추가, 상태 줄 보충 |
| `final/00-decisions.md` | B.3 | 변경 기록 한 행 |
| `final/03-security.md` | §3.5 | 웹 쿠키 세션·CSRF·Fetch Metadata·서빙·CSP·SC-11 |
| `final/11-risk-legal.md` | §3.2 | 웹 번들 개발 전용 npm 도구와 예외 2건 |
| `final/12-impl-blueprint.md` | §5.1 | SC-11 정적 안내, 부트스트랩 작업 비노출 |
| `final/README.md` | 설계 판정 목록 | 이 판정 한 행 |

청사진 OpenAPI(`final/blueprint/`)는 이번에 바꾸지 않았다. R-6 1항에서 구현과 함께 동기화한다. (2026-12-15 보충으로 동기화했다: `docs/design/blueprint/openapi.yaml`) 변경 차이는 `web-ui-v02.diff`다.

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `30d7a4626a0e55ccf264472a1c5ba99835f2c8b9105d0e0ea9d368c5f6e1e37d` | `cc47bb571e63d761fbefd1ee4f02ba59d1d5d1451fae5c3c95beba8666875122` |
| `final/03-security.md` | `8f9adfb9847c97dc4608b1c591aa1d10c4d632a53bf0d648ecf37626bbd019d4` | `f15e7c2d6f1a93fd2c1a2a30351506e1fde586d4e1f72105ce3a8f35cc58bb61` |
| `final/11-risk-legal.md` | `3b879225a59928e2ab626f7fc4c9ebcaa4cf9644dfdab3197c374f329a63d72a` | `ebcd0d148b1e0585889a269fa6b05f50409ee4c78fa55760cf47c840d552f7d8` |
| `final/12-impl-blueprint.md` | `6e9b5070d9a29ea593c57893122e155d7d411bc3456eb8364663fddcdd2670fa` | `27d52bfce2e902f1a846a8e04008d70b5dfe2dcfec80a2b2ba69392bc46e217d` |
| `final/README.md` | `f367fc11c415039540b701075e80861a1f5bc6103b8460436284ce5ee1269296` | `b0902cf8e23bc49ee43d034517f36d4c80ee609caf7733090ed0f2ff4f31e0a3` |

00·12·README의 이전 값은 wave3 판정의 새 값과 같다. 구현 쪽 고정 파일(`backend/**/*.sha256`·`*.lock`)은 이 문서들을 고정하지 않는다.

### 동결 해시

`v1-freeze-manifest.md5`는 동결 당시의 기록이므로 고치지 않았다. 이 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.

## 검증

- **변경 범위.** 판정 직전에 `final/*.md` 전체의 md5를 떠 두었다. 지금과 다른 것은 위 다섯 파일뿐이다. 청사진은 바꾸지 않았다.
- **링크·앵커·표.** 판정 문서와 바뀐 정본 파일에서 이상 0건이다.

## 보충(2026-12-08): 내장 번들의 공급 방식

**질의.** `go:embed`로 넣을 번들을 어떻게 공급하는가?
- (a) 빌드 산출물을 Go 패키지 디렉터리에 커밋하고, CI가 npm 빌드 결과와 해시를 대조한다.
- (b) 릴리스 빌드에서 `npm ci`·`npm run build`를 먼저 돌린다.

### 판정: (a)

**재현성.**
- 릴리스 빌드는 Go 도구 체인과 커밋된 파일만으로 끝난다. `go build`·`go install`·오프라인 번들 빌드가 npm 레지스트리와 Node 버전에 기대지 않는다.
- 같은 커밋의 바이너리는 같은 번들 바이트를 담는다.
- (b)는 릴리스 때마다 npm 레지스트리 접근과 Node 실행을 다시 하므로, 빌드 시점의 환경 차이가 산출물로 들어온다.

**공급망.**
- npm 도구는 11 §3.2의 CI 전용 도구와 같은 자리에 둔다. CI에서만 실행하고, 서명하는 릴리스 환경에서는 실행하지 않는다.
- (b)는 수백 개 개발 의존성의 코드를 릴리스 서명 환경에서 실행한다.

**SBOM.**
- 번들은 런타임 의존성 0인 자사 코드다. 그래서 제품 SBOM에는 자사 구성요소 하나로 적는다. 적는 값은 번들 해시와 원본 커밋이다. (2026-12-14 보충으로 개정: React 세 패키지의 이름·버전·라이선스를 함께 적는다. 같은 날 2차 보충으로 다시 개정: 번들에 들어간 런타임 패키지 전체와 스타일시트 원천)
- 빌드 도구(npm 패키지·Node 버전)는 빌드 도구 목록에서 추적한다. golangci-lint와 같은 처리다.
- CI 대조가 「커밋된 번들 = 그 커밋의 소스를 고정 도구로 빌드한 결과」를 보장하므로, 출처 기록이 성립한다.

**대가.** 생성물 커밋으로 diff가 커진다. 아래 R-11로 관리한다.

### R-11. 공급과 대조(필수, R-6 4항 보강)

- **위치.** 번들은 `internal/cp/webui/dist/`처럼 `go:embed`를 하는 패키지 아래에 둔다. 디렉터리에 생성물임을 적고, 손으로 고치지 않는다. 해시 목록 파일(`dist.sha256`)을 함께 커밋한다.
- **결정적 빌드.**
  - Node 버전을 고정한다(CI 이미지 digest 또는 `.nvmrc`의 정확한 버전).
  - Vite 산출물에 시각·절대 경로를 넣지 않는다.
  - 같은 입력에서 바이트가 같아야 한다.
- **CI `web` 잡.**
  - `npm ci --ignore-scripts` → `npm run build`로 다시 빌드한다.
  - 다시 빌드한 결과를 커밋된 `dist/`·`dist.sha256`과 바이트 단위로 대조한다. 다르면 실패다.
  - `web/src`·`web/package-lock.json`이 바뀐 PR은 같은 커밋에서 `dist/`도 갱신해야 한다.
- **릴리스.**
  - 릴리스 워크플로는 npm을 실행하지 않는다.
  - 릴리스 SBOM에 번들 구성요소(해시·원본 커밋)를 적는다.
  - 빌드 도구 목록에 Node 버전과 `package-lock.json` 해시를 적는다.
- **시험.**
  - `dist/`를 바꾸고 소스를 그대로 두면 CI가 실패해야 한다.
  - 소스를 바꾸고 `dist/`를 그대로 두면 CI가 실패해야 한다.
  - 깨끗한 환경에서 두 번 빌드한 결과의 해시가 같아야 한다.

### 정본 반영(보충)

`final/11-risk-legal.md` §3.2의 웹 번들 항목에 「npm은 CI에서만, 릴리스는 커밋된 번들을 내장하고 CI가 다시 빌드해 대조」를 더했다.

같은 차례에 README와 `review/final/d-plan.md`의 `main` SHA를 `7803db10`으로 갱신했다. 변경 차이는 `main-7803db10-web-embed.diff`다.

| 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/README.md` | `b0902cf8e23bc49ee43d034517f36d4c80ee609caf7733090ed0f2ff4f31e0a3` | `c9810c7dee1f50de6ca8f7c50443a4606eff9ded03fdda1b1656530b0e796430` |
| `final/11-risk-legal.md` | `ebcd0d148b1e0585889a269fa6b05f50409ee4c78fa55760cf47c840d552f7d8` | `5fb9c69267d53dfb18e977c351e75bfed6512ab7cda6494020dff4efb75d77eb` |
| `review/final/d-plan.md` | `246c4ccf4e5852165f680aa154f91fe53c50fa649ba6ea0715f8928209bdafa1` | `c2fc0e2b7c78652a199bcbe717a96557c5808c9e93f8b7067346bc17bf01c410` |

## 보충(2026-12-14): React 채택

**질의.** 1차 구현(`feat/web-ui` `dca3279a`)은 프레임워크 없는 TypeScript였다. 화면이 늘수록 직접 만든 DOM 계층과 화면 갱신 코드를 계속 유지해야 한다. React를 쓰면 R-5의 「런타임 `dependencies` 0」은 깨진다. 그러면 R-5를 어떻게 고치고, R-2의 CSP·Trusted Types는 어떻게 지키는가?

### 판정: React + Vite를 채택한다

사용자가 2026-12-14에 결정했다. 웹 UI는 React 19와 Vite로 만든다. 1차 구현 브랜치는 이어 쓰지 않는다. 세션 분리, 검사 스크립트, 한국어 IME 처리, 개발 프록시, 문구는 새 골격(`feat/web-skeleton`)으로 옮겼다.

### R-5 개정(런타임 의존성)

- 런타임 `dependencies`는 정확히 `react`·`react-dom`이다. 여기에 `react-dom`이 끌어오는 `scheduler`까지 셋이다. 셋 다 MIT다. (2026-12-14 2차 보충으로 개정: UI 키트와 Pretendard를 더했다)
- 그 밖의 런타임 의존성은 새 판정 없이 더하지 않는다. 라우터, 상태 관리, 데이터 패칭, UI 키트, CSS-in-JS가 모두 해당한다. (2026-12-14 2차 보충으로 개정: UI 키트는 2차 보충의 목록만 허용한다. 나머지는 그대로다)
- 셋도 버전을 정확히 고정하고, `package-lock.json`의 레지스트리 무결성 값을 확인한다.
- 생성기 전용 예외 2건(`argparse@2.0.1`, `type-fest@4.41.0`)의 조건은 그대로다.
- 개발 도구에도 같은 라이선스 기준을 적용한다. 기준 밖 패키지는 도입 전에 따로 심사한다.
  - Vite 8은 `lightningcss`(MPL-2.0)를 필수로 끌어온다. 그래서 Vite 7을 쓴다. (2026-12-14 2차 보충으로 개정: `lightningcss@1.33.0`은 Tailwind CSS의 빌드 전용 예외로 허용했다. Vite 7은 그대로 쓰고, Vite 8은 따로 심사한다)
  - React 플러그인의 Babel 경로는 `caniuse-lite`(CC-BY-4.0)를 끌어온다. 그래서 플러그인 없이 Vite 내장 JSX 변환을 쓴다.
- **SBOM.** 2026-12-08 보충의 「번들은 런타임 의존성 0인 자사 코드」를 고친다.
  - 제품 SBOM에는 번들 구성요소(해시·원본 커밋)와 함께 `react`·`react-dom`·`scheduler`의 이름·버전·라이선스를 적는다. (2026-12-14 2차 보충으로 개정: 번들에 들어간 런타임 패키지 전체)
  - 번들에는 React의 MIT 고지(`@license` 주석)를 남긴다. (2026-12-14 2차 보충으로 개정: 고지는 `assets/third-party-licenses-<hash>.txt`에 모은다)

### CSP·Trusted Types와 React

R-2의 CSP는 그대로다(2026-12-14 2차 보충으로 개정: `style-src`에 nonce). React로 이 정책을 지키는 조건은 다음과 같다.

- **`dangerouslySetInnerHTML` 금지.**
  - React가 `innerHTML`에 문자열을 넣는 경로는 이 속성과 JSX `<script>` 렌더링 둘뿐이다.
  - `require-trusted-types-for 'script'`에서는 이 대입이 실행 중에 막힌다. 그래도 소스에서 미리 막는다.
- **JSX 요소 금지.** `<script>`·`<style>`·`<link>`·`<iframe>`·`<object>`·`<embed>`·`<base>`를 쓰지 않는다.
- **함수형 폼 `action` 금지.** React 19는 이때 `javascript:` URL을 속성에 넣는다. 폼은 `onSubmit`으로 처리한다.
- **`style` 속성(prop)은 허용한다.** React는 CSSOM(`element.style`)으로 값을 넣으므로 `style-src 'self'`에 걸리지 않는다. 그래도 스타일은 되도록 CSS 파일의 클래스로 둔다.
- **CSS-in-JS 금지.** 실행 중에 `<style>`을 넣으므로 `style-src 'self'`와 맞지 않는다. 스타일은 Vite가 해시 이름 파일로 내보내는 일반 CSS와 CSS 모듈만 쓴다. (2026-12-14 2차 보충으로 개정: 스타일은 Tailwind CSS가 만드는 해시 이름 파일이다. 실행 중 `<style>`은 Radix 스크롤 잠금이 nonce를 달고 넣는 하나만 허용한다. CSS-in-JS 금지는 그대로다)
- **`eval`·`new Function` 없음.** React 출하 빌드에는 없다. 산출물 검사로 확인한다.
- **모듈 미리 읽기 없음.** `<link rel="modulepreload">`를 내보내지 않는다. nonce를 붙일 대상이 진입 스크립트 하나로 남고, 나머지 청크는 `'strict-dynamic'`이 허용한다.

### 검사

- **소스 검사(`web/scripts/check-source.mjs`).**
  - 위 금지 항목을 찾는다.
  - `fetch`는 API 클라이언트에서만 부른다. `WebSocket`·`EventSource`는 쓰지 않는다(R-4).
  - 웹 저장소(`localStorage`·`sessionStorage`·`indexedDB`·`document.cookie`)를 쓰지 않는다.
  - 부트스트랩 작업을 부르지 않는다(R-3).
  - 런타임 코드는 `react`·`react-dom` 밖의 패키지를 가져오지 않는다. (2026-12-14 2차 보충으로 개정: `runtime-packages.json`의 직접 의존성 밖)
- **번들 가드(`web/vite.config.ts`).** 출하 번들에 다음이 있으면 빌드가 실패한다.
  - `react`·`react-dom`·`scheduler` 밖의 `node_modules` 모듈 (2026-12-14 2차 보충으로 개정: `runtime-packages.json`의 목록 밖)
  - 개발 Bearer 모듈(R-6 3)
- **산출물 검사(`web/scripts/check-dist.mjs`).**
  - React는 `vendor-*.js` 청크로 분리한다. React 청크의 `innerHTML` 코드는 위 두 경로 뒤에만 있다.
  - 앱 청크에는 HTML 싱크·`javascript:` URL·웹 저장소가 0이어야 한다. (2026-12-14 2차 보충으로 개정: UI 키트의 `ui-*.js` 청크에도 같은 규칙을 적용한다)
  - 모든 파일에 `eval`·소스맵·예외 패키지·개발 Bearer·부트스트랩 작업·절대 경로가 0이어야 한다.
  - `index.html`에는 모듈 스크립트 하나와 스타일시트 링크만 있어야 한다.

### 그대로인 것

- R-1~R-4, R-6, R-11은 바뀌지 않는다.
- R-6 3의 「메모리 Bearer 코드는 개발 빌드에만」은 `import.meta.env.DEV` 분기와 위 두 검사로 지킨다.
- `web/`은 R-6을 채울 때까지 CP가 서빙하지 않는 개발 도구로만 main에 둔다. `go:embed`도 아직 없다.
- R-11의 커밋된 `dist/` 대조는 `go:embed`를 더할 때 시작한다. 그전까지 CI `web` 잡은 같은 커밋을 두 번 빌드해 해시가 같은지 본다. (2026-12-15 보충으로 구현: 아래 「보충(2026-12-15)」)
- 남은 계약 공백이 하나 있다. R-1은 새로 고친 페이지가 CSRF 토큰을 다시 얻는 방법을 정하지 않았다. 쿠키는 새로 고쳐도 남지만 스크립트 메모리의 토큰은 사라진다. 웹은 `getSession` 응답에 `csrfToken`이 있으면 받도록 만들어 두었다. 정식 방법은 R-6 1의 OpenAPI 변경 때 정한다. (2026-12-15 보충으로 정했다: 쿠키 세션의 `getSession`이 `csrfToken`을 돌려준다)

### 검증

2026-12-14에 확인했다.

- **실제 브라우저.** R-2의 CSP 헤더(요청마다 새 nonce, `require-trusted-types-for 'script'`)로 출하 번들을 열었다.
  - 로그인 화면과 로그인 뒤 개요에서 CSP·Trusted Types 위반은 0건이었다.
  - 같은 조건에서 인라인 스크립트·스타일을 넣은 대조 페이지는 둘 다 차단됐다.
- **결정적 빌드.** 같은 소스를 두 번 빌드한 결과와 다른 경로에서 `npm ci`부터 다시 빌드한 결과의 해시가 같았다.

### 정본 반영(React 채택)

| 파일 | 위치 | 내용 |
|---|---|---|
| `docs/design/00-decisions.md` | B.3 | 변경 기록 한 행 |
| `docs/design/11-risk-legal.md` | §3.2 | 웹 번들 항목의 런타임 의존성·SBOM·개발 도구 |
| `DEPENDENCIES.md` | 웹 UI | 런타임 의존성, 개발 도구, 생성기 예외 2건 |

## 보충(2026-12-14, 2차): UI 컴포넌트 라이브러리 채택

**질의.** React 보충은 UI 키트를 새 판정 없이 더하지 못하게 했다. 사이드바·드롭다운 메뉴·시트 같은 접근성 부품을 직접 만들어 유지하는 비용이 크다. shadcn/ui(Radix Primitives, Tailwind CSS, lucide-react)를 쓰면 런타임 의존성이 늘고, Radix가 실행 중에 `<style>` 하나를 넣는다. R-5와 R-2를 어떻게 고치는가?

### 판정: shadcn/ui 방식의 컴포넌트를 채택한다

사용자가 2026-12-14에 결정했다.

- **shadcn/ui는 의존성이 아니다.** 레지스트리(`new-york-v4`)의 소스를 `web/src/components/ui/`에 복사해 우리 코드로 관리한다. CLI와 레지스트리는 소스 생성기이고, 패키지로 설치하지 않는다.
- **부품.** 상호작용 부품은 Radix Primitives의 개별 패키지(`@radix-ui/react-*`)다. 아이콘은 lucide-react다. 클래스 조합은 class-variance-authority·clsx·tailwind-merge가 맡는다.
- **스타일.** Tailwind CSS v4가 빌드할 때 해시 이름 CSS 파일 하나를 만든다. 실행 중에 스타일시트를 만들지 않는다.
- **글꼴.** Pretendard 가변 글꼴의 동적 서브셋을 번들에 넣어 관리 출처에서 제공한다(`font-src 'self'`). 외부 글꼴 CDN은 쓰지 않는다.
- **모양.** 어두운 관리 콘솔 배치(안쪽 사이드바, 빵부스러기 상단 막대, 카드, 표)를 따른다. 참고한 제품(Dokploy)의 코드·로고·상표는 가져오지 않는다.
- **테마.** 어두운 테마가 기본이다. 밝은 테마는 상단 버튼으로 바꾸고, 선택은 탭 메모리에만 둔다. 시스템 설정은 따르지 않는다.

### R-5 2차 개정(런타임 의존성)

- **직접 의존성.** `dependencies`는 정확히 다음 14개다. 버전은 정확히 고정한다. 목록의 원본은 `web/scripts/runtime-packages.json`이고, 라이선스·소스·번들 검사가 모두 이 파일을 읽는다.

  | 패키지 | 버전 | 라이선스 | 쓰는 곳 |
  |---|---|---|---|
  | `react`·`react-dom` | 19.3.1 | MIT | 화면 |
  | `@radix-ui/react-dialog` | 1.3.4 | MIT | 좁은 화면의 사이드바 시트 |
  | `@radix-ui/react-dropdown-menu` | 2.2.4 | MIT | 조직 전환 메뉴 |
  | `@radix-ui/react-tooltip` | 1.4.4 | MIT | 접은 사이드바, 아이콘 버튼 설명 |
  | `@radix-ui/react-label` | 2.1.20 | MIT | 폼 이름표 |
  | `@radix-ui/react-separator` | 1.2.3 | MIT | 구분선 |
  | `@radix-ui/react-slot` | 1.5.3 | MIT | `asChild`(링크를 버튼 모양으로) |
  | `lucide-react` | 1.91.0 | ISC | 아이콘 |
  | `class-variance-authority` | 0.7.1 | Apache-2.0 | 부품 변형 클래스 |
  | `clsx` | 2.1.1 | MIT | 클래스 조합 |
  | `tailwind-merge` | 3.7.3 | MIT | 겹치는 클래스 정리 |
  | `get-nonce` | 1.0.1 | MIT | Radix가 넣는 `<style>`에 nonce 전달 |
  | `pretendard` | 1.3.9 | OFL-1.1 | 글꼴 파일과 `@font-face` CSS |

- **전이 의존성.** 번들에 들어갈 수 있는 패키지는 모두 49개다. 위 목록에 `scheduler`, Radix 내부 패키지, `@floating-ui/*`(메뉴·툴팁 위치), `react-remove-scroll` 계열(스크롤 잠금), `tslib`가 더해진다. `tslib`만 0BSD이고 나머지는 MIT다.
  - 목록 밖 패키지가 잠금 파일의 런타임 자리에 오거나 번들에 들어가면 검사가 실패한다.
  - 같은 패키지의 두 번째 사본도 실패다. 예를 들어 `get-nonce`가 둘이면 nonce가 Radix에 닿지 않는다.
- **그 밖은 그대로다.** 라우터, 상태 관리, 데이터 패칭, CSS-in-JS, 테마 라이브러리, 토스트·드로어, 차트는 더하지 않는다. 새 부품이 목록 밖 패키지를 요구하면 새 판정이 필요하다.
- **개발 도구.** `tailwindcss`·`@tailwindcss/vite` 4.3.5와 `tw-animate-css` 1.4.0을 더한다. 셋 다 MIT다. 빌드 때 CSS를 만들고, 그 CSS 일부(기본 스타일, 애니메이션 키프레임)가 출하 스타일시트에 들어간다. 그래서 `tailwindcss`·`tw-animate-css`의 고지도 고지 파일에 적는다.
- **라이선스 예외.** 허용 목록(Apache-2.0·BSD-2-Clause·BSD-3-Clause·ISC·MIT) 밖은 다음뿐이다. `check-licenses.mjs`의 `REVIEWED`가 이름과 정확한 버전으로 허용한다. 버전이 바뀌면 다시 심사한다.

  | 패키지 | 라이선스 | 자리 | 판정 |
  |---|---|---|---|
  | `lightningcss@1.33.0`과 플랫폼별 바이너리 11개 | MPL-2.0 | 빌드 전용 | `@tailwindcss/vite`가 CSS 변환에 쓴다. 파일을 고치지 않고 배포물에 넣지 않는다. 만들어진 CSS는 이 도구의 파일이 아니다. `check-dist.mjs`가 산출물에 이름이 없음을 확인한다. 11 §3.2의 MPL 조건과 CI 전용 도구의 틀을 따른다. |
  | `tslib@2.9.1` | 0BSD | 런타임 | `react-remove-scroll` 계열이 쓰는 TypeScript 도우미다. 0BSD는 고지 의무도 없는 BSD 계열 허용형이다. 그래도 고지 파일에 적는다. |
  | `tslib@2.8.1`(`@tailwindcss/oxide-wasm32-wasi` 안) | 0BSD | 빌드 전용, 선택 | Tailwind의 WASM 대체 경로 패키지에 묶여 있다. |
  | `pretendard@1.3.9` | OFL-1.1 | 런타임(글꼴) | 아래 「글꼴」. |
  | `argparse@2.0.1`·`type-fest@4.41.0` | Python-2.0·MIT OR CC0-1.0 | 생성기 전용 | 판정 5 그대로다. |

- **고정 덮어쓰기.** `graceful-fs`는 4.2.12부터 BlueOak-1.0.0이다. Tailwind의 빌드 도구(`enhanced-resolve`)가 끌어오므로 `overrides`로 4.2.11(ISC)에 고정한다.
- **Vite.** 7을 유지한다. Vite 8로 올리는 일은 따로 심사한다. Dependabot의 Vite 메이저 제외도 그대로다.
- **SBOM과 고지.**
  - 제품 SBOM에는 번들 구성요소(해시·원본 커밋)와 번들에 들어간 런타임 패키지, 스타일시트 원천(`tailwindcss`·`tw-animate-css`)의 이름·버전·라이선스를 적는다.
  - 압축하면 `@license` 주석이 대부분 빠진다. 그래서 빌드가 `assets/third-party-licenses-<hash>.txt`에 이 패키지들의 라이선스 원문을 모은다.
  - Pretendard의 OFL 고지는 스타일시트 첫 주석에도 남긴다.

### 글꼴(Pretendard, OFL-1.1)

- npm `pretendard` 패키지의 `dist/web/variable/pretendardvariable-dynamic-subset.css`와 woff2 서브셋 92개를 그대로 쓴다. 글꼴 파일을 고치거나 다시 서브셋하지 않는다. 그래서 OFL의 예약 글꼴 이름(Pretendard) 조건에 걸리지 않는다.
- OFL-1.1은 소프트웨어와 함께 묶어 재배포하는 것을 허용한다. 글꼴만 따로 팔지 않는다. 저작권 고지와 라이선스 원문을 함께 둔다(스타일시트 주석, 고지 파일).
- **`check-source.mjs`의 CSS 규칙.**
  - 우리 CSS에서 `@font-face`와 `url(`은 여전히 금지다. 글꼴 규칙은 `src/main.tsx`가 가져오는 Pretendard CSS에서만 온다.
  - `@import`는 `tailwindcss`와 `tw-animate-css`만 허용한다.
- **`check-dist.mjs`.** woff2 파일이 패키지의 파일과 바이트 단위로 같은지(sha256) 본다. 스타일시트의 모든 `url()`은 번들의 서브셋을 가리키고, 모든 서브셋이 쓰여야 한다. 글꼴 이름은 `Pretendard Variable` 하나다.

### R-2 개정(style-src)

- `index.html`의 CSP에서 `style-src`만 바꾼다.

  ```
  style-src 'self' 'nonce-<n>'
  ```

  - `<n>`은 같은 응답의 `script-src` nonce와 같은 값이다. 요청마다 새로 만든다(128비트 이상).
  - 나머지 지시어와 함께 보내는 헤더는 그대로다.
- **이유.**
  - Radix의 Dialog(시트)와 모달 메뉴는 열려 있는 동안 본문 스크롤을 잠근다.
  - 이 일을 하는 `react-remove-scroll`이 `react-style-singleton`으로 `<style>` 요소 하나를 만든다. 내용은 스크롤바 너비 같은 실행 중 값이다.
  - `style-src 'self'`는 이 요소를 막는다. 실제 브라우저에서 같은 흐름을 돌리면 위반이 4건 나고 스크롤 잠금이 풀린다.
- **nonce 전달.**
  - 이 요소는 `get-nonce`가 가진 값을 `nonce` 속성에 넣는다.
  - 앱은 React를 그리기 전에 진입 `<script>`의 `nonce` 프로퍼티를 읽어 `setNonce`에 넘긴다(`src/lib/csp-nonce.ts`). 브라우저는 nonce 속성 값을 DOM에서 숨기지만 프로퍼티에는 남긴다.
- **버린 안.**
  - `'unsafe-inline'`: 주입된 모든 `<style>`과 `style` 속성을 허용한다. CSS 주입으로 화면 값을 빼내는 공격면이 열린다.
  - 해시(`'sha256-…'`): 내용이 스크롤바 너비와 여백 값에 따라 달라진다.
  - 스크롤 잠금을 고쳐 쓰기: Radix 내부 동작을 포크해 계속 맞춰야 한다.
- **위험.** nonce는 페이지의 스크립트가 읽을 수 있다. 하지만 그 스크립트를 실행했다면 이미 `script-src`를 넘은 것이다. HTML 주입만으로는 응답마다 바뀌는 nonce를 알 수 없다. 스크립트 실행은 `'strict-dynamic'`과 Trusted Types가 그대로 막는다.

### CSP·Trusted Types 조건(2차)

React 보충의 조건은 그대로다. 다음을 더한다.

- **실행 중 `<style>`은 하나다.** Radix 스크롤 잠금이 nonce를 달고 넣는 요소뿐이다. 앱 코드는 `<style>`을 만들지 않는다. CSS-in-JS는 여전히 금지다.
- **`style` 속성.** Radix의 위치 계산(`@floating-ui`)과 사이드바 너비 변수는 React `style` 프로퍼티로 넣는다. CSSOM이므로 `style-src`에 걸리지 않는다. 문자열 `setAttribute("style", …)`는 쓰지 않는다.
- **들이지 않는 부품.** HTML 싱크나 nonce 없는 `<style>`을 쓰는 부품이다.
  - shadcn `chart`: `dangerouslySetInnerHTML`로 `<style>`을 넣는다.
  - Radix `Select`·`ScrollArea`(shadcn `select`·`scroll-area`): `dangerouslySetInnerHTML`로 `<style>`을 넣는다. 선택 상자가 필요하면 네이티브 `<select>`나 `DropdownMenu`를 쓴다.
  - `sonner`(shadcn `sonner`)·`vaul`(shadcn `drawer`): 실행 중에 nonce 없는 `<style>`을 만든다.
  - `next-themes`: 인라인 스크립트와 `localStorage`를 쓴다. 테마는 `src/app/theme.ts`가 메모리에 둔다.
- **웹 저장소.** shadcn `sidebar`가 열림 상태를 `document.cookie`에 쓰는 코드는 지웠다. 상태는 메모리에만 둔다.

### 검사(2차)

- **`check-licenses.mjs`.**
  - 직접 의존성이 목록과 같아야 한다.
  - 잠금 파일에서 런타임 자리의 패키지는 목록 안에 있어야 하고, 최상위에 하나만 있어야 한다.
  - 모든 버전은 정확히 고정한다(`overrides` 포함). 예외는 이름과 정확한 버전으로만 허용한다.
- **`check-source.mjs`.**
  - 런타임 코드는 직접 의존성 목록 밖을 가져오지 않는다.
  - `get-nonce`는 `src/lib/csp-nonce.ts`에서만, Pretendard CSS는 `src/main.tsx`에서만 가져온다.
  - CSS 규칙은 위 「글꼴」과 같다.
- **번들 가드(`vite.config.ts`).** 목록 밖 `node_modules` 모듈이 번들에 들면 실패한다. 청크는 React(`vendor-*.js`), UI 키트(`ui-*.js`), 앱(`index-*.js`) 셋이다. 고지 파일도 여기서 만든다.
- **`check-dist.mjs`.**
  - 앱 청크는 `<style>`을 만들지 않는다. UI 청크의 `createElement("style")`은 정확히 하나이고 `setAttribute("nonce"`와 함께 있다.
  - 앱·UI 청크에는 HTML 싱크·`javascript:` URL·웹 저장소·문자열 `style` 속성·`insertRule`·`adoptedStyleSheets`가 0이다.
  - 스타일시트에 `@import`와 외부·`data:` URL이 없다. 글꼴은 위 「글꼴」대로 확인한다.
  - 고지 파일이 하나 있고, React·Radix·lucide-react·Pretendard·Tailwind CSS·tw-animate-css의 고지를 담는다.
- **시험.** `src/lib/csp-nonce.test.tsx`가 열린 시트의 `<style>`이 진입 스크립트의 nonce를 갖는지 본다.

### 그대로인 것

- R-1, R-3, R-4, R-6, R-11과 R-2의 다른 지시어·헤더는 바뀌지 않는다.
- 세션 코드(`src/api/*`, `src/session/*`, `src/app/auth.ts`)와 라우터는 바꾸지 않았다. SC-11은 여전히 API를 부르지 않는다. 개발 Bearer는 출하 번들에 없다.
- `web/`은 여전히 CP가 서빙하지 않는 개발 도구다(R-6). CP가 번들을 서빙할 때 개정된 `style-src`를 함께 구현한다.

### 검증

2026-12-14에 확인했다.

- **실제 브라우저.** 출하 번들을 개정된 R-2 헤더(요청마다 새 nonce)로 headless Chromium에서 열었다.
  - 로그인, 개요, 툴팁, 조직 전환 메뉴(열기·방향키·Escape·전환), 테마·언어 전환, 사이드바 접기, 390px 화면의 시트(열기·Escape·안의 메뉴·이동으로 닫기), 로그아웃을 지났다. CSP·Trusted Types 위반은 0건이었다.
  - 시트와 메뉴가 열린 동안 `<style>` 하나가 진입 스크립트와 같은 nonce를 달고 있었고, 본문 스크롤이 잠겼다. 닫으면 요소가 사라졌다.
  - Pretendard는 같은 출처의 woff2 서브셋으로 내려왔다.
  - 같은 흐름을 개정 전 `style-src 'self'`로 돌리면 `style-src-elem` 위반이 4건 났다.
  - 대조: nonce 없는 `<style>`, 문자열 `style` 속성, `innerHTML` 대입은 모두 막혔다.
- **결정적 빌드.** 같은 소스를 두 번 빌드한 결과와 다른 경로에서 `npm ci`부터 다시 빌드한 결과가 바이트 단위로 같았다.

### 정본 반영(UI 컴포넌트 라이브러리)

| 파일 | 위치 | 내용 |
|---|---|---|
| `docs/design/00-decisions.md` | B.3 | 변경 기록 한 행 |
| `docs/design/11-risk-legal.md` | §3.2 | 웹 번들 항목의 런타임 의존성·예외·고지 |
| `DEPENDENCIES.md` | 웹 UI | 런타임 의존성, 개발 도구, 예외, 고정 덮어쓰기 |
| `web/README.md` | 구성·폴더 구조·화면 추가 규칙 | 부품 추가 방법과 디자인 규칙 |

## 보충(2026-12-15): 쿠키 세션 구현(R-1·R-4, R-6 1·3항)

**질의.** R-6 1항(OpenAPI·청사진)과 3항(웹 세션)을 채우며 R-1·R-4를 구현한다. R-1은 새로 고친 페이지가 CSRF 토큰을 다시 얻는 방법을 정하지 않았다(React 보충의 「그대로인 것」). 이 공백을 어떻게 닫는가?

### 판정: 쿠키 세션의 `getSession`이 `csrfToken`을 돌려준다

- 쿠키 세션으로 부른 `getSession`의 `SessionStatus`에 선택 필드 `csrfToken`을 싣는다. Bearer 세션에는 싣지 않는다.
- 값은 `finishLogin`이 준 것과 같다. 세션에 결속한 값이라 새로 고쳐도 바뀌지 않고, 세션을 회전하면 바뀐다.
- `getSession`도 쿠키 조회이므로 R-4 검사를 거친다. 다른 출처의 페이지는 사전 요청 없이 `X-Codename-Client`를 붙일 수 없고, 응답도 읽을 수 없다. 그래서 다른 출처가 토큰을 얻는 길은 없다.
- 응답에는 `Cache-Control: no-store`를 붙인다.
- 웹은 앱을 열 때 이미 `getSession`을 부른다. 따로 부를 작업이 없다.
- 그래서 R-1의 API 변경 범위는 셋에서 넷이 된다. 넷째가 `SessionStatus.csrfToken`이다.

**버린 안.**

- **CSRF 토큰 전용 작업.** 작업만 하나 늘어난다. 웹은 어차피 처음에 `getSession`을 부른다.
- **이중 제출 쿠키.** 스크립트가 읽는 쿠키가 하나 더 생긴다. 웹 소스 규칙은 `document.cookie`를 금지한다.
- **웹 저장소에 보관.** 앱 청크의 웹 저장소는 0이어야 한다(React 보충의 검사).
- **새로 고치면 다시 로그인.** 새로 고칠 때마다 MFA를 다시 요구하게 된다.

### 계약(R-6 1항)

- **`HumanCookie`.** `apiKey`, `in: cookie`, `name: __Host-codename-session`이다.
  - `HumanBearer`를 받는 사람 세션 작업 128개 가운데 127개가 `HumanCookie`도 받는다.
  - 예외는 `reauthenticate`다. 재인증은 세션을 회전해 새 토큰을 본문으로 돌려준다. 이 단계의 웹은 조회 전용이고, 쿠키로 회전하는 응답은 정하지 않았다. 그래서 Bearer만 받는다.
  - 자동화·AI·설치·에지 작업은 그대로다. 라우터는 카탈로그를 만들 때 `HumanCookie`가 관리 표면의 `HumanBearer` 작업에만 있는지 본다. 어기면 시작하지 않는다.
- **`MFAInput.sessionTransport`.** `cookie`|`bearer`, 선택이다. 없으면 `bearer`이고, CLI는 바뀌지 않는다.
  - 기본값은 설명에만 적었고 `default` 키워드는 쓰지 않았다. `openapi-typescript`는 `default`가 있는 속성을 필수로 만든다. 그러면 웹의 개발 Bearer 입력이 타입에서 깨진다.
- **`SessionIssued`.** `sessionToken`이 선택이 됐다. R-1 본문의 `token`이 이 필드다. `csrfToken`을 더했다.
  - 쿠키 전달이면 `sessionToken` 없이 `csrfToken`만 온다. Bearer 전달은 지금 그대로다.
  - `oasdiff`의 `response-property-became-optional`은 사유와 함께 알파 예외(`api/openapi/oasdiff-alpha-exceptions.txt`)에 적었다.
- **`SessionStatus.csrfToken`.** 선택이다. 위 판정이다.
- **응답 헤더.** `finishLogin` 200과 `logout` 204에 `Set-Cookie`(`SessionCookie`)를 적었다.
- **동기화.** 청사진(`docs/design/blueprint/openapi.yaml`), `api/openapi/openapi.yaml`, `api/blueprint.sha256`을 맞췄다. 생성 Go 코드와 `web/src/api/schema.d.ts`도 다시 만들었다. 임시 타입 파일 `web/src/api/pending-contract.ts`는 지웠다.

### 서버(R-1·R-4)

- **쿠키 값.** `<세션 토큰>.<태그>`다.
  - 태그는 설치별 MAC 키로 만든 HMAC이다. 입력은 용도(`web-session`), 관리 출처, 세션 조회 MAC이다.
  - 관리 출처가 바뀌면 태그가 맞지 않는다. 그래서 이전 쿠키는 `E-AUTH-001`이다(SEC-REQ-028). 포트만 달라도 같다.
  - 세션 저장소·만료·회수는 Bearer와 같다. 쿠키는 같은 세션 토큰을 담는 그릇이다.
- **CSRF 토큰.** HMAC(용도 `web-csrf`, 관리 출처, 세션 조회 MAC)의 base64url 43자다.
  - 저장하지 않고 요청마다 다시 계산해 상수 시간으로 비교한다.
  - 세션마다 다르고, 회전하면 바뀌고, 쿠키 태그와도 다르다.
- **로그인.** `sessionTransport: cookie`는 다음을 모두 채울 때만 받는다. 아니면 `E-AUTH-002`다.
  - 관리 리스너
  - `Origin`이 관리 출처 하나
  - `Sec-Fetch-Site: same-origin`
  - `X-Codename-Client: web`
  - 이 검사는 로그인 챌린지를 쓰기 전에 한다. 거부된 요청은 챌린지를 태우지 않는다.
  - 응답은 `Set-Cookie: __Host-codename-session=…; Path=/; Secure; HttpOnly; SameSite=Strict`다. `Max-Age`는 없다. 만료는 서버의 세션 만료가 정한다.
  - 본문에는 `csrfToken`만 있다. `Cache-Control: no-store`다.
- **요청 검사.** 세션 쿠키가 없으면 지금의 Bearer 검사 그대로다. 쿠키가 있으면 다음 순서로 본다.
  1. 같은 이름 쿠키가 둘 이상이면 `E-AUTH-001`이다. 형식이 깨진 사본도 센다. `Authorization`이 함께 와도 `E-AUTH-001`이다.
  2. 관리 리스너가 아니거나, 작업이 `HumanCookie`를 받지 않으면 `E-AUTH-001`이다.
  3. `Sec-Fetch-Site: same-origin`과 `X-Codename-Client: web`이 각각 정확히 하나 있어야 한다. 아니면 `E-AUTH-002`다. 상태 변경 요청도 이 검사를 받는다. R-4보다 한 걸음 더 나간 것이다.
  4. 상태 변경 요청(GET·HEAD·OPTIONS 밖)은 `Origin`이 관리 출처 하나여야 한다. 아니면 `E-AUTH-002`다.
  5. 쿠키 태그와 세션을 확인한다. 실패는 `E-AUTH-001`이다.
  6. 상태 변경 요청은 `X-CSRF-Token`이 정확히 하나이고 맞아야 한다. 아니면 `E-AUTH-002`다.
- **로그아웃.** 상태 변경 요청이다. 성공하면 `Set-Cookie: __Host-codename-session=; Max-Age=0; …`로 쿠키를 지운다. 거부되면 세션은 그대로다.
- **NDJSON.** 스트림을 여는 동안 되풀이하는 재인가가 Bearer 헤더만 읽고 있었다. 그래서 쿠키로 연 스트림은 첫 재확인에서 `E-AUTH-001`로 끊겼을 것이다. 연 때의 전달 방식으로 다시 읽게 고쳤다. 로그아웃·만료 뒤에는 `StreamEnd.reason: revoked`로 끝난다.
- **새 오류 코드는 없다.** 인증 실패는 `E-AUTH-001`, Fetch Metadata·Origin·CSRF 실패는 `E-AUTH-002`다.
- **연결 위치.** 공유 미들웨어·라우터는 두 곳만 고쳤다.
  - `internal/cp/rest/authorize.go`: 자격 읽기를 `requestCredential`로 바꿨다. `login-proof` 작업에는 요청 헤더를 넘긴다.
  - `internal/cp/rest/register.go`: 카탈로그 검사 하나.
  - 나머지는 `internal/cp/rest/websession.go`, `internal/domain/identity/websession.go`와 `finishLogin`·`getSession`·`logout`·스트림 처리기다.

### 웹(R-6 3항)

- 출하 빌드는 쿠키 세션만 쓴다.
  - `finishLogin`에 `sessionTransport: cookie`를 보낸다. 응답이나 `getSession`의 `csrfToken`을 메모리에 둔다.
  - 모든 요청에 `X-Codename-Client: web`과 `credentials: same-origin`을 붙인다. 상태 변경 요청에는 `X-CSRF-Token`도 붙인다.
- 개발 Bearer는 지금처럼 `import.meta.env.DEV` 분기에만 있다. 번들 가드와 산출물 검사가 출하 번들에 없음을 확인한다.
- 세션 타입은 손으로 쓴 임시 타입 대신 생성 타입을 쓴다.
- 목 API는 관리 출처가 아니다. 그래서 쿠키 전달을 `E-AUTH-002`로 거부하고 개발 Bearer만 발급한다.

### 시험

- **Go(`internal/cp/rest/websession_test.go`).** 실제 라우터와 identity 서비스, 가짜 저장소로 돈다.
  - 로그인의 쿠키 속성과 본문, 새로 고침 뒤 `csrfToken` 회복
  - 쿠키 전달 로그인의 출처 조건과 챌린지 보존
  - 쿠키와 Bearer, 쿠키 두 개, 깨진 사본, 맨 토큰, 자동화 토큰, `reauthenticate`
  - 조회와 NDJSON의 `Sec-Fetch-Site`(`cross-site`·`same-site`·없음)와 웹 전용 헤더
  - 로그아웃의 CSRF·Origin 거부, 성공 때 쿠키 삭제
  - Bearer와 같은 만료, 관리 출처 변경 뒤 거부
  - 로그아웃·만료 뒤 열린 NDJSON의 `revoked` 종료
- **Go(`internal/domain/identity/websession_test.go`).** 쿠키 태그의 출처 결속과 변조, CSRF 토큰의 세션·출처 결속과 회전
- **웹.** `web/src/session/session.test.ts`(쿠키 전달 요청, 새로 고침 뒤 CSRF 회복과 로그아웃, NDJSON 헤더), `web/dev/mock/api.test.ts`(목의 쿠키 전달 거부)

### 남은 것

- **R-6 2항.** R-4의 요청 검사는 이번에 들어갔다. 내장 번들 서빙과 R-2 헤더는 따로 한다.
- **R-6 5·6항의 실제 브라우저 시험(UI-12).** CP가 번들을 서빙한 뒤에 한다. 같은 규칙은 위 Go 시험으로 먼저 확인했다.
- **세션 기록의 출처 변경 무효화.** 이번에는 쿠키 태그로 이전 쿠키를 거부한다. 세션 자체의 회수는 관리 출처 변경 절차(03 §8.2)의 몫이다. (2026-12-15 보안 검토 보충으로 개정: 세션 조회 키를 전송 방식과 관리 출처에 결속했다. 출처를 바꾸면 세션 자체에 닿지 않는다)
- **인증 실패 때 쿠키 삭제.** 하지 않는다. 지난 쿠키는 매번 `E-AUTH-001`이고, 웹은 로그인 화면으로 돌아간다. 로그아웃만 쿠키를 지운다.
- **웹의 쓰기.** 웹은 여전히 조회 전용이다(R-1의 「기존 규칙」). 웹이 보내는 상태 변경 요청은 로그아웃 하나다.

## 보충(2026-12-15): 내장 번들 서빙과 CI 대조 구현

R-2(서빙·헤더, 2026-12-14 개정 `style-src` 포함)와 R-11(커밋된 번들·대조), R-6 2항·4항의 번들 서빙·CI 부분을 구현했다. 판정은 바뀌지 않는다.

### 구현 위치

| 항목 | 위치 |
|---|---|
| 내장 번들 | `internal/cp/webui/dist/`(생성물, 손으로 고치지 않는다)와 `internal/cp/webui/dist.sha256` |
| 서빙 핸들러 | `internal/cp/webui/webui.go`(`go:embed`, nonce, 헤더, 정적 파일) |
| 관리 라우터 연결 | `internal/cp/rest/webui.go`의 `mountWebUI`. `register`가 관리 리스너(`management`)에만 부른다 |
| 갱신 | `make web-dist` = `web/`에서 `npm ci --ignore-scripts` → `npm run build` → `web/scripts/embed-dist.mjs`(`dist/`를 옮기고, 남은 파일을 지우고, `dist.sha256`을 쓴다) |
| 대조 | `node scripts/embed-dist.mjs --check`(`make check-web-dist`). CI `web` 잡이 쓴다 |

### 서빙 규칙

- **리스너.** 새 리스너와 포트를 열지 않는다(SEC-REQ-028). 관리 리스너의 라우터에 `GET /`와 `GET /assets/*`만 더한다. Unix 소켓과 웹훅 라우터에는 없다.
- **출처.** 두 경로 모두 API와 같은 `origin.Check`를 먼저 거친다. 관리 출처가 아닌 Host(앱 호스트·업로드 출처·프리뷰 호스트·다른 포트)와 맞지 않는 `Origin`은 `E-AUTH-002`로 거부한다.
- **`GET /`.** 응답마다 `crypto/rand` 144비트(base64, 패딩 없음) nonce를 새로 만든다. 같은 값을 진입 `<script>` 태그의 `nonce` 속성과 CSP의 `script-src`·`style-src`에 넣는다. `Cache-Control: no-store`와 R-2의 CSP·`X-Frame-Options`·`X-Content-Type-Options`·`Referrer-Policy`·COOP·CORP를 보낸다.
- **`GET /assets/<이름>`.** 번들에 있는 파일을 정확한 경로로만 찾는다(경로 정리·fallback·디렉터리 목록 없음). 그래서 `..`, 인코딩된 `..`, 이중 슬래시, 대소문자 변형은 모두 `E-RES-001`(404)이다. `Cache-Control: public, max-age=31536000, immutable`, 파일 종류별 `Content-Type`(확장자 표, 시스템 MIME 표 미사용), `nosniff`, `frame-ancestors 'none'`을 보낸다.
- **압축(2026-12-15 추가).** `.js`·`.css`·`.txt` 에셋은 서버를 만들 때 한 번 gzip(최고 압축)으로 만들어 둔다. 압축본이 원본보다 작을 때만 둔다. 이런 파일에는 항상 `Vary: Accept-Encoding`을 보내고, 요청의 `Accept-Encoding`이 gzip을 받아들일 때만 `Content-Encoding: gzip`과 압축본 길이를 보낸다. `gzip` 항목이 있으면 그것으로 정하고, 없으면 `*`로 정한다. `q=0`은 거부다. 요청마다 압축하지 않으므로 CPU 비용은 기동 때 한 번이다. `index.html`은 응답마다 nonce가 달라 압축하지 않고, `woff2`는 이미 압축된 형식이라 그대로 보낸다. 구현은 `internal/cp/webui/webui.go`(#59)다.
- **번들 검증.** 서버를 만들 때 `index.html`의 모든 `<script>`가 `src`로 불러오고 `nonce`가 없는지, 모든 파일의 종류를 아는지 확인한다. 인라인 스크립트가 있는 번들은 서버가 기동하지 않는다.
- **API.** `/api/…` 동작은 그대로다. 모든 응답에 이미 `frame-ancestors 'none'`(`requestMetadata`)이 있다.

### CI와 재현성

- `web` 잡은 `npm ci` → `check` → `build` 뒤에 새로 빌드한 `web/dist`를 커밋된 `internal/cp/webui/dist`·`dist.sha256`과 바이트 단위로 대조한다. 다르면 실패한다. 이어서 `dist`를 지우고 다시 빌드해 같은 대조를 한 번 더 한다(결정적 빌드).
- `changes` 필터는 `internal/cp/webui/dist/**`·`dist.sha256`이 바뀌어도 `web` 잡을 돌린다. 이 경로는 `web/` 밖이라 Go 잡도 함께 돈다. Go 잡은 Node 없이 커밋된 번들로 빌드한다.
- `web/src`나 `web/package-lock.json`을 바꾸는 커밋은 같은 커밋에서 `make web-dist`로 `dist/`를 갱신한다.
- 위 「그대로인 것」의 「CI `web` 잡은 같은 커밋을 두 번 빌드」(2026-12-14)는 이 보충으로 대체된다.

### 이 보충에서 하지 않은 것

- R-4의 쿠키 세션 요청 검사(Fetch Metadata·`X-Codename-Client`)와 R-1의 쿠키·CSRF는 이 변경에 없다. 쿠키 세션 구현이 맡는다.
- R-6 5항(SEC-REQ-012 브라우저 시험)은 따로 한다. 이 변경에서는 출하 번들이 요청마다 새 nonce와 R-2의 CSP로 열리는지만 headless Chromium으로 확인했다: CSP·Trusted Types 위반 0건, nonce는 응답마다 다름, 인라인 `<script>` 삽입은 차단.
- 릴리스 SBOM에 번들 해시·원본 커밋을 적는 일과 빌드 도구 목록의 Node·`package-lock.json` 해시 기록은 릴리스 도구 쪽 작업이다.

## 보충(2026-12-15): 웹 화면의 가산 계약 보강(1차)

웹 화면 조사(R2)가 찾은 계약 공백 가운데 소유자 결정(D-1~D-7)이 필요 없는 가산 변경 넷을 반영했다. 모두 응답·쿼리에 선택 값을 더하는 변경이라 기존 CLI·클라이언트는 그대로다. `oasdiff` 알파 예외는 늘지 않았다.

### 계약

| 항목 | 변경 | 근거 |
|---|---|---|
| X-5 · 2① | `listRelease`·`listRevision` 설명에 순서를 적었다. 최신순이다. `metadata.createdAt` 내림차순이고 같은 시각이면 `metadata.uid` 내림차순이며, 다음 페이지 토큰도 같은 순서를 잇는다. | 서버는 이미 `ORDER BY created_at DESC, id DESC`(`db/queries/releases.sql`)로 주고 Go 처리기도 순서를 바꾸지 않는다. 동작 변경은 없다. |
| X-3 | `listAssignment`에 `applicationRef` 쿼리(기존 `ApplicationRef` 매개변수)를 더했다. | 다른 필터처럼 다음 페이지 토큰의 MAC에 결속한다. 필터를 바꾸면 이전 토큰은 `E-REQ-002`다. |
| 5 | `ApplicationStatus.placements[]`(`ApplicationPlacementRef{name, placementRef}`, 최대 100)를 더했다. 서버가 채우는 읽기 전용 값이며 `ApplicationSpec`에는 없다. | 05 §2.2 「쓰기 스키마는 서버가 정하는 필드를 받지 않는다」. 선언·내보내기·`spec plan`은 바뀌지 않는다. |
| X-1 | 계약은 그대로다. 서버가 `Server.status.capabilities`를 채운다. | 아래 「서버」. |

새 이름은 `ApplicationPlacementRef` 하나다. 02 A.3에 `Application.status.placements[]` 행을 더했다.

### 서버

- **순서.** 바꾸지 않았다. 대량 시드(동률 시각 약 19,000건)에서 API 역할로 읽은 쪽이 관리자 `ORDER BY created_at DESC, id DESC`와 같은지 시험으로 고정했다(`index_migrations_test.go`의 `checkHistoryOrder`).
- **`applicationRef`.** `ReadFleetAssignments`가 `assignments.application_id`로 거른다. `ports.FleetQuery.Application`을 커서 MAC에 넣었다.
- **배치 이름.** `ReadHierarchyApplications`가 보관되지 않은(`archived_at IS NULL`) 배치의 이름과 UID를 함께 읽는다. 응답은 `spec.placements[]` 순서를 따르고, 저장된 UID가 없는 선언 배치는 빠진다. 앱 읽기와 같은 범위이며 새 노출은 없다.
- **서버 능력(X-1).** 실제 관측이 있는 값만 채운다.
  - `capabilities`: 연결된(`connected`) 에이전트 세션이 hello에서 확인한 능력이다. 지금 A.7 등록 키와 1:1로 맞는 것은 `rollout.restart`(`agent_progress_checkpoints.restart_capable`, 세션마다 초기화) 하나라서 `{"rollout.restart": {"supported": true}}`만 싣는다. 세션이 확인하지 않은 키는 `supported: false`로 싣지 않고 뺀다. 웹은 `supported: false`를 「제외 이유」로 읽기 때문이다. 연결이 끊기면(`Lost`·`Pending`·`Unknown`) 비운다.
  - `architecture`·`dataReachable`·`ports`: 비워 둔다. 에이전트 프로토콜에 아키텍처·서버 단위 사설 경로·포트 관측이 없다. `ResourceObservation.data_reachable`은 워크로드 인스턴스 값이라 서버의 사설 경로 결과가 아니다.
  - 조사 보고의 「`Target.status.capabilities`를 복사」는 하지 않았다. `targets.capabilities`는 운영 경로가 쓰지 않는 열(시험 픽스처만 쓴다)이고 저장 형식도 `Capability` 맵이 아니라서 그 응답도 지금 비어 있다.

### CLI·MCP(05 §7)

- `assignment list --application-ref`와 MCP `assignment_list`의 `applicationRef` 입력은 같은 OpenAPI 요청에서 생성된다(`internal/client/cli/catalog.gen.go`, MCP 바인딩은 생성 클라이언트의 매개변수 형식을 쓴다). 플래그 이름은 `route list`·`artifact list`의 `--application-ref`와 같다.
- `status.placements`와 서버 능력은 `-o json`·`-o yaml`과 MCP 구조화 결과에 그대로 실린다. CLI 표 출력은 범용(이름·ID·상태)이라 칸을 더할 것이 없다.

### 웹

- SC-02 환경: 앱마다 `listRelease?pageSize=1`의 첫 항목을 현재 릴리스로 쓴다. 클라이언트 재정렬(`latestRelease`)을 지웠다.
- SC-03 앱: 릴리스를 다시 정렬하지 않는다(`currentRelease`는 첫 항목). 배정은 `listAssignment?applicationRef=<앱>`으로 읽는다. 배치 검토와 릴리스 화면의 배치 행은 `status.placements`의 이름을 UID와 함께 보인다. 앱이 더는 선언하지 않는 배치만 UID로 남는다.
- 목 API: `applicationRef` 필터, `status.placements`, 동률 `uid` 내림차순을 계약대로 구현했다.

### 시험

- Go 단위: 커서의 `applicationRef` 결속, 서버 능력 뷰(확인한 키만, 끊긴 서버는 비움, 관측 없는 필드는 비움), 앱 배치 이름(선언 순서, 선언하지 않은 저장 배치 제외).
- PostgreSQL: `listAssignment`의 `applicationRef`(일치·다른 앱·형식 오류)와 같은 요청의 CLI `--application-ref` 결과 대조, `getApp`·`listApp`의 `status.placements`, 실제 세션의 `rollout.restart` 확인·새 세션 초기화·끊김, 위 순서 대조.
- 웹: SC-02의 `pageSize=1`, SC-03의 `applicationRef`·배치 이름, 목의 필터·순서.

### 남은 것

- `architecture`·`dataReachable`·`ports`의 관측은 에이전트 프로토콜(protobuf)과 저장소가 필요하다. 별도 작업이다.
- 다른 A.7 키(`replicas`, `rollout.trafficGated` 등)와 에이전트 프로토콜 능력(Docker 워크로드·서빙 증거)의 대응은 정하지 않았다. 정해지면 같은 자리(`fleetSessionCapabilities`)에서 키를 더한다.
- `Target.status.capabilities`도 같은 이유로 비어 있다. 채울지는 D-5와 함께 정한다.
- SC-05 작업 화면의 배치 행은 앱을 읽지 않아 여전히 UID다.

## 보충(2026-12-15): 웹 세션 보안 검토 반영

웹 UI 스택 보안 검토(쿠키 세션·CSRF·번들 서빙·웹 클라이언트)의 지적 넷과 참고 셋을 반영했다. 인증·CSRF·Fetch Metadata 우회는 없었다. 아래는 쿠키 세션이 의도한 성질을 세션 전체로 넓히는 수정이다.

### 1. 로그아웃 실패는 로그아웃이 아니다(R-1, 웹)

- **문제.** 웹은 로그아웃 응답과 상관없이 로그인 화면으로 바꿨다. 쿠키 세션의 자격은 `HttpOnly` 쿠키와 서버 세션이다. 그래서 네트워크 오류·5xx·429에서 둘 다 살아 있는 채로 화면만 바뀌었다. 공용 단말에서는 다음 사람이 새로 고치면 앞 사용자로 로그인된다.
- **판정.** 쿠키 세션은 `logout`이 204이거나 401(이미 세션 없음)일 때만 로그아웃 상태로 바꾼다. 그 밖의 실패는 로그인 상태와 CSRF 토큰을 그대로 두고, 상단 막대 아래에 「로그아웃하지 못했습니다」와 오류 카드·다시 시도를 보인다. 개발 Bearer는 탭 메모리의 토큰이 자격이므로 지금처럼 어느 경우든 잊는다.
- **위치.** `web/src/app/auth.ts`(`signOut`), `web/src/app/App.tsx`, `web/src/app/Shell.tsx`, 메시지 `app.signOutFailed`.

### 2. 웹 세션은 Bearer 자격이 아니다(R-1, SEC-REQ-028)

- **문제.** 쿠키 값은 `<세션 토큰>.<출처 태그>`다. 세션은 Bearer 세션과 같은 조회 키(토큰 MAC)로 저장됐다. 그래서 쿠키를 얻은 쪽은 태그를 떼고 `Authorization: Bearer`로 보내면 Fetch Metadata·`X-Codename-Client`·Origin·CSRF·출처 결속을 모두 건너뛰었다. 관리 출처를 바꿔도 세션은 Bearer로 살아 있었다(검토 실험: 쿠키는 401, 같은 토큰의 Bearer는 200).
- **판정.** 쿠키 전달로 발급한 세션은 저장 조회 키를 전송 방식(`web`)과 발급 때의 관리 출처에 결속한다. 조회 키는 `MAC(session, "web", 관리 출처, 토큰)`이고, Bearer 세션의 키 `MAC(session, 토큰)`과 겹치지 않는다. 저장 스키마는 바뀌지 않는다.
  - Bearer 경로는 웹 세션을 찾지 못한다. `getSession`·`logout`·사람 작업 모두 `E-AUTH-001`이다.
  - 반대로 Bearer 세션은 쿠키로 옮길 수 없다. 설치 MAC 키로 태그를 만들어도 웹 조회 키로는 찾지 못한다.
  - 관리 출처를 바꾸면 쿠키뿐 아니라 세션 자체에 닿지 않는다. 세션은 만료(최대 12시간)로 사라진다. 출처 변경 절차(03 §8.2)의 일괄 회수는 그대로 유효하다.
  - 웹 세션은 Bearer 경로의 세션 회전(`reauthenticate`)도 받지 않는다. `reauthenticate`는 원래 쿠키를 받지 않는다.
- **위치.** `internal/domain/identity/websession.go`(`FinishWebLogin`·`AuthenticateWebSession`·`RevokeWebSession`), `internal/domain/identity/session.go`(조회 키 결속), `internal/cp/rest/websession.go`·`identity.go`·`handlers.go`·`streaming.go`(요청 맥락에 웹 세션의 출처를 싣는다).

### 3. 같은 호스트의 다른 포트(잔여 위험, 배치 의존)

- **기제.** 쿠키는 포트를 가리지 않는다(RFC 6265 §8.5). `__Host-`도 호스트만 고정한다. `local`·`lan`의 관리 출처가 `scheme://<IP 또는 이름>:<포트>`이고 같은 호스트에 다른 서비스가 있으면, 관리자가 그 서비스를 열 때 관리 쿠키가 함께 간다. 같은 사이트이므로 `SameSite=Strict`도 막지 않는다. 그 서비스는 같은 이름의 쿠키를 덮어써 로그아웃시키거나 자기 세션을 심을 수도 있다.
- **2번 뒤에 남는 것.**
  - 새어 나간 쿠키 값은 더는 Bearer로 쓰이지 않고, 관리 출처를 바꾸면 무효다.
  - 하지만 쿠키 자체는 자격이다. 브라우저 밖의 클라이언트는 `Sec-Fetch-Site`·`X-Codename-Client`·`Origin` 헤더를 꾸밀 수 있다. 쿠키를 받은 서비스는 그 쿠키를 관리 출처로 그대로 보내 세션이 끝날 때까지 쓸 수 있다. CSRF 토큰은 `getSession`이 돌려준다.
  - Codename이 배포한 앱 라우트는 IP를 받지 않고 관리·예약 이름을 HostClaim으로 막는다. 그래서 이 위험은 Codename 밖에서 같은 호스트에 띄운 서비스(NAS·대시보드·개발 서버)에만 해당한다.
- **판정.** 쿠키 설계 안에서 포트를 격리하는 방법은 없다. 그래서 코드로는 더 막지 않고, 배치로 줄인다.
  - `lan`은 관리 전용 이름을 `OriginHost`로 두기를 권장한다. 다른 서비스와 관리 호스트를 나누지 않는다.
  - `local`은 다른 로컬 서비스와 겹치지 않는 루프백 이름(예: `codename.localhost`)을 권장한다. `127.0.0.1`·`localhost`의 다른 포트에서 도는 개발 서버로 쿠키가 가지 않는다. 브라우저별 `Secure`·`__Host-` 처리는 R-6 5·6항의 실제 브라우저 시험에서 함께 확인한다.
  - 관리 호스트를 다른 서비스와 공유하는지 `doctor`·`getAccess`가 경고하는 일은 남은 것에 둔다. 공유 여부는 CP가 혼자 알 수 없어 따로 설계가 필요하다.
  - 운영 문서(접속 프로필 안내)에 이 권장을 옮기는 일도 남은 것이다.

### 4. 새 자격을 돌려주는 작업은 쿠키를 받지 않는다(R-1, 계약)

- **문제.** `reauthenticate`는 새 세션 자격을 본문으로 돌려주므로 쿠키에서 뺐다. 같은 이유가 `createToken`(자동화·AI·등록 토큰)과 `issueTailnetJoin`(tailnet 인증 키)에도 해당한다. 페이지 안에서 실행되는 스크립트가 쿠키·CSRF로 이 작업을 부르면 로그아웃·쿠키 만료 뒤에도 남는 자격을 밖으로 가져갈 수 있다.
- **판정.** 두 작업의 `security`에서 `HumanCookie`를 뺀다. 둘 다 `HumanBearer` 전용이다. 웹은 두 작업을 부르지 않는다. `HumanCookie`를 받는 작업은 128개 사람 세션 작업 가운데 125개다.
  - 청사진 `openapi.yaml`, `api/openapi/openapi.yaml`, `api/blueprint.sha256`을 함께 고쳤다. 서버 코드를 다시 생성했다. Go 클라이언트와 웹 타입은 `security`를 담지 않아 바뀌지 않는다.
  - oasdiff의 `api-security-removed` 두 건은 알파 예외(`api/openapi/oasdiff-alpha-exceptions.txt`)에 사유와 함께 적었다.
- **남은 것.** 승인·AI 켜기 같은 다른 쓰기도 쿠키를 받는다. 웹이 쓰기를 얻을 때 허용 목록을 판정과 함께 정한다(R-1의 「기존 규칙」).

### 참고 반영

- **Trusted Types 정책 제한(R-2 개정).** `require-trusted-types-for 'script'`만으로는 어떤 코드든 정책을 만들 수 있다. 모든 문자열을 통과시키는 `default` 정책도 만들 수 있어, 나중에 들어온 의존성이 TT 집행을 조용히 무력화할 수 있다. React는 정책이 필요 없고 번들에는 `createPolicy`가 없다. `index.html`의 CSP 끝에 `trusted-types 'none'`을 더해 보았지만 되돌렸다. CI의 정식 Chrome에서 로그인 화면이 깨끗하게 뜨지 않았다(R-6 브라우저 스모크 실패, 헤드리스 셸에서는 통과). 브라우저 자체 기능이 만드는 정책까지 막는 것으로 보인다. 정책 생성 제한은 「남은 것」으로 둔다. 대신 `createPolicy`는 소스 검사로 막는 것을 검토한다.
- **검증 실패 요청의 감사 주체.** 요청 검증(본문·파라미터·`Accept`)에서 거부된 요청은 Bearer만 읽어 주체를 적었다. 이제 받아들인 요청과 같은 자격 읽기(`requestCredential`)를 쓴다. 쿠키 세션도 브라우저 검사를 통과할 때만 주체가 적힌다.
- **소스 검사의 주석 생략(`web/scripts/check-source.mjs`).** 줄 머리가 `//`·`/*`·`*`인 줄을 통째로 건너뛰었다. 그래서 `/* … */ el.innerHTML = x;`처럼 주석 뒤에 이어진 코드와 `*`로 시작하는 연속 줄을 보지 않았다. 이제 TypeScript 파서로 주석만 공백으로 지우고(줄 바꿈은 남긴다) 남은 텍스트에 규칙을 적용한다. 파서가 주석을 문자열·정규식·JSX와 구별한다. CSS는 블록 주석을 같은 방식으로 지운다. 주석이 금지 구문을 이름으로 설명하는 것은 그대로 된다.

### 시험

- **Go(`internal/cp/rest/websession_test.go`).**
  - 쿠키의 토큰을 Bearer로 보낸 `getSession`·`getAccess`·`getAppLogs`·`logout`, 바뀐 출처의 `getSession`이 모두 `E-AUTH-001`이다. 쿠키는 계속 쓰인다. Bearer 세션을 유효한 태그로 감싼 쿠키도 `E-AUTH-001`이다.
  - `reauthenticate`·`createToken`·`issueTailnetJoin`은 CSRF가 맞는 쿠키 요청도 `E-AUTH-001`이다.
  - 검증에서 거부된 쿠키 요청이 세션 주체로 감사되고, 브라우저 검사가 없으면 주체가 없다.
- **Go(`internal/domain/identity/websession_test.go`).** 웹 세션은 발급 출처의 웹 조회로만 인증·회수되고, Bearer 조회·회전·다른 출처·빈 출처는 `E-AUTH-001`이다. Bearer 세션은 웹 조회로 찾지 못한다.
- **Go(`internal/cp/webui/webui_test.go`).** CSP 문자열.
- **웹(`web/src/app/App.test.tsx`).** 쿠키 세션의 로그아웃 503·네트워크 오류에서 로그인 유지·오류 표시·CSRF를 실은 재시도, 401에서 로그아웃, 개발 Bearer는 실패해도 로그아웃.
- **소스 검사.** 주석 뒤 같은 줄의 싱크, `*`로 시작하는 코드 줄, 문자열 속 `/*`를 잡고, JSX 주석·JSDoc·정규식 속 `//`·뒤따르는 주석은 건너뛰는지 임시 파일로 확인했다(저장소에 남기지 않았다).

### 남은 것

- 3번의 `doctor`·`getAccess` 경고와 운영 문서 반영
- R-6 5·6항의 실제 브라우저 시험(`local` 루프백 이름의 `__Host-` 쿠키 포함)
- Trusted Types 정책 생성 제한: 정식 Chrome에서 콘솔 위반 없이 쓸 수 있는 형태(`trusted-types` 허용 목록 등)를 찾거나, `createPolicy`를 소스 검사로 막기

## 보충(2026-12-15): R-6 5~7 실제 브라우저 시험

R-6 5항(SEC-REQ-012, UI-12), 6항(SEC-REQ-028), 7항(SC-11)을 실제 headless Chrome 시험으로 채웠다. 판정은 바뀌지 않는다. 항목별 하위 시험은 `test/security/README.md`의 웹 UI 실제 브라우저 시험 표에 있다.

| 시험 | 위치 | 언제 |
|---|---|---|
| 스모크 `TestWebUIBrowserSmoke` | `internal/cp/rest/webui_browser_test.go`. 관리 라우트, 내장 번들, 메모리 세션 저장소 | PR마다 CI `browser` 잡(러너의 Chrome) |
| e2e `TestWebUIBrowser` | `test/e2e/webui_browser_test.go`. PostgreSQL 위의 API 역할과 적대적 데이터 | 실환경 `e2e` 그룹의 `e2e-web` suite |

- **구동 방식.** 브라우저는 `internal/testkit/browser`가 DevTools 프로토콜을 파이프(`--remote-debugging-pipe`)로 몬다. 표준 라이브러리만 쓴다. 실행은 `internal/platform/execargv`의 실행 경계(네이티브 실행 파일, 신뢰 디렉터리, 프로세스 그룹 종료)를 거친다.
- **의존성.** 새 Go 모듈·npm 패키지가 없고, 시험 중 브라우저를 내려받지 않는다. 브라우저는 `CODENAME_TEST_BROWSER`(CI는 `/opt/google/chrome/chrome`)다.
- **D-022 13항과 다른 점.** D-022 13항은 웹 UI 시험 도구로 Playwright를 적었다. 이 시험은 Playwright를 쓰지 않는다. 의존성과 다운로드를 늘리지 않으려는 선택이다. 결정 문서에 반영할지는 따로 정한다.
- **찾은 결함.** SC-06 따라가기가 JSON 페이지 커서(`follow=false`, `from`·`until`에 묶임)로 스트림을 열었다. 그래서 실제 CP가 모든 따라가기를 400 `E-REQ-002`로 거부했다. 재연결도 `from`을 빼서 같은 거부를 받았을 것이다. 웹을 고쳤다(`fix(web): follow SC-06 logs with a cursor the stream issued`). 가짜 저장소의 Go 시험과 vitest의 가짜 서버는 커서 결속을 흉내 내지 않아 이 결함을 보지 못했다.
- **남은 것.**
  - 출처 변경 절차(03 §8.2의 세션 무효화·패스키 재등록)는 아직 없다. 위 쿠키 세션 보충대로, 시험은 설치 행의 관리 출처를 바꾼 뒤 쿠키의 출처 결속만 확인한다. Bearer 세션의 회수는 그 절차가 생길 때 시험한다.
  - "외부 관리 포트 0"은 시험 프로세스의 TCP 리스너로 확인한다. API 역할을 띄우면 루프백 관리 주소 하나만 늘어야 하고, 그 주소가 `getAccess`의 값과 같아야 한다. 설치기 전체의 외부 포트 스캔은 출시 후보 시험의 몫이다.

## 2026-12-29 보충 · 화면별 코드 분할

관리 작업 편집기가 늘어나면서 기존 앱 청크 하나를 진입 코드(`index`), 공통 화면(`shared`), 입력과 검토 기능(`controls`), 앱·서버(`workloads`), 작업·로그·승인(`activity`), 보안·라우팅·백업·설정(`settings`)으로 분리한다. React(`vendor`)와 UI 키트(`ui`)의 경계는 유지한다. 첫 요청에서 내려받는 진입 코드와 공통 화면은 관리 폼과 개별 화면을 정적으로 참조할 수 없다. 로그인·첫 설정·개요 이외의 화면은 고정된 모듈 경로로 불러온다.

`vite.config.ts`는 런타임 패키지와 초기 의존성을 검사한다. `check-dist.mjs`는 위 여덟 청크가 각각 하나인지 확인하고 앱 청크 여섯 개에 같은 HTML·저장소·스타일 제한을 적용한다. HTML에는 기존과 같이 nonce를 받을 진입 스크립트 하나와 외부 스타일시트 하나가 있다. 모듈 미리 읽기와 인라인 실행 코드는 허용하지 않는다. 업데이트로 화면 파일의 해시가 바뀐 경우 자동 재시도 없이 새로 고침을 안내한다.
