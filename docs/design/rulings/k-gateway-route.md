# K Gateway 라우트 발급 판정

입력은 오케스트레이터의 판정 요청이다. [권고 원장 셀 분류 판정의 보강](advisory-runtime-cell-boundary.md#보강2026-12-05-j6qq5qmc-ct-edge-01의-분류)은 후보에 K Gateway 라우트의 제품 발급 경로가 없다고 보고했다. Opus 구현자가 이 공백을 일회용 k3s에서 재현했다. 그리고 정본 모순과 와이어 누락 때문에 구현 전에 멈췄다.

- 구현 줄 번호는 `integ/main-next` `e049c4fc` 기준이다. 읽기 전용(`git show`·`git grep`)으로 대조했고, 구현 코드와 시험은 돌리지 않았다.
- 재현 증거는 `/tmp/cn-k-route-evidence`다.
- 정본 와이어 벡터와 DDL은 돌려서 확인했다([검증](#검증)).

## 결론

1. **`ApplyRoute`는 두 역할이 받는다.**
   - `edge`는 `edge`·`tunnel` 프로필을, `cluster-connector`는 K `gateway` 프로필을 받는다. `ingress` 프로필은 v0.3이고 이번에는 발급하지 않는다.
   - 02 A.11의 「에지에 한정」(1895행)은 등록부 설명의 오류이고 결정이 아니다. 고친다([판정 1](#판정-1-실행-역할)).
2. **listener는 서명한다((가)).**
   - `ApplyRoute.gateway_listener`(12)를 더한다.
   - `signer`는 7·8·9·12번을 그 환경·클러스터의 `cluster_bindings` 한 행에서 채운다.
   - 커넥터 바인더는 네 값이 자기 승인 설정과 모두 같을 때만 받는다. 다르면 저널 수락 전에 거부한다.
   - HTTPRoute `parentRefs[]`는 서명된 값으로 만든다([판정 2](#판정-2-listener-결속)).
3. **포트는 이름으로 서명한다.**
   - `BackendEndpoint.port_name`(9)을 더한다.
   - K 백엔드는 하나다. `uid`는 배치 ID, `port_name`은 `routes.port_name`이고 `port`는 0이다. 나머지 필드(주소·서비스 이름·헬스·S-3 세 값)는 비운다.
   - 어댑터는 소유 표식으로 찾은 안정 Service에서 이름으로 포트 번호를 정한다. 기본값 `http`는 없다([판정 3](#판정-3-포트와-k-백엔드)).
4. **K HTTPRoute는 라우트 자원이다.**
   - 봉투 자원은 라우트 ID·`route_generation`·펜스(세대×8+단계)다. Docker 라우트와 같은 규칙이다.
   - 라우트마다 HTTPRoute가 하나다. 이름과 소유 표식은 라우트 ID에서 만든다.
   - 배포 계획은 HTTPRoute를 만들지 않는다. 그래서 `SHIFT`·`RESTART`·롤백은 HTTPRoute를 바꾸지 않는다(D-015 해석)([판정 4](#판정-4-자원-정체)).
5. **K `ApplyRoute`는 전환 의도가 아니다.**
   - 라우트 작업(대상 `Route`)에만 있고 서빙 리비전을 바꾸지 않는다.
   - 그래서 S-3 채택 대상(요약표 #20)에 들지 않고 11번 비교값은 비운다.
   - 앱 직렬화(D-056 해석)의 앱 작업도 아니다.
   - 결과 불명은 D-055와 [보류 해제 판정](held-resolution.md)의 일반 규칙을 따른다([판정 5](#판정-5-직렬화결과-불명채택)).
6. **이력은 색인을 넓혀 함께 쓴다.**
   - B6-02의 라우트 퇴역 이력은 두 역할의 `ApplyRoute` 의도다. 0148의 부분 색인을 0157에서 두 역할 색인으로 바꾼다.
   - K 별도 이력은 두지 않는다. 폐기 대상 규칙(12 §6.1 1320행)도 K에 같이 쓴다([판정 6](#판정-6-이력)).
7. **구현 전 임시 조치는 계획 단계의 능력 거부다.**
   - 새 능력 `kubernetes-gateway-route`를 양측이 합의해야 K 그룹 라우트 계획을 받는다. 없으면 `E-RUN-001`이다.
   - 지금 커넥터는 이 능력을 알리지 않는다. 그래서 구현이 들어올 때까지 K 그룹 라우트 계획은 모두 거부되고, `Queued` 정체는 새로 생기지 않는다.
   - 원장에서 이 거부는 미노출 (다)가 아니다. 5qmc K 쪽은 (가) `partial`이고, F-K8S-003·E2E-04의 K 관문은 미충족이다([판정 7](#판정-7-구현-전-임시-조치와-원장)).
8. **결정 기록은 뒤집지 않는다.**
   - 위 내용은 D-029 보강이다.
   - 와이어는 동결 v1에 더하는 가산 변경이다(D-054 해석의 가산 규칙). DDL은 색인 교체 하나(0157)다.
   - OpenAPI·등록부·오류 원장은 그대로다.
   - 사용자에게 올릴 항목은 없다([결정 기록](#결정-기록)).
9. **보충(2026-12-05)**: 구현 질의 4건(listener 호스트 검사 위치, 확인 실패 복원, Ingress 제약, 검증 신선도)은 [보충](#보충2026-12-05-구현-질의-4건)에 있다.

## 재현과 원인

### 재현(`e049c4fc`)

- **기준선**: K 그룹 라우트(`exposure: edge`, `dns: manual`, `routing: single`, 포트 이름 `http`)의 계획은 201(`Ready`)이다. 적용은 422 `E-ROUTE-002`(수동 DNS TXT 소유 증명)이다(`baseline.log`).
- **TXT 스텁**: TXT만 스텁으로 통과시키면 적용은 202다(`txt-fixture.log`, `txt-fixture-db.txt`).
  - `planRouteSet` 작업이 `Queued`에 머문다.
  - worker의 `operation.step`이 `E-ROUTE-002`로 재시도한다(관측 시점 3/25회).
  - 서명 의도·봉투·영수증은 0건이고 HTTPRoute는 없다.

### 원인

작업 원천만 고쳐도 노드가 거부한다. 경로의 네 곳이 모두 K 라우트를 모른다.

| 위치 | 내용 | 근거 |
|---|---|---|
| CP 계획 | K 그룹 라우트를 검사 없이 받는다. 에지 서버 검사는 Docker 그룹만 본다. | `internal/adapters/postgres/route_plans.go:178-200` |
| worker 작업 원천 | Docker 그룹·`edge` 역할의 대상 한 행만 찾는다. 없으면 `E-ROUTE-002`로 재시도한다. | `edge_work.go:97-98` |
| 커넥터 세션·디코더 | 커넥터 세션의 동작표에 `ApplyRoute`가 없다. 에지 디코더는 `GATEWAY`·`INGRESS`를 거부하고, K 필드(7~10)가 비어야 받는다. | `internal/agent/bootstrap/runtime_session.go:123-130`, `internal/workcodec/route.go:68-82`·`:124-125` |
| K 계획기·어댑터 | 라우트를 배치 자원에 묶어 배포 계획에 붙인다. HTTPRoute는 Service와 같은 이름표로 만들고, `parentRefs`는 커넥터 설정에서 가져온다. | `internal/runtimeplan/kubernetes/planner.go:88-91`·`:115-117`, `internal/domain/routing/route.go:198-201`, `internal/adapters/kubernetes/resources.go:360-383`·`:406-422` |

## 판정 1. 실행 역할

**충돌.** 02 A.11 1895행은 `ApplyRoute`를 「에지에 한정」한다. 다음은 모두 K의 HTTPRoute 적용을 전제한다.

- 02 §6.4 612행(「앱 커넥터는 HTTPRoute만 관리」), §7.4 733행
- 03 §5.4 536행
- 12 §4.3 747행(「K는 `cluster_bindings`와 대상 매핑」)
- `work.proto`의 K 필드 7~10과 02 A.11 1897행(`gateway_namespace`)

**판정.** 1895행은 등록부 설명의 오류다.

- D-011은 동작 10개를 런타임 중립으로 정했고, 에지 한정을 정한 결정은 없다.
- K Gateway 라우트는 v0.1 기능이다(F-K8S-003, D-064 1항, D-029). HTTPRoute를 바꾸는 노드 효과는 서명 작업이어야 한다(D-011).
- 그래서 `cluster-connector`의 `ApplyRoute`는 설계 범위 안이다. 1895행을 「에지·클러스터 커넥터(Gateway 프로필)」로 고치고 근거 열에 D-029를 더한다.

**범위.**

- `cluster-connector`의 `ApplyRoute`는 `ROUTE_PROFILE_GATEWAY`만 받는다. `EDGE`·`TUNNEL`과, `INGRESS`(v0.3, 다중 환경과 함께 조회 전용, D-029 해석 A09)는 `E-RUN-001`로 거부한다.
- 효과는 승인 환경 네임스페이스에서 라우트 자원이 소유한 HTTPRoute 하나의 생성·갱신·삭제다.
- Service·Deployment와 Gateway 네임스페이스에는 쓰지 않는다. `ReferenceGrant`도 만들지 않는다(12 §3.1 355행).
- 03 §4.2 역할 표의 `cluster-connector` 행에 이 범위를 적는다.

## 판정 2. listener 결속

**충돌.** HTTPRoute는 승인 listener 하나에 `sectionName`으로 붙어야 한다(12 344행, 02 739행, 01 F-K8S-003). `signer`는 `cluster_bindings.gateway_listener`를 읽을 수 있다(0133, 등록부 34행). 그런데 와이어 `ApplyRoute`에는 listener 필드가 없다. 구현은 커넥터 설정의 `Listener`를 쓴다(`resources.go:412-414`).

| 안 | 내용 | 판단 |
|---|---|---|
| (가) | `ApplyRoute.gateway_listener`(12)를 더한다. `signer`가 `cluster_bindings`에서 채운다. | **채택** |
| (나) | Gateway 이름·네임스페이스만 서명한다. listener는 커넥터의 승인 설정을 쓴다고 명문화한다. | 버림 |

**(가)를 고른 이유.**

- **효과를 정하는 입력은 모두 서명한다.** 같은 봉투가 이미 네임스페이스·Gateway 이름·Gateway 네임스페이스(7~9번)를 서명한다. listener만 빠지면 부착 대상의 결속이 반쪽이다.
- **노드가 어긋남을 스스로 막는다.** 커넥터 설정이 승인과 달라져도 서명값과 대조해 거부한다. (나)에서는 설정이 바뀌어도 서명은 그대로 유효하므로, 서명 결속 밖에서 효과가 달라진다.
- **감사와 재현이 된다.** 봉투와 영수증만으로 어느 listener에 붙였는지 안다.
- **새 권한이 없다.** `signer`는 이미 `gateway_listener`를 읽고, 세션의 Gateway 결속 능력(`kubernetes.gateway-binding.v1.<digest>`)도 같은 넷으로 만든다.

**세부.**

- **채우기**: `signer`는 라우트 그룹의 클러스터와 라우트 환경의 `cluster_bindings` 한 행에서 값을 채운다.
  - 7 `namespace`, 8 `gateway_name`, 9 `gateway_namespace`, 12 `gateway_listener`
  - 10 `tls_secret_name`은 비운다. Gateway 프로필의 인증서는 운영자 listener에 있다.
- **서명 조건**: 행이 없거나 `gateway_listener`가 비었거나 클러스터가 해체됐으면 서명하지 않는다. 세션에 기록된 결속 능력이 이 넷과 다른 결속이어도 서명하지 않는다.
- **바인더**: 7·8·9·12번이 커넥터 설정(`Namespace`·`GatewayName`·`GatewayNamespace`·`Listener`)과 모두 같아야 받는다. 설정의 `GatewayListener`(승인 `ClusterPlan`)와 `Listener`가 다르면 능력 확인 실패다(D-029 QA13-002 보강의 남은 일 ①).
- **12 344행의 「커넥터 설정과 대조」**는 이 바인더 대조로 유지한다.

## 판정 3. 포트와 K 백엔드

**충돌.**

- OpenAPI `RouteSpec.port`는 이름이고, K 어댑터도 이름으로 포트를 고른다(`resources.go:385-395`).
- 서명되는 `BackendEndpoint`에는 숫자 `port`만 있다.

**판정.** `BackendEndpoint.port_name`(9)을 더하고 K에서는 이름만 서명한다.

- 포트 계약(D-015 해석)에서 안정 Service의 포트 번호는 이름마다 처음 만든 값을 유지한다. 그 번호는 어댑터가 Service를 처음 만들 때 정한다.
- CP가 그 번호를 정하려면 첫 리비전과 운영 중 재생성 이력을 추론해야 한다.
- 이름은 라우트 스펙의 값 그대로(`routes.port_name`)다. 노드는 소유 Service에서 그 이름의 번호를 찾으면 된다.
- 숫자를 서명하면 노드는 어차피 그 번호가 이름과 맞는지 대조해야 하고, 그 이름은 서명 밖에 남는다.

**K 백엔드의 필드.**

| 필드 | K 값 |
|---|---|
| 개수 | 하나. 제거 봉투는 0개 |
| `uid`(1) | 배치 ID. 노드는 소유 표식(설치·대상·자원=배치 ID)으로 안정 Service를 찾는다. |
| `port_name`(9) | `routes.port_name`. DNS 라벨 형식 |
| `port`(3) | 0 |
| `private_address`(2), `service_name`(4), `health`(5) | 비움. 서빙 판정은 K의 준비 상태와 판정 4의 확인으로 한다. |
| `revision_id`·`placement_id`·`workload_target_id`(6~8) | 비움(판정 5) |

- 에지·터널 백엔드는 `port_name`을 비운다. 에지 디코더는 값이 있으면 거부한다.
- 노드가 안정 Service를 못 찾거나, 최초 결속 전(첫 `SHIFT` 미완료)이면 `E-RUN-002`다. 그 이름의 포트가 없으면 지금처럼 `E-REQ-006`이다.

## 판정 4. 자원 정체

**충돌.**

- 12 380행과 00 D-015 해석(719행)은 `SHIFT` 중 HTTPRoute 갱신을 0건으로 둔다. HTTPRoute는 롤아웃과 독립된 자원이라는 뜻이다.
- 구현 K 계획기는 라우트를 배치 자원에 묶어 배포 계획에 붙인다(`planner.go:88-91`·`:115-117`, `routing/route.go:198-201`).
- 어댑터도 Service와 같은 이름표로 HTTPRoute를 만든다(`resources.go:360-383`).
- 라우트 ID와 HTTPRoute의 대응이 정해져 있지 않다.

**판정.** K HTTPRoute는 라우트 자원이다.

- **봉투 자원**: 자원 ID는 라우트 ID, 세대는 `route_generation`, 펜스는 세대×8+단계다(Docker `edge_work.go:156`과 같음).
  - 노드 저널은 라우트와 배치를 다른 자원으로 펜스한다. 그래서 라우트 작업과 롤아웃 작업이 서로 막지 않는다.
- **객체**: 라우트마다 환경 네임스페이스에 HTTPRoute 하나를 둔다.
  - 이름은 어댑터 규칙(`cn-` + 라우트 ID)을 따른다. 소유 표식의 자원은 라우트 ID이고, 세대·펜스는 주석이다.
  - `hostnames`는 라우트 호스트 하나다. `parentRefs[]`는 판정 2의 서명값이다.
  - backendRef는 배치의 안정 Service와, 이름으로 찾은 포트 번호다.
- **여러 라우트**: 한 배치를 가리키는 라우트가 여럿이어도 된다. 호스트마다 HTTPRoute가 따로 있으므로 이름이 겹치지 않는다. 호스트의 유일성은 `host_reservations`가 맡는다.
- **커넥터가 못 보는 충돌**: 다른 네임스페이스나 운영자 HTTPRoute와의 호스트 충돌은 커넥터가 보지 못한다.
  - 위임은 listener `allowedRoutes`와 운영자 몫(D-029 1항)이다.
  - 라우트가 받아들여지지 않으면 판정 4의 확인(부모 조건·탐침)에서 실패한다.
- **배포 계획**: K 배포 계획은 라우트 동작을 내지 않는다. 그래서 `PREPARE`·`SHIFT`·`RESTART`·롤백과 은퇴는 HTTPRoute를 바꾸지 않는다.
- **`SHIFT` 확정 관측(12 381행)**: 안정 Service를 backendRef로 가진 소유 HTTPRoute를 모두 읽고, 각각의 조건과 Host/SNI 탐침을 본다. 그런 HTTPRoute가 없으면 EndpointSlice 판별만 한다.
- **그룹 변경**: K 라우트의 그룹을 바꾸는 계획(D↔K, 다른 클러스터)은 이번에 받지 않는다(`E-RUN-001`). 지우고 새로 만든다. Docker의 노출 전환(12 §4.4) 같은, 두 경로를 잇는 절차가 K에는 없기 때문이다.
- **배치 제거**: 라우트가 가리키는 K 배치를 없애는 계획은 `409 E-RES-002`다. 라우트를 먼저 지운다. 앱 삭제는 지금처럼 소유 라우트를 먼저 회수한다(12 §4.4).

## 판정 5. 직렬화·결과 불명·채택

**충돌.**

- 전환 의도와 S-3 채택 대상은 `edge`의 `ApplyRoute`와 `cluster-connector`의 `EnsureRevision`만 든다(00 3249행, 12 1683행).
- 11번 비교값은 Docker·에지 라우트만 정의한다(12 1540행).
- K `ApplyRoute`의 결과 불명과 채택 처리가 정해져 있지 않다.

**판정.** K `ApplyRoute`는 전환 의도가 아니다.

- 전환 의도는 서빙 리비전을 바꾸는 효과다.
  - K에서 그 효과는 안정 Service 선택자 갱신(`SHIFT`)이다. HTTPRoute는 전환 전후에 같은 Service를 가리킨다(D-015 해석).
  - Docker 에지 라우트는 백엔드 리비전을 직접 고르므로 전환 의도다.
- 그래서 사용자 결정 #20의 채택 범위(K `SHIFT`·`RESTART`, Docker·에지 라우트 전환)와 그대로 맞는다.
- **11번과 S-3 세 값**: K 봉투에서는 비운다. `signer`는 넣지 않고, 커넥터 디코더는 값이 있으면 거부한다.
- **K 롤아웃의 기준**: 지금처럼 `SHIFT`·`RESTART`의 `expected_active_revision_id`다.

**결과 불명.**

- K 라우트 작업의 결과 불명은 D-055의 `Held(result-unknown)`이다.
- 풀이는 [보류 해제 판정](held-resolution.md)의 일반 경로다. 늦은 영수증·저널 재생의 확정과, 사람이 고르는 같은 단계 키의 재시도다.
- K 적용은 소유 객체에 세대·펜스를 단 멱등 적용이다. 그래서 재시도에 채택이 필요 없다.

**직렬화.**

- 라우트 작업은 지금처럼 라우트의 `pending_operation_id`로 라우트마다 하나씩 진행한다.
- 대상이 `Route`이므로 D-056 해석의 앱 작업이 아니다.
  - `Held`인 K 라우트 작업은 같은 앱의 배포를 막지 않는다.
  - 배포 중인 앱도 라우트 작업을 막지 않는다.

## 판정 6. 이력

**충돌.** B6-02의 이력 색인은 `role='edge' AND authorized_action='ApplyRoute'`만 덮는다(`0001_init.sql` 0148). K 라우트의 퇴역·삭제 이력이 정해져 있지 않다.

**판정.**

- **이력의 정의**: K 라우트의 이력도 `step_signing_intents`의 `ApplyRoute` 의도다. 역할은 `cluster-connector`, 자원은 라우트 ID다.
- **마무리 쿼리**: 이전 세대 대상의 퇴역 확인과 CP 단독 마무리 쿼리(`edge_finalize.go:180-193`의 `signedEdgeRouteHistory`)를 두 역할로 넓힌다.
- **색인**: 0157에서 두 역할 부분 색인 `signing_route_history`를 만들고 0148 색인을 지운다. 기존 `role='edge'` 쿼리도 새 색인을 쓴다([검증](#검증)). 권한은 그대로다. api는 0148의 열 읽기, worker는 표 읽기를 이미 가진다.
- **폐기 대상 규칙**: 12 §6.1(1320행)을 K에 같이 쓴다. 클러스터 커넥터가 모두 폐기됐으면 그 클러스터를 향한 라우트 삭제 단계는 서명을 요청하지 않는다. 노드 효과 없이 닫고, HTTPRoute 정리가 운영자 몫임을 감사에 남긴다.
- **바로 삭제**: 서명 이력이 없고 관리 DNS 레코드도 없는 K 라우트는 적용 거래에서 바로 지운다(12 §4.4 3항의 미배포 라우트와 같음).
- **이관 방식**: 운영 이관은 새 색인을 거래 밖에서 `CONCURRENTLY`로 만들고, 유효해진 뒤 이전 색인을 지운다(12 §4.4).

**버린 안(K 별도 이력).** K 별도 이력은 같은 의도를 두 곳에 적는 셈이다. `signer` 쓰기 경로가 하나 늘고, 퇴역 판단의 근거가 둘이 된다.

## 판정 7. 구현 전 임시 조치와 원장

**능력.**

- 새 능력 문자열은 `kubernetes-gateway-route`다. `route-backend-binding`·`docker-serving-revisions`와 같은 방식으로 양측의 합의를 요구한다.
- 커넥터는 R-KR1·R-KR5·R-KR6을 갖췄을 때만 `Hello.capabilities`에 알린다.
- 02 A.7 `routing.gateway` 능력 키는 클러스터 대상에서 이 합의와 판정 2의 결속이 함께 있을 때만 충족된다.

**계획.**

- K 그룹 라우트 계획은 그룹의 클러스터 커넥터가 이 능력을 합의하지 않았으면 `E-RUN-001`이다.
- 후속 단계도 같은 능력을 검사한다(`rollout.restart`와 같은 규칙, 12 §6.1 1341행).
  - 계획 뒤 커넥터가 이전 판으로 돌아가면, `signer`는 서명하지 않고 단계는 `E-RUN-001`로 실패한다.
  - 재시도로 끌지 않는다.
- 지금 커넥터는 이 능력을 알리지 않는다. 그래서 이 검사 하나(R-KR10)만 먼저 들어가도 K 그룹 라우트 계획은 모두 거부되고, 재현의 `Queued` 정체는 새로 생기지 않는다.

**원장.**

- 이 거부는 미노출 (다)가 아니다. 설계 범위에 있는 기능이 배선되지 않은 상태다(D-066 보강, 06 §5.3).
- 범용 능력 거부는 어떤 셀의 근거도 아니다(D-066 해석 C1~C4).
- 5qmc CT-EDGE-01의 K 쪽은 (가) `partial`이다. j6qq의 분류는 바뀌지 않는다.
- F-K8S-003의 K Gateway 라우트와 E2E-04의 K 경로는 R-KR1~R-KR9와 T-KR1~T-KR13이 통과할 때까지 미충족이다.
- K 라우트 발급이 들어오면 5qmc K 쪽의 방어 지도를 그 경로로 다시 그린다. 판정 2의 바인더 대조와 어댑터의 listener 호스트 검사가 그 경로 위에 있다.

## 버린 안

- **(나) listener 미서명**: 판정 2.
- **숫자 포트 서명·대조**: 판정 3.
- **배치 자원 결속(지금 구현)**: 다음 둘이 정본과 어긋난다.
  - 라우트가 배포 계획에 붙어 `SHIFT`와 같은 작업이 HTTPRoute를 바꾼다(12 380행).
  - 한 배치의 여러 호스트가 같은 객체 이름을 다툰다.
- **K 별도 이력**: 판정 6.
- **K `ApplyRoute`를 채택 대상에 넣기**: 사용자 결정 #20의 범위를 바꾸는 일이라 정하지 않는다. 판정 5대로 필요도 없다.
- **(다)로 닫기**: F-K8S-003·D-064와 06 CT-EDGE-01·E2E-04를 바꿔야 한다. 앞 판정에서 이미 보고만 했다.
- **worker 작업 원천만 고치기**: 커넥터 세션·디코더·계획기가 모두 거부하거나 충돌한다([원인](#원인)).

## 구현 요건

### R-KR1. 와이어(공용)

- 정본 `work.proto`의 `ApplyRoute.gateway_listener`(12)와 `BackendEndpoint.port_name`(9)을 동기화하고 생성물을 다시 만든다.
- 고정 전상 `work-input-kubernetes-route`를 계약 시험에 더한다. `test/contract/workcodec_test.go`의 생성자 표에 한 줄이 필요하다. 개수가 같아야 통과한다.
- **프로필별 디코더 규칙.**
  - `EDGE`·`TUNNEL`: 7~10·12번과 백엔드 `port_name`이 비어야 한다. 기존 규칙은 그대로다.
  - `GATEWAY`(커넥터): 다음을 모두 채워야 받는다.
    - `route_id`가 봉투 자원 ID와 같다.
    - 7·8·9·12번이 있고, 10·11번은 비었다.
    - 제거가 아니면 백엔드가 정확히 하나이고 판정 3의 값이다. 제거면 백엔드가 0개다.
  - `INGRESS`·`UNSPECIFIED`: 거부한다.
- 능력 문자열 `kubernetes-gateway-route`를 둔다.

### R-KR2. CP 계획

K 그룹 라우트 계획(생성·변경)은 다음을 모두 검사한다. 하나라도 어긋나면 괄호의 코드다.

- 노출은 `edge`다(`tunnel`은 `E-RUN-001`). 라우팅 그룹은 하나이고, 그 그룹은 클러스터 대상 하나와 승인 커넥터 하나를 가진다(`E-RUN-002`).
- 클러스터가 해체되지 않았다. 환경의 `cluster_bindings`에 `gateway_listener`가 있다. 최근 검증(D-029 해석 A09)이 유효하다(`E-RUN-002`).
- 커넥터가 `kubernetes-gateway-route`를 합의했다(`E-RUN-001`).
- 대상 서비스의 그 그룹 배치가 있고 최초 결속(첫 `SHIFT` 완료)이 끝났다(`E-RUN-002`).
- 포트 이름이 활성 리비전에 있다(D 라우트 계획과 같은 검사·코드).
- 예약·관리 호스트와 다른 앱의 호스트는 D와 같이 거부한다. listener 호스트 검사는 계획에서 하지 않고 R-KR6의 커넥터 적용 전 검사가 맡는다([보충 1](#보충-1-listener-호스트-검사t-kr7a)에서 정정).
- 그룹을 바꾸는 변경은 `E-RUN-001`이다(판정 4).
- DNS는 수동이 기본이다. 관리 DNS는 12 §12.2의 K 주소 근거(`RouteAddressEvidence`, Gateway `status.addresses`)를 쓴다. 그 근거를 아직 구현하지 않았으면 `E-RUN-001`로 거부한다. 조용히 건너뛰지 않는다.

### R-KR3. worker 작업 원천

- 라우트 단계 작업 원천에 K 분기를 둔다(`edge_work.go:97-98`의 Docker·`edge` 조건 옆).
- 그룹의 클러스터 대상 하나와, 그 대상의 승인·미폐기 `cluster-connector` 하나를 고른다. 신뢰 세대가 같아야 한다.
- 자원은 판정 4이고, 단계 번호는 Docker 라우트 작업과 같다.
- 커넥터가 잠시 없을 때의 재시도는 D와 같다. 능력 부재는 재시도하지 않는다(판정 7).

### R-KR4. `signer`

- 판정 2대로 7·8·9·12번을 채우고, 판정 3대로 백엔드를 만든다.
- 다음을 다시 확인한다.
  - 세션 결속 능력과 `kubernetes-gateway-route` 합의
  - 배치의 최초 결속. 근거는 `signer`가 검증한 완료 `SHIFT` 영수증이다(12 382행과 같은 근거).
  - 라우트 행의 범위·세대·대기 작업(12 §4.3 747행)
  - 라우트의 앱·서비스와 배치의 앱·서비스가 같다
- 의도는 역할 `cluster-connector`, 동작 `ApplyRoute`, 자원 라우트 ID로 기록한다.
- 11번과 S-3 세 값은 넣지 않는다.

### R-KR5. 커넥터 세션과 바인더

- **세션**: 커넥터 세션 동작표에 `ApplyRoute`를 더하고, 능력을 알린다(`runtime_session.go:123-130`).
- **바인더 대조**: 다음이 같아야 한다. 어긋나면 `ErrWorkDenied`로 거부한다. 저널 수락과 어댑터 호출은 0이다.
  - 7·8·9·12번과 설정의 네 값(판정 2)
  - 프로필과 설정 프로필(`gateway`)
- **역할 경계**: 에지 실행기와 섞지 않는다. 커넥터는 `GATEWAY`만, 에지는 `EDGE`·`TUNNEL`만 받는다.

### R-KR6. K 어댑터

- **적용**: `applyVerified`로 클러스터를 다시 검증하고 listener 호스트를 검사한다(`executor.go:205-216`, 5qmc K 검사). 그다음 판정 4의 HTTPRoute를 서버 측 적용한다. 확인이 실패하면 같은 Apply 안에서 되돌린다([보충 2](#보충-2-확인-실패의-httproute), R-KR12).
  - 소유 표식은 라우트 자원이다.
  - `parentRefs[]`는 서명값이다. 커넥터 설정 값을 쓰지 않는다.
  - 포트는 판정 3대로 이름으로 정한다(기본값 `http` 제거).
  - 오래된 세대·펜스는 지금처럼 `E-AGENT-003`이다.
- **제거**: 라우트 자원이 소유한 HTTPRoute를 지운다. 없으면 성공이다.
- **쓰기 범위**: Service·Deployment와 Gateway 네임스페이스에는 쓰지 않는다.
- **차트**: 환경 Role의 `httproutes`에 `delete`·`list`를 더한다. 지금은 `get`·`create`·`patch`다(`deploy/helm/kubernetes/connector/templates/access.yaml:36-39`).
  - 승인 환경 네임스페이스 안의 설계 범위 권한이다(02 §6.4, 03 §5.4).
  - `cluster verify`의 권한 확인과 SSRR 기대 규칙(#21)도 같은 변경에서 맞춘다.
- **관측**: 라우트 자원의 관측은 다음을 담는다. `route_transition_evidence`는 비운다.
  - 현재 세대의 부모 `sectionName` 조건(`Accepted`·`ResolvedRefs`)과 Gateway `Programmed`
  - Host/SNI 탐침
  - 관리 DNS면 `RouteAddressEvidence`
- **`SHIFT` 확정**: 판정 4대로 소유 HTTPRoute를 열거해 본다(`rollout.go:236-270`·`:538-561`).

### R-KR7. 계획기와 도메인 정리

- K 배포 계획의 라우트 동작을 없앤다(`planner.go:88-100`·`:115-117`).
- 라우트를 배치 자원에 묶는 도메인 변환을 없앤다(`routing/route.go:198-201`).
- 호스트·listener 검사는 R-KR2와 R-KR6으로 옮긴다.

### R-KR8. 이력과 마무리

- 이관 0157(정본 블록과 같음)을 더한다. 운영 이관은 `CONCURRENTLY` 두 단계로 한다.
- 동등성 스크립트에 0157 절을 0155·0156과 같은 규칙으로 더한다.
- 판정 6의 쿼리를 확장한다. 1320행 규칙을 K 대상에도 쓴다.

### R-KR9. 배치 제거와 그룹 변경

판정 4의 `409 E-RES-002`(라우트가 가리키는 K 배치 제거)와 `E-RUN-001`(그룹 변경)이다. 409 본문의 `operationRef`는 비우고, `remedies`에 `planRouteDelete`를 싣는다.

### R-KR10. 능력 거부(먼저, 단독 병합 가능)

- R-KR2의 능력 검사와 R-KR3의 「능력 부재는 재시도하지 않음」만 먼저 넣는다.
- 그 뒤 K 그룹 라우트 계획은 모두 `E-RUN-001`이다.

### R-KR11. 원장

R-KR1~R-KR9가 들어오기 전에는 원장의 5qmc K 쪽 사유를 「K 라우트 제품 발급 없음(능력 거부)」으로 둔다. R-KR10의 거부를 어떤 셀의 근거로도 쓰지 않는다.

## 시험 요건

제품 경로는 일회용 k3s의 제품 바이너리와 CP다. 시험마다 보는 것은 다음과 같다.

| 번호 | 시험 | 기대 |
|---|---|---|
| T-KR1 | 정상 발급 | 계획 201 → 적용 202 → `signer` 의도(역할 `cluster-connector`, 자원 라우트 ID, 7·8·9·12번과 `port_name`) → 커넥터 수락 → HTTPRoute 하나(라우트 소유 표식, 서명된 `parentRefs`, 안정 Service와 이름으로 찾은 포트) → 부모 조건·Gateway `Programmed`·Host/SNI 탐침 → 라우트 `Ready` |
| T-KR2 | 호스트·포트 이름 변경 | 같은 HTTPRoute가 새 세대·펜스로 갱신된다. 이전 세대 봉투의 재전송은 `E-AGENT-003`이다. 없는 포트 이름은 계획에서 거부한다. |
| T-KR3 | 롤아웃과의 독립 | `PREPARE`·`SHIFT`·`RESTART`·롤백·은퇴 동안 HTTPRoute의 `metadata.generation`과 세대·펜스 주석이 그대로다(상태 갱신은 볼 대상이 아니다). `SHIFT` 확정은 소유 HTTPRoute의 조건과 탐침을 본다. 같은 배치에 라우트 둘이면 둘 다 본다. |
| T-KR4 | 삭제와 이력 | 제거 봉투가 HTTPRoute를 지우고 마무리 거래가 라우트·예약을 지운다. 이전 세대에 서명한 대상이 모두 퇴역해야 CP 단독 마무리를 한다. 커넥터 폐기 뒤의 삭제는 서명 0이고 운영자 정리 감사가 남는다. 서명 이력이 없는 라우트는 적용에서 바로 지운다. |
| T-KR5 | 예약·관리 호스트 | 계획에서 거부한다. 의도·봉투·HTTPRoute는 0이다. |
| T-KR6 | 다른 앱 | 다른 앱의 배치·호스트를 가리키는 계획을 거부한다. `signer`에 다른 앱의 배치를 결속한 입력을 직접 넣어도 서명은 0이다. |
| T-KR7 | listener 밖 호스트 | (a) 계획은 201이고, 적용에서 커넥터가 `Rejected`·`E-RUN-002`(`gateway_hostname`)로 거부한다. HTTPRoute 쓰기는 0이다([보충 1](#보충-1-listener-호스트-검사t-kr7a)에서 재정의). (b) 계획 뒤 운영자가 listener 호스트를 좁힌 경우, 제품 경로의 커넥터가 `applyVerified`에서 거부하고 HTTPRoute 쓰기는 0이다. (b)는 5qmc K 쌍의 제품 경로 관측이다. |
| T-KR8 | Gateway·listener 불일치 | 서명값의 Gateway 이름·네임스페이스·listener·환경 네임스페이스 중 하나가 설정과 다르면 바인더가 거부한다. 저널 수락 0, 어댑터 호출 0이다. |
| T-KR9 | 작업 종류 혼동 | 커넥터 실행기로 `EDGE`·`TUNNEL`·`INGRESS` 봉투와 K 필드가 섞인 에지 봉투를 각각 넣으면 거부한다(D-066 보강의 실행기 경유 측정). |
| T-KR10 | 능력 거부 | 능력이 없는 커넥터면 계획 `E-RUN-001`이다. 계획 뒤 능력이 빠지면 단계는 `E-RUN-001`로 끝나고 재시도하지 않는다. `Queued` 정체가 없다. |
| T-KR11 | 결과 불명 | 적용 응답을 끊으면 `Held(result-unknown)`다. 같은 앱의 배포는 409가 아니다. 늦은 영수증으로 확정되고, 사람의 재시도로 같은 HTTPRoute가 한 번만 반영된다. 채택 계획은 거부한다. |
| T-KR12 | 무력화 표본 | 다음 검사를 하나씩 끄면 해당 시험이 실패해야 한다. 바인더 대조, listener 호스트 검사, 포트 이름 해석, 라우트 소유 표식 검사, 능력 검사, 이력 쿼리의 역할 확장, 확인 실패 복원([보충 2](#보충-2-확인-실패의-httproute)) |
| T-KR13 | 와이어 | 고정 전상 일치. `GATEWAY`에서 12번이나 `port_name`이 빠지면 디코더가 거부한다. 에지에서 둘 중 하나라도 있으면 거부한다. 11번이 있는 K 봉투도 거부한다. |

## 구현 순서와 그 전까지의 상태

1. R-KR10을 먼저 넣는다. 작고 단독으로 병합할 수 있다. 새 정체를 막는다.
2. R-KR1~R-KR9를 함께 넣고 T-KR1~T-KR13을 통과시킨다. 정본 동기화는 0156(보류 해제 판정) 다음이다.
3. 그 전까지의 상태는 다음과 같다.
   - K Gateway 라우트는 제품에서 미지원(`E-RUN-001`)이다.
   - 원장 5qmc K 쪽은 `partial`이다.
   - F-K8S-003·E2E-04의 K 관문은 미충족이다.

## 정본 반영

| 파일 | 위치 | 내용 |
|---|---|---|
| `blueprint/proto/codename/agent/v1/work.proto` | `ApplyRoute`·`BackendEndpoint` | 12번 `gateway_listener`, 9번 `port_name` |
| `blueprint/verification/agent-vectors.py`·`agent-preimages.json` | 에지 결속 벡터 다음 | `work-input-kubernetes-route`와 부정 대조 둘(listener·포트 이름) |
| `blueprint/schema/0001_init.sql` | `-- +goose Down` 앞 | 승인 블록 `-- 0157 · D-029 K Gateway 라우트 이력(B6-02 확장)` |
| 02 | §7.4 표의 생성 행과 listener 문단, A.11 1895행, `BackendEndpoint` 6~8 행 다음 | 역할·필드·능력 |
| 03 | §4.2 역할 표, §5.4 Gateway 행 | 커넥터의 라우트 범위 |
| 12 | §3.1 344·380·381행, §4.3 747행, §4.4 새 소항목 「K Gateway 라우트」, §6.2 정규화 표·벡터 문단, §6.3 1540행, §7 1683행 | 판정 1~7 |
| 00 | D-029 보강·상태 줄·색인, B.3 | 같은 요지 |
| `review/rulings/advisory-runtime-cell-boundary.md` | 보강의 「참고」 K 발급 공백 항목 | 이 판정으로 가는 후속 연결 |

OpenAPI·`db-registry.tsv`·오류 원장·01·05·06은 바꾸지 않는다.

- `RouteSpec.port`는 이미 이름이다.
- `tlsTermination`은 K에서도 `edge`다. 노출 입구, 곧 승인 HTTPS listener에서 종단한다는 뜻이다.
- 06 §5.3의 원장 규칙은 앞 판정 그대로다.

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 | 구현 고정 위치 |
|---|---|---|---|
| `blueprint/proto/codename/agent/v1/work.proto` | `482875603016f4543671654d458bfefd80db934ca4083afe1a52d6eb766be420` | `3c42035257ec3ff11d46fc111517cd4c1d29ec8b9481aaa109d887e612cb5467` | `api/blueprint.sha256` 12행 |
| `blueprint/verification/agent-preimages.json` | `bd0ee9c2b290083fbe7480eb1102dd508492c290f09a31019d8d118ed4b0f917` | `2f60d54ad378d4ab70719496bc6af762231bf9736e86f8f7549e34a76593a5d5` | `api/blueprint.sha256` 7행(`test/contract/testdata/agent-preimages.json`) |
| `blueprint/schema/0001_init.sql` | `35a5ec292ef8d357b9620957ff6952499d7e3ed79463199bb858b599c921474c` | `92f81be409b6947b4950186cbee1871e0500664778e49a6faa23f7a597423b90` | `db/migrations/blueprint.sha256` 1행(`db/schema/0001_init.sql`) |

- 이전 값 셋 가운데 앞의 둘은 `e049c4fc`의 고정값과 같다.
- `0001_init.sql`의 이전 값은 0156 반영본이다. `e049c4fc`는 아직 0155 반영본(`5850b8d2…`)을 고정한다.
- 다른 고정 파일과 `openapi.yaml`은 그대로다.

## 결정 기록

결정 기록과 사용자 결정은 뒤집지 않는다. 대조한 결정은 다음과 같다.

- **D-011**: 동작은 런타임 중립이다. 1895행의 에지 한정은 결정이 아니라 등록부 설명이다.
- **D-015 해석과 사용자 결정 #20**: HTTPRoute는 전환에서 바뀌지 않고, 채택 범위는 K `SHIFT`·`RESTART`와 Docker·에지 라우트 전환이다. 판정 4·5가 그대로 따른다.
- **D-029**: 보강으로 더한다. listener 결속(QA13-002 보강)의 계약과 커넥터 설정 대조는 유지한다. 그 위에 서명 결속을 더한다.
- **D-054 해석**: 동결 v1에 필드와 벡터를 더하고, 능력을 양측이 합의하는 가산 규칙을 따른다.
- **D-055·D-056 해석**: 판정 5는 일반 규칙을 K 라우트 작업에 적용한 것이다.
- **D-064 1항·F-K8S-003**: K Gateway 라우트는 v0.1이다. 이 판정은 범위를 줄이지 않는다.
- **D-066 보강**: 원장 의미는 앞 판정 그대로다.
- **B6-02**: 이력의 역할만 넓힌다.

사용자에게 올릴 항목은 없다. K `ApplyRoute`를 채택에 넣는 것은 #20을 바꾸는 일이지만, 판정 5대로 필요하지 않아 제안하지 않는다.

## 참고(비차단)

- **기존 정체 작업**: 재현 환경의 `Queued` 작업이 River 재시도 한도(25회) 뒤 어떻게 되는지, `operation cancel`로 닫히는지는 확인하지 않았다. 제품 DB에는 K 라우트 발급이 없었으므로 시험·개발 DB의 정리 문제다.
- **Buf 검사**: 로컬에 Buf가 없어 FILE·WIRE_JSON 호환 검사를 돌리지 못했다. 가산 필드라 호환이어야 한다. 구현 동기화 때 Buf 검사로 확인한다.
- **인증서 만료 표시**: K의 인증서는 운영자 listener에 있어 커넥터가 Secret을 읽지 않는다. `certificateExpiresAt`을 탐침이 본 인증서로 채울지는 이 판정 밖이다.

## 검증

- **인용 대조**: 위 줄 번호를 `e049c4fc` 원문(`git show`)과 맞췄다. 재현 증거는 `/tmp/cn-k-route-evidence`의 로그·DB 덤프·패치를 읽었다.
- **와이어**:
  - protoc 3.21.12로 정본 proto 세 파일을 컴파일했다.
  - 바꾸기 전 `agent-vectors.py`를 새 proto 생성물로 돌리면 고정 전상 50건이 그대로 일치했다. 새 필드가 기존 전상을 바꾸지 않는다.
  - 바꾼 뒤 `--write-fixture`와 대조 실행이 모두 51건 일치(종료 코드 0)였다. 추가 키는 `work-input-kubernetes-route` 하나이고, 바뀌거나 빠진 키는 없다.
  - 정규 입력의 필드 태그(9번 `0x4a`, 12번 `0x62`)를 hex에서 확인했다.
- **DDL**: 고정 digest의 PostgreSQL 18.7과 goose v3.30.2로 `recheck-postgres.sh`(모드 인자 없음)를 돌렸고 종료 코드는 0이다.
  - Up→Down→Up 뒤 업무 표 141개 모두 RLS·FORCE였고 복합 FK는 241개였다.
  - 조건부 쓰기 역할·표 133건, 등록 TSV 차이 0, 02 A.5.1의 업무 141·River 5 대조, BP4 이관 재현, 덤프·복원 147표 행 수 일치가 통과했다.
  - 별도 일회용 DB에서 다음을 확인했다.
    - `signing_route_history`만 남고 `signing_edge_route_history`는 없다.
    - `role='cluster-connector'`와 `role='edge'`의 이력 조회가 모두 새 색인으로 실행된다(`EXPLAIN`, 순차 탐색 끔).
- **문서 검사**: 모두 통과했다.
  - 이 문서와 00·02·03·12·권고 원장 판정의 구조 검사는 표·링크 이상 0건이다.
  - 같은 문서들의 앵커 126개를 GitHub 방식으로 대조했고 어긋남은 0이다.
  - `openapi-contract.py`는 종료 코드 0, `tools/parity`는 134개 작업 통과다.
- **보존**:
  - 동결 해시 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.
  - `design/`·`design-gpt/`·`research/`에 바뀐 파일이 없고, `backend/` 작업 트리는 깨끗하다.
  - 읽기 전용 트리(`/tmp/cn-d035-fixes`·`/tmp/cn-advisory-ledger`·`/tmp/cn-integ-main-next`·`/tmp/cn-held-resolution`)와 증거 디렉터리는 `git show`·`git grep`·`git status`로만 읽었다.
  - 그중 `/tmp/cn-advisory-ledger`(미커밋 20건, 09:52~10:07)와 `/tmp/cn-held-resolution`(HEAD `f759acf6`, 미커밋 9건, 10:10~10:17)의 변경은 다른 구현 작업의 것이다.

## 보충(2026-12-05): 구현 질의 4건

입력은 K Gateway 라우트 구현(`main` `3acfb941`)에서 나온 오케스트레이터의 판정 요청이다. 방침은 속도 우선이다. 차단·높음만 결정하고 나머지는 가장 보수적인 기본값으로 정했다. 줄 번호는 `3acfb941` 기준이고 `git show`·`git grep`으로만 대조했다.

| 항목 | 판정 | 수준 |
|---|---|---|
| [1. listener 호스트 검사](#보충-1-listener-호스트-검사t-kr7a) | 와이어를 바꾸지 않는다. 계획 단계 검사를 빼고, 커넥터의 적용 전 검사가 쓰기 없이 막는다. | 비차단 |
| [2. 확인 실패의 HTTPRoute](#보충-2-확인-실패의-httproute) | 같은 Apply 안에서 쓰기 전 상태로 되돌린다. 복원을 확인하면 `Rejected`·`E-ROUTE-002`, 못 하면 `ResultUnknown`이다. | 높음 |
| [3. Ingress의 전환 확인과 복원](#보충-3-ingress의-전환-확인과-복원) | v0.1에 넣지 않는다. 조회 전용을 푸는 조건으로 문서화한다. | 비차단 |
| [4. 클러스터 검증 신선도](#보충-4-클러스터-검증-신선도) | 25초와 10분·15분을 그대로 둔다. v0.1에서는 Apply 중에 갱신하지 않는다. | 비차단 |

결정 기록과 사용자 결정은 뒤집지 않는다. OpenAPI·와이어·DDL·등록부·오류 원장·벡터는 그대로다. 사용자에게 올릴 항목은 없다.

### 보충 1. listener 호스트 검사(T-KR7(a))

**원인.** CP에는 listener 호스트 이름이 없다. 그래서 R-KR2의 계획 단계 검사를 구현할 수 없다.

- 승인 결속(`cluster_bindings`)에는 네임스페이스, Gateway 이름·네임스페이스, listener 이름만 있다.
- 커넥터의 서명 검증 관측은 검증 여부를 나타내는 능력 하나다(`connector_verification.go:53-66`). `agent.proto`의 `Observation`·`KubernetesInventory`에도 호스트 필드가 없다.
- 호스트 이름은 커넥터만 읽는다(`capabilities.go:187-189`).

**판정.** 와이어를 바꾸지 않는다.

- 계획 단계의 listener 호스트 검사를 뺀다(R-KR2, 12 §4.4 1항 정정).
- 막는 곳은 커넥터다. `applyVerified`가 쓰기 전에 클러스터를 다시 검증하고 호스트를 대조한다(`executor.go:211-233`). 어긋나면 `Rejected`·`E-RUN-002`(`gateway_hostname`)이고 HTTPRoute 쓰기는 0이다.
- D-029의 「라우트 호스트가 listener 호스트 이름 안인지」(00 1412행)는 처음부터 커넥터의 `cluster verify`·능력 확인 항목이다. 이 판정은 그 결정을 그대로 따른다.
- 적용한 뒤 listener가 좁아지면 커넥터 관측이 알린다(`observe.go:144-175`의 `gateway_hostname`). 이것이 커넥터 보고 경로다.

**와이어를 바꾸지 않는 이유.**

- `work.proto`는 CP가 노드에 보내는 방향이라 이 값을 나를 수 없다. 나르려면 `agent.proto` 관측 필드, 저장 열, 등록부, 벡터, api 읽기 경로가 함께 바뀐다.
- 그래도 계획 검사는 미리 알림에 그친다. listener는 계획 뒤에도 바뀌므로 커넥터 검사는 어차피 필요하다(T-KR7(b)).
- 효과 쪽 결함이 아니다. 늦게 알 뿐 쓰기는 0이다. 계획 단계 알림이 필요해지면 그때 가산 변경으로 따로 정한다.

**구현 요건.**

- R-KR2에서 listener 호스트 검사를 뺀다. 예약·관리 호스트와 다른 앱 호스트의 거부는 그대로다.
- R-KR6의 적용 전 검사는 그대로다.
- 거부된 라우트는 `Ready`가 아닌 채 남고, 작업 문제로 `E-RUN-002`를 보인다. 운영자는 호스트를 고치거나 listener를 넓힌 뒤 다시 계획한다.

**시험 요건(T-KR7(a) 재정의).**

- listener 밖 호스트의 계획은 201이다.
- 적용하면 커넥터가 `Rejected`·`E-RUN-002`(`gateway_hostname`)를 낸다. 서명 의도는 1건이고 HTTPRoute 쓰기는 0이다. 라우트는 `Ready`가 아니다.
- (b)는 그대로다.

### 보충 2. 확인 실패의 HTTPRoute

**현상.**

- `applyRoute`는 HTTPRoute를 쓴 뒤 `confirmRoute`로 확인한다(`route.go:36-54`).
- 확인이 실패하면 `E-RUN-002`가 되고(`route.go:149-151`), `applyVerified`가 `Rejected`로 보고한다(`executor.go:224-229`).
- 그런데 쓴 HTTPRoute는 클러스터에 남는다. 변경이었다면 이전에 응답하던 호스트·포트가 깨진 채 남는다.
- `Rejected`는 효과가 없다는 뜻이다(D-055 보강의 「앞 attempt의 Rejected」). 효과가 남으니 영수증이 사실과 다르다. 그래서 높음이다.

**판정.** 같은 Apply 안에서 되돌린다.

- 근거는 D-055 7항이다. 보상은 시스템이 마지막 정상 상태로 되돌리는 동작만 한다.
- Docker 경로도 같다. 후보 탐침이 실패하면 이전 정상 파일로 복구하고(12 §3.1), 복구하면 `Rejected`·`E-ROUTE-002`로 보고한다(`edge_routes.go:112-114`).
- 쓰기 전에 읽은 소유 HTTPRoute로 되쓴다. 없었으면 이 Apply가 만든 것을 지운다.

| 경우 | 영수증 | 남는 것 |
|---|---|---|
| 쓰기 전 거부(검증 실패, listener 밖 호스트, 백엔드 없음) | `Rejected`·`E-RUN-002` | 쓰기 0 |
| 확인 실패 뒤 복원하고, 다시 읽어 복원을 확인 | `Rejected`·`E-ROUTE-002` | 시작 전 객체 또는 없음 |
| 복원 실패·시간 초과·확인 불가 | `ResultUnknown`·`E-WORK-002` | 불명. `Held(result-unknown)` |

- **영수증**: 복원을 확인하면 남은 효과가 없으므로 `Rejected`다. 코드는 오류 원장의 「적용·공개 프로브·인증서 확인 실패」인 `E-ROUTE-002`다. CP 정산은 Docker 라우트와 같고 관측 세대는 오르지 않는다.
- **감사**: 새 감사 유형은 없다. 기록은 서명 의도에 결속한 영수증과 작업의 `status.problem`이다. 라우트 결과 감사(구현의 `route.edge-result`, 결과 `denied`)도 Docker와 같다. 복원은 D-055 7항의 시스템 보상이고, 원래 주체는 그 라우트 작업의 승인 주체다.
- **다음 Apply**: 복원 뒤에는 새 계획의 Apply(새 세대)가 덮어쓴다. 결과 불명이면 일반 보류 해제를 따른다. 재시도는 같은 단계 키의 새 attempt가 같은 객체를 다시 적용한다.

**구현 요건(R-KR12).**

- `readOwned`로 읽은 객체(또는 없음)를 쓰기 전에 남긴다(`route.go:46`).
- 확인이 실패하면 되돌린다.
  - 이전 객체가 있으면 그 spec·라벨·주석(세대·펜스 표식 포함)을 되쓴다. 전제 조건은 이 Apply가 쓴 객체의 `resourceVersion`이다.
  - 없었으면 이 Apply가 만든 객체를 UID·`resourceVersion` 전제로 지운다.
  - 세대 역행 거부에서 이 복원만 뺀다. 새 봉투로 낮은 세대를 쓰면 여전히 `E-AGENT-003`이다.
- 복원 뒤 다시 읽어 시작 전 객체와 같거나 없음을 확인한다. 확인하면 `Rejected`·`E-ROUTE-002`, 아니면 `ResultUnknown`이다.
- **시간**: 확인 대기는 Apply 기한(봉투 만료·임대·30초 중 이른 쪽, `agent/executor/executor.go:100-109`)보다 5초 먼저 끝낸다. 복원은 그 5초 안에 마친다. 호출자 문맥 취소에는 끊기지 않게 하되 그 기한은 넘기지 않는다(K `SHIFT` 복원 `rollout.go:403-445`의 분리 문맥과 같은 방식).
- **CP**: K 라우트 영수증의 검증과 정산은 `Rejected`의 `E-RUN-002`·`E-ROUTE-002`를 받아 실패로 정산한다. Docker 라우트와 같다.
- 제거(`Remove`)에는 확인 단계가 없으므로 이 규칙 밖이다.

**시험 요건(T-KR14).**

- (a) 생성 중 확인 실패: 예를 들어 Service에는 있으나 컨테이너가 듣지 않는 포트 이름을 쓴다. HTTPRoute는 0이고, 영수증은 `Rejected`·`E-ROUTE-002`, 라우트 관측 세대는 그대로다.
- (b) 변경 중 확인 실패: 이전 세대 HTTPRoute의 spec과 표식이 그대로이고 이전 호스트가 계속 응답한다.
- (c) 복원 실패: 확인 중 다른 쓰기로 `resourceVersion`을 바꾸면 `ResultUnknown`·`E-WORK-002`이고 `Held(result-unknown)`다. 재시도는 같은 HTTPRoute를 한 번만 반영한다.
- T-KR12 무력화 표본에 확인 실패 복원을 더한다.

### 보충 3. Ingress의 전환 확인과 복원

**사실.** Ingress 프로필에는 Gateway와 같은 `SHIFT` 확인(컨트롤러 상태·탐침)과 N-17 선택자 복원이 없다. 하지만 v0.1 제품은 이 경로에 닿지 않는다.

- D-029 해석 A09: Ingress는 별도 승인 모델이 생길 때까지 조회 전용이다(12 §3.1).
- D-064: Ingress는 알파에서 실험 플래그 뒤에 두고 v0.3에 공개한다(02 §6.4).
- 구현도 이를 지킨다.
  - Ingress 프로필 설정은 시험만 켜는 `EnableExperimentalIngress`가 있어야 유효하다(`executor.go:46`·`:152`).
  - 켜도 `ingress_controller` 증거를 증명하지 않는다(`evidence.go:67`·`:167`). 그래서 모든 효과 단계가 쓰기 전에 `E-RUN-002`다.
  - 클러스터 검증 보고도 Gateway 프로필만 보낸다(`runtime_session.go:224-228`).

**판정.** v0.1에 넣지 않고 문서화된 제약으로 둔다. Ingress의 조회 전용을 풀려면 다음을 Gateway와 같은 수준으로 함께 갖춰야 한다. 별도 승인 모델과 함께 v0.3 공개 전에 정한다.

- Ingress 전환 확인(02 §7.4 Ingress 열의 성공 판정)
- N-17 선택자 복원
- 커넥터의 `ingress_controller` 증명
- Ingress 라우트 발급(R-KR1의 `INGRESS` 거부 해제)

**구현 요건(R-KR13).** 지금 상태를 유지한다. 제품 구성으로는 Ingress 프로필도, `ingress_controller` 증거도 켤 수 없다.

**시험 요건(T-KR15).**

- 제품 구성에 Ingress 프로필을 주면 커넥터는 설정 오류로 기동하지 않는다.
- 시험용 실험 구성의 Ingress 커넥터로 K 배포를 적용하면 첫 효과 단계가 쓰기 전에 `Rejected`·`E-RUN-002`다. 진단에 `ingress_controller`가 있다. Deployment·Service 쓰기와 `SHIFT` 서명은 0이다.

### 보충 4. 클러스터 검증 신선도

**사실.**

- 커넥터 세션은 한 루프에서 15초 주기 작업과 작업 실행을 차례로 한다(`session.go:172-217`). 작업을 실행하는 동안 클러스터 검증 보고는 다음 차례를 기다린다.
- Apply는 봉투 만료·임대·30초 중 이른 기한에 묶인다(`agent/executor/executor.go:100-109`). 그래서 긴 Apply 동안 서명 관측이 25초를 넘을 수 있다.
- 이 관측을 읽는 곳은 REST `verifyCluster`(`postgres/cluster_verification.go:79-122`)와 K 라우트 계획(`kubernetes_route_plan.go:20-22`·`:70-73`)뿐이다. `signer`와 worker는 읽지 않는다.
- 쓰기는 커넥터가 효과 단계마다 `applyVerified`로 다시 검증한다.
- 증거 재검사(10분 주기·15분 만료)는 세션 루프와 따로 도는 배경 작업이라 Apply에 밀리지 않는다.

**판정.** 값을 바꾸지 않고, v0.1에서는 Apply 중에 갱신하지 않는다.

- 25초는 D-029 해석 A09의 값이고 15초 주기와 맞물린다. 10분·15분은 사용자 결정 #21이다. 둘 다 그대로다.
- Apply 중 갱신은 세션에 동시 송신을 넣는 일이다. 보고 순번과 영수증 송신의 순서를 함께 맞춰야 해서 위험이 얻는 것보다 크다.
- 지금의 결과는 닫힌 쪽 실패다. 커넥터가 작업을 실행하는 동안과 그 뒤 첫 주기 보고까지, `verifyCluster`는 배포 불가이고 K 라우트 계획은 `E-RUN-002`일 수 있다. 작업이 끝나면 밀린 주기 보고가 곧바로 나간다.
- 이 거부가 운영을 실제로 막으면 실행 중 주기 보고를 후속으로 정한다. 그때는 순번 할당과 송신을 한 경로에서 직렬화한다.

**구현 요건(R-KR14).** 세션 구조와 값은 바꾸지 않는다. 시험은 고정 대기 대신 관측의 신선도를 보고 기다린다(지금의 `waitFreshClusterVerification`, `k3s_route_product_test.go:163-177`).

**시험 요건(T-KR16).**

- 커넥터가 긴 Apply를 하는 동안 관측이 25초를 넘으면 K 라우트 계획은 `E-RUN-002`다.
- Apply가 끝난 뒤 첫 주기 보고 다음에는 같은 계획이 201이다.

### 보충의 정본 반영

| 파일 | 위치 | 내용 |
|---|---|---|
| 12 | §4.4 「K Gateway 라우트」 1·3·4항 | 계획의 listener 호스트 검사 삭제, 적용 전 거부, 확인 실패 복원과 영수증 |
| 12 | §6.2 영수증 문단 | 복원을 확인한 라우트 적용은 남은 효과가 없어 `Rejected` |
| 12 | §3.1 K 세 검증 문단, 표 다음 | Ingress 조회 전용을 푸는 조건, 관측 신선도 제약 |
| 00 | D-029 보강·상태 줄·색인, B.3 | 같은 요지 |

### 보충 검증

- **인용 대조**: 위 줄 번호를 `3acfb941` 원문(`git show`·`git grep`)과 맞췄다. 구현 코드와 시험은 돌리지 않았다.
- **문서 검사**: 이 문서와 00·12의 구조 검사는 표·링크 이상 0건이다. 같은 문서들의 앵커를 GitHub 방식으로 대조했고 어긋남은 0이다. `openapi-contract.py`는 종료 코드 0, `tools/parity`는 134개 작업 통과다.
- **보존**: 동결 해시 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다. `design/`·`design-gpt/`·`research/`에 바뀐 파일이 없고 `backend/` 작업 트리는 깨끗하다. 청사진 파일(proto·벡터·DDL·OpenAPI)은 바꾸지 않았다.
