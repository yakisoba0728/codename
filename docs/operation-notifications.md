# 운영 알림

조직에 Discord 봇 또는 HTTPS 웹훅을 등록하면 워커가 구독한 작업의 상태 변화를 자동 전송한다. 예를 들어 배포 실패와 뒤이은 복구, 백업 생성 실패와 검증 실패를 같은 채널에서 받을 수 있다. [English guide](en/operation-notifications.md)

## 채널 등록과 확인

[CLI 연결 설정](cli.md#연결-설정)을 마친 뒤 대상 조직의 관리자로 실행한다. 조회에는 `notifications:read`, 변경과 시험에는 `notifications:write` 권한이 필요하다. 두 변경 모두 `sensitive` 계획이므로 자동화 주체의 경우 승인이 필요할 수 있다.

### Discord 봇 연결

조직 설정에서 **시크릿 → 시크릿 추가**를 열고 조직 범위와 `notification` 용도를 고른다. 봇 토큰만 줄바꿈과 `Bot ` 접두어 없이 저장한다. 시크릿 계획을 검토하고 적용한 뒤 **알림 → 알림 채널 추가 → Discord 봇**을 선택한다. 대상 텍스트 채널의 숫자 ID, 시크릿 버전과 구독 사건을 지정한다. 봇에는 대상 채널의 채널 보기와 메시지 보내기 권한이 필요하다. [Discord 메시지 전송 규격](research/sources-operation-notifications.md#discord-create-message)을 참고한다.

CLI에서도 설정할 수 있다. `ORG_ID`는 조직 UUID, `DISCORD_CHANNEL_ID`는 Discord 텍스트 채널 ID다. 프로젝트와 환경 기본값이 없는 조직 컨텍스트에서 실행한다. 첫 명령의 입력 예시는 소유자만 읽을 수 있고 토큰만 담긴 파일이다. 토큰을 명령행, 환경 변수, URL, 채널 설정 JSON에 넣지 않는다. 이미 알림용 조직 시크릿이 있으면 첫 명령을 건너뛴다.

```sh
codename secret set DISCORD_BOT_TOKEN --org-id "$ORG_ID" \
  --purpose notification --base-generation 0 --from-stdin --dry-run -o json \
  < ./discord-bot-token
```

[시크릿 계획을 검토하고 적용](secrets.md#계획-검토와-적용)한다. 시크릿의 `status.versionRef`를 `VERSION_ID`로 사용한다. 값을 넣은 계획의 UUID와 같다. 시크릿 UID와 버전 번호는 사용할 수 없다.

```sh
codename notification set --org-id "$ORG_ID" --name chat-alerts \
  --discord-channel-id "$DISCORD_CHANNEL_ID" --credential-id "$VERSION_ID" \
  --event-type example.codename.deployment.failed \
  --event-type example.codename.deployment.recovered --dry-run -o json
```

등록 계획의 `discordChannelId`와 구독 사건을 확인하고 아래 절차로 적용한다. 활성화하면 그 시점부터 발생한 구독 사건이 실제로 전송된다. 시험 전송은 별도 계획이다. [채널 세대로 시험 전송](#확인한-채널-세대로-시험-전송)한 뒤 전송 이력에서 시험의 `eventId`를 찾아 Discord 메시지와 대조한다. 시험을 적용하면 실제 메시지를 한 건 보낸다.

- `--discord-channel-id`와 `--endpoint-file`은 함께 쓸 수 없다. Discord의 토큰 포함 웹훅 URL은 받지 않는다. REST에서는 `endpoint`에 정확히 `https://discord.com/api/v10/channels/<숫자 ID>/messages`를, `credentialRef`에 알림용 조직 시크릿 버전 UUID를 넣는다.
- [Discord Bot 인증](research/sources-operation-notifications.md#discord-bot-authentication)은 워커가 전송할 때만 헤더에 추가한다. 메시지에는 한영 제목, 사건 유형, UTC 시각, 작업 ID, 사건 ID만 표시한다. 멘션은 차단하며 로그와 원본 오류를 보내지 않는다.
- 채널 목록과 상세는 전송 방식과 수신 주소, 인증 정보를 반환하지 않는다. 편집할 때 방식을 다시 선택하고 채널 ID와 버전을 다시 지정한다. 봇 토큰을 교체한 뒤에는 최신 채널 세대와 새 버전 UUID로 다시 설정하고 시험한다.

### HTTPS 웹훅 수신 주소 준비와 등록

`ORG_ID`를 조직 UUID로 설정한다. `--endpoint-file`은 수신 주소 한 줄만 담은 비공개 일반 파일을 읽는다. HTTPS 주소는 2,048바이트 이내로 쓰고 사용자 정보, 쿼리, 프래그먼트, `..` 같은 경로 요소를 넣지 않는다. 서버가 허용하는 외부 수신 주소를 사용한다. 인증이 필요하면 아래의 `--credential-id`를 사용한다.

다음 Bash 예제는 주소를 명령행이나 셸 이력에 적지 않고 임시 파일을 만든다. 다른 사용자에게 읽기 권한이 없는 단일 링크 파일을 사용한다(Unix는 `0600`, Windows는 비공개 ACL). CLI는 이 파일을 읽은 뒤 보관하므로 작업을 마치면 임시 사본을 지운다. 원본은 별도로 안전하게 보관한다.

```bash
(
  umask 077
  endpoint_file=$(mktemp) || exit 1
  trap 'rm -f -- "$endpoint_file"' EXIT
  IFS= read -rs -p 'HTTPS 수신 주소 입력 > ' endpoint || exit 1
  printf '\n' >&2
  printf '%s\n' "$endpoint" > "$endpoint_file" || exit 1
  unset endpoint
  codename notification set --org-id "$ORG_ID" --name operations \
    --endpoint-file "$endpoint_file" --base-generation 0 \
    --event-type example.codename.deployment.failed \
    --event-type example.codename.deployment.recovered \
    --event-type example.codename.backup.failed \
    --event-type example.codename.backup.recovered \
    --dry-run -o json
)
```

`--event-type`은 구독할 유형마다 한 번씩 쓴다. 새 채널의 `--base-generation`은 `0`이며 생략할 수 있다. `--dry-run`은 서버에 계획을 만들고 여기서 멈춘다. JSON을 쓸 때는 설정 옵션 대신 `--request-file channel.json` 또는 `--from-stdin < channel.json`을 선택한다. 이 파일에는 `endpoint`를 포함한 전체 설정이 있으므로 별도로 보호한다.

### 등록 계획 검토와 적용

등록 계획의 `metadata.uid`를 `PLAN_ID`로 두고 대상 조직, 채널, 변경 내용, 만료 시각을 확인한다. `DIGEST`에는 검토한 `status.digest` 전체를 넣는다. `AwaitingApproval`이면 [사람의 결정](automation.md#승인이-필요한-자동화)을 먼저 받고, 원래 요청자가 적용할 때 `--approval-ref "$APPROVAL_ID"`를 추가한다. 승인 ID는 같은 계획 ID와 digest에 결속된 `Approved` 요청의 `metadata.uid`다.

```sh
codename plan show "$PLAN_ID" -o json
codename plan apply "$PLAN_ID" --plan-digest "$DIGEST"
codename notification list --org-id "$ORG_ID" -o json
```

### 확인한 채널 세대로 시험 전송

목록에서 대상 채널의 `uid`를 `CHANNEL_ID`에 넣는다. 상세에서 `enabled`가 참인지 확인하고 **채널의 `generation`**을 `GENERATION`에 넣는다. 계획 ID나 시크릿 버전과 구분한다.

```sh
codename notification show "$CHANNEL_ID" --org-id "$ORG_ID" -o json
codename notification test "$CHANNEL_ID" --org-id "$ORG_ID" \
  --base-generation "$GENERATION" --dry-run -o json
```

`--base-generation`은 1 이상의 정수이고 JSON 요청 본문과 함께 쓸 수 없다. 이 단계에서는 전송하지 않는다. 시험 계획의 `metadata.uid`를 `TEST_PLAN_ID`로 두고 `status.baseGeneration`과 대상 채널을 대조한다. 등록 때와 같은 승인 절차를 거쳐 **시험 계획의** `status.digest`를 `TEST_DIGEST`로 지정하고 적용한다.

```sh
codename plan show "$TEST_PLAN_ID" -o json
codename plan apply "$TEST_PLAN_ID" --plan-digest "$TEST_DIGEST"
codename notification show "$CHANNEL_ID" --org-id "$ORG_ID"
```

적용하면 워커가 `example.codename.notification.test`를 한 번 전송한다. 시험 전송에는 자동 재시도가 없다. 검토 중 채널이 바뀌어 `E-PLAN-003`이 나오면 최신 설정과 세대를 확인한 다음 새 시험 계획을 만든다. 적용한 시험의 결과가 불분명하면 수신 기록과 아래 전송 이력을 먼저 확인한다.

전송 이력에서 **작업 상세 보기**를 누르면 현재 상태와 보류 사유를 확인할 수 있다. `operationRef`는 알림이 발생한 작업 또는 시험 전송 작업을 가리킨다. 원래 작업을 확인할 수 없는 이전 이력에는 링크가 없다. 재시도를 묶을 때는 `eventId`를 사용한다.

목록과 상세의 `lastDeliveryAt`과 `lastDeliveryStatus`는 시험과 자동 전송을 합쳐 가장 최근에 시작한 시각과 해당 시도의 결과를 표시한다. `pending`은 결과 미확정, `delivered`는 수신 확인, `failed`는 시도 실패다. 실패한 시도에 후속 재시도가 남아 있을 수 있다.

### 실패 원인과 다음 시도 확인

```sh
codename notification list --org-id "$ORG_ID"
codename notification show --org-id "$ORG_ID" "$CHANNEL_ID"
codename notification show --org-id "$ORG_ID" "$CHANNEL_ID" -o json
```

목록에서 채널 ID와 최근 상태를 확인한다. 상세 표에는 전송 시각(`attemptedAt`), 사건 유형(`eventType`), 시도 번호(`attempt`), 상태(`status`), 실패 코드(`failureCode`), 다음 재시도 시각(`nextRetryAt`), 사건 ID(`eventId`)가 나온다. JSON의 `recentDeliveries`는 시험과 자동 전송을 합쳐 최근 10건까지 시작 시각 역순으로 담는다. 이력이 없으면 이 필드가 생략될 수 있다.

시험 결과는 `eventType`이 `example.codename.notification.test`인 행의 시각과 수신기 기록을 대조한다. 자동 전송은 같은 `eventId`의 시도 번호와 결과를 순서대로 확인한다. 원인 기록을 시작하기 전의 행에는 실패 코드와 재시도 시각이 없을 수 있다.

| `failureCode` | 확인할 항목 |
| --- | --- |
| `http-401`, `http-403`, `http-404` | Discord에서는 순서대로 봇 토큰의 유효성, 채널 보기·메시지 보내기 권한, 채널 ID와 봇의 서버 접근 권한을 확인한다. |
| `http-503`, `http-429` 등 | 수신기가 돌려준 HTTP 상태 코드. 서버 장애와 요청 한도, 인증 설정을 확인한다. |
| `network`, `timeout` | 연결 오류 또는 시간 초과. 수신기에 같은 사건 ID의 처리 기록이 있는지 살핀다. |
| `credential`, `destination`, `invalid-request` | 채널의 자격 버전, 허용된 HTTPS 목적지, 요청 형식을 확인한다. |
| `lease-expired`, `result-unknown` | 전송 임대가 만료됐거나 결과를 확정할 수 없다. 수신 기록과 워커 상태를 확인한다. |

`nextRetryAt`은 해당 사건에 남은 자동 재시도를 시작할 수 있는 가장 이른 시각이다. 워커 대기나 복구 잠금으로 실제 전송은 늦어질 수 있다. 후속 시도가 이미 시작됐거나 채널이 비활성·변경됐으면 이전 행에 재시도 시각을 표시하지 않는다. 시험 알림과 진행 중인 전송에도 시각을 표시하지 않는다. 응답을 받지 못한 시험은 `pending`과 전송 오류 코드가 함께 남을 수 있다. 채널을 수정한 뒤에는 새 세대로 시험 전송을 승인해 연결을 확인한다. 기존 사건은 재생되지 않는다.

### 채널 수정

같은 `--name`으로 `notification set`을 다시 실행한다. `--base-generation`에는 최신 `notification show`의 `generation`을 넣고 전송 대상과 유지할 모든 `--event-type`을 다시 지정한다. Discord에는 `--discord-channel-id`와 `--credential-id`가 필수다. 일반 웹훅에는 `--endpoint-file`을 쓴다. 적용 뒤 갱신된 세대로 새 시험 계획을 만든다.

- `--enabled=false`로 끄면 시험 계획도 만들 수 없다. `--enabled=true`로 다시 켠다. 생략하면 새 채널은 활성화되고 기존 채널은 현재 상태를 유지한다.
- 인증이 필요하면 조직 범위에서 `--purpose notification`으로 값을 설정한 뒤 **그 값을 넣은 계획의 UUID**를 `--credential-id`에 넣는다. 이 값이 [시크릿 버전 UUID](secrets.md#버전)다. 시크릿 참조 UID나 버전 번호와 구분한다. JSON에서는 `credentialRef`에 넣는다. **수정할 때 생략하면 기존 자격 참조를 제거한다.**
- 일반 웹훅은 해당 버전의 값을 전송 중에만 `Authorization: Bearer …`로 사용한다. 목록과 상세에서 주소와 자격은 노출되지 않는다. 수신 주소와 버전 UUID는 따로 관리한다.

REST에서는 `POST /api/v1/organizations/{orgId}/notifications/plan`과 `POST /api/v1/organizations/{orgId}/notifications/{notificationId}/test/plan`으로 계획을 만든다. 적용 경로는 `POST /api/v1/change-plans/{planId}/apply`다. 각 요청에 별도 `Idempotency-Key`를 지정하고 같은 요청을 다시 보낼 때만 그 키를 재사용한다. 적용에는 검토한 digest의 강한 `If-Match`가 필요하다.

## 구독할 수 있는 사건

`eventTypes`에는 아래 접두사와 끝 단어를 이어 붙인 정확한 이름을 중복 없이 1~32개 넣는다. 와일드카드는 없다. Discord는 표의 사건만 허용한다. 일반 웹훅에 표에 없는 이름이 등록돼 있어도 이 워커는 해당 사건을 만들지 않는다.

| 접두사 | 끝 단어 | 대상 |
| --- | --- | --- |
| `example.codename.operation.` | `queued`, `held`, `succeeded`, `failed`, `cancelled` | 일반 작업 전체 |
| `example.codename.deployment.` | 위 다섯 가지와 `recovered` | 앱 배포와 릴리스 롤백 |
| `example.codename.backup.` | 위 다섯 가지와 `recovered` | 백업 생성과 검증 |
| `example.codename.route.` | 위 다섯 가지와 `recovered` | 경로(도메인) 설정과 삭제 작업 |

- `queued`는 작업 생성 시점이다. 생성과 동시에 종료된 작업도 생성과 종료 사건이 각각 있다. `Failed`와 `PartiallyApplied`는 `failed`에 해당한다. `Held`, `RetryWait` 등 미완료 상태는 종료 알림을 만들지 않는다. 알림 설정·시험 작업과 복구 전용 DB 역할의 수동 상태 변경은 제외한다.
- `held`는 운영자 확인이 필요해 작업이 보류로 바뀌는 순간에 선택한 채널로만 보낸다. 예를 들어 배포 보류는 `--event-type example.codename.deployment.held`로 구독한다. 사유만 갱신하거나 같은 알림을 재전송해도 사건 ID가 바뀌지 않는다. 작업을 재개한 뒤 다시 보류되면 새 사건 ID가 생긴다. 알림에 사유나 오류 전문은 담지 않으므로 작업 상세에서 현재 상태와 다음 조치를 확인한다.
- `recovered`는 같은 조직·신뢰 세대·대상에서 직전 완료 결과가 실패 또는 부분 적용이고 이번에 성공한 경우다. 취소는 건너뛴다. 배포와 롤백은 같은 앱을 기준으로 함께 판정하며 백업 생성은 정책별, 검증은 백업별로 따로 판정한다. 경로는 경로별로, 설정과 삭제를 따로 판정한다. 판정 시점에 DB에서 보이는 완료 시각 순서를 사용한다. 동시 완료의 전역 순서나 서비스의 실제 정상 동작까지 보장하지 않는다.
- 한 채널에 여러 유형이 일치하면 복구, 배포·백업·경로 전용, 일반 작업 순으로 하나를 선택한다. 이후 구독을 추가해도 과거 사건은 재생하지 않는다. 서버 관측이나 백업 일정 자체를 생성하지 않는다.

같은 작업의 종료 알림이 `queued`나 `held`보다 먼저 도착할 수 있다. 수신기는 `data.operationRef`로 묶은 작업이 이미 종료됐으면 늦게 도착한 `queued`나 `held`로 상태를 되돌리지 않는다. `recovered`의 `operationRef`는 복구에 성공한 작업을 가리킨다. 이후 다른 작업이 실패해도 이미 기록한 복구 사건의 귀속은 바뀌지 않는다.

## 전송과 재시도

기존 작업 이력은 작업 행에서 일반 사건을 합성한다. 빌드 실패는 원인이 담긴 별도 도메인 사건도 남기지만 백업 실패는 작업 결과로 확정된다. 두 경로가 공유하는 작업 생성·종료 시점에 PostgreSQL 트리거가 활성 채널별로 `outbox` 행을 기록한다. [PostgreSQL 트리거의 트랜잭션 규칙](research/sources-operation-notifications.md#자료-1)에 따라 롤백하면 이 행도 사라진다. 커밋 후 디스패처가 River의 `notifications` 큐 등록과 발행 표시를 한 트랜잭션에서 처리한다. 큐에는 조직과 outbox 식별자만 넣는다.

워커는 매 시도마다 채널 활성 여부, 구독, 채널 세대, 설치 신뢰 세대, 자격 유효성을 확인한다. 채널을 수정하거나 끄면 이전 세대의 대기 건은 건너뛴다. 이미 전송을 위해 확보한 요청은 회수할 수 없다. 설치 복구·업그레이드 실패 등 잠금 중에는 1분 후 다시 확인한다. 전송 전에 사건과 시도 번호를 DB에 커밋하며, 같은 채널과 사건에 대해 여러 워커가 같은 시도를 확보할 수 없다.

일반 웹훅은 [CloudEvents HTTP 구조화 형식](research/sources-operation-notifications.md#자료-2)의 HTTPS POST를 사용한다. `Content-Type`은 `application/cloudevents+json`이다. 본문에는 `specversion` 1.0, `id`, `source`(`/api/v1/operations/{operationId}`), `type`, UTC `time`, `data.subjectRef`와 `data.operationRef`가 들어간다. 두 참조 모두 해당 작업을 가리킨다. 실패 원문, 로그, 비밀 값은 본문에 넣지 않는다.

| 발생한 결과 | 후속 동작 |
| --- | --- |
| HTTP 2xx | 일반 웹훅은 전달 완료. Discord는 응답의 메시지 ID와 대상 채널 ID까지 확인한다. 확인할 수 없으면 `result-unknown`으로 기록하고 자동으로 재전송하지 않는다. |
| HTTP 408·429·5xx 또는 응답을 받지 못한 일시적 전송 오류 | 10초 뒤, 다시 실패하면 60초 뒤 재시도 |
| 그 밖의 HTTP 응답, 허용되지 않은 목적지나 잘못된 요청, 자격 복호화 실패 | 추가 전송 없이 종료 |
| 시도를 확보한 워커 중단 | 30초 임대 만료 후 이전 시도를 실패로 확정하고 남은 횟수만 사용. 설치 잠금 중 재시도가 남아 있으면 잠금 해제 후 회수 |

설치 잠금으로 회수를 미루는 동안에는 만료된 시도가 `pending`으로 보일 수 있다. 만료된 시도의 뒤늦은 응답은 받지 않는다. 잠금이 풀리고 채널이 여전히 유효하면 이전 시도의 실패와 다음 시도의 시작을 한 트랜잭션에 기록한다. 같은 유형의 사건을 여러 채널이 구독하면 사건 ID는 같고, 각 채널의 성공 여부와 대기 시간, 남은 시도 횟수는 따로 관리한다.

HTTP 요청은 10초로 제한하고 리디렉션을 따르지 않는다. 일반 웹훅의 대기는 고정값이다. Discord가 HTTP 429를 반환하면 [요청 한도 안내](research/sources-operation-notifications.md#discord-rate-limits)의 `Retry-After` 헤더와 `retry_after` 본문 값에 따라 해당 사건의 대기를 더 늘릴 수 있다. Discord 메시지는 동일 채널·사건의 재시도에 같은 `nonce`와 `enforce_nonce`를 사용한다. Discord의 중복 검사는 최근 몇 분에 한정되므로 장시간 중단 후에는 중복될 수 있다.

최초 요청을 포함해 채널·사건별 최대 3회이며 중단된 시도도 포함한다. DB 오류 등에 대한 River 작업 횟수 제한은 별도로 25회다. [River의 대기 처리](research/sources-operation-notifications.md#자료-3)는 이 횟수를 소모하지 않는다. 프로세스 중단 시 [실행 중 작업 회수](research/sources-operation-notifications.md#자료-4) 기준은 기본 23분이므로 재개 시각은 임대 만료보다 늦을 수 있다.

**수신기는 [CloudEvents의 `source`와 `id` 조합](research/sources-operation-notifications.md#자료-5)을 저장해 중복 처리를 막는다.** 동일 사건의 재시도는 같은 ID와 본문을 사용한다. [트랜잭션 outbox의 중복 가능성](research/sources-operation-notifications.md#자료-6)과 [HTTP 재시도 규칙](research/sources-operation-notifications.md#자료-7)을 고려해 수신 기록과 업무 처리를 함께 확정하고 중복 요청에도 2xx로 응답한다. 수신 직후 워커가 멈추면 같은 요청이 다시 올 수 있다. 전달 순서와 최종 도착은 보장하지 않는다. 알림 전송 실패로 원래 작업의 결과가 바뀌지 않는다.

## 설치와 되돌리기

기존 설치는 `0162_operation_notifications.sql`과 `0175_notification_delivery_history.sql`을 포함한 이관을 적용하고 API와 일반 워커를 함께 갱신한다. 기존 채널은 기본 활성 상태이므로 갱신 전에 수신기와 구독 유형을 검토한다. 기존 River 스키마와 디스패처를 사용하며 별도 스케줄러는 필요 없다. 신규 설치용 스키마에도 같은 변경이 들어 있다.

되돌리기 전 워커를 중지하고 대기 건과 비활성 채널을 기록한다. 0175를 되돌리면 기존 전송 기록은 유지되지만 실패 코드와 당시 채널·신뢰 세대는 사라진다. 0162의 Down은 트리거, 관련 권한·정책과 활성 여부 열을 제거한다. 기존 outbox, River 작업, 사건과 전송 기록은 보존한다. 0162를 재적용하면 비활성 설정이 기본 활성 상태로 돌아가므로 워커를 재개하기 전에 채널 설정을 다시 확인한다.
