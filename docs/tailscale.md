# Tailscale로 서버 연결하고 관리하기

공인 IP 없이 Codename을 쓰는 두 번째 방법입니다. Tailscale tailnet은 종단 간 WireGuard 사설망이라 포트를 열지 않고도 CP 관리 화면과 서버 사이의 연결을 만들 수 있습니다. Codename은 tailnet을 세 곳에 씁니다.

1. **관리 접속**: CP 호스트를 tailnet에 넣고 관리 화면·API·원격 MCP를 Tailscale Serve(HTTPS, `*.ts.net`)로 엽니다.
2. **서버 가입**: Tailscale OAuth 클라이언트를 맡기면 CP가 일회용 가입 키를 발급해 줍니다. 노드가 그 키로 tailnet에 들어옵니다.
3. **수동 사설망(BYO)**: OAuth 클라이언트를 맡기지 않고 직접 설치한 tailnet의 주소를 서버의 사설 주소로 입력합니다.

> **알파·`preview` 안내.** Docker 런타임의 Tailscale 가입은 `preview` 등급입니다. 실제 tailnet 시험은 끝나지 않았고 합성 응답 계약 시험만 통과했습니다(일회용 키의 형식, 태그·600초 고정 등). 시험용 tailnet에서 먼저 확인하십시오. 아래 [현재 구현의 한계](#현재-구현의-한계)를 먼저 읽으십시오. 접속 프로필과 앱 공개 경로의 선택은 [사설 접속과 터널 선택](private-networking.md)에 있습니다.

## 준비

- Tailscale 계정과 tailnet, 그리고 정책 파일(ACL)을 수정할 수 있는 관리자 권한이 필요합니다.
- 무료 Personal 플랜은 **비상업 용도 전용**이고 사용자 수와 태그 리소스 수(2026-04 개편 기준 50개)에 한도가 있습니다. 설계 시점(2026-12-03)에 공식 문서로 확인한 값이므로 현재 조건은 Tailscale의 요금제 안내에서 다시 확인하십시오. 상업 용도라면 유료 플랜이 필요합니다.
- MagicDNS와 HTTPS 인증서를 tailnet에서 켜야 합니다(Tailscale 관리 콘솔의 DNS 설정). Serve가 `*.ts.net` 이름으로 인증서를 받으며 **이 인증서가 공개 CT 로그에 올라가 기기 이름이 드러납니다**. 기기 이름에 민감한 정보를 쓰지 마십시오.
- 사람 세션과 동작별 MFA는 [CLI 사용법](cli.md#사람-세션과-동작별-mfa)을 따릅니다.

## ACL

**Tailscale의 기본 정책은 모든 장치가 서로 통신하는 전체 허용입니다.** 서버를 이 상태의 tailnet에 가입시키면 앱 하나가 뚫렸을 때 운영자 노트북·NAS 같은 다른 장치까지 번질 수 있습니다. Codename은 사용자의 tailnet 정책 파일을 **직접 수정하지 않으므로** 가입 전에 운영자가 직접 최소 권한 정책을 적용해야 합니다.

아래는 최소 권한의 예시입니다. 이메일·태그·포트는 환경에 맞게 바꾸십시오.

```json
{
  "groups": {
    "group:codename-admins": ["admin@example.com"]
  },
  "tagOwners": {
    "tag:codename-cp": ["group:codename-admins"],
    "tag:codename-server": ["group:codename-admins"]
  },
  "grants": [
    // 운영자 → CP 관리 화면(Tailscale Serve, HTTPS 443)
    {"src": ["group:codename-admins"], "dst": ["tag:codename-cp"], "ip": ["tcp:443"]},
    // 노드 → CP 운영 mTLS(7443)와 등록·복귀 TLS(7444)
    {"src": ["tag:codename-server"], "dst": ["tag:codename-cp"], "ip": ["tcp:7443", "tcp:7444"]},
    // 같은 배치 그룹의 서버끼리 앱 데이터 포트만(예: 8080). 필요한 포트만 적습니다
    {"src": ["tag:codename-server"], "dst": ["tag:codename-server"], "ip": ["tcp:8080"]}
  ]
}
```

- 기본 정책 파일에 있는 전체 허용 규칙(`"acls": [{"action": "accept", "src": ["*"], "dst": ["*:*"]}]`)을 **지워야** 위 규칙이 의미가 있습니다. 정책 파일은 HuJSON이라 주석을 쓸 수 있습니다.
- `tag:codename-server`는 서버 자동 가입 키가 붙이는 태그, `tag:codename-cp`는 CP 호스트의 태그입니다. 두 태그를 `tagOwners`에 등록해야 OAuth 클라이언트와 가입 키가 태그를 붙일 수 있습니다. CI 러너용 `tag:codename-ci`도 허용 목록에 있지만 이 버전의 서버 가입에는 쓰지 않습니다.
- 운영 포트: 7443은 노드의 운영 mTLS, 7444는 노드 등록과 복귀 TLS입니다. 앱 포트는 그 포트가 필요한 서버끼리만 허용하십시오.
- 설계는 가입 때 CP가 탐침으로 정책을 확인해 전체 허용이면 가입을 거부하도록 정합니다. 이 버전에서는 확인하지 못했으므로(아래 한계) 정책 점검은 운영자의 몫입니다. 적용 후 다른 tailnet 장치에서 서버의 임의 포트에 닿지 않는지 직접 확인하십시오.

## OAuth 클라이언트 만들기

서버 자동 가입을 쓰려면 Tailscale 관리 콘솔의 **Settings → OAuth clients**에서 클라이언트를 만듭니다.

| 항목 | 값 |
| --- | --- |
| 범위(scope) | **Auth Keys**(`auth_keys`) 쓰기. 가입 키 발급에 쓰입니다 |
| 태그 | `tag:codename-server` |
| 선택 범위 | **Devices: Core**(`devices:core`). 가입이 중단됐을 때 미완료 피어를 조회·삭제하는 정리에 쓰입니다. 주지 않으면 운영자가 직접 장치를 지워야 합니다 |

가입 키는 이 클라이언트로만 발급되며 **재사용 불가·사전 승인·태그 `tag:codename-server`·10분 만료**로 고정됩니다. 클라이언트 ID와 비밀은 다음 JSON으로 한 파일에 담아 시크릿으로 등록합니다. 파일은 소유자 전용(`0600`)으로 두십시오.

```json
{"clientId": "k1234CNTRL", "clientSecret": "tskey-client-..."}
```

```bash
umask 077
$EDITOR tailscale-oauth.json
codename secret set tailscale-oauth --purpose provider-tailscale \
  --base-generation 0 --from-stdin --dry-run -o json < tailscale-oauth.json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
shred -u tailscale-oauth.json
codename secret list -o json
```

`secret list`가 돌려주는 SecretRef 중 `spec.key`가 `tailscale-oauth`인 항목의 `metadata.uid`가 `credentialRef`입니다. 값은 어떤 응답에도 나오지 않습니다.

## 공급자 계정 연결

`accountId`에는 **tailnet 이름**을 적습니다. 관리 콘솔 DNS 화면의 DNS 이름 형식(`example.com`, `tailXXXX.ts.net` 등)이어야 하고 기본값 `-`은 받지 않습니다.

```json
{
  "name": "tailscale-main",
  "spec": {
    "type": "tailscale",
    "accountId": "tail1234.ts.net",
    "credentialRef": "00000000-0000-4000-8000-0000000000c2",
    "allowedTags": ["tag:codename-server"]
  },
  "baseGeneration": 0
}
```

```bash
codename provider-account connect --dry-run --from-stdin -o json < tailscale-account.json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
codename provider-account verify --provider-account-id "$ACCOUNT" -o json
```

`verify`는 OAuth 클라이언트가 승인한 태그의 `auth_keys` 범위를 갖는지 확인합니다. 확인할 수 없으면 `E-PROVIDER-001`입니다.

## 서버를 tailnet에 가입시키기

### 가입 키 수령

이 경로는 CP가 가입 키 발급 기능을 켠 설치에서만 동작합니다. 먼저 확인하십시오.

```bash
codename status -o json | jq '.tailnetJoinAvailable'
```

`false`면 `codename server add --network tailscale`이 시작 전에 `이 설치에서는 Tailnet 가입 키를 수령할 수 없습니다`로 멈춥니다. CP 운영자가 worker의 공급자 접수와 가입 키 수령 구성(`CODENAME_PROVIDER_MATERIAL_SOCKET`, `CODENAME_TAILNET_CLAIM_SOCKET`, `CODENAME_TAILNET_CLAIM_API_UID` 등)을 켜야 합니다([`deploy/systemd/README.md`의 공급자 worker](../deploy/systemd/README.md)).

서버 등록 요청을 만듭니다. `providerAccountRef`는 위에서 연결한 Tailscale 계정의 UID입니다.

```json
{
  "name": "node-1",
  "spec": {"roles": ["workload"], "network": {"provider": "tailscale"}},
  "providerAccountRef": "00000000-0000-4000-8000-0000000000b2",
  "baseGeneration": 0
}
```

```bash
umask 077
codename server add --network tailscale --yes \
  --join-key-file join.key --join-totp-file totp.txt \
  --from-stdin -o json < server.json
```

- 이 명령은 서버 등록을 계획·적용하고, 등록 작업이 끝나기를 기다린 뒤 **새 TOTP로 일회 가입 키를 받아** `join.key`에 씁니다. 파일은 **새로 만들어지고 소유자 전용**이어야 하며 이미 있으면 거절됩니다. `--join-totp-file`을 생략하면 TTY에서 TOTP를 묻습니다.
- `--no-wait`와 함께 쓸 수 없습니다. 등록이 끝나기 전에 멈췄다면 작업 ID로 이어서 받습니다.

  ```bash
  codename server add --network tailscale --join-operation "$OPERATION" \
    --server-id "$SERVER" --join-key-file join.key
  ```

- 키는 **`tskey-`로 시작하는 한 줄**이고 10분 안에 한 번만 쓸 수 있습니다. 값은 다시 출력되지 않고 응답이 유실돼도 자동으로 다시 발급하지 않습니다. 분실하거나 만료되면 Tailscale 관리 콘솔에서 해당 키와 장치를 정리하고 서버 추가를 새로 시작하십시오.

### 노드에서 가입

노드에는 `tailscale`을 직접 설치하십시오(이 버전의 설치기는 Tailscale을 설치하거나 가입시키지 않습니다). 키 파일을 노드로 안전하게 옮겨 전달한 뒤 가입하고 파일을 지웁니다. 키를 명령 인자에 직접 쓰지 마십시오.

```bash
sudo tailscale up --auth-key=file:/root/join.key --hostname=node-1
sudo shred -u /root/join.key
tailscale ip -4
```

`file:` 접두사는 Tailscale 버전에 따라 지원 여부가 다릅니다. 지원하지 않는 버전이면 해당 버전의 `tailscale up --help`에 나오는 파일 또는 환경 변수 방식을 쓰되, 키가 프로세스 인자와 셸 이력에 남지 않게 하십시오. 가입 후 장치에 `tag:codename-server` 태그가 붙고 승인 상태인지 Tailscale 관리 콘솔에서 확인하십시오.

이어서 [노드 설치](node-install.md)로 에이전트를 등록하고 승인합니다. 노드가 CP 게이트웨이(7443·7444)에 닿는 주소는 [현재 구현의 한계](#현재-구현의-한계)를 읽고 정하십시오.

서버의 사설 주소가 tailnet 주소로 기록됐는지 확인하십시오. 비어 있으면 서버 편집으로 `tailscale ip -4` 값을 지정할 수 있습니다. 이 단계가 자동으로 채워지는지는 실계정 시험 전이라 확인하지 못했습니다.

```bash
codename server show --server-id "$SERVER" -o json | jq '.spec.network'
```

### 가입 중 실패·중단

설계는 가입 직후 CP 탐침이 실패하거나 중단되면 호스트를 tailnet에서 로그아웃하고, 그 키로 만들어졌을 수 있는 피어를 **미완료 피어**로 표시하며, `devices:core` 범위가 있으면 worker가 장치를 지우고 삭제를 확인하도록 정합니다. 이 버전에서 이 정리가 자동으로 동작하는지는 확인하지 못했습니다. 가입이 중간에 끊겼다면 Tailscale 관리 콘솔의 장치 목록에서 해당 장치를 직접 지우십시오.

### 직접 설치한 tailnet 사용(BYO)

OAuth 클라이언트를 맡기고 싶지 않으면 노드에 Tailscale을 직접 설치·가입시키고 tailnet 주소를 사설 주소로 입력합니다. Headscale·NetBird처럼 직접 설치한 다른 VPN도 같습니다. Codename은 사용자의 ACL을 바꾸지 않습니다.

```json
{"name": "node-2", "spec": {"roles": ["workload"], "network": {"provider": "byo", "privateAddress": "100.64.0.12"}}, "baseGeneration": 0}
```

```bash
codename server add --network byo --yes --from-stdin -o json < server-byo.json
```

앱·게이트웨이 도달 여부는 가입과 별도로 점검하십시오. 설계는 등록·배포 전에 포트·MTU·지연과 앱 도달성을 검사하고 망 암호화의 확인 여부를 표시하도록 정합니다.

## CP 관리 화면을 tailnet으로 열기

`tailscale` 접속 프로필은 CP 호스트를 tailnet에 넣고 관리 화면을 Tailscale Serve로 엽니다. 공인 포트는 0개입니다. 이 프로필은 **자동 설치기가 아니라 [역할별 수동 구성](../deploy/roles/README.md)** 에서 고릅니다. 아래는 확인한 제약과 순서이며, 전 과정을 실제 호스트에서 시험한 것은 아닙니다. 각 단계 뒤 `codename status`로 확인하십시오.

1. CP 호스트에서 `tailscale`을 설치하고 `tag:codename-cp` 태그로 가입합니다. 태그가 `tagOwners`에 있어야 합니다.
2. 호스트의 tailnet 이름 `<호스트>.<tailnet>.ts.net`을 확인합니다(`tailscale status`).
3. API 역할의 환경을 설정합니다.
   - `CODENAME_MANAGEMENT_ADDRESS`는 **루프백 IP 리터럴과 포트**입니다(예: `127.0.0.1:8080`). 인증서·키 파일은 지정하지 않습니다.
   - `CODENAME_MANAGEMENT_TLS_TERMINATION=tailscale`로 TLS를 Tailscale Serve에 맡깁니다. 이 값이 없으면 `tailscale` 프로필은 시작되지 않습니다.
4. 설치 행을 `--access tailscale`로 만듭니다. 관리 출처는 **`https://`로 시작하고 `.ts.net`으로 끝나는 이름이며 포트는 생략하거나 443**이어야 합니다. 이 조건에 맞지 않으면 `init`이 거절합니다.

   ```bash
   codename-server init --access tailscale --installation "$installation_id" \
     --management-origin https://cp.tail1234.ts.net \
     --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
     --identity-key-file /etc/codename/install-identity.key \
     --work-key-id "$work_key_id" --work-public-key-file /etc/codename/work-signing.pub \
     --work-key-expires-at "$work_key_expiry"
   ```

5. 루프백의 API를 tailnet에 HTTPS로 노출합니다. 명령 문법은 Tailscale 버전에 따라 다르니 `tailscale serve --help`를 따르십시오. 예: `tailscale serve --bg --https=443 http://127.0.0.1:8080`.
6. 운영자 장치에서 `export CODENAME_SERVER=https://cp.tail1234.ts.net`로 접속합니다. 인증서는 공개 CA(Let's Encrypt)가 발급하므로 `CODENAME_CA_FILE`이 필요 없습니다. 접속 뒤 `codename status`에서 `accessProfile`이 `tailscale`, `managementTlsTermination`이 `tailscale`, `publicExposure`가 `false`인지 확인하십시오.

자동 설치기(`codename-server install control-plane`)로 만든 CP는 `local` 프로필이며 관리 API가 `https://127.0.0.1:7400`에 고정입니다. 그 CP를 원격에서 관리해야 하면 CP 호스트에 SSH로 접속해 `ssh -L 7400:127.0.0.1:7400`으로 포워딩하고 `CODENAME_SERVER=https://127.0.0.1:7400`과 `CODENAME_CA_FILE=<management-ca.pem>`을 지정하십시오([컨트롤 플레인 설치](control-plane-install.md#설치-후-인계)).

## 현재 구현의 한계

- **자동 설치기는 tailnet 주소로 게이트웨이를 열지 못합니다.** `install control-plane`의 `--gateway-ip`는 루프백이나 RFC 1918 사설 IPv4만 받고 100.64.0.0/10(tailnet) 주소는 `gateway-ip must be a local loopback or private IPv4 address`로 거절합니다. 게이트웨이 서버 인증서도 그 IP 하나만 담습니다. 노드가 tailnet 경로로 CP 게이트웨이에 등록·운영 연결을 하려면 노드가 닿을 수 있는 사설 주소(VPC·LAN·기존 VPN)를 쓰거나, 역할 구성을 수동으로 하고 인증서에 tailnet 주소를 포함해야 합니다. 후자의 검증된 절차는 아직 없습니다.
- **격리 규칙은 자동으로 설치되지 않습니다.** 설계는 가입 전 호스트 방화벽(컨테이너의 tailnet 송신 기본 거부 등), 가입 뒤 CP 탐침, 전체 허용 판정 시 가입 거부와 `--accept-open-tailnet` 명시 수락, 5분마다 규칙 점검과 `IsolationDegraded`·새 배포 차단을 정합니다. 이 버전의 `codename server add`·`codename-server init`에는 `--accept-open-tailnet`이 없고 호스트 방화벽을 설치하는 경로도 확인하지 못했습니다. 서버의 `IsolationDegraded` 조건은 보고가 오면 표시됩니다. ACL과 호스트 방화벽은 직접 준비하십시오.
- **Tailscale 설치·가입은 자동화되지 않습니다.** 노드와 CP 호스트에서 `tailscale up`과 Serve 설정은 운영자의 몫이고, Codename은 일회 가입 키를 발급해 줄 뿐입니다.
- **가입 키 발급은 켜진 설치에서만 가능합니다.** `codename status`의 `tailnetJoinAvailable`로 확인합니다.
- Kubernetes 노드의 tailnet 가입은 클러스터 운영자의 책임입니다. Headscale·NetBird 자동 가입, 앱 노출용 Tailscale Serve·Funnel, 관리형 WireGuard 메시는 이 버전에 없습니다.
- 실제 tailnet 시험이 끝나지 않았습니다. 600초 만료와 단회·태그 고정, 최소 권한 판정은 합성 응답 시험까지만 확인됐습니다.

## 문제 해결

| 증상 | 원인 | 조치 |
| --- | --- | --- |
| `server add --network tailscale`이 `이 설치에서는 Tailnet 가입 키를 수령할 수 없습니다` | CP가 가입 키 발급 기능을 켜지 않음(`tailnetJoinAvailable`이 거짓) | CP 운영자가 worker 공급자 구성과 가입 키 수령 소켓을 설정합니다 |
| `provider-account connect`·`verify`가 `E-PROVIDER-001` | OAuth 클라이언트에 `auth_keys` 범위나 `tag:codename-server`가 없음, `tagOwners` 누락, tailnet 이름이 다름 | OAuth 클라이언트의 범위·태그와 정책 파일의 `tagOwners`를 확인하고 tailnet 이름을 다시 입력합니다 |
| `--join-key-file`이 거절됨 | 파일이 이미 있거나 권한이 소유자 전용이 아님 | 존재하지 않는 경로를 지정하고 `umask 077` 상태에서 실행합니다 |
| `E-AUTH-003` | 가입 키 수령에 쓸 새 TOTP가 없거나 이미 사용·만료됨 | 새 코드를 `--join-totp-file`로 넘기거나 TTY에서 입력합니다 |
| 노드가 가입했는데 CP에 닿지 않음 | ACL이 `tag:codename-server` → `tag:codename-cp`의 7443·7444를 허용하지 않음, 게이트웨이가 tailnet 주소로 열려 있지 않음 | 노드에서 `tailscale ping <CP 이름>`, `tailscale status`로 경로를 확인하고 ACL과 위 [한계](#현재-구현의-한계)의 게이트웨이 주소 제약을 점검합니다 |
| 키가 만료됨 | 10분 안에 `tailscale up`을 하지 못함 | 값은 다시 출력되지 않습니다. 새 서버 추가 작업으로 다시 받으십시오 |
| 가입한 장치에 태그가 없거나 승인 대기 | 태그·사전 승인이 가입 키와 맞지 않음 | 관리 콘솔에서 장치를 확인하고 가입을 다시 시도합니다. 키는 사전 승인·`tag:codename-server`로만 발급됩니다 |
| 서버에 `IsolationDegraded` 조건이 표시되고 새 배포가 막힘 | 호스트의 tailnet 격리 규칙이 설계된 허용 목록과 다름 | 호스트 방화벽에서 컨테이너의 tailnet 송신(100.64.0.0/10, fd7a:115c:a1e0::/48)을 기본 거부로 두고 필요한 피어·포트만 허용한 뒤 보고를 기다립니다 |
| 다른 tailnet 장치에서 서버의 임의 포트에 닿음 | 기본(전체 허용) 정책이 남아 있음 | [ACL](#acl)의 전체 허용 규칙을 제거합니다 |
