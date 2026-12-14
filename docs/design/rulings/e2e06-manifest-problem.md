# E2E-06 실패 작업의 응답 판정

입력은 후속 목록의 잔여 결함 「E2E-06 매니페스트 조회(GET)가 200으로 답하고 `problem`이 빠짐」이다(`PROGRESS.md` 5133·5146행). 원 관측은 `test/e2e/ROLE-JOURNEYS.md` 55행에 있다. GC 이력용 첫 OCI 릴리스가 `EnsureRevision` `Completed` 영수증 뒤 후속 단계 없이 `Failed`로 끝났고, 실패 응답에 `problem`이 없었다.

구현 줄 번호는 `main` `fb4af0e8` 기준이다. 읽기 전용으로 대조했고, 코드와 시험은 돌리지 않았다. 실행 증거는 로컬 역할 여정 기록 `e2e-06.test.jsonl` 세 벌(2026-12-07 02:17~03:10)과 RC 47750364713의 역할 잡 산출물 `ci-job-ir6-e2e-roles-47750364713`이다.

## 결론

1. **200을 돌려준 요청은 레지스트리가 아니라 제품 REST의 작업 조회 `GET /api/v1/operations/{id}`(`getOperation`)다.** 레지스트리 manifest 탐침(HEAD)은 있으면 200, 없으면 404로 맞게 답하고, RC 47750364713(`62f6d404`)의 `ir6-e2e-roles`에서 E2E-06이 통과했다(316.7초). 「매니페스트 조회」라는 이름은 같은 여정의 두 관측이 섞인 것이다.
2. **작업 조회의 200은 정본대로다.** 실패는 HTTP 상태가 아니라 본문의 `status.phase: Failed`로 전한다.
3. **이 실패에 `problem`이 없는 것도 정본대로다.** `problem`은 「실패를 확정한 안정 코드의 문제 본문」이고, Docker `Verify`의 준비 마감 초과에는 안정 코드가 없다. 정본은 이 경우를 이미 다룬다(12 §5.2: 「문제 본문이 없는 원격 실패는 8」). 새 코드를 만들거나 `E-RUN-002`·`E-PLATFORM-001`을 빌려 쓰지 않는다.
4. **결함은 `failureClass`다.** 구현은 준비 마감 실패에 분류를 한 번도 남기지 않는다. 정본(06 §1.2)에 따르면, 마감 창 안에 그 후보에 결속된 서명 보고가 미준비를 보였으면 `user_health`다. 보고가 없거나 끊기기만 했으면 미분류다. 관측된 E2E-06 실패의 원인은 ready 보고 주기 결함이었으므로 그 사례의 빈 분류는 맞았다. 그러나 앱이 실제로 준비되지 않은 경우에도 빈 값이 나가는 것은 결함이다(R-1).
5. 정본에는 답이 있었지만 준비 마감 실패와 분류의 짝이 문장으로 드러나 있지 않았다. 그래서 D-007 해석으로 한 문단씩 보강했다. 새 결정 번호는 없다. OpenAPI·와이어·DDL·등록부·오류 원장은 바꾸지 않았다([정본 반영](#정본-반영)).

## 현상

### 실행 증거

| 기록 | 관측 | 해당 요청 |
|---|---|---|
| `/tmp/cn-role-verify-gc.cwKZJ2KQ/e2e-06.test.jsonl`, `/tmp/claude-1000/ev/e06-diag.UsNf/e2e-06.test.jsonl` | `role_gc_test.go:53`: `operation … ended in Failed, want Succeeded: {"conditions":[],"observedGeneration":0,"phase":"Failed","releaseRef":"…"}` | 작업 조회 `GET /api/v1/operations/{id}` → 200. `failureClass`·`problem` 모두 없음 |
| `/tmp/claude-1000/ev/e06-fix.wDcw/e2e-06.test.jsonl` | `role_gc_test.go:178`: `registry manifest status 200, want 404` | 레지스트리 manifest HEAD. 수집 전 단계의 중간 상태였고, 같은 기록의 `artifacts/plan` 404·`apply` 202는 뒤에 48d0522b(수집 중 digest를 409 `E-RES-002`로 거부)로 고쳤다 |
| RC 47750364713 산출물 `ci-job-ir6-e2e-roles-47750364713`의 `e2e-06.test.jsonl` | `pass TestE2E06` 316.7초, 마지막 줄 「별도 빌더 승인 digest, 이전·현재·진행 중 manifest, 삭제 응답 유실 뒤 충돌·재수집을 확인」 | 레지스트리 HEAD 200/404 단언 모두 통과 |

### 구현(`fb4af0e8`)

| 위치 | 내용 |
|---|---|
| `test/e2e/role_supply_test.go:40`·`:49` | 대기 함수는 `GET /api/v1/operations/{id}`를 200으로 읽고, 종결 단계가 기대와 다르면 `status`를 출력한다. 위 증거의 본문이 이것이다 |
| `test/e2e/role_gc_test.go:165`·`:170` | `TestRoleRegistryManifestProbe`는 레지스트리 `/v2/<repo>/manifests/<digest>`에 HEAD를 보내 200(있음)·404(없음)를 단언한다. 제품 API가 아니다 |
| `internal/cp/bootstrap/product_rollout.go:209`·`:218`·`:219` | `verify`는 서명 보고가 최소 준비 창을 채우지 못한 채 `MinReady`+`readinessDeadline`(`rollout_readiness.go:18`, 2분)을 넘기면 `releases.Failed`로 정산한다. 코드도 분류도 넘기지 않는다 |
| `internal/cp/bootstrap/rollout_readiness.go:42` | 보고마다 `Ready`를 읽지만, 미준비 보고는 연속 구간을 끊을 뿐 근거로 남지 않는다 |
| `db/queries/releases.sql:135` `SyncRolloutOperation` | 롤아웃 종결은 `phase`·`reason`·`finished_at`만 쓴다. `failure_class`는 쓰지 않는다 |
| `internal/cp/rest/operation.go:128`·`:143`·`:162`·`:172` | `failureClass`는 저장된 값이 있을 때만 싣는다. `problem`은 `resource`, `E-BUILD-001`·`E-BUILD-002`, `risk-escalated`에서만 만든다 |
| `internal/cp/rest/release/operations.go:20` | 릴리스의 작업 보기도 같은 열(`row.Failure`)을 싣는다 |
| `internal/client/cli/stream.go:212`·`:219` | `Failed`에 알려진 `problem.code`가 없으면 `E-WORK-002`로 끝낸다. 종료 분류는 8이다 |

### 정본

| 위치 | 문구 |
|---|---|
| 청사진 OpenAPI `OperationStatus`(`final/blueprint/openapi.yaml` 10453행, `api/openapi/openapi.yaml`과 같음) | 필수는 `phase`·`observedGeneration`·`conditions`뿐이다. `problem` 설명: 「실패를 확정한 안정 코드의 문제 본문」 |
| 02 A.3 `Operation.status` 행 | 같은 정의. 예시는 빌드 실패 두 코드 |
| 12 §5.2 오류 레지스트리 | 「`--wait`로 기다린 작업이 `Failed`로 끝나면 CLI는 `status.problem.code`의 종료 분류를 쓴다. … 문제 본문이 없는 원격 실패는 8이다」 |
| 06 §1.2 | `user_health`: 「후보 앱이 계약에 정한 헬스 조건을 충족하지 못함」. 미분류: 「판정 근거가 없거나 서로 모순됨 → 플랫폼 실패로 계산하고 원인 조사」 |
| 02 §4.3 「`failureClass`는 … 분류 누락은 플랫폼 실패로 집계한다」 | 빈 값은 허용하되 플랫폼 실패로 센다 |
| [실패 후보 정리 판정](e2e09-failed-candidate-retire.md) | `failureClass`는 실패한 단계의 값을 유지하고 정리 단계의 실패로 바꾸지 않는다 |

## 판정 1. 어느 요청인가

작업 조회다. 증거의 본문(`{"conditions":[],"observedGeneration":0,"phase":"Failed",…}`)은 `OperationStatus` 형식이고, 이를 만든 호출은 `role_supply_test.go:40`의 `GET /api/v1/operations/{id}`다. 레지스트리 HEAD 탐침의 200은 수집 수정 전 실행에서 한 번 나왔고, `main`에서는 RC 통과로 닫혔다. 레지스트리 쪽에는 요구할 것이 없다.

## 판정 2. 상태 코드와 `problem`

- **상태 코드는 200이다.** 조회 대상이 있고 읽을 권한이 있으면 작업의 결과와 무관하게 200이다. 실패를 4xx·5xx로 바꾸면 CLI·MCP가 「조회 실패」와 「작업 실패」를 구별하지 못한다.
- **`problem`은 싣지 않는다.** 준비 마감 초과에는 실패를 확정한 영수증 코드가 없다. 등록된 코드 가운데 맞는 것도 없다.
  - `E-RUN-002`는 실행 준비·격리·정책 전제의 실패이고, 앱의 헬스는 아니다.
  - `E-PLATFORM-001`은 근거가 없을 때의 내부 실패이고, HTTP 500이다.

  빌려 쓰면 06 §1.2의 분류와 코드가 어긋난다. 새 코드를 만드는 것은 12 §5.2 숫자 레지스트리의 변경이다. 이 결함만으로는 근거가 부족하다.
- **CLI는 지금 그대로 8이다**(`stream.go:219`). 고칠 것이 없다.

## 판정 3. `failureClass`

| 마감 창 안의 근거 | `failureClass` | 이유 |
|---|---|---|
| 그 후보에 결속된(작업·에이전트·리소스·리비전·준비 단계·작업 digest·이미지 digest·세대·재시작 순번이 맞는) 서명 보고 가운데 `Ready`가 거짓인 것이 하나 이상 있음 | `user_health` | 노드가 서명한 탐침 결과가 앱의 헬스 실패를 보인다 |
| 결속된 보고가 없거나, 모두 `Ready`였지만 간격이 끊겨 창을 채우지 못함 | 빈 값(미분류) | 앱의 실패를 보인 근거가 없다. 06 §1.2대로 플랫폼 실패로 센다 |

정리 단계(`Drain`의 `RetireRevision`)를 거쳐 `Failed`로 끝나도 이 값은 바꾸지 않는다. 관측된 E2E-06 실패는 ready 보고 주기 결함이라 둘째 줄에 해당하고, 빈 값이 맞았다.

## 구현 요건

### R-1. 준비 마감 실패의 분류(필수)

- `verify`가 `releases.Failed`로 정산할 때, 판정 3의 첫 줄 근거가 있으면 같은 거래에서 `operations.failure_class`를 `user_health`로 쓴다. 근거가 없으면 쓰지 않는다.
- 근거는 저장된 서명 보고와 노드 키로만 본다. 배치 상태 표나 `worker`의 추정은 근거가 아니다.
- 정리 단계와 `SyncRolloutOperation`은 이미 쓴 값을 지우거나 바꾸지 않는다. 지금의 `platform_executor_unavailable` 해제 규칙(`steps.sql:71`)은 그대로 둔다.
- `EnsureRevision` 실패 코드 완료로 `Failed`가 된 후보는 이 요건의 대상이 아니다(아래 「이번 판정 밖」).

### R-2. 응답은 바꾸지 않음(필수)

- `getOperation`과 릴리스의 작업 보기는 이 작업을 200, `phase: Failed`로 돌려준다. R-1의 값이 있으면 `failureClass`가 함께 나간다.
- `problem`을 만들지 않는다. `E-RUN-002`·`E-PLATFORM-001`을 대신 싣지 않는다.
- OpenAPI·생성 코드·CLI 종료 분류는 바꾸지 않는다.

### R-3. 시험(필수)

- 단위: `verify` 정산에서 (a) 결속된 미준비 서명 보고가 있는 경우 → `user_health`, (b) 보고 없음 → 빈 값, (c) `Ready` 보고만 있고 간격이 끊긴 경우 → 빈 값, (d) 다른 후보(리비전 또는 재시작 순번이 다름)의 미준비 보고만 있는 경우 → 빈 값.
- REST: `operationResponse`가 (a)의 작업을 200, `failureClass: user_health`, `problem` 없음으로 돌려준다.
- 정리: 실패 후보 정리(`Drain` `RetireRevision`)를 거친 뒤에도 `user_health`가 남는다. E2E-09 여정의 포트를 열지 않은 후보가 이 경우의 실제 사례이므로, 여정에서 그 작업의 `failureClass`를 단언에 더한다(기대값은 보고 내용에 따른다. 탐침 실패 보고가 있으면 `user_health`).
- 시험 이름과 결과를 `ROLE-JOURNEYS.md` 55행 갱신에 적는다. 그 행의 「실패 응답에 `problem`이 없었다」는 원인(ready 보고 주기 결함, 수정 완료)과 이 판정을 가리키도록 고친다.

### 이번 판정 밖

- `EnsureRevision`이 실패 코드와 함께 `Completed`된 경우, 그 코드를 `problem`에 실을지는 정본이 빌드 실패 두 코드만 정했다(12 §5.2, D-019 보강). 이번 관측과 무관하므로 정하지 않았다.
- CLI가 `problem` 없는 `Failed`를 `E-WORK-002`(「결과 불명」)로 표시하는 문구는 종료 분류 8과 맞다. 문구의 정확도는 05 표시 검토에서 다룬다.

## 정본 반영

새 결정 번호는 없다. OpenAPI·와이어·DDL·등록부·오류 원장·청사진 파일은 바꾸지 않았다. 차이 기록은 `e2e06-manifest-problem.diff`다.

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-007 해석(2026-12-08, E2E-06 구현 질의: 안정 코드 없이 끝난 작업의 응답), B.3 변경 이력(2026-12-08 행) | 실패 작업 조회는 200, `problem`은 안정 코드가 있을 때만, 준비 마감 초과는 CLI 8, `failureClass` 근거 규칙, 정리 뒤 유지 |
| 06 | §1.2 표의 `user_health` 행 | 준비 마감 실패가 `user_health`에 드는 조건과 미분류 |
| 12 | §5.2 오류 레지스트리의 `--wait` 문단 뒤 | 안정 코드 없는 실패의 응답 형식, 코드를 빌려 쓰지 않음 |
| README | 남은 위험의 E2E-06 항목, 설계 판정 목록 | 이 판정의 요지와 행 |

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `4934b9911dcd00a5935c870df60fd52b9d8bbc0a9ef91ae4f8cc5eeb62b572d8` | `d99b1445223f1d966ddc6984a16f2950a122be503e16838563a016faf8910049` |
| `final/06-quality-release.md` | `c5eee32d2ff71ba775b6e46605b9c0af275264ed059f30ee1563bffd817b4325` | `0cb2954b6f1d73778139f60e21446e19f8c1c45cd888dbb3ea97756a743d70ee` |
| `final/12-impl-blueprint.md` | `c66fcf45f17e2bacc5ce88c0983f8d8901b31f0985f6be261cd0fe9718d25b05` | `eefec7c5cd890c3ef4d5efed17f4f8417794d4269bfb78149a544b2d0ed38fc1` |
| `final/README.md` | `7fce99f57462e46934916ff49f62d75cfadebe707b81f2d7284956c63c300704` | `45de245c83bb38d538b425beeb865837b4ad4be8ea062671d5f23fececf79cd7` |

구현 쪽 고정 파일(`backend/**/*.sha256`·`*.lock`)은 이 문서들을 고정하지 않는다.

### 동결 해시

README 정책(「동결 당시의 해시는 별도 보존한다」)에 따라 `v1-freeze-manifest.md5`는 고치지 않았다. 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.

## 검증

- **표·링크·앵커.** 고친 네 문서와 이 판정문을 검사했다. 표의 열 수가 머리 행과 같은지, 상대 링크의 파일이 있는지, 앵커가 대상 문서의 제목과 맞는지 보았다. 이상은 0건이다. 처음 검사에서 B.3 새 행의 열 수(2열, 머리 행 3열)를 잡아 근거 열을 나눠 고쳤다.
- **변경 범위.** 반영 직전에 `final/*.md` 전체의 md5를 떠 두었다. 지금과 다른 것은 위 네 파일뿐이다.
- **인용 대조.** 위 줄 번호를 `fb4af0e8`(`git show origin/main:…`) 원문과 맞췄다. 청사진 OpenAPI와 `api/openapi/openapi.yaml`은 같은 내용이다.
- **보존.** `design/`·`design-gpt/`·`research/`, 코드, `backend/` 작업 트리(`ci/speedup`)는 고치지 않았다. 커밋·push는 하지 않았다.
