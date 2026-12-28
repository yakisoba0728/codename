# 운영 알림

조직에 HTTPS 채널을 등록하면 워커가 구독한 작업의 상태 변화를 자동 전송한다. 예를 들어 배포 실패와 뒤이은 복구, 백업 생성 실패와 검증 실패를 같은 채널에서 받을 수 있다. 수신기는 같은 사건이 여러 번 도착해도 한 번만 처리해야 한다.

## 채널 등록과 확인

[CLI 연결 설정](cli.md#연결-설정)을 마친 뒤 대상 조직의 관리자로 실행한다. 조회에는 `notifications:read`, 변경과 시험에는 `notifications:write` 권한이 필요하다. 두 변경 모두 `sensitive` 계획이므로 자동화 주체의 경우 승인이 필요할 수 있다.

예시를 `channel.json`으로 저장하고 `endpoint`는 직접 관리하는 허용된 HTTPS 수신기로 바꾼다. 아래 예시 주소는 시험용이다.

```json
{
  "name": "operations",
  "endpoint": "https://receiver.example.test/events",
  "eventTypes": [
    "example.codename.deployment.failed",
    "example.codename.deployment.recovered",
    "example.codename.backup.failed",
    "example.codename.backup.recovered"
  ],
  "enabled": true,
  "baseGeneration": 0
}
```

1. `ORG_ID`를 조직 UUID로 설정하고 계획을 만든다. 이 단계에서는 아직 채널이 바뀌지 않는다.

   ```sh
   codename notification set --org-id "$ORG_ID" --dry-run --from-stdin -o json < channel.json
   ```

2. 응답의 `metadata.uid`를 `PLAN_ID`로 지정한다. 계획을 검토하고 `status.digest` 전체를 `DIGEST`로 설정한 뒤 적용한다. `--if-match`에는 큰따옴표까지 포함한다.

   ```sh
   codename plan show "$PLAN_ID" -o json
   codename plan apply "$PLAN_ID" --if-match "\"$DIGEST\"" --yes
   codename notification list --org-id "$ORG_ID" -o json
   ```

3. 목록의 채널 `uid`와 `generation`을 각각 `CHANNEL_ID`, `GENERATION`으로 지정한다. 아래 시험 계획을 검토해 2단계와 같이 새 계획 ID와 digest로 적용하면 `example.codename.notification.test`를 한 번 보낸다. 시험 전송에는 자동 재시도가 없다.

   ```sh
   codename notification test --org-id "$ORG_ID" "$CHANNEL_ID" --base-generation "$GENERATION" --dry-run -o json
   codename notification show --org-id "$ORG_ID" --notification-id "$CHANNEL_ID" -o json
   ```

목록과 상세의 `lastDeliveryAt`과 `lastDeliveryStatus`는 시험과 자동 전송을 합쳐 가장 최근에 시작한 시각과 해당 시도의 결과를 표시한다. `pending`은 결과 미확정, `delivered`는 HTTP 성공, `failed`는 시도 실패다. 실패한 시도에 후속 재시도가 남아 있을 수 있다.

### 실패 원인과 다음 시도 확인

```sh
codename notification list --org-id "$ORG_ID"
codename notification show --org-id "$ORG_ID" "$CHANNEL_ID"
codename notification show --org-id "$ORG_ID" "$CHANNEL_ID" -o json
```

목록에서 채널 ID와 최근 상태를 확인한다. 상세 응답의 선택 필드 `recentDeliveries`에는 채널별로 시험과 자동 전송을 합쳐 최근 10건까지 시작 시각 역순으로 표시한다. `eventId`가 같은 행을 모으면 같은 사건의 시도 번호(`attempt`)와 결과(`status`)를 추적할 수 있다. 이전 설치에서 원인 기록을 시작하기 전의 행에는 원인과 재시도 시각이 없을 수 있다.

| `failureCode` | 확인할 항목 |
| --- | --- |
| `http-503`, `http-429` 등 | 수신기가 돌려준 HTTP 상태 코드. 서버 장애와 요청 한도, 인증 설정을 확인한다. |
| `network`, `timeout` | 연결 오류 또는 시간 초과. 수신기에 같은 사건 ID의 처리 기록이 있는지 살핀다. |
| `credential`, `destination`, `invalid-request` | 채널의 자격 버전, 허용된 HTTPS 목적지, 요청 형식을 확인한다. |
| `lease-expired`, `result-unknown` | 전송 임대가 만료됐거나 결과를 확정할 수 없다. 수신 기록과 워커 상태를 확인한다. |

`nextRetryAt`은 해당 사건에 남은 자동 재시도를 시작할 수 있는 가장 이른 시각이다. 워커 대기나 복구 잠금으로 실제 전송은 늦어질 수 있다. 후속 시도가 이미 시작됐거나 채널이 비활성·변경됐으면 이전 행에 재시도 시각을 표시하지 않는다. 시험 알림과 진행 중인 전송에도 시각을 표시하지 않는다. 응답을 받지 못한 시험은 `pending`과 전송 오류 코드가 함께 남을 수 있다. 채널을 수정한 뒤에는 새 세대로 시험 전송을 승인해 연결을 확인한다. 기존 사건은 재생되지 않는다.

### 채널 수정

같은 이름으로 수정할 때는 현재 `generation`을 `baseGeneration`으로 넣고 전체 설정을 다시 제출한다. `enabled: false`로 끄면 시험 계획도 만들 수 없다. 이 필드를 생략하면 새 채널은 활성화되고 기존 채널은 현재 상태를 유지한다. 인증이 필요하면 조직 범위에서 용도가 `notification`인 비밀 **버전 UUID**를 `credentialRef`에 넣는다([환경 변수와 시크릿](secrets.md)). 이를 생략한 변경은 기존 자격 참조를 제거한다. 워커는 해당 버전의 값을 전송 중에만 `Authorization: Bearer …`로 사용한다. 목록과 상세에서 주소와 자격은 노출되지 않으므로 원래 설정은 따로 보관한다.

REST에서는 `POST /api/v1/organizations/{orgId}/notifications/plan`과 `POST /api/v1/organizations/{orgId}/notifications/{notificationId}/test/plan`으로 계획을 만든다. 적용 경로는 `POST /api/v1/change-plans/{planId}/apply`다. 각 요청에 별도 `Idempotency-Key`를 지정하고 같은 요청을 다시 보낼 때만 그 키를 재사용한다. 적용에는 검토한 digest의 강한 `If-Match`가 필요하다.

## 구독할 수 있는 사건

`eventTypes`에는 아래 접두사와 끝 단어를 이어 붙인 정확한 이름을 중복 없이 1~32개 넣는다. 와일드카드는 없다. 표에 없는 이름이 등록돼 있어도 이 워커는 해당 사건을 만들지 않는다.

| 접두사 | 끝 단어 | 대상 |
| --- | --- | --- |
| `example.codename.operation.` | `queued`, `succeeded`, `failed`, `cancelled` | 일반 작업 전체 |
| `example.codename.deployment.` | 위 네 가지와 `recovered` | 앱 배포와 릴리스 롤백 |
| `example.codename.backup.` | 위 네 가지와 `recovered` | 백업 생성과 검증 |
| `example.codename.route.` | 위 네 가지와 `recovered` | 경로(도메인) 설정과 삭제 작업 |

- `queued`는 작업 생성 시점이다. 생성과 동시에 종료된 작업도 생성과 종료 사건이 각각 있다. `Failed`와 `PartiallyApplied`는 `failed`에 해당한다. `Held`, `RetryWait` 등 미완료 상태는 종료 알림을 만들지 않는다. 알림 설정·시험 작업과 복구 전용 DB 역할의 수동 상태 변경은 제외한다.
- `recovered`는 같은 조직·신뢰 세대·대상에서 직전 완료 결과가 실패 또는 부분 적용이고 이번에 성공한 경우다. 취소는 건너뛴다. 배포와 롤백은 같은 앱을 기준으로 함께 판정하며 백업 생성은 정책별, 검증은 백업별로 따로 판정한다. 경로는 경로별로, 설정과 삭제를 따로 판정한다. 판정 시점에 DB에서 보이는 완료 시각 순서를 사용한다. 동시 완료의 전역 순서나 서비스의 실제 정상 동작까지 보장하지 않는다.
- 한 채널에 여러 유형이 일치하면 복구, 배포·백업·경로 전용, 일반 작업 순으로 하나를 선택한다. 이후 구독을 추가해도 과거 사건은 재생하지 않는다. 서버 관측이나 백업 일정 자체를 생성하지 않는다.

같은 작업의 종료 알림이 `queued`보다 먼저 도착할 수 있다. 수신기는 `data.operationRef`로 묶은 작업이 이미 종료됐으면 늦게 도착한 `queued`로 상태를 되돌리지 않는다. `recovered`의 `operationRef`는 복구에 성공한 작업을 가리킨다. 이후 다른 작업이 실패해도 이미 기록한 복구 사건의 귀속은 바뀌지 않는다.

## 전송과 재시도

기존 작업 이력은 작업 행에서 일반 사건을 합성한다. 빌드 실패는 원인이 담긴 별도 도메인 사건도 남기지만 백업 실패는 작업 결과로 확정된다. 두 경로가 공유하는 작업 생성·종료 시점에 PostgreSQL 트리거가 활성 채널별로 `outbox` 행을 기록한다. [PostgreSQL 트리거의 트랜잭션 규칙](research/sources-operation-notifications.md#자료-1)에 따라 롤백하면 이 행도 사라진다. 커밋 후 디스패처가 River의 `notifications` 큐 등록과 발행 표시를 한 트랜잭션에서 처리한다. 큐에는 조직과 outbox 식별자만 넣는다.

워커는 매 시도마다 채널 활성 여부, 구독, 채널 세대, 설치 신뢰 세대, 자격 유효성을 확인한다. 채널을 수정하거나 끄면 이전 세대의 대기 건은 건너뛴다. 이미 전송을 위해 확보한 요청은 회수할 수 없다. 설치 복구·업그레이드 실패 등 잠금 중에는 1분 후 다시 확인한다. 전송 전에 사건과 시도 번호를 DB에 커밋하며, 같은 채널과 사건에 대해 여러 워커가 같은 시도를 확보할 수 없다.

[CloudEvents HTTP 구조화 형식](research/sources-operation-notifications.md#자료-2)의 HTTPS POST를 사용한다. `Content-Type`은 `application/cloudevents+json`이다. 본문에는 `specversion` 1.0, `id`, `source`(`/api/v1/operations/{operationId}`), `type`, UTC `time`, `data.subjectRef`와 `data.operationRef`가 들어간다. 두 참조 모두 해당 작업을 가리킨다. 실패 원문, 로그, 비밀 값은 본문에 넣지 않는다.

| 발생한 결과 | 후속 동작 |
| --- | --- |
| HTTP 2xx | 전달 완료 |
| HTTP 408·429·5xx 또는 응답을 받지 못한 일시적 전송 오류 | 10초 뒤, 다시 실패하면 60초 뒤 재시도 |
| 그 밖의 HTTP 응답, 허용되지 않은 목적지나 잘못된 요청, 자격 복호화 실패 | 추가 전송 없이 종료 |
| 시도를 확보한 워커 중단 | 30초 임대 만료 후 이전 시도를 실패로 확정하고 남은 횟수만 사용. 설치 잠금 중 재시도가 남아 있으면 잠금 해제 후 회수 |

설치 잠금으로 회수를 미루는 동안에는 만료된 시도가 `pending`으로 보일 수 있다. 만료된 시도의 뒤늦은 응답은 받지 않는다. 잠금이 풀리고 채널이 여전히 유효하면 이전 시도의 실패와 다음 시도의 시작을 한 트랜잭션에 기록한다. 같은 유형의 사건을 여러 채널이 구독하면 사건 ID는 같고, 각 채널의 성공 여부와 대기 시간, 남은 시도 횟수는 따로 관리한다.

HTTP 요청은 10초로 제한하고 리디렉션을 따르지 않는다. 대기는 고정값이며 `Retry-After`를 해석하지 않는다. 최초 요청을 포함해 채널·사건별 최대 3회이며 중단된 시도도 포함한다. DB 오류 등에 대한 River 작업 횟수 제한은 별도로 25회다. [River의 대기 처리](research/sources-operation-notifications.md#자료-3)는 이 횟수를 소모하지 않는다. 프로세스 중단 시 [실행 중 작업 회수](research/sources-operation-notifications.md#자료-4) 기준은 기본 23분이므로 재개 시각은 임대 만료보다 늦을 수 있다.

**수신기는 [CloudEvents의 `source`와 `id` 조합](research/sources-operation-notifications.md#자료-5)을 저장해 중복 처리를 막는다.** 동일 사건의 재시도는 같은 ID와 본문을 사용한다. [트랜잭션 outbox의 중복 가능성](research/sources-operation-notifications.md#자료-6)과 [HTTP 재시도 규칙](research/sources-operation-notifications.md#자료-7)을 고려해 수신 기록과 업무 처리를 함께 확정하고 중복 요청에도 2xx로 응답한다. 수신 직후 워커가 멈추면 같은 요청이 다시 올 수 있다. 전달 순서와 최종 도착은 보장하지 않는다. 알림 전송 실패로 원래 작업의 결과가 바뀌지 않는다.

## 설치와 되돌리기

기존 설치는 `0162_operation_notifications.sql`과 `0175_notification_delivery_history.sql`을 포함한 이관을 적용하고 API와 일반 워커를 함께 갱신한다. 기존 채널은 기본 활성 상태이므로 갱신 전에 수신기와 구독 유형을 검토한다. 기존 River 스키마와 디스패처를 사용하며 별도 스케줄러는 필요 없다. 신규 설치용 스키마에도 같은 변경이 들어 있다.

되돌리기 전 워커를 중지하고 대기 건과 비활성 채널을 기록한다. 0175를 되돌리면 기존 전송 기록은 유지되지만 실패 코드와 당시 채널·신뢰 세대는 사라진다. 0162의 Down은 트리거, 관련 권한·정책과 활성 여부 열을 제거한다. 기존 outbox, River 작업, 사건과 전송 기록은 보존한다. 0162를 재적용하면 비활성 설정이 기본 활성 상태로 돌아가므로 워커를 재개하기 전에 채널 설정을 다시 확인한다.
