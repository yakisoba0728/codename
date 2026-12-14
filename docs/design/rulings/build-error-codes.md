# 빌드 실패 전용 오류 코드의 구현 요청

입력은 사용자 결정 #22(2026-12-04, 오케스트레이터 전달)다. 사용자는 청사진 v1 후속 판정 22행(00 B.13.9 10행)의 권고안을 그대로 골랐다. 분류와 판정 순서의 정본은 00 D-019 보강이고, 정본 반영 기록은 00 B.13.10 「정본 반영 4차」 53~59행이다. 구현 줄 번호는 `origin/main` `26ae3d3e` 기준이다. 구현은 별도 담당이 한다.

## 결론

1. **두 코드를 더한다.**
   - `E-BUILD-001`은 빌드 실패다. `failureClass`는 `user_build`다.
   - `E-BUILD-002`는 빌드 하나의 시간·출력·메모리 상한 초과다. `failureClass`는 `resource`다.
   - 두 코드는 `RunBuild`의 `Completed` 영수증과 `Failed` 작업의 `Operation.status.problem`으로만 전달한다. HTTP 오류 응답으로는 보내지 않는다.
   - 문제 본문은 `status` 422, `retryable` `false`다. CLI 종료값은 1이다.
2. **`Completed`·`E-RUN-001`은 없앤다.**
   - `E-RUN-001`은 등록 제목(「런타임 능력 또는 지원 조합 없음」)의 뜻으로 돌아간다.
   - 빌더에서는 시작 전 입력·능력 거부(`Rejected`)에만 쓴다.
   - CP가 `RunBuild`의 `Completed`·`E-RUN-001`을 받으면 분류 밖 실패로 보고 `platform_` 분류군으로 센다.
3. **`user_build`는 남는다.** 이제 `E-BUILD-001`만 `user_build`다. 상한 초과는 `resource`로 옮긴다.
4. **API는 `failureClass`만으로 코드를 고르지 않는다.** `resource`는 배치 용량 예약 실패에도 쓴다. 그래서 `worker`가 영수증 코드를 같은 거래에서 남기고, `api`는 남긴 코드를 읽는다.
5. **바뀌지 않는 것.** HTTP 오류 응답, DDL(`0001_init.sql`), 권한 등록부(`db-registry.tsv`)는 그대로다. 새 결정 번호는 없고, 사용자 결정을 바꾸는 항목도 없다.

## 세 경우의 관계와 판정 순서

| 경우 | 코드 | `RunBuild` 영수증 | `worker`의 처리 | `failureClass` | 판정 순서 | 구현의 근거 오류 |
|---|---|---|---|---|---|---|
| 실행 단계 실패: 시작 전 노드 조건 | `E-RUN-002` | `Rejected` | 5분 뒤 같은 단계를 시도 번호를 올려 다시 보낸다 | 없음(대기) | 시작 전 | `ErrBeforeSession`, `ErrIsolationHeld`·`ErrDiskUnavailable`·`ErrBuilderBusy`·`errBuildMaterial` |
| 실행 단계 실패: 시작 전 입력·능력 | `E-RUN-001` | `Rejected` | 다시 보내지 않는다. `Failed` | `platform_` 분류군 | 시작 전 | `ErrInput`, 빌드 실행기 없음 |
| 실행 단계 실패: 시작한 뒤 노드 측 중단 | `E-RUN-002` | `Completed` | 5분 뒤 새 단계로 다시 실행한다 | 없음(대기) | 1 | `ErrBuildInterrupted`·`ErrCleanup`, 빌드 실행 밖 구간의 기한 경과·취소 |
| 빌드 단계 실패: 빌드 하나의 상한 초과 | `E-BUILD-002` | `Completed` | 다시 보내지 않는다. `Failed` | `resource` | 2 | 새 상한 오류(R2) |
| 빌드 단계 실패: 빌드 실패 | `E-BUILD-001` | `Completed` | 다시 보내지 않는다. `Failed` | `user_build` | 3 | 빌드 실행 안의 `ErrBuild`, 빌드 직후 검증의 `ErrArchive`(형식) |
| 플랫폼 실패: 위 어디에도 들지 않음 | `E-PLATFORM-001` | `Completed` | 다시 보내지 않는다. `Failed` | `platform_` 분류군 | 4 | 그 밖의 오류. 정본에서는 체크아웃·push 실패도 여기다(R3) |

- `Rejected` 두 행은 빌드 세션을 하나도 만들기 전의 거부에만 쓴다.
- 시작한 뒤 원인이 겹치면 순서가 앞선 하나로 닫는다.
- 노드 측 중단이 가장 앞선다. 격리·리스·정리를 확인할 수 없는 시도는 결과를 버리고 새 단계로 다시 실행한다. 그래서 빌드 실패 뒤 세션 정리가 실패하면(`ErrCleanup`) `E-RUN-002`다.
- 상한 초과는 빌드 실패보다 앞선다. 상한 관측이 있는 단계 실패는 `E-BUILD-002`다. 상한 관측이 없는 단계 실패만 `E-BUILD-001`이다.

## 근거

| 정본 | 내용 |
|---|---|
| 요약표 #22, D-019 보강 | 두 코드의 범위, `Completed`·`E-RUN-001` 폐지, `user_build`·`resource`의 경계, 세 경우의 판정 순서, 시험 |
| D-060 보강, 12 §5.2 | 빌드 영역 코드. 작업 상태로만 전달하고 문제 본문 `status`는 422다. CLI 1, MCP 도구 결과 isError. `--wait`로 기다린 작업이 `Failed`면 `status.problem.code`의 종료값을 쓰고, 문제 본문이 없으면 8이다. |
| 12 §6.2 역할별 영수증, §7 「빌더의 실행·정리」 | `RunBuild` 영수증 표. `Completed`·`E-RUN-001`을 내지 않는다. 빌드 실행 중 기한 경과는 `E-BUILD-002`, 그 밖 구간의 기한 경과는 `E-RUN-002`다. |
| 02 A.3·A.7·A.9.3 | `Operation.status.problem`, `failureClass`와 두 코드의 짝, 등록부 행(HTTP 응답 없음, CLI 1)과 원인 경계 |
| 06 §1.2·§6.3 CH-15·§12.2 F-BLD-007 | 분류 근거, 메모리 상한 초과의 격리, 빌드 상한 시험 |
| 청사진 `openapi.yaml` | `OperationStatus.problem` 설명, `getOperation` 200 예시 `buildFailed`·`buildLimitExceeded` |
| 청사진 `verification/agent-preimages.json` | `work-receipt-run-build-completed-build`(코드 `E-BUILD-001`), 새 벡터 `work-receipt-run-build-completed-build-limit`(`E-BUILD-002`) |

## 바뀐 정본 파일과 해시

| 정본 파일 | 구현 고정값 | 새 sha256 | 구현의 고정 위치 | 바뀐 내용 |
|---|---|---|---|---|
| `blueprint/openapi.yaml` | `0aae9be03e3393fbb27d14feca108f4595b39f4d7c20f37459e14900bea385e4` | `b90acc9dd20290657ce2f796f81bfa7e459bf0f1c431234ee786fc30336dd620` | `api/blueprint.sha256` 1행(`api/openapi/openapi.yaml`) | `OperationStatus.problem`에 설명을 달았다. `getOperation` 200에 예시 둘을 더했다. 형식·필수 속성·경로는 그대로다. 3차 변경(`d628513b…`, [동기화 요청](blueprint-followup-sync.md))도 이 값에 들어 있다. |
| `blueprint/verification/agent-preimages.json` | `5d50d96d6e0296a9c6fe1cc0aefb250caab6e43f8846740ac3e45e13652e95c7` | `bd0ee9c2b290083fbe7480eb1102dd508492c290f09a31019d8d118ed4b0f917` | `api/blueprint.sha256` 7행(`test/contract/testdata/agent-preimages.json`) | 벡터가 49개에서 50개가 됐다. `work-receipt-run-build-completed-build`의 코드를 `E-BUILD-001`로 바꿨고, `work-receipt-run-build-completed-build-limit`(`E-BUILD-002`)를 더했다. 다른 48개는 그대로다. |

구현 `26ae3d3e` 스냅샷에서 `./api/blueprint-pins check <ROOT>/final/blueprint`를 돌렸다. 다르다고 보고한 파일은 위 두 개뿐이다. 3차 동기화가 아직 구현에 들어가지 않았으므로, `./api/sync.sh`를 한 번 돌리면 3차와 이번 변경이 함께 들어온다.

이후 [웹훅 훅 ID와 수신 경로의 노출 판정](webhook-hook-exposure.md)(2026-12-05)이 `openapi.yaml`을 다시 바꿨다. 그래서 동기화 뒤 `api/blueprint.sha256` 1행의 최종값은 `2e5f1274905b029fa0f2cdfbfd8b4b85a8e2277004d19e3e8504b9ffdea9bed9`이다. 7행(`agent-preimages.json`)과 이 문서의 요청·시험은 그대로다.

## 구현 수정 요청

### R1. 오류 코드 등록(필수)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/platform/errcode/registry.go:38`~`:39`(상수), `:95`~`:96`(항목) | 빌드 영역 코드가 없다. | `BUILD001 Code = "E-BUILD-001"`과 `BUILD002 Code = "E-BUILD-002"`를 더한다. 두 항목 모두 `HTTPStatus: 0`, `CLIExit: 1`, `Retryable: false`다. 제목은 12 §5.2 「의미」 열 그대로다. 001은 「빌드 실패. 빌드 단계 실패·결과 검증 실패」, 002는 「빌드 하나의 상한 초과(시간·출력·메모리)」다. `RUN001`의 제목은 바꾸지 않는다. |
| `internal/platform/errcode/error.go:118`~`:127`(`ToProblem`) | `HTTPStatus`가 0인 코드는 `E-PLATFORM-001`로 바꾼다. | 그대로 둔다. 두 코드가 HTTP 오류 응답에 나가지 않게 막는 장치다. |
| 같은 패키지(새 함수) | 작업 상태에 싣는 문제 본문을 만드는 함수가 없다. | 작업 상태 전용 생성 함수를 둔다(R6). 받는 코드는 `E-BUILD-001`·`E-BUILD-002`뿐이다. `status`는 422, `retryable`은 `false`, `title`은 등록 제목이다. 작업 상태용 `status`를 등록부 항목에 따로 두어도 된다. 그때도 `HTTPStatus`는 0이다. |
| `internal/platform/errcode/error_test.go:20` | 항목 수 54 | 56 |

### R2. buildkit 어댑터의 상한 관측(필수)

지금 어댑터는 상한 초과를 따로 표시하지 않는다. 시간 초과는 `ErrBuild`로 싸고, 크기 초과는 형식 오류와 같은 `ErrArchive`로 내며, 메모리 OOM은 관측하지 않는다. 상한 초과를 나타내는 오류를 하나 더한다. 이름은 구현이 정한다. 아래에서는 `ErrBuildLimit`이라 부른다. 어느 상한인지(시간·출력·메모리)는 노드 로그에 남긴다.

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/adapters/buildkit/buildkit.go:34`~`:37` | 상한 오류가 없다. | `ErrBuildLimit`을 더한다. 상한 종류를 담는 오류형으로 싸도 된다. |
| `internal/adapters/buildkit/network.go:152`~`:156`(`export`의 defer) | `buildctl build` 실행 중 빌드 기한(`buildkit.go:183`)이 지나면 `ErrBuild`와 묶는다. 지금은 `E-RUN-001`이 된다. | `ErrBuildLimit`(시간)과 묶는다. 조건은 그대로 둔다. 빌드 문맥 자신의 기한이 지났을 때(`DeadlineExceeded`)만 묶고, 리스 소실 같은 상위 취소(`Canceled`)는 묶지 않는다. |
| `internal/adapters/buildkit/network.go:195`~`:203`(`finishExport`) | 격리 확인 뒤 `buildctl`의 실패를 모두 `sessionError("export", …)`(`ErrBuild`)로 싼다. | 격리 확인이 통과하면, `ErrBuild`로 싸기 전에 아래 두 가지를 확인한다. |
| `internal/adapters/buildkit/archive.go:35`~`:36`(`archiveDigest`) | 크기 초과와 형식 오류를 같은 `ErrArchive`로 낸다. | 크기 초과는 `ErrArchive`와 `ErrBuildLimit`(출력)으로 함께 싼다. 형식 오류는 `ErrArchive`만 낸다. |

`finishExport`에서 확인할 두 가지는 다음과 같다.

1. **출력.** 실패한 내보내기의 파일(`/output/` 아래 `outputName`) 크기가 `maxArchive`에 이르렀으면 `ErrBuildLimit`(출력)이다. `--ulimit=fsize`(`buildkit.go:275`)가 파일을 `maxArchive`에서 멈추므로, 내보내기가 실패했는데 파일이 그 크기라면 상한에 걸렸다는 관측이다.
2. **메모리.** 빌드 컨테이너(`session.name`)의 상태를 데몬에서 다시 읽는다.
   - OOM 근거가 있으면 `ErrBuildLimit`(메모리)이다.
   - 상태를 읽지 못하면 `ErrBuildInterrupted`다. 노드 측 중단이다.
   - 컨테이너가 OOM 근거 없이 끝났으면 「상한 관측이 없는 buildkitd 단독 종료」이므로 `ErrBuild` 그대로다.

**OOM 근거.**
- 종료 코드 137만으로는 판정하지 않는다. 다른 이유의 SIGKILL과 구별되지 않는다.
- 빌드 컨테이너의 OOM 기록을 근거로 쓴다. `docker container inspect`의 `State.OOMKilled`나 컨테이너 cgroup `memory.events`의 `oom_kill` 증가(빌드 시작 때 값과 비교)다.
- buildkitd는 살아 있고 단계 프로세스만 OOM으로 죽은 경우에도 근거가 잡혀야 한다. 어느 근거를 쓸지는 R9 8의 실제 OOM 주입 시험으로 정한다.
- 확인은 세션 정리(`buildkit.go:257`의 defer)가 컨테이너를 지우기 전에 한다.

**빌드 실행의 구간.**
- 구현의 `export`(`buildkit.go:310`~`:317`)가 부르는 `buildctl build` 한 번이 「빌드 실행」이다. 이 명령이 OCI 내보내기까지 하므로 그 안의 기한 경과는 `E-BUILD-002`다.
- 그 뒤의 단계는 빌드 실행 밖이다. 결과 검증(`buildkit.go:220`), 산출물 이동(`:231`), 캐시 정리(`:320`), 컨테이너 정지(`:325`), push가 여기에 든다. 이 구간에서 기한이 지나면 `context.DeadlineExceeded`만 남겨 `E-RUN-002`가 되게 한다. 지금 동작 그대로다.
- `fsize`는 빌드 단계 안의 파일 쓰기에도 걸린다. 단계 실패가 상한 때문이라고 빌드 로그 문자열로 추정하지 않는다. 위 두 근거가 없으면 `E-BUILD-001`이다.

### R3. push·체크아웃 쪽 분류(필수 1건, 중간 2건)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/builder/agent/build.go:70`~`:71`·`:87`, `internal/adapters/buildkit/archive.go:156`~`:157`(`WithOCI`) | push 때 산출물을 다시 읽다 생긴 `ErrArchive`와 레지스트리 응답 불일치(`:87`)를 `ErrArchive`로 돌려준다. `buildFailure`는 이것을 빌드 실패로 센다. | **필수.** 빌드 직후 검증(`archiveDigest`)을 통과한 산출물이다. push 단계의 오류는 사용자 빌드 실패가 아니므로 `ErrArchive`로 돌려주지 않고 push 실패로 싼다. 고치지 않으면 R4 뒤에 `E-BUILD-001`·`user_build`가 된다. 정본에서 push 실패는 `E-PLATFORM-001`이다. |
| `internal/builder/agent/build.go:73` | 기한·취소가 아닌 push 실패를 `ErrBuildInterrupted`로 싼다. 그래서 `Completed`·`E-RUN-002`(5분 뒤 새 단계)가 된다. | **중간, 기존 차이.** 정본은 `external_` 분류가 생길 때까지 `Completed`·`E-PLATFORM-001`이다. 고치거나, 재시도가 꼭 필요하다는 근거가 있으면 설계 질의로 올린다. |
| `internal/builder/agent/build.go:53`~`:54` | 체크아웃 실패를 `ErrBeforeSession`으로 싼다. 그래서 `Rejected`·`E-RUN-002`(5분 뒤 재전송)가 된다. | **중간, 기존 차이.** 정본은 `Completed`·`E-PLATFORM-001`이다. `Rejected`는 세션 전의 거부에만 쓰고, 체크아웃 실패는 거부가 아니다. 단계 기한이 체크아웃 중에 지나면 `Completed`·`E-RUN-002`다. |

두 중간 항목은 이번 결정과 별개다. D-019 해석(E 질의 11·12)과 E 판정 인계의 E-11·E-12 항목은 「소스 체크아웃·push 실패는 `Completed`·`E-PLATFORM-001`」로 정했고, 구현은 이와 다르다. 이번 결정이 `E-PLATFORM-001`을 판정 순서의 마지막 칸으로 정했으므로 함께 적는다.

### R4. 영수증 분류의 판정 순서(필수)

`internal/agent/bootstrap/builder.go:126`~`:146`(`buildFailure`)를 아래 순서로 바꾼다.

| 순서 | 조건 | 영수증 | 지금 |
|---|---|---|---|
| 1 | `ErrBeforeSession`(`ErrInput` 제외) | `Rejected`·`E-RUN-002` | `:129` 그대로 |
| 2 | `ErrBuildInterrupted`, `ErrCleanup` | `Completed`·`E-RUN-002` | `:131` 그대로 |
| 3 | `ErrIsolationHeld`, `ErrDiskUnavailable`, `ErrBuilderBusy`, `errBuildMaterial` | `Rejected`·`E-RUN-002` | `:133` 그대로 |
| 4 | `ErrInput` | `Rejected`·`E-RUN-001` | `:135` 그대로 |
| 5 | `ErrBuildLimit` | `Completed`·`E-BUILD-002` | 새 행 |
| 6 | `ErrBuild`, `ErrArchive` | `Completed`·`E-BUILD-001` | `:137`~`:139`에서 코드만 바꾼다 |
| 7 | `context.Canceled`, `context.DeadlineExceeded` | `Completed`·`E-RUN-002` | `:140` 그대로 |
| 8 | 그 밖 | `Completed`·`E-PLATFORM-001` | `:142` 그대로 |

- 5는 6보다 앞이다. `ErrBuildLimit`과 `ErrBuild`가 함께 있으면 `E-BUILD-002`다.
- 2는 5·6보다 앞이다. 지금 순서 그대로다. 상한 초과나 빌드 실패 뒤 정리에 실패하면 `E-RUN-002`다.
- `:116`~`:117`(빌드 실행기 없음 → `Rejected`·`E-RUN-001`)은 그대로다. 시작 전 능력 거부다.
- 노드 로그 `requirement=F-BLD-007`(`:138`)는 5·6 모두에 남긴다. 5에는 상한 종류도 남긴다.

### R5. CP의 영수증 분류와 코드 기록(필수)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/adapters/postgres/prepare_runbuild.go:217`~`:220`(`finishBuildReceipt`) | `RunBuild`의 `Completed`·`E-RUN-001`만 `user_build`이고 나머지는 `platform_build`다. | 다음과 같이 나눈다. `RunBuild`의 `E-BUILD-*`가 `Rejected`로 오거나 다른 동작에서 와도 `platform_build`다. |
| 같은 함수 `:221`~`:224` | 작업 상태와 `failure_class`만 쓴다. 영수증 코드는 `work_receipts`에만 남는데, `api`는 이 표를 읽지 못한다. | 같은 거래에서 실패를 확정한 코드를 `api`가 읽는 곳에 남긴다(아래 권고). |
| 같은 함수 `:214` | 코드가 없거나 `E-RUN-002`면 작업을 실패로 바꾸지 않는다. | 그대로 둔다. |
| `internal/cp/worker/supply/build_receipt.go:12`~`:17` | `E-RUN-002`만 다시 보낸다. | 그대로 둔다. `E-BUILD-*`는 다시 보내지 않는다. |
| `internal/cp/bootstrap/runbuild_worker.go:128`·`:286` | 재시도하지 않는 종결 영수증에 `E-RUN-001`을 돌려준다. | 영수증의 코드를 돌려준다. 모르는 코드는 `E-PLATFORM-001`이다. 작업 오류 기록에서 `E-RUN-001`이 빌드 실패의 뜻으로 남지 않게 한다. 우선순위는 낮다. |

`finishBuildReceipt`의 분류:
- `Completed`·`E-BUILD-001`은 `user_build`다.
- `Completed`·`E-BUILD-002`는 `resource`다.
- 그 밖은 모두 `platform_build`다. `Completed`·`E-RUN-001`, `Rejected`·`E-RUN-001`, `E-PLATFORM-001`, 모르는 코드가 여기에 든다.

**코드 기록 권고(DDL·GRANT 없음).** `worker`가 같은 거래에서 `domain_events`에 `example.codename.operation.failed` 사건을 한 행 넣는다.
- 이 사건 유형은 02 A.10에 등록돼 있다(「영속 작업 수락·종결」, Alpha). 구현에는 `internal/domain/observability/events.go:16`과 `:29`(`NewOperationEvent`)가 있으나 아직 쓰는 곳이 없다.
- `payload`의 `data`는 OpenAPI `EventData`를 따른다. `subjectRef`는 작업, `operationRef`는 작업 UID, `reason`은 코드(`E-BUILD-001`·`E-BUILD-002`)다. `source`는 `api`가 작업 하나로 찾을 수 있게 정한다.
- 권한은 이미 있다. 청사진 `0001_init.sql:2570`이 `codename_worker`에 INSERT를, `:2534`~`:2542`가 `codename_api`에 SELECT를 준다. 같은 표를 쓰고 읽는 쿼리 선례가 있다(`db/queries/reservations.sql:48`~`:55`, `db/queries/held_release.sql:28`~`:44`).
- 알림 구독이 이 사건 유형을 받으면 빌드 실패도 알림으로 나간다. A.10의 뜻과 맞다. 다른 실패에도 이 사건을 낼지는 이번 범위가 아니다.
- 이 경로가 맞지 않아 DDL이나 GRANT가 필요해지면 멈추고 설계에 질의한다.

### R6. API 작업 조회의 문제 본문(필수)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `db/queries/plans.sql:153`~`:170`(`ReadOperationDetail`), `internal/adapters/postgres/operation_read.go:31` | 빌드 실패 코드를 읽지 않는다. | R5에서 남긴 코드를 함께 읽는다. `:159`~`:163`의 `audit_events` 조회처럼 작업 단위로 부분 조회한다. 읽은 코드를 `OperationView`에 싣는다. |
| `internal/cp/rest/operation.go:145`~`:153` | `failureClass`가 `resource`면 `E-RUN-002` 문제 본문을 만든다. `user_build`에는 문제 본문이 없다. | 작업에 빌드 실패 코드가 있으면 그 코드로 문제 본문을 만든다. 없으면 지금처럼 한다. 배치 용량 예약 실패(`internal/adapters/postgres/rollout_reservations.go:163`~`:171`)의 `resource`는 계속 `E-RUN-002`다. `failureClass`만 보고 `E-BUILD-*`를 고르지 않는다. |

문제 본문은 OpenAPI `getOperation` 200 예시(`buildFailed`·`buildLimitExceeded`)의 모양을 따른다.
- `type`은 `https://docs.codename.example/problems/<코드>`다. `title`은 등록 제목이다. 예시의 짧은 제목은 `E-PLAN-001` 예시처럼 보기용 문구다.
- `status`는 422, `retryable`은 `false`다. `code`, `operationRef`, `requestId`, `instance`를 싣는다.
- `detail`은 고정 문구다. 빌드 로그 원문, 경로, 시크릿 ID를 넣지 않는다.
- `remedies`는 `fixInput` 하나다.

### R7. CLI·MCP(필수 1건)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/client/cli/stream.go:212`~`:213` | `Failed`·`PartiallyApplied`·`Held`를 모두 `E-WORK-002`(종료 8)로 끝낸다. | `Failed`이고 `status.problem.code`가 CLI 등록부에 있으면 그 코드와 종료값으로 끝낸다. `E-BUILD-*`는 1이다. 문제 본문이 없거나 모르는 코드면 지금처럼 `E-WORK-002`(8)다. `PartiallyApplied`·`Held`는 그대로다. |

- 이 규칙은 빌드에만 쓰는 것이 아니다. 배치 용량 예약 실패는 문제 본문이 `E-RUN-002`이므로 `--wait` 종료가 8에서 1로 바뀐다(D-060 보강, 12 §5.2).
- MCP의 `getOperation`(`internal/client/mcp/bindings.gen.go:209`)은 조회 도구다. 작업 상태를 그대로 돌려주므로 바꿀 것이 없다. 작업을 기다렸다가 실패를 오류로 돌려주는 MCP 도구를 더하면, 그 도구는 `E-BUILD-*`를 isError로 돌려준다.

### R8. 계약 픽스처와 핀(필수)

1. **청사진 동기화.** `./api/sync.sh <ROOT>/final/blueprint`를 돌린다.
   - `api/openapi/openapi.yaml`과 `test/contract/testdata/agent-preimages.json`이 바뀐다.
   - `api/blueprint.sha256`의 1행과 7행이 바뀐다. 7행은 위 표의 새 값이고, 1행의 최종값은 표 아래 안내의 `2e5f1274…`다.
   - 생성 코드의 타입과 함수 서명은 바뀌지 않아야 한다. 바뀌는 것은 설명 주석과 서버의 내장 명세(`embedded-spec`)뿐이어야 한다.
2. **서명 벡터.** `test/contract/workcodec_test.go:92`~`:97`에 `"work-receipt-run-build-completed-build-limit": &agentv1.WorkReceipt{}`를 더한다. `:100`이 벡터 수와 생성자 수를 대조한다.
3. **CLI 오류 표.** `test/contract/cli/testdata/error-exits.txt:37` 뒤에 `E-BUILD-001 0 1`과 `E-BUILD-002 0 1`을 더한다. `test/contract/cli/completeness_test.go:185`의 54를 56으로 바꾼다.
4. **02 A.9.3 표.** `test/contract/testdata/architecture-error-codes.txt:6` 뒤에 `E-BUILD-001 0 1`과 `E-BUILD-002 0 1`을 더한다. A.9.3의 「HTTP 응답 없음」은 0으로 적는다. 그 뒤 `test/contract/check.sh:32`의 핀을 새 값으로 바꾼다.

### R9. 시험 요구

1. **어댑터 단위 시험**(`internal/adapters/buildkit/`, 가짜 docker 실행기)
   - `buildctl` 실행 중 빌드 기한이 지나면 `ErrBuildLimit`(시간)이다. 상위 취소는 묶지 않는다.
   - 실패한 내보내기의 파일 크기가 `maxArchive`면 `ErrBuildLimit`(출력)이다. 그보다 작으면 `ErrBuild`다.
   - `archiveDigest`의 크기 초과는 `ErrArchive`와 `ErrBuildLimit`이다. 형식 오류는 `ErrArchive`만이다.
   - 빌드 컨테이너의 OOM 근거가 있으면 `ErrBuildLimit`(메모리)이다.
   - 종료 코드 137만 있고 OOM 근거가 없으면 `ErrBuild`다.
   - 컨테이너 상태를 읽지 못하면 `ErrBuildInterrupted`다.
   - OOM 근거 없이 컨테이너가 끝났으면 `ErrBuild`다.
   - push 단계의 `ErrArchive`와 레지스트리 응답 불일치는 빌드 실패 오류가 아니다(R3).
2. **영수증 분류 단위 시험**(`internal/agent/bootstrap/builder_test.go:55`~`:81`)
   - 바꿀 행
     - `:73` buildkitd exited는 `Completed`·`E-BUILD-001`이다.
     - `:77` solve timeout은 `ErrBuildLimit`과 `DeadlineExceeded`로 `E-BUILD-002`다. `ErrBuild`만 있는 행을 따로 두고, 그 행은 `E-BUILD-001`이다.
     - `:80` bad export는 `E-BUILD-001`이다.
   - 새 행
     - 출력 상한과 메모리 상한은 각각 `E-BUILD-002`다.
     - `ErrBuildLimit`과 `ErrBuild`가 함께 있으면 `E-BUILD-002`다.
     - `ErrBuildLimit`과 `ErrCleanup`이 함께 있으면 `E-RUN-002`다.
     - `ErrBuildLimit`과 `ErrBuildInterrupted`가 함께 있으면 `E-RUN-002`다.
   - 그대로 둘 행
     - `:76` cleanup failure, `:78` publish timeout, `:81` unexpected는 그대로다.
     - `:79` checkout timeout도 지금은 그대로다. R3의 중간 항목을 고치면 체크아웃·push 실패 행을 정본대로 바꾼다.
   - 모든 행에서 `Completed`·`E-RUN-001`은 0건이다.
3. **CP 단위 시험**
   - `internal/cp/worker/supply/build_receipt_test.go:20`(`Completed`·`E-RUN-001` 재전송 없음)은 그대로 둔다. `Completed`·`E-BUILD-001`과 `Completed`·`E-BUILD-002`도 재전송하지 않는 행을 더한다.
   - `internal/cp/bootstrap/runbuild_worker_test.go:34`~`:37`에서 종결 오류는 영수증 코드(`E-BUILD-001`)다.
4. **PostgreSQL 통합 시험**(실제 역할별 로그인, `finishBuildReceipt`)
   - `Completed`·`E-BUILD-001`이면 작업은 `Failed`·`user_build`가 되고, 사건이 한 행 생긴다(`reason` `E-BUILD-001`).
   - `Completed`·`E-BUILD-002`이면 `Failed`·`resource`가 되고, 사건이 한 행 생긴다.
   - `Completed`·`E-RUN-001`, `Rejected`·`E-RUN-001`, `Completed`·`E-PLATFORM-001`은 `platform_build`다.
   - `E-RUN-002`면 작업 상태가 바뀌지 않고 사건도 없다.
   - 같은 영수증을 다시 처리해도 사건은 한 행이다.
5. **API 시험**(`getOperation`)
   - 빌드로 실패한 작업의 `status.problem.code`는 영수증 코드와 같다. `status`는 422, `retryable`은 `false`이고, `detail`에 로그 원문이 없다. `failureClass`와의 짝은 `E-BUILD-001`·`user_build`, `E-BUILD-002`·`resource`다.
   - 대조 시험으로 배치 용량 예약 실패를 둔다. `resource`이고 사건이 없으므로 `E-RUN-002`가 나와야 하고, `E-BUILD-002`가 나오면 안 된다.
   - HTTP 오류 응답에는 `E-BUILD-*`가 0건이다.
6. **CLI 시험**(`--wait`)
   - `Failed`에 `E-BUILD-001`이나 `E-BUILD-002`가 실리면 종료 1이다.
   - `Failed`에 `E-RUN-002`가 실리면 종료 1이다.
   - 문제 본문이 없는 `Failed`는 종료 8이다. 모르는 코드도 8이다.
7. **계약 시험.** `test/contract` 전체를 돌린다(오류 코드 56개, A.9.3 표, 벡터 50개). `./api/blueprint-pins check`가 통과해야 한다.
8. **실제 빌더 시험**(IR-4 A, `test/integration/supply/buildkit_test.go`·`runbuild_product_test.go`)
   - `RUN false`는 `Completed`·`E-BUILD-001`이고 `user_build`다. 재전송은 0건이다.
   - 시험용으로 줄인 기한을 넘기면 `E-BUILD-002`이고 `resource`다.
   - 메모리 상한을 넘기는 단계는 `E-BUILD-002`다. 단계 프로세스만 죽는 경우와 buildkitd가 죽는 경우를 모두 둔다. 이 시험이 R2의 OOM 근거를 정한다.
   - 시험용으로 줄인 출력 상한을 넘기면 `E-BUILD-002`다.
   - 위 모든 경우에 작업 조회의 `status.problem.code`가 영수증 코드와 같다.
   - 상한을 줄이는 설정은 시험에서만 연다. 제품 기본값(20분, `maxArchive`, `--memory=2g`)은 그대로다.

## 정본 반영

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | §1 요약표 #22, §2 색인 D-019·D-060, D-019 해석의 표시와 보강·상태 줄, D-060 보강·상태 줄, B.3, B.13.9 반영 상태, B.13.10 | 결정 기록, 두 코드의 범위, 기존 코드·분류의 변화, 판정 순서, 시험 |
| 02 | §6.1, A.3 Operation 행, A.7 `failureClass` 행, A.9.3 등록부·원인 경계 | 빌드 영역 코드와 작업 상태 전달 |
| 06 | §1.2 `user_build`·`resource` 근거, §6.3 CH-15, §12.2 F-BLD-007 행 | 분류 근거와 시험 |
| 12 | §5.2 오류 표와 설명, §6.2 `RunBuild` 영수증 표와 설명, §7 「빌더의 실행·정리」 | 코드, 영수증, 기한 경과의 구간 |
| 청사진 | `openapi.yaml`, `verification/openapi-contract.py`, `verification/agent-vectors.py`, `verification/agent-preimages.json` | 설명과 예시, 계약 검사, 서명 벡터 |

DDL과 `db-registry.tsv`는 바꾸지 않았다. 검증 결과는 00 B.13.10 「정본 반영 4차」의 검증 항목에 있다.
