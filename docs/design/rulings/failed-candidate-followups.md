# 실패 후보 정리 후속 판정(M7·M6·M1·E2E-06 근거)

- 일자: 2026-12-08
- 요청: 실패 후보 정리 후속 구현(브랜치 `fix/failed-candidate-followups`, 커밋 `693fde7b`·`bbbac006`·`26a983a6`)이 남긴 판정 질문 셋과 E2E-06 판정 R-1의 근거 문제
- 근거 문서: [E2E-09 판정](e2e09-failed-candidate-retire.md) R-3·R-5·R-6, 후속 재검증 1차 M1·M6·M7, [E2E-06 판정](e2e06-manifest-problem.md) R-1
- 차이 기록: `failed-candidate-followups.diff`

## 결론

1. **M7 정책 변경 뒤 정리.** 실패 후보 정리의 `RetireRevision`은 `policy-changed`로 보류하지 않는다. `signer`는 봉투의 정책 세대를 서명할 때 그 노드 세션의 유효 `SessionLease`에 결속된 세대로 정한다. 다음 롤아웃의 잔여 회수(3번)도 같다. 같은 작업의 다른 단계는 지금처럼 `policy-changed`로 멈춘다.
2. **M6 에지 관측 기한.** 기한은 30초다. 근거는 `SessionLease`의 최대 유효기간(02 §5.2, 12 §6.2)이다. 서비스의 라우트 가운데 하나라도 관측이 30초를 넘으면 그 슬롯은 관측 없음이다. 서빙으로도 제외로도 표시하지 않는다.
3. **M1 잔여 회수의 단계 배정.** 5단계 배치와 별도 정리 작업은 쓰지 않는다. 다음 롤아웃은 대상의 논리 `Prepare`로 해석하는 별도 물리 단계 띠로 잔여를 걷는다. 사설 풀 단계 띠와 같은 방식이다. 롤아웃 보존 목록(`Retained`)의 원소에 재시작 순번과 만든 작업을 더한다. 이것은 롤아웃 체크포인트 JSON의 확장이고 DDL이 아니다. K(R-5)는 같은 작업의 정리에 계획 `Retire` 단계를 쓰고, 잔여에는 같은 띠를 쓴다.
4. **E2E-06 R-1 근거.** `resource_observations`는 근거로 쓰지 않는다. 판정 범위 밖이 아니라 근거로서 맞지 않는다. CP가 Docker 후보의 미준비 서명 보고를 받아 `rollout_workload_evidence`에 저장하도록 바꾼다. 와이어·DDL은 바꾸지 않는다.

새 결정 번호는 없다. OpenAPI·와이어·정규 벡터·DDL·등록부·오류 원장은 바꾸지 않는다.

## 근거로 본 것

### 커밋

| 커밋 | 내용 | 이 판정과의 관계 |
|---|---|---|
| `693fde7b` | 결손 보기(`assignment_serving.go`)가 서비스의 모든 라우트에 에지 관측이 있을 때만 슬롯 행을 만든다 | M6의 절반. 관측 기한은 「정본 값 없음」으로 남겼다 |
| `bbbac006` | 정리 중 작업이 실패 단계를 유지한다(M5). 단계 시작 권한 확인이 정리를 보류하지 않고, `signer`가 원 승인과 현재 권한을 나눈다 | M5 완료, M7 일부 |
| `26a983a6` | 주체가 폐기돼도 예약 확인이 정리를 통과시킨다. 정책 변경은 `worker`와 `signer` 모두에서 보류를 유지한다 | M7의 남은 질문 |

### 코드 사실(`26a983a6`)

- **노드의 세대 대조.** `internal/agent/executor/executor.go:63`의 `matches`는 `w.PolicyGeneration == cp.PolicyGeneration`을 요구한다. 어긋나면 저널 수락 전에 `ErrWorkDenied`다. 그래서 수락 세대로 서명한 정리는 정책이 바뀐 노드에서 받지 않는다.
- **서명 질의의 세대 조건.** `internal/adapters/postgres/signing_step.go:231-232`는 `o.policy_generation = greatest(org.policy_generation, env.policy_generation)`을, `:265`는 `intent.policy_generation = o.policy_generation`을 요구한다. `step_signing_intents.policy_generation`은 `operations`를 참조하지 않는 일반 열이다. 그래서 정리 의도를 다른 세대로 기록해도 DDL이 필요 없다.
- **보류 예외.** `rollout_approval.go:180`의 `discardMaySkipHold`는 수락 세대와 현재 세대가 같을 때만 정리가 보류를 지나가게 한다.
- **고정 4단계 배치.** 단계 번호 해석(`rollout_route_step.go:87-95`)은 `% 4`·`/ 4`로 논리 단계를 나눈다. 승인 원장에는 `approved_docker_route_shifts`의 `CHECK (logical_step_no >= 2 AND logical_step_no % 4 = 2)`(이관 0141)가 있다. 사설 풀은 `work.DockerPullStepBase`(`1 << 29`)부터 시작하는 물리 띠를 논리 `Prepare`로 해석한다(`internal/platform/work/pull_step.go`).
- **보존 목록.** `releases.TargetState.Retained`는 `[]Revision`이다(`releases.go:48`). 상태는 롤아웃 체크포인트 JSON으로 저장된다(`rollout.go:57-64`). `retainFailedCandidate`(`progress.go`)는 리비전만 넣고, 정리 정산(`settleDiscard`)도 리비전으로 지운다.
- **미준비 보고.** `workloadEvidenceValid`(`workload_evidence.go:113`)는 Docker 보고에 `Ready && DataReachable && READY 조건`을 요구한다. 게이트웨이(`internal/cp/gateway/workload_evidence.go:49`)는 파싱에 실패한 보고를 오류 없이 버린다. 커넥터(K) 보고는 `Ready == 조건`만 요구하므로 미준비 보고도 저장된다.
- **`resource_observations`.** 저장 질의(`resource_observation.go`의 `saveResourceObservation`)는 (에이전트, 자원)마다 마지막 서명 보고 한 행만 남긴다. Docker 워크로드 보고가 저장되는 것은 서빙 보고(`docker_serving_revisions`가 있음)일 때뿐이다(권한 질의의 `$13` 분기). 서빙 보고의 준비 투영(`dockerReadyProjection`)은 서빙 목록에 있는 인스턴스의 것이다.
- **보고 저장소.** `rollout_workload_evidence`는 노드가 서명한 바이트와 서명을 보관한다(이관 0100). 준비 여부는 서명 바이트 안에 있다. `sustainedReadiness`(`rollout_readiness.go:42`)는 서명을 다시 검증하고, Ready가 아닌 보고에서 구간을 끊는다.

## 판정 1. M7: 정책이 바뀐 뒤의 정리

**선택.** 정리는 서명할 때의 세대로 서명한다. `policy-changed` 보류는 유지하지 않는다.

**이유.**

- 정본은 이미 이 정리를 「단계 시작 재평가로 보류하지 않는다」고 적었다(00 D-012 해석 2026-12-07, 단계 항목). 새 서빙 효과가 없는 시스템 보상이고(02 §4.2.1), 서명 근거는 원 승인과 정리 근거 다섯이다. 정책 평가는 이 근거에 들지 않는다.
- 보류해도 얻는 것이 없다. `policy-changed`의 재시도는 받지 않는다(02 §4.2.1, D-055 보강 2026-12-05). 그래서 남는 해제는 건너뛰기·되돌리기다. 둘 다 후보를 잔여로 남긴다. 그러면 다음 롤아웃이 새 정책 세대의 작업으로 같은 근거에 따라 걷는다. 결국 같은 근거로 같은 정리를 하므로, 보류는 실행 중인 실패 후보를 오래 남길 뿐이다.
- D-011 1항의 정책 세대 결속은 노드가 「이 봉투가 지금 정책 아래에서 발급됐다」를 확인하는 울타리다. 수락 세대를 그대로 실으면 노드가 거부하므로(`executor.go:63`), 정리가 실행되려면 봉투는 현재 세대를 실어야 한다. 「현재 세대」는 노드가 대조하는 값과 같아야 한다. 그래서 `signer`가 그 노드 세션의 유효 `SessionLease`에 결속한 세대를 쓴다.

**경계.**

- 이 예외는 정리 단계(같은 작업의 실패 후보 정리, 판정 3의 잔여 회수)에만 쓴다. 같은 작업에 다른 단계가 남아 있으면 그 단계는 `policy-changed`로 멈춘다.
- 신뢰·등록 세대, 자원 펜스, 리스 펜스, 설치 잠금(`restore_locked`·`upgrade_failed_locked`)은 그대로 확인한다.
- 노드가 리스를 갱신하는 사이에 세대가 바뀌어 봉투를 받지 않을 수 있다. 이때는 D-055의 미수락 입증으로 확정한 뒤 현재 세대로 한 번 더 낸다. 두 번째도 받지 않으면 정리를 정산하지 못한 것으로 보고 작업을 종결한다. 후보는 잔여로 남는다.

## 판정 2. M6: 결손 표시의 에지 관측 기한

**값.** 30초. 에지 서명 관측의 관측 시각이 CP의 문장 시각보다 30초 넘게 이르면 쓰지 않는다.

**근거.**

- 결손 표시는 효과를 내지 않는 보기다. 그래서 다음 단계를 발급하는 지속 준비 판정의 8초(02 §6.3)보다 넓어도 된다. 8초는 보고 한 번만 빠져도 구간을 끊으려고 정한 값이다. 이 값을 보기에 쓰면 정상 에지도 보고가 한 번 늦을 때마다 관측 없음으로 깜박인다.
- 상한은 세션의 유효성으로 정한다. 노드의 `SessionLease`는 최대 30초다(02 §5.2, 12 §6.2). 이보다 오래된 관측은 보고한 에지가 그 뒤에도 유효한 세션을 유지했다는 근거가 되지 못한다.
- D-034의 「실패 후 30초 이내 안정 응답」과 같은 창이다. 30초 넘게 묵은 관측으로는 그 목표 안의 상태를 말할 수 없다.
- `verifyCluster`의 25초(12 §3.1 369행)는 K 커넥터 관측의 사전 검증 값이다. 이 보기에는 쓰지 않는다.

**표시.** 기한을 넘긴 슬롯은 `693fde7b`의 관측 없는 라우트와 같게 다룬다. 슬롯 행을 만들지 않고, 서빙으로도 제외로도 표시하지 않는다. 배치의 서빙 수는 관측이 기한 안인 슬롯만 센다. OpenAPI는 바꾸지 않는다. 이 기한은 Docker 에지 관측에만 쓴다. K의 결손은 커넥터 관측의 기존 규칙을 따른다.

## 판정 3. M1: 잔여 회수의 단계 배정과 보존 목록 형식

### 단계 배정

| 안 | 판정 | 이유 |
|---|---|---|
| 5단계 배치(대상마다 회수·`Prepare`·`Verify`·`Shift`·`Drain`) | 버림 | 승인 원장의 `logical_step_no % 4 = 2` 검사(이관 0141)를 바꿔야 하므로 DDL이다. 사설 풀 띠의 배치식(`logical%4`)과 서명자 해석(`% 4`·`/ 4`)도 바뀐다. 진행 중이거나 승인된 작업의 단계 번호가 달라진다. |
| 별도 정리 작업 | 버림 | 승인 주체가 없다. 정본은 회수를 「같은 대상의 다음 롤아웃」의 일로 정했다(00 D-012 해석 2026-12-07). 회수의 서명 근거는 그 롤아웃의 승인과 정리 근거다. |
| **논리 `Prepare`로 해석하는 별도 물리 단계 띠** | **채택** | 사설 풀 띠(`Prepare`로 해석)와 추가 라우트 단계(`extra_step_no`, `Shift`로 해석)에 선례가 있다. 고정 4단계 배치, 승인 계획, 기존 단계 번호가 그대로다. DDL이 없다. |

- 띠는 사설 풀 띠 다음에 둔다. 논리 `Prepare` 단계 번호와 잔여 순서에서 물리 번호를 결정적으로 계산하고, 다른 띠와 겹치지 않게 한다. 대상마다 한 롤아웃에서 회수하는 잔여는 최대 4건이다(설계값). 나머지는 다음 롤아웃이 이어서 걷는다.
- `signer`는 이 번호를 그 대상의 논리 `Prepare`로 해석한다. `RetireRevision`과 정리 근거만 받는다.
- 근거 1은 E2E-09 R-3대로 「이전 작업(원소에 기록된 만든 작업)의 검증된 `EnsureRevision` 완료, 그 뒤 은퇴 영수증 없음」으로 읽는다. 근거 4(같은 작업·대상의 `Shift`와 배제)는 「만든 작업이 종결됨」으로 읽는다. 잔여를 만든 작업은 이미 끝났으므로 그 작업의 `Shift`가 올 수 없다. 이 롤아웃의 `Shift`는 새 후보를 라우트에 넣을 뿐 잔여를 넣지 않는다. 근거 2·3·5는 그대로다.
- 이 띠는 Docker 수명 주기 작업(배포·롤백·재시작) 모두에 쓴다. 재시작 작업 자신의 실패 처리(D-054)는 바꾸지 않는다.

### 보존 목록 형식

- 원소를 (리비전, 재시작 순번, 만든 작업, 실패 후보 여부)로 넓힌다. 이것은 롤아웃 체크포인트 JSON의 확장이고 DDL이 아니다.
- 실패 후보 여부가 필요한 이유가 있다. 배타 서비스가 `Prepare`에서 멈춘 직전 서빙 인스턴스도 `Retained`에 들어간다(`retainFailedCandidate`의 `previousStopped`). 이 인스턴스는 라우트에 들어간 적이 있어서 근거 3을 통과하지 못한다. 그래서 회수 대상이 아니다.
- 순번이 없는 이전 원소가 있다. `worker`는 그 대상·리비전의 검증된 `EnsureRevision` 완료 가운데 뒤에 은퇴 영수증이 없고 서빙이 아닌 것이 꼭 하나이면, 그 순번과 작업으로 채운다. 하나가 아니면 GC 보호만 유지하고 회수하지 않는다.
- GC 보호(`protection.go`)는 지금처럼 리비전·digest로 판단한다.

### R-5(K)

- K 후보가 `PREPARE`에서 실패 코드로 완료되거나 지속 준비 마감을 넘기면, 같은 작업이 계획 `Retire` 단계로 정리한다. 단, 후보 리비전이 현재 선택자와 달라야 한다. 첫 결속 예외는 E2E-09 R-5대로다.
- 사이의 단계(`Verify`·`Shift`·`VerifyServing`·`Drain`)는 발급하지 않는다. Docker가 계획 `Drain`을 쓰는 것과 같다.
- K 잔여는 Docker와 같은 띠로 다음 롤아웃이 걷는다. `signer`는 그 번호를 K 대상의 논리 `PREPARE`로 해석한다. K 원소는 순번 없이 리비전으로 식별한다.

## 판정 4. E2E-06 R-1의 근거

`resource_observations`의 서명 보고는 이 근거가 될 수 없다. 판정 문구(「저장된 서명 보고와 노드 키로만 본다」)의 범위 안이기는 하다. 그러나 근거로서 성립하지 않는다.

- Docker 후보의 미준비 보고는 게이트웨이에서 버려진다. 그래서 `resource_observations`에도 오지 않는다. 이 표에 Docker 워크로드 보고가 남는 것은 서빙 보고뿐이다.
- 이 표는 (에이전트, 자원)마다 마지막 보고 한 행만 남긴다. 마감 창 안의 보고를 보존하지 않는다. 같은 서비스의 서빙 인스턴스 보고가 후보 보고를 덮을 수도 있다.
- 서빙 보고의 준비 투영은 서빙 인스턴스의 것이다. 후보의 미준비를 보이지 않는다.

그래서 미준비 보고를 받는다. 02 §6.3은 이미 「Ready가 아닌 보고」에서 시계를 다시 시작한다고 적었다. 미준비 보고를 버리면 이 규칙도 「보고 간격 초과」로만 작동한다. 저장소는 지속 준비 보고와 같은 `rollout_workload_evidence`다. 준비 여부가 서명 바이트 안에 있으므로 열을 더하지 않는다. K는 이미 미준비 보고를 저장하므로 같은 규칙이 된다.

## 구현 요건

### R-1. 정리 서명의 정책 세대(필수, M7)

- `worker`: `discardMaySkipHold`(`rollout_approval.go:180`)의 세대 조건을 뺀다. 정리 중인 작업(`discardingRun`)과 R-4의 잔여 회수 단계는 `policy-changed`를 포함한 모든 단계 시작 보류를 지나간다. `cp-history-regressed`·`result-unknown`은 지금처럼 정리도 멈춘다.
- `signer`(`signing_step.go`): `Discard`(R-4의 잔여 회수 포함) 단계에서만 다음 두 가지를 바꾼다.
  - `o.policy_generation = greatest(...)` 조건(`:232`) 대신, 그 노드 세션의 유효 `SessionLease`에 결속된 세대를 읽어 봉투와 의도(`step_signing_intents.policy_generation`)에 쓴다.
  - `intent.policy_generation = o.policy_generation`(`:265`)은 정리 의도에서 「의도의 세대 = 서명한 세대」로 읽는다.
  - 원 승인 조건(`a.policy_generation = o.policy_generation`)과 정리 근거(`discardEvidence`)는 그대로다. 정리가 아닌 단계는 지금 조건 그대로다.
- 노드가 세대 불일치로 봉투를 받지 않으면, 미수락 입증으로 확정한 뒤 현재 세대로 한 번 더 낸다. 두 번째도 받지 않으면 정리를 `Failed`로 정산하고 작업을 종결한다. 후보는 `Retained`에 잔여로 남는다.
- 감사: 서명 바이트에 서명 세대가, `operations.policy_generation`에 수락 세대가 남는다. 새 감사 이벤트나 열은 만들지 않는다.
- `26a983a6`의 「policy hold boundary」 단위 시험은 「정책이 바뀌어도 정리는 서명되고, 다른 단계는 `policy-changed`」로 바꾼다.

### R-2. 에지 관측 기한(필수, M6)

- `assignment_serving.go`의 `seen` 집계에 「모든 라우트의 에지 관측 시각 ≥ `statement_timestamp() - interval '30 seconds'`」를 더한다. 기존의 `HAVING bool_and(edge.observed_at IS NOT NULL)` 옆에 둔다.
- 30초는 이름 있는 상수로 두고, 주석에 「`SessionLease` 최대 유효기간(02 §5.2)」을 적는다.
- 기한을 넘긴 슬롯은 행이 없다. REST(`fleet_views.go:182`)와 OpenAPI는 바꾸지 않는다.

### R-3. 보존 목록 원소(필수, M1)

- `Retained []Revision`을 원소 형식(예: `RetainedInstance`)으로 바꾼다. 원소는 `Revision`을 내장하고 `RestartOrdinal`(없으면 이전 형식), `Operation`, `Candidate`를 더한다. `Revision`을 내장하면 이전 JSON 원소가 그대로 읽힌다.
- `retainFailedCandidate`는 후보 원소에 순번·작업·`Candidate=true`를 쓴다. `previousStopped`로 넣는 직전 서빙 인스턴스는 `Candidate=false`다.
- `settleDiscard`·`finishTarget`·R-4의 정산은 Docker에서 (리비전, 순번)이 같은 원소만 지운다. K는 리비전으로 지운다. `protection.go`의 판단은 바꾸지 않는다.
- 순번이 없는 이전 원소는 판정 3의 규칙으로 채우거나 보호만 유지한다.

### R-4. 잔여 회수 단계(필수, M1)

- `internal/platform/work`에 잔여 회수 띠(기준·대상당 4칸)와 해석 함수를 둔다. 기준은 사설 풀 띠의 끝 다음이고, 해석은 (논리 `Prepare`, 잔여 순서)다.
- 도메인(`progress.go`의 `nextPosition`): 대상의 `Prepare`를 내기 전에 그 대상의 `Candidate=true` 원소(서빙이 아님)를 띠 번호로 한 건씩 낸다. 명령은 `RetireRevision`이고, `Discard=true`, 은퇴 대상은 원소의 리비전·순번이다. 그다음 `Prepare`를 낸다.
- 정산:
  - `Succeeded`면 그 원소를 지운다.
  - `Failed`·`Rejected`면 원소를 남기고 다음으로 진행한다.
  - `Unknown`이면 D-055대로 보류한다.
  - `signer`가 근거 부족으로 서명하지 않으면, 이 롤아웃에서 그 원소를 건너뛴다고 실행 상태에 기록하고 진행한다.
- `signer`: `dockerStageSQL`(`rollout_route_step.go`)과 K 단계 해석에 띠를 더해 논리 `Prepare`로 해석한다. 근거 1·4는 판정 3의 읽기를 쓴다. 근거 2·3·5와 R-1의 정책 세대 규칙은 같다.
- DDL은 없다. 띠가 승인 원장 열에 들어가야 하면 구현하지 말고 따로 보고한다.

### R-5. K(필수, E2E-09 R-5)

- `discardable`에서 Docker 한정 조건을 뺀다. K에서는 다음 두 경우를 정리 대상으로 더한다.
  - `PREPARE`가 실패 코드로 완료됨
  - 지속 준비 마감 초과
  - 두 경우 모두 후보 리비전이 현재 선택자와 달라야 한다. 첫 결속 예외와 `Restart`는 지금 규칙대로다.
- `nextPosition`의 정리 분기는 K에서 그 대상의 계획 `Retire` 단계를 쓴다. 건너뛸 단계 수는 K 배치에서 계산한다.
- `signer`의 K 정리 근거:
  - S-1: 이 작업 `PREPARE`의 검증된 완료
  - S-2·S-3: 다시 검증한 마지막 완료 `SHIFT`의 활성 리비전, 그리고 미결 `SHIFT` 의도 0건
  - S-4: 이 작업의 `SHIFT`와 배제
  - S-5: 펜스
- 어댑터 `retireRevision`(G7)의 선택된 적 없는 리비전 삭제는 E2E-09 R-5대로다.
- K 잔여는 R-4의 띠를 쓴다.

### R-6. Docker 미준비 보고(필수, E2E-06 R-1 전제)

- `workloadEvidenceValid`: Docker 보고는 `Ready == READY 조건`이고 `RestartOrdinal`이 있으면 받는다.
  - Ready면 지금 조건(`DataReachable`)을 그대로 요구한다.
  - Ready가 아니면 `DataReachable`을 묻지 않는다. `OomKilled`도 받는다. 앱이 선언한 자원 한도를 넘은 것이기 때문이다.
  - `MISSING`·`ISOLATION_DEGRADED` 조건이 있는 보고는 지금처럼 버린다.
- `readWorkloadEvidence`: 서빙 보고의 준비 투영 검사(`dockerReadyProjection`)는 Ready 보고에만 쓴다. Ready가 아닌 보고는 그 (리비전, 순번)이 서빙 목록에 없어야 받는다.
- 게이트웨이의 수용 간격(`workloadEvidenceInterval`)은 준비 여부와 관계없이 자원당 같다. 저장은 `rollout_workload_evidence`이고 DDL은 없다.
- `sustainedReadiness`는 바꾸지 않는다. Ready가 아닌 보고에서 구간을 끊는다.
- E2E-06 R-1의 분류: `verify`가 `Failed`로 정산할 때 마감 창(`Prepare` 완료부터 마감까지)의 저장 보고를 노드 키로 다시 검증한다. 그 가운데 후보(작업·단계·work digest·리비전·순번·세대)에 결속되고 Ready가 아닌 보고가 하나라도 있으면 `user_health`다. 최근 256건 상한(`readinessReportLimit`)에 기대지 말고 창 안의 행을 읽는다.
- 노드가 Docker 후보의 미준비 보고를 실제로 보내는지 통합 시험으로 확인한다. 보내지 않으면 에이전트를 고친다. 와이어 필드는 바꾸지 않는다.

### R-7. 표시(E2E-09 R-6 보강)

- 작업 단계 이력에 「잔여 후보 회수」와 (리비전, 순번, 만든 작업), 결과를 보인다.
- 앱 상세의 잔여 인스턴스에 순번을 보인다. 기존 응답 필드로 표현할 수 없으면 OpenAPI를 바꾸지 말고 따로 보고한다.
- 새 오류 코드는 없다.

## 시험 요건

- **R-1 단위**
  - 정책 세대가 바뀐 뒤 정리: 단계 시작 보류 0, 봉투 세대 = 세션 리스 세대, 의도 세대 = 봉투 세대
  - 같은 작업의 정리가 아닌 단계는 `Held(policy-changed)`
  - 노드 거부 → 한 번 재발급 → 두 번째 거부면 정리 `Failed`, 작업 종결, 원소 잔여
- **R-1 통합**: `r4_discard_product_test.go`에 정책 세대를 올린 경우를 더한다. 후보가 은퇴하고, 작업이 `Failed`로 끝난다.
- **R-2**: 라우트 둘 가운데 하나의 에지 관측이 31초 전이면 슬롯 행이 없다. 29초 전이면 행이 있다. 모든 라우트가 신선한 정상 경우는 지금 시험 그대로다.
- **R-3 단위**
  - 이전 JSON(`[{ "ID":…, "Digest":… }]`) 복원
  - 같은 리비전의 다른 순번 둘 가운데 하나만 정산돼 지워짐
  - `previousStopped` 원소가 회수 대상이 아님
- **R-4 단위**
  - 잔여 1건 → 띠 단계 → `Prepare` 순서
  - 대상당 5건이면 4건만 회수하고 1건이 남음
  - 회수 `Failed`면 원소가 남고 `Prepare`로 진행
- **R-4 signer 단위**: 근거 1 위조(다른 작업·순번), 서빙 인스턴스, 라우트에 들어간 적이 있는 인스턴스, 만든 작업이 종결되지 않음을 각각 거부한다.
- **R-4 통합**: 정리를 실패시킨 뒤 다음 롤아웃을 실행한다. 잔여 은퇴 영수증이 `Prepare` 전에 있고, 실행 중 소유 컨테이너는 서빙 하나다.
- **R-5**: CT-LC-03·04 K 사례에서 `PREPARE` 실패 뒤 후보 Deployment가 0개이고, 안정 Service 선택자가 바뀌지 않는다(E2E-09 판정 그대로).
- **R-6**
  - 포트를 열지 않는 후보: 저장된 미준비 보고가 1건 이상, `failureClass = user_health`
  - 보고가 끊긴 후보(에이전트 정지): 미분류
  - Ready 보고의 지속 준비 시험은 그대로 통과한다.
  - E2E-06 R-3의 단언을 그대로 쓴다.

## 버린 안

- **정책 변경에서 정리를 보류하고 사람이 건너뛰게 함.** 해제가 건너뛰기·되돌리기뿐이라 후보가 다음 롤아웃까지 남는다. 다음 롤아웃은 새 세대로 같은 근거에 따라 같은 정리를 한다. 근거가 같으므로 늦출 이유가 없다.
- **수락 세대로 서명하고 노드 대조를 정리에서 풀기.** 노드 대조(D-011 1항)는 프로토콜 v1의 동결 규칙(D-054)이다. 정리 하나를 위해 노드 규칙을 바꾸지 않는다.
- **결손 표시에 8초 또는 25초.** 8초는 효과를 내는 판정용이고, 25초는 K 커넥터 사전 검증 값이다. 둘 다 이 보기의 근거가 아니다.
- **`resource_observations`를 `user_health` 근거로 쓰기.** 판정 4의 세 가지 이유로 쓰지 않는다.

## 정본 반영

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-012 해석(2026-12-08, 실패 후보 정리 후속), 상태 줄, §2 결정 색인 D-012 행 | 정리의 정책 세대, 에지 관측 30초, 잔여 회수 띠, 보존 목록 형식, K, 미준비 보고 |
| 00 | D-055 보강(2026-12-08, 실패 후보 정리의 정책 세대), 상태 줄 | 6항 `policy-changed`의 예외와 노드 거부 때 한 번 재발급 |
| 00 | B.3 변경 이력(2026-12-08 행) | 같은 요지 |
| 02 | §6.2 재배치 문단 뒤 | 결손 표시의 에지 관측 30초 |
| 02 | §6.3 전환 전 실패 후보 bullet 뒤 | 정책 세대, 잔여 회수 띠, 미준비 보고 |
| 03 | §4.5 `risk-escalated` bullet 뒤 | 정리·잔여 회수는 세 확인으로 보류하지 않음 |
| 06 | §2.2 CT-LC-04, §6.1 E2E-05 | 다음 롤아웃의 잔여 회수와 순번 구분, 30초 안의 에지 관측 |
| 12 | §3.1 「전환 전 실패 후보의 정리」 뒤 새 문단, §7 `policy-changed` 문장 | 잔여 회수와 미준비 보고, 정리의 정책 세대 예외 |
| README | 설계 판정 목록 | 이 판정의 행 |

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `37db04584dac4ed24400ffa2f18fa7ccb0b8c786143f4a2b877b24a4789ab49b` | `13efdd5e5066bc3ad984941652daf8f7851a79e4291481dbaa931fcbdac740a0` |
| `final/02-architecture.md` | `a3de57202cbb4f3edc8592d7672706d7c0122b5a799ce331840063946d482f1a` | `3800a614ee5becb1e5cb6812c4f2a6d4cce2ce56d7e7c463053d58677a55ddd9` |
| `final/03-security.md` | `46fa05b78c1866800b83a0b36c3118c28cd484d98948e22ce356b3caca0f3c43` | `91d9e42e24344b607ba85236a7455d81aae5379fd2cac7a5a003097167805b4f` |
| `final/06-quality-release.md` | `6dd52d9c3466b0ccde0abc13ae41028c90bde9015d2b9292c769570149a74682` | `f335d59c6d66aa6f2db37e23795cc8e87013a90e926d7c1da1ad3ceb5d98262e` |
| `final/12-impl-blueprint.md` | `f3bf99c9b5c544da67a51b2fe3cd468d190acdb498c2606a2a94d1c2c349ea71` | `bd8d1b38cf1db129cc61acdd7e68845957aaaa34dcc01c489418c9c3dd9c5318` |
| `final/README.md` | `252c49a05a56db39e2ac3c2a479a9777791bb630b1b213e0ea7e8038baf501e8` | `da16f59ec814a878ab18799206e161f410516546f042a7095d62240a442f90ef` |

이전 값은 E2E-04 판정의 새 값과 같다. 03은 N3 판정의 새 값과 같다. 구현 쪽 고정 파일(`backend/**/*.sha256`·`*.lock`)은 이 문서들을 고정하지 않는다.

### 동결 해시

`v1-freeze-manifest.md5`는 동결 당시의 기록이므로 고치지 않았다. 이 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.

## 검증

- **표·링크·앵커.** 고친 여섯 문서와 이 판정문을 검사했다. 표의 열 수가 머리 행과 같은지, 상대 링크의 파일이 있는지, 앵커가 대상 문서의 제목과 맞는지 보았다. 이상은 0건이다.
- **변경 범위.** 판정 직전에 `final/*.md` 전체의 md5를 떠 두었다. 지금과 다른 것은 위 여섯 파일뿐이다. 청사진(`final/blueprint/`)은 바꾸지 않았다.
- **코드 대조.** 인용한 코드는 `26a983a6`(`git show`)에서 읽었다. 작업 트리(`ci/speedup`)는 건드리지 않았다.
- **보존.** `design/`·`design-gpt/`·`research/`와 코드는 고치지 않았다. 커밋·push는 하지 않았다.
