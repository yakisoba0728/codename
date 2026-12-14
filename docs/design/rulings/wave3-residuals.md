# 후속 잔여 묶음 판정(wave3)

- **날짜**: 2026-12-08
- **근거 브랜치**:
  - `fix/backend-residuals` `3dacd6f1`
  - `fix/failed-candidate-followups` `bd633258`
  - `fix/e2e15-journey` `b3489498`
- **지키는 규칙**: 새 결정 번호와 새 오류 코드는 없다. OpenAPI·와이어 v1(D-054)·DDL·등록부도 바꾸지 않는다.

## 1. CLI 표시: 문제 본문이 없는 원격 실패

**사실.** `internal/client/cli/stream.go:219`는 `Failed`인데 `status.problem`이 없거나 모르는 코드이면 `E-WORK-002`로 표시한다. 12 §5.2는 이 실패에 대해 다음을 이미 정했다.
- 안정 코드 없이 확정한 실패다(Docker `Verify` 준비 마감 초과 등).
- 오류 코드를 새로 만들거나 빌려 쓰지 않는다.
- CLI 종료는 8이다.

**판정.**
- `E-WORK-002`는 「결과 불명」이다. 결과가 확정된 `Failed`에 쓰면 뜻이 틀리고, 금지된 차용이다.
- 종료 8과 새 코드 금지는 그대로 둔다.

### R-1. 표시

- **사람 출력.** 오류 카드의 코드 자리에 「코드 없음」을 적는다. 함께 보이는 것은 다음과 같다.
  - 작업 ID
  - 마지막 단계(예: `Verify`)
  - `failureClass`(있을 때)
  - 안내: 「작업이 실패로 끝났다. `codename operation show <작업 ID>`로 사유를 확인하라」(2026-12-15 정정: 명령 트리에 `operation get`은 없고 `operation show`다. 05 §3.4)
- **`-o json`·`yaml`.** 문제 본문을 만들어 내지 않는다. 받은 종결 `Operation` 문서를 그대로 내보낸다. 자동화는 종료 8과 `status.phase`로 분기한다.
- **모르는 코드.** `status.problem.code`가 CLI 레지스트리에 없는 코드(새 서버 등)이면, 받은 문자열을 그대로 표기하고 종료 8이다.
- **`PartiallyApplied`·`Held`.** 지금처럼 `E-WORK-002`다. 이번 판정의 범위가 아니다.
- **시험.**
  - 문제 본문 없는 `Failed`에서 종료 8, 「코드 없음」, JSON 출력이 `Operation`과 같은지.
  - 모르는 코드에서 문자열이 보존되는지.

## 2. 게이트웨이 수신함

**사실.**
- `inboxEnd`(`internal/cp/gateway/inbox_end.go`)는 `ErrDenied`이면 `inbox-denied`로, 그 밖이면 `inbox-unavailable`로 세션을 끝낸다.
- `gatewayInbox.Insert`(`internal/cp/bootstrap/gateway.go:190`)는 256 KiB를 넘는 프레임을 `ErrDenied`로 거부한다.
- `InsertReceipt`(`internal/adapters/postgres/receipt.go:23`)는 DB 역할이 `Gateway`가 아니거나 조직이 비면 `ErrTenantScope`를 돌려준다. 이 경우 고정 원인은 `store`다.
- 노드 와이어 상한은 1 MiB(`agentwire/wire.go:16`)다. 수신함 열은 `CHECK (octet_length(frame) BETWEEN 1 AND 262144)`다.

**판정.**
- **DB 역할 불일치는 `unavailable`이 맞다.** 노드의 잘못이 아니라 CP 구성 결함이다. 그래서 노드를 거부 상태로 보내지 않는다. 다만 실행 중에 처음 발견하면 안 된다.
- **256 KiB 초과는 거부 종료가 맞다.** 같은 프레임을 다시 보내도 받을 수 없다. `unavailable`로 두면 재전송 머리가 막힌 채 끝없이 돈다. 격리(신원 격리)는 아니다. 격리는 신원 위조·중복의 증거에 쓰는 보안 상태다. 크기 초과는 노드 결함이다.
- **두 상한은 따로 둔다.** 1 MiB는 와이어(D-054 동결, 하향 봉투에도 쓰임)의 전송 상한이다. 256 KiB는 수신함으로 가는 상향 보고의 상한이다. 와이어를 바꾸지 않고, 노드가 만들 때 지킨다.

### R-2. 수신함 처리

- **gateway.**
  - 크기 초과는 `inbox-denied`와 다른 고정 사유 `inbox-frame-too-large`로 끝낸다. Connect 코드는 지금처럼 거부다.
  - 설치 불일치는 지금처럼 `inbox-denied`다.
- **gateway 기동 점검.** 저장소 역할이 `Gateway`인지 기동할 때 확인한다. 아니면 역할이 시작하지 않는다.
- **실행 중 `ErrTenantScope`.** 다음 두 경우는 `unavailable`로 끝내고 고정 원인 `config`를 남긴다. 오류 원문은 남기지 않는다.
  - 역할 불일치
  - 빈 조직
- **노드.** 수신함으로 가는 모든 상향 메시지에 형식별 상한을 둬서, 만들 때부터 서명 바이트가 256 KiB 안에 들게 한다. 대상은 영수증·관찰 요약·진행 체크포인트·인벤토리 보고다.
  - 나눌 수 있는 보고(자원별 관찰)는 나눠 보낸다.
  - 영수증은 필드 상한으로 보장한다. 영수증은 연접 재전송(12 §6.3) 때문에 빠뜨릴 수 없다.
  - 서명 벡터에 최대 크기 사례를 더한다.
- **시험.**
  - 256 KiB+1 프레임에서 고정 사유 `inbox-frame-too-large`가 남는지.
  - 노드 생성기가 최대 입력에서도 256 KiB 이하인지.
  - 역할이 틀린 DB 자격으로 gateway가 기동하지 않는지.

## 3. 미분류 dispatch 오류와 취소 뒤 서명 거부

**사실.**
- `stepWorker.Work`(`internal/adapters/queue/river.go:219`)는 분류되지 않은 오류를 `errcode.Of(err)`, 곧 `E-PLATFORM-001`로 River 기록에 남긴다.
- 원 오류는 어디에도 남지 않는다.

**판정.**
- **원 오류 문자열은 로그에 남기지 않는다.** 원문에는 DSN·조직 자료·비밀 이름이 섞일 수 있다. 수신함 경고와 같은 규칙(고정 원인)을 따른다.
- **그 대신 닫힌 고정 라벨로 남긴다.**
- **취소가 커밋된 뒤 `signer`가 서명을 거부한 것(`trust.ErrDenied`)은 취소의 결과다.** 그래서 `E-WORK-003`이고, `JobCancel`이다.

### R-3. 기록과 분류

- **경고 한 줄.** handler의 기본 갈래에서 다음 필드를 남긴다.
  - `operation`
  - 단계 종류
  - River `attempt`
  - `dispatch_failure`
- **`dispatch_failure`의 닫힌 값.**
  - `store`
  - `deadline`
  - `canceled`
  - `signer-unavailable`
  - `signer-denied`
  - `codec`
  - `other`
- **`trust.ErrDenied`.** 이 오류가 오면 같은 조직 거래에서 작업 상태를 다시 읽는다.
  - 취소가 커밋된 상태(`Cancelling`·`Cancelled` 또는 취소 의도 기록)이면 `E-WORK-003`으로 바꿔 `JobCancel`한다.
  - 아니면 지금처럼 `E-PLATFORM-001`이고, 라벨은 `signer-denied`다. 이 경우의 코드 재분류는 이번 판정 범위가 아니다.
- **시험.**
  - 취소 커밋 뒤의 서명 거부가 재시도 없이 `E-WORK-003`인지.
  - 미분류 오류의 로그에 원문 없이 라벨만 있는지.

## 4. 실패 후보 정리 후속

**사실.** 노드는 정책 세대가 맞지 않는 봉투를 영수증 없이 버린다. `internal/agent/session/session.go:324`에서 `ErrWorkDenied`를 받으면 `nil`을 돌려준다.

**판정.**
- **재발행은 미수락 입증 뒤에 한다.**
  - CP는 거부를 받지 못한다. 그래서 그 봉투는 D-055 미수락 입증(만료 + 5초 뒤의 저널 증명, 영수증 없음)으로 효과 없음을 확정한다.
  - 그 뒤 현재 `SessionLease` 세대로 같은 단계 키의 새 attempt를 한 번 낸다. 이는 [실패 후보 정리 후속](failed-candidate-followups.md) R-1, [N3](n3-secret-delivery-held.md) 「효과 없음 확인」과 같은 규칙이다.
  - 두 번째도 미수락 입증이면 지금 R-1대로 정리를 `Failed`로 정산한다. 후보는 `Retained`에 남는다.
- **노드 동작은 바꾸지 않는다.** 노드가 거부 영수증을 보내게 하는 방식은 택하지 않는다. 노드가 서명하지 않은 봉투에 대해 응답을 내는 길이 되기 때문이다.
- **R-7 잔여 인스턴스 표시는 OpenAPI 변경 없이 할 수 있다.**
  - `ApplicationStatus.conditions[]`의 `Condition.type`은 자유 문자열(최대 64자)이고, `message`는 1024자다.
  - 그래서 조건명 `RetainedInstances`와 사유 `FailedCandidateRetained`를 02 A.7에 등록했다.

### R-4. 재발행과 표시

- **재발행.**
  - 정리 봉투의 만료를 지나 미수락 입증이 서면 효과 없음으로 확정한다.
  - attempt를 올려 현재 세대로 한 번 다시 낸다.
  - 대기 상한은 봉투 만료에 따른다. 새 타이머는 두지 않는다.
- **표시.** 잔여 인스턴스가 있는 앱에 조건 하나를 둔다.
  - `type: RetainedInstances`, `status: "True"`, `reason: FailedCandidateRetained`
  - `message`에는 (리비전, 순번, 만든 작업)을 적는다. 길면 「외 N개」로 줄인다.
  - 회수되면 조건을 `False`로 바꾼다. (보충(2026-12-08)으로 바뀜: 남은 것이 없으면 조건을 내지 않는다.)
  - 기계 분기는 `reason`으로 한다. `message`는 해석하지 않는다.
- **시험.**
  - 세대 불일치 버림에서 미수락 입증 → 재발행 → 수락까지 이어지는지.
  - 두 번 버림에서 `Failed`·`Retained`가 되는지.
  - 조건이 보이는지, 회수 뒤 조건이 바뀌는지.

## 5. E2E-15 로그

**사실.**
- `workcodec/compat.go:26`의 `Negotiate`는 hello의 `JournalSchemaVersion`이 CP의 값과 같아야 협상한다.
- 구현은 hello 값을 1로 두고, 노드 SQLite 저널의 이관 버전만 5로 올렸다.
- 로그 수신 소켓 배선은 다음과 같다.
  - 출하 배선: `deploy/roles`의 drop-in(`CODENAME_LOG_INTAKE_SOCKET`), tmpfiles `d /run/codename/log-intake 2750 codename-worker codename-log-intake`, 그룹 `codename-log-intake`
  - 코드: `logIntakeEndpoint`(`internal/cp/bootstrap/route_roles.go:36`)는 설치 프로그램의 일반 UID 변수만 있어도 기본 경로로 켜진다. 그러면 디렉터리가 없을 때 역할이 시작하지 않는다.
- `b3489498`은 노드의 워크로드 로그 수집을 `WorkloadLogBytes`가 양수일 때만 켠다.

**판정.**
- **구현이 맞다.**
  - hello의 저널 스키마 값은 CP와 맞춰야 하는 호환 값(D-054 9항)이다. 노드 로컬 이관 버전과는 다르다.
  - 이 값을 5로 올리면 같은 값을 요구하는 모든 CP와 협상이 깨진다. 그것은 expand/contract가 필요한 와이어 호환 변경이다.
  - 그래서 [E2E-15 판정](e2e15-cancel-logs.md)의 「hello가 보내는 저널 스키마 버전은 5」를 정정한다. 바뀌는 것은 노드 로컬 이관 버전(`SchemaVersion` 5)이다. hello 값은 1을 유지한다.
  - N-1을 구별해야 하면 저널 스키마가 아니라 hello 능력 목록으로 한다.
- **소켓은 경로를 설정했을 때만 켠다.**
  - 출하 설치에서는 drop-in이 경로를 설정하므로 기본으로 켜진다.
  - 일반 설치 UID 변수만으로는 켜지 않는다.
  - 켜진 뒤 디렉터리가 없으면 기동 실패다. 명시한 구성의 닫힌 실패이므로 맞다.

### R-5. 협상 값과 소켓 범위

- **저널 스키마 값.** hello의 `JournalSchemaVersion`은 협상 값으로 둔다. 노드 로컬 이관 버전과 분리한다. 시험으로 4→5 로컬 이관 뒤에도 hello 값이 1이고 협상이 성공하는지 본다.
- **소켓을 켜는 조건.** `logIntakeEndpoint`는 다음 둘 중 하나일 때만 켠다.
  - `CODENAME_LOG_INTAKE_SOCKET`이 설정됨
  - 로그 전용 상대 UID 변수(`CODENAME_LOG_GATEWAY_UID`·`CODENAME_LOG_WORKER_UID`)가 설정됨

  `CODENAME_WORKER_UID`·`CODENAME_GATEWAY_UID`는 켜진 뒤 상대 UID를 채우는 데만 쓴다.
- **소켓 시험.**
  - 일반 UID 변수만 있으면 소켓을 열지 않고 정상 기동하는지.
  - 출하 drop-in이면 켜지는지.
- **노드 수집 기본값.** 기본 꺼짐(`b3489498`)은 E2E-15 8·9단계가 통과할 때까지의 임시 상태로 허용한다.
  - F-OBS-001(P-5)과 E2E-15 판정 ④ 때문에, v0.1 RC 수용 전에 출하 노드 설정의 기본값은 양수여야 한다.
  - 그 전까지 E2E-15는 미충족으로 적는다.

## 정본 반영

| 파일 | 위치 | 내용 |
|---|---|---|
| `final/12-impl-blueprint.md` | §5.2 「안정 코드 없이 확정한 실패」 다음 | CLI 표시(R-1) |
| `final/12-impl-blueprint.md` | §4.4 수신함 보존 다음 | 수신함 상한과 gateway 처리(R-2) |
| `final/02-architecture.md` | A.7 | `RetainedInstances`·`FailedCandidateRetained` 등록 |
| `final/00-decisions.md` | B.3 | 변경 기록 한 행 |
| `final/README.md` | 설계 판정 목록 | 이 판정 한 행 |

R-3·R-4 재발행·R-5는 구현 요건이다. 정본 문장은 바꾸지 않았다. [E2E-15 판정](e2e15-cancel-logs.md)에는 정정 표시를 달았다. 변경 차이는 `wave3-residuals.diff`다.

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `cdac0e3dd07a47868c18c20b96d5703b1d53700e702ce26f339c3bf7654f76a7` | `30d7a4626a0e55ccf264472a1c5ba99835f2c8b9105d0e0ea9d368c5f6e1e37d` |
| `final/02-architecture.md` | `3800a614ee5becb1e5cb6812c4f2a6d4cce2ce56d7e7c463053d58677a55ddd9` | `0d6ba39b2bce9e346d6c6ce01bd20e7b4ff118208d6442c8e77d6d2b3c1eceef` |
| `final/12-impl-blueprint.md` | `cd9538f5813fee8c783c5ca8c3a6c34589e1dec0ff03960f8b50ccab103c6066` | `6e9b5070d9a29ea593c57893122e155d7d411bc3456eb8364663fddcdd2670fa` |
| `final/README.md` | `20247d7a55cd4eaebc5851564c1a092a9c0c5d1931b89cf57b3471003a30603d` | `f367fc11c415039540b701075e80861a1f5bc6103b8460436284ce5ee1269296` |

00·12·README의 이전 값은 N9 판정의 새 값과 같다. 구현 쪽 고정 파일(`backend/**/*.sha256`·`*.lock`)은 이 문서들을 고정하지 않는다.

### 동결 해시

`v1-freeze-manifest.md5`는 동결 당시의 기록이므로 고치지 않았다. 이 파일의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다.

## 검증

- **변경 범위.** 판정 직전에 `final/*.md` 전체의 md5를 떠 두었다. 지금과 다른 것은 위 네 파일뿐이다.
- **링크·앵커·표.** 판정 문서와 바뀐 정본 파일에서 이상 0건이다.

## 보충(2026-12-08): `RetainedInstances`가 없을 때의 표시

**질의.** 구현 `3613f8bb`의 동작은 다음과 같다.
- 실패 후보가 남으면 `conditions[]`에 `RetainedInstances` `True`를 낸다.
- 남은 것이 없으면 조건을 아예 내지 않는다.

R-4는 「회수되면 `False`」였다. 그런데 체크포인트(`Retained`)만으로는 「회수됨」과 「처음부터 없음」을 가릴 수 없다. `False`를 내려면 회수 이력을 따로 기록해야 한다. 회수 단계(R-4 회수 띠)는 아직 구현되지 않았다.

### 판정: (b) 남은 것이 없으면 조건을 내지 않는다

- **조건은 지금 관측을 요약한 것이다.** 이 조건이 답하는 물음은 「지금 남은 실패 후보가 있는가」 하나다. 그래서 조건이 없으면 「없음」으로 읽는다. 회수됨과 처음부터 없음을 앱 상태에서 가를 필요가 없다.
- **회수 이력은 이미 작업 단계 이력에 있다.** 「잔여 후보 회수」 단계와 그 결과는 작업 단계 이력에 남는다(실패 후보 정리 후속 R-7). 체크포인트에 같은 이력을 또 두면 두 기록이 어긋날 수 있다. 앱 상태를 계산하는 데 쓰지도 않는다.
- **(a)는 택하지 않는다.** 체크포인트 형식이 늘어나고, 그 이력을 언제 지울지라는 새 규칙이 생긴다. 이로써 R-4의 「회수되면 `False`」 문장은 바뀐다.

### R-9. 표시 규칙(필수)

- **조건을 낼 때와 내지 않을 때.**
  - `Retained`에 실패 후보가 하나 이상이면 `RetainedInstances` `True`를 낸다. 사유는 `FailedCandidateRetained`이고, `message`는 R-4 그대로다.
  - 하나도 없으면 조건을 내지 않는다.
  - `False`와 `Unknown`은 쓰지 않는다. 관측이 없어 알 수 없는 경우는 지금처럼 앱의 `phase`·다른 조건이 맡는다.
- **기계 분기.** 조건이 있고 값이 `True`인지로 판단한다. 조건이 없으면 잔여가 없다는 뜻이다.
- **조건이 사라질 때.** 회수 단계가 정산되면 같은 거래에서 체크포인트의 `Retained`가 비워진다. 그 다음 상태 계산부터 조건이 사라진다. 회수했다는 사실은 작업 단계 이력으로 보인다.
- **시험.**
  - 잔여가 있으면 `True`, 없으면 조건이 없어야 한다.
  - 회수 띠가 구현된 뒤에는 회수 정산 직후 조건이 사라지고, 작업 이력에 회수 단계가 남아야 한다.
- **정본.** 02 A.7의 등록 행은 `False`를 말하지 않는다. 그래서 정본 문장은 바꾸지 않았다.

## 보충(2026-12-08): 마지막 단계의 표기

**질의.**
- 구현 `3c020e74`는 문제 본문 없는 `Failed`의 CLI 카드에 「마지막 단계」를 `status.step`(숫자)로 보인다.
- R-1의 예시(`Verify`)처럼 이름을 보이려면 `Operation`에 필드가 있어야 한다.
- 지금 `OperationStatus`에는 `phase`(종결 뒤에는 `Failed`)·`step`·`attempt`뿐이다. 단계 이력 API도 없다.

### 판정: (b) 필드를 더한다

- **숫자만으로는 부족하다.**
  - 「단계 3」은 사용자가 무엇을 고칠지 알려 주지 못한다. 오류 카드의 목적(D-044 복구 흐름)에 미치지 못한다.
  - 웹 SC-05(배포 진행)도 같은 값이 필요하다. CLI만 대기 중에 본 단계를 기억하는 방식은 표면마다 답이 달라진다.
- **필드.** `Operation.status.lastActivePhase`, 선택 필드다.
  - 값 집합은 기존 `OperationPhase`의 작업 단계 일곱(`Resolve`·`Build`·`Publish`·`Prepare`·`Verify`·`Shift`·`Drain`)이다. 새 어휘는 만들지 않는다.
  - `Queued`·`RetryWait`·`Cancelling`과 종결 값은 넣지 않는다.
- **언제 싣나.** `phase`가 `Failed`·`Cancelled`·`PartiallyApplied`·`Held`이고 작업이 한 번이라도 작업 단계에 들어갔을 때만이다. 다른 때는 생략한다.
- **유도.**
  - 읽을 때 `status.step`이 가리키는 작업 단계의 계획 단계에서 유도한다. 정리 단계를 거쳤으면 실패를 확정한 단계에서 유도한다(12 §5.2 「정리 단계를 거쳐도 이 값은 바꾸지 않는다」와 같다).
  - DDL은 더하지 않는다. 기존 기록으로 유도할 수 없으면 구현하지 말고 따로 보고한다.

### R-10. 구현(필수)

- **OpenAPI.** `OperationStatus.lastActivePhase`를 더한다. 형식은 `$ref: OperationPhase`에 작업 단계 일곱만 허용하는 제약이다.
  - 구현 `api/openapi/openapi.yaml`과 청사진 `final/blueprint/openapi.yaml`, `api/blueprint.sha256`을 함께 갱신한다.
  - 웹 생성 타입도 다시 생성한다.
- **CLI.**
  - 카드의 「마지막 단계」는 `lastActivePhase`가 있으면 그 이름이다. 번역 문구는 05의 단계 이름을 따른다.
  - 없으면 「단계 N」이다(`3c020e74`의 지금 동작).
  - JSON 출력은 받은 문서 그대로라 바꿀 것이 없다.
- **시험.**
  - Docker `Verify` 준비 마감 초과에서 `lastActivePhase: Verify`와 카드 문구가 맞아야 한다.
  - 정리 뒤에도 값이 `Verify`로 남아야 한다.
  - `Queued`에서 취소하면 필드가 없어야 한다.
  - 스키마 검증으로 허용 밖 값은 거부돼야 한다.

### 정본 반영(보충)

| 파일 | 위치 | 내용 |
|---|---|---|
| `final/02-architecture.md` | A.3 `Operation.status` 행 | `lastActivePhase` 등록 |
| `final/12-impl-blueprint.md` | §5.2 CLI 카드 문장 | 마지막 활동 단계, 없으면 단계 번호 |
| `final/00-decisions.md` | B.3 | 변경 기록 한 행 |

변경 차이는 `wave3-residuals.supplement.diff`다.

| 정본 파일 | 이전 sha256 | 새 sha256 |
|---|---|---|
| `final/00-decisions.md` | `2d85fa556a217507073dcbfbddbd1e4b7aaebfa91977a515cd8421ac988484e5` | `5a8345bfa6e357191a01e8d9445eda0c1619fe97d231d62716925d222609cd78` |
| `final/02-architecture.md` | `0d6ba39b2bce9e346d6c6ce01bd20e7b4ff118208d6442c8e77d6d2b3c1eceef` | `ecd4f41ab464b5a67e708d58f3b3c79033dab81864f1043cc9ec6aa2ebc06941` |
| `final/12-impl-blueprint.md` | `b5d190be8903ec0f2f38885f4e22ff6b04e42bfabde051e27bd7f8761b4e5b86` | `10d3862bca45778d7f98270e35e174c519fdaea1328855c69f9e84dacf440b56` |

동결 md5 `1f319a8573518570dbf48a055d5369ab`는 그대로다.
