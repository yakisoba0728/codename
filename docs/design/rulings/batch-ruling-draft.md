# 일괄 설계 판정 초안 · 설계 동결 A 단계

2026-12-04 · 구현 기준 `integ/wave2-next` `2f62d9978732c94ec8a0d6e9655f47287a96d193`. K 추가 검증 `e2459817`

이 문서는 독립 검토용이다. **현행 확정**은 해당 항목의 보수적 계약을 채택하자는 권고다. 제품 구현과 정본이 서로 다른 항목은 각 항목의 권고와 변경란에서 다룬다. 구현 경로는 `backend/`, 설계 문서는 `ROOT/` 기준이다. 근거는 진행 기록, 18개 설계 메모, E 판정 인수인계, [최종 결정 로그](../00-decisions.md)다. `design/`과 `design-gpt/`는 제안의 배경으로 읽었다. 예를 들어 노드 펜싱과 제어부 단절 중 기존 서비스 유지(`design/02-architecture.md:276,687–689`, `design-gpt/02-architecture.md:181–185,322–324`)는 D-011·D-054의 보수적 해석을 뒷받침한다. 판정 기준은 `final/`의 확정 결정이다.

사용자 에스컬레이션의 **조건부**는 공개 계약·지원 범위를 줄이거나 기존 확정 결정을 번복하거나 외부 비용·공개 작업을 수반할 때를 뜻한다. 청사진과 ACL을 정본에 반영하는 일은 독립 검토와 오케스트레이터 승인 뒤에 수행한다. 청사진 핀 두 검사와 해당 커밋의 파일을 대조했다. 교차 검증에서 따로 실행한 회귀 시험은 3차 보고서에 적었다.

## 1. 롤아웃 · E 질의 6–10

### A01 · E-6 · 준비 지속 시간과 배출 시간은 어디에 저장하고 어느 범위를 지원하는가?

- **현재 구현.** 선언은 배치의 `rollout`에 둔다. Docker 읽기와 기본값은 `internal/adapters/postgres/prepare_step.go:46–95`, `internal/domain/releases/readiness.go:10–23`이다. 기본값은 둘 다 10초, Docker 배출은 1–15초다. K 배출은 승인 리비전의 배치 값을 읽으며 1–300초다. K의 준비 시간 계획 검사와 렌더 범위는 `internal/adapters/postgres/kubernetes_placement_plan.go:27–59`, `internal/adapters/postgres/kubernetes_step.go:36–48`, `internal/adapters/kubernetes/resources.go:269–302`에 있다.
- **설계 근거.** D-012·D-015, `final/02-architecture.md:558–572,1225`, `final/12-impl-blueprint.md:365–371,1515–1517`, 청사진 OpenAPI `Rollout`의 0–600초·1–300초 범위. `handoff/e-rulings/HANDOFF.md:81–91`의 15초 상한 폐지안은 미확정이다.
- **선택지.** 현재 값과 런타임별 상한 유지 / Docker 장기 배출·K 준비 시간까지 승인 계약에 결속.
- **권고안.** 배치 선언과 승인 리비전을 값의 출처로 확정하고 기본값 10초를 유지한다. 배출 시작은 새 안정 경로가 서빙 확인된 시점이다. Docker 16–300초는 현행 실행 예산의 제한으로 공개 범위 대조표에 남긴다. 지원하기로 하면 수락 기한과 효과 종료 기한을 분리하고, 유효 리스·갱신 및 롤아웃 전체 10분 예산을 함께 검증한다. 호스트 수와 시간의 곱만으로 예산 충족을 보장하기는 어렵다.
- **변경.** 02·12와 CLI 도움말에 기본값, 제한, 시작점을 등록한다. Docker의 긴 배출과 K 준비 시간은 서명된 입력·시한·관측 검증이 갖춰진 뒤 지원한다. 배치 이름이 승인 근거를 고르는 데 필요하면 열 단위 허용과 범위 시험을 등록한다.
- **사용자 에스컬레이션.** 조건부. 공개 Docker 범위를 15초로 확정해 기존 1–300초 계약을 좁히는 경우.

### A02 · E-7 · 배포·되돌리기·재시작 중 라우트 세대를 누가 올리는가?

- **현재 구현.** API 적용 거래가 라우트 세대를 올리고 `approved_docker_route_shifts`에 작업·배치·라우트·세대를 기록한다. signer는 이 승인과 서명된 이력을 대조한다. `internal/adapters/postgres/rollout_route_approval.go:12–69`, `internal/adapters/postgres/signing_step.go:72–89`, `internal/cp/bootstrap/route_shift_evidence.go`의 승인 증거.
- **설계 근거.** D-012, D-047, `final/02-architecture.md:120,558–572`, `final/12-impl-blueprint.md:725–738`. E-7 초안의 추가 승인 행 없는 안과 제품의 작은 승인 원장은 같은 권한 경계를 구현하는 두 방법이다.
- **선택지.** 현행 API 승인 원장 / 정규 계획 입력의 기준 세대만으로 독립 재계산.
- **권고안.** **현행 확정.** Operation의 라우트마다 API가 한 번 승인하고 같은 Operation 내 전환 순서는 서명된 펜스가 정한다. K의 안정 Service 선택자 전환은 HTTPRoute 세대를 올리지 않는다. 전환 전 실패로 예약 세대와 관측 세대가 다를 때 상태는 미수렴으로 남긴다.
- **변경.** 02 §6.3·12 §4.3·청사진 ACL에 승인 원장과 거래 경계를 등록한다. 다중 라우트를 열 때는 예약 충돌과 하나라도 실패한 거래의 전량 롤백을 검증한다.
- **사용자 에스컬레이션.** 없음.

### A03 · E-8 · Docker 배출과 퇴역에는 어떤 종결 영수증이 필요한가?

- **현재 구현.** signer가 앞선 전환 및 새 준비 근거를 확인한 뒤 이전 인스턴스의 `RetireRevision`을 승인한다. 노드에서 신규 연결을 끊고 제한된 기존 연결 배출과 제거를 한 작업으로 수행한다. `internal/cp/bootstrap/restart_evidence.go:133–158`, `internal/cp/bootstrap/product_rollout.go:103–123`의 퇴역 발급 경로, `internal/agent/executor/executor.go:90–133`의 효과·종결 처리.
- **설계 근거.** D-011·D-012·D-055, `final/02-architecture.md:558–572`, `final/12-impl-blueprint.md:1444–1447,1555–1562`, `final/01-prd.md:731–732`.
- **선택지.** 서명된 단일 `RetireRevision` 종결 / 배출 승인과 제거 승인을 별도 작업으로 분리.
- **권고안.** **현행 확정.** 검증된 `Completed` 한 건을 성공 근거로 삼는다. 확정 실패 뒤 후속 호스트는 진행하지 않고 `ResultUnknown`은 보류한다. 어떤 연결이 끊겼는지는 별도 증거가 필요하므로 영수증 하나로 연결 중단 수치까지 증명했다고 표시하지 않는다.
- **변경.** 12와 수명 주기 시험에 안전한 완료·실패·불명 분기 명시. F-DEP-002의 중단 연결 기록은 강제 종료를 표현할 안전한 집계와 관측 주체를 정한 뒤 연결한다.
- **사용자 에스컬레이션.** 없음.

### A04 · E-9 · 지속 준비의 연속성은 어떤 시계와 표본으로 증명하는가?

- **현재 구현.** worker와 signer가 서명된 후보·작업 digest·업링크·리비전·이미지·세대·재시작 순번을 대조하며 표본 간격과 신선도는 각각 8초, 추가 판정 예산은 2분이다. 활성 구간은 노드 `ObservedAt`으로 계산한다. `internal/cp/bootstrap/rollout_readiness.go:15–47`, `internal/adapters/postgres/rollout_workload_evidence.go:154–201`, `internal/transport/agentwire/workload_evidence.go:22–61`.
- **설계 근거.** D-012, `final/02-architecture.md:558–561`, `final/12-impl-blueprint.md:725–738,1438`, `final/06-quality-release.md:176–181`. 허용 시계 편차와 8초 신선도는 별개의 기준이다.
- **선택지.** 현재 노드 시각 그대로 사용 / 검증된 세션 시각 보정과 서명된 연속성 대조 / 신뢰된 CP 수신 기록과 노드 증거 결속.
- **권고안.** 현행 서명 증거·동일 업링크·표본 간격을 유지한다. 신선도는 검증된 세션 시각 보정 또는 worker가 쓸 수 없는 접수 근거로 확정한다. 표본 사이의 재시작으로 준비 시간이 이어지지 않도록 서명된 재시작 카운터 또는 인스턴스 동일성도 함께 단언한다. 수신 시각만으로 예전 표본을 새 표본처럼 평가할 수 없어야 한다.
- **변경.** 적용 가능한 시계 보정의 근거부터 확인하고 단일 규칙을 두 판정 경로에 적용한다. 시계 편차·표본 유실·재시작 사이의 준비 초기화 시험과 12의 수치를 갱신한다.
- **사용자 에스컬레이션.** 없음. Agent v1 필드 추가가 필요하면 B.13 동결 절차를 거친다.

### A05 · E-10 · 한 배치의 여러 라우트와 터널·외부 경로의 Shift는 어디까지 지원하는가?

- **현재 구현.** 배치당 한 개 `edge/single`만 제품 전환 대상으로 받고, 겹치는 배치·터널·수동 라우팅·에지 없는 그룹은 배포 계획에서 거부한다. 포트는 정규 서비스·포트 이름으로 찾는다. `internal/adapters/postgres/rollout_route_approval.go:12–47`, `internal/adapters/postgres/deploy.go:151–185`, `db/queries/route_plans.sql:8–17`.
- **설계 근거.** D-012·D-014·D-047, `final/02-architecture.md:558–572,696–703,755–756`, `final/01-prd.md:824–829,1183`, `final/06-quality-release.md:176–181`.
- **선택지.** 단일 에지만 지원 범위로 동결 / 다중 에지와 활성 터널의 기존 Traefik 백엔드 변경을 단계별로 구현 / `external`까지 같은 흐름으로 승인.
- **권고안.** 구현 전까지 현재 게이트의 닫힌 실패를 유지한다. 다중 에지·터널의 승인된 전환은 라우트 ID 순서로 단계와 영수증을 나누고, 모든 공개 경로 확인 전까지 이전 인스턴스를 보존한다. 부분 실패는 확인된 라우트만 역순 보상하고 결과가 불명확하면 양쪽을 유지하며 보류한다. 터널은 이미 결속된 경로의 백엔드만 바꾼다. 외부 관리자의 증거 계약은 별도 판정에 둔다.
- **변경.** 단계 사슬과 보상 승인, 다중 라우트·터널 종단 검증, 지원하지 않는 경로의 OpenAPI 설명 및 출시표를 일치시킨다. 서비스·HTTP 포트 이름 결속은 **현행 확정**한다.
- **사용자 에스컬레이션.** 조건부. v0.1에 공표한 범위를 영구 축소하거나 외부 서비스 계약·비용이 생기는 경우.

### A06 · 에지 서버 없는 그룹이 고른 edge 라우트를 어느 단계에서 거부하는가?

- **현재 구현.** `reviewRouteSet`이 구성을 받고 뒤의 배포 계획이 `E-RUN-002`로 거부한다. E2E 시드는 D-014에 맞는 에지 서버를 넣었다. `internal/adapters/postgres/route_plans.go:130–168`, `internal/adapters/postgres/rollout_route_approval.go:17–45`, `handoff/design-notes/e2e-runtime-harness.md:102–112`.
- **설계 근거.** D-014(`final/00-decisions.md:665–671`)의 그룹당 에지 역할 서버 1대, D-012의 배포 전환 안전성.
- **선택지.** 미결 라우트를 먼저 저장 / 계획에서 필요한 결속을 필수로 확인.
- **권고안.** 라우트 계획에서 거부한다. 적용 거래에서도 결속을 다시 확인하고, 오래된 상태는 기존 계획 충돌 계약으로 처리한다.
- **변경.** API 계획·적용 및 다른 조직 자원 비노출 시험, 오류 카드와 라우트 설치 순서를 정리한다. 기존 배포 쪽 거부를 유지한다.
- **사용자 에스컬레이션.** 없음.

### A07 · Docker의 초기 슬롯과 재시작 능력에 어떤 근거를 쓰는가? (0103·0126)

- **현재 구현.** API의 배치 승인과 현재 세대·리스에 한정해 적격 슬롯을 예약한다. 관측이 없으면 `capacity-unverified`다. 0103은 API에 Docker 능력·쓰기 리스 및 신원 결속 열, 0126은 K 재시작 능력 열을 읽게 한다. `internal/adapters/postgres/rollout_reservations.go:125–146`, `db/queries/restart.sql:63–93`, `db/migrations/0103_docker_restart_capability.sql:2–3`, `db/migrations/0126_enrolled_restart_capability.sql:2–4`, `internal/adapters/postgres/kubernetes_step.go:67–81`.
- **설계 근거.** D-012·D-054·D-059, `final/02-architecture.md:539–554,562`, `final/12-impl-blueprint.md:1231–1238,1560–1562`.
- **선택지.** 현재의 투영 열 단위 읽기 / 좁은 조회 함수로 같은 판정만 반환 / 정적 대상 능력 사용.
- **권고안.** **현행 확정.** API 열 읽기를 승인된 현재 세션의 선행 판단에만 쓰고 signer가 발급 때 독립 확인한다. 노드 미관측을 새 배치 용량으로 해석하지 않는다. 다중 복제·볼륨·미지원 제약은 제품 경로를 추가한 뒤 연다.
- **변경.** 02·12 및 청사진 권한 등록부에 열과 독립 재판정 경계를 명시한다. 만료·이전 세대·미승인 대상의 거부 단언을 유지한다.
- **사용자 에스컬레이션.** 없음.

## 2. Kubernetes · 승인, 증거, 격리

### A08 · K 리소스 세대는 새 Release마다 오르는가?

- **현재 구현.** 봉투와 signer의 검증이 `applications.generation`에 묶여 같은 앱 스펙의 새 Release는 펜스만 증가할 수 있다. `internal/cp/bootstrap/product_rollout_kubernetes.go:116–123`, `internal/adapters/postgres/kubernetes_step.go:214–224`, `internal/adapters/postgres/signing_kubernetes.go:100–107`.
- **설계 근거.** D-054 재적용 해석(`final/00-decisions.md:2996–3005`)은 같은 리비전의 새 Release에서 자원 세대와 펜스 모두 증가하며 생성 객체의 표식은 유지한다고 명시한다.
- **선택지.** 현재 앱 스펙 세대를 자원 세대로 사용 / 앱 세대와 별도로 승인 거래가 Release별 적용 세대를 확정.
- **권고안.** 결정 로그대로 구현을 맞춘다. 앱 세대는 승인 입력의 신선도, 적용 세대는 해당 리소스의 새 Release 순서를 나타내며 재전송에서 재사용한다. 같은 리비전·템플릿은 기존 객체를 보존한다.
- **변경.** 승인 원장과 동일 거래의 세대 배정, worker·signer 대조, 이전 DB 행 호환, 노드 저널/관측과 CT-LC-02 확인. 새 표나 열이 필요하면 ACL과 이관을 등록한다.
- **사용자 에스컬레이션.** 없음. 펜스만으로 충분하다고 확정 결정을 바꾸는 안은 대상이다.

### A09 · K Verify의 제어부 근거는 별도 서명 단계인가?

- **현재 구현.** REST `verifyCluster`는 0133이 결속한 Gateway·listener·환경과 현재 리스 및 signer가 기록한 25초 이내의 커넥터 관측을 읽는다. 롤아웃의 단계명 `Verify`는 별도 노드 작업을 발행하지 않는다. `db/migrations/0133_connector_gateway_binding.sql:7–32`, `internal/cp/bootstrap/connector_verification.go:81–110`, `internal/adapters/postgres/cluster_verification.go:50–93`, `internal/cp/bootstrap/product_rollout_kubernetes.go:23–35,63–81`.
- **설계 근거.** D-015·D-029(특히 `final/00-decisions.md:1337–1344`), `final/12-impl-blueprint.md:344–371,720–738`. 운영자 사전 검증, 롤아웃 후보 준비, 전환 뒤 서빙 검증은 목적이 각각 다르다.
- **선택지.** 현재의 노드 서명 관측과 PREPARE 종결 기반 판단 / 명시적 CP 검증 증거와 단계 결속 / 새 Verify 작업 추가.
- **권고안.** REST의 0133 승인 결속은 **현행 확정**한다. 롤아웃 SHIFT에는 signer가 검증한 PREPARE 성공과 미결 전환 차단을 유지한다. CP가 세션의 사전 검증까지 요구한다면 현재 승인·리스·시각과 결속된 signer 기록을 재사용한다. 공개 서빙을 별도로 입증해야 하는 단계는 전환 작업의 커넥터 서명 증거와 실제 상태로 대조한다. 새 서명 작업은 기존 증거로 목적을 만족할 수 없을 때만 검토한다.
- **변경.** 02·12에 세 검증의 증거·기한·차단 주체를 명시한다. 다중 환경과 Ingress는 별도 승인 모델이 생길 때까지 조회 전용으로 두고, 오래된 바인딩은 승인 계획에서 유일하게 복원되는 경우만 읽는다.
- **사용자 에스컬레이션.** 없음. 공개 K 프로필 확대는 별도 출시 판단이다.

### A10 · RestoreSelector는 언제 독립적으로 발급할 수 있는가?

- **현재 구현.** 진행기는 `RestoreSelector`를 가진다. 출시 K 어댑터는 이 단계에 동작을 결선하지 않았다. 노드 내부의 전환 실패 복원은 별도 경로다. `internal/domain/releases/progress.go:96–115`, `internal/cp/bootstrap/product_rollout_kubernetes.go:63–81`, `internal/adapters/kubernetes/rollout.go:44–104`.
- **설계 근거.** D-015·D-054·D-055의 선택자 복원, 미결 전환 보류, 서명 근거 원칙. `final/00-decisions.md:703–711,754–780`, `final/12-impl-blueprint.md:365–371`.
- **선택지.** 노드 내부 복원과 수동 해결만 유지 / 별도 후속 SHIFT로 승인된 복원까지 발급.
- **권고안.** 후속 SHIFT를 쓰는 안을 채택한다. 같은 작업의 확인된 적용 효과와 이전 리비전, 현재 선택자, 더 높은 펜스, 승인 근거를 결속한다. 원래 전환이 미결이면 보류한다.
- **변경.** worker 승인 단계·signer 재검증·노드 선택자 대조를 결선한다. 성공, 이미 복원, 다른 선택자, 미결·실행 실패의 회귀 및 12 단계표가 필요하다.
- **사용자 에스컬레이션.** 없음.

### A11 · K 근거 없음에 쓰는 ResourceObservation은 어떻게 최신임을 확인하는가? (E-2·14, r3 N-1·2·3, k3s N-1·2·9)

- **현재 구현.** worker가 자원별 최신 서명 보고 한 행을 보존하고, `observation_seq`는 행의 식별 순번이다. 관측은 저널의 마지막 성공 리소스에서 시작하며, 정상 접수는 현재 신원·세션·인증서·펜스를 확인하고 체크포인트 카운터 선행 확정은 요구하지 않는다. signer는 최대 8개 후보의 노드 서명·서비스·세션·순번·2분 신선도·승인 세대 상한을 확인한다. `internal/adapters/postgres/resource_observation.go:16–49`, `internal/agent/bootstrap/reports.go:35–78`, `internal/cp/bootstrap/kubernetes_evidence.go:257–373`. `49673eb6`은 signer가 Ack한 저널 카운터를 하한으로 사용하므로 Ack 이전 관측은 거부한다. 같은 카운터의 최신 관측과 이전 신원의 실패·미결 시도 구분은 남아 있다.
- **설계 근거.** D-015 E-2·14(`final/00-decisions.md:754–782`), D-054 관측, D-059, `final/12-impl-blueprint.md:720–738,1444`. B3-01·B3-02와 B3-04는 재검증 보고서에 기록했다.
- **선택지.** worker의 자원 스냅샷에서 서명 후보만 재검증 / 그 경로를 유지하면서 signer가 접수한 최신 증거를 독립 결속 / 별도 전체 관측 이력을 보존.
- **권고안.** worker 스냅샷의 한 행 보존, 저널이 빈 신원의 관측 부재 시 `E-RUN-002`, 관측 수신에서의 카운터 선행 조건 미적용은 **현행 확정**한다. signer의 최신 근거는 별도로 결속한다. 미결 SHIFT는 verified terminal 증거가 나올 때까지 `Held(result-unknown)`으로 유지하고, 관측만으로 보류를 해제하지 않는다.
- **변경.** 서명 검증된 현재 세션·Service 기준의 최신 관측 근거를 signer 쪽에 보관한다. 이전/위조/분실된 종결, 최신 관측 부재·세션 교체 관측을 단언한다. 새 저장소가 필요하면 최소 열과 세션 교체·보존 정책을 등록한다.
- **사용자 에스컬레이션.** 없음. 무증거 재결속 허용은 확정 결정 번복에 해당한다.

### A12 · Docker·에지도 resource_observations에 넣는가? (r3 N-4)

- **현재 구현.** K 커넥터만 `resource_observations`에 쓴다. Docker의 후보 준비 근거는 전용 `rollout_workload_evidence`, 에지 작업은 에지 전용 보고와 영수증 경로가 처리한다. `internal/adapters/postgres/resource_observation.go:16–33,53–84`, `internal/adapters/postgres/rollout_workload_evidence.go:154–201`, `internal/cp/bootstrap/edge_reports.go:22`.
- **설계 근거.** `final/02-architecture.md:1376`의 일반 설명, `final/12-impl-blueprint.md:725–738,1444`의 역할별 증거와 D-059 최소 권한.
- **선택지.** 현재 역할별 저장 / 공통 관측 원장으로 통합.
- **권고안.** **현행 확정.** 같은 요청을 두 표에 중복 쓰지 않는다. 새 공통 소비자가 생기면 필요한 계약을 먼저 정한다.
- **변경.** 02·12의 일반 설명에 역할별 제품 투영을 명시한다. 공통화를 검토할 때 역할·조직 범위, 보존, 권한부터 비교한다.
- **사용자 에스컬레이션.** 없음.

### A13 · K hello의 journal_schema_version과 후보 펜스는 무엇을 뜻하는가? (k3s N-3·4)

- **현재 구현.** hello는 로컬 SQLite 이관 번호와 독립인 협상 형식 세대를 사용한다. 뒤 단계 SHIFT는 같은 소유 범위의 PREPARE 후보를 받아도 더 높은 세대·펜스 후보는 거부한다. `internal/agent/bootstrap/runtime_session.go`의 hello 생성, `internal/workcodec/compat.go:26–39`, `internal/adapters/kubernetes/rollout.go`의 `waitCandidate`.
- **설계 근거.** D-054(`final/00-decisions.md:2977–2979,2996–3005`)과 D-015(`:703–711`).
- **선택지.** 형식 세대와 생성 객체의 불변 펜스 유지 / SQLite 번호를 협상에 노출하고 단계들의 펜스를 동일하게 함.
- **권고안.** **현행 확정.** 가산 로컬 이관은 와이어 형식을 올리지 않는다. 별도 단계마다 펜스를 올리고 현재 봉투 이하의 승인 후보를 대조한다.
- **변경.** 02·12의 호환성·표식 문구를 보강하고 정상 협상, 높은 펜스 후보 거부, 재시작 없이 수렴하는 시험을 유지한다.
- **사용자 에스컬레이션.** 없음.

### A14 · 임의 제3 네임스페이스의 제한 RBAC를 무엇으로 증명하는가? (B1-03, k3s N-5)

- **현재 구현.** `0f1be102`는 Gateway 이름별 부여와 환경·Gateway·네 시스템 네임스페이스를 검토한다. 임의 제3 네임스페이스와 일부 검사 범위 밖 권한은 확인할 수 없다. 전역 namespace `list`는 부여하지 않는다. `9ccae7cb`가 제한된 범위와 운영 전제를 문서화했다(`deploy/helm/kubernetes/README.md:3–5`). `internal/adapters/kubernetes/rbac.go:32–69,75–89,109–147,167–185`, `deploy/helm/kubernetes/connector/templates/access.yaml:60–69,86–105`, B3-03.
- **설계 근거.** D-029 2·3항과 `final/02-architecture.md:582–585`는 환경 밖 쓰기를 허용하지 않으며 클러스터 범위 읽기를 한정한다.
- **선택지.** 알려진 범위 확인을 전역 확인으로 인정 / 최소 권한의 운영자 검증 증거를 별도 공급 / namespace `list`를 명시적으로 예외 승인하고 열거 범위를 확인.
- **권고안.** Gateway 이름 제한은 **현행 확정**한다. 전역 제한이 확인되지 않은 상태에는 조회 전용을 유지한다. 전역 namespace `list`는 기본 부여하지 않는다. 운영 권한으로 검증한 짧은 수명의 증거를 승인 클러스터·ServiceAccount·정책 상태에 결속하는 안을 먼저 검토한다. 열거만으로 모든 인가 방식이나 동시 변경을 증명할 수 있는지 별도로 검증한다.
- **변경.** 확인 범위를 진단에 표시한다. 전체 범위 증거 경로를 정하고 제3 네임스페이스의 이름 제한 권한, 만료, 다른 대상 증거를 거부하는 시험을 추가한다. 권한 예외를 택하면 차트·02·03·12를 함께 변경한다.
- **사용자 에스컬레이션.** 조건부. 확정 D-029의 클러스터 범위 권한 확대 또는 조회 전용 원칙 완화.

### A15 · 저장 암호화 증거는 어디서 제출하는가? (E-17)

- **현재 구현.** 제품 커넥터의 자체 검사에 저장 암호화 공급원이 없다. 구성에서 증거를 주는 시험 경로와 암호화된 일회용 k3s 프로필은 있다. `internal/adapters/kubernetes/evidence.go:29–41,63–73,111–121`, `test/integration/kubernetes/run.sh:70–75,164–177`, `handoff/r3-cluster-evidence/scope.md:66–70`.
- **설계 근거.** D-029 5항, `final/02-architecture.md:597`, `final/03-security.md:529–532`, `final/06-quality-release.md:260`. 운영자가 제시한 클러스터 ID·관측 시각·설정·실증 결과는 30일 또는 설정 변경까지 유효하다.
- **선택지.** 환경 네임스페이스의 운영자 주석과 control-plane 설정 해시 / CP API로 별도 접수·서명 / 정적 플래그.
- **권고안.** 운영자만 변경 가능한 환경 주석과 이미 허용된 노드 읽기의 k3s 설정 해시를 대조한다. 필수 근거가 없거나, 오래됐거나, 설정·클러스터와 불일치하면 조회 전용이다. 해시를 증명하지 못하는 배포판에는 현재 성공을 부여하지 않는다.
- **변경.** 주석 이름·형식·승인 클러스터 결속, 설정 불일치와 만료 진단을 02·03·설치 문서에 등록한다. 제품 커넥터의 검증과 암호화된 일회용 k3s에서의 최초 배포, 누락·만료·설정 변경의 쓰기 거부를 묶는다.
- **사용자 에스컬레이션.** 없음. 유료 외부 증명 서비스나 새 공개 API를 채택하면 별도 결정이다.

### A16 · K 검증에서 CNI·cert-manager·PSA와 증거 재검증을 어떻게 구분하는가? (N-6·7·8, r3 E-1·3·4·5)

- **현재 구현.** 스냅샷에는 cert-manager API discovery와 PSA 라벨 확인이 있다. 실 CNI 탐침과 회차 시작 기준 정리는 N-7·8에 후속 작업으로 기록되어 있으며 기준 커밋의 `proveEvidence`에는 결선되지 않았다. `internal/adapters/kubernetes/evidence.go:65–108`, `internal/adapters/kubernetes/capabilities.go:62–68`, `handoff/design-notes/r4-product-4-k3s-build.md:67–112`.
- **설계 근거.** D-029 1·3·6항, D-064, `final/03-security.md:525–544`, `final/02-architecture.md:581–597`. 운영자가 정책을 설치하고 커넥터가 실효성을 검사한다.
- **선택지.** 객체 존재·라벨만 확인 / 데이터 경로 탐침과 운영자 증거를 항목별로 분리 / 커넥터 권한을 넓혀 인증서나 정책을 직접 관리.
- **권고안.** digest 고정 탐침의 허용·차단 경로와 정리를 확인하고 NetworkPolicy 쓰기 권한은 주지 않는다. cert-manager discovery는 설치 여부로만 쓰고 서빙·갱신 준비는 승인 listener 및 운영자 증거로 구분한다. PSA 라벨과 VAP/실제 집행 증거를 구분한다. Ingress는 지원 판정 전 조회 전용이다. 회차 시작부터 10분마다 재검증, 15분 만료, 실패 뒤 첫 재시도 1분과 10분 상한의 지수 지연을 권고한다.
- **변경.** 차트·실행기·운영 문서와 실패 시 조회 전용을 묶어 반영한다. 회차 겹침·만료와 동일한 서버의 허용/차단 탐침을 시험하고, cert-manager 인증서 상태 읽기 권한이 필요하면 승인된 객체 하나로 별도 검토한다.
- **사용자 에스컬레이션.** 조건부. D-029 권한을 넓히거나 지원하지 않는 프로필을 공개하는 경우.

### A17 · K 필수 스케줄링 라벨은 어떻게 노드까지 결속하는가? (B2-01)

- **현재 구현.** 계획은 배치 제약을 읽고 프로토에는 `KubernetesRevision.required_node_labels`가 있다. 노드 렌더러도 필드를 `nodeSelector`로 옮긴다. 기준 커밋의 제품 worker 제안과 signer의 재계산은 해당 라벨을 채우지 않는다. `internal/adapters/postgres/kubernetes_placement_plan.go:27–59`, `api/proto/codename/agent/v1/work.proto:134–140`, `internal/cp/bootstrap/kubernetes_evidence.go:77–87`, `internal/cp/bootstrap/product_rollout_kubernetes.go:97–119`, `internal/adapters/kubernetes/resources.go:269–299`.
- **설계 근거.** D-012의 K 노드별 판정, D-015, `final/12-impl-blueprint.md:353–371`; B2-01.
- **선택지.** 적격성 표시만 제공 / 승인 입력에서 라벨 제약까지 정규 서명하여 실행.
- **권고안.** 승인 라벨을 worker 제안과 signer 독립 재계산에 결속하고, 노드가 실제 Pod `nodeSelector`에 집행하도록 한다. 미지원 제약은 계획에서 거부한다.
- **변경.** 제품 경로에 기존 proto를 연결하고 라벨 변조·누락 서명 거부와 적격/부적격 노드가 공존할 때의 Pod 배치를 검증한다. B2-01 수정 SHA가 오면 별도 검토로 확정한다.
- **사용자 에스컬레이션.** 없음.

## 3. 노드 신원, 설치 및 복구

### A18 · E-16 · 등록 명령의 토큰 입력, 종료 코드, 재시도 계약은 무엇인가?

- **현재 구현.** `codename-agent enroll [--bootstrap-config FILE]`은 토큰을 표준 입력으로 읽고 `CODENAME_AGENT_SESSION_CONFIG`의 세션 파일과 원자적 등록 상태를 사용한다. 성공 0, 실패 2이며 등록 ID·승인 대기·지문은 표시한다. 10초 재시도, 포트 7444의 주소당 분당 12회 게이트가 있다. `internal/agent/bootstrap/enroll.go:32–89,224–240,309–339,367–409`, `internal/cp/bootstrap/gateway.go:148–171`, `internal/cp/gateway/enrollment.go:25–52`. 앞선 인수인계의 인자 없음은 선택 템플릿 옵션이 추가되기 전 동작이다.
- **설계 근거.** D-028·D-069, `final/01-prd.md` F-SRV-001·002, `final/12-impl-blueprint.md` §6.1, `final/05-ux.md`의 CLI 흐름, `final/08-naming.md`의 명명 규칙.
- **선택지.** 현행 등록 명령 / `--token`·환경 변수 / 등록 대행 별도 API.
- **권고안.** **현행 확정.** 토큰은 표준 입력만 받고 재개는 기존 요청·키와 결속한다. `--bootstrap-config`는 비밀이 없는 사전 구성 파일만 받는다. 출력에 토큰·개인 키를 포함하지 않는다. 사용자 흐름을 고정하되 자유형 상태 문구를 파싱 계약으로 정하지 않는다.
- **변경.** 05·08·12와 설치 예제에 옵션·출력 의미·0/2·10초/12회 정책을 명시한다. E2E의 대상 찾기는 `listTarget`의 `serverRef`를 쓰고 승인 의도는 A19를 따른다.
- **사용자 에스컬레이션.** 없음.

### A19 · approveEnrollment의 requestDigest는 무엇을 덮는가? (D4)

- **현재 구현.** `approveEnrollment/v1` 정규 의도는 등록·조직 ID, 운영자가 확인한 CSR 지문, 선택한 격리 사건을 결속한다. 사건 없음은 영값이다. API와 signer가 같은 함수로 독립 계산하고 일반 REST 본문 다이제스트는 멱등성에 쓴다. `internal/domain/trust/registration.go:84–101`, `internal/adapters/postgres/enrollment.go:100–167`, `internal/adapters/postgres/agent_registration.go:176–210`.
- **설계 근거.** D-028·D-054·D-069, `final/12-impl-blueprint.md:725–727,953–955,1068`, `handoff/design-notes/fix-enrollment-approval-digest.md`.
- **선택지.** 현행 행동별 의도 / 일반 요청 본문 또는 계획 다이제스트로 통일.
- **권고안.** **현행 확정.** 청사진에는 지문·사건·경로 ID 결속과 본문 멱등성의 용도를 각각 적는다. CLI는 사람이 확인한 지문으로 같은 의도를 계산할 수 있어야 한다.
- **변경.** 청사진 `MFAChallengeInput.requestDigest` 문구와 05·12를 보강한다. 운영자 CLI 자동 step-up이 연결되지 않은 경로는 구현하고 독립 계산/다른 지문·사건 거부를 시험한다.
- **사용자 에스컬레이션.** 없음.

### A20 · D5에서 signer가 어떤 등록 요청을 쓸 수 있고 rotate 승인은 누가 만드는가?

- **현재 구현.** 기준 통합선에는 인증서/봉인 키의 승인 조회가 있으며 rotate는 `approveApproval`, return은 `approveEnrollment` 증거를 요구한다. 제품 rotate 승인 행 생성 경로와 D5 0129–0131은 기준 커밋에서 확인되지 않았다. D5 메모의 제안은 signer가 13열로 만료 복귀 Pending 요청만 INSERT하고 그 요청의 만료 폐기만 허용한다. `internal/adapters/postgres/agent_replacement.go:39–68`의 승인 조회, `internal/cp/bootstrap/agent_enrollment.go:107–134`, `db/migrations/0001_init.sql:2212–2223`, `handoff/design-notes/fix-enrollment-replacement-approval.md:11–64`.
- **설계 근거.** D-028·D-054·D-059·D-069, `final/02-architecture.md:1378`. API의 동작별 MFA 승인과 signer의 증명 검증·발급을 분리한다.
- **선택지.** 제한된 RETURN 요청만 signer에 허용 / API가 원격 복귀 요청을 별도 접수 / 일반 등록·회전까지 signer가 쓰게 함.
- **권고안.** 제안된 RETURN 경계만 채택한다. 증명 검증 뒤 Pending·대상/역할/세대 일치·에이전트당 살아 있는 요청 1개·24시간을 강제하고 발급은 API 승인과 MFA 재계산 뒤에만 한다. 회전은 별도의 제품 승인 일정과 계약을 두고 현재 닫힌 상태를 유지한다. 격리 해제는 승인된 사건과 결속한다.
- **변경.** D5 SHA에서 열 단위 권한, INSERT 정책, 만료 폐기, 일회 폐기 트리거, 24시간, 승인·보유키·사건 FK를 교차 검증한 뒤 청사진 ACL과 02·12에 반영한다. rotate의 출시 요구가 확인되면 기존 인가 경계 안에서 별도 REST 계획을 설계한다.
- **사용자 에스컬레이션.** 조건부. signer에 추가 승인 권한을 주거나 공개 rotate 출시 범위를 결정하는 경우.

### A21 · k3s 커넥터는 어느 단위로 등록하고 상태를 보존하는가? (0132)

- **현재 구현.** API 계획과 기존 노드 토큰·CSR 승인 사슬을 사용한다. 대상당 승인·미폐기 커넥터 한 개를 부분 유일 색인으로 제한한다. 차트의 선택적 초기화 컨테이너가 토큰을 표준 입력으로 전달하고 인증서·키·저널을 보존한다. `internal/adapters/postgres/enrollment_token.go:58–90`, `db/migrations/0132_unique_cluster_connector.sql:2–4`, `deploy/helm/kubernetes/connector/templates/agent.yaml`의 초기화·볼륨 선언.
- **설계 근거.** D-028·D-029·D-069, `final/02-architecture.md:438–454`, `final/12-impl-blueprint.md:1902–1911`.
- **선택지.** 승인 대상당 단일 신원 / 여러 커넥터 또는 여러 환경을 한 프로세스로 공유.
- **권고안.** **현행 확정.** 정식 등록 경로와 단일 신원을 유지하고 재기동은 기존 상태로 복원한다. 첫 배포 검증은 출시 바이너리·암호화된 일회용 k3s에서 A14–A16의 증거가 결선된 뒤 켠다.
- **변경.** 02·12에 직렬화와 0132 불변식을 등록한다. 교체·중복 승인·보존 파일 손실·격리 거부의 회귀를 유지한다.
- **사용자 에스컬레이션.** 없음.

### A22 · D3·D6에서 어떤 설치 명령과 역할 구성, goose 경로를 쓰는가?

- **현재 구현.** worker는 역할 JSON으로 설치·DB·실행 주체를 구성하고 기능별 IPC 설정으로 한 프로세스에서 작업군을 조립한다. 설치는 `install database` 뒤 `init --access`, 중단된 토큰 파일 생성은 첫 관리자 전 `init --resume`으로 복구한다. goose 기본 경로는 `/usr/local/libexec/codename/goose`, 절대 경로를 받아 실행 정책을 확인한다. 역할별 DSN은 `0600`, 게시 디렉터리는 root 소유 `0755`다. `internal/cp/bootstrap/bootstrap.go:66–104`, `internal/cp/bootstrap/install_database.go:27–96,118–154`, `internal/cp/bootstrap/install_bootstrap.go:43–106,146–200,228–279`, `internal/cp/local/upgrade/migrate.go:38–64`.
- **설계 근거.** D-010·D-058·D-059, `final/02-architecture.md:366,1323,1680–1681`, `final/05-ux.md:755–776`, `final/12-impl-blueprint.md:755,789–790,1623`. `design/02-architecture.md:25`와 `design-gpt/02-architecture.md:19`는 DB 트랜잭션·큐의 배경이다.
- **선택지.** 현재의 구성·초기화 분리 / worker를 두 프로세스로 분리 / PATH에서 goose 임의 탐색·부트스트랩과 합침.
- **권고안.** **현행 확정.** 역할별 비밀 파일과 root 소유 디렉터리, 고정·승인된 goose 실행 경로, API 쓰기 초기화와 DB 준비 분리를 유지한다. 이미 적용된 이관보다 낮은 새 번호를 추가해 실행 정책을 우회하지 않는다.
- **변경.** 설치·복구·E2E 문서에 경로와 모드, 재개 한계, 승인 실행 정책을 통일한다. 설치 자격·신뢰·토큰·스키마는 출시 명령으로 만들고 조직 생성이 없는 두 번째 테스트 조직만 픽스처를 허용한다(A34).
- **사용자 에스컬레이션.** 없음.

### A23 · E-5 E1–E3 · 복구 DB 로그인 교체에서 잠금과 잔류 연결을 어떻게 처리하는가?

- **현재 구현.** 두 번째 연결이 로그인 교체를 막는 이전 로그인 세션만 종료한다. 다른 주체가 막으면 실패한다. `NOLOGIN` 커밋 후 남은 연결을 끝내고 새 역할로 교체한다. prepared transaction의 정책은 따로 없다. `internal/adapters/postgres/database_logins.go:132–204,208–251,305–365`, `PROGRESS.md:3528–3534`.
- **설계 근거.** `final/03-security.md` §6.4 ①, `final/12-impl-blueprint.md` §8.3, D-059. 복구는 승인·잠금·격리·일곱 역할 교체와 재시도가 결속되어야 한다.
- **선택지.** E1 승인 전 차단 세션 종료 유지 또는 사전 승인 선행 확인 / E2 대상 DB prepared transaction 부재 확인 또는 운영자가 명시적으로 정리 / E3 재실행 유지 또는 해당 인증 경합을 별도 DB 기능으로 자동 종결.
- **권고안.** E1은 복구 권한·설치·복구 상태를 선행 확인하고, 그래도 잠금을 가로막는 이전 로그인 연결만 종료한 뒤 승인과 변경을 같은 거래에서 다시 확인한다. E2는 prepared transaction이 없음을 사전 확인하고, 있다면 DBA의 명시적 해결을 요구한다. 자동 롤백은 하지 않는다. E3은 `NOLOGIN` 이후 재검사·안전한 재시도를 **현행 확정**한다.
- **변경.** 사전 승인 확인 지점, prepared transaction 사전 점검과 진단, 해당 연결과 무관한 세션의 보호를 제품 시험 및 복구 런북에 기록한다.
- **사용자 에스컬레이션.** 조건부. 운영자가 만든 prepared transaction의 자동 롤백이나 관리형 DB 지원 계약을 확정하는 경우.

### A24 · bootstrap_tokens.revoked_at도 최초 폐기만 허용하는가? (E-5, RDBV-016)

- **현재 구현.** 애플리케이션 SQL은 `revoked_at IS NULL`을 대조한다. 기본 권한은 API와 복구 역할의 테이블 UPDATE이며 DB의 일회 정책은 별도로 확인되지 않았다. `db/queries/identity.sql:68–81`, `db/migrations/0001_init.sql:2100–2101`, `review/impl/recovery-db-verify-fable.md:196–212`.
- **설계 근거.** D-059·B.6.12 146행의 복구 역할이 갱신하는 폐기 열과 `final/03-security.md` §6.4.
- **선택지.** 애플리케이션의 조건부 SQL 유지 / DB에서 최초 갱신을 강제.
- **권고안.** 포함한다. 최초 `NULL → 시각`만 허용하고 이후 덮어쓰기와 되돌리기를 거부한다. 정상 소비 열의 갱신은 보존한다.
- **변경.** 공개된 이관을 고치지 않고 새 이관, 역할별 부정 시험 및 신규 설치·왕복 정본을 갱신한다.
- **사용자 에스컬레이션.** 없음.

## 4. 공급, signer 최소 권한, 에지

### A25 · signer가 worker의 operation_steps를 어디까지 읽는가? (RunBuild 0127·H14)

- **현재 구현.** API가 승인 소스를 `change_plans.runbuild_source`에 보존한다. 0127은 이 열과 `base_generation` 읽기만 추가하며 표시용 `sanitized_diff`를 주지 않는다. worker가 쓰는 `operation_steps`와 의도·리스·펜스는 제안 일치 및 진행 잠금에 사용한다. 수락·종결 사실은 signer 자신의 봉투와 노드 서명을 다시 확인한다. `db/migrations/0127_runbuild_authority.sql:3–24`, `internal/adapters/postgres/signing_runbuild.go:40–65,151–184`, `final/blueprint/verification/db-boundaries.sql:355`.
- **설계 근거.** D-010 8항·D-059, `final/12-impl-blueprint.md:720–738`. worker 작성 값은 권위 있는 승인·완료를 만들어서는 안 된다.
- **선택지.** 현행 제안·리스 대조 / worker 단계 결과를 승인으로 취급 / signer 전용 최소 조회로 투영.
- **권고안.** **현행 확정.** worker 값의 사용을 키·정규 제안·유효 리스의 대조와 거부에 한정한다. 발급 허용은 API 승인, signer 자신의 서명, 검증한 노드 서명으로 뒷받침한다. 같은 경계는 K와 에지에도 적용하며 A11의 관측 판정은 해당 수정의 재검증 결과를 따른다.
- **변경.** 02·12와 청사진 권한 등록부에 열별 용도를 명시하고 H14를 유지한다. 정규 소스 근거가 없는 이전 계획은 재계획한다. 변경 가능한 상태 열만 바뀐 경우 발급·리스 갱신이 열리지 않는 음성 회귀를 보강한다.
- **사용자 에스컬레이션.** 없음. worker 행을 독자 권위로 허용하는 안은 D-059 번복이다.

### A26 · 계정 재결속 뒤 revisionRef와 OCI 배포에 어떤 계정·오류 코드를 쓰는가? (E-13)

- **현재 구현.** `oci` 조회는 앱의 현재 계정을 요구한다. `revisionRef`는 이전 계정 아티팩트도 허용하며 앱 스펙 digest 고정은 두 입력에 적용한다. 별도 되돌리기는 역사 리비전을 쓴다. 미결속 앱의 `oci` 계획은 422 `E-RUN-002`이며 D-019 문면은 `E-REQ-006`이다. `internal/adapters/postgres/deploy.go:49–110`, `db/queries/deploy.sql:85–125`.
- **설계 근거.** `final/00-decisions.md:1006–1030`, 특히 1015·1019·1021–1022행. `handoff/design-notes/fix-app-registry-binding.md:12–30`.
- **선택지.** 새 배포에서도 이전 계정 리비전 허용 / 새 배포는 현재 결속, 이전 계정은 승인된 되돌리기만 허용. 결속 없을 때 현행 코드 유지 / 문면대로 오류 구분.
- **권고안.** `planAppDeploy`의 OCI 기반 새 배포에는 `revisionRef`도 현재 결속을 요구한다. 되돌리기는 역사 계정·digest를 사용하도록 유지한다. 스펙에 고정한 digest의 신규 배포 대조는 **현행 확정**한다. 미결속은 선언 입력 오류인 422 `E-REQ-006`으로 명시하고, 같은 계정 확인 뒤 얻는 실제 런타임 준비 실패에 `E-RUN-002`를 쓴다.
- **변경.** 이미 승인된 계획과 결속 없는 구형 픽스처의 전환 경로를 정한다. 새 계획의 이전 계정 거부·되돌리기 성공, 미결속·다른 조직의 공개 응답, OCI와 `revisionRef`의 digest 불일치 시험 및 오류 계약을 맞춘다.
- **사용자 에스컬레이션.** 조건부. 이미 공개한 오류·동작으로 외부 소비자가 있어 호환 정책 결정이 필요한 경우.

### A27 · 서비스별 image와 Git 앱의 원본·push 계정은 언제 결속하는가? (E-13·15)

- **현재 구현.** 앱은 계정 하나를 담고 서비스별 `image`를 공급 결속으로 소비하지 않는다. Git worker는 채워진 `source_id`·`registry_id`와 GitHub 정규 주소를 대조한다. 청사진의 두 선택 속성은 기준 스냅샷에서 확인되지 않는다. `db/schema/0001_init.sql`의 `applications`, `internal/adapters/postgres/supply_read.go`의 소스 읽기, `internal/cp/bootstrap/product_supply.go:91–137`, `api/openapi/openapi.yaml`의 `GitSource`·`DockerfileBuild`.
- **설계 근거.** D-019 E-13·15, `final/00-decisions.md:1006–1058`, B.13.9 11·12행과 `PROGRESS.md:3710–3718`.
- **선택지.** 앱의 `source.image`만 결속하고 Git 속성을 가산 / 서비스별 다중 계정을 지금 모델링 / worker가 누락한 계정을 추정.
- **권고안.** 이미지 앱의 `source.image` 완전 일치와 서비스별 이미지의 비소비는 **현행 확정**한다. E-15대로 Git 속성 `sourceRef`, `registryRef`를 청사진에 승인된 선행 갱신으로 추가한 뒤 API가 계획에서 확인하고 작성한다. worker의 주소 재대조와 서명 0건 거부를 유지한다.
- **변경.** 02 A.3·12 §5.3·청사진 OpenAPI 먼저, 그 뒤 API 적용·분기 전환·다른 조직과 미결속의 같은 공개 오류를 역호환과 함께 시험한다. 서비스 단위 다중 계정은 별도 모델 변경이다.
- **사용자 에스컬레이션.** 없음. E-15의 이미 정한 가산 변경 범위를 넘거나 공개 지원 계약을 바꾸는 경우에는 필요하다.

### A28 · D7 외부 OCI 서명 위치와 공개 신뢰 키 위치는 무엇인가?

- **현재 구현.** 외부 CI가 같은 저장소에 대상 OCI digest의 referrer를 붙인다. worker가 승인 매니페스트와 이미지 바이트를 digest 고정으로 읽고 `VerifyPinned`로 확인해 원래 서명을 전달한다. API는 조직·레지스트리·세대 공개 키로 재검증한다. `internal/cp/bootstrap/product_oci_supply.go:22–85`, `internal/adapters/registry/attestation/referrer.go:15–67`, `internal/adapters/registry/attestation/attestation.go:62–95`, `internal/cp/bootstrap/api.go:247`.
- **설계 근거.** D-019, `final/01-prd.md:652`, `final/03-security.md:960`, `final/12-impl-blueprint.md:376,1549,2259`.
- **선택지.** referrer와 역할 파일에 공개 키 / 레지스트리 계정에 별도 관리 모델 / 외부 CI가 서명을 payload로 직접 전달.
- **권고안.** **현행 확정.** 역할별 `CODENAME_OCI_TRUST_KEYS_FILE`과 동일 조직·레지스트리·세대 결속을 유지한다. API와 worker의 검증이 모두 성공해야 확정하며, 해석 불가능한 후보를 임의 채택하지 않는다. 파일 관리가 한계가 될 때 공개 키용 별도 회전·이력·승인 모델을 검토한다.
- **변경.** 기존 설치 문서의 `CODENAME_SUPPLY_INTAKE`, 키 세대 및 오류 구분을 02·03·12에 등록한다. 지원 레지스트리의 Referrers API/호환 인덱스와 원서명 재검증 시험을 유지한다.
- **사용자 에스컬레이션.** 없음. 신뢰 공급자를 외부 유료 서비스로 선택하거나 공개 전송 계약을 바꾸면 필요하다.

### A29 · 내부 전용 레지스트리 이름을 등록 계획에서 허용하는가? (FV-RESTD-002)

- **현재 구현.** 스펙 작성 시 이름이 정규형이어도 일부 내부 전용 이름이 계획에 남을 수 있다. 외부 접속은 별도의 IP 확인·송신 정책을 거친다. `internal/platform/validate/supply.go`의 레지스트리 입력 검증, `internal/cp/rest/supply_plans.go`의 등록 계획, `review/impl/restd-verify-fable.md:92–100`.
- **설계 근거.** `final/03-security.md` §3.6-4, D-019 외부 레지스트리와 기본 거부 송신 경계. 접속 경계의 규칙은 DNS 이름 입력 검사의 보강과 함께 유지한다.
- **선택지.** 등록에서 현재 형식만 검사 / 표준 내부용 이름은 계획에서 명시적으로 거부 / 운영 주소의 모든 접미사를 넓게 차단.
- **권고안.** 명확한 로컬·역방향·클러스터 전용 이름을 외부 레지스트리 계약에서 거부하되, 조직 전용 DNS와 지원되는 로컬 반입 경로를 별도로 판단한다. 이름 목록 자체로 네트워크 경계를 대체하지 않는다.
- **변경.** 명문화한 이름 범위와 국제화·끝점 변형을 표 기반 시험에 넣고 422 `E-REQ-006` 안내를 문서화한다.
- **사용자 에스컬레이션.** 조건부. 지원 중인 사내 레지스트리 구성을 줄이는 경우.

### A30 · 에지·터널 Traefik 관리 확인과 이전 경로 회수를 어디서 검증하는가?

- **현재 구현.** 에지와 터널은 별도 File provider와 루프백 관리 주소를 쓴다. worker는 회수 직전 공개 경로를 확인하고 에이전트가 새 세대와 로컬 리비전·응답을 다시 확인한다. Docker Shift의 `isolation_degraded`는 worker의 거부 신호이고 signer는 승인된 업링크와 서명 준비 증거를 대조한다. `internal/cp/bootstrap/route_network.go:165–184`, `internal/cp/bootstrap/route_shift_evidence.go`의 준비 검증, `handoff/design-notes/integ-wave2-next.md:3–29`.
- **설계 근거.** D-014·D-047(`final/00-decisions.md:668,1936–1939`), D-059, `final/12-impl-blueprint.md:725–738,2119–2120,2253`.
- **선택지.** 관리 대상별 루프백과 공개/로컬 검증 분리 / 관리 API를 공유하고 둘을 하나의 상태로 판정.
- **권고안.** **현행 확정.** 서로 다른 리비전의 관리 주소를 분리하고 회수 직전에 공개 준비와 에지 로컬 세대를 확인한다. signer가 worker 전용 격리 열을 독자 근거로 읽는 권한은 부여하지 않는다.
- **변경.** 터널 설치 예제와 전환 복구 절차에 별도 관리 주소, 같은 주소의 거부, TTL 뒤 회수와 로컬·공개 확인의 책임을 등록한다.
- **사용자 에스컬레이션.** 없음. 관리 API 외부 노출은 별도 승인 사안이다.

### A31 · 에지와 RunBuild의 결과 불명은 어느 계약을 따르는가?

- **현재 구현.** 에지는 0 관측 세대의 `ResultUnknown`을 실행기 `result-unknown` 또는 저널 복구 `E-WORK-002`로 호환 해석한다. RunBuild에는 `ResultUnknown`이 없고 같은 프로세스 재전송에는 기존 수락을 보존하며 재기동 시 중단 결과를 확정한다. `internal/cp/bootstrap/edge_reports.go:80–115`, `internal/agent/executor/executor.go:100–138`, `internal/agent/journal/sqlite.go`의 복구 분기, `internal/cp/worker/supply/build_receipt.go`의 빌드 종결 해석.
- **설계 근거.** D-047·D-055, D-019 E-11·12(`final/00-decisions.md:966–1005`), `final/12-impl-blueprint.md:1444–1447,1515–1517`.
- **선택지.** 역할별 현행 호환 / 에지 코드 단일화와 저장 기록 변환 / RunBuild에 공통 불명 도입.
- **권고안.** **현행 확정.** 에지는 미확정 결과로 상태를 전진시키지 않는다. Build 단계 20분과 worker 22분 이내를 지키고 `Completed`·`E-RUN-002` 뒤는 새로운 단계, `Rejected`의 재시도는 결정 로그대로 처리한다. 작업 묶음에 GitHub App 비밀을 전달하지 않는다.
- **변경.** 12·벡터·계약 시험에 역할별 영수증과 제한 시간을 등록한다. 에지 코드를 정규화하려면 읽기 호환 기간이 필요하다. 소스 checkout·push의 확정 실패 분류는 운영자 복구 가능성과 사용자 빌드 실패를 명시적으로 나눠 후속 검토한다.
- **사용자 에스컬레이션.** 없음. 확정 Agent v1의 의미를 번복하는 안은 대상이다.

### A32 · 보호 VM의 systemd·dockerd 재시작 증거를 어디에 요구하는가? (E-4, FV-D019-004·005)

- **현재 구현.** 실제 DinD BuildKit·Distribution 종단과 일부 격리 주입 증거가 있다. 보호 VM 재시작 조합과 전체 변이는 미실행이다. `internal/adapters/buildkit/events_linux.go`, `internal/adapters/buildkit/admission.go`, `handoff/design-notes/runbuild-issuer.md:17–21`, `review/impl/d019-builder-verify-fable.md:222–257,294–300`.
- **설계 근거.** D-019 E-4(`final/00-decisions.md:948–965`), IR4-A-01(`final/06-quality-release.md:441`). 회차 수락은 정확한 후보의 격리 주입으로 일부 근거를 인정하고 실제 보호 VM은 RC 필수다.
- **선택지.** 현행 분리 / DinD로 RC 대체 / 공유 호스트를 바꿔 직접 수행.
- **권고안.** **현행 확정.** 최신 후보 SHA에서 격리 주입 조합과 보류 해제를 먼저 검증하고, 보호 VM에서 직접 실행한 조합만 RC 증거로 인정한다.
- **변경.** 06·12 §11에 주입·재시작·정리·미실행 표와 허용된 BuildKit 경계를 등록한다. 승인된 관련 어댑터만 정확히 예외를 적고 바이너리 의존·보안 린트 경계는 유지한다.
- **사용자 에스컬레이션.** 조건부. 보호 VM 확보가 비용·공용 호스트 변경·공개 인프라를 수반하면 해당 작업 전에 승인한다.

## 5. 회복 중단, 검증 원장, 청사진 차이

### A33 · 복구로 인증서가 모두 폐기된 K 리소스의 기준을 어떻게 다시 세우는가? (k3s N-10)

- **현재 구현.** 긴급 복구가 조직의 에이전트 인증서를 폐기한다. `49673eb6`은 옛 키로 종결 영수증을 검증하지 못하면 `WORK002`로 보류한다. 이후 현재 커넥터의 관측이 와도 자동 해제 경로는 없다. `internal/adapters/postgres/recovery_emergency.go:182–190`, `internal/adapters/postgres/signing_kubernetes.go:269–277`, `internal/cp/bootstrap/kubernetes_evidence.go:257–307,406–429`(`e2459817`). 
- **설계 근거.** D-015 E-2·14는 미결 SHIFT 보류와 현재 신원의 서명 관측 재결속을 구분한다. D-054·D-055·D-069는 신뢰 세대와 복구를 보존한다. E-2의 옛 키 부재 사례에는 별도 수동 이력을 명시할 필요가 있다.
- **선택지.** 운영자가 MFA로 확인한 새 기준을 감사와 함께 승인 / 폐기된 증거를 별도 역사 검증 권위로 남김 / 새 관측만으로 자동 해제.
- **권고안.** 명시적 운영자 재기준 REST 경로를 설계한다. 새 신뢰·등록 세대와 현재 세션의 최신 서명 관측, 동일 Service와 실제 선택자, 열린 사건과 이전 작업의 펜스, 운영자 MFA 의도를 결속한다. 기존 보류를 덮어쓰지 않고 후속 승인과 감사로 남기며, signer가 이를 독립 확인한다. 자동 해제는 보류와 관측의 구분을 흐린다.
- **변경.** 새 REST 동작과 승인·감사 범위, REST/CLI 계약 및 D-015 정정안을 검토한다. 긴급 복구에서 전면 폐기·재등록·보류, 잘못된 대상·세대·관측 거부, 승인/재시도 후 효과 한 번, 변경되지 않은 선택자 대조를 실 PG·격리 k3s로 확인한다.
- **사용자 에스컬레이션.** 필요. 복구 승인 경로와 새 공개 동작, D-015의 키 부재 해석을 확정하기 전.

### A34 · D-066 E-3 · E2E의 공통 경계와 런타임 경계는 어떤 증거를 공유하는가?

- **현재 구현.** 런타임 셀과 공용 픽스처는 `test/e2e`의 시험 파일에 둔다. 제품 CI는 런타임 `integration`과 CP `e2e,integration`을 분리해 각각 필수 시험을 확인한다. 증거 실행기는 (패키지·태그)별 10분이다. `scripts/ci/jobs.json:15–17`, `test/security/rc/evidence.py:251–278`, `handoff/design-notes/e2e-runtime-harness.md:5–32,65–100`.
- **설계 근거.** D-066 E-3(`final/00-decisions.md:3823–3839`), `final/12-impl-blueprint.md` §2·§9, `final/06-quality-release.md:788`. 태그 분리와 공통 증거는 서로 다른 런타임 시험을 요구하는 셀의 근거를 늘리지 않는다.
- **선택지.** 같은 패키지와 별도 태그 / 범위별 패키지에서 서로 픽스처 import / 증거 시간만 연장.
- **권고안.** **현행 확정.** (가) 런타임별 경계는 해당 런타임들의 실제 효과로, (나) 공통 경계는 적합한 한 런타임으로, (다)는 사유를 붙여 판정한다. E2E-25의 R1 공통 등록 사례는 동일 등록 결속의 재관측으로 표기한다. 피해 조직 SQL 시드는 초기 데이터에만 사용한다. 시간 초과가 실제 발생하면 셀·태그·최상위 시험 단위의 결정론적 분할을 먼저 검토한다.
- **변경.** 06과 증거 문서에서 공유 관측의 범위와 제품 출시 초기화, 태그·시간 예산을 명시한다. 설치·등록·공급 확정을 시험 코드가 대신하지 않도록 한다.
- **사용자 에스컬레이션.** 없음. RC 증거 요구 자체를 낮추는 안은 대상이다.

### A35 · PostgreSQL 이력 성능과 인벤토리 거부 감사에 어떤 내구성을 요구하는가? (B2-03·04·07)

- **현재 구현.** 깊은 이력 커서는 동일 시각·낮은 ID와 더 오래된 시각 범위를 나눠 실제 RLS에서 범위를 제한한다. 인벤토리 억제 건수는 원장의 추가 전용 감사와 구조화 WARN으로 나뉘며 강제 종료 때 남은 메모리 창은 사라질 수 있다. `db/queries/releases.sql`의 이력 목록, `test/integration/postgres/index_migrations_test.go`의 깊은 페이지와 감사 계획 단언, `internal/cp/gateway/inventory.go:53`, `internal/adapters/postgres/receipt.go:38–65,128–151`.
- **설계 근거.** `final/12-impl-blueprint.md:672,758`, D-059 및 `handoff/design-notes/fix-batch2-db-rest.md`.
- **선택지.** 제한된 keyset·추가 전용 감사 / 열린 창을 내구성 있는 수신함에 보존 / 감사 행에 UPDATE 허용.
- **권고안.** 쿼리와 현재 감사 권한은 **현행 확정**한다. 종료 전 열린 창의 정확한 총 건수는 보장 범위에 넣지 않고 진단 한계를 적는다. 향후 필요한 경우 추가 전용 수신함 기반 집계로 확장한다.
- **변경.** 실제 RLS 쿼리 계획 회귀를 유지하고 열린 창 유실과 WARN의 위치를 운영 문서에 설명한다.
- **사용자 에스컬레이션.** 조건부. 외부 감사 계약이 열린 창의 내구성을 요구하는 경우.

### A36 · 업그레이드 종료 기록과 남은 DB 이관의 상태를 어떻게 수렴시키는가? (FV-R6D-001·002)

- **현재 구현.** 종료 CAS가 현재 펜스와 맞지 않으면 열린 저널을 유지한다. 실행기의 세션 잠금이 종료돼도 자식 DB 백엔드의 잠금 때문에 후속 DDL이 기다릴 수 있다. `internal/cp/local/upgrade/upgrade.go:412–431`, `internal/adapters/postgres/upgrade.go:29–51`, `internal/cp/bootstrap/expand.go:84–112`, `internal/cp/local/upgrade/migrate.go:38–64`, `internal/cp/local/upgrade/host.go:35–36`.
- **설계 근거.** D-058 ODPV-001(`final/00-decisions.md:3333–3343`), `final/06-quality-release.md` UP-F-11, 독립 검증 §2.
- **선택지.** 상태 불일치 진단과 안전한 복구 안내 / 저널·펜스 자동 해제 / 세션 잠금만 유지 또는 DB DDL 대기에도 짧은 상한 적용.
- **권고안.** FV-R6D-001은 증거 불일치 진단과 지원된 `--revert`·DR 안내를 추가하고 보류를 자동으로 없애지 않는다. FV-R6D-002는 이관 전용의 제한된 DB 잠금 대기와 진행 중 진단을 추가한다. 자동 종료할 백엔드의 범위를 넓히지 않는다.
- **변경.** 실제 PG에서 종료 결과 불일치와 중단 뒤 일반·동시 인덱스 DDL 경합을 시험한다. 잘못된 색인 정리·goose 버전 행·재시도 승인 및 운영자 진단을 문서화한다.
- **사용자 에스컬레이션.** 없음. DB 운영 트랜잭션 강제 종료 권한을 넓히는 안은 별도 승인이다.

### A37 · 릴리스 키 복구와 역행 중 로컬 복귀의 안전 하한은 어떻게 유지하는가? (R6DRO-005·009)

- **현재 구현.** keyless가 산출물 신원·digest를 확인하고 버전 결속은 targets가 맡는다. 키 복구 뒤 하한 파일을 갱신해도 적용 저널의 버전이 남을 수 있다. 로컬 복귀는 내려받은 현재 뷰의 `minSafeVersion`을 읽는다. `internal/platform/update/keyless.go:27`, `internal/platform/update/store.go:253–307`, `internal/platform/update/repository.go:253–273`, `internal/cp/local/upgrade/upgrade.go:148–150`.
- **설계 근거.** D-058·B.13.7, `final/03-security.md` §9.4와 `final/06-quality-release.md:1367`, R6DRO 검토 005·009.
- **선택지.** root 승인 복구 경로와 높은 안전 하한 유지 / 새 CI 릴리스 주장까지 독립 서명 / 복구를 위해 일반 비교를 해제.
- **권고안.** 로컬 복귀는 현재와 마지막으로 검증된 안전 하한 중 높은 값을 적용한다. 기존 호환 창과 직전 digest도 지킨다. 키 폐기로 현재 기록의 신뢰가 무효화될 때만 root 전용 감사 복구를 설계한다. CI가 버전·채널·플랫폼도 서명할지는 첫 서명 배포 전에 별도로 판단한다.
- **변경.** 하한 회귀 시험, 키 복구 뒤 정상 갱신과 제어부·노드 이력, 운영자 문서. 신원 정체 결속 형식 변경은 상호운용·회전 리허설이 필요하다.
- **사용자 에스컬레이션.** 조건부. 서명 키 구입·외부 배포·B.13.7 신뢰 모델 변경은 사용자 판정 대상이다.

### A38 · 로그인 거부 집계와 운용 상태 표를 정본에 어떻게 등록하는가? (AUDR4-002·003, QA9C)

- **현재 구현.** 추가 전용 감사와 창 단위 집계에 실행 상태 표를 사용한다. 상한 또는 첫 쓰기 실패는 WARN/실패 계수로 남고 메모리 창은 재기동을 넘지 않는다. `internal/cp/rest/authentication_summaries.go:74–106,144–190`, `db/migrations/0095_authentication_summary_runs.sql:4–14`(검토본의 0101은 이전 번호).
- **설계 근거.** D-061·B.13.8과 `final/12-impl-blueprint.md:835–839`, `review/impl/audit-placement-reverify4-opus.md:331–364`, `review/qa9-freeze-c.md:233–252`.
- **선택지.** 상태 표·동작 명칭·남는 위험을 등록 / 버림까지 내구화 / 보고된 한계를 생략.
- **권고안.** 현재 구현의 추가 전용 권한·집계는 **현행 확정**한다. 창 상한과 실패 시 로그의 한계를 명시한다. 평시 계정 응답 동등성과 예약 큐가 가득 찰 때의 잔여 시간 차를 구분한다.
- **변경.** 02·03·06·11·12에 실패 분류와 `test/e2e/README.md`의 감사 동작 이름을 등록하고, `authentication_summary_runs`를 청사진 ACL·DDL에 반영한다. 상한·첫 쓰기 실패·정상 종료 징후를 별도 단언한다.
- **사용자 에스컬레이션.** 없음. 공개 감사 보증이나 저장 비용 확대가 있으면 별도 판단한다.

### A39 · R3RR-005의 서명 관측 필드를 Agent v1 정본에 반영하는가?

- **현재 구현.** `ResourceObservation`의 `private_uplink` 24, `public_ready_at` 25, `ready_edge_backends` 26, `restart_ordinal` 27이 코드의 서명 범위에 있다. 이전 제안의 `WorkReceipt.public_ready_at` 19는 채택된 관측 필드와 별개다. `api/proto/codename/agent/v1/agent.proto:200–208`, `internal/transport/agentwire/observations.go`의 Docker·라우트 관측, `review/impl/r3-runtime-verify-fable.md:123–149`.
- **설계 근거.** D-011·D-054 14항과 `final/12-impl-blueprint.md:1444–1484`. 가산 필드도 합의한 정규형과 버전 호환 벡터를 동반해야 한다.
- **선택지.** 정본·벡터에 가산 필드를 등록 / 권위 증거를 별도 경로로 옮겨 필드 제거.
- **권고안.** 현재 독립 증거에 필요한 가산 필드를 채택한다. 값이 없는 구버전 관측으로 필요한 발급을 성공시키지 않고, 순서·중복 제거·시간/순번을 교차 벡터로 확정한다.
- **변경.** `final/blueprint` proto·preimage·02 A.11·12를 같은 승인 묶음에서 갱신한다. 필드 추가·누락의 상하위 호환 검증과 부정 서명 벡터를 추가한다.
- **사용자 에스컬레이션.** 조건부. 이미 출시된 Agent v1의 호환 의미를 바꾸는 경우.

### A40 · 2부 문서 정리에서 어떤 이미 확정된 의미를 복원하는가? (QA9C-001–006)

- **현재 구현·문서.** 12 E2E-25 표 셀, K 제약 설명, 감사·업그레이드 시험의 후속 등록, README 린트 링크와 색인 표기가 어긋난다. 근거는 `final/12-impl-blueprint.md:368,1796`, `final/00-decisions.md` B.13.7–9, `final/README.md:256`, `review/qa9-freeze-c.md:212–260`. 제품 쪽 거부·배치 단언은 `test/e2e/controlplane_test.go`와 `db/queries/restart.sql:63–93`의 승인 경계에 있다.
- **설계 근거.** QA9C의 기존 의미 복구, D-045·D-058·D-061·D-066, `PROGRESS.md:3575–3577`.
- **선택지.** 의미를 그대로 살린 표·링크 정리 / 현재 제품의 지원 공백까지 표현에서 제거.
- **권고안.** E2E-25 두 칸 복원, K 노드 상태와 선언 필드 구분, 후속 링크·담당 등록, 오래된 린트 링크 교정을 택한다. 로그인 거부 설명은 A38에 합치고 UP-F-11에 승인 보류 중 TOTP 재사용과 허용 열 밖 변경 거부를 명시한다.
- **변경.** 00 색인·이력과 02·03·06·11·12·README의 대상 줄을 문서별 담당이 함께 고친다. 렌더된 표와 판정 목록을 다시 비교한다.
- **사용자 에스컬레이션.** 없음.

### A41 · 3부 청사진 대조에서 어느 차이를 구현·정본·표기로 배정하는가?

- **현재 구현.** 기준 `2f62d997`에서 `api/sync.sh --check "$ROOT/final/blueprint"`는 종료 3, `api/blueprint-pins check`는 종료 1이다. 코드를 쓰지 않는 두 비교를 각각 실행했다. `api/sync.sh:15–17`, `api/blueprint-pins:39–51`, `api/openapi/openapi.yaml:12017–12032,12423–12432`, `api/proto/codename/agent/v1/{agent,work}.proto`와 `test/contract/testdata/agent-preimages.json`.
- **설계 근거.** D-054·D-066, 동결 정본과 보안 원장 규칙, B.13.9 11·12행, `PROGRESS.md:3576–3577,3710–3718`.
- **선택지.** 차이를 항목별 판정 후 동기화 / 현재 저장소 내용을 전부 정본화 / 정본으로 전부 덮어쓰기.
- **권고안.** 항목별로 판정한다.
  - **구현 추적.** 저장소 내부 핀이 OpenAPI·`agent.proto`·`work.proto`·preimages 실제 파일과 다르다. D4 승인 문구(A19), E-15 필드와 Git API 결선(A27), 현재 제품 경계에서 빠진 라벨 및 RBAC 증거(A14·A17)는 구현 또는 반영 작업을 따로 추적한다. 의미를 검사하기 전에 핀부터 승인하지 않는다.
  - **정본 후보.** 외부 대조가 가리킨 OpenAPI의 감사 `code/pathIds/count`와 step-up 설명, 서버 생성 `embedded-spec`, `buf.yaml`의 필드 예약 검사, `work.proto`의 터널 전달/교체 필드, preimages를 기존 결정과 쌍으로 확인한다. 정본과 실제 파일의 직접 비교에서 드러난 `agent.proto`의 인벤토리·터널 관측·R3 24–27도 같은 절차로 확인한다. 안정성의 의미가 있는 차이는 계약·벡터 담당이 리뷰한다.
  - **표기.** 동등한 path·schema 이동, 주석 번역, 의미가 같은 줄바꿈·요약만 묶는다. 승인·폐기·관측 서술이 빠진 경우는 의미 대조를 먼저 한다.
- **변경.** E-15의 선행 11·12행만 독립 묶음으로 검토하고 나머지는 2부와 함께 등록한다. 이후 한 후보 SHA에서 정본 비교·내부 핀·OpenAPI 생성·계약 및 호환 벡터를 모두 확인한다. 이번 비교는 스키마·권한 전체의 자동 등가 판정까지 포함하지 않았다.
- **사용자 에스컬레이션.** 조건부. 공개 스키마 호환 또는 확정 결정 변경이 필요한 차이만 올린다.

### A42 · 계획 표시의 ApplyStepUpRequired를 어느 인가 규칙에서 만드는가?

- **현재 구현.** REST는 `FreshMFA`가 있는 사람의 계획에 조건을 표시한다. 정책의 행동·비가역 조건은 `HumanFreshMFA`, 보류 해소와 계층 입력은 각 승인 규칙을 공유한다. CLI는 이 표시로 상호작용을 시작한다. `internal/domain/policy/policy.go:133–150,201–215`, `internal/cp/rest/release/plans.go:166–179`, `internal/client/cli/action_mfa.go:134–146`, `handoff/design-notes/fix-app-registry-binding.md:32–41`.
- **설계 근거.** `final/12-impl-blueprint.md` §5.1·5.3의 계획 적용 인가와 행동별 MFA, D-028과 별개의 계획 적용 계약.
- **선택지.** 공용 적용 인가 규칙에서 표시 계산 / CLI에 조건을 다시 정의 / 모든 계획에 새 MFA 표시.
- **권고안.** **현행 확정.** 서버 판정과 표시의 근거를 공유한다. UI·CLI 표시가 인가를 대체하지 않는다.
- **변경.** 05·12의 계획 표시와 비대화형 거부를 정리하고 MFA가 필요한 새 규칙에는 표시와 실제 적용 결과의 동등성 시험을 연결한다.
- **사용자 에스컬레이션.** 없음.

### 입력 메모 대조표

| 메모 | 초안 항목 |
|---|---|
| `e2e-runtime-harness` | A06, A18–A19, A22, A28, A34 |
| `feat-connector-enrollment` | A09, A19, A21 |
| `feat-server-db-bootstrap` | A22–A23 |
| `fix-app-registry-binding` | A26–A27, A42 |
| `fix-batch2-db-rest` | A35 |
| `fix-connector-gateway-binding` | A09 |
| `fix-edge-result-unknown` | A31 |
| `fix-enrollment-approval-digest` | A19 |
| `fix-enrollment-replacement-approval` | A20 |
| `fix-k-restart-drain` | A01, A07, A09–A10 |
| `fix-oci-supply-effect` | A28 |
| `fix-runbuild-signer-grant` | A25 |
| `fix-worker-modes` | A22 |
| `integ-wave2-next` | A09, A19, A25, A28, A30–A31 |
| `r3-cluster-evidence` | A11–A12, A15–A16 |
| `r4-product-4-docker` | A01–A07, A30 |
| `r4-product-4-k3s-build` | A08–A17, A21, A33 |
| `runbuild-issuer` | A25, A27, A31–A32 |

## 독립 검토 인계

구현 변경을 먼저 배정할 항목은 A06·A08·A10·A11·A14–A17·A24·A26·A36–A37이다. A02·A07·A09·A20·A25·A38–A41의 ACL·서명 필드·청사진 갱신은 각 승인 경계를 함께 대조한다. A14·A17·A20의 제품 코드 검증 결과는 3차 교차 검증에 별도로 기록한다. 판정 초안의 권고는 공개나 배포를 승인하지 않는다.
