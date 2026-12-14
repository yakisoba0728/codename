# 배포 직렬화 범위와 진행 중 롤백 판정

입력은 두 가지다. 하나는 integ/d035-fixes 독립 검증의 F1(높음, 병합 차단)·F3(중간, 정본 질의)이고, 다른 하나는 오케스트레이터의 판정 요청이다. F2(소스 배포의 빌드 구간)도 같은 검사의 문제라 함께 다룬다.

구현 줄 번호는 `integ/d035-fixes` `af8b4015` 기준이다. 검증 대상 `7b989c15` 뒤에 네 커밋이 더해졌다.

- `e2f2ed3d`·`727a9d57`: 웹훅 경로
- `2fb317b5`: 빌드 실패 CI 시험
- `af8b4015`: 소스 배포 빌드 구간의 승인 거부. F2를 부분적으로 고쳤다.

## 결론

1. **F3: 직렬화 범위는 Application이다. 배치가 아니다.** 앱 하나에는 진행 중인 앱 작업이 한 번에 하나만 있다.
   - **앱 작업**: 그 앱을 대상으로 하는 작업, 그리고 그 앱의 작업을 대상으로 하는 보류 해제 작업이다.
   - **진행 중**: 종결 단계(`Succeeded`·`Failed`·`Cancelled`·`PartiallyApplied`)가 아닌 모든 단계다. `Held`·`Cancelling`·`RetryWait`도 포함한다. 릴리스가 아직 없는 소스 배포의 `Queued`~`Publish`도 진행 중이다.
   - **같은 리비전을 D·K에 배포**: 한 계획에 두 배치를 넣는다. 작업 하나가 배치를 차례로 바꾼다(D-056 1·3항). 계획을 따로 내면 두 번째는 즉시 `409 E-RES-002`다.
   - **같은 배치에 서로 다른 리비전을 동시에 배포**: 409다. 범위를 무엇으로 정하든 결과가 같다.
   - **바로잡을 위치**: 「배치 단위 작업 직렬화」 문구는 D-055가 아니라 D-054 해석(`app restart`의 실행 형식)의 「범위와 직렬화」(00 3120행)에 있다. 12 §7의 재시작 문장(고치기 전 1673행)도 같은 뜻이다. 둘 다 앱 단위로 정정한다. 재시작 순번은 지금처럼 배치마다 발급한다.
2. **F1: 진행 중 작업이 있으면 롤백도 거부한다. 의도한 동작으로 확정한다.** 롤백은 새 `Operation`이고(02 §6.3) 앱 세대를 올린다. 그래서 같은 직렬화를 받는다. 막혔을 때는 아래 셋 중 하나로 푼다.
   - **기다린다**: 작업이 종결되면 곧바로 롤백할 수 있다. `PartiallyApplied`·`Failed`도 종결이다.
   - **취소한 뒤 롤백한다**: `operation cancel`(`safe`)로 취소하고, 정산이 끝나면 롤백한다.
   - **보류 해제로 되돌린다**: 막은 작업이 `Held`이면 `operation resolve-held`에서 되돌리기를 고른다. 해제 계획이 보류 작업을 닫고 대체 롤백을 시작한다(D-055 3항, `sensitive`·MFA).
   - 롤백이 진행 중 배포를 자동으로 대체하거나 취소하는 안은 버린다(아래 「버린 안」).
3. **409는 막은 작업을 가리킨다.** 문제 본문에 두 필드를 싣는다.
   - `operationRef`: 막은 작업의 UID
   - `remedies`: `getOperation`
   - 새 오류 코드나 새 필드는 없다.
4. **같은 검사를 앱 세대를 올리거나 앱 세대에 결속되는 모든 접수에 건다.** 지금 검사가 없거나 배치 단위인 경로가 있다.
   - 해당 경로: 비라이브 스케일, 앱 삭제, 시크릿 결속, 선언 적용, 재시작(배치 단위), GitHub 트리거
   - 이 경로들은 d035-fixes 전부터 진행 중 롤아웃을 세대로 막아 정체시킬 수 있었다. 이번에 함께 고친다(R2).
5. **GitHub 트리거는 거부하지 않고 미룬다.** 트리거 전이를 접수할 때 앱이 바쁘면 그 앱의 작업을 만들지 않는다.
   - 앱마다 가장 새 전이 하나만 남긴다. 앱이 비면 그때의 앱 세대로 새 계획과 작업을 접수한다.
   - 밀려난 중간 전이는 배포하지 않는다.
   - **병합 전**: 「만들지 않고 감사에 남김」(R-T1)만 필요하다.
   - **알파 필수 별도 과제**: 미룬 전이를 다시 접수하는 R-T2다.

사용자 결정을 바꾸는 항목은 없다. 다음은 그대로다.

- 요약표 #1~#22
- D-055·D-056의 결정 본문
- D-046 4항: 기준 세대가 바뀌면 계획은 만료된다.
- D-051의 전이별 한 번 접수

## 근거

| 정본·구현 | 내용 |
|---|---|
| D-056 1·3항 | 여러 배치에 걸친 배포는 상위 `Operation` 하나와 배치별 단계로 표현한다. 배치는 차례로 바꾼다. 실패하면 멈추고 `PartiallyApplied`가 된다. |
| D-056 4·5항, 02 §6.3(574행) | 롤백 단위는 배치이고, 대상은 그 배치의 마지막 정상 리비전이다. 롤백은 직전 정상 리비전으로 만드는 새 `Operation`이다. |
| D-055 3·5항 | `Held`는 사람이 재시도·건너뛰기·되돌리기로 푼다(`sensitive`). 릴리스 명령은 `Release`당 한 번 실행하고, 실행 기록은 앱·리비전 단위로 둔다. |
| D-054 해석(런타임 라벨과 관찰의 세대) | 봉투의 `resource_generation`과 노드 라벨 `codename.example/generation`은 앱 세대다. |
| D-054 해석(`app restart`의 실행 형식) 「범위와 직렬화」(00 3120행), 12 §7(고치기 전 1673행) | 「재시작은 배포와 같은 배치 단위 작업 직렬화를 쓴다」. 이번에 정정한다. |
| 02 §4.2 표 「부작용 준비」(373행) | 같은 앱·환경의 전환·정리를 해당 소유 범위에서 직렬화한다. |
| 06 E2E-11 | 한 CP에서 D·K(·S)에 동시 배포한다. 동일 digest, 서로 다른 그룹을 쓰고, 단절한 런타임 이외의 작업은 계속 진전해야 한다. |
| 01 F-DEP-004, P-5 | 지원 조건에서 롤백 p95 60초. 원클릭 롤백은 알파 필수다. |
| 구현 `deploy.go:500`(`AdvanceAcceptedDeployment`) | 릴리스 접수가 `applications.generation`을 1 올린다. 조건은 `generation = 기준 세대`다. |
| 구현 `prepare_step.go:86`~`:90`, `signing_step.go:214`, `signing_kubernetes.go:108`~`:109` | 단계 준비와 서명은 앱 세대가 기대값과 같을 때만 진행한다. 릴리스 작업은 릴리스 세대, 재시작은 계획의 기준 세대가 기대값이다. 다르면 `RetryWait`를 반복한다. D-035 정체의 원인이다. |

## 판정 F3. 직렬화 범위

### 앱 단위를 고른 이유

1. **펜스가 앱 단위다.** 단계 준비, 서명, 봉투, 노드 라벨이 모두 앱 세대를 본다. 앱 세대를 올리는 쓰기는 다음 여덟 곳이다.
   - 릴리스 접수: 배포, 롤백, 라이브 스케일, 소스 공급 접수, 보류 해제 되돌리기
   - 비라이브 스케일
   - 앱 삭제
   - 시크릿 결속
   - 선언 적용(`planSpecApply`·`planImportBundle`)
   
   그래서 같은 앱의 다른 배치에서 시작한 작업도 진행 중인 작업을 막는다. VM 보고의 「런타임별 별도 승인」이 이 경우다. D 작업은 `E-WORK-001`, K 작업은 `E-RES-002`로 재시도만 반복했다.
2. **배치 단위로 바꾸면 비용이 크다.** 배치별 세대를 펜스로 써야 한다. 그러면 서명 필드와 노드 라벨의 뜻(D-054 동결 항목), signer 대조, DDL이 바뀐다. 알파 범위 밖이다.
3. **펜스와 별개로 앱 단위 불변식이 있다.**
   - 릴리스 명령 원장은 앱·리비전 단위다(D-055 5항). 명령은 DB 마이그레이션처럼 앱이 공유하는 상태를 바꾼다. 서로 다른 리비전의 릴리스 둘이 같은 앱에서 겹치면 명령 둘이 같은 데이터에 동시에 돌 수 있다.
   - `Mixed`, 릴리스 이력, `lastHealthyRevision`은 앱의 작업 하나가 배치를 차례로 바꾼다는 전제 위에 있다.
4. **요구는 작업 하나로 이미 채운다.** D-056 1항이 여러 배치 배포를 작업 하나로 정했다. E2E-11의 D·K 동시 배포는 한 계획의 두 배치로 충족한다. 검증 보고 F3과 같은 판단이다.
5. **02 §4.2와 맞다.** 02 §4.2는 「같은 앱·환경의 전환·정리」를 직렬화한다.

### 두 경우

| 경우 | 앱 단위(채택) | 배치 단위(버림) |
|---|---|---|
| 같은 리비전을 D·K에 따로 승인한다(원래 결함) | 두 번째 승인은 409이고 `operationRef`는 첫 작업이다. 한 계획에 두 배치를 넣으면 작업 하나가 차례로 전환한다. | 두 작업을 모두 받는다. 두 번째 릴리스가 앱 세대를 올려 첫 작업이 정체한다. 배치별 세대 펜스가 생겨야 안전하다. |
| 같은 배치에 서로 다른 리비전을 동시에 배포한다 | 409 | 409(같은 배치) |
| 다른 배치에 서로 다른 리비전을 동시에 배포한다 | 409 | 받으면 릴리스 명령 둘이 같은 앱에서 겹칠 수 있다. D-055 5항을 어길 소지가 있다. |

### 단점과 대응

- **단절된 배치가 같은 앱의 다른 배치를 막는다.** 한 배치의 런타임이 끊겨 그 앱의 작업이 `RetryWait`에 머물면, 같은 앱의 다른 배치 작업도 기다린다. 기다리지 않으려면 그 작업을 취소(`safe`)하고 남은 배치만 새로 배포한다.
- **E2E-11 「단절한 런타임 이외 작업은 계속 진전」의 읽기**: 다른 앱의 작업과 다른 런타임의 작업을 뜻한다. 한 작업 안의 배치는 D-056 3항대로 차례로 진행하므로 단절된 배치에서 멈춘다. 이 읽기를 06에 적는다.

## 판정 F1. 진행 중 롤백

### 결정

롤백(`planReleaseRollback`)도 같은 검사를 받는다. 막히면 409를 돌려주고 막은 작업을 가리킨다. 롤백 경로에서 앱 세대를 올리는 쓰기는 `rollback.go:87` → `AcceptDeployment` → `insertRelease`다. 그래서 롤백만 따로 풀면 원래 결함이 롤백으로 다시 생긴다.

### 푸는 경로

| 막은 작업의 상태 | 다음 동작 | 근거 |
|---|---|---|
| 진행 중(`Queued`~`Drain`) | `operation wait`로 기다리거나, `operation cancel` 뒤 롤백한다. | 05 401행, 02 A.9 `planOperationCancel`(`safe`) |
| `RetryWait` 반복(멈춘 배포) | `operation cancel`로 정산을 기다린 뒤 롤백한다. 정산은 리스가 만료되고, 60초가 안 된 봉투 가운데 영수증이 없는 것이 없을 때 끝난다. 정산 결과는 `Cancelled`·`Succeeded`·`Held` 중 하나다. | 구현 `db/queries/cancellation.sql` |
| `Cancelling` | 정산을 기다린 뒤 롤백한다. | 같음 |
| `Held` | `operation resolve-held`에서 되돌리기를 고른다. 보류 작업을 닫고 대체 롤백을 시작한다. `Held` 작업은 취소 계획을 받지 않는다(`hierarchy_actions.go:212`). | D-055 3항, 12 §7 |
| `PartiallyApplied`·`Failed`·`Succeeded`·`Cancelled` | 바로 롤백한다. | 종결 단계 |

### P-5·F-DEP-004와의 관계

- 진행 중 작업이 없으면 롤백은 지금처럼 한 번에 접수된다. 롤백 p95 60초는 롤백 접수부터 잰다.
- 작업이 걸려 있으면 취소가 한 단계 더 든다. 취소 정산은 진행 중 효과가 확정될 때까지 기다리는 일이다. 어떤 방식을 골라도 이 대기는 피할 수 없다. 효과가 확정되지 않은 롤아웃 위에 다른 롤아웃을 안전하게 시작할 수 없기 때문이다.
- 05 §5.4와 오류 카드에 이 경로를 적는다.

### 버린 안: 롤백이 진행 중 배포를 대체한다

- **새 상태와 순서가 필요하다.** 「취소 요청 + 대기 중 롤백」이라는 상태를 새로 둬야 한다. 다음도 새로 정해야 한다.
  - 취소가 `Held`로 끝나는 경우
  - 대기 중인 롤백의 만료
  - 두 계획의 영향 검토 결속
- **취소의 영향 검토를 건너뛴다.** 취소 계획은 릴리스 명령이나 데이터 단계가 있으면 `change`로 오른다(`hierarchy_actions.go:213`). 대체 롤백은 이 검토를 거치지 않게 된다.
- **진행 중 효과와 경합한다.** 대체 롤백이 앞 작업의 릴리스 명령이나 전환과 겹칠 수 있다.
- **얻는 것은 클릭 하나다.** CLI·웹이 두 계획을 이어 주는 편의는 알파 뒤 별도 개선으로 둘 수 있다. 이는 정본 결정이 아니다.

## 판정 T. GitHub 트리거(정본에 없던 경우)

지금 `trigger.go:62`~`:134` `enqueueTriggeredBuild`는 승인 검사를 거치지 않는다. 적용된 계획과 작업을 바로 만들고, 기준 세대는 그때의 앱 세대다. 앱이 바쁠 때 결과는 둘 중 하나다.

- 앞 작업이 릴리스를 접수한 뒤 만든 트리거 작업은 공급 접수(`supply_revision.go:108`)에서 앱 세대를 올린다. 그래서 앞 작업이 정체한다.
- 그 밖에는 공급 접수를 늦게 한 쪽이 `E-PLAN-003`으로 실패한다. 늦게 빌드가 끝난 쪽이 최신 커밋이면 최신 커밋이 배포되지 않는다. 연속 push에서 흔히 생긴다.

정본은 트리거가 겹치는 경우를 정하지 않았다. D-051은 전이마다 한 번 접수하는 것만 정했다. 결정은 다음과 같다.

1. **미룬다.** 트리거 전이 접수 거래에서 대상 앱마다 같은 검사를 한다.
   - 바쁜 앱은 작업을 만들지 않고 「미룸」으로 남긴다.
   - 전이 자체와 head, 멱등 키는 그대로다(D-051).
   - 바쁘지 않은 앱은 지금처럼 접수한다.
2. **최신 전이 하나만 남긴다.** 앱마다 미룬 전이는 하나다. 더 새 전이가 오면 그것으로 바꾸고, 밀려난 전이는 배포하지 않는다. 바꿀 때 감사를 남긴다.
3. **앱이 비면 다시 접수한다.** `api`는 그 (소스, 참조)의 조회를 접수하는 거래마다 미룬 앱을 다시 본다. 폴링은 최대 60초 간격이고 웹훅도 같은 거래로 들어온다. SHA가 같아 새 전이가 없어도 다시 본다. 앱이 비었으면 미룬 전이로 현재 앱 세대의 새 트리거 계획과 작업을 접수한다.
4. **뒤에 온 사람의 결정이 우선한다.** 미룬 뒤 그 앱에 배포나 롤백이 접수됐으면 미룸을 버리고 감사를 남긴다. 보류 해제의 되돌리기도 롤백으로 본다.
5. **미룸은 내구 기록으로 둔다.** 감사 사건으로 판정하지 않는다. 표와 열은 R-T2가 정하고, 청사진 DDL과 등록부를 함께 고친다.
6. **이유**
   - 거부하면 연속 push의 최신 커밋이 영영 배포되지 않는다. 미루면 결국 최신 커밋이 배포된다.
   - 같은 앱에서 작업이 겹치지 않으므로 펜스 정체가 없다.
   - 02 §8.1 「늦게 온 이벤트가 현재 리비전을 과거 커밋으로 바꾸지 않는다」와 맞는다.

## 구현 수정 요청

기준은 `integ/d035-fixes` `af8b4015`다. R1~R4와 R-T1은 병합 전에 필요하다. R-T2는 알파(v0.1) 필수이지만 별도 과제다.

### R1. 앱 유휴 검사 하나로 합친다(필수, 병합 차단)

| 파일:행 | 지금 | 고칠 것 |
|---|---|---|
| `internal/adapters/postgres/deploy.go:402`~`:409` | 검사 둘을 차례로 부른다. | 아래 공통 검사 한 번으로 바꾼다. |
| `deploy.go:416`~`:436` `checkSourceDeploymentInProgress` | 다음 경우를 놓친다. ① `Held`를 뺀다. ② `planAppDeploy`일 때만 부르므로 롤백은 소스 빌드 구간을 지나친다. ③ 계획 diff의 `Intent.Source`로 소스 배포를 가린다. 그래서 diff가 `[]`인 트리거 빌드 계획(`trigger.go:87`)을 못 본다. ④ 재시작·스케일 작업을 못 본다. | 지운다. |
| `deploy.go:438`~`:456` `checkReleaseInProgress` | `releases JOIN operations`라 릴리스가 있는 작업만 본다. `Held`를 뺀다. | 지운다. |

**공통 검사**

`checkApplicationIdle(ctx, app, exclude ...work.ID)`를 둔다. 진행 중인 앱 작업이 있으면 그 작업의 ID를 실은 `E-RES-002`(R3)를 돌려준다. 질의의 뜻은 다음과 같다.

```sql
SELECT o.id
FROM operations o
LEFT JOIN operations parent
  ON o.subject_kind = 'Operation' AND parent.org_id = o.org_id
 AND parent.id = o.subject_id AND parent.scope_key = o.scope_key
WHERE o.org_id = $1 AND o.finished_at IS NULL
  AND o.action <> 'planOperationCancel'
  AND ((o.subject_kind = 'Application' AND o.subject_id = $2)
    OR (parent.subject_kind = 'Application' AND parent.subject_id = $2))
  AND o.id <> ALL($3::uuid[])
ORDER BY o.created_at, o.id
LIMIT 1;
```

- **종결 조건**: `finished_at IS NULL`은 DDL CHECK(`(finished_at IS NOT NULL) = (phase IN ('Succeeded','Failed','Cancelled','PartiallyApplied'))`)에 따라 비종결 단계와 같다.
- **부모 결합**: `ReadOperationDetail`(`db/queries/plans.sql`)의 부모 결합과 같은 조건이다. 보류 해제의 대체 롤백은 대상(subject)이 보류 작업이라, 이 결합이 있어야 앱의 작업으로 잡힌다.
- **취소 작업은 세지 않는다.** 부모가 이미 `Cancelling`으로 잡힌다.
- **잠금**: 같은 앱의 접수를 직렬화하는 잠금 아래에서 부른다. 배포 승인이 지금 잡는 앱 행 잠금이나 `LockReleaseApplication`을 쓴다. 잠금 없이 검사만 더하면 동시 승인 둘이 함께 통과한다.
- **`exclude`에 넣는 것**: 이 접수가 이미 넣은 자기 작업. 보류 해제 되돌리기에서는 부모인 보류 작업도 넣는다.

### R2. 접수 지점(필수, 병합 차단)

| 경로 | 파일:행 | 고칠 것 |
|---|---|---|
| 배포(이미지·리비전·소스)와 롤백 | `deploy.go:383`~`:414` `AcceptDeployment` | 소스 분기(`:410`) 앞에서 R1을 한 번 부른다. `exclude`는 이 계획의 작업이다. 롤백(`rollback.go:87`)도 이 경로로 같은 검사를 받는다. |
| 릴리스 생성 공통 | `deploy.go:474`~ `insertReleaseForSubject`, `InsertAcceptedRelease` 앞 | 방어 검사로 R1을 부른다. `exclude`는 이 계획의 작업이고, `subject ≠ app`이면 `subject`(보류 부모)도 넣는다. 공급 접수(`supply_revision.go:108`), 라이브 스케일(`live_scale.go:70`), 보류 해제 되돌리기(`held_resolution.go:93`)가 여기를 지난다. 공급 접수에서 바쁘면 그 소스 작업을 `E-RES-002`로 끝내고 앞 작업은 건드리지 않는다. 이미지 배포는 두 번 검사하게 되지만 같은 거래라 결과가 같다. 한 곳으로 모아도 된다. |
| 비라이브 스케일·앱 삭제 | `hierarchy_actions.go:308`~`:313`, `:333`~`:359` | 쓰기 전에 R1을 부르고, 바쁘면 409다. 배포된 앱은 지금도 `Blocked`(`:231`)다. 하지만 릴리스가 아직 없는 앱에서 소스 빌드가 진행 중이면 통과해 세대를 올린다. |
| 시크릿 결속 | `supply_secrets.go:171`~`:195` `writeSupplyBinding` | 쓰기 전에 R1. 지금은 검사 없이 `BumpSupplyApplication`(`:192`)이 앱 세대를 올려 진행 중 롤아웃을 정체시킨다. d035-fixes 전부터 있던 결함이다. |
| 선언 적용 | `spec_configuration.go:651`~ `writeSpecApplication`(`:660` `SetSpecApplication`) | 기존 앱을 갱신하는 경우(ON CONFLICT 경로)에 R1. `planSpecApply`와 `planImportBundle` 둘 다다. 새 앱 생성은 해당하지 않는다. |
| 재시작 | `restart.go:20`~`:41`, `db/queries/restart.sql:8`~`:25` | 배치 단위 `NOT EXISTS`를 지운다. 순번 발급 전에 R1을 부르고, `exclude`는 이 재시작 계획의 작업이다. 바쁘면 `PLAN003`이 아니라 409와 막은 작업을 돌려준다. 순번, `placement.generation`, `desired_replicas` 조건은 그대로다. |
| 트리거(R-T1) | `trigger.go:62`~`:134` `enqueueTriggeredBuild` | 계획을 쓰기 전에 R1. 바쁘면 그 앱의 계획·작업·알림을 만들지 않는다. 대신 감사 `trigger.deferred`를 쓰고 `nil`을 돌려준다. 감사에는 전이 번호, 관측 ID, 앱, 막은 작업을 싣는다. 전이 접수와 다른 앱은 그대로다. |
| 보류 해제 | `held_resolution.go:87`~`:94` | 부모(보류 작업)와 해제 작업 자신을 `exclude`에 넣는다. 그 밖의 진행 중 작업이 있으면 409다. |
| 취소 | `hierarchy_actions.go:314`~`:315` `planOperationCancel` | 검사하지 않는다. 막힌 앱을 푸는 경로다. |

`af8b4015`의 시험(`test/integration/postgres/api_supply_intake_test.go`)은 R1 질의로 범위를 넓힌다(R5-5).

### R3. 409 문제 본문(필수)

- **오류에 막은 작업을 싣는다.** `errcode.Error`(`internal/platform/errcode/error.go:29`)에 막은 작업 ID를 싣는 방법을 더한다. 같은 파일에 상세 문구를 단 `E-RES-002`의 선례(`RegistryCollectionInProgress`)가 있다.
- **REST 문제 본문**: `writeProblem`(`internal/cp/rest/problem.go:43`)이 다음을 채운다.
  - `operationRef`: 막은 작업의 UID
  - `remedies`: `[{action: getOperation, resourceRef: 막은 작업 UID}]`
  - 작업 조회가 `OperationRef`를 채우는 방식(`internal/cp/rest/operation.go:154`·`:169`·`:186`)을 따른다.
- **`detail`**: 막은 작업의 동작과 단계, 그리고 다음 동작을 짧게 적는다. 다음 동작은 기다림, `codename operation cancel`, `Held`일 때 `codename operation resolve-held`, 여러 배치는 한 계획으로 묶기다.
- **다른 표면**: CLI는 종료 5, MCP는 도구 결과 isError다(12 884행). AI 주체도 같은 본문을 받는다.
- **노출**: 막은 작업은 요청과 같은 앱·환경 범위에 있다. 그래서 그 ID를 내도 새로 드러나는 것이 없다.

### R4. 롤백 픽스처(필수, 병합 차단, F1)

- **고칠 곳**: `test/integration/postgres/api_image_binding_test.go:492`, 곧 `checkRebinding`의 롤백 바로 앞이다.
- **할 일**: 앞선 하위 시험이 남긴 `Queued` 릴리스 작업을 끝낸다. `finishFixtureRelease(..., model.OperationSucceeded)`를 쓴다(`api_releases_test.go:322`). 검증 보고 F1의 원인이 이 작업이다.
- **함께 볼 것**: 끝내기 전에 같은 롤백 계획의 적용이 다음과 같은지 먼저 본다. R5-4를 여기서 함께 확인한다.
  - 409와 `E-RES-002`
  - `operationRef`가 그 작업

### R-T2. 미룬 트리거의 재접수(알파 v0.1 필수, 별도 과제, 병합 비차단)

- **내구 기록**
  - 앱마다 한 행을 둔다. 열은 조직, 앱, 소스, 참조, 전이 번호, 관측 ID, 막은 작업, 미룬 시각이다.
  - api만 INSERT·UPDATE·DELETE한다. 조직 RLS와 FORCE를 적용한다.
  - 청사진 DDL, `db-registry.tsv`, 02 A.5.1의 「계획·승인·접수」 행을 함께 고친다. 표 이름은 이 과제가 12 §12.3에 적는다.
- **쓰기**: R-T1 자리에서 감사와 함께 행을 쓴다. 이미 행이 있으면 더 새 전이로 바꾼다. 밀려난 전이는 감사 `trigger.superseded`로 남긴다.
- **재평가**: `AcceptTriggerLookup` 거래(12 §12.3 2·3항)에서 SHA가 같아도 그 (소스, 참조)의 미룬 행을 하나씩 본다.
  - 앱이 R1으로 비었으면, 미룬 시각 뒤에 그 앱에 사람·AI 주체의 작업이 접수됐는지 본다. 해당 작업은 `planAppDeploy`, `planReleaseRollback`, 되돌리기를 고른 `planResolveHeldOperation`이다.
  - 그런 작업이 있으면 행을 지우고 감사 `trigger.superseded`를 남긴다.
  - 없으면 그 전이로 `enqueueTriggeredBuild`를 불러 현재 앱 세대의 계획과 작업을 만들고, 행을 지운다.
  - 작업의 `trigger_ref`는 미룬 전이의 관측 ID다. 유일키 `operations_trigger_subject`는 그대로다.
- **정리**: 앱이 보관되거나 소스 결속이 바뀌면 행을 지운다.
- **표시**: 감사 `trigger.deferred`·`trigger.superseded`와 앱의 작업 목록으로 확인한다. 응답 필드는 더하지 않는다.

### R5. 시험 요구

1. **D·K를 따로 승인(같은 리비전)**
   - 두 번째 승인은 409이고 `operationRef`는 첫 작업이다.
   - 첫 작업은 정체 없이 끝난다.
   - `TestD035IndependentApprovalsProduct`(`test/integration/docker/d035_mixed_product_test.go:59`)에 `operationRef` 단언을 더한다.
2. **한 계획에 D·K 두 배치**: 작업 하나로 차례로 전환해 성공한다. `TestD035MixedReleaseProduct`를 그대로 둔다.
3. **같은 배치에 다른 리비전**: 409다.
4. **진행 중 롤백**
   - 진행 중이면 409다. `operation cancel`로 `Cancelled`가 되면 롤백이 202이고 성공한다.
   - `Held`이면 롤백은 409다. `resolve-held` 되돌리기는 성공한다.
   - `PartiallyApplied` 뒤 롤백은 바로 202다.
5. **소스 배포의 빌드 구간**: Git·OCI 소스 작업이 `Queued`·`Build`일 때, 다음 각각이 409다. 이미지 배포, 롤백, 스케일, 재시작, 시크릿 결속, 선언 적용
6. **재시작**: 같은 앱의 다른 배치에 진행 중 배포가 있으면 409다. 지금은 배치 단위라 통과하므로, 이 시험이 그 동작을 뒤집는다.
7. **시크릿 결속 회귀**: 롤아웃이 진행 중일 때 결속 적용은 409다. 롤아웃은 세대 정체 없이 끝난다.
8. **트리거(R-T1)**
   - 진행 중 작업이 있는 앱에 전이를 접수하면 그 앱의 작업은 0건, 감사는 1건이다.
   - 같은 소스의 유휴 앱은 작업 1건이다.
   - 진행 중 작업은 정체 없이 끝난다.
9. **보류 해제**: `Held` 부모가 있어도 되돌리기 해제는 접수된다. 부모 말고 다른 진행 중 작업이 있으면 409다.
10. **취소**: 진행 중 작업이 있어도 접수된다.
11. **다른 앱**: 영향이 없다. 기존 단언을 유지한다.
12. **경합**: 같은 앱에 승인 둘을 동시에 보내면 하나만 202다. 잠금을 확인한다.
13. **R-T2(별도 과제)**
    - push A가 진행 중일 때 B와 C가 온다. A가 끝난 뒤 60초 안에 C의 작업이 하나 생긴다. B의 작업은 0건이고, B가 밀려났다는 감사가 남는다.
    - 미룬 뒤 롤백이 접수되면 미룸을 버린다.
    - 이 둘을 06 CH-12와 E2E-03에 더한다.

## 정본 반영

새 결정 번호는 없다. OpenAPI·DDL·등록부는 바꾸지 않았다. R-T2의 DDL은 그 과제가 정한다.

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-056 해석(2026-12-05)·상태 줄 | 앱 작업 직렬화, 진행 중의 뜻, 막는 접수, 진행 중 롤백과 푸는 경로, D·K 두 경우, 트리거 미룸, 409 본문, 영향 |
| 00 | D-054 해석(`app restart`의 실행 형식) 「범위와 직렬화」 | 배치 단위 문장에 정정 표시를 달고, 정정 bullet과 상태 줄 정정 기록을 더한다. 순번은 배치마다 발급한다는 것은 그대로다. |
| 00 | D-051 상태 줄 | 트리거 미룸의 교차 참조 |
| 00 | 결정 색인 D-051·D-054·D-056 행, B.3 변경 이력 | 같음 |
| 02 | §6.3 「혼합 릴리스와 릴리스 명령」 | 앱 작업 직렬화 문단 |
| 02 | §8.1 트리거 문단 | 앱이 바쁠 때의 미룸 |
| 05 | §5.4 롤백 절, §8.2 오류 카드 표 | 진행 중 작업이 있을 때의 롤백 경로, 카드 「앱 작업 진행 중」 |
| 06 | E2E-11 행 | 같은 앱의 D·K는 한 작업의 두 배치이며, 「계속 진전」은 다른 앱·런타임의 작업을 뜻한다. |
| 06 | CH-12 행 | 진행 중 앱에 온 전이는 작업 0건이고 진행 중 작업은 정체 없이 끝난다. 앱이 빈 뒤 최신 전이 하나만 접수한다. |
| 12 | §7 | 재시작 직렬화 문장(고치기 전 1673행) 정정과 「앱 작업 직렬화」 문단 |
| 12 | §12.3 트리거 문단 | 미룸과 재접수(R-T2) |

### 검증

- 바꾼 정본 다섯 개와 이 문서의 표·링크 구조 검사: 이상 0건
- 청사진 계약 검사(`openapi-contract.py`): 통과. 12를 고쳤으므로 다시 돌렸다.
- 구현 스냅샷의 `tools/parity`(134개 작업): 통과. 출력이 웹훅 판정 뒤와 같다.
- `openapi.yaml`은 바꾸지 않았다. sha256은 웹훅 판정 뒤 값 `2e5f1274905b029fa0f2cdfbfd8b4b85a8e2277004d19e3e8504b9ffdea9bed9` 그대로다. 그래서 구현 핀은 이번 판정으로 바뀌지 않는다. 검증 보고 F4의 재동기화만 남는다.
- 동결 해시 파일 `v1-freeze-manifest.md5`의 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다. `design/`·`design-gpt/`·`research/`와 `backend/` 작업 트리는 바뀌지 않았다.

## 보강(2026-12-05): R-T2 이관 0155 대조

대상은 `integ/d035-fixes` `780f0ca1`의 `db/migrations/0155_deferred_github_triggers.sql`이다. 이 이관은 `72a11cc9`가 더했다. 아래 행 번호는 이 파일 기준이다.

### 명세 대조

결과는 일치다. 명세를 바꿀 차이는 없다.

| 항목 | R-T2 명세 | 0155 | 판정 |
|---|---|---|---|
| 표 | 앱마다 한 행 | PK `(org_id, application_id)`(13행) | 맞음 |
| 열 | 조직·앱·소스·참조·전이 번호·관측 ID·막은 작업·미룬 시각 | `org_id`·`application_id`·`source_id`·`source_ref`·`transition_no`·`observation_id`·`blocking_operation_id`·`deferred_at`(5~12행). `source_ref`의 길이 CHECK와 `generation_no` 형은 `trigger_observations`와 같다. | 맞음 |
| 제약 | 명세는 열만 정했다 | 앱 FK(14행), 불변 전이 복합 FK(15~16행), 관측 FK(17행)는 `ON DELETE CASCADE`다. 막은 작업 FK(18행)는 동작 지정이 없다. (소스, 참조) 색인(20행)은 재평가 조회용이다. | 맞음. 아래 참고 1·2 |
| 권한 | api만 INSERT·UPDATE·DELETE | api는 SELECT·INSERT·UPDATE·DELETE(25행), 백업 역할은 SELECT(26행)다. 다른 역할에는 권한이 없다. | 맞음. 백업 읽기는 덤프용 표준 권한이다. 참고 3 |
| RLS | 조직 RLS와 FORCE | ENABLE·FORCE(21~22행), `tenant_scope TO codename_api`(23~24행) | 맞음 |
| Down | 명세 없음 | 표 삭제(28~29행) | 맞음 |

### 이관 번호

- 0154는 `db/migrations/0154_scope_user_deletion_review.sql`이다. `a6c5742b`(2026-12-04)가 번호를 배정했고, origin/main `26ae3d3e`에 있다.
- 0155는 로컬의 모든 브랜치·원격 참조 가운데 `integ/d035-fixes`에만 있다.
- `780f0ca1`의 이관 87개에 같은 번호가 없다. 0154 다음이 0155라 비지 않는다. 그 앞의 빈 번호(0007~0009 등)는 예전부터 있던 것이다.

### 참고(비차단)

1. **두 관측 FK의 결속.** 15~16행과 17행의 FK는 같은 `trigger_observations` 행을 가리킨다는 보장이 없다. 관측 ID는 (소스, 참조, 전이 번호)로 정해지므로 겹치는 값이다. 지금 쓰기는 한 관측 행에서 `INSERT … SELECT`로 함께 복사한다(`internal/adapters/postgres/trigger_deferred.go:29-34`). 그래서 어긋나지 않는다. 12 §12.3에 이 규칙을 적었다. DDL로 묶으려면 `trigger_observations`에 유일 제약을 더해 FK 하나로 합쳐야 한다. 그러면 기존 표가 바뀐다. 이번에는 하지 않는다.
2. **막은 작업 FK.** 런타임 역할에는 `operations`의 DELETE 권한이 없다. 작업 행이 지워지지 않으므로 동작 지정이 없어도 된다.
3. **백업 SELECT.** 26행은 정본 머리의 기본 권한(`0001_init.sql` 7~8행)과 겹친다. 해는 없다. 정본도 이관과 같은 글로 뒀다.

### 정본 반영

| 파일 | 위치 | 내용 |
|---|---|---|
| `blueprint/schema/0001_init.sql` | `-- +goose Down` 앞(4005~4028행) | 승인 블록 `-- 0155 · D-056 앱 작업 중 미룬 GitHub 트리거`. 본문은 0155의 4~26행과 같다. `SET LOCAL`은 파일 머리에 이미 있다. |
| `blueprint/verification/db-registry.tsv` | 40행 | `deferred_github_triggers` 행. 구현의 `testdata/migrated/db-registry.tsv`에 더한 행과 같다. |
| 02 | A.5.1 「계획·승인·접수」 | 표 이름과 권한 문장 |
| 12 | §4.2 「OCI·릴리스」, §12.3 트리거 문단, 부록 C 검증 기록 | 표 이름, 열·키·정리·권한, 0155 검증 기록, 현재 검사 표의 수(업무 표 141개, 133쌍) |
| 00 | D-056 해석의 보강·상태 줄, 색인 D-056, B.3 | 같은 내용 |

### 체크섬

| 정본 파일 | 이전 sha256 | 새 sha256 | 구현 고정 위치 |
|---|---|---|---|
| `blueprint/schema/0001_init.sql` | `6abf07a869ca72411e3cd11c89241dacaa1c8d8b77f8608116bd980c5a6de4ed` | `5850b8d2e060cbf647f8ca9e9f3307139d9a5b76c218ddae1ab81a93aca17ed5` | `db/migrations/blueprint.sha256` 1행(`db/schema/0001_init.sql`) |
| `blueprint/verification/db-registry.tsv` | `7feda5b007f8a95e87e09925274d6a767cc4c0d3fa3728c458035d163f83ae24` | `b3e6161aa26758653db23792280afae4d2afbf8d772fec52fbe38dce7e2baa4c` | 같은 파일 13행(`test/integration/postgres/testdata/db-registry.tsv`) |

행 번호는 `780f0ca1` 기준이다. 다른 고정 파일과 `openapi.yaml`(`2e5f1274…`)은 그대로다.

### 구현 요청(병합 전)

1. **동기화.** `./db/migrations/sync-blueprint sync <ROOT>/final/blueprint`를 돌린다. `db/schema/0001_init.sql`과 `testdata/db-registry.tsv`, `blueprint.sha256`의 두 행이 위 새 값이 된다. 적용된 `db/migrations/0001_init.sql`은 바뀌지 않는다.
2. **동등성 스크립트의 0155 절.** `db/verification/recheck-all-migrations.sh`에 0152~0154와 같은 규칙을 더한다.

   ```bash
   deferred_trigger=0
   if has_migration deferred_github_triggers; then deferred_trigger=1; fi
   awk ... -v deferred_trigger="$deferred_trigger" '
       /^-- 0155 · D-056 / { deferred_section++; omit = !deferred_trigger }
       END { if (... || deferred_section != 1 || down != 1) exit 1 }
   ```

   이 규칙이 없으면 0155 블록이 0154 절에 섞인다. 그러면 0155가 없는 참조와 비교할 때 새 설치에만 표가 생겨 실패한다. 정본은 브랜치가 함께 쓰므로, `integ/d035-fixes`보다 먼저 정본을 동기화하는 브랜치에서 이 실패가 난다.

### 검증

- **정본 검증.** `recheck-postgres.sh`(모드 인자 없음)가 통과했다. 환경은 고정 digest의 PostgreSQL 18.7과 goose v3.30.2다.
  - Up→Down→Up 뒤 업무 표 141개가 모두 RLS·FORCE다.
  - 복합 FK는 241개다(이전 237개에 4개를 더함).
  - 조건부 쓰기 역할·표 133건, 등록 TSV 차이 0이다.
  - 02 A.5.1 대조(업무 141·River 5·반영 대기 0), BP4 재현, 덤프·복원 147표가 통과했다.
- **이관 동등성.** `780f0ca1`의 `recheck-all-migrations.sh <ROOT>/final/blueprint 780f0ca1`이 통과했다(0001–0155, 87개). 구현의 `sync-blueprint equivalence-all`과 같은 명령이다. 구현 작업 트리를 건드리지 않도록 `780f0ca1`을 스크래치에 풀고 `GIT_DIR`로 돌렸다.
- **요청 2의 근거.** origin/main `26ae3d3e`(0001–0154, 86개)와 비교했다.
  - 지금 스크립트는 실패한다. 차이 28행이 모두 `deferred_github_triggers`다.
  - 요청 2를 넣은 사본은 통과한다.
- **문서 검사.** 02·12·00과 이 문서의 구조 검사 이상은 0건이다. `openapi-contract.py`와 `tools/parity`(134개 작업, 출력 같음)도 통과했다.
- **보존.** 동결 해시 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다. `design/`·`design-gpt/`·`research/`, `backend/` 작업 트리, 작성자 트리 `/tmp/cn-d035-fixes`는 바뀌지 않았다.

## 보강(2026-12-05): S-3 채택과 앱 직렬화

입력은 오케스트레이터의 판정 요청이다. main 통합 브랜치 `integ/main-next`(main `dabe3d43` + `integ/d035-fixes` `76ecfdcf`)에서 S-3 제품 시험이 이 판정의 앱 직렬화에 걸려 `409 E-RES-002`로 실패했다. 아래 구현 줄 번호는 이 브랜치의 `f4695086` 기준이다.

### 충돌

- **채택 뒤 흐름.** 운영자 채택(요약표 #20)은 미결 사건의 작업(아래 O)을 `Held(result-unknown)`로 둔 채 새 기준만 기록한다(`internal/adapters/postgres/transition_adoption.go:98-169`). 제품 시험도 채택 직후 O가 `Held`인지 확인한다(`test/integration/docker/s3_transition_product_test.go:223`, `s3_k3s_product_test.go:176`). 그다음 같은 앱에 후속 릴리스를 계획·적용한다(`s3_transition_product_test.go:228`·`:262`, `s3_k3s_product_test.go:181`).
- **막히는 곳.** 릴리스 접수의 앱 유휴 검사(`deploy.go:442` → `application_idle.go:35-58`)가 O를 진행 중으로 세어 409를 낸다. 그래서 후속 롤아웃이 O의 실행을 넘겨받는 인수 경로(`transition_baseline.go:138-160` `StartAdoptableRollout`)에 닿지 못한다.
- **예외만 두면 생기는 문제.** 지금은 O를 닫는 코드가 없다.
  - 인수는 롤아웃 기록에서 O의 실행을 새 실행으로 바꿀 뿐이다(`internal/domain/releases/adoption.go:75`).
  - 작업 행에는 현재 실행만 투영한다(`rollout.go:96-122`).

  그래서 O는 끝까지 `Held`로 남는다. 앱 유휴 검사 말고도 비종결 작업을 세는 검사가 둘 있다.
  - AI 주체의 동시 작업 상한 3(`plans.go:420-433`, `db/queries/plans.sql:137`)
  - 선언 적용의 목록 변경 검사(`spec_configuration.go:393-398`)

### 선택지 비교

| 안 | 내용 | 판정 |
|---|---|---|
| (1) 후속 배포만 허용 | 채택된 작업의 후속 배포만 받고, 그 밖의 직렬화는 유지한다. | **고쳐서 채택.** 지금은 O를 닫는 코드가 없다(위). 예외를 한 번만 주면 후속 배포 하나 뒤부터 다시 409다. 그러면 #20이 버린 ③ 「보류와 재생성」처럼 앱이 계속 막힌다. 예외를 계속 주면 O가 영구히 `Held`로 남아 위의 두 검사에 계속 잡힌다. 그래서 O를 닫는 시점을 함께 정한다. 이것이 (4)다. |
| (2) 모두 막고 별도 복구 | `Held` 차단을 유지하고, 채택 뒤 보류 해제로 푼다. | **기각.** 이유는 넷이다. ① 동작별 MFA 확인이 한 번 더 든다. ② 되돌리기는 이미 서비스 중인 리비전으로의 롤백을 강제한다. ③ 구현의 보류 해제는 `result-unknown`을 받지 않는다(`deployment_holds.go:46-48`). ④ 12 §6.3은 운영자가 첫 후속 전환을 적용해 채택을 소비한다고 적는다. 이 안은 D-015의 「이후 승인 작업」을 보류 해제 하나로 좁힌다. |
| (3) 채택 시 종결 | 채택 적용 거래가 O를 종결 단계로 옮기고 감사로 잇는다. | **기각.** 이유는 셋이다. ① 한 사건에 채택이 여럿 필요할 수 있다. 라우트가 둘인 배치는 라우트마다 채택이 있어야 인수된다(`transition_baseline.go:290-345`). 그런데 채택 계획은 O가 `Held`일 때만 받는다(`transition_adoption.go:62-64`). ② `api`에는 작업 단계를 고칠 권한이 없다(청사진 `0001_init.sql:2599-2600`). ③ 채택이 이전 작업의 상태를 바꾸게 된다. S-3 4항은 「채택은 과거 성공이나 실제 상태 변경으로 기록하지 않는다」, 12 §6.3은 기존 의도를 「미결로 보존한다」고 적는다. |
| (4) 채택 승계 | 채택으로 보류 단계의 전환이 모두 닫힌 O를 배포 계열 접수에서 세지 않는다. O는 `Held`로 남고, 첫 후속 롤아웃이 O의 실행을 인수하는 `worker` 거래에서 종결한다. | **채택.** |

### 결론

1. **세지 않는 작업.** 아래 조건 (ㄱ)~(ㄹ)을 모두 채운 O는 배포 계열 접수의 앱 유휴 검사에서 막는 작업으로 세지 않는다.
2. **인수할 때 종결.** O는 채택 뒤에도 `Held(result-unknown)`다. 첫 후속 롤아웃이 O의 실행을 인수하는 거래에서 O를 종결한다. 종결 단계는 `PartiallyApplied`나 `Cancelled`이며, `Succeeded`로는 닫지 않는다.
3. **나머지 직렬화는 그대로다.** 다음은 지금처럼 409다.
   - 다른 진행 중 작업
   - 채택되지 않았거나 일부만 채택된 보류
   - 다른 사유의 보류
   - 배포 계열이 아닌 접수
4. **결정 기록을 뒤집지 않는다.**
   - 그대로인 것: 요약표 #20, D-015의 사용자 결정 줄과 S-3 보강·해석, D-055·D-056 결정 본문
   - 더하는 것: D-056 해석(앱 작업 직렬화)에 보강으로 예외 하나. #20(2026-12-04)이 만든 경우를 직렬화 해석(2026-12-05)이 다루지 않았기 때문이다.
   - OpenAPI·DDL·등록부는 바꾸지 않는다.

### 정확한 조건

**세지 않는 작업 O**(넷 모두 참)

| # | 조건 |
|---|---|
| (ㄱ) | O는 접수와 같은 조직이고 대상(`subject_kind='Application'`, `subject_id`)이 접수하는 그 앱이다. 부모 결합으로 잡힌 작업(보류 해제의 자식)은 해당하지 않는다. |
| (ㄴ) | O는 `Held`이고 사유가 `result-unknown`이다. `cp-history-regressed`는 D-057 로컬 잠금 해제로만 풀고(12 §7), 그 밖의 사유는 채택 대상이 아니므로 둘 다 뺀다. |
| (ㄷ) | O의 미완료 단계(`operation_steps.completed_at IS NULL`)에 서명된 의도(`signed_envelopes`가 있는 `step_signing_intents`)가 하나 이상 있다. 그 의도는 모두 전환 의도다. 전환 의도는 `edge`의 `ApplyRoute`와 `cluster-connector`의 `EnsureRevision`이다. 그 (대상, 자원)마다 (조직, `previous_operation_id`=O, `target_id`, `resource_id`)가 같은 채택 행이 있다. |
| (ㄹ) | 그 채택 행의 채택 작업은 `planAdoptOperationTransition`이고 `Succeeded`다. 프로젝트·환경이 O와 같고 대상이 O다. 채택 증거의 `Application`이 O의 앱이다. |

- (ㄷ)·(ㄹ)은 `api`가 지금 읽을 수 있는 열만 쓴다.
  - `operation_steps`
  - `step_signing_intents`의 단계·대상·자원·역할·동작
  - `signed_envelopes` 키
  - `transition_adoptions`

  영수증·펜스 표는 `api`가 읽지 않으므로 쓰지 않는다.
- 펜스는 채택 계획이 이미 맞췄다. O는 `Held`라 새 의도를 서명하지 않는다. 그래서 (O, 대상, 자원)의 채택 행은 하나다(`transition_adoption.go:67-76`).
- 검사는 지금처럼 앱 행 잠금 아래에서 같은 거래로 한다.

**예외를 켜는 접수(배포 계열)**

이 접수들은 실행이 롤아웃을 시작한다. 그때 `StartAdoptableRollout`이 O의 실행을 인수한다. 라이브 스케일은 적용이 릴리스를 만드는 스케일(`tx.hierarchyReview.liveScale`)이다. 정본에서는 「릴리스를 만드는 스케일」로 적는다.

| 접수 | 호출 위치 |
|---|---|
| 이미지·리비전 배포, 롤백, 라이브 스케일, 소스 공급의 릴리스 | `deploy.go:442`(`insertReleaseForSubject`). 호출자는 `AcceptDeployment`(`deploy.go:405`, 롤백은 `rollback.go:87`에서), `acceptLiveScale`(`live_scale.go:70`), `supply_revision.go:108`이다. `subject = app`일 때만 켠다. 보류 해제 되돌리기(`held_resolution.go:93`, `subject ≠ app`)는 켜지 않는다. |
| 라이브 스케일의 앞 검사 | `hierarchy_actions.go:340`. 스케일 적용은 라이브·비라이브를 가르기(`:362`) 전에 여기서 검사한다. `tx.hierarchyReview.liveScale`일 때만 켠다. 라이브 스케일은 이어서 `acceptLiveScale`에서 `deploy.go:442`를 한 번 더 지난다. |
| 소스 배포 접수 | `deploy.go:403` |
| 공급 접수 | `supply_intake.go:74` |
| 트리거, 미룬 트리거의 재접수 | `trigger.go:72`, `trigger_deferred.go:118` |
| 재시작 | `restart.go:28`·`:153` |

**예외를 켜지 않는 접수**

다음 접수는 롤아웃을 시작하지 않으므로 O를 인수하지 않는다. 이 접수에 예외를 주면 O가 계속 남는다.

- 앱 삭제(`hierarchy_actions.go:309`): O를 영구히 남긴다.
- 비라이브 스케일(`hierarchy_actions.go:340`에서 `liveScale`이 아닐 때): 릴리스 없이 앱 스펙만 바꾼다(`:365-367`).
- 시크릿 결속(`supply_secrets.go:167`)
- 선언 적용의 앱 갱신(`spec_configuration.go:656`)
- 보류 해제(`deployment_holds.go:98`)

**한 번만인가**

- **예외는 횟수가 아니라 상태로 정한다.** O가 채택으로 닫혀 있고 아직 인수되지 않은 동안만 O를 세지 않는다.
- **동시에 받는 후속 작업은 하나다.** 받은 후속 작업 자신이 진행 중이므로 다음 접수를 막는다(일반 직렬화).
- **인수는 한 번이다.** 첫 인수 거래가 O를 종결한다. 그 뒤에는 예외가 없다.
- **인수 전에 끝난 후속 작업.** 후속 작업이 인수 전에 취소나 실패로 끝나면 O는 그대로 `Held`다. 다음 배포 계열 접수가 다시 예외를 받는다.
- **채택 사용은 따로 한 번이다.** 채택을 봉투에 쓰는 것은 signer의 사용 행이 한 번으로 막는다(D-015 보강). 이 예외는 사용 여부를 보지 않는다. 직접 라우트 계획처럼 앱 작업이 아닌 첫 후속이 채택을 이미 썼어도, 그 뒤의 롤아웃은 O를 인수해야 하기 때문이다.

**다른 조직·앱으로 새지 않는 조건**

- 막는 작업 후보 O마다 따로 판정한다. 다른 앱의 채택은 이 앱의 O를 덮지 않는다.
- 채택 행은 (조직, O)로만 찾는다. 같은 대상·자원이라도 다른 사건 O′의 채택은 세지 않는다.
- 조직 RLS와 복합 키 때문에 다른 조직의 행은 보이지 않는다.
- 채택 증거의 앱 일치((ㄹ))는 인수 검사의 조건(`transition_baseline.go:181`·`:324-325`)과 같다.

### 인수할 때 종결

- **거래**: `StartAdoptableRollout`의 인수 거래에서 O를 종결한다. 이 거래는 `useAdoptedConnector`·`useAdoptedDockerRoute` → `state.Start` → `writeRollout`을 한 번에 커밋한다. 인수 검사가 실패하면 종결도 함께 롤백한다. 그러면 O는 `Held`로 남고 후속 작업은 시작하지 않는다.
- **단계**: 보류 해제가 부모를 닫는 규칙(`held_resolution.go:198-207`)을 그대로 쓴다.
  - 완료된 앞 단계가 있으면 `PartiallyApplied`, 없으면 `Cancelled`다.
  - `Succeeded`·`Failed`는 쓰지 않는다. 보류 단계의 결과는 모르는 채로 둔다.
  - 전환에서 보류된 작업은 앞의 준비 단계가 완료돼 있으므로 `PartiallyApplied`다. 이는 롤아웃 상태의 인수 결과(`adoption.go:75`)와 같다.
- **사유**: 종결 단계에서는 `reason`을 비운다. DDL(`0001_init.sql:1243-1244`)과 OpenAPI `OperationStatus`의 조건부 규칙이 그렇게 정한다. 새 사유 값이나 `failureClass`는 두지 않는다.
- **감사**: 같은 거래에 `operation.adoption-takeover`를 남긴다. 필드는 다섯이다.
  - `parent`: O
  - `successor`: 인수한 작업
  - `adoptions`: 채택 작업 ID 목록
  - `previousReason`: `result-unknown`
  - `phase`: 종결 단계
- **보존**: 다음은 바꾸지 않는다.
  - O의 서명 의도·봉투·영수증(`ResultUnknown` 포함)
  - 채택·확인·사용 행
  - 보류가 생길 때의 감사

  #20의 「기존 보류 이력은 감사로 연결」과 S-3 4항의 「기존 미결 이력은 보존하고 채택 기록과 연결」은 이 기록들과 새 감사로 충족한다.
- **권한**: `worker`에는 이미 작업 단계·사유·종결 시각의 UPDATE 권한(`0001_init.sql:2599`)과 감사 INSERT 권한이 있다.

### 보류 해제와 409 안내

- **보류 해제**: O에 채택이 하나라도 커밋되면 O의 `planResolveHeldOperation`은 계획 단계에서 `E-RES-002`다.
  - S-3의 「이미 닫힌 사건」과 같은 코드다.
  - 사건 하나에는 해제 경로를 하나만 둔다. 그래야 O가 후속 작업과 같은 자원을 두고 다시 움직이지 않는다.
  - 지금 구현은 `result-unknown` 해제를 `E-PLAN-003`으로 거부한다(`deployment_holds.go:46-48`). 그래서 이 항목은 병합을 막지 않는다.
- **409 안내**: 채택된 O가 여전히 막는 경우가 둘 있다. 배포 계열이 아닌 접수와, 채택이 일부만 된 경우다. 이때 `detail`(`errcode.ApplicationOperationInProgress`)에 다음 동작을 적는다.
  - 남은 전환은 채택한다(`codename operation adopt-transition`).
  - 그다음 배포·롤백·재시작으로 인수한다.

  지금 문구는 `Held`면 보류 해제를 안내한다. `operationRef`·`remedies`는 그대로다.

### 근거

- **#20이 정한 흐름.** #20 질의에서 고른 1안의 제품 결과는 「영향받은 서비스·배치마다 운영자 확인이 한 번 필요하고, 그 전까지 배포는 보류」였다. 권장 이유는 「영구 보류가 아니다」였다([일괄 판정 검토 Q1](batch-ruling-review-opus.md)). 정본도 같은 흐름을 적는다.
  - D-015 사용자 결정 줄: 「새 기준은 이후 승인 작업의 기대값으로 쓰며, 원래 사건과 이전 시도의 결과는 감사 이력으로 보존한다」
  - 12 §6.3: 「운영자는 현재 프로필에서 첫 후속 전환을 적용해 채택을 소비한다」

  채택 뒤 첫 배포가 409면 이 흐름이 막힌다. (2)는 확인을 두 번으로 늘린다.
- **D-056이 `Held`를 세는 이유가 채택된 O에는 없다.** 해석의 이유는 셋이었다.
  - **앱 세대 펜스.** O는 새 효과를 낼 수 없다.
    - 채택은 이전 쓰기 주체가 막히고 이전 의도가 만료된 뒤에만 적용된다(S-3 3항, `transition_review.go:203-209`).
    - `Held` 작업은 단계를 시작하지 않는다(`steps.go:141-150`).
    - 보류 해제도 받지 않는다(위).
  - **릴리스 명령 원장.** 릴리스 명령의 결과 불명은 채택 대상이 아니다. 그런 의도가 미완료 단계에 남으면 (ㄷ)이 거짓이다.
  - **`Mixed`와 마지막 정상 리비전.** 인수는 채택 기준으로 배치의 서비스 중 리비전을 정한 뒤 새 실행을 시작한다(`adoption.go:47-77`). 작업 하나가 배치를 차례로 바꾼다는 전제는 그대로다.

  그래서 「효과를 낼 수 있는 앱 작업은 한 번에 하나」라는 불변식은 이 예외 뒤에도 성립한다.
- **종결을 인수 시점에 두는 이유.**
  - 인수 뒤에는 O의 실행이 롤아웃 기록에 없으므로 다시 진행할 수 없다. 그때가 O가 실제로 끝나는 시점이다.
  - `worker`가 그 거래를 이미 갖고 있고 권한도 있다.
  - 채택이 여럿이면 모두 끝나야 인수되므로 (3)의 문제가 없다.
- **배포 계열로 좁힌 이유.** 받은 후속 작업이 곧 O를 인수하게 하려는 것이다. 그래야 O가 `Held`로 남는 기간이 첫 후속 롤아웃의 시작에서 끝난다.
- **트리거도 배포 계열에 넣는 이유.** 미룬 트리거는 채택 뒤 다음 조회 접수에서 접수되어 O를 인수할 수 있다.
  - 이는 R-T2(뒤에 온 사람의 배포·롤백이 미룸을 버림)와 D-051의 권한을 그대로 따른다.
  - 채택 계획 자체는 MCP·자동화에 열지 않는다(S-3 2항).
  - 채택 뒤의 작업은 각자의 승인 규칙을 따른다.

### 구현 요건

기준은 `integ/main-next` `f4695086`이다.

| ID | 내용 | 병합 |
|---|---|---|
| R-S1 | `checkApplicationIdle`에 채택 승계 예외를 둔다. 배포 계열 호출 위치에서만 켠다(인자 또는 별도 함수). `hierarchy_actions.go:340`은 `liveScale`일 때만 켠다. 막는 작업 후보에서 (ㄱ)~(ㄹ)을 모두 채운 O를 뺀다. 남은 후보가 있으면 지금처럼 가장 이른 것을 409로 돌려준다. 질의의 뼈대는 아래와 같다. | 차단 |
| R-S2 | `StartAdoptableRollout`의 인수 거래에서 O를 종결한다. 단계 규칙, `reason` NULL, `finished_at`, 감사를 함께 커밋한다. 인수가 실패하면 함께 롤백한다. | 차단 |
| R-S3 | 채택이 커밋된 O의 `planResolveHeldOperation`은 계획 단계에서 `E-RES-002`다. | 비차단(지금 `E-PLAN-003`으로 거부) |
| R-S4 | 채택된 O가 막을 때의 409 `detail` 문구 | 비차단 |
| R-S5 | 아래 시험. T-S1과 그 보조, T-S2의 10을 뺀 전부, T-S3은 병합 전에 필요하다. T-S2-10은 R-S3과 함께 넣는다. | 차단 |

R-S1 질의의 뼈대다. `o`는 기존 질의의 후보 작업이고 `$4`는 배포 계열 여부다.

```sql
AND NOT ($4::boolean
  AND o.subject_kind = 'Application' AND o.phase = 'Held' AND o.reason = 'result-unknown'
  AND EXISTS (SELECT FROM operation_steps s
      JOIN step_signing_intents i ON (i.org_id, i.operation_id, i.step_no) = (s.org_id, s.operation_id, s.step_no)
      JOIN signed_envelopes e ON (e.org_id, e.operation_id, e.step_no, e.sequence_no)
                               = (i.org_id, i.operation_id, i.step_no, i.sequence_no)
      WHERE (s.org_id, s.operation_id) = (o.org_id, o.id) AND s.completed_at IS NULL)
  AND NOT EXISTS (SELECT FROM operation_steps s
      JOIN step_signing_intents i ON (i.org_id, i.operation_id, i.step_no) = (s.org_id, s.operation_id, s.step_no)
      JOIN signed_envelopes e ON (e.org_id, e.operation_id, e.step_no, e.sequence_no)
                               = (i.org_id, i.operation_id, i.step_no, i.sequence_no)
      WHERE (s.org_id, s.operation_id) = (o.org_id, o.id) AND s.completed_at IS NULL
        AND ((i.role::text, i.authorized_action) NOT IN (('edge', 'ApplyRoute'), ('cluster-connector', 'EnsureRevision'))
          OR NOT EXISTS (SELECT FROM transition_adoptions a
              JOIN operations adopted ON (adopted.org_id, adopted.id) = (a.org_id, a.adoption_operation_id)
              WHERE (a.org_id, a.previous_operation_id, a.target_id, a.resource_id) = (o.org_id, o.id, i.target_id, i.resource_id)
                AND adopted.action = 'planAdoptOperationTransition' AND adopted.phase = 'Succeeded'
                AND (adopted.project_id, adopted.environment_id, adopted.subject_id) = (o.project_id, o.environment_id, o.id)
                AND (a.evidence->>'Application')::uuid = o.subject_id))))
```

### 시험 요건

**T-S1 허용 1건(제품 시험)**

`TestS3ProductDockerTransitionAdoption`·`TestS3ProductKubernetesTransitionAdoption`을 고치지 않고 통과시킨다. 다음 단언을 더한다.

- 후속 릴리스 적용이 202다.
- 인수 뒤 O는 `PartiallyApplied`이고 `finished_at`이 있으며 `reason`이 NULL이다. `Succeeded`가 아니다.
- 감사 `operation.adoption-takeover` 1건이 O·후속 작업·채택 작업을 잇는다.
- O의 `work_receipts`(`ResultUnknown` 포함)와 `transition_adoptions` 행은 채택 직후와 같다.
- 기존 단언은 유지한다. 채택 사용 1건, 더 높은 펜스, 다음 배포 202(`assertS3RolloutWaitsForRouteSigner`)다.

**T-S1 보조: 배포 계열 접수**

실제 PostgreSQL 통합 시험이다. T-S2의 픽스처로 채택된 O(인수 전)를 만든다. 접수마다 픽스처를 새로 만들고 롤백·라이브 스케일·재시작을 하나씩 보낸다. 각각 202이고 O는 그대로 `Held`다. 인수와 종결은 T-S1이 본다.

**T-S2 여전히 막히는 경우**

실제 PostgreSQL 통합 시험이다. 필요하면 픽스처로 행을 만든다.

| # | 상태 | 기대 |
|---|---|---|
| 1 | 채택 없는 `Held(result-unknown)` | 배포 409, `operationRef`는 O |
| 2 | 라우트 둘 중 하나만 채택 | 배포 409. 나머지를 채택하면 202 |
| 3 | 채택 행이 있어도 사유가 `cp-history-regressed`·`risk-escalated`·`policy-changed` | 409 |
| 4 | 채택된 O(인수 전)에서 앱 삭제·시크릿 결속·앱 선언 적용·비라이브 스케일 | 409, `operationRef`는 O |
| 5 | 채택된 O에 배포 둘을 동시에 보냄 | 하나만 202. 다른 하나는 409이고 `operationRef`는 먼저 받은 후속 작업 |
| 6 | 후속 작업을 받은 뒤(인수 전) 다른 배포 | 409, `operationRef`는 후속 작업 |
| 7 | 같은 환경에서 앱 X의 보류는 채택, 앱 Y의 보류는 채택 없음 | Y 배포 409, X 배포 202 |
| 8 | 다른 조직에 같은 모양 | 그 조직 배포 409. 채택 행이 보이지 않는다. |
| 9 | 같은 대상·자원에 다른 사건 O′의 채택만 있음 | O를 세므로 409 |
| 10 | 채택된 O에 보류 해제 계획 | `E-RES-002`, 새 작업 0건 |
| 11 | 인수 검사 실패(픽스처로 채택 증거의 배치를 바꿈) | O는 `Held`, 인수 감사 0건, 후속 작업은 시작하지 않음 |
| 12 | 후속 작업을 인수 전에 취소 | O는 `Held`. 다음 배포가 다시 예외를 받아 202 |

**T-S3 무력화**

각 변형에서 지정한 시험이 실패해야 한다.

| 변형 | 실패해야 할 시험 |
|---|---|
| (ㄷ)의 「모두」를 「하나 이상」으로 바꿈 | T-S2-2 |
| (ㄴ)의 사유 검사를 뺌 | T-S2-3 |
| 채택 행을 (조직, 대상, 자원)으로만 찾음 | T-S2-9 |
| 예외를 모든 접수에 켬 | T-S2-4 |
| `hierarchy_actions.go:340`에서 예외를 켜지 않음 | T-S1 보조의 라이브 스케일 |
| O별 판정 대신 같은 환경에 채택이 있으면 통과 | T-S2-7 |
| 인수할 때 종결을 뺌 | T-S1의 O 단계 단언 |
| 종결을 인수 검사 전의 별도 거래로 옮김 | T-S2-11 |
| 검사를 앱 행 잠금 밖에서 함 | T-S2-5(반복 실행) |

### 정본 반영

| 문서 | 위치 | 내용 |
|---|---|---|
| 00 | D-056 보강(2026-12-05)·상태 줄·색인·B.3 | 채택 승계 예외와 인수 종결 |
| 00 | D-015 보강(2026-12-05)·상태 줄·색인 | 채택 뒤 사건 작업의 수명. 요약표 #20 행은 바꾸지 않는다. |
| 02 | §6.3 앱 작업 직렬화 문단 | 예외와 종결 두 문장 |
| 05 | §5.4 롤백, §8.2 「앱 작업 진행 중」 카드 | 채택된 보류는 배포·롤백·재시작이 이어받음 |
| 12 | §6.3 운영자 채택 문단, §7 «앱 작업 직렬화» 뒤의 새 문단 «채택된 보류의 예외» | 사건 작업의 수명, 예외 조건과 접수 목록, 인수 종결 |

### 참고(비차단)

- **보류 해제 안내와 구현의 차이.** D-056 해석과 05·12는 `Held`면 보류 해제의 되돌리기로 풀라고 안내한다. 그런데 구현의 보류 해제는 `risk-escalated`만 받는다(`deployment_holds.go:46-48`, `held_resolution.go:189`). 그래서 채택할 수 없는 `result-unknown` 보류에서는 앱을 풀 길이 없다. 신원 교체 없이 ACK만 잃은 경우가 그 예다. 이번 판정 전부터 있던 차이다. D-055 3항의 결과 불명 해제를 구현하는 별도 과제로 다룬다. 사유별 해제 경로와 구현·시험 요건은 [보류 사유별 해제 경로 판정](held-resolution.md)(2026-12-05)에서 정했다.

### 검증

구현 줄 번호와 스키마는 `integ/main-next` `f4695086`에서 읽기 전용(`git show`·`git grep`)으로 대조했다. 코드와 시험은 돌리지 않았다.

- **접수 지점.** 앱 유휴 검사의 호출 11곳을 켬·끔 표와 하나씩 맞췄다.
  - 라이브 스케일이 `hierarchy_actions.go:340` 검사를 먼저 지난다는 것을 확인해 켬 표와 R-S1에 넣었다.
  - 롤백(`rollback.go:87` → `AcceptDeployment`)과 재시작(`releases.Plan.Restart`)은 롤아웃 워커의 `StartRollout` → `StartAdoptableRollout`(`internal/cp/bootstrap/releases.go:244-245`)으로 인수 경로에 닿는다.
- **제품 시험의 전제.** 두 제품 시험 모두 보류 단계가 2번이라 1번 단계가 완료돼 있다(`s3_transition_product_test.go:126`, `s3_k3s_product_test.go:102`). 그래서 T-S1의 `PartiallyApplied` 기대가 종결 규칙과 맞는다.
- **R-S1 질의의 열과 권한.**
  - 열: `step_signing_intents`의 `role`(`agent_role`에 `edge`·`cluster-connector`)과 `authorized_action`(CHECK에 `ApplyRoute`·`EnsureRevision`), `transition_adoptions`의 키와 `evidence`(0152).
  - 증거의 `Application`은 태그 없는 `work.ID` 필드다(`internal/ports/transition_adoption.go:19`). `MarshalText`가 UUID 문자열을 내므로(`internal/platform/work/work.go:125`) `::uuid` 변환이 맞다.
  - `api` 읽기 권한: `operation_steps`(`0001_init.sql:2171`), 의도의 키·대상·자원·역할·동작(0146·0148의 열 단위 GRANT), 봉투 키(0146), `transition_adoptions`(0152).
  - 질의 자체는 실행하지 않았다.
- **인용.** 요약표 #20 행(00:49), D-015 사용자 결정 줄, S-3 요건 4항([s3-k5-requirements](s3-k5-requirements.md)), 일괄 판정 검토 Q1의 원문과 맞췄다.
- **문서 검사.** 이 문서와 00·02·05·12의 구조 검사(표·링크·앵커) 이상은 0건이다. `openapi-contract.py`는 종료 0, `tools/parity`는 통과했다(134개 작업).
- **보존.** 동결 해시 md5는 `1f319a8573518570dbf48a055d5369ab` 그대로다. 요약표 #20 행은 바뀌지 않았다. `design/`·`design-gpt/`·`research/`, `backend/` 작업 트리(`ci/speedup`, 변경 0), 통합 트리 `/tmp/cn-integ-main-next`(`f4695086`, 변경 0), 작성자 트리 `/tmp/cn-d035-fixes`·`/tmp/cn-advisory-ledger`는 건드리지 않았다.
