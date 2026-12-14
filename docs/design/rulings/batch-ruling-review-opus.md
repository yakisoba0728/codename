# 일괄 설계 판정 초안 독립 검토 (Opus)

2026-12-04 · 검토 대상 `review/rulings/batch-ruling-draft.md`(A01–A42, 기준 2f62d997, K 추가 e2459817) · 근거 기준 통합선 **5ca35246**(`integ/wave2-next`)

- **방법.** 통합선 커밋을 `git archive`로 읽기 전용 스냅샷에 풀어 코드, 이관, 차트를 직접 대조했습니다. 결정 로그(`final/00-decisions.md`), 설계 메모 21개, 3차 교차 검증(`review/impl/batch3-gpt-on-opus.md`)을 함께 읽었습니다. 핀 검사 두 개는 스냅샷에서 코드 변경 없이 재현했습니다.
- **기준 커밋.** 5ca35246은 초안 기준 이후의 D5(0137, af7f32e2), A24(0140, 24430d97), A26(80c2f969), B3-04(aa781b12), B3-06(3498a8ab)을 포함합니다. 판정은 이 상태를 기준으로 했습니다.
- **작성 범위.** 이 파일만 썼습니다. 코드, `design/`, `design-gpt/`, `research/`, `final/`, 초안은 수정하지 않았고 원격 작업도 하지 않았습니다.
- **용어.** 「현행 확정」은 해당 항목의 보수적 계약을 채택한다는 뜻입니다. 크기 S·M·L의 기준은 §5 첫머리에 있습니다.

---

## 1. 요약

| 판정 | 개수 | 항목 |
|---|---|---|
| 동의 | **30** | A02·A03·A06·A07·A09·A10·A12·A13·A16·A17·A18·A19·A22·A23·A24·A25·A26·A28·A29·A30·A31·A32·A34·A35·A36·A37·A38·A39·A40·A42 |
| 수정 동의 | **11** | A01·A04·A05·A11·A14·A15·A20·A21·A27·A33·A41 |
| 반대 | **1** | A08 |

초안 밖 추가 항목은 5건(X1–X5)입니다.

### 핵심

1. **사용자 질문은 2건**(Q1 = A33, Q2 = A14)입니다. 둘 다 확정 결정의 문면을 바꾸는 선택지를 포함합니다. 나머지 조건부 항목은 지금 묻지 않습니다(§2.3).
2. **A08은 반대**합니다. 초안의 전제와 달리 수락된 Release마다 `applications.generation`이 이미 오릅니다(`db/queries/deploy.sql:77–79`). 구현은 바꾸지 않고 시험만 더합니다.
3. **A20·B3-05.** 「커넥터는 교체로 복구」는 지금 실행할 수 없습니다. 이전 커넥터를 폐기할 제품 경로가 없고, 0132 때문에 새 커넥터 승인이 RES002로 막힙니다. 그래서 만료된 커넥터는 복귀도 교체도 못 하는 막다른 길에 놓입니다. D-028 5항대로 **역할별 만료 복귀 확장**을 권고합니다. 노드 폐기 경로가 없는 문제는 X1(높음)으로 따로 올립니다.
4. **A41.** CI는 API 청사진 핀을 검사하지 않습니다(README와 불일치). `sync.sh`는 일괄 동기화라 지금 돌리면 빌드가 깨집니다. A27은 바이트 동일 hunk를 손으로 반영하는 빠른 길로 먼저 엽니다.
5. **A27.** `DockerfileBuild`는 서비스 수준 build와 스키마를 공유합니다. 그래서 서비스 수준 `registryRef`를 거부하는 규칙을 더합니다. image → git 전환 때 이전 `registry_id`가 남는 현행 결함도 같이 고칩니다.
6. **A33.** 구현(키가 없으면 미결로 보류)과 확정 해석 E-14의 문면(검증할 수 없으면 근거 없음 → 관측으로 재결속)이 갈립니다. 운영자 채택 경로를 권고하고, Docker·에지 전환 차단(X4)도 같은 경로로 풉니다.
7. **이미 반영된 것.** A24(0140)와 A26(80c2f969)은 초안 권고대로 구현됐습니다. B3-01·B3-04·B3-06은 닫혔고 B3-02는 일부만 닫혔습니다.

---

## 2. 사용자 질문 목록

### Q1 · (A33) 긴급 복구로 옛 키가 모두 폐기된 K 서비스와, 노드 신원이 바뀐 Docker·에지 배치를 어떻게 다시 배포 가능하게 할까요?

**왜 사용자 판단인가.** 확정 해석 D-015 E-2·E-14는 「영수증을 검증할 수 없는 의도는 근거 없음이며, 현재 신원의 서명 관측으로 다시 정한다」고 적습니다(`final/00-decisions.md:754–784`, E-2의 「근거 없음」과 E-14의 「영수증을 검증할 수 없는 의도가 하나라도 있으면」). 구현은 49673eb6부터 키가 없으면 그 의도를 미결로 보고 `E-WORK-002` 보류를 유지합니다(`internal/cp/bootstrap/kubernetes_evidence.go:435–437`, `:286–288`). 따라서 어느 쪽을 택하든 확정 해석의 문면을 고치거나(보류 유지) 보안 경계를 낮추게 됩니다(자동 재결속). 일부 선택지는 새 공개 동작도 만듭니다.

**지금 상태.**
- 긴급 복구는 조직의 모든 에이전트 인증서를 폐기합니다(`internal/adapters/postgres/recovery_emergency.go:171–205`). signer는 폐기된 인증서를 키로 쓰지 않습니다(`internal/adapters/postgres/signing_kubernetes.go:271–294`).
- 그래서 복구 전에 서명한 SHIFT가 있는 K 리소스는 새 SHIFT·RESTART가 영구히 보류됩니다. 서빙은 계속되지만 배포, 재시작, 되돌리기가 막힙니다.
- Docker·에지 라우트 전환도 노드 교체나 신뢰 세대 교체 뒤의 영수증을 검증할 수 없어 같은 식으로 막힙니다(`handoff/design-notes/r4-product-4-docker.md:7`).

**선택지.**

1. **운영자 채택 경로 신설 (권장)**
   - 내용: 사람이 현재 신원의 최신 서명 관측(리비전과 선택자)을 확인하고, 동작별 MFA로 「이 상태를 기준으로 채택」을 승인합니다. API가 승인 행을 쓰면, signer가 새 신뢰 세대·현재 세션·관측 서명·같은 Service·열린 사건을 독립 확인한 뒤 기대값으로 씁니다. 기존 보류 기록은 덮지 않고 감사로 잇습니다. D-057과 `final/02-architecture.md` §9.2의 「Diverged → 운영자 관측 상태 채택」과 같은 모양입니다.
   - 제품 결과: 긴급 복구 뒤 영향받은 K 서비스와 Docker·에지 배치마다 운영자 확인이 한 번 필요합니다(일괄 승인 가능). 그 전까지 배포는 보류로 남습니다. 침해가 의심되는 상황에서 클러스터에 남은 상태를 사람 확인 없이 정본으로 삼지 않습니다.
   - 결정 로그: E-14에 「키가 폐기된 의도는 근거 없음이 아니라 미결이며, 운영자 채택으로 푼다」를 더합니다. 새 REST 동작, CLI, UI 카드, 감사 동작이 생깁니다. 구현 규모 **L**.
2. **E-14 문면대로 자동 재결속**
   - 내용: 폐기된 키의 의도를 「근거 없음」으로 보고, 현재 신원의 최신 서명 관측(Ack 하한 이후)으로 기대값을 정합니다.
   - 제품 결과: 운영자 조치 없이 복구 직후 배포가 풀립니다. 새 동작이 필요 없고 규모는 **S–M**입니다.
   - 위험: 긴급 복구는 보통 키 침해가 의심될 때 합니다. 그 사이 클러스터에서 바뀐 선택자(공격자가 바꾼 리비전 포함)를 사람 확인 없이 기준으로 채택하게 됩니다. 「기대값과 실제 선택자가 다르면 노드가 거부한다」는 E-2의 안전장치도 이 경우에는 작동하지 않습니다.
3. **보류 유지, 재생성으로만 해결**
   - 내용: 현행 동작을 그대로 두고 문서화합니다.
   - 제품 결과: 긴급 복구를 한 조직의 K 서비스는 영구히 배포·재시작할 수 없습니다. 서비스를 지우고 새 리소스로 다시 만들어야 하며, 이름·주소 이전과 다운타임이 따를 수 있습니다.
   - 결정 로그: E-14 「근거 없음」 문면과 모순되므로 E-14를 고쳐야 합니다. 규모 **S**(문서).
4. **폐기 전 영수증만 폐기된 키로 역사 검증**
   - 제품 결과: 대부분 자동으로 풀립니다.
   - 위험: 영수증 시각은 노드가 주장하는 값이라 침해된 키로 위조할 수 있습니다. signer 접수 원장으로 시각을 대신해도, DR 복원은 그 원장까지 되돌리므로 복원 시나리오를 덮지 못합니다. 폐기의 의미가 약해집니다.

**권장 이유.** 1안만 「침해 의심 상태를 사람 확인 없이 채택하지 않는다」와 「영구 보류가 아니다」를 함께 만족합니다. 같은 경로로 Docker·에지 전환 차단(X4)과 X1(노드 폐기) 뒤의 재기준도 풉니다.

### Q2 · (A14) 커넥터가 「환경 네임스페이스 밖에는 쓰기 권한이 없다」는 것을 임의의 제3 네임스페이스까지 어떻게 증명할까요?

**왜 사용자 판단인가.** 확정 결정 D-029의 두 조항이 걸립니다(`final/00-decisions.md:1306–1312`).
- 2항은 커넥터의 클러스터 범위 읽기를 nodes, GatewayClass, IngressClass, CRD 존재 여부(그리고 지정된 Gateway 하나)로 한정합니다. 자동 증명에는 네임스페이스 열거 권한이 필요하므로 2항을 고쳐야 합니다.
- 3항은 조건이 하나라도 빠지면 「조회 가능·배포 불가」로 둡니다. 알려진 범위만 보고 통과시키면 3항을 완화하게 됩니다.

**지금 상태.**
- 0f1be102는 환경 네임스페이스, Gateway 네임스페이스, 시스템 네임스페이스 네 개만 검토합니다. 그 밖의 네임스페이스에서 커넥터 SA에 묶인 RoleBinding은 잡지 못합니다(B3-03, `internal/adapters/kubernetes/rbac.go:32–89`).
- 차트는 자기 네임스페이스 `get`만 갖고 `list`는 없습니다(`deploy/helm/kubernetes/connector/templates/access.yaml:87–105`).
- 참고로 지금 출시 커넥터는 저장 암호화와 NetworkPolicy 증거도 아직 증명하지 못해(A15·A16, `internal/adapters/kubernetes/evidence.go`) 어차피 「배포 불가」입니다. 따라서 이 질문은 당장 회귀를 만들지 않습니다. 다만 A15·A16이 닫히면 이 항목이 K 배포의 마지막 차단 요인이 됩니다.

**선택지.**

1. **namespace `list`·`watch` 추가 + 네임스페이스별 SelfSubjectRulesReview (권장)**
   - 내용: 커넥터가 모든 네임스페이스에서 자기 규칙을 자동으로 열거·확인하고, A16 주기(10분 재검증, 15분 만료)로 다시 확인합니다. 응답이 `incomplete`(웹훅 인가기 등)이면 「조회 전용」으로 남깁니다.
   - 제품 결과: 운영자 추가 작업 없이 K 배포가 열립니다. 차트 밖 RoleBinding 같은 오설정을 계속 잡아냅니다.
   - 대가: D-029 2항 개정이 필요합니다(클러스터 범위 읽기 1종 추가, D-029의 되돌리기 비용은 「낮음」). 커넥터가 네임스페이스 이름과 라벨을 보게 됩니다. 네임스페이스가 많은 클러스터에서는 API 호출이 늘어 상한이 필요합니다. 구현 규모 **M**.
2. **운영자 증명 증거 (A15와 같은 접수 경로)**
   - 내용: 운영자가 관리자 권한으로 검증 명령을 실행해, 클러스터·SA·RBAC 상태에 결속한 짧은 수명의 증거를 제출합니다.
   - 제품 결과: D-029를 고치지 않습니다. 대신 만료(예: 30일)마다 운영자가 다시 증명해야 하고, 잊으면 배포가 막힙니다. 증명 사이의 RBAC 변경은 다음 만료까지 잡지 못합니다. 규모 **M**(A15와 공유하면 줄어듦).
3. **엄격 조회 전용 유지**
   - 제품 결과: 결정은 바뀌지 않습니다. 하지만 다른 증거가 모두 갖춰져도 출시 커넥터로는 K에 배포할 수 없습니다. K 지원 출시를 미루는 것과 같습니다.
4. **알려진 범위 확인을 전역 확인으로 인정**
   - 내용: 9ccae7cb의 운영 전제(「차트 밖에 SA를 묶지 않는다」)를 문서로만 두고 통과시킵니다.
   - 제품 결과: K 배포가 가장 빨리 열립니다(규모 **S**).
   - 대가: D-029 3항 완화(확인하지 못한 조건을 통과로 표시)입니다. 오설정된 RoleBinding이 있으면 침해된 커넥터가 다른 네임스페이스에 쓸 수 있습니다.

**권장 이유.** 1인 운영에서 반복 수동 증명(2안)은 배포 중단으로 이어지기 쉽습니다. 1안은 개정 폭이 읽기 1종이고 검증이 계속 돕니다. 초안은 2안을 먼저 검토하자고 했지만, 본 검토는 같은 선택지 중 1안을 권합니다.

### 2.3 지금 묻지 않는 조건부 항목

| 항목 | 질문이 필요해지는 때 |
|---|---|
| A20 | 역할별 복귀 확장 대신 「workload만 복귀, 나머지는 교체」를 확정하려 할 때. D-028 5항을 줄이는 일이므로, D-028이 기다리는 사용자 확인(임시결정, 요약표 #9) 때 함께 묻습니다 |
| A32 | 보호 VM 확보에 결제나 공용 호스트 설정 변경이 따를 때. RC 증거 수집 직전에 묻습니다 |
| A37 | 서명 키 구입, 외부 배포, B.13.7 신뢰 모델 변경을 택할 때 |
| A01·A05 | 청사진의 공개 범위(Docker 배출 1–300초, 다중 라우트·터널)를 영구히 줄이려 할 때. 지금 권고는 줄이지 않습니다 |
| A26·A39 | 외부 소비자가 생긴 뒤(저장소 공개나 Agent v1 출시 뒤) 공개 오류나 호환 의미를 바꿀 때 |
| X1 | 노드 폐기 동작에 비용이나 공개 작업이 따르면 그때 묻습니다. 지금은 확정 결정을 구현하는 일이라 해당하지 않습니다 |

---

## 3. 항목별 판정

### 1부 · 롤아웃 (E 질의 6–10)

#### A01 · 수정 동의

- **확인.**
  - Docker는 현재 앱 스펙(`owner.spec->'placements'`)에서 값을 읽고 세대로 결속합니다(`internal/adapters/postgres/prepare_step.go:65–95`, worker `:310`, signer `signing_step.go:258`).
  - K는 리비전의 `immutable_spec`에서 읽습니다(`internal/adapters/postgres/kubernetes_step.go:31–48`).
  - Docker 배출 16–300초는 계획 단계에서 422 `E-REQ-006`으로 닫힙니다(`internal/adapters/postgres/kubernetes_placement_plan.go:43–53`, `internal/domain/releases/readiness.go:10–24`). K는 1–300초를 받습니다.
- **수정 1.** 값의 출처를 런타임 하나로 통일합니다. 권고는 E-6 인수인계 초안(`handoff/e-rulings/HANDOFF.md:81–91`)의 「`applications.spec` + 세대 결속」입니다. A08에서 확인했듯 Release마다 세대가 오르므로 수락 시점의 스펙이 그대로 결속됩니다. 지금은 K 되돌리기만 옛 리비전의 배출 값을 씁니다.
- **수정 2.** 청사진 계약(0–600초, 1–300초)은 줄이지 않습니다. Docker 16–300초는 「알파 미지원, 계획 단계 422」로 공개 범위 대조표에 적습니다. 이러면 에스컬레이션 조건(계약 축소)에 해당하지 않습니다.
- 기본값 10초, 배출 시작점, 10분 예산에 관한 초안의 나머지 권고에는 동의합니다.

#### A02 · 동의

API 승인 원장(0101)과 signer 대조를 유지합니다. CH-17은 다중 라우트에서 같은 원장을 라우트별로 넓힙니다(`handoff/design-notes/feat-multi-route-tunnel.md:5–9`).

#### A03 · 동의

#### A04 · 수정 동의

- **확인.** 서명된 재시작 순번은 이미 지속 준비 판정에 결속돼 있습니다. 순번이 다른 보고가 나오면 구간이 끊깁니다(`internal/cp/bootstrap/rollout_readiness.go:21–47`). 신선도는 노드 `ObservedAt`과 CP `now`를 8초 기준으로 비교합니다(`internal/domain/releases/readiness.go`의 `Sustained`).
- **수정.** 초안의 「재시작 카운터도 함께 단언한다」는 현행 확정으로 고쳐 적습니다. 남은 일은 신선도의 시계 기준(세션 시각 보정 또는 signer 소유 접수 시각) 하나입니다.

#### A05 · 수정 동의

- **확인.** 통합선은 여전히 배치당 단일 에지만 받습니다. 다중 라우트와 터널은 CH-17(`feat/multi-route-tunnel`, 미병합, 이관 0139)이 구현하고 있습니다.
- **수정.** 초안의 「부분 실패는 확인된 라우트만 역순 보상」을 CH-17 메모의 규칙으로 바꿉니다. 도중에 실패하면 현재 라우트의 이전 설정과 이전 워크로드를 보존하고, 앞서 성공한 라우트가 있으면 `Held(result-unknown)`으로 둡니다(`feat-multi-route-tunnel.md:6–9`).
  - 이유: 자동 역순 보상은 새 승인 없이 효과를 내는 일이라, 별도의 복원 승인과 영수증 계약이 먼저 있어야 합니다(같은 메모 9행).
  - 보상은 운영자 결정(Q1 1안의 채택 경로 또는 새 계획)으로 합니다.
- 서비스·포트 이름 결속 현행 확정에는 동의합니다. 「같은 배치의 여러 라우트는 같은 포트 이름을 써야 한다」는 CH-17의 제한을 출시표에 적습니다.

#### A06 · 동의

통합선 `reviewRouteSet`(`internal/adapters/postgres/route_plans.go:130–175`)에는 아직 에지 결속 검사가 없습니다. CH-17 브랜치가 이를 `E-RUN-002`로 넣습니다(메모 17–22행). 병합할 때 적용 거래의 재확인과 다른 조직 비노출 시험을 함께 확인합니다.

#### A07 · 동의

### 2부 · Kubernetes (승인, 증거, 격리)

#### A08 · 반대

- **근거.** 초안의 전제(「같은 앱 스펙의 새 Release는 펜스만 증가할 수 있다」)는 사실과 다릅니다.
  - 모든 수락 경로(배포, 되돌리기, 공급 리비전, 보류 해소, 스케일)가 `AcceptDeployment`를 거칩니다(`internal/adapters/postgres/deploy.go:376`, `rollback.go:78–89`).
  - 여기서 `AdvanceAcceptedDeployment`가 `applications.generation`을 1 올립니다(`deploy.go:443`, `db/queries/deploy.sql:77–79`).
  - K 서명 의도의 `resource_generation`과 펜스의 세대는 이 앱 세대와 같아야 합니다(`internal/adapters/postgres/signing_kubernetes.go:106–107`).
  - 따라서 같은 리비전의 새 Release에서도 자원 세대와 펜스가 함께 오릅니다. D-054 재적용 해석(`final/00-decisions.md:2996–3005`)을 이미 만족합니다.
- **대안.** 현행 확정합니다. 구현 변경, 새 표, 새 열은 만들지 않습니다. CT-LC-02에 「같은 리비전을 다시 배포하면 세대와 펜스가 오르고, 생성 객체의 표식(`internal/adapters/kubernetes/resources.go:71–72`의 세대·펜스 주석)은 새 값으로 유지된다」는 단언만 더합니다(§5의 E-2 작업).
- **에스컬레이션.** 없음.

#### A09 · 동의

#### A10 · 동의

`RestoreSelector`는 진행기에 있지만 K 어댑터는 빈 동작을 돌려줍니다(`internal/cp/bootstrap/product_rollout_kubernetes.go:79–81`). 후속 SHIFT 결선은 구현 작업 K-2입니다.

#### A11 · 수정 동의

- **확인(5ca35246).**
  - B3-01은 닫혔습니다. 키가 없으면 미결로 봅니다(`kubernetes_evidence.go:435–437`).
  - B3-04도 닫혔습니다(aa781b12). 이전 신원의 영수증 위에 미결 재시도가 있으면 `E-WORK-002`입니다.
  - B3-02는 일부만 닫혔습니다. 조회된 보고끼리의 모순은 `E-RUN-002`로 닫혔고 Ack 하한이 있습니다. 하지만 조회에서 빠진 최신 보고를 signer가 알아챌 수 있는 자기 소유 순번은 아직 없습니다.
  - B3-07(픽스처의 신원 조합 오류)은 낮음으로 남습니다.
- **수정.** 초안의 「현재 구현」 문단을 위 상태로 갱신합니다. 「signer 쪽 최신 근거 결속」은 B3-02의 남은 범위로 한정합니다. 「관측만으로 보류를 해제하지 않는다」는 Q1의 답에 맞춥니다. 2안을 택하면 키가 폐기된 경우에 한해 관측 재결속을 허용하게 됩니다.

#### A12 · 동의

#### A13 · 동의

#### A14 · 수정 동의 → 사용자 질문 **Q2**

Gateway 이름 제한의 현행 확정과 「확인하지 못하면 조회 전용」에는 동의합니다. 권장 선택지는 초안(운영자 증거 먼저 검토)과 달리 namespace `list`·`watch` + SSRR로 둡니다. 근거는 Q2에 적었습니다. B3-03의 음성 시험(제3 네임스페이스에 권한이 있으면 `restrictedRBAC`를 확정하지 않음)은 어느 선택지든 넣습니다.

#### A15 · 수정 동의

- **확인.** 커넥터 ClusterRole에는 이미 자기 환경 네임스페이스의 `namespaces get`(resourceNames 한정)과 nodes `list`가 있습니다(`access.yaml:87–97`). 그래서 운영자 주석과 노드 주석 읽기는 D-029를 고치지 않고 할 수 있습니다.
- **수정.** k3s 노드의 설정 해시 주석이 `k3s secrets-encrypt disable`이나 `rotate` 같은 런타임 변경을 반영하는지는 확인되지 않았습니다.
  - 반영하지 않는다면 「설정 변경까지 유효」를 보장할 수 없으므로, 30일 만료만으로 판정하고 그 한계를 03과 설치 문서에 적습니다.
  - 암호화된 일회용 k3s에서 disable 뒤 거부되는지를 시험해 이 가정부터 확인합니다.
  - Q2에서 2안을 택하면 같은 접수 경로를 씁니다.

#### A16 · 동의

#### A17 · 동의

5ca35246에서도 제품 worker와 signer는 `RequiredNodeLabels`를 채우지 않습니다. 비생성 코드의 참조는 0건이고, 노드 렌더러(`internal/adapters/kubernetes/resources.go:269–275`)만 이 필드를 씁니다. 이 작업은 A41 정식 재동기화의 선행 조건입니다(정본의 라벨 벡터).

### 3부 · 노드 신원, 설치, 복구

#### A18 · 동의

#### A19 · 동의

A41의 `StepUpIntent.requestDigest` 설명 흡수와 같은 묶음으로 처리합니다.

#### A20 · 수정 동의 (B3-05 포함)

**현재 구현 갱신.** D5가 0137로 병합됐으므로, 초안의 「D5 0129–0131은 기준 커밋에서 확인되지 않았다」는 낡은 서술입니다. 0137은 다음을 강제합니다(`db/migrations/0137_agent_return_requests.sql`).
- signer INSERT 13열
- RESTRICTIVE 정책: Pending, 소비됨, CSR 지문, 도메인 분리 `token_mac`, 24시간 이내, 살아 있는 에이전트와 역할·신뢰 세대 일치
- 에이전트당 열린 요청 1개
- 만료된 요청만 폐기하고, 폐기는 일회 트리거로 보존
- 승인의 `enrollment_id`·`quarantine_incident_id` FK

초안 권고의 경계와 같으므로 이 부분은 현행 확정합니다.

**B3-05 확인.**
- RETURN 진입점은 역할이 정확히 `["workload"]`일 때만 받습니다(`internal/cp/bootstrap/agent_enrollment.go:58`).
- 만료 전 갱신(rotate)은 네 역할 모두 됩니다(`internal/cp/bootstrap/agent_authority.go:63–65`).
- 0137 정책은 역할과 무관하게 `approved_roles = requested_roles`만 봅니다.

**「현행 확정(커넥터는 교체로 복구)」을 받을 수 없는 이유.** 교체의 첫 단계인 「이전 커넥터 폐기」를 할 제품 경로가 없습니다.
- `agents.revoked_at`은 `codename_recovery`만 갱신할 수 있습니다(`db/migrations/0001_init.sql:2303`). 이 역할의 코드는 DR 체크포인트 재적용에서만 씁니다(`internal/adapters/postgres/recovery.go:160–199,249`).
- 정본 OpenAPI에도 구현에도 노드 폐기 동작이 없습니다(X1).
- 0132와 `checkConnectorEnrollment`는 인증서가 만료됐어도 살아 있는 커넥터 행이 있으면 새 커넥터 승인을 RES002로 막습니다(`internal/adapters/postgres/enrollment_token.go:56–77`).
- 결과적으로 지금 커넥터 인증서가 만료되면 그 클러스터 대상은 **복귀도 교체도 할 수 없습니다.**

**판정: 역할별 복귀 확장(cluster-connector, edge, builder)을 권고합니다.**
1. D-028 5항은 역할을 구분하지 않고 「인증서가 만료된 노드의 복귀는 운영자 승인」이라고 적습니다(`final/00-decisions.md:1289`). 2항의 edge·connector 지문 확인은 `approveEnrollment`의 CSR 지문 결속(A19)으로 충족됩니다.
2. 같은 agent ID가 유지되므로 K 영수증의 귀속이 이어집니다. E-2 「세대가 바뀐 뒤」 규칙으로 검증되고, 교체 때 생기는 `reportReplaced` 분기와 미결 재시도 보류(aa781b12)를 피합니다.
3. DB 경계는 이미 역할과 무관합니다.
4. 변경은 진입점의 역할 검사와 역할별 복귀 세션 구성(커넥터, 빌더, 에지)이고, 시험은 역할마다 하나씩입니다.

**그 밖에.**
- 회전(운영자 요청 봉인 키 교체, D-069 5항)은 초안대로 닫힌 상태를 유지합니다. 출시 범위가 정해지면 REST 계획을 설계합니다.
- 노드 폐기 경로는 X1로 따로 둡니다.
- **에스컬레이션:** 권고안은 D-028 문면과 같으므로 없습니다. 「workload만 복귀」를 확정하려면 D-028 5항을 줄이는 일이므로 §2.3대로 요약표 #9 확인 때 함께 묻습니다.

#### A21 · 수정 동의

대상당 단일 신원(0132)과 상태 보존은 현행 확정합니다. 다만 초안의 「교체·중복 승인 … 회귀 유지」 가운데 「교체」는 제품 경로가 없습니다(A20, X1). X1이 들어오기 전까지 커넥터를 복구하는 경로는 A20의 역할별 복귀뿐이라고 02·12에 적습니다.

#### A22 · 동의

#### A23 · 동의

#### A24 · 동의

5ca35246에 0140으로 반영됐습니다(`db/migrations/0140_bootstrap_token_revocation.sql`). 같은 값을 유지하는 갱신과 `consumed_at` 갱신은 허용됩니다. 남은 일은 청사진 DDL과 권한 등록부에 반영하는 것입니다(DB-1).

### 4부 · 공급, signer 최소 권한, 에지

#### A25 · 동의

#### A26 · 동의

80c2f969로 초안 권고대로 구현됐습니다(`handoff/design-notes/fix-a24-a26-decision-align.md`). 남은 일은 02·12 문서입니다.

#### A27 · 수정 동의 (E-13·15)

**현행 확인(5ca35246).**
- 청사진 `final/blueprint/openapi.yaml`의 `GitSource`(9336행)와 `DockerfileBuild`(9366행)에는 `sourceRef`·`registryRef`가 없습니다. 둘 다 `additionalProperties: false`입니다. 구현 `api/openapi/openapi.yaml:9293·9323`도 같습니다.
- REST는 임베디드 스펙으로 라우팅하고 요청을 검증합니다(`internal/cp/rest/register.go:53` `server.GetSpec()`). 그래서 **청사진을 갱신하지 않으면 두 속성은 계획기에 닿기 전에 스키마 검증에서 거부됩니다.**
- 이미지 앱(E-13)의 결속 경로는 E-15가 따라 할 모양입니다.
  - 계획: `internal/cp/rest/spec_plans.go:66–96` `bindImageRegistries`가 계획 문서에 계정을 넣습니다.
  - 적용: `verifySpecRegistry`(`internal/adapters/postgres/spec_configuration.go:316–329`)가 다시 읽고 어긋나면 `E-PLAN-003`을 냅니다.
  - 기록: `declaredSource`(`:307–312`)가 씁니다.
- Git 앱은 `declaredSource`가 `binds=false`를 돌려줍니다. 그래서 `source_id`·`registry_id`가 NULL로 남고 `ReadDeploymentSource`가 `E-RUN-002`를 냅니다(E-15의 전제와 같음).
- **추가 발견 1.** `SetSpecApplication`(`db/queries/spec_configuration.sql:37–47`)은 `binds_source=false`이면 기존 값을 그대로 둡니다. 그래서 image → git으로 바꾸면 이전 이미지 계정의 `registry_id`가 남습니다. E-15 「재적용」 규칙과 다르므로 함께 고칩니다.
- **추가 발견 2.** `DockerfileBuild`는 `ApplicationSpec.build`(청사진 9700–9701행)와 `ApplicationService.build`(9508–9509행)가 함께 씁니다. E-15는 서비스 수준 build의 `registryRef`를 정하지 않았습니다.

**판정.** 초안의 권고(이미지 앱의 `source.image` 완전 일치와 서비스별 image 비소비는 현행 확정, E-15 두 속성은 청사진 선행 갱신으로 추가)에 동의하고 두 가지를 더합니다.
- 서비스 수준 `build.registryRef`는 계획 단계에서 거부합니다(422 `E-REQ-006`, `errors[].path` = `spec.services.<이름>.build.registryRef`).
- image ↔ git 전환 때 `SetSpecApplication`이 기존 값을 남기는 동작을 E-15 재적용 규칙에 맞게 고칩니다.

**청사진 OpenAPI에 넣을 내용.** 기존 표기를 따릅니다. OpenAPI 3.1.0에서 `$ref`와 `description`을 나란히 쓰는 예가 청사진에 이미 6곳 있습니다.

```yaml
    GitSource:
      # required: [url, ref] 그대로
      properties:
        # url·ref·context 그대로
        sourceRef:
          $ref: '#/components/schemas/UID'
          description: 같은 조직의 소스 연결 UID. 스키마에서는 선택이고 Git 소스 앱의 계획은 필수로 요구한다. url은 찾는 열쇠가 아니라 사람이 읽는 주장값이다.
    DockerfileBuild:
      # required: [strategy] 그대로
      properties:
        # strategy·dockerfile·args·target·secrets 그대로
        registryRef:
          $ref: '#/components/schemas/UID'
          description: 같은 조직의 레지스트리 계정 UID. 빌드 결과를 올리고 배포 때 받는 계정이며 push 자격이 있어야 한다. 앱 수준 build의 Git 소스 앱에서만 쓴다.
```

- `required`와 `AppSource.oneOf`는 그대로 둡니다. 새 오류 코드, DDL, GRANT는 없습니다.
- **계획 단계 거부**(`planSpecApply`, 모두 422 `E-REQ-006`, 계획 0건):
  1. Git 소스 앱에 `source.git.sourceRef`나 `build.registryRef`가 없음. `errors[].path`는 빠진 속성의 위치입니다.
  2. 참조한 UID가 요청 조직에 없음. 다른 조직의 UID와 상태·코드·본문이 같아야 하고, 본문에 이름이나 목록을 넣지 않습니다.
  3. `source.git.ref`(`refs/heads/` 접두를 뗀 값)가 연결의 `approved_branch`와 다름.
  4. `registryRef` 계정에 `push_version_id`가 없음.
  5. `source.git.url`이 정규형(`https://호스트/소유자/저장소`)이 아님. 사용자 정보, 쿼리, `.git`, 끝 슬래시, 대문자 호스트가 해당합니다.
  6. 이미지 소스 앱에 `build.registryRef`가 있음.
  7. (본 검토 추가) `services.<이름>.build.registryRef`가 있음.
- **적용 거래.** 두 행을 다시 읽어, 없거나 일치 조건이 계획 때와 다르면 409 `E-PLAN-003`입니다. `source_id`·`registry_id`는 함께 씁니다. git → image는 `source_id`를 비우고, image → git은 두 열을 새로 씁니다.
- **불변식.**
  - 결속된 연결의 `repository_id`·`github_installation_id` 변경은 409 `E-RES-002`입니다.
  - `approved_branch`를 바꾸면 그 앱의 배포 계획은 재적용 전까지 422 `E-REQ-006`입니다.
  - `worker`는 빌드 전에 GitHub 정규 주소를 대조하고, 다르면 빌드 0회로 `E-RUN-002` 보류합니다.
- **문서.** 02 A.3과 12 §5.3에 같은 내용을 적고 B.13.9 「v1 뒤 반영」의 첫 갱신 행으로 둡니다.
- **에스컬레이션.** 없습니다. E-15 해석(2026-12-04)이 이미 정한 가산 변경이고 확정 결정을 번복하지 않습니다. 저장소가 비공개라 외부 소비자 호환 문제도 없습니다. 서비스 수준 거부는 E-15 범위 안의 세부 규칙이므로 설계 판정으로 닫습니다.
- **핀과의 관계.** A41의 「빠른 길」로 처리합니다(C-1). 다른 핀 불일치를 같이 처리할 필요는 없습니다.

#### A28 · 동의

#### A29 · 동의

#### A30 · 동의

#### A31 · 동의

#### A32 · 동의

에스컬레이션 시점은 §2.3에 적었습니다.

### 5부 · 회복 중단, 검증 원장, 청사진 차이

#### A33 · 수정 동의 → 사용자 질문 **Q1**

- 초안의 현재 구현 서술은 맞습니다. 두 가지를 더합니다.
  1. 구현의 보류는 E-14 문면(검증할 수 없으면 근거 없음 → 관측 재결속)과 다릅니다. 따라서 어느 선택지를 택하든 E-14를 정정하거나 확인해야 합니다.
  2. 같은 문제가 Docker·에지 라우트 전환에도 있습니다(X4).
- **수정.** 선택지를 Q1의 네 가지로 정리하고 각각의 제품 결과를 붙였습니다. 권장은 초안과 같은 운영자 채택입니다. 다만 범위를 K에서 「신원이나 신뢰 세대가 바뀌어 영수증을 검증할 수 없는 모든 전환(K SHIFT, Docker·에지 라우트 전환)」으로 넓힙니다.
- **A20과의 관계.** 역할별 복귀는 같은 agent ID와 기록된 이전 세대 키를 유지하므로, 일반적인 만료에서는 이 보류가 생기지 않습니다. 보류는 긴급 복구(인증서 일괄 폐기)와, X1에서 인증서까지 폐기한 뒤 재등록한 경우에만 생깁니다.

#### A34 · 동의

#### A35 · 동의

#### A36 · 동의

`fix/batch2-r5-r6d`(5ca35246 기반, 미병합)가 진행 중입니다. 지금은 B2-06만 커밋돼 있고 FV-R6D-001·002 커밋은 아직 없습니다.

#### A37 · 동의

R6DRO-009는 같은 브랜치에서 다룹니다.

#### A38 · 동의

#### A39 · 동의

A41 「정본 후보」 흡수 묶음에서 R3 24–27을 함께 처리합니다.

#### A40 · 동의

#### A41 · 수정 동의

**재현.** 5ca35246 스냅샷에서 코드를 바꾸지 않고 실행했습니다.

| 명령 | 종료 코드 | 다른 파일 |
|---|---|---|
| `api/sync.sh --check "$ROOT/final/blueprint"` | **3** (「API 청사진이 이관 뒤에 갱신됨」) | `openapi.yaml`, `codegen-server.yaml`, `agent-preimages.json`, `buf.yaml`, `work.proto` (매니페스트 대 정본) |
| `api/blueprint-pins check` | **1** (「API 이관본이 커밋된 핀과 다릅니다」) | `openapi.yaml`, `agent-preimages.json`, `agent.proto`, `work.proto` (저장소 파일 대 커밋된 핀) |

e2459817 결과와 같고, OpenAPI 차이(259줄)도 바이트 단위로 같습니다.

**CI 게이트 영향.**
- **지금 CI는 이 불일치를 잡지 못합니다.**
  - `scripts/ci/check`의 `check-contracts`는 `test/contract/check.sh`를 인자 없이 부릅니다. `check.sh`는 인자가 있을 때만 `./api/sync.sh --check`를 부릅니다.
  - `scripts/ci/jobs.json`의 `contracts-boundaries`는 `check-contracts-only`를 씁니다.
  - 반면 `scripts/ci/README.md:27`은 API 핀을 검사한다고 적고 있습니다. 문서와 게이트가 다릅니다(X5).
- **`sync.sh`는 전부 아니면 전무입니다.** proto 트리를 통째로 바꾸고(`rm -rf api/proto` 뒤 `mv`), OpenAPI·codegen 설정·벡터·카탈로그를 복사한 다음 `blueprint-pins write` → `generate.sh` → 계약 시험을 돌립니다. 지금 실행하면 이렇게 됩니다.
  - 구현에만 있는 proto 내용이 지워져 컴파일이 깨집니다. 비생성 코드의 참조는 `KubernetesInventory` 20개 파일, `EnsureTunnelConnector` 14개 파일, `TunnelConnectorObservation` 6개 파일입니다.
  - `embedded-spec: true`가 빠지면 `internal/cp/rest/register.go:53`의 `server.GetSpec()`이 사라집니다.
  - 정본의 라벨 벡터는 B2-01 구현 전에는 계약 시험에서 실패합니다.

**차이 분류.**

| 파일 | 차이 | 분류 | 처리 |
|---|---|---|---|
| openapi.yaml | `releaseAgentQuarantine` 경로와 격리 스키마 3개의 위치, 설명 위치 이동(11285·11303행), 주석 번역(7778행), 문구(applyChangePlan 3584행, 적격 슬롯 11342행) | 표기 | 정본 채택 |
| openapi.yaml | 배치 미리보기 summary(1148행) 「런타임별 배치 판정」 | 표기(정본이 최신 의미) | 정본 채택 |
| openapi.yaml | `approveEnrollment` 설명(1672행)과 `incidentId` 설명(12965행). 정본에만 있음 | 의미, 정본 선행 | 정본 채택. 구현은 0137·3498a8ab로 이미 사건 ID를 결속하므로 대조 시험만 둡니다 |
| openapi.yaml | 시크릿 계획 설명(4972행) 문구 | 의미 대조 | 같은 의미면 정본 채택. 다르면 결정 로그 기준으로 맞춤 |
| openapi.yaml | 감사 항목 `code`·`pathIds`·`count`. 구현에만 있음 | 정본 후보(구현 선행) | 감사 응답 계약의 근거를 확인한 뒤 흡수 |
| openapi.yaml | `StepUpIntent.requestDigest` 설명. 구현에만 있음 | 정본 후보 | 열거한 작업을 실제 step-up 작업(`approveEnrollment`·`releaseAgentQuarantine` 포함 여부)과 대조해 보완한 뒤 흡수 |
| codegen-server.yaml | `embedded-spec: true`. 구현에만 있음 | 정본 후보(**필수**) | 청사진 `oapi-server.yml`에 흡수. 빠지면 빌드가 깨짐 |
| buf.yaml | `FIELD_NO_DELETE_UNLESS_*`, `ignore_only`. 구현에만 있음 | 정본 후보 | 파괴 변경 규칙 설정이므로 흡수 |
| agent.proto | `KubernetesInventory`(7)·`KubernetesNode`·`InventoryValue`·`KubernetesNodeTaint`, `ResourceObservation` 24–27, `tunnel_connectors`=19와 `TunnelConnectorObservation`. 구현에만 있음 | 정본 후보 | 각 필드를 근거 결정(K 인벤토리, R3 = A39, 다중 경로 터널 메모)과 짝지어 흡수 |
| work.proto | `EnsureTunnelConnector` 5–9, `RetireTunnelConnector.keep_version_id`=3. 구현에만 있음 | 정본 후보 | 흡수 |
| work.proto | `required_node_labels` 주석(필드 11과 `NodeLabel`은 양쪽에 있음) | 표기 | 정본 채택 |
| agent-preimages.json | 정본의 `work-envelope-kubernetes-labels`와 라벨을 담은 K prepare/shift 벡터 | **구현**(B2-01 = A17) | 백엔드가 라벨을 구현해 정본 벡터를 통과 |
| agent-preimages.json | 구현의 `observation-kubernetes-inventory` | 정본 후보 | 흡수 |

**판정과 순서.** 초안의 「의미를 검사하기 전에 핀부터 승인하지 않는다」에 동의합니다. 다만 초안에는 CI 게이트의 구멍과 `sync.sh`의 일괄 성격이 빠져 있어 순서를 정합니다.
1. 정본 후보 흡수를 결정하고 청사진을 한 번에 갱신합니다(C-2).
2. B2-01 라벨을 구현합니다(K-1).
3. `api/sync.sh`로 정식 재동기화를 한 번 합니다(C-3).
4. CI `check-contracts-only`에 `./api/blueprint-pins check`를 결선하고 README를 고칩니다(C-4).

4번을 3번보다 먼저 하면 아래 빠른 길과 충돌합니다.

- **A27의 빠른 길.** 청사진에 두 속성을 먼저 넣고, 백엔드 `api/openapi/openapi.yaml`에는 같은 hunk를 바이트 단위로 같게 손으로 반영한 뒤 `api/generate.sh`만 돌립니다. `sync.sh`와 `blueprint-pins write`는 쓰지 않습니다.
  - CI 영향은 없습니다. `sync.sh --check`는 지금처럼 exit 3이고 OpenAPI 차이도 늘지 않습니다.
  - A41 부채 목록에 「A27 hunk 수동 반영」을 적어 두면 3단계에서 자연히 해소됩니다.
- **에스컬레이션.** 없습니다. 흡수 과정에서 어느 구현 선행 항목이 확정 결정과 모순되는 것으로 드러나면, 그 항목만 「확정 결정 로그 번복」으로 올립니다. 지금까지 확인한 범위에서는 그런 항목이 없습니다.

#### A42 · 동의

---

## 4. 초안 밖 추가 항목

### X1 · 높음 · 노드(에이전트) 폐기 동작이 정본에도 구현에도 없다

- **근거.**
  - D-028 4항(온라인 노드는 폐기를 60초 안에 반영), D-054 8항, D-069 5항(침해 의심이면 폐기 뒤 재등록)과 6항(노드 폐기는 봉인 키도 폐기)은 모두 노드 폐기를 전제합니다.
  - 정본 OpenAPI에는 에이전트를 폐기하는 동작이 없습니다.
  - 정본 `planServerRemove`의 요약은 「노드 신뢰 폐기와 … 해체 계획」이지만, 구현은 살아 있는 에이전트나 등록이 있으면 RES002로 거부합니다(`internal/adapters/postgres/fleet_plans.go:328–331`). 클러스터에는 해체 계획 자체가 없습니다(`planClusterConnect`뿐).
  - `agents.revoked_at` 갱신 권한은 복구 역할에만 있고(`0001_init.sql:2303`), 정상 운영 코드는 이를 쓰지 않습니다.
- **영향.** 침해가 의심되는 노드를 끊을 수 없습니다. 에이전트가 붙은 서버를 해체할 수 없습니다. 커넥터를 교체할 수 없습니다(A20·A21).
- **권고.**
  - 계획형 폐기 동작(사람 동작별 MFA, 비가역)을 청사진에 더합니다.
  - 적용 거래는 `agents.revoked_at`과 봉인 키, 필요하면 인증서를 폐기하고, 복구 체크포인트에 폐기를 남겨 DR 재적용이 되살리게 합니다. 인증서까지 폐기하면 그 노드의 이전 영수증에는 Q1 경로가 필요합니다.
  - `planServerRemove`는 이 폐기를 포함하거나 선행 조건으로 둡니다. 클러스터 해체 계획도 같은 묶음에서 정합니다.
  - D-059 권한 등록부에 API의 폐기 열 갱신 권한(일회 트리거 포함)을 더합니다.
- **에스컬레이션.** 없습니다. 확정 결정을 구현하는 일이지 번복이 아닙니다. 새 공개 동작이므로 청사진 갱신은 오케스트레이터 승인 경로를 따릅니다.

### X2 · 낮음 · 입력 메모 대조표 누락

초안 대조표(18개)에 `feat-multi-route-tunnel`이 빠졌습니다. A02·A05·A06·A30에 연결합니다. 초안 이후 `fix-a24-a26-decision-align`(A24·A26)과 `fix-batch2-r5-r6d`(A36·A37, B2-05·B2-06)가 추가돼 지금 메모는 21개입니다.

### X3 · 낮음(문서 공백) · 출시 tmpfiles에 백업 probe 소켓 디렉터리가 없다

`deploy/roles/codename-tmpfiles.conf`에 `/run/codename/backup-probe`(worker 소유 `2750`, 역할 공용 그룹)를 넣고 설치 문서를 맞춥니다(`handoff/design-notes/e2e-runtime-harness.md:128–130`).

### X4 · 중간 · Docker·에지 라우트 전환은 노드 교체나 신뢰 세대 교체 뒤 자동 복구가 막힌다

- **근거.** signer는 직전 전환에 대해 현재 에지 신원으로 검증한 완료 기록을 요구합니다. 메모에 따르면 과거 등록·신뢰 키를 검증하는 경로가 없습니다(`handoff/design-notes/r4-product-4-docker.md:7`). 같은 agent ID의 기록된 이전 세대 키를 허용하는 K의 E-2 「세대가 바뀐 뒤」 규칙보다 좁습니다.
- **권고.** 같은 agent의 세대 변경(갱신, 복귀, 신뢰 회전)은 E-2와 같은 규칙으로 허용합니다(D-5). 다른 신원으로 바뀐 경우는 Q1 경로로 풉니다.

### X5 · 중간 · CI가 API 청사진 핀을 검사하지 않는다

상세는 A41에 있습니다. `scripts/ci/README.md:27`과 실제 게이트가 다릅니다. 정식 재동기화 뒤 결선합니다(C-4).

---

## 5. 구현 작업 목록

크기 기준은 다음과 같습니다.
- **S**: 1일 이하. 파일 몇 개, 이관 하나, 또는 문서.
- **M**: 1–3일. 여러 계층과 시험을 포함.
- **L**: 3일 이상. 새 공개 동작, 청사진, E2E를 포함.

### 계약·CI (임계 경로)

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| C-1 | 청사진에 `GitSource.sourceRef`·`DockerfileBuild.registryRef`를 추가하고, 백엔드 OpenAPI에 바이트 동일 hunk를 반영한 뒤 `api/generate.sh` 실행 | A27·A41 | S | E2E R6 4셀의 선행 조건. `sync.sh`와 `blueprint-pins write` 금지 |
| C-2 | 정본 후보 흡수(embedded-spec, buf.yaml, agent/work.proto 구현 선행 필드, 감사 필드, `requestDigest` 설명 보완, inventory 벡터)와 표기·의미 차이 정리 → 청사진 갱신 | A41·A39·A19 | M | 결정 짝짓기 포함 |
| C-3 | `api/sync.sh` 정식 재동기화 1회 | A41 | S | C-2, K-1 뒤 |
| C-4 | CI `check-contracts-only`에 `./api/blueprint-pins check` 결선, `scripts/ci/README.md:27` 정정 | A41·X5 | S | C-3 뒤 |

### Docker

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| D-1 | 배출·준비 값의 출처를 런타임 하나로 통일(권고: 앱 스펙 + 세대). K 쪽 읽기도 변경 | A01 | M | |
| D-2 | 공개 범위 대조표에 Docker 배출 16–300초 「알파 미지원, 계획 단계 422」 기재. 02·12·CLI 도움말에 기본값 반영 | A01 | S | 문서 |
| D-3 | 지속 준비 신선도의 시계 기준(세션 보정 또는 signer 접수 시각) | A04 | M | |
| D-4 | CH-17 병합: 다중 라우트·터널, `reviewRouteSet` 에지 결속 `E-RUN-002`, 적용 재확인, 부분 실패 보류 | A05·A06 | L | 진행 중(0139) |
| D-5 | 같은 agent의 세대 변경 뒤 이전 세대 키로 라우트 전환 영수증 검증(E-2와 같은 규칙) | X4 | M | |

### k3s

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| K-1 | B2-01 라벨 결속: worker 제안, signer 재계산, 정본 라벨 벡터 통과 | A17 | M | C-3의 선행 조건 |
| K-2 | `RestoreSelector`를 후속 SHIFT로 결선 | A10 | M | |
| K-3 | B3-02 잔여: signer 소유 최신 관측 순번(세션·Service별) | A11 | M | |
| K-4 | B3-07 픽스처 교정(같은 이전 에이전트의 두 시도) | A11 | S | |
| K-5 | 제3 네임스페이스 RBAC 증명(Q2 답에 따라 SSRR 열거 또는 운영자 증거), B3-03 음성 시험, 진단 표시 | A14 | M | Q2 답 필요 |
| K-6 | 저장 암호화 증거(환경 네임스페이스 주석 + 노드 설정 해시 + 30일), disable 뒤 거부 시험 | A15 | M | |
| K-7 | CNI 차단 탐침과 회차 재검증 주기(10분 재검증, 15분 만료, 지수 지연) | A16 | M–L | |
| K-8 | 출시 바이너리와 암호화된 일회용 k3s로 첫 배포 E2E | A21 | M | K-5~K-7 뒤 |

### signer·등록

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| S-1 | 역할별 만료 복귀 확장(cluster-connector, edge, builder): 진입점 역할 검사, 역할별 복귀 세션, 역할별 시험 | A20·B3-05 | M | 만료 커넥터의 막다른 길 해소 |
| S-2 | 노드 폐기 동작: 청사진 계획형 동작, API 권한과 일회 트리거, 60초 전파, 봉인 키 폐기, 복구 체크포인트, 서버 해체 연계, 클러스터 해체 계획 | X1 | L | |
| S-3 | 운영자 채택 경로: K SHIFT와 Docker·에지 전환, MFA, signer 독립 확인, 감사 | A33·X4 | L | Q1에서 1안일 때 |
| S-4 | 운영자 요청 봉인 키 교체(rotate) 제품 경로 | A20(D-069 5항) | M | 출시 범위 결정 뒤 |
| S-5 | 사람이 확인한 지문으로 `approveEnrollment` 의도 digest를 계산하는 CLI step-up 연결 | A19 | S | |

### DB·R5·R6

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| DB-1 | 0140을 청사진 DDL과 권한 등록부에 반영 | A24 | S | |
| DB-2 | FV-R6D-001: 종료 불일치 진단과 `--revert`·DR 안내 | A36 | S–M | `fix/batch2-r5-r6d` |
| DB-3 | FV-R6D-002: 이관 전용 잠금 대기 상한과 진행 중 진단 | A36 | M | 같은 브랜치 |
| DB-4 | R6DRO-005·009: 안전 하한 회귀 | A37 | M | 같은 브랜치(009) |
| DB-5 | B2-05: 결과 미상인 공급자 재발급의 수동 인계(감사 포함) | R5 · B2-05 | M | 같은 브랜치. 초안 밖 구현 잔여 |
| DB-6 | 복구 로그인 교체의 E1 사전 확인과 E2 prepared transaction 점검 | A23 | S–M | |
| DB-7 | `authentication_summary_runs`를 청사진 ACL·DDL에 등록 | A38 | S | |

### 공급·RunBuild

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| P-1 | E-15 API 계획·적용: 두 참조 확인, 서비스 수준 거부, 적용 재확인 409, 전환 때 두 열 재설정, 연결 불변식 409, 시험 | A27 | M | C-1 뒤 |
| P-2 | 02 A.3과 12 §5.3에 E-13·E-15 결속 명시 | A26·A27 | S | 문서 |
| P-3 | 내부 전용 레지스트리 이름 거부의 표 기반 시험 | A29 | S | |
| P-4 | 역할별 영수증과 제한 시간(에지, RunBuild)을 12와 벡터에 등록 | A31 | S | |

### E2E

| ID | 작업 | 근거 | 크기 | 선행·비고 |
|---|---|---|---|---|
| E-1 | 출시 tmpfiles에 백업 probe 소켓 디렉터리 추가, 설치 문서 정정 | X3 | S | |
| E-2 | CT-LC-02에 같은 리비전 재배포의 세대·펜스 증가와 표식 갱신 단언 | A08 | S | |
| E-3 | 공유 관측 범위, 태그, 시간 예산 문서화 | A34 | S | |
| E-4 | R6 Git 앱 4셀(push → 배포) | A27 | — | C-1, P-1 뒤 |

### 권고 순서

1. C-1 → P-1: E2E R6 선행 조건을 해소합니다.
2. S-1: 만료된 커넥터의 막다른 길을 해소합니다.
3. K-1 → C-2 → C-3 → C-4: 핀을 정상화하고 게이트를 결선합니다.
4. Q1·Q2 답을 받은 뒤 S-3과 K-5를 진행합니다.
5. S-2(노드 폐기)와 D-4(CH-17 병합)는 병렬로 진행합니다.
