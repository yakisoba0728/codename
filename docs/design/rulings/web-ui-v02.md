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
  - 본문에는 토큰을 싣지 않고, 세션에 결속한 `csrfToken`을 싣는다. 그래서 `SessionIssued.token`은 선택이 된다.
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

  - 함께 보내는 헤더는 다음과 같다.
    - `X-Frame-Options: DENY`
    - `X-Content-Type-Options: nosniff`
    - `Referrer-Policy: no-referrer`
    - `Cross-Origin-Opener-Policy: same-origin`
    - `Cross-Origin-Resource-Policy: same-origin`
- **정적 파일.**
  - 해시 이름이므로 `immutable` 캐시를 쓴다.
  - API 응답과 정적 응답 모두 `frame-ancestors 'none'`(또는 `X-Frame-Options: DENY`)을 싣는다.
- **번들 규칙.** 인라인 스크립트·스타일·`eval`이 없어야 한다. 빌드 산출물 검사로 확인한다.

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
- 런타임 `dependencies` 0을 유지한다.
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

청사진 OpenAPI(`final/blueprint/`)는 이번에 바꾸지 않았다. R-6 1항에서 구현과 함께 동기화한다. 변경 차이는 `web-ui-v02.diff`다.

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
- 번들은 런타임 의존성 0인 자사 코드다. 그래서 제품 SBOM에는 자사 구성요소 하나로 적는다. 적는 값은 번들 해시와 원본 커밋이다.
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
