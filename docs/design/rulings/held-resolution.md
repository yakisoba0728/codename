# 보류 사유별 해제 경로 판정

입력은 오케스트레이터의 판정 요청이다. [배포 직렬화 판정의 S-3 보강](deploy-serialization.md#보강2026-12-05-s-3-채택과-앱-직렬화) 「참고」에 남긴 차이를 다룬다.

- 정본은 막은 작업이 `Held`면 보류 해제(`operation resolve-held`)로 풀라고 안내한다.
- 구현은 `risk-escalated`만 해제한다.
- 그래서 채택할 수 없는 `result-unknown` 보류(전환 의도가 아닌 단계 등)는 앱 직렬화(D-056 해석) 아래에서 그 앱을 영구히 막는다.

구현 줄 번호는 `integ/main-next` `f4695086` 기준이다. 읽기 전용(`git show`·`git grep`)으로 대조했고, 코드와 시험은 돌리지 않았다.

작성 중 통합 트리가 `ffb4c3c5`로 나아갔다. S-3 판정을 구현한 커밋 3개다. 아래 차이(G1~G7)는 그대로다. 옮겨진 줄 번호는 다음과 같고, 나머지 인용 파일은 바뀌지 않았다.

- `deployment_holds.go`: 사유 검사 `:53-55`, 부모 사유 검사 `:309`
- `application_idle.go`: 유휴 검사 `:60-88`

## 결론

1. **해제 경로는 셋이다.**
   - **시스템의 결과 확정**: `result-unknown`에만 쓴다. 늦게 온 영수증과 재연결 뒤 저널 재생을 버리지 않고, 제때 온 영수증과 같은 규칙으로 정산한다. 보류 단계의 의도가 모두 확정되면 작업은 보류를 벗어난다(D-055 2항, 02 §4.2.1).
   - **사람의 보류 해제**: `cp-history-regressed`를 뺀 모든 사유에 쓴다. `planResolveHeldOperation`의 새 계획을 만들고 적용 때 MFA를 증명한다(D-055 3항). 선택지마다 전제가 있고, 전제가 안 되면 계획을 받지 않는다.
   - **사유 밖의 경로**: `cp-history-regressed`는 D-057 로컬 잠금 해제로, 전환 의도는 S-3 채택(D-015 보강)으로 푼다. 지금과 같다.
2. **취소는 `Held`를 풀지 않는다.** `operation cancel`은 `safe`이고 보류 해제는 `sensitive`다. 대신 취소 정산은 확정된 단계로 종결 단계를 정한다. 확정할 수 없는 단계가 남을 때만 `Held(result-unknown)`로 둔다.
3. **결정 기록은 뒤집지 않는다.** 그대로 두는 것은 다음과 같다.
   - D-055 2·3·6항과 보강, D-056 해석, D-057, 요약표 #20
   - DR-02-01, 02 §2.3의 취소 행

   3항의 사람 해제와 2항의 확정이 만나는 경우는 해석으로 더한다. OpenAPI와 노드 와이어는 바꾸지 않는다. DDL은 R-H4가 signer 읽기 권한을 더할 때만 바뀐다. [보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)에서 저널 일치 기록 이관 0156을 더했다.
4. **main 병합은 막지 않는다.** 이번 통합 전부터 있던 차이이고, 이 차이로 실패하는 시험은 없다. 다만 앱 직렬화가 들어오면 `Held` 하나가 그 앱의 모든 앱 작업을 막는다. 그래서 R-H1~R-H3과 R-H6을 병합 뒤 첫 과제로 둔다([구현 순서](#구현-순서와-그-전까지의-상태)).

## 현상

### 정본

- **D-055 3항**: 결과를 확정할 수 없으면 `Held(result-unknown)`로 둔다. 사람이 재시도·건너뛰기·되돌리기 중 하나를 고르고, 해제는 `sensitive`다.
- **D-055 보강(위험 상향)**: `risk-escalated`의 해제도 3항과 같은 새 계획이다. 12 §7은 이 해제를 사유를 가리지 않는 문장으로 적는다. 예외는 `cp-history-regressed` 하나로, D-057 로컬 잠금 해제에서만 푼다.
- **02 §4.2.1**: ACK 유실, 리스 교체, 만료 뒤에는 서명 영수증·hello 체크포인트·실제 관찰로 성공 또는 미실행을 확정한다.
  - 효과를 확인하면 다음 단계로 간다.
  - 미실행을 입증하면 같은 키에 새 attempt를 발급한다.
  - 재시도 때도 관찰·멱등 키로 중복 효과를 막는 전제를 검사한다.
- **DR-02-01과 12 §6.2(D-054 7행)**: 재발급은 같은 단계 키·불변 digest와 attempt 증가로만 한다. ResultUnknown 영수증은 재발급의 근거가 아니다.
- **OpenAPI `planResolveHeldOperation`**: 「현재 세대·효과 증거·중복 방지 전제를 확인한다」고 적는다. 응답에는 409와 422가 있다.
- **D-056 해석**: 막은 작업이 `Held`면 보류 해제의 되돌리기로 푼다.

### 구현(`f4695086`)

| 번호 | 내용 | 근거 |
|---|---|---|
| G1 | **늦은 영수증을 버린다.** `Held` 작업 단계의 보고에는 `runnableOperation`이 `E-WORK-002`를 내고, `RecordNodeReceipt`가 이를 `E-AGENT-003`(무효 증거)으로 바꾼다. 수신함은 `E-AGENT-003` 프레임을 버린다. 노드는 재연결 때 CP가 기대한 카운터 다음부터 저널을 재생해 늦은 영수증을 다시 보내지만, CP가 버린다. | `internal/adapters/postgres/steps.go:141-150`·`:171-187`, `receipt.go:178-196`, `internal/domain/operations/receipts.go:25`, `internal/agent/session/reports.go:48-60` |
| G2 | **해제 계획을 좁게 받는다.** 해제 계획과 부모 종결은 `risk-escalated`만 받는다. 부모는 릴리스가 있는 `planAppDeploy`만이다. 증거는 단계 시작 검사(`CheckDeploymentEffect`)가 남긴 `deployment.hold` 사건만 쓴다. | `deployment_holds.go:46-48`·`:302`, `held_resolution.go:189`, `db/queries/held_release.sql:64-66` |
| G3 | **제품 경로에 증거가 없다.** 제품 롤아웃의 `principal-revoked`·`ai-disabled`·`policy-changed` 보류는 증거 사건을 남기지 않는다. `CheckDeploymentEffect`·`ApproveDeploymentRetry`는 `DeploymentDispatch`에서만 부르고, 이 디스패치는 `deps.Deployments`가 있을 때만 엮인다. 제품 기동 경로(`cmd/`, `internal/cp/bootstrap`)에서 이 값을 채우는 곳은 찾지 못했고, 시험만 채운다. | `rollout_approval.go:65-80`·`:120-131`, `internal/cp/bootstrap/deployment_worker.go:83-90`, `supply_worker.go:89-94`, `test/integration/postgres/api_live_scale_test.go:223` |
| G4 | **효과 검사가 늘 거부한다.** 건너뛰기·되돌리기의 효과 검사는 보류 단계 이후에 서명된 의도가 하나라도 있으면 `E-WORK-002`다. `result-unknown`에는 서명된 의도가 있으므로 이 검사가 늘 거부한다. | `held_release.sql:52-62`, `held_resolution.go:192-200` |
| G5 | **취소가 보류를 만든다.** 취소 정산은 임대를 한 번이라도 잡은 작업을 `Held(result-unknown)`로 둔다. 모든 단계가 확정이어도 그렇다. 정산의 `finished_at`은 `Cancelled`·`Succeeded`에만 채운다. `Held` 작업의 취소 요청은 받지 않는다. | `cancellation.go:68-76`, `db/queries/cancellation.sql:24-49`, `hierarchy_actions.sql:71-74` |
| G6 | **노드 저널이 같은 자원을 막는다.** 다음 규칙이 겹친다(`internal/agent/journal/sqlite.go`).<br>· 처음 보는 단계 키는 attempt 1만 받는다(`:217-219`).<br>· attempt 증가는 직전이 Rejected일 때만 받는다(`:246-274`).<br>· ResultUnknown은 고정된다. 재전달된 Accepted는 ResultUnknown으로 바뀐다.<br>· 같은 자원의 마지막 영수증이 Accepted·ResultUnknown이면 다른 작업을 펜스한다(`:228-244`).<br>세션은 펜스된 작업을 영수증 없이 버린다. 그러면 CP는 60초 뒤 그 작업도 `Held(result-unknown)`로 둔다. | `sqlite.go:217-219`·`:228-244`·`:246-274`, `internal/agent/session/session.go:304-307`, `acknowledgements.go:26-68` |
| G7 | **서명기가 사람 재시도를 막는다.** signer는 직전 attempt의 Rejected 영수증 증명이 있을 때만 attempt+1에 서명한다. | `internal/cp/signer/attempts.go:13-45` |

### 결과

- 제품 경로에서 앱 작업의 `Held`를 푸는 길은 S-3 채택(전환 의도, 신원 교체 뒤)뿐이다. 보류 해제는 어떤 사유에도 쓸 수 없다. 앱 밖에는 DR의 공급자 재발급 인계(`recovery_targets.go:305-330`)가 따로 있다.
- 앱 직렬화가 들어오면 막히는 앱 작업은 다음과 같다. 모두 `409 E-RES-002`가 된다.
  - 배포, 롤백, 스케일, 재시작
  - 앱 삭제, 시크릿 결속, 선언 적용
- 흔한 원인은 다섯이다.
  - 노드 연결이 1분 넘게 끊긴 배포(ACK 만료, G1)
  - 실행기 오류(노드 결과 불명, G6)
  - 배포 중의 정책 변경(`policy-changed`)
  - 킬 스위치
  - 시작한 작업의 취소(G5)
- 노드 결과 불명은 그 신원의 저널이 같은 자원을 펜스한다. 그래서 그 배치의 다음 작업이 노드에서 버려진다(G6).
  - 신원을 교체하면 새 저널을 쓴다. 저널이 에이전트 ID에 묶여 있기 때문이다(`sqlite.go:65-111`).
  - 지금은 노드 폐기·교체 뒤 S-3 채택이 유일한 출구이고, 그것도 전환 의도에만 쓸 수 있다.

## 판정 1. 증거 등급과 정지

### 증거 등급

보류 단계와 그 뒤 미완료 단계의 서명된 의도마다 CP가 등급을 매긴다.

| 등급 | 조건 | 뜻 |
|---|---|---|
| 확정 | 그 의도(작업·단계·attempt·digest·대상·에이전트)에 결속한 Completed나 Rejected 영수증이 기록됐다. 늦게 온 것도 같다. | Completed는 성공이나 확인된 실패이고, 둘은 code로 가른다. Rejected는 시작 전 거부다(12 §6.2). |
| 미수락 입증 | 아래 넷을 모두 채운다.<br>· 봉투가 만료됐다.<br>· 같은 신원, 같은 저널 인스턴스의 에이전트가 만료 뒤 hello를 했다.<br>· CP가 그 hello의 저널 머리까지 영수증을 모두 기록했다(버린 프레임 없음).<br>· 그 가운데 이 봉투의 영수증이 없다.<br>계산은 [보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)의 저널 일치 기록으로 한다. 연결이 유지된 노드는 하트비트로도 성립한다. | 노드가 이 봉투를 받지 않았다. 노드는 실행 전에 의도를 저널에 쓰고(02 §4.2.1), 만료된 봉투로는 새 효과를 내지 않는다(02 §4.2.1 표). |
| 쓰기 주체 차단 | 의도의 에이전트 신원이 폐기·격리·교체됐고(D-054), 봉투가 만료되고 정지(아래)가 지났다. | 이 의도로는 더 효과가 생기지 않는다. S-3 채택의 전제와 같다. |
| 노드 결과 불명 | 위 셋이 아니다. 예를 들어 Accepted나 ResultUnknown 영수증만 있거나, 만료 뒤의 hello가 아직 없다. | 효과 여부를 모른다. 신원이 유효하면 노드 저널이 같은 자원의 다른 작업을 펜스한다(G6). |

### 정지

정지는 아래 둘을 모두 채운 때다. 이 뒤에는 그 의도의 효과가 진행 중일 수 없다.

- 보류 단계의 봉투가 모두 만료됐다.
- 다음 여유가 모두 지났다.
  - 실행 한도: 공통 Apply 30초, `RunBuild`는 단계 기한(12 §7 기한 표, 구현 `internal/agent/executor/executor.go:100-109`)
  - 시계 보정 잔여 5초(12 §6.2 D-054 표 4·12행)

## 판정 2. 시스템의 결과 확정

- **기록.** CP는 `Held(result-unknown)` 작업 단계의 영수증도 제때 온 영수증과 같이 검증하고 기록한다. 임대가 끝났어도 영수증이 결속한 attempt·lease_fence·digest가 서명된 의도와 같으면 받는다.
- **정산.** 정산 규칙도 제때 온 영수증과 같다.
  - Completed는 단계를 완료한다. code가 있는 Completed와 Rejected는 제때 왔을 때와 같은 실패 처리를 한다.
  - Accepted·ResultUnknown은 기록만 하고 보류를 유지한다. 판정 3의 등급을 정하는 데 쓴다.
- **보류를 벗어남.** 보류 단계의 의도가 모두 확정되면 작업은 보류를 벗어나 다음 단계로 간다.
  - 다음 단계 시작 검사(D-055 6항과 위험 재등급)는 그대로 한다. 그래서 남은 사유가 있으면 그 사유의 `Held`가 된다.
  - 같은 거래에 감사 `operation.result-confirmed`(영수증 참조) 1건을 남긴다.
- **기록만 하는 경우.** 다음 작업은 영수증을 기록만 하고 상태를 바꾸지 않는다. 사건 하나에는 해제 경로를 하나만 둔다(D-056 보강).
  - 보류 해제가 적용된 작업(재시도 주장 기록이 있음). 같은 단계 키 재시도는 예외로, 그 단계 키의 Completed를 확인 전용으로 정산한다([보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)).
  - 채택이 커밋된 작업
  - `cp-history-regressed` 잠금 중인 작업. 지금의 보고 전용 규칙을 따른다.
- **적용 전 해제 계획.** 계획만 있고 적용 전인 보류 해제는 결속한 증거가 바뀐다. 그래서 적용이 `409 E-PLAN-003`이다.
- **사람의 해제가 아니다.** 3항의 「확정할 수 없으면」이 더는 성립하지 않아 2항의 확정으로 돌아간 것이다. 02 §4.2.1은 만료 뒤에도 서명 영수증·hello로 확정한다고 적는다. 60초 ACK 만료는 확정을 기다리는 시한이고, 확정을 막는 시한이 아니다.

## 판정 3. 사람의 보류 해제

### 공통

- **그대로인 것.** 사람 전용이고, 적용 때 MFA를 확인하며, MCP에서 뺀다. 등급은 `sensitive`이고, 재시도는 위험 상향 규칙을 따른다.
- **대상.** D-056 해석의 앱 작업이 `Held`일 때 받는다. 부모를 `planAppDeploy`로 좁히지 않는다.
  - 받는 부모: 릴리스 작업, 롤백, 재시작, 라이브 스케일, 앱 삭제, 시크릿 결속, 선언 적용
  - 되돌리기: 릴리스가 있는 부모만 받는다.
  - 앱 밖 작업: 라우트, 서버 추가, 백업, 터널 등도 같은 표를 따르지만, 그 기능의 IR 게이트에서 구현한다. 공급자 발급 값의 결과 불명은 02 §8.2의 어댑터 계약을 따른다.
- **증거.** 작업과 단계의 상태로 계산한다. 쓰는 값은 사유, 보류 단계, 의도별 등급, 정지 여부다. `deployment.hold` 사건은 `risk-escalated`의 평가 증거로만 쓴다.
- **결속.** 계획은 부모의 세대, 사유, 보류 단계, 의도별 등급을 결속한다. 적용 때 다르면 `409 E-PLAN-003`이다.
- **해제는 하나.** 부모에 적용된 해제가 이미 있으면 `409 E-PLAN-005`(지금의 `claimHeldResolution`)다. 채택이 커밋된 사건이면 `409 E-RES-002`(D-056 보강)다.

### 선택지의 뜻

- **재시도**: 보류 단계를 다시 실행하고 작업을 이어 간다.
  - 효과 digest가 같으면 부모가 같은 단계 키의 새 attempt로 실행한다(02 §4.2.1, DR-02-01).
  - 효과 digest가 바뀐 `risk-escalated` 재시도는 지금처럼 해제 작업의 단계로 실행한다. 같은 키의 attempt는 같은 digest로만 오르기 때문이다(12 §6.2 D-054 표 7행).
- **건너뛰기**: 보류 단계와 남은 단계를 실행하지 않고 작업을 정지 종결한다.
- **되돌리기**: 건너뛰기처럼 정지 종결하고, 배치의 마지막 정상 리비전으로 롤백 릴리스를 만든다. D-056 4~6항을 따른다.

### 정지 종결

- 종결 단계는 완료된 효과 단계가 있으면 `PartiallyApplied`, 없으면 `Cancelled`다. `reason`은 비우고 `finished_at`을 채운다.
- 롤아웃 기록의 실행도 같은 거래에서 멈춘다.
- 같은 규칙을 세 곳이 함께 쓴다. 건너뛰기·되돌리기, 취소 정산(판정 4), 채택 인수(D-056 보강)다. 지금 `finishHeldParent`가 쓰는 규칙이다.

### 사유별 해제

| 사유 | 재시도 | 건너뛰기·되돌리기 | 그 밖 |
|---|---|---|---|
| `cp-history-regressed` | `409 E-PLAN-003`(지금과 같음) | `409 E-PLAN-003` | D-057 로컬 잠금 해제로 푼다. 해제 뒤에는 작업의 원래 상태로 이 표를 다시 본다. 전환 의도는 S-3 채택으로 푼다. |
| `result-unknown` | 다음을 모두 채울 때 받는다.<br>· 정지가 지났다.<br>· 미결 의도가 모두 미수락 입증이거나 유효한 신원의 노드 결과 불명이다. Rejected로 확정된 의도는 빼고 보며, 재시도는 최신 attempt에 결속한다([보강](#보강2026-12-05-accepted만-온-봉투와-앞-attempt의-rejected)의 R-H11).<br>· 대상 에이전트가 동작별 최소 제품 마이너 이상이다(R-H5). | 정지 뒤 미결 의도가 모두 확정·미수락 입증·쓰기 주체 차단일 때 받는다. | 판정 2의 자동 확정이 먼저 일어날 수 있다. 전환 의도는 S-3 채택으로 풀 수 있고, 채택 뒤의 해제는 `E-RES-002`다. |
| `ai-disabled` | 조직의 킬 스위치가 꺼져 있고 원 주체가 유효할 때 받는다. | 받는다. 미결 의도 조건은 아래 공통 조건을 따른다. | 킬 스위치를 꺼도 자동으로 재개하지 않는다. |
| `principal-revoked` | 원 주체가 다시 유효할 때 받는다. | 받는다. | 다른 주체로 이어 가려면 건너뛰기·되돌리기 뒤 새 계획을 만든다. |
| `policy-changed` | 받지 않는다. | 받는다. | 건너뛰기·되돌리기 뒤 현재 정책으로 새 계획을 만든다. |
| `risk-escalated` | 지금과 같다. 새 등급의 승인이 필요하다(D-055 보강). | 받는다. | — |

- **공통 조건.** 어느 사유든 건너뛰기·되돌리기는 미결 의도가 노드 결과 불명이면 받지 않는다. 6항 사유와 `risk-escalated`는 서명 전에 걸리므로 보통 미결 의도가 없다. 미결 의도가 있으면 사유 순서상 `result-unknown`이 기록된다.
- **재시도 전제의 이유.** 재시도는 같은 작업을 같은 주체와 같은 승인 근거로 이어 간다. 보류 원인이 그대로면 다음 단계 시작에서 바로 다시 보류된다.
- **`policy-changed` 재시도를 받지 않는 이유.** 남은 단계가 모두 수락 때의 정책 세대에 결속돼 있다(D-055 보강 「경계」). 그래서 단계마다 다시 보류되고, 작업을 새 세대에 다시 결속하는 것은 새 계획과 같다.

### 거부 응답

| 경우 | 응답 |
|---|---|
| 부모가 `Held`가 아니거나 `cp-history-regressed`다 | `409 E-PLAN-003` |
| 채택이 커밋된 사건이다 | `409 E-RES-002` |
| 다른 해제가 이미 적용됐다 | `409 E-PLAN-005` |
| 선택지 전제가 안 된다. 정지 전, 노드 결과 불명, 원인 미해소, `policy-changed`의 재시도, 릴리스 없는 부모의 되돌리기가 해당한다. | `422 E-REQ-006`. `detail`에 막는 의도(단계·대상), 남은 시간, 다음 동작(재연결 대기, 재시도, 에이전트 교체, 새 계획)을 적는다. |
| 재시도 대상 에이전트가 동작별 최소 제품 마이너 미만이다 | `422 E-AGENT-002` |
| 적용 때 결속한 증거가 바뀌었다 | `409 E-PLAN-003` |

응답 필드는 더하지 않는다. 해제 계획 검토의 차이에 의도별 등급과 선택지 전제를 싣는다. `risk-escalated`의 `step-risk` 차이와 같은 방식이다.

### 재시도의 실행

- **worker**: 적용된 재시도 해제가 있을 때만, 서명된 의도가 있는 보류 단계를 다시 임대한다.
  - 새 attempt와 새 lease_fence를 쓴다.
  - digest와 자원 세대·펜스는 원래 의도와 같다.
- **signer**: attempt+1에는 다음 둘 중 하나를 요구한다.
  - 직전 attempt의 Rejected 증명
  - 적용된 재시도 해제의 증명. 부모, 단계, digest, 직전 attempt에 결속하고 한 번만 쓴다.

  signer는 이 증명을 worker와 독립적으로 확인한다(D-010 8항). ResultUnknown 영수증은 여전히 재발급 근거가 아니다. 근거는 사람의 해제다.
- **노드 저널**: 같은 digest의 새 attempt를 다음 경우에도 받는다.
  - 직전 결과가 ResultUnknown이다.
  - 직전이 Accepted이고 이 프로세스에서 실행 중이 아니다. 이때는 직전 attempt를 먼저 ResultUnknown으로 닫는다.
  - 그 단계 키를 처음 본다.

  실행 중인 attempt가 있으면 지금처럼 펜스한다.
- **이미 적용된 효과는 확인만 한다.** 실행기는 같은 자원 표식(세대·펜스)을 쓴다.
  - K는 `shiftRevision`(`internal/adapters/kubernetes/rollout.go:44-98`, `resources.go:94-97`)이다.
  - D는 `DockerEnsure`(`internal/adapters/docker/executor.go:203-209`)다.
- **단계 종류별 예외.**
  - 릴리스 명령 단계의 재시도는 D-055 5항의 명시적 재실행이다. 검토에 대상 배치, 명령 digest, 같은 `CODENAME_RELEASE_RUN_ID`를 보인다.
  - `RunBuild` 단계는 12 §7 기한 표의 재실행 규칙을 따른다.

## 판정 4. 취소

- **`Held` 작업의 취소 요청은 지금처럼 받지 않는다.** 거부 `detail`은 보류 해제(`operation resolve-held`)를 안내한다. `safe` 취소가 `sensitive` 해제를 대신하지 않는다.
- **취소 정산은 시작한 단계를 판정 1의 등급으로 본다.** 시작한 단계는 임대를 잡은 단계, 릴리스 명령 실행, 배치 상태다.

  | 시작한 단계의 상태 | 결과 |
  |---|---|
  | 모두 확정이고 효과 단계가 모두 성공했다 | `Succeeded`(지금과 같다) |
  | 모두 확정이거나 미수락 입증이다. 서명하지 않은 임대만 있는 경우도 같다. | 정지 종결(`PartiallyApplied`·`Cancelled`). `finished_at`을 채운다. |
  | 그 밖 | 정지까지 기다린다. 그래도 확정할 수 없는 단계가 남으면 `Held(result-unknown)` |

- 02 §2.3의 「취소와 성공 경합은 커밋된 단계와 영수증으로 판정」을 이렇게 읽는다. 종결한 뒤에는 롤백이 바로 접수된다(D-056 해석).

## 근거

- **자동 확정은 3항과 어긋나지 않는다.** D-055 이유는 자동 재시도가 만든 중복 효과를 경계한다. 영수증으로 확정한 효과를 따라 진행하는 것은 중복을 만들지 않는다. CH-22도 「효과가 확인되면 한 벌만 존재하고 다음 단계로 간다」를 요구한다. 자동 확정이 없으면 1분 넘게 끊겼던 노드 하나가 매번 사람의 MFA 해제를 요구하고, 그동안 앱이 막힌다.
- **노드 결과 불명에서 건너뛰기·되돌리기를 막는 이유.** 노드 저널이 같은 자원의 다음 작업을 버린다(G6). 받아 주면 롤백이 다시 `Held`가 되는 연쇄가 생긴다. 이 경우의 출구는 둘이다.
  - 재시도: 같은 키의 새 attempt라서 펜스에 걸리지 않는다.
  - 신원 교체: 새 저널을 쓴다.
- **같은 키 재시도의 이유.** 효과는 단계 키마다 한 번이다(D-055 1항). 새 작업 키로 다시 내면 노드 펜스에 걸리고 감사의 효과 기록이 둘로 갈린다. 실행기는 같은 자원 표식이면 확인만 하므로 이미 적용된 효과를 다시 만들지 않는다. 사람의 재시도는 3항이 허용한 「확정할 수 없을 때의 재발급」이다. 그래서 DR-02-01과 12 §6.2의 자동 재발급 규칙과 겹치지 않는다.
- **미수락 입증의 근거.** 노드는 실행 전에 의도를 저널에 쓰고, 만료된 봉투로는 새 효과를 내지 않는다(02 §4.2.1). 그래서 만료 뒤 hello의 저널 머리까지 영수증이 없으면 받지 않은 것이다. 같은 저널 인스턴스이고 버린 프레임이 없을 때만 성립한다.
- **취소가 `Held`를 풀지 않는 이유.** 3항은 해제를 `sensitive`로 정했다. 구현의 취소 거부(`hierarchy_actions.sql:71-74`)도 이와 맞다.
- **취소 정산을 고치는 이유.** 지금 정산은 확정된 단계만 있어도 `Held`를 만든다. 그러면 D-056 해석이 안내한 「취소 정산 뒤 롤백」이 막다른 길이 된다.

## 구현 요건

| 번호 | 범위 | 시점 |
|---|---|---|
| R-H1 | 늦은 영수증과 결과 확정 | 병합 비차단. 병합 뒤 첫 과제, 알파 v0.1 필수 |
| R-H2 | 해제 계획의 사유·부모·증거 일반화, 건너뛰기·되돌리기 | 위와 같음 |
| R-H3 | 취소 정산 | 위와 같음 |
| R-H4 | signer의 재시도 증명 | 알파 RC 필수(CH-22) |
| R-H5 | 노드 저널의 재시도 수락과 최소 제품 마이너 | 알파 RC 필수(CH-22) |
| R-H6 | 표시(`detail`·검토 차이) | R-H1~R-H3과 함께 |

### R-H1. 늦은 영수증(CP)

- **받기.** `lockStepWithOperation`·`RecordNodeReceipt`에서 `Held(result-unknown)` 작업 단계의 보고를 `E-AGENT-003`으로 바꾸지 않는다. 서명된 의도의 attempt·lease_fence·digest·대상·에이전트로 검증하고 기록한다.
- **정산.** 판정 2대로 정산하고, 보류를 벗어날 때 감사를 남긴다. 보류 해제 적용, 채택 커밋, `cp-history-regressed` 잠금은 기록만 한다. 같은 단계 키 재시도의 예외는 [보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)의 R-H9다.
- **미수락 입증.** [보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)의 R-H7로 바꾼다. hello의 저널 머리는 signer 메모리에만 있다. 그래서 signer가 하트비트에서 검증한 저널 일치 기록을 체크포인트에 남기고, 그것으로 계산한다.
- **ACK 만료.** 60초 ACK 만료의 보류(`acknowledgements.go`)는 둔다. Accepted만 온 봉투는 [보강](#보강2026-12-05-accepted만-온-봉투와-앞-attempt의-rejected)의 R-H10대로 서명 60초와 정지가 모두 지난 뒤 보류한다.

### R-H2. 보류 해제 일반화(CP)

- **사유 검사.** `ResolveHeld`의 사유 검사(`deployment_holds.go:46-48`)를 판정 3의 표와 거부 응답으로 바꾼다.
- **증거 원천.** 증거는 작업 상태로 계산한다(G3). `risk-escalated`만 `deployment.hold` 사건의 평가를 함께 쓴다.
- **부모 범위.** `LoadScopedHeldDeployment`·`ReadHeldParentApplication`(`held_release.sql:1-26`·`:64-66`)의 부모 범위를 앱 작업 전부로 넓힌다. 되돌리기만 릴리스가 있는 부모로 둔다.
- **효과 검사.** `HeldStepEffects`(`held_release.sql:52-62`)를 판정 1의 등급으로 바꾼다.
- **부모 종결.** `finishHeldParent`(`held_resolution.go:189`)·`loadReviewedHold`(`deployment_holds.go:302`)의 사유 제한을 판정 3에 맞춘다. 결과 불명 상태의 롤아웃 실행도 정지 종결로 멈출 수 있어야 한다(`stopHeldRollout`).
- **재시도의 재개.** 원인이 풀린 `ai-disabled`·`principal-revoked`의 재시도는 부모를 보류 단계로 되돌린다. 그리고 같은 단계 키로 이어 간다.
- **알려진 차이(G3).** 지금의 `risk-escalated` 재시도 실행(`ApproveDeploymentRetry`)도 제품 롤아웃 워커에는 엮여 있지 않다. 같은 과제에서 제품 경로에 엮는다.

### R-H3. 취소 정산(CP)

- **증거.** `CancellationEvidence`의 `started`(`cancellation.sql:24-42`)를 판정 1의 등급으로 바꾸고, 판정 4의 표대로 정산한다.
- **`finished_at`.** `SettleCancellation`(`:44-49`)은 `PartiallyApplied`에도 `finished_at`을 채운다. 앱 유휴 검사는 `finished_at IS NULL`을 진행 중으로 센다(`application_idle.go:35-58`).
- **롤아웃 실행.** 정산과 같은 거래에서 롤아웃 기록의 실행을 멈춰, 작업 단계와 실행 상태가 어긋나지 않게 한다.
- **취소 거부 안내.** `Held` 작업의 취소 거부 `detail`에 보류 해제를 적는다.

### R-H4. signer의 재시도 증명(CP signer)

- **증명 종류.** `checkAttempts`(`internal/cp/signer/attempts.go:13-45`)에 「적용된 재시도 해제」를 Rejected 증명과 나란한 두 번째 증명으로 둔다.
- **결속.** 증명은 부모 작업, 단계, digest, 직전 attempt에 결속한다. 해제 작업이 `Applied` 계획의 사람 주체 `planResolveHeldOperation`이고 `resolution=retry`인지 signer가 직접 확인한다.
- **한 번만.** 직전 attempt가 결속한 값과 같을 때만 서명하므로 증명은 한 번만 쓰인다.
- **권한.** 지금 signer는 `change_plans`·`operations`의 해당 열을 읽는다(청사진 `0001_init.sql:2684-2690`). 결속 값을 둘 열이 권한 밖이면 청사진 DDL의 권한 블록과 `db-registry.tsv`를 함께 고친다.

### R-H5. 노드 저널과 최소 제품 마이너(에이전트·CP)

- **새 attempt 수락.** `existing()`과 `accept()`(`internal/agent/journal/sqlite.go:203-274`)가 판정 3 「재시도의 실행」의 세 경우에 같은 digest의 새 attempt를 받는다.
  - 처음 보는 단계 키의 attempt>1도 받는다.
  - 근거: signer는 선행 attempt가 서명되지 않았거나(`UnsignedPredecessors`) 위 증명이 있을 때만 그런 봉투에 서명한다. 저널을 잃으면 인스턴스가 바뀌어 CP가 체크포인트 후퇴로 거부한다.
- **최소 버전.** 이 규칙을 지원하는 에이전트의 최소 제품 마이너를 동작별 최소 제품 마이너(12 §6.2 D-054 표 9·10행)에 등록한다.
  - CP는 재시도 해제 계획에서 대상 에이전트의 hello 버전을 확인하고, 모자라면 `422 E-AGENT-002`를 낸다.
  - 와이어 필드는 바꾸지 않는다.

### R-H6. 표시

- **409 문구.** 앱 유휴 검사의 409 `detail`(`errcode.ApplicationOperationInProgress`)은 막은 작업이 `Held`일 때 사유와 다음 동작을 적는다. `ffb4c3c5`가 채택된 보류의 문구를 이 함수에 더했으므로, 사유별 문구도 같은 자리에 둔다.
  - 늦은 영수증 대기(재연결)
  - 보류 해제와 그 선택지
  - 채택(전환이 남은 경우)
- **해제 계획 검토.** 검토의 차이에 의도별 등급과 선택지 전제를 싣는다.
- **CLI·웹.** 같은 문구를 쓴다. 응답 필드는 더하지 않는다.

## 시험 요건

| 번호 | 경우 | 기대 |
|---|---|---|
| T-H1 | Shift 효과 직후 노드를 90초 끊어 `Held(result-unknown)`를 만든 뒤 재연결한다. | 저널 재생의 Completed가 기록되고, 작업은 다음 단계로 가서 `Succeeded`가 된다. 외부 효과는 한 벌이고 감사 `operation.result-confirmed`는 1건이다. Rejected로 바꾸면 제때 왔을 때와 결과가 같다. ResultUnknown이면 `Held`를 유지한다. |
| T-H2 | T-H1에 보류 해제 적용이나 채택 커밋을 더한다. | 영수증은 기록되고 작업 상태는 바뀌지 않는다. 계획만 있고 적용 전이면 적용이 `409 E-PLAN-003`이다. |
| T-H3 | 봉투가 닿기 전에 노드를 끊어 `Held`를 만든다. 재연결 전과 저널 머리까지 기록한 뒤를 비교한다. | 재연결 전에는 건너뛰기·되돌리기가 `422 E-REQ-006`이다. 기록한 뒤(미수락 입증)에는 건너뛰기와 되돌리기가 각각 접수되고, 작업은 `Cancelled`·`PartiallyApplied`로 끝난다. 이어서 같은 앱의 배포가 202다. |
| T-H4 | 실행기 오류로 ResultUnknown을 만든다. | 건너뛰기·되돌리기는 `422 E-REQ-006`이다. 재시도는 같은 단계 키의 attempt 2로 실행되고 효과는 한 벌(이미 적용됐으면 확인만)이다. 작업은 이어서 끝난다. 최소 마이너 미만 에이전트이면 재시도가 `422 E-AGENT-002`다. |
| T-H5 | T-H4의 노드를 폐기·교체한다. | 정지 뒤 건너뛰기·되돌리기가 접수되고, 재시도는 `422 E-REQ-006`이다. 정지 전(만료+35초 전)에는 셋 다 `422 E-REQ-006`이다. |
| T-H6 | signer 음성 시험 | 적용된 재시도 해제도 Rejected 증명도 없는 attempt+1 서명은 0건이다. 같은 해제로 attempt+2를 서명한 건수도 0이다. |
| T-H7 | 사유별 표 | `ai-disabled`는 킬 스위치가 켜져 있으면 재시도가 422이고, 끈 뒤에는 201이며 적용 뒤 작업이 이어진다. `principal-revoked`는 재시도 422, 건너뛰기 202다. `policy-changed`는 재시도 422이고, 건너뛰기 뒤 같은 앱의 새 배포가 202다. `cp-history-regressed`는 409 `E-PLAN-003`, 채택된 사건은 409 `E-RES-002`, 두 번째 해제는 409 `E-PLAN-005`다. |
| T-H8 | 취소 정산 | Prepare를 완료한 뒤 취소하면 `PartiallyApplied`이고 `finished_at`이 채워지며, 이어서 롤백이 202다. 임대만 잡고 서명 전에 취소하면 `Cancelled`다. 정지 뒤에도 노드 결과 불명이 남으면 `Held(result-unknown)`이다. `Held` 작업의 취소 요청은 거부되고 `detail`이 보류 해제를 안내한다. |
| T-H9 | 앱 직렬화 회귀 | 각 해제가 끝나면 같은 앱의 배포가 202다. 해제가 진행 중이면 같은 앱의 다른 앱 작업은 409다. 다른 앱은 영향이 없다. |
| T-H10 | 되돌리기 경계 | 폐기된 시크릿을 참조하는 리비전으로의 되돌리기는 지금처럼 거부한다(D-056 6항). 릴리스 없는 부모의 되돌리기는 `422 E-REQ-006`이다. |

T-H1·T-H3·T-H4·T-H6은 06 CH-22에, T-H7은 IR4-C-01에, T-H8은 CH-22에 더한다. T-H9는 deploy-serialization R5-4·9에 잇는다.

## 정본 반영

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-055 보강(2026-12-05)·상태 줄·색인·B.3 | 이 판정의 요지 |
| 02 | §2.3 `Operation` 예외 행 | 취소 정산의 종결 단계, `Held`는 취소하지 않음 |
| 02 | §4.2.1 해제 문단 | 보류 뒤 확정, 선택지 전제, 같은 키 재시도와 signer 증명, 취소 |
| 05 | §5.4 보류 해제 문단, §8.2 「작업 결과 불명·인가 철회·위험 상향」 카드 | 저절로 풀리는 경우와 선택지 전제 |
| 06 | CH-22, IR4-C-01 | 위 시험 |
| 12 | §7 «보류 사유별 해제» 새 문단 | 증거 등급, 정지, 늦은 영수증, 사유별 전제와 오류, 재시도 실행, 정지 종결, 취소 정산 |

OpenAPI(`planResolveHeldOperation`의 409·422, `ResolveHeldOperationPlan`), 오류 원장, 와이어, 등록부는 바꾸지 않는다. DDL은 R-H4가 signer 권한을 더할 때만 그 과제가 바꾼다. [보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)이 DDL(0156)과 등록부를 바꿨다.

## 구현 순서와 그 전까지의 상태

1. **병합 뒤 첫 과제**: R-H1, R-H3, R-H2(건너뛰기·되돌리기와 원인이 풀린 재시도), R-H6 순서다. 모두 CP 안의 변경이다.
2. **그다음**: R-H4·R-H5(노드 결과 불명의 재시도). signer와 에이전트를 함께 바꾸므로 알파 RC의 CH-22 게이트에 맞춘다.
3. **그 전까지의 상태**: 제품 경로에서 앱 작업의 `Held`는 S-3 채택으로 풀리는 전환 사건 말고는 풀 수 없고, 그 앱을 막는다.
   - R-H1~R-H3 뒤: 노드 결과 불명이 아닌 보류는 풀린다.
   - R-H4·R-H5 전: 노드 결과 불명은 노드 폐기·교체 뒤 건너뛰기·되돌리기나 S-3 채택으로만 풀린다.

## 참고(비차단)

- **보류 사유 순서.** `rolloutHoldReason`(`rollout_approval.go:120-131`)은 `principal-revoked`를 `ai-disabled`보다 먼저 고른다. 정본 순서는 `ai-disabled` > `principal-revoked`다(D-055 보강 「겹칠 때」). R-H2에서 정본 순서로 맞춘다.
- **미실행 입증의 자동 재발급.** 02 §4.2.1의 「미실행을 입증하면 같은 키에 새 attempt」는 signer에 미수락 증명이 없어 자동으로는 되지 않는다. 판정 3의 사람 재시도가 같은 경우를 덮는다. 자동화는 별도 과제다. 0156 뒤의 상태는 [보강](#보강2026-12-05-미수락-입증의-근거와-완료-영수증의-유일성)의 참고를 본다.

## 검증

구현 줄 번호와 질의는 `integ/main-next` `f4695086`에서 읽기 전용(`git show`·`git grep`)으로 대조했다. 코드와 시험은 돌리지 않았다.

- **늦은 영수증.** `RecordNodeReceipt` → `lockStepMode` → `runnableOperation`의 `E-WORK-002` → `E-AGENT-003` 경로를 확인했다. 수신함이 `E-AGENT-003`을 무효 증거로 버리는 주석(`receipts.go:25`)과 노드의 저널 재생(`reports.go:48-60`)도 확인했다.
- **제품 배선.** `CheckDeploymentEffect`·`ApproveDeploymentRetry`의 호출부는 `deployment_worker.go`뿐이다. `deps.Deployments`를 채우는 곳은 시험뿐이다(`cmd/`·`internal/cp/bootstrap` 검색).
- **노드 저널.** `accept`·`checkUnresolved`·`existing`, 세션의 펜스 무시(`session.go:305`), 저널의 에이전트 ID 결속(`sqlite.go:105`)을 확인했다.
- **실행 한도.** `applyWithinLease`의 30초(`executor.go:101`)와 12 §7 기한 표의 「공통 30초 Apply 한도」가 같다.
- **K 표식.** K의 `matchesStamp`는 소유·세대·펜스 표식을 비교한다. 그래서 같은 키 재시도는 확인만 한다.
- **signer 읽기 권한.** 청사진 `0001_init.sql:2684-2691`에서 확인했다.
- **새 HEAD.** `ffb4c3c5`에서 `steps.go`·`receipt.go`·`held_resolution.go`·`cancellation.go`·`acknowledgements.go`·`rollout_approval.go`, `db/queries`, `internal/agent`, `internal/cp/signer`, `internal/cp/bootstrap`, `internal/domain/operations`는 `f4695086`과 같다(`git diff --quiet`).
- **정본 인용.** D-055 본문·보강, 02 §2.3·§4.2.1, 12 §6.2 D-054 표 4·12·7·9·10행과 표 아래 영수증 문단, 12 §7, DR-02-01, OpenAPI `planResolveHeldOperation`을 원문과 맞췄다.

## 보강(2026-12-05): 미수락 입증의 근거와 완료 영수증의 유일성

입력은 구현 중에 나온 판정 요청 두 건이다. 구현 브랜치는 `integ/held-resolution` `0c3baedf`이고, 기준은 `integ/main-next` `ffb4c3c5`다. 줄 번호는 따로 적지 않으면 `0c3baedf` 기준이다. 읽기 전용(`git show`·`git grep`)으로 대조했다.

1. 미수락 입증의 근거(hello의 저널 머리)를 어디에 영속하는가. 어느 역할이 읽고 쓰며, RLS·권한과 이관 번호는 무엇인가.
2. 완료 영수증 유일 제약(`work_receipts_one_completion`)과 같은 단계 키 재시도가 부딪칠 때 어떻게 하는가.

작성 중 구현 브랜치가 `8be3c7b1`로 나아갔다. 중간 커밋 `ceddd4fb`가 R-H5의 저널 재시도 수락과 R-H4의 signer 증명 형식을 더했다(먼저 본 `7d92aced`를 고쳐 쓴 커밋이고, 차이는 시험 하나다). `8be3c7b1`은 해제 계획 검토의 표시(R-H6)를 더했다. `8be3c7b1`을 붙인 줄 번호는 그 커밋 기준이다. 기준 `integ/main-next`도 `e049c4fc`로 나아갔지만 `test/e2e`만 바뀌었다.

- 인용한 파일 가운데 `receipt.go`·`gateway_session.go`·`gateway_signer.go`·`agent_session.go`·`agent_replacement.go`·`steps.sql`·`queue.sql`·`receipts.go`·`executor.go`와 `internal/agent/session`은 바뀌지 않았다.
- `sqlite.go`는 실행 중인 attempt의 펜스와 결과 불명 뒤의 재시도 수락을 더했다. 이 절이 기대는 두 성질은 그대로다.
  - Completed 뒤의 높은 attempt는 실행하지 않고 옛 영수증을 다시 보낸다(`8be3c7b1` `sqlite.go:292-295`).
  - ResultUnknown으로 닫은 attempt는 완료를 쓸 수 없다(`:400-403`).
- `agent_authority.go`는 225줄의 버전 상수만 바뀌었다.
- signer의 `HeldRetryProof`(`internal/cp/signer/attempts.go:39`·`:50-60`)를 채우는 제품 코드는 아직 없다. `result-unknown`의 재시도 계획도 여전히 `422 E-REQ-006`이다(`deployment_holds.go:130-132`). 그래서 문제 2의 경합은 아직 제품 경로에서 생기지 않는다.

이 절에서 「확인 카운터」는 `agent_progress_checkpoints.counter`다. CP가 커밋하고 ACK한 영수증의 연속 구간 머리다.

### 결론

1. **영속하는 것은 hello 머리가 아니라 저널 일치 기록이다.**
   - 저널 일치 기록은 signer가 하트비트를 검증하고 임대를 내준 거래에서 확인한 사실이다. 그 신원 세대의 노드가 서명한 저널 머리가 확인 카운터와 같았다는 것이다.
   - `agent_progress_checkpoints`에 두 열 `journal_proven_counter`·`journal_proven_at`을 더한다. 새 표는 만들지 않는다.
   - 쓰기는 signer만 한다. 읽기는 api(열 권한 추가)와 worker(기존 표 권한)다. RLS는 기존 조직 정책·FORCE를 그대로 쓴다.
   - api가 등급을 계산할 수 있게 `step_signing_intents`·`work_receipts`의 열 읽기도 같은 이관에서 연다.
   - 이관은 `0156_agent_journal_proof`다. 번호는 main 통합에서 확정한다(ODP-001).
2. **완료 유일 제약은 단계 단위로 둔다.**
   - 같은 단계 키의 Completed는 attempt와 관계없이 그 단계의 완료다. 먼저 커밋된 것이 이긴다.
   - 재시도로 attempt가 오른 뒤 앞 attempt의 Completed가 오면 그 단계를 확인 전용으로 정산한다.
   - 새 attempt는 그 단계 키에 Completed가 없을 때만 낸다. worker의 재임대와 signer의 서명이 각각 확인한다.
   - 다른 순번의 두 번째 Completed는 무효 증거(`E-AGENT-003`)다.
3. **검증한 영수증은 버리지 않는다.** 단계가 완료됐거나 작업이 끝났어도, 서명과 의도 결속이 맞으면 기록한다. 버리면 그 에이전트의 확인 카운터가 그 자리에서 멈춘다. 그러면 1의 입증도, 그 노드의 다른 작업도 막힌다.
4. **결정 기록은 뒤집지 않는다.** D-055 1항(한 단계 키에 효과 한 번)과 2항(서명 영수증·hello 체크포인트로 확정)을 구현하는 해석이다.
   - 판정 2 「기록만 하는 경우」의 첫 항목만 좁힌다. 같은 단계 키 재시도가 적용된 작업에서는 그 단계 키의 Completed가 그 재시도의 완료다.
   - D-056 보강의 「사건 하나에 해제 경로 하나」는 그대로다.

### 문제 1. 미수락 입증의 근거

#### 현상

- **hello 머리는 메모리에만 있다.** signer는 hello의 저널 인스턴스·머리·digest를 대기 세션에만 둔다(`internal/cp/bootstrap/gateway_signer.go:200-202`). 일반 확정 `Confirm`(`internal/adapters/postgres/gateway_session.go:167-196`)은 세션·세대·저널 인스턴스만 쓴다.
- **확인 카운터는 커밋 구간의 머리다.** `counter`·`journal_digest`는 `Ack`(`gateway_session.go:208-244`)와 `advance`(`:251-262`)로만 오른다.
  - `Ack`는 다음 카운터 하나만 받고, 그 카운터의 `work_receipts` 행이 있어야 올린다.
  - 수신함이 `E-AGENT-003`으로 버린 프레임(`internal/adapters/postgres/receipt.go:135-157`)이 있으면 확인 카운터는 그 자리에서 멈춘다.
- **signer는 하트비트에서 같음을 검증한다.** 노드가 서명한 하트비트의 저널 카운터가 확인 카운터와 같을 때만 임대를 낸다.
  - 제품 gateway는 `GatewaySessionSigner.lease`(`gateway_signer.go:302-330`)다. 같음은 `:307`, hello 머리까지의 따라잡기는 `:308`에서 본다.
  - 다른 경로는 `agentAuthorityTx.lease`(`internal/cp/bootstrap/agent_authority.go:430-470`)의 `:444`다.
- **노드는 세션 안에서, 하트비트 응답을 기다리지 않을 때만 수락한다.**
  - 연결마다 hello → 저널 재생 → 첫 임대 → 프레임 처리 순서로 한 세션을 돈다(`internal/agent/session/session.go:65-107`).
  - 수락(`Journal.Accept`)은 세션의 프레임 처리 안에서 동기로 일어난다(`internal/agent/executor/executor.go:37-56`, `session.go:172-207`·`:263-309`). 제품 코드에 다른 수락 지점은 없다.
  - 하트비트는 저널 스냅숏을 뜬 뒤 보내고 임대 응답을 기다린다(`internal/agent/session/time.go:125-159`). 기다리는 동안 온 봉투는 수락하지 않고 미룬다(`reports.go:99-140`의 `await`·`deferFrame`).
  - 하트비트는 세션 루프의 15초 틱마다 보낸다(`session.go:173`·`:184-187`).

#### 판정

- **저널 일치 기록을 쓰는 때.** signer가 하트비트를 검증하고 임대를 내주는 거래에서 쓴다(위 두 경로). 조건은 노드가 서명한 저널 카운터와 그 거래의 확인 카운터가 같은 것이다.
  - `journal_proven_counter`는 그 카운터다.
  - `journal_proven_at`은 그 쓰기 문장의 `statement_timestamp()`다. 임대 응답을 만들기 전에 쓰므로, 노드가 수락을 다시 시작하기 전의 시각이다.
  - 쓰기 문장은 `counter`·세대(`trust_generation`·`enrollment_generation`)·`active_session_id`가 그 하트비트의 것과 같은 행만 고친다.
- **일치 기록의 뜻.** `journal_proven_at`까지 그 노드가 그 세대에서 수락한 봉투의 영수증은 모두 커밋돼 있다. 근거는 셋이다.
  - 수락은 세션의 프레임 처리 안에서만 동기로 일어난다.
  - 스냅숏부터 임대 응답까지는 수락하지 않는다. `journal_proven_at`은 그 구간 안의 시각이다.
  - 확인 카운터는 커밋한 영수증의 연속 구간이다. 그래서 같음이 검증됐으면 그 구간에 버린 프레임이 없다. 버린 프레임을 따로 기록할 필요가 없다.
- **미수락 입증의 계산.** 서명된 의도 `i`가 아래를 모두 채우면 판정 1의 미수락 입증이다.
  - `i`의 순번에 영수증이 하나도 없다. phase는 가리지 않는다.
  - 체크포인트 행의 `(agent_id, trust_generation, enrollment_generation)`이 `i`와 같다.
  - `journal_proven_at`이 `i.expires_at` + 5초보다 뒤다. 5초는 판정 1 정지의 시계 보정 잔여와 같은 값이다.

  ```sql
  NOT EXISTS (SELECT FROM work_receipts r
      WHERE (r.org_id, r.operation_id, r.step_no, r.sequence_no) = (i.org_id, i.operation_id, i.step_no, i.sequence_no))
  AND EXISTS (SELECT FROM agent_progress_checkpoints c
      WHERE (c.org_id, c.agent_id, c.trust_generation, c.enrollment_generation)
          = (i.org_id, i.agent_id, i.trust_generation, i.enrollment_generation)
        AND c.journal_proven_at > i.expires_at + interval '5 seconds')
  ```

  - **같은 저널 인스턴스.** 같은 신원 세대에서는 두 경로의 확정이 모두 다른 저널 인스턴스를 거부한다(`gateway_session.go:168-171`, `agent_authority.go:289-303`). 그래서 세대가 같으면 인스턴스도 같다.
  - **판정 1 문구와의 관계.** 「만료 뒤 hello」와 「그 hello의 저널 머리까지 기록」은 hello 뒤 첫 검증 하트비트에서 함께 성립한다. 첫 임대가 hello 머리까지의 따라잡기를 요구하기 때문이다(`gateway_signer.go:308`).
  - **연결이 유지될 때.** 끊기지 않은 노드도 하트비트마다 일치 기록을 새로 남긴다. 그래서 전달 중에 잃은 봉투도 재연결 없이 입증한다.
  - **시계.** `journal_proven_at`과 `i.expires_at`은 같은 DB 시계로 비교한다. 의도 만료도 이미 DB 시각으로 대조한다(`internal/adapters/postgres/agent_session.go:472`의 `intent.expires_at > statement_timestamp()`).
  - **등급이 바뀔 때.** 같은 세대에서 `journal_proven_at`은 DB 시계가 뒤로 가지 않으면 늘기만 하므로, 시각 조건은 한 번 채워지면 유지된다. 만료 뒤라도 그 순번의 영수증이 기록되면 등급은 그 영수증대로 바뀐다. 등급이 바뀌면 계획 적용은 결속이 달라져 `409 E-PLAN-003`이다(판정 3 「결속」).
- **hello 머리를 저장하지 않는 이유.**
  - hello 머리는 노드의 주장이다. CP가 그 머리까지 기록해야 입증이 되고, 그 시점이 곧 첫 검증 하트비트다.
  - 머리와 digest를 저장하면 「확인 카운터가 닿을 때 digest를 대조해 승격」하는 규칙이 하나 더 생긴다. 또 새 hello가 값을 덮어쓰는 동안 입증이 잠깐 사라진다.
- **세대가 바뀔 때.** 신원 세대나 저널 인스턴스를 바꾸는 쓰기는 두 열을 비운다. 일치 기록은 행의 현재 세대의 것만 둔다.
  - 해당하는 쓰기는 셋이다.
    - gateway의 일반 확정(`gateway_session.go:173-190`). 새 세대면 `counter`를 0으로 되돌린다.
    - agentAuthority 경로의 `SaveCheckpoint`(`internal/adapters/postgres/agent_session.go:278-327`). 확정과 ACK가 함께 쓴다(`agent_authority.go:350`·`:563`).
    - 만료 복귀(`carryReturnCheckpoint`, `internal/adapters/postgres/agent_replacement.go:319-330`). `counter`를 보존한다.
  - 세대와 인스턴스가 그대로인 쓰기(세션 교체·종료, ACK)는 두 열을 바꾸지 않는다.
  - 이전 세대의 의도는 미수락 입증으로 보지 않는다. 판정 1의 쓰기 주체 차단(정지 뒤)이나 노드 결과 불명이다.
- **역할과 권한.**

  | 역할 | 하는 일 | 권한 |
  |---|---|---|
  | signer | 두 열을 쓰고 비운다. | 기존 표 단위 `SELECT`·`INSERT`·`UPDATE`(청사진 `0001_init.sql:2639`) |
  | api | 해제 계획의 등급 계산과 적용 때의 결속 대조 | 열 `SELECT`를 더한다. 두 열, `step_signing_intents`의 `attempt`·`expires_at`·`trust_generation`·`enrollment_generation`, `work_receipts`의 `org_id`·`operation_id`·`step_no`·`sequence_no`·`phase`다. `counter`·서명 바이트·서명·증거 열은 열지 않는다. |
  | worker | 해제 실행(`DispatchHeldResolution`)의 재확인, 취소 정산(판정 4) | 기존 표 단위 `SELECT` |
  | backup | 덤프 | 기존 표 단위 `SELECT` |

  - api는 지금 `step_signing_intents`의 일부 열만 읽고 `work_receipts`는 읽지 못한다(청사진 `db-registry.tsv`). 그래서 등급 계산에 필요한 열을 함께 연다. 02 A.5.1의 「api는 범위 내 조회」, `signed_envelopes`의 식별 열 권한과 같은 방식이다.
  - RLS는 기존 조직 정책 `tenant_scope`·FORCE(`0001_init.sql:2282-2312`)가 덮는다. 새 정책은 없다.
- **이관.** 이름은 `0156_agent_journal_proof.sql`이다.
  - 로컬의 모든 브랜치와 원격 참조에 0156 이상의 이관이 없다. `ffb4c3c5`·`e049c4fc`·`0c3baedf`·`8be3c7b1`의 마지막은 0155다.
  - 번호는 main 통합에서 확정한다(ODP-001). 다른 과제가 먼저 0156을 쓰면 다음 번호로 옮기고, 청사진 블록 머리의 번호도 함께 바꾼다.
  - 구현 이관의 Up은 아래 청사진 블록(`0001_init.sql:4030-4040`)과 같다. Down은 제약과 두 열을 지우고(두 열의 열 권한은 열과 함께 지워진다), 나머지 열 권한 두 건을 `REVOKE`한다.

  ```sql
  -- 0156 · D-055 미수락 입증의 저널 일치 기록
  ALTER TABLE agent_progress_checkpoints
      ADD COLUMN journal_proven_counter seq_no,
      ADD COLUMN journal_proven_at timestamptz,
      ADD CONSTRAINT agent_journal_proof CHECK (
          num_nonnulls(journal_proven_counter, journal_proven_at) IN (0, 2)
          AND journal_proven_counter <= counter
      );
  GRANT SELECT (journal_proven_counter, journal_proven_at) ON agent_progress_checkpoints TO codename_api;
  GRANT SELECT (attempt, expires_at, trust_generation, enrollment_generation) ON step_signing_intents TO codename_api;
  GRANT SELECT (org_id, operation_id, step_no, sequence_no, phase) ON work_receipts TO codename_api;
  ```

  - CHECK는 두 열이 함께 있거나 함께 없게 하고, 일치 카운터가 확인 카운터를 넘지 않게 한다. `seq_no`는 0을 허용하므로 영수증이 없는 노드(카운터 0)도 일치 기록을 남긴다.
  - 세대를 바꾸는 쓰기가 두 열을 비우는 것은 구현 요건이다. CHECK는 `counter`를 일치 카운터보다 작게 쓰는 쓰기만 막는다. 일치 카운터가 0보다 클 때 `counter`를 0으로 되돌리는 확정이 여기에 든다. 나머지 세대 변경의 비우기는 T-H11이 확인한다.

### 문제 2. 완료 영수증의 유일성과 재시도

#### 현상

- **DDL.** `work_receipts_one_completion`(청사진 `0001_init.sql:1531`)은 단계마다 Completed 한 행만 둔다. 기본 키는 순번과 phase까지이고(`:1522`), 이 표에 다른 유일 제약은 없다. 의도는 attempt마다 하나다(`step_signing_intents`의 `UNIQUE (org_id, operation_id, step_no, attempt)`).
- **노드 저널은 단계 키마다 완료를 하나만 낸다.**
  - 효과 행은 `(operation, step)`마다 하나다(`internal/agent/journal/sqlite.go:33-37`).
  - Completed 뒤에 온 더 높은 attempt는 실행하지 않는다. effect 행의 attempt만 올리고 영수증 번호는 그대로 둔 채(`storeBinding`, `sqlite.go:265-268`) 같은 영수증을 다시 보낸다(`executor.go:48-53`).
  - 앞 attempt를 ResultUnknown으로 닫으면 그 attempt는 완료를 저널에 쓸 수 없다. `Finish`는 직전 영수증이 같은 순번의 Accepted일 때만 쓰기 때문이다(`sqlite.go:358-380`).
  - 재시도는 유효한 같은 신원에서만 받는다(판정 3). 그래서 같은 단계 키의 attempt들은 같은 저널로 간다.
- **CP 구현.**
  - 완료된 단계(`ErrAlreadyDone`)와 진행할 수 없는 작업(`E-WORK-002`·`E-WORK-003`)의 새 영수증을 `E-AGENT-003`으로 거부한다(`receipt.go:206-216`).
  - 작업이 보류·보고 전용·취소 중이 아니면 `checkLateBuilderReceipt`가 거부한다(`:217-224`·`:251-260`). 현재가 아닌 attempt의 영수증과, 임대가 끝난 현재 attempt의 영수증(빌더의 늦은 Completed·Rejected 말고)이 해당한다.
  - 완료 유일 색인 위반(23505)은 무효 데이터로 보지 않는다(`invalidReceiptData`, `:122-133`). 기본 키 충돌은 `ON CONFLICT DO NOTHING`이 흡수하지만 이 색인은 흡수하지 않는다. 그래서 DB 오류가 되고, 수신함은 그 프레임을 남겨 두고 계속 다시 처리한다(`:262-270`, `internal/domain/operations/receipts.go:25`).
- **결과.**
  - 재시도 해제를 적용한 뒤 노드가 앞 attempt의 Completed를 보내면 CP가 거부한다. 노드가 재시도 봉투에 같은 영수증으로 답하는 경우도 같다.
  - 그러면 확인 카운터가 그 자리에서 멈춘다.
  - 재시도 attempt의 영수증은 오지 않으므로 그 단계는 ACK 만료 뒤 다시 `Held`가 된다. 그 노드의 다른 작업 영수증도 확인되지 않는다.

#### 판정

1. **제약은 단계 단위로 둔다.** attempt 단위로 바꾸지 않는다.
   - 이 제약은 D-055 1항 「한 단계 키에는 효과가 한 번만」의 DB 표현이다.
   - 정직한 저널은 단계 키마다 Completed를 하나만 낸다. 그래서 이 제약은 정상 흐름을 막지 않는다.
   - attempt 단위로 풀면 한 단계에 완료가 둘 기록된다. 그러면 단계 정산(릴리스 진행, 노드 워터마크 `ReadWatermarks`)이 두 번 일어날 수 있다.
2. **먼저 커밋된 Completed가 그 단계의 완료다.** attempt와 관계없다.
   - 앞선 attempt의 Completed가 기록되고 단계가 아직 완료 전이면, 같은 거래에서 단계를 확인 전용으로 정산한다.
     - 단계는 현재 attempt·lease_fence로 끝낸다(`completed_at`, 임대 해제). 결과는 그 Completed로 정한다.
     - 제때 온 Completed와 같은 단계별 정산(릴리스 진행, 빌드, 라우트)을 한 번 한다. code가 있는 Completed는 같은 실패 처리를 한다.
     - 현재 attempt의 의도는 영수증 없이 단계 완료로 닫힌다. ACK 만료 검사는 완료된 단계를 세지 않는다(`db/queries/steps.sql:139-151`).
     - 노드는 그 봉투에 같은 Completed로 답하고, CP는 이를 같은 digest의 중복으로 받는다(`duplicateNodeReceipt`, `receipt.go:234-249`).
     - 임대가 끝났어도 정산한다. 감사 `operation.result-confirmed` 1건에 영수증의 attempt와 정산한 attempt를 함께 적는다.
   - 재시도 해제가 적용됐지만 아직 다시 임대하지 않았을 때도 같다. 단계를 정산하면 그 재시도 해제는 새 attempt 없이 끝난다.
   - 건너뛰기·되돌리기가 적용된 작업과 채택이 커밋된 작업은 지금처럼 기록만 한다(판정 2). 그 작업은 이미 종결됐거나 인수됐으므로, 늦은 Completed가 상태를 바꾸지 않는다.
3. **새 attempt 전에 확인한다.**
   - worker는 재시도 해제로 단계를 다시 임대하기 전에 그 단계 키의 Completed를 본다. 있으면 새 attempt를 내지 않는다. 단계가 아직 완료 전이면 2의 정산을 한다.
   - signer는 그 단계 키에 Completed 영수증이 있으면 attempt+1에 서명하지 않는다. Rejected 증명과 재시도 해제 증명(R-H4)에 모두 적용한다. signer는 `work_receipts`를 이미 읽는다(청사진 `0001_init.sql:2634-2636`).
   - 확인과 늦은 Completed가 엇갈려 새 attempt가 서명돼도 효과는 한 번이다. 노드 저널은 그 봉투를 Completed에 결속하고 같은 영수증을 다시 보낸다.
4. **늦은 비완료 영수증은 기록만 한다.** 서명과 의도 결속이 맞으면 아래도 기록하고, 상태는 바꾸지 않는다.
   - 앞선 attempt의 Accepted·ResultUnknown·Rejected
   - 완료된 단계의 영수증, 끝난 작업의 영수증
   - `E-AGENT-003`은 서명이나 결속이 틀린 증거에만 쓴다(`receipts.go:25`).
5. **두 번째 Completed는 무효 증거다.**
   - Completed가 이미 있는 단계 키에 다른 순번의 Completed가 오는 일은 정직한 저널에서 생기지 않는다.
   - `work_receipts_one_completion` 위반(23505)을 `E-AGENT-003`으로 바꾸고 기존 감사(`agent.receipt` 거부, `db/queries/queue.sql:87-89`)를 남긴다. DB 오류로 두어 수신함이 끝없이 다시 처리하게 하지 않는다.
   - 그 에이전트의 확인 카운터는 그 자리에서 멈추고, 그 신원의 저널 일치 기록도 더는 새로 쓰이지 않는다. 이것은 의도한 실패 닫힘이다. 운영자는 신원 교체(D-054)로 푼다.
6. **효과 한 번의 원칙.**
   - 노드는 단계 키마다 효과 행 하나를 둔다. Completed 뒤에는 다시 실행하지 않고, 실행 중인 attempt가 있으면 펜스한다(R-H5).
   - CP는 단계 키마다 Completed 행 하나를 둔다(색인). 정산은 단계 잠금 안에서 완료 전인 단계에만 한 번 한다. 새 attempt 전에는 Completed를 확인한다(3).
   - 그래서 「앞선 attempt의 늦은 Completed」와 「새 attempt」가 둘 다 효과를 내는 경로는 없다.

### 구현 요건(보강)

| 번호 | 범위 | 시점 |
|---|---|---|
| R-H7 | 저널 일치 기록: 이관 0156, signer의 기록과 비움, api·worker의 등급 계산 | R-H2와 함께(병합 뒤 첫 과제). T-H3의 전제다. |
| R-H8 | 영수증 기록: 검증한 영수증을 버리지 않음(문제 2의 4), 두 번째 Completed(5) | R-H1과 함께 |
| R-H9 | 확인 전용 정산(2)과 새 attempt 전 확인(3) | R-H4·R-H5와 함께(알파 RC). 그 전에는 서명된 단계에 새 attempt가 생기지 않는다. |

- **R-H1의 「미수락 입증」 항목은 R-H7로 바꾼다.** 처음 판정은 hello 머리를 CP가 이미 가진 값으로 보았지만, 실제로는 signer 메모리에만 있다.
- **고칠 곳.** `0c3baedf`와 `8be3c7b1`에서 같다.
  - `recordNodeReceipt`의 `ErrAlreadyDone`·`E-WORK-002`·`E-WORK-003` 거부(`receipt.go:206-216`)와 `checkLateBuilderReceipt`의 거부(`:251-260`)는 R-H8에 어긋난다. 검증한 영수증은 기록하고, 상태를 바꿀지는 문제 2의 2·4로 가린다. 빌더 단계는 지금의 늦은 터미널 영수증 규칙(`builderReceiptAction`)을 따르되, 거부 대신 기록만 한다.
  - `persistNodeReceipt`(`:262-270`)는 `work_receipts_one_completion` 위반을 `E-AGENT-003`으로 바꾼다(R-H8).
  - `canConfirmHeldResult`(`:309-325`)는 해제 주장 사건(`example.codename.deployment.retry`)이 있으면 확정하지 않는다. 이 사건은 `claimHeldResolution`이 재시도뿐 아니라 모든 해제에 남긴다(`8be3c7b1` `deployment_holds.go:489-508`). 같은 단계 키 재시도의 주장은 이 조건에서 뺀다(R-H9). 건너뛰기·되돌리기와 digest가 바뀐 `risk-escalated` 재시도의 주장은 지금처럼 기록만 한다.
  - 지금의 재시도 디스패치는 부모를 `Queued`로 되돌린다(`resumeHeldParent`, `8be3c7b1` `held_resolution.go:177-227`). 같은 단계 키 재시도도 이렇게 하면, 그 뒤의 늦은 Completed는 위의 비현재·임대 만료 경로에서 R-H9대로 정산한다.
  - signer가 `HeldRetryProof`(`8be3c7b1` `attempts.go:50-60`)를 채우는 거래와 Rejected 증명 경로는 그 단계 키에 Completed가 있으면 attempt+1에 서명하지 않는다(R-H9).
- **동기화 요청.** 0156을 넣는 커밋에서 아래를 함께 한다. 0155 때와 같다([deploy-serialization 보강](deploy-serialization.md#보강2026-12-05-r-t2-이관-0155-대조)).
  1. `./db/migrations/sync-blueprint sync <ROOT>/final/blueprint`로 청사진 사본과 `blueprint.sha256`을 맞춘다. 적용된 `db/migrations/0001_init.sql`은 바뀌지 않는다.
  2. `db/verification/recheck-all-migrations.sh`(`8be3c7b1` `:52-65`)에 0152~0155와 같은 절 규칙을 더한다. 이 규칙이 없으면 0156 블록이 0155 절에 섞이고, 0156이 없는 참조와 비교할 때 실패한다.

     ```bash
     journal_proof=0
     if has_migration agent_journal_proof; then journal_proof=1; fi
     awk ... -v journal_proof="$journal_proof" '
         /^-- 0156 · D-055 / { journal_section++; omit = !journal_proof }
         END { if (... || journal_section != 1 || down != 1) exit 1 }
     ```

### 시험 요건(보강)

| 번호 | 경우 | 기대 |
|---|---|---|
| T-H11 | 연결을 유지한 노드에 봉투만 닿지 않게(gateway에서 버림) 해 `Held(result-unknown)`를 만든다. 만료+5초 뒤의 검증 하트비트를 막았다가 푼다. | 정지 뒤라도 그 하트비트 전에는 건너뛰기가 `422 E-REQ-006`이고, 하트비트 뒤에는 202다. 그사이 그 노드의 영수증 프레임 하나가 서명 변조로 버려지면 확인 카운터가 멈춰 입증이 성립하지 않으므로 422다. 세대를 바꾸는 세 쓰기는 두 열을 비우고, 이전 세대의 의도는 미수락 입증이 아니다. api는 두 열을 읽고 쓰지 못한다. |
| T-H12 | 노드가 attempt 1을 완료한 뒤 영수증을 보내기 전에 끊어 `Held`를 만들고 재시도 해제를 적용한다. (a) 다시 임대하기 전에 재연결한다. (b) attempt 2를 서명한 뒤 재연결한다. | (a) attempt 2의 의도와 서명은 0건이다. 단계는 attempt 1의 Completed로 완료되고 작업은 다음 단계로 간다. (b) 노드는 attempt 2 봉투에 attempt 1의 Completed로 답하고, 단계는 attempt 2로 확인 전용 정산된다. 두 경우 모두 Completed 행 1, 외부 효과 한 벌, `operation.result-confirmed` 1건이고, 확인 카운터가 노드 머리까지 오른다. |
| T-H13 | 영수증 거부 회귀 | 완료된 단계에 앞선 attempt의 ResultUnknown·Rejected를, 끝난 작업에 늦은 Accepted를 보내면 모두 기록되고 상태는 그대로이며 확인 카운터가 오른다. 같은 단계 키에 다른 순번의 Completed(시험 서명)를 보내면 `E-AGENT-003`과 감사 `agent.receipt` 거부 1건이고 수신함에 남지 않는다. Completed가 있는 단계 키의 attempt+1 서명은 0건이다. |

T-H11은 T-H3과, T-H12·T-H13은 T-H4와 함께 06 CH-22에 더한다.

### 정본 반영(보강)

| 파일 | 위치 | 내용 |
|---|---|---|
| `blueprint/schema/0001_init.sql` | `-- +goose Down` 앞(4030-4040행) | 승인 블록 `-- 0156 · D-055 미수락 입증의 저널 일치 기록`(위 본문) |
| `blueprint/verification/db-registry.tsv` | `agent_progress_checkpoints`·`step_signing_intents`·`work_receipts` 행 | api 열 권한 |
| 02 | §4.2.1 보류 문단, A.5.1 「실행·펜스·관측」·「노드 신원·봉인」 | 미수락 입증의 계산, 같은 단계 키의 Completed, 권한 |
| 06 | CH-22 | T-H11~T-H13 |
| 12 | §7 «보류 사유별 해제», 부록 C 검증 기록 | 저널 일치 기록과 등급 입력, 확인 전용 정산, 두 번째 Completed, 새 attempt 전 확인, 영수증 기록, 0156 검증 |
| 00 | D-055 보강·상태 줄·색인·B.3 | 같은 요지 |

OpenAPI·와이어·오류 원장·05는 바꾸지 않는다. `E-AGENT-003`과 감사 `agent.receipt`·`operation.result-confirmed`는 이미 있다.

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 | 구현 고정 위치 |
|---|---|---|---|
| `blueprint/schema/0001_init.sql` | `5850b8d2e060cbf647f8ca9e9f3307139d9a5b76c218ddae1ab81a93aca17ed5` | `35a5ec292ef8d357b9620957ff6952499d7e3ed79463199bb858b599c921474c` | `db/migrations/blueprint.sha256` 1행(`db/schema/0001_init.sql`) |
| `blueprint/verification/db-registry.tsv` | `b3e6161aa26758653db23792280afae4d2afbf8d772fec52fbe38dce7e2baa4c` | `5e5080dfa9aaba6b7010cc054a13cd59907ee26f3ba008dd5e0f2507bcc7ef0a` | 같은 파일 13행(`test/integration/postgres/testdata/db-registry.tsv`) |

이전 값은 `0c3baedf`·`8be3c7b1`의 `blueprint.sha256`과 같다. 다른 고정 파일과 `openapi.yaml`은 그대로다.

### 참고(비차단)

- **D-057 해제 뒤의 확정.** `cp-history-regressed` 잠금 중에는 영수증을 기록만 한다(판정 2). 잠금을 푼 뒤 작업의 원래 상태가 `Held(result-unknown)`이면, 그동안 기록한 영수증으로 판정 2의 확정을 한 번 다시 본다. 새 영수증이 오기를 기다리지 않는다. R-H1과 함께 구현하면 된다.
- **미실행 입증의 자동 재발급.** 앞 「참고」의 「signer에 미수락 증명이 없어」는 0156 뒤에는 맞지 않는다. signer가 저널 일치 기록을 직접 쓰므로 미수락 입증을 확인할 수 있다. 자동 재발급은 여전히 별도 과제이고, 이 보강은 그것을 열지 않는다.
- **세대를 넘는 일치 기록.** 만료 복귀는 저널을 이어 쓴다(`counter` 보존). 그래서 복귀 뒤의 일치 기록은 이전 세대의 수락까지 덮는다. 이것을 이전 세대 의도의 입증에 쓰려면 일치 기록에 저널 연속성을 결속해야 한다. 지금은 세대로만 결속하므로 그런 의도는 쓰기 주체 차단으로 푼다. 필요해지면 별도 과제로 연다.

### 검증(보강)

구현 코드와 시험은 돌리지 않았다. 정본 DDL은 PostgreSQL에서 확인했다.

- **인용 대조.** 위 줄 번호를 `0c3baedf` 원문과 맞췄다. `7d92aced`·`ceddd4fb`·`8be3c7b1`과의 차이는 `git diff --name-only`로 보고, 바뀐 `sqlite.go`·`agent_authority.go`·`attempts.go`·`work.go`·`deployment_holds.go`·`held_resolution.go`·`releases.go`는 해당 줄을 읽었다. `db/migrations`·`db/verification`은 바뀌지 않았다.
- **노드의 수락 지점.** `internal/agent`에서 하트비트를 만드는 곳은 `time.go:134` 하나다. `Journal.Accept`를 부르는 제품 코드는 `executor.go:48` 하나다.
- **체크포인트 쓰기.** `internal/adapters/postgres`에서 `agent_progress_checkpoints`를 고치는 문장을 모두 찾았다. 세대·저널 인스턴스·카운터를 바꾸는 것은 위 셋과 `advance`(같은 세대의 카운터 증가)뿐이다.
- **이관 번호.** 로컬의 모든 브랜치와 원격 참조의 `db/migrations`에 0156 이상이 없다(`git for-each-ref`·`git ls-tree`).
- **정본 PostgreSQL 재검증.** 고정 digest의 PostgreSQL 18.7과 goose v3.30.2로 `recheck-postgres.sh`를 돌렸고 종료 코드는 0이다.
  - Up→Down→Up 뒤 업무 표 141개 모두 RLS·FORCE였고 복합 FK는 241개였다.
  - 조건부 쓰기 역할·표 133쌍, 등록 TSV 차이 0, 02 A.5.1의 업무 141개·River 5개 대조, BP4 이관 재현, 덤프·복원 147표의 행 수 일치, River 판정이 통과했다.
- **0156 직접 시험.** 같은 이미지의 일회용 DB에 정본 DDL과 QA seed를 올려 확인했다.
  - CHECK: 일치 카운터가 카운터와 같으면 성공했다. 카운터보다 크거나, 한 열만 비우거나, 비우지 않고 카운터를 0으로 되돌리면 `23514`였다. 비우며 카운터를 0으로 되돌리는 것과 카운터 0의 일치 기록은 성공했다.
  - 권한: api는 두 열·의도 등급 열·영수증 식별 열을 읽었다. api의 두 열 쓰기, `counter` 읽기, 영수증 서명·`attempt` 읽기, 영수증 쓰기는 `42501`이었다. signer는 두 열을 썼다. worker는 읽기만 되고 쓰기는 `42501`이었다.
  - goose Down 뒤 Up이 성공했다.

## 보강(2026-12-05): Accepted만 온 봉투와 앞 attempt의 Rejected

입력은 보류 해제 구현 검증(held-resolution-verify)의 F-4·F-7이다. 구현 브랜치는 `integ/held-resolution` `da19829d`이고, 기준은 `integ/main-next` `e049c4fc`다. 줄 번호는 따로 적지 않으면 `da19829d` 기준이다. 읽기 전용(`git show`·`git grep`·`git log`)으로 대조했다.

1. **F-4.** 판정 R-H1은 「60초 ACK 만료는 그대로」다. 구현은 Accepted만 온 봉투도 서명 60초 뒤 보류로 센다. `RunBuild`는 단계 기한 안이면 세지 않는다.
2. **F-7.** 재시도는 같은 단계의 앞 attempt가 Rejected로 확정돼 있으면 `422 E-REQ-006`이다.

F-2(전제 미충족을 계획 단계의 `422 E-REQ-006`으로)는 판정 3 「거부 응답」대로 구현에서 고친다. 이 절은 다루지 않는다.

### 결론

1. **F-4: Accepted만으로는 ACK가 아니다. 구현의 방향을 정본에 적는다.**
   - 12 §7 「ACK가 60초 없거나」의 ACK는 그 봉투의 Completed·Rejected·ResultUnknown 영수증이다.
   - Accepted는 실행 중이라는 뜻이므로 그 봉투의 정지까지만 ACK로 본다. 그래서 Accepted만 온 봉투는 서명 60초와 그 봉투의 정지가 모두 지난 뒤 보류한다. 영수증이 없는 봉투는 지금처럼 서명 60초에 보류한다.
   - `RunBuild`의 예외(단계 기한까지)는 이 규칙의 한 경우다. 구현은 그 예외를 정지 식 하나로 넓힌다(R-H10). 지금의 봉투 만료 상한에서 노드 작업은 동작이 같다.
2. **F-7: 앞 attempt의 Rejected는 재시도를 막지 않는다. 구현을 고친다.**
   - Rejected는 시작 전 거부라 효과가 없다(12 §6.2). 노드 저널과 signer가 attempt+1을 받는 원래 근거이기도 하다.
   - 재시도 전제에서는 Rejected로 확정된 의도를 뺀다. Completed는 attempt와 관계없이 막는다(R-H9). 재시도는 그 단계의 최신 attempt에 결속하고, 그 attempt의 신원이 유효해야 한다(R-H11).
   - 엄격한 쪽을 두면 「앞 attempt는 Rejected, 최신 attempt는 노드 결과 불명」에서 재시도와 건너뛰기·되돌리기가 함께 막힌다. 그러면 에이전트 교체만 남는다.
3. **결정 기록은 뒤집지 않는다.**
   - F-4는 D-055 2항의 「ACK를 잃은 단계」를 정하는 해석이다. 판정 2의 「60초 ACK 만료는 확정을 기다리는 시한」과 맞는다. 판정 R-H1의 「ACK 만료는 그대로」만 이 보강으로 고친다.
   - F-7은 D-055 보강(2026-12-05, 보류 사유별 해제 경로)의 재시도 전제 「미결 의도가 미수락 입증이거나 유효한 신원의 노드 결과 불명」에서 효과 없음이 확정된 Rejected만 뺀다. 거부 범위를 좁히는 해석이고, 3항의 「사람이 재시도·건너뛰기·되돌리기 중 하나를 고른다」에 맞춘다.
   - 노드 쪽 60초(D-055 4항, CP의 ACK가 없으면 새 효과를 시작하지 않음)는 바뀌지 않는다.

### 문제 F-4. Accepted만 온 봉투

#### 현상

- **기준.** `e049c4fc`의 `ExpiredAcknowledgements`(`db/queries/steps.sql:139-151`)는 그 봉투의 영수증이 하나라도 있으면 보류하지 않았다. Accepted도 같았다.
- **구현.** `b0ac4620`이 조건을 바꿨다(`steps.sql:147-161`).
  - Accepted가 아닌 영수증만 ACK로 센다.
  - `RunBuild`는 `expires_at` + 20분 5초 전이면 Accepted도 ACK로 센다.
  - 보류는 `HoldUnacknowledged`(`internal/adapters/postgres/acknowledgements.go:14`)가 한다.
- **기준에서 생기던 일.** Accepted는 단계를 정산하지 않는다(`receipt.go:224`). 노드가 Accepted를 보낸 뒤 사라지면 결과 영수증이 오지 않는다.
  - ACK 만료 검사도 그 봉투를 세지 않는다. 그래서 작업은 보류되지 않고 진행 중으로 남는다.
  - 보류 해제는 `Held`만 받는다. 그래서 앱 직렬화(D-056 해석) 아래에서 그 앱이 출구 없이 막힌다.
- **시각.**
  - 노드 작업의 봉투 만료는 서명 + 45초, 단계 임대, 키 만료, 노드 세션 임대 가운데 이른 값이다(`internal/cp/signer/work.go:445`). 세션 임대는 두 경로 모두 25초다(`internal/cp/bootstrap/gateway_signer.go:27`·`:178`·`:319`, `agent_authority.go:278`). 그래서 만료는 서명 + 25초 안이고, 정지(만료 + 35초)는 서명 + 60초 안이다.
  - 에지 서명의 만료는 서명 + 45초, 단계 임대(30초, `dispatch.go:20`), 자격 만료 가운데 이른 값이다(`edge_signing.go:18`·`:46`). 정지는 서명 + 65초까지 간다.
  - 정본은 봉투 TTL을 기본 45초·최대 60초로 둔다(12 §6.2 5항). 세션 임대로 줄이는 것은 구현의 선택이다. 정본 값으로는 정지가 서명 + 95초까지 갈 수 있다.

#### 판정

1. **ACK의 뜻.** 12 §7 「ACK가 60초 없거나」의 ACK는 그 봉투의 Accepted가 아닌 영수증(Completed·Rejected·ResultUnknown)이다. 영수증별 정산은 지금과 같다. ResultUnknown은 그 자리에서 `Held(result-unknown)`다.
   - D-055 2항의 「ACK를 잃은 단계」는 결과 응답을 잃은 단계다. QA2-003과 CH-22가 걱정한 것도 「효과 커밋 직후 ACK 유실」이다.
   - Accepted는 수락만 알리고 결과를 알리지 않는다. 판정 1도 Accepted만 있는 의도를 노드 결과 불명으로 본다.
2. **Accepted의 시한.** Accepted만 온 봉투는 서명 60초와 그 봉투의 정지가 모두 지난 뒤 보류한다. 정지는 판정 1과 같은 식이다. 만료에 실행 한도와 5초를 더하므로 Apply는 만료 + 35초, `RunBuild`는 만료 + 20분 5초다.
   - 정지 전에는 노드가 아직 실행 중일 수 있다. 이때 보류해도 해제는 정지 뒤에만 받으므로 얻는 것이 없다. 정상 완료가 `Held`를 잠깐 거쳐 감사 `operation.result-confirmed`를 남길 뿐이다.
   - 정지 뒤에는 그 의도가 노드 결과 불명이다. 이때 보류하지 않으면 위의 막힘이 생긴다.
   - `RunBuild`의 예외는 이 규칙의 `RunBuild` 경우다. 따로 두지 않는다.
3. **보류 뒤.** 늦게 온 Completed·Rejected는 판정 2대로 정산하고 보류를 벗어난다. 사람의 해제가 아니다.
4. **구현을 판정 R-H1대로 되돌리지 않는 이유.** Accepted를 ACK로 세면 위의 막힘이 돌아온다. 정지 뒤 Accepted만 있는 의도를 잡는 다른 경로를 새로 만들어야 하고, 그 경로는 이 규칙과 같아진다.

### 문제 F-7. 앞 attempt의 Rejected와 재시도

#### 현상

- **구현.** `readHeldIntentEvidence`(`internal/adapters/postgres/held_evidence.go:49-93`)는 완료 전 단계의 의도마다 등급을 매긴다. Completed와 Rejected를 함께 `confirmed`로 센다(`:53-58`). 의도는 attempt마다 하나다(`step_signing_intents`의 `UNIQUE (org_id, operation_id, step_no, attempt)`).
- **재시도 검사.** `reviewHeldIntents`(`:139-168`)의 재시도 분기는 `confirmed`인 의도가 하나라도 있으면 `422 E-REQ-006`이다(`:150`). 결속은 마지막 의도, 곧 최신 attempt다(`:153`).
  - signer의 재확인(`signing_held_retry.go:44`)과 해제 적용의 재확인(`held_resolution.go:291` → `deployment_holds.go:146`)도 같은 함수를 쓴다.
- **판정 문구.** 판정 3의 재시도 전제는 「미결 의도가 모두 미수락 입증이거나 유효한 신원의 노드 결과 불명이다」다.
  - 판정 1은 「보류 단계와 그 뒤 미완료 단계의 서명된 의도」에 등급을 매기고, 확정도 그 등급의 하나로 둔다. 그래서 구현은 확정이 하나라도 있으면 막는 쪽으로 읽었다.
  - 검증은 「미결」을 확정 밖으로 읽었다. 두 읽기가 모두 문구에 맞으므로 여기서 정한다.
- **생기는 경우.**
  - Apply 넷(`EnsureRevision`·`RetireRevision`·`SetReplicas`·`ApplyRoute`)의 Rejected는 같은 단계의 새 attempt를 내지 않고 실패로 정산한다(`steps.go:356`의 `settleStepResult`, 롤아웃은 `rollout_receipt.go:271-287`). 그래서 같은 단계에서 Rejected 뒤에 attempt가 오르는 길은 재시도 해제뿐이다.
  - 예: 노드가 attempt 1을 시작 전에 거부했는데 끊김으로 영수증이 늦다. ACK 만료로 보류되고, 정지 뒤 재시도로 attempt 2를 낸다. attempt 2도 Accepted만 오거나 ResultUnknown이다. 재연결로 attempt 1의 Rejected가 기록된다.
  - `RunBuild`의 `E-RUN-002` 거부 뒤 5분 재시도는 같은 단계의 attempt+1이다(`prepare_runbuild.go:92`). 다만 `RunBuild`는 재시도 해제를 받지 않는다(`heldAction`, `held_evidence.go:185`, 판정 3 「단계 종류별 예외」).
  - Docker 이미지 받기의 `E-RUN-002` 재시도는 다른 단계 번호로 낸다(`rollout_receipt.go:118-131`, `internal/platform/work/pull_step.go:12-36`). 같은 단계가 아니다.
- **결과.** 위 예에서 재시도는 attempt 1 때문에 `422 E-REQ-006`이다. 건너뛰기·되돌리기는 attempt 2(노드 결과 불명) 때문에 `422 E-REQ-006`이다.
  - 출구는 에이전트 교체 뒤의 건너뛰기·되돌리기뿐이다.
  - attempt 2가 미수락 입증이면 건너뛰기·되돌리기는 열린다. 검증 F-7의 「열려 있다」는 이 경우다.

#### 판정

1. **Rejected로 확정된 의도는 재시도 전제에서 뺀다.** attempt와 관계없다.
   - Rejected는 시작 전 거부다(12 §6.2, 판정 1 표). 그 attempt로는 효과가 없었고 더 생기지 않는다. 미수락 입증보다 강한 「효과 없음」 증거다.
   - 노드 저널은 Rejected 뒤의 attempt+1을 원래부터 받는다(G6). signer도 직전 attempt의 Rejected를 attempt+1의 근거로 받는다(판정 3 「재시도의 실행」).
2. **나머지 전제는 그대로다.**
   - 모든 의도의 정지가 지났다.
   - 의도가 보류 단계 하나의 것이다.
   - 그 단계 키에 Completed가 없다. attempt와 관계없이 막는다(R-H9). 보통은 판정 2와 R-H9의 정산이 먼저 일어난다.
   - Rejected를 뺀 나머지 의도가 모두 미수락 입증이거나 유효한 신원의 노드 결과 불명이다.
   - 대상 에이전트가 동작별 최소 제품 마이너 이상이다(R-H5).
3. **재시도는 최신 attempt에 결속한다.**
   - signer는 해제 증명을 직전 attempt에 결속해 확인한다(R-H4, `held_evidence.go:200`의 `appliedHeldRetry`, `:221`의 `insertHeldRetryIntent`). 그래서 결속은 등급과 관계없이 그 단계의 최신 attempt다.
   - 최신 attempt의 신원은 유효해야 한다. 최신 attempt가 Rejected여도 같다. 유효하지 않으면 서명에서 막히므로 계획에서 `422 E-REQ-006`으로 거부한다.
   - 의도가 모두 Rejected이면 판정 2로 보류를 벗어난다. 해제 대상이 아니다.
4. **건너뛰기·되돌리기의 전제는 바뀌지 않는다.** Rejected는 지금처럼 확정으로 받는다.
5. **엄격한 쪽을 버린 이유.** 판정 3은 유효한 신원의 노드 결과 불명에 재시도를 출구로 두었다([근거](#근거) 「노드 결과 불명에서 건너뛰기·되돌리기를 막는 이유」). 엄격한 쪽은 효과 없는 앞 attempt 때문에 그 출구를 닫는다. 드문 경우라도 에이전트 교체를 강요할 이유가 없다.

### 구현 요건(보강 F-4·F-7)

| 번호 | 범위 | 시점 |
|---|---|---|
| R-H10 | ACK 만료 검사에서 Accepted의 시한을 정지로 둔다(F-4). | 낮음. 병합 비차단이고, F-2 수정과 같은 묶음이면 된다. |
| R-H11 | 재시도 전제에서 Rejected를 빼고, 최신 attempt에 결속한다(F-7). | 위와 같다. |

- **R-H10.** `ExpiredAcknowledgements`(`steps.sql:157-160`)의 Accepted 조건을 아래로 바꾸고 sqlc 생성 코드를 다시 만든다. 정지 식은 `readHeldIntentEvidence`의 것(`held_evidence.go:70-71`)과 같다.

  ```sql
      AND NOT EXISTS (SELECT FROM work_receipts AS r
          WHERE (r.org_id, r.operation_id, r.step_no, r.sequence_no) = (e.org_id, e.operation_id, e.step_no, e.sequence_no)
            AND (r.phase <> 'Accepted' OR clock_timestamp() < i.expires_at + CASE WHEN i.authorized_action = 'RunBuild'
                THEN interval '20 minutes 5 seconds' ELSE interval '35 seconds' END))
  ```

  - 노드 작업의 봉투는 서명 + 25초 안에 만료하므로 이 검사의 동작이 지금과 같다. 에지 서명 봉투만 보류가 최대 5초 늦어진다.
  - 라우트 작업의 임대 만료 보류(`holdExpiredEdgeSteps`, `acknowledgements.go:70`)는 기준에도 있던 따로의 검사다. 바꾸지 않는다.
- **R-H11.**
  - 등급 계산(`held_evidence.go:53-58`)에서 Completed와 Rejected를 가를 수 있게 한다. 등급 이름을 나누든 영수증 phase를 함께 싣든 상관없다. 검토 표시는 둘 다 「확정」이다(`describeHeldIntents`).
  - `reviewHeldIntents`의 재시도 분기는 Rejected로 확정된 의도를 건너뛰고, Completed가 있으면 거부한다. 결속은 그 단계의 마지막 의도로 정하고, 그 의도의 신원을 확인한다.
  - `fenceQuarantinedHeldIntents`(`:113-137`)의 확정 비교도 두 경우를 함께 본다.
  - signer의 재확인과 해제 적용의 재확인은 같은 함수를 쓰므로 함께 바뀐다.

### 시험 요건(보강 F-4·F-7)

| 번호 | 경우 | 기대 |
|---|---|---|
| T-H14 | Apply 의도의 만료를 서명 + 40초로 둔 고정 행에 Accepted만 기록한다. | 서명 60초에는 보류하지 않고, 정지(만료 + 35초) 뒤의 검사에서 `Held(result-unknown)`다. 영수증이 없는 봉투는 서명 60초에 보류한다. ResultUnknown이면 바로 보류한다. 보류 뒤 Completed가 오면 판정 2대로 정산하고 감사 `operation.result-confirmed`는 1건이다. `RunBuild`의 기한 시험은 그대로 통과한다. |
| T-H15 | attempt 1의 Rejected를 늦게 기록하고, attempt 2는 Accepted만 둔 보류 | 정지 뒤 재시도 계획은 201이다. 적용 뒤 attempt 3이 attempt 2에 결속해 서명된다. 건너뛰기·되돌리기는 `422 E-REQ-006`이다. attempt 2를 미수락 입증으로 바꾸면 셋 다 받는다. 어느 attempt든 Completed가 있으면 재시도를 받지 않는다. 최신 attempt의 신원이 바뀌었으면 재시도는 `422 E-REQ-006`이다. |

T-H14는 T-H1과, T-H15는 T-H4와 함께 06 CH-22에 더한다.

### 정본 반영(보강 F-4·F-7)

| 문서 | 위치 | 내용 |
|---|---|---|
| 12 | §7 ACK 문장(1679행), «보류 사유별 해제»의 사유별 전제(1687행)와 재시도 실행(1688행) | ACK의 뜻과 Accepted의 시한, 재시도 전제의 Rejected 제외와 최신 attempt 결속 |
| 02 | §4.2.1 보류 문단 | 같은 요지 |
| 06 | CH-22 | T-H14·T-H15 |
| 00 | D-055 보강·상태 줄·색인·B.3 | 같은 요지 |

OpenAPI·와이어·DDL·등록부·오류 원장·05는 바꾸지 않는다. 이 판정의 R-H1 「ACK 만료」 항목과 판정 3 표의 `result-unknown` 재시도 칸에 이 절을 가리키는 문장을 더했다.

### 검증(보강 F-4·F-7)

구현 코드와 시험은 돌리지 않았다.

- **인용 대조.** 위 줄 번호를 `da19829d`·`e049c4fc` 원문과 맞췄다. ACK 만료 조건을 바꾼 커밋은 `git log -S`로 `b0ac4620` 하나임을 확인했다.
- **봉투 만료 상한.** signer의 `makeEnvelope`(`work.go:443-449`), gateway 세션 임대, 에지 서명, 단계 임대의 상수와 호출부를 읽었다.
- **같은 단계의 Rejected 뒤 attempt.** `settleStepResult`, 롤아웃의 Rejected 처리, `checkRejectedBuildLease`, Docker 받기 재시도의 단계 번호(`pull_step.go`)를 읽었다.
- **새 HEAD.** 작성 중 구현 브랜치가 `1b5fc584`로 나아갔다(F-2 수정과 경계 시험). 인용한 파일 가운데 `deployment_holds.go`만 바뀌었다. `risk-escalated` 재시도 검토에 3줄(`:173-175`)이 더해졌고, 인용한 `:146`은 그대로다. `held_evidence.go`·`steps.sql`·`acknowledgements.go`·`held_resolution.go`·`signing_held_retry.go`는 `git diff --quiet`로 같았다.
- **정본 검사.** 고친 다섯 문서의 표·링크 검사와 문서 안 앵커 131건이 모두 통과했다. OpenAPI 계약 검사는 종료 코드 0, CLI·MCP 패리티는 134개 작업으로 통과했다. 동결 해시 파일, 청사진, `design/`·`design-gpt/`·`research/`는 바뀌지 않았다.
