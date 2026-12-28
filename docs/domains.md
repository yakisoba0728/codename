# 도메인·라우트·HTTPS 연결

앱을 배포한 뒤 내 도메인으로 접속하게 만드는 방법을 설명합니다. 라우트(Route)를 만들면 호스트 이름이 앱 서비스의 포트에 연결됩니다. Docker의 `edge` 경로에서는 에지가 인증서를 자동으로 발급받습니다. 이 문서는 현재 알파(v0.1)가 구현한 동작만 다룹니다.

Docker에서 처음 공개한다면 [에지와 워크로드의 등록 설정](edge-install.md)을 먼저 준비한다. 두 노드가 연결되고 같은 배치 그룹에 속해야 Traefik이 앱으로 요청을 전달할 수 있다.

## 개요

- **라우트**는 호스트 이름 하나를 앱의 서비스·포트 하나에 연결하는 선언입니다. `host`, `applicationRef`, `service`, `port`와 노출 방식(`exposure`), DNS 방식(`dns`), 대상 배치 그룹(`routing`)으로 구성됩니다.
- **노출 방식**은 `exposure.mode`로 정합니다. 이 문서는 서버의 에지(Traefik)가 직접 받는 `edge`만 설명합니다. 공인 IP가 없는 호스트를 위한 `tunnel`(Cloudflare Tunnel)은 [Cloudflare Tunnel](cloudflare-tunnel.md)과 [사설 접속과 터널 선택](private-networking.md)을 보십시오.
- **DNS 방식**은 `dns.mode`로 정합니다. `manual`은 DNS를 직접 편집하고, `managed`는 Cloudflare 공급자 계정이 레코드를 관리합니다.
- **TLS 종단**은 경로에 따라 다릅니다. Docker의 `edge`는 서버의 에지가 Let's Encrypt(HTTP-01)로 인증서를 받아 종단합니다. 따라서 발급을 위해 에지 호스트의 80/tcp가 인터넷에서 닿아야 합니다. Kubernetes Gateway(미리 보기)에서는 운영자가 리스너와 Issuer·Certificate를 구성하고 cert-manager가 인증서를 발급·갱신합니다. 종단 위치는 `route show`의 `status.tlsTermination`(`edge` 또는 `cloudflare`)에 나타납니다. 자세한 비교는 [개념](concepts.md#공개-경로)을 봅니다.
- **접근 프로필과의 관계**: `codename status`가 보여 주는 `accessProfile`(`local`·`tailscale`·`lan`·`public`)은 컨트롤 플레인 **관리 출처**의 수신 방식입니다. 앱 라우트의 설정이 아니며, 라우트는 `exposure`와 `dns`로 따로 정합니다. 관리 출처가 비공개여도 앱은 공개 도메인으로 연결할 수 있습니다.
- **관리 도메인과 앱 도메인은 분리됩니다.** 관리 출처로 쓰는 호스트 이름은 라우트 호스트로 쓸 수 없고(`E-ROUTE-001`), 웹 콘솔은 앱 도메인에서 열리지 않습니다([웹 콘솔](web-console.md)). 다른 조직이 이미 연결한 호스트와 이 조직의 다른 라우트가 쓰는 호스트도 쓸 수 없습니다.

호스트 이름은 소문자 ASCII이고 점이 하나 이상 있어야 하며, 끝 점과 IP 주소는 허용하지 않습니다. 국제화 도메인은 `xn--…` 형식으로 입력합니다.

## DNS 준비

### 수동으로 관리하기 (`dns.mode: manual`)

Codename이 DNS를 쓰지 않으므로 공급자 계정이 필요 없습니다. 다음 두 가지를 직접 합니다.

1. 호스트 이름을 에지 호스트의 공인 주소로 가리키는 A(IPv4) 또는 AAAA(IPv6) 레코드를 만듭니다. 예를 들면 `app.example.test`를 `192.0.2.10`(A) 또는 `2001:db8::10`(AAAA)로 가리킵니다.
2. 이 호스트를 처음 연결할 때는 소유권 확인용 TXT 레코드를 만듭니다. 이름과 값은 [라우트 만들기](#라우트-만들기)에서 받는 계획에 들어 있습니다.

### Cloudflare로 자동 관리하기 (`dns.mode: managed`)

`managed`는 Cloudflare 공급자 계정이 가리키는 존에서 A/AAAA 레코드를 만들고 고칩니다. 소유 표식이 없는 기존 레코드는 바꾸지 않습니다. 라우트를 삭제하면 Codename이 만든 레코드를 정리합니다.

**1. API 토큰을 만듭니다.** Cloudflare에서 승인할 존에만 `DNS Edit` 권한을 준 API 토큰을 발급합니다. 다른 존이나 다른 권한이 토큰 정책에 섞여 있으면 연결을 거부합니다(`E-PROVIDER-001`). 계정 수준에는 `Account API Tokens Read`만 허용합니다. 앱 전용 존을 쓰고, 가능하면 전용 Cloudflare 계정을 권합니다.

**2. 토큰을 비밀로 등록합니다.** 용도가 `provider-cloudflare`인 조직 범위 비밀로 저장합니다. 프로젝트·환경은 지정하지 않습니다. 값은 stdin으로만 받습니다(자세한 내용은 [환경 변수와 시크릿](secrets.md)). 사람이 적용할 때는 동작별 MFA가 필요합니다([CLI 사용법](cli.md#사람-세션과-동작별-mfa)).

```bash
codename secret set CLOUDFLARE_API_TOKEN --purpose provider-cloudflare --base-generation 0 \
  --from-stdin --dry-run -o json < cloudflare-token.txt
```

이 계획의 ID(`metadata.uid`)가 새 비밀 **버전**의 UUID이며, 아래 `credentialRef`에 이 값을 씁니다. 계획의 `metadata`에 `project`·`environment`가 없는지 검토에서 확인합니다. 계획을 검토하고 적용하는 순서는 [라우트 만들기](#라우트-만들기)와 같습니다.

**3. 공급자 계정을 연결합니다.** 아래를 `provider.json`으로 저장합니다. `accountId`는 Cloudflare 계정 ID이고, `zoneRefs`에는 승인할 존의 ID(소문자 32자리 16진수)를 넣습니다. 자리 표시 값을 실제 값으로 바꿉니다.

```json
{
  "name": "cloudflare-main",
  "baseGeneration": 0,
  "spec": {
    "type": "cloudflare",
    "accountId": "<Cloudflare 계정 ID>",
    "credentialRef": "<비밀 버전 UUID>",
    "zoneRefs": ["<존 ID>"]
  }
}
```

```bash
codename provider-account connect --dry-run --from-stdin -o json < provider.json
```

이어서 `codename plan show`와 `codename plan apply … --if-match … --yes`로 적용합니다([라우트 만들기](#라우트-만들기) 1~2단계). 적용하면 워커가 토큰의 권한 범위를 확인합니다. 결과는 다음 명령으로 봅니다.

```bash
codename provider-account list -o json
codename provider-account show --provider-account-id "$PROVIDER_ACCOUNT_ID" -o json
printf '{}\n' | codename provider-account verify --provider-account-id "$PROVIDER_ACCOUNT_ID" --from-stdin -o json
```

`status.phase`가 `Ready`면 라우트에서 쓸 수 있습니다. `status.scope`에는 `scopeKnown`, `allowed`, 과다 권한 목록 `excessPermissions`가 있습니다. `provider-account verify`는 조건 `ProviderScopeVerified`를 돌려주며, 이유가 `ScopeUnverified`면 권한 범위를 확인하지 못한 것입니다. 이때는 토큰 권한을 바로잡은 뒤 다시 실행합니다.

API 토큰 값은 목록·상세·계획·작업 출력에 나타나지 않습니다. 계정 연결이 더 필요 없으면 `codename provider-account revoke`로 영구 폐기합니다. 폐기는 파괴적 변경이라 사람의 MFA와 `reason`을 담은 요청 본문이 필요합니다.

## 라우트 만들기

변경은 [운영 알림](operation-notifications.md#채널-등록과-확인)과 같은 계획 → 검토 → 적용 순서를 따릅니다. 라우트 설정은 `sensitive` 계획이므로 자동화 주체는 사람의 승인이 필요할 수 있습니다([개념](concepts.md#변경과-승인)). 조회에는 `routes:read`, 변경에는 `routes:write` 권한이 필요합니다.

먼저 대상 값을 모읍니다.

- `applicationRef`: 앱의 UID. `codename app list`에서 확인합니다.
- `service`, `port`: 앱 선언의 서비스 이름과 포트 이름입니다.
- `groupRefs`: 앱을 올린 배치 그룹의 UID. `codename placement-group list`에서 확인합니다. `routing.mode`가 `single`이면 정확히 하나여야 합니다.

아래를 `route.json`으로 저장합니다. `name`은 라우트 이름이고, 새 라우트의 `baseGeneration`은 `0`입니다. 수동 DNS 예시입니다.

```json
{
  "name": "web",
  "baseGeneration": 0,
  "spec": {
    "host": "app.example.test",
    "applicationRef": "<앱 UID>",
    "service": "web",
    "port": "http",
    "exposure": {"mode": "edge"},
    "dns": {"mode": "manual"},
    "routing": {"mode": "single", "groupRefs": ["<배치 그룹 UID>"]}
  }
}
```

Cloudflare 자동 관리로 바꾸려면 `dns`를 `{"mode": "managed", "providerAccountRef": "<공급자 계정 UID>"}`로 지정합니다. `managed`에는 `providerAccountRef`가 필수이고, 해당 계정의 승인된 존에 호스트가 속해야 합니다.

1. 계획을 만듭니다. 이 단계에서는 아직 라우트가 바뀌지 않습니다.

   ```bash
   codename route set --dry-run --from-stdin -o json < route.json
   ```

2. 응답의 `metadata.uid`를 `PLAN_ID`로 지정합니다. `codename plan show "$PLAN_ID" -o json`으로 계획을 검토하고 `status.digest` 전체를 `DIGEST`로 설정합니다.

   **수동 DNS로 이 호스트를 처음 연결하는 계획에는 `status.ownershipChallenge`가 들어 있습니다.** `txtName`(`_codename-verify.<호스트>`)과 `txtValue`를 TXT 레코드로 DNS에 등록합니다. 값은 7일 동안 유효하며 만료되면 새 계획이 새 값을 발급합니다. 위 A/AAAA 레코드도 이때 만들어 둡니다. 레코드가 전파된 뒤에 적용합니다.

3. 검토한 계획을 적용합니다. `--if-match`에는 큰따옴표까지 포함합니다.

   ```bash
   codename plan show "$PLAN_ID" -o json
   codename plan apply "$PLAN_ID" --if-match "\"$DIGEST\"" --yes
   ```

적용 시점에 TXT 레코드를 확인하지 못하면 `E-ROUTE-002`로 끝납니다. DNS가 전파될 때까지 기다린 뒤 다시 적용합니다. 계획이 만료됐다면 1~3단계를 새로 합니다. 한 번 연결한 호스트는 라우트를 지울 때까지 유지되므로 이후 수정에서는 TXT가 필요 없습니다.

기존 라우트를 수정할 때는 `codename route show`로 현재 `metadata.generation`을 확인해 `baseGeneration`에 넣고 전체 `spec`을 다시 제출합니다. 노출 방식이나 DNS 방식을 바꾸는 변경은 승인한 작업이 끝날 때까지 `status.pendingChange`로 표시되고, 그동안 `spec`은 이전 값입니다.

## 확인

```bash
codename route list -o json
codename route show --route-id "$ROUTE_ID" -o json
printf '{}\n' | codename route verify --route-id "$ROUTE_ID" --from-stdin -o json
curl -I https://app.example.test/
```

`route show -o json`에서 다음 필드를 봅니다.

| 필드 | 뜻 |
| --- | --- |
| `status.phase` | `Pending`(아직 반영 전), `Progressing`(변경 진행 중), `Reconciled`(현재 세대 반영 완료) |
| `status.observedGeneration`, `status.routeGeneration` | 반영한 세대와 라우트의 현재 세대입니다. 두 값이 같으면 `Reconciled`입니다 |
| `status.tlsTermination` | TLS가 끝나는 곳. `edge` 또는 `cloudflare` |
| `status.lastProbeAt` | 마지막 탐침 시각 |
| `status.certificateExpiresAt` | 현재 라우트 세대의 HTTPS 응답에서 검증한 서버 인증서의 만료 시각(`NotAfter`) |
| `status.dnsRecords[]` | 레코드별 `phase`(`Pending`·`Written`·`Propagating`·`Verified`·`Failed`·`Orphaned`)와 `managedValue`·`observedValue`·`approvedOriginAddress` |
| `status.pendingChange`, `status.pendingOperationRef` | 진행 중인 `delete`·`dns-change`·`exposure-change`와 그 작업 ID |
| `status.ownershipChallenge` | 첫 수동 DNS 결속을 기다릴 때만 있는 TXT 이름·값·만료 |

**반영 직후에는 다음 탐침까지 `lastProbeAt`과 `certificateExpiresAt`이 비어 있을 수 있습니다.** 잠시 뒤 `route show`를 다시 실행합니다.

Docker 에지 에이전트와 Kubernetes 커넥터는 라우트의 호스트 이름으로 HTTPS를 요청하고 인증서 체인과 호스트 이름을 검증합니다. 컨트롤 플레인은 현재 세대에 대한 서명된 탐침 결과에서 만료 시각을 읽습니다. 세대가 바뀌면 새 관측이 도착할 때까지 이 필드는 비어 있습니다. Cloudflare에서 TLS가 끝나는 `tunnel` 경로에는 이 만료 시각을 표시하지 않습니다.

표 출력(`-o table`, 기본값)의 `route show`는 JSON 필드 앞에 TLS 종단, 인증서 소유자, 인증서 만료, 마지막 탐침을 먼저 보여 줍니다. 값이 없거나, 라우트의 현재 세대를 아직 반영하지 못해 이전 세대의 관측일 수 있으면 이전 값을 보여 주지 않고 `관측 없음`으로 표시합니다.

`route verify`는 호스트 **소유권**을 다시 확인하고 조건 하나(`DNSVerified`)를 돌려줍니다. `status`가 `True`이면 이미 결속했거나(`ReservationBound`), 관리 DNS의 존을 확인했거나(`ZoneVerified`), TXT를 확인한 것(`TXTVerified`)입니다. `False`와 `OwnershipUnverified`는 소유권을 확인하지 못한 경우입니다. 인증서와 실제 응답은 `route show`의 필드와 `curl`로 확인합니다.

## 삭제

삭제는 파괴적 변경이므로 계획의 대상 이름을 `--confirm`에 정확히 넣어야 합니다. 요청 본문에는 현재 세대만 넣습니다.

```bash
generation=$(codename route show --route-id "$ROUTE_ID" -o json | jq -er '.metadata.generation')
printf '{"baseGeneration":%s}\n' "$generation" |
  codename route delete --route-id "$ROUTE_ID" --dry-run --from-stdin -o json
```

응답의 `metadata.uid`를 `PLAN_ID`, `status.digest`를 `DIGEST`, `status.subjectName`을 `ROUTE_NAME`으로 지정하고 적용합니다.

```bash
codename plan show "$PLAN_ID" -o json
codename plan apply "$PLAN_ID" --if-match "\"$DIGEST\"" --confirm "$ROUTE_NAME" --yes
```

적용하면 승인된 원격 레코드와 진입점을 정리한 뒤 라우트와 호스트 예약을 해제합니다. 관리 DNS의 소유 레코드는 회수하지만 수동 DNS의 A/AAAA·TXT 레코드는 직접 지웁니다.

## 문제 해결

라우트와 DNS 관련 오류는 [오류 안내](problems.md)에 코드별 원인과 조치가 있습니다. 자주 만나는 코드는 다음과 같습니다.

- `E-ROUTE-001`: 호스트가 관리 출처나 다른 라우트와 충돌합니다.
- `E-ROUTE-002`: 소유권 확인·라우트 적용·인증서 검증이 끝나지 않았거나 실패했습니다.
- `E-DNS-001`·`E-DNS-002`: DNS 소유 표식이나 값이 다르거나 변경이 반영되지 않았습니다.
- `E-PROVIDER-001`·`E-PROVIDER-002`: 공급자 권한을 확인하지 못했거나 공급자 API가 실패했습니다.

## 관련 문서

- [첫 앱 배포와 롤백](first-deployment.md): 라우트 앞에서 앱을 배포하는 방법
- [CLI 사용법](cli.md): 연결 설정, 계획 적용, 동작별 MFA
- [오류 안내](problems.md): 오류 코드별 원인과 조치
- [서버 상태와 자원 관측](fleet-observability.md): 에지 호스트의 연결 상태와 자원 확인
