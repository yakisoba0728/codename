# E2E-04 인증서 발급의 출발점과 제품 쪽 만료 기록 판정

입력은 E2E-04 구현 에이전트가 남긴 질문 두 건이다. 브랜치 `feat/e2e04-issuance` `0f50f847`은 `main` `fb4af0e8` 위의 한 커밋이다. 이 브랜치에서 E2E-04는 로컬에서 두 번 연속 통과했고, RC 필수 목록으로 옮겼다. 근거는 그 커밋의 `test/e2e/ROLE-JOURNEYS.md` 14·53행, `test/e2e/role_acme_test.go`, `test/integration/docker/k3s_route_certificate_product_test.go`다. 읽기 전용으로 대조했고, 코드와 시험은 돌리지 않았다.

## 결론

1. **K는 지금 형태로 「K cert-manager 실제 발급」을 충족한다.** 정본은 Gateway 프로필의 Issuer·Certificate를 운영자 몫으로 정했다(02 §6.4 소유 표, D-029). 커넥터는 `Certificate` 상태·발급·갱신을 증명하지 않고, 서빙은 승인 listener에서 확인한다(02 §6.4, 03 §5.4). 그러니 제품이 Certificate를 만들지 않는 것은 결함이 아니다.
   - 여정은 다음을 확인하므로 실제 발급의 증거로 인정한다.
     - 일회용 클러스터에서 cert-manager가 발급했다.
     - 그 Secret, 승인·Ready인 CertificateRequest 1건, 제품 라우트의 응답 leaf가 같다.
     - leaf가 라우트 호스트를 덮고 운영자 CA로 검증된다.
   - 조건은 06 §6.1 E2E-04 행에 적었다. R-4가 이 조건을 시험에 고정한다.
2. **v0.1은 제품 상태에 인증서 만료를 남겨야 한다.** F-RTE-022(Alpha v0.1)가 「경로별 실제 인증서 소유자·만료·실패를 표시」를 요구한다. 02 A.3이 `Route.status.certificateExpiresAt`을 Alpha로 등록했다. 지금 이 열을 채우는 경로가 없으므로 구현 공백이다.
3. **원천은 라우트를 탐침하는 노드가 검증한 응답 leaf다.** D는 에지 에이전트의 TLS 탐침, K는 커넥터의 Host/SNI 탐침이다.
   - 정본 와이어에는 이 값을 실을 자리가 없었다. 그래서 `ResourceObservation`에 선택 필드 `serving_certificate`(30, `RouteServingCertificate`: leaf SHA-256·만료·SNI)를 더했다.
   - 이 추가는 가산이다. 값이 없으면 기존 서명 바이트가 그대로다.
   - 발급자 쪽 저장소(Traefik ACME 저장소, K Secret)는 원천이 아니다. 제품 상태는 "응답하는 인증서"를 보여야 하고, 커넥터는 Secret을 읽지 않기 때문이다.
4. 새 결정 번호는 없다. OpenAPI·DDL·오류 원장은 바꾸지 않았다. D-014 해석, 02 A.11 등록부, 청사진 `agent.proto`, 06·12를 맞췄다([정본 반영](#정본-반영)).

## 현상

### 구현(`0f50f847`)

| 위치 | 내용 |
|---|---|
| `ROLE-JOURNEYS.md` 14·53행 | E2E-04 통과(2026-12-08). Docker는 Pebble ACME HTTP-01로 첫 인증서를 주문하고, K는 격리 Gateway 프로필의 `r3b-tls` Certificate를 쓴다. K의 Issuer·Certificate는 프로필이 만든다 |
| `test/e2e/role_acme_test.go:124`~`:150` `checkIssued` | 응답 체인이 Pebble 루트로 검증되고 랩 CA로는 검증되지 않는다. Pebble 관리 API가 그 일련번호를 `Valid`로 본다. Traefik ACME 저장소의 같은 호스트 인증서와 같다 |
| `test/integration/docker/k3s_route_certificate_product_test.go:32`~`:73` `assertCertManagerRoute` | 일회용 Gateway CA로 체인을 검증하고 `VerifyHostname`을 확인한다. 다음 세 가지도 확인한다. Secret이 cert-manager 주석(`certificate-name`·`issuer-name`)을 갖고 응답 leaf와 같다. Certificate가 Ready이고 `dnsNames`에 라우트 호스트가 있다. 승인·Ready인 CertificateRequest 중 응답 leaf와 같은 것이 정확히 1건이다 |
| `db/schema/0001_init.sql:958`·`:2626` | `routes.certificate_expires_at`이 있고 `codename_worker`가 갱신할 수 있다 |
| `internal/adapters/postgres/edge_finalize.go:315` | 이 열을 `NULL`로 비우는 경로만 있다 |
| `internal/adapters/postgres/edge_receipt.go:56`, `resource_observation.go:150`~`:158` | 라우트의 `last_probe_at`은 D `ApplyRoute` 완료와 K 커넥터 탐침 관측으로 채운다. 인증서 정보는 싣지 않는다 |
| 청사진 `agent.proto` `ResourceObservation` | 필드 1~29에 인증서 관측이 없다 |

### 정본

| 위치 | 문구(요지) |
|---|---|
| 06 §6.1 E2E-04 | v0.1, 「D ACME와 K cert-manager, 라우트 세대·실제 인증서·응답」 |
| 02 §6.4 소유 표 | Gateway: 운영자가 listener·Issuer·Certificate의 원하는 상태를 소유·갱신. cert-manager는 운영자가 지정한 TLS Secret을 발급·갱신. 앱 커넥터는 HTTPRoute만 관리 |
| 02 §6.4, 03 §5.4 K 표 | cert-manager API discovery는 설치 여부만 증명한다. 커넥터는 `Certificate` 상태·발급·갱신을 확인할 권한이 없고, 서빙은 승인 listener에서 확인한다 |
| 01 F-K8S-004 | 운영자 cert-manager Issuer로 승인 도메인의 인증서를 발급·갱신. 실패 원인과 현재 종단을 표시(Alpha v0.1, K preview) |
| 01 F-RTE-022 | 경로별 실제 인증서 소유자·만료·실패를 표시(Alpha v0.1, D·K preview) |
| 02 A.3 | `Route.status.certificateExpiresAt` 등록(Alpha) |
| 02 A.10 | `example.codename.route.certificate_expiring`(인증서 만료 관측) 등록(Alpha) |
| 05 §6.4 TLS 종단 표 뒤 | 구성 화면은 실제 브라우저 종단, 소유자, 발급·만료 시각, 마지막 검증을 표시 |
| 06 §2.4 지원 셀 | K 인증서의 새 발급·강제 갱신·실제 HTTPS는 RC 지원 셀 시험 |
| [K 라우트 판정](k-gateway-route.md) | 「`certificateExpiresAt`을 탐침이 본 인증서로 채울지는 이 판정 밖」 |

## 판정 1. K cert-manager 발급의 출발점

- 제품이 Certificate를 만드는 경로는 v0.1 정본에 없다. 프로필이 운영자 몫인 Issuer·Certificate를 만드는 것은 실제 운영 형태와 같다.
- 「실제 발급」으로 인정하는 조건은 넷이다. 지금 여정은 넷을 모두 단언한다.
  1. 일회용 시험 클러스터에서 cert-manager가 발급했다. 근거는 승인·Ready인 CertificateRequest와 cert-manager 주석이 있는 Secret이다. 미리 만든 정적 Secret은 인정하지 않는다.
  2. Secret의 인증서, 그 CertificateRequest의 인증서, 제품 라우트의 HTTPS 응답 leaf가 같다.
  3. leaf가 라우트 호스트 이름을 덮고, 운영자 Issuer의 CA로 검증된다. 랩 CA·기본 인증서가 아니다.
  4. 같은 TLS listener로 WSS가 된다.
- 갱신은 E2E-04의 범위가 아니다. 06 §2.4 지원 셀의 RC 시험이 맡는다.
- Ingress 프로필은 v0.3 공개(D-064)라 E2E-04 v0.1 범위 밖이다.

## 판정 2. 제품 쪽 만료 기록

- **요구.** v0.1이 요구한다. F-RTE-022가 Alpha v0.1이고 「만료」를 명시한다. 02 A.3의 필드와 A.10의 만료 이벤트가 Alpha로 등록돼 있다. 발급자 쪽 증거는 시험의 근거일 뿐이고, 사용자가 보는 제품 상태를 대신하지 않는다.
- **원천.** 라우트 탐침이 검증한 응답 leaf다.
  - D: 에지 에이전트는 이미 라우트마다 TLS 탐침을 한다. E2E-04는 그 탐침이 Pebble 루트만 신뢰하도록 구성했다.
  - K: 커넥터는 이미 소유 HTTPRoute마다 Host/SNI 탐침을 한다(12 §3.1).
  - 탐침 결과만이 "그 호스트로 실제 응답하는 인증서"다. Traefik ACME 저장소나 K Secret은 응답 전 단계라 원천이 아니다. K 커넥터에는 Secret 읽기 권한도 없다.
- **와이어.** 지금 서명 관측에는 인증서 정보가 없다. `ResourceObservation.serving_certificate`(30)를 더한다. 형식은 `RouteServingCertificate{leaf_sha256, not_after, server_name}`이다. 필드 28·29를 더한 D-015 해석과 같은 가산 방식이다. 값이 없으면 정규 인코딩이 바뀌지 않아 기존 벡터는 그대로다.
- **반영 규칙.**
  - CP는 확정된 현재 라우트 세대의 관측이고 앞선 반영보다 새로울 때만 쓴다.
  - 라우트 세대가 오르면 새 세대의 관측이 올 때까지 비운다.
  - 검증에 실패한 탐침은 값을 싣지 않고 실패 조건으로 보인다.
  - `tunnel`(Cloudflare 종단)처럼 제품이 브라우저 종단을 갖지 않는 노출은 비워 두고 `tlsTermination`으로 보인다.
- **이번 판정 밖.** `route.certificate_expiring` 이벤트를 만료 몇 일 전에 낼지는 정하지 않는다. 숫자 근거가 없다.

## 구현 요건

### R-1. 서빙 인증서 관측(필수)

- `api/proto/codename/agent/v1/agent.proto`에 청사진과 같은 필드 30·메시지를 더하고 생성 코드를 만든다. `api/blueprint.sha256`의 청사진 proto 고정값을 새 해시로 바꾼다.
- D 에지 에이전트: 라우트 호스트를 SNI로 한 HTTPS 탐침이 체인과 이름 검증을 통과하면, 그 라우트의 `ResourceObservation`에 `serving_certificate`를 싣는다.
- K 커넥터: 소유 HTTPRoute의 Host/SNI 탐침이 통과하면 같은 방식으로 싣는다. Secret은 읽지 않는다.
- 서명 벡터: 값이 있는 관측 사례를 `agent-preimages.json`·`agent-vectors.py`에 더한다. 기존 사례의 바이트는 바뀌지 않아야 한다.
- 에이전트 동작별 최소 제품 마이너(D-023)를 이 필드를 내는 버전으로 올린다. 그보다 낮은 에이전트의 관측은 값 없음으로 다룬다.

### R-2. CP 반영(필수)

- `resource_observation.go`(K)와 D 에지 관측 경로에서 `routes.certificate_expires_at`을 쓴다. 조건은 셋이다. 같은 라우트·현재 `route_generation`이 `observed_generation`과 같다. 진행 중 라우트 작업이 없다. 관측 시각이 앞선 반영보다 새롭다(`probeKubernetesRoute`의 조건과 같다).
- `server_name`이 라우트 호스트와 다르면 버린다.
- 라우트 세대를 올리는 쓰기에서 이 열을 비운다. 기존 삭제 경로(`edge_finalize.go:315`)는 그대로다.
- REST `getRoute`·라우트 목록·`app status`의 `status.certificateExpiresAt`에 싣는다(OpenAPI는 이미 선택 필드다).

### R-3. 시험(필수)

- 단위: 검증 실패 탐침은 필드 없음, 세대 불일치·이름 불일치·오래된 관측은 반영 0, 세대 상승 뒤 NULL, 갱신된 leaf로 값 교체.
- 통합: D DinD 에지와 K 격리 프로필에서 라우트 적용 뒤 `certificateExpiresAt`이 응답 leaf의 `NotAfter`와 같다.

### R-4. E2E-04 단언(필수)

- 지금 단언은 그대로 둔다(판정 1의 네 조건).
- 두 런타임 모두 R-2 뒤의 `GET` 라우트 `status.certificateExpiresAt`이 응답 leaf의 `NotAfter`와 같은지 더한다. 관측 주기를 기다리는 동안 고정 대기를 넣지 않고 조건 대기를 쓴다.
- `ROLE-JOURNEYS.md` 53행에 「제품 상태의 만료가 응답 leaf와 같음」을 적는다.

### R-5. 표시(권장)

CLI `route show`(또는 해당 표 출력)가 종단·소유자·만료·마지막 탐침을 함께 보인다. 값이 없으면 「관측 없음」으로 보이고 이전 값을 최신처럼 보이지 않는다.

## 정본 반영

새 결정 번호는 없다. OpenAPI·DDL·오류 원장은 바꾸지 않았다. 와이어는 선택 필드 하나를 더했다. 차이 기록은 `e2e04-issuance.diff`다.

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-014 해석(2026-12-08, E2E-04 구현 질의), B.3 변경 이력(2026-12-08 행) | 판정 1·2의 요지 |
| 02 | A.3 `Route.status` 행, A.11 등록부(필드 29 행 뒤 새 행) | 만료의 원천, `serving_certificate`(30)·`RouteServingCertificate` 등록 |
| 청사진 | `blueprint/proto/codename/agent/v1/agent.proto` | `ResourceObservation.serving_certificate = 30`, `RouteServingCertificate` 메시지 |
| 06 | §6.1 E2E-04 행 | K 발급 인정 조건과 `certificateExpiresAt` 단언 |
| 12 | §3.1 `RouteReceipt` 문장 뒤 「서빙 인증서 관측」 문단 | 탐침·반영·비움 규칙 |
| README | 남은 위험의 E2E-04 항목, 설계 판정 목록 | 브랜치 상태와 이 판정의 행 |

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `a8bcd3df166715cd4944f825d99138239c74836d7e951731f3be2e026df83524` | `37db04584dac4ed24400ffa2f18fa7ccb0b8c786143f4a2b877b24a4789ab49b` |
| `final/02-architecture.md` | `c6acc2e64b92045d8917ab9463c423aa5c55fe9ac6abb27b96344c139e172d6f` | `a3de57202cbb4f3edc8592d7672706d7c0122b5a799ce331840063946d482f1a` |
| `final/06-quality-release.md` | `4d77ec9cc298f80996fef4f4f15b0d9983e98ec686b34620e62cff67f0c45428` | `6dd52d9c3466b0ccde0abc13ae41028c90bde9015d2b9292c769570149a74682` |
| `final/12-impl-blueprint.md` | `9f78fe64a5323455f98e7fe1f03888236d38f53cd92cde97a2420f412155d049` | `f3bf99c9b5c544da67a51b2fe3cd468d190acdb498c2606a2a94d1c2c349ea71` |
| `final/README.md` | `7ac1e6ac576398d0add6a79318d758eb9032b3e76d99ef6f4f8fbd41d485d8d1` | `252c49a05a56db39e2ac3c2a479a9777791bb630b1b213e0ea7e8038baf501e8` |
| `final/blueprint/proto/codename/agent/v1/agent.proto` | `5eab6b9c3bcdff9747fbd40dbf36ebb574781e4a45a020e8b5088b9fcccf215e` | `4bd6eda24b617e0b073d7092a3ff8c673a80e6fc3e0221973b14c4b206b7c5e6` |

구현의 `api/blueprint.sha256`이 청사진 `agent.proto`의 이전 해시를 고정한다. R-1에서 구현이 함께 바꾼다. 다른 구현 고정 파일은 이 문서들을 고정하지 않는다.

### 동결 해시

README 정책(「동결 당시의 해시는 별도 보존한다」)에 따라 `v1-freeze-manifest.md5`는 고치지 않았다. 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.

## 검증

- **표·링크·앵커.** 고친 다섯 문서와 이 판정문을 검사했다. 표의 열 수가 머리 행과 같은지, 상대 링크의 파일이 있는지, 앵커가 대상 문서의 제목과 맞는지 보았다. 이상은 0건이다.
- **변경 범위.** 반영 직전에 `final/*.md`와 청사진 `agent.proto`의 md5를 떠 두었다. 지금과 다른 것은 위 여섯 파일뿐이다.
- **인용 대조.** 시험·코드 줄 번호를 `0f50f847`(`git show`) 원문과 맞췄다. 청사진 `agent.proto`는 반영 전에 `0f50f847`의 `api/proto/codename/agent/v1/agent.proto`와 같았다.
- **보존.** `design/`·`design-gpt/`·`research/`, 코드, `backend/` 작업 트리(`ci/speedup`)는 고치지 않았다. 커밋·push는 하지 않았다.
