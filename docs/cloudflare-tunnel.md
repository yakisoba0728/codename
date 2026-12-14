# Cloudflare Tunnel로 앱 공개하기

공인 IP나 열린 포트가 없는 서버의 앱을 Cloudflare Tunnel로 공개하는 방법입니다. 에지 서버의 커넥터(`cloudflared`)가 Cloudflare로 먼저 연결을 맺고, 방문자는 Cloudflare를 거쳐 앱에 닿습니다. 서버에서 열 인바운드 포트는 없습니다.

> **알파·`preview` 안내.** Docker 런타임의 터널만 지원하며 등급은 `preview`입니다. 실제 Cloudflare 계정에서의 시험은 끝나지 않았고 합성 응답 계약 시험만 통과했습니다. 시험 전용 존에서 먼저 확인하십시오. Kubernetes와 Swarm의 터널은 이 버전에 없습니다. 선택 기준과 보안상 차이는 [사설 접속과 터널 선택](private-networking.md)을 먼저 읽으십시오. **터널로 공개한 앱은 TLS가 Cloudflare에서 끝나므로 Cloudflare가 평문 요청·응답을 봅니다.**

## 준비

- 도메인의 DNS가 **Cloudflare 계정의 존**에 있어야 합니다. 프록시 CNAME은 같은 계정에서만 동작합니다.
- 터널은 **Docker 배치 그룹마다 하나**입니다. 그룹에는 `edge` 역할의 서버가 지정돼 있어야 합니다. 이미 터널이 있는 그룹에 다시 연결하거나 에지가 없는 그룹을 지정하면 `E-TUN-001`입니다.
- 에지 서버는 [노드 설치](node-install.md)를 `edge` 역할로 마친 상태여야 하고 Cloudflare로 나가는 연결이 허용돼야 합니다. `cloudflared`는 에이전트가 관리 컨테이너로 띄우며 고정 digest, 비root, 읽기 전용 루트, host network 없음으로 실행합니다. 커넥터 토큰은 그 서버에만 파일로 전달됩니다.
- CP를 운영하는 사람은 worker의 터널 커넥터 설정(`CODENAME_TUNNEL_CONNECTOR_EDGE_FILE`, 서명자·게이트웨이 소켓, 에지 에이전트의 `edge.connector`)을 먼저 끝내야 합니다. 설정은 [`deploy/systemd/README.md`의 Docker 에지 터널](../deploy/systemd/README.md)을 따릅니다. 이 설정이 없으면 터널 작업이 `RetryWait`에서 최대 8회 재시도한 뒤 `platform_executor_unavailable`로 실패합니다.
- [CLI 접속 설정](cli.md#연결-설정)을 마치고 `CODENAME_ORG`를 지정한 사람 세션이 필요합니다. 아래 변경 명령은 모두 계획을 만든 뒤 적용합니다([계획 검토와 적용](cli.md#계획-검토와-적용)). 적용 때 MFA를 요구하면 `--totp-stdin`이나 TTY 입력으로 새 코드를 넣습니다.

## API 토큰 만들기

Codename은 Cloudflare API 토큰 하나로 터널과 DNS를 관리합니다. 토큰의 권한 범위가 곧 Codename이 낼 수 있는 피해의 상한이므로 좁게 만드십시오.

**계정 소유 토큰(Account API Token)** 을 Cloudflare 대시보드의 **Manage Account → Account API Tokens**에서 만듭니다. 사용자 토큰(User API Token)은 검증을 통과하지 못합니다.

| 용도 | 권한 | 범위 |
| --- | --- | --- |
| 터널 생성·삭제·수신 규칙·커넥터 토큰 | Account · **Cloudflare Tunnel** · Edit | **Specific account**: 연결할 계정 하나 |
| 관리 DNS(`managed`) | Zone · **DNS** · Edit | **Specific zone**: 앱 전용 존 하나. 존마다 따로 지정합니다 |
| 토큰 자신의 정책 조회 | Account · Account API Tokens · Read | 같은 계정. 검증이 토큰의 정책을 읽는 데 필요할 수 있으며, 검증은 이 권한만 추가로 허용합니다 |

- 필요한 권한은 DNS 모드로 정해집니다. `manual`이면 DNS 쓰기 권한이 필요 없고 터널 권한만으로 공개 검증까지 합니다. 이 경우 Codename의 DNS 쓰기 호출은 0건입니다. `managed`면 승인한 존의 `DNS: Edit`를 확인합니다.
- 필요한 권한을 확인할 수 없으면 연결이 거부됩니다(`E-PROVIDER-001`). All zones나 All accounts 같은 넓은 범위, 허용(allow) 이외의 정책, 대상이 아닌 존이 섞인 토큰도 같은 이유로 거부됩니다. 확인된 과다 권한은 계정의 `status.scope.excessPermissions`에 표시됩니다.
- **앱 전용 존**을 쓰고, 가능하면 전용 Cloudflare 계정을 쓰십시오. 메일을 받는 대표 도메인(MX 레코드가 있는 존)은 연결하지 않는 것이 안전합니다.
- 토큰 값은 셸 이력이나 명령 인자에 넣지 말고 소유자 전용(`0600`) 파일에 두십시오.

계정 ID와 존 ID는 Cloudflare 대시보드의 개요 화면에서 복사합니다. 둘 다 소문자 16진수 32자입니다. 존이 지정한 계정의 것이 아니면 연결이 거부됩니다.

## 1. 토큰을 시크릿으로 등록

목적은 `provider-cloudflare`입니다. 값은 표준 입력으로만 받습니다.

```bash
umask 077
read -rs -p 'Cloudflare 토큰: ' CF_TOKEN && printf '%s' "$CF_TOKEN" > cf-token.txt; unset CF_TOKEN
codename secret set cloudflare-token --purpose provider-cloudflare \
  --base-generation 0 --from-stdin --dry-run -o json < cf-token.txt
```

계획을 확인하고 적용합니다. 사람의 `secret set`은 적용하는 계획에 결속한 MFA가 필요합니다([동작별 MFA](cli.md#사람-세션과-동작별-mfa)).

```bash
codename plan show "$PLAN" -o json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
shred -u cf-token.txt
codename secret list -o json
```

`secret list`가 돌려주는 SecretRef 중 `spec.key`가 `cloudflare-token`인 항목의 `metadata.uid`가 다음 단계의 `credentialRef`입니다. 값은 어떤 응답에도 나오지 않습니다.

## 2. 공급자 계정 연결

`account.json`에 `accountId`, 시크릿 UID, DNS를 자동으로 만질 존 ID를 적습니다. `manual` DNS만 쓰면 `zoneRefs`를 비워도 됩니다.

```json
{
  "name": "cf-main",
  "spec": {
    "type": "cloudflare",
    "accountId": "0123456789abcdef0123456789abcdef",
    "credentialRef": "00000000-0000-4000-8000-0000000000c1",
    "zoneRefs": ["fedcba9876543210fedcba9876543210"]
  },
  "baseGeneration": 0
}
```

```bash
codename provider-account connect --dry-run --from-stdin -o json < account.json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
codename provider-account list -o json
codename provider-account verify --provider-account-id "$ACCOUNT" -o json
```

`verify`는 승인한 계정·존에 대한 토큰의 범위를 다시 검사해 조건 목록을 돌려줍니다. 계정의 `status.phase`가 `Ready`이고 `scope.allowed`가 참이어야 합니다. `Degraded`면 `conditions`를 보고 토큰 권한을 고친 뒤 다시 `verify`하십시오.

## 3. 터널 연결

배치 그룹의 UID를 확인하고 터널을 계획합니다.

```bash
codename placement-group list -o json
```

```json
{
  "name": "home-edge",
  "spec": {
    "groupRef": "00000000-0000-4000-8000-0000000000a1",
    "providerAccountRef": "00000000-0000-4000-8000-0000000000b1"
  },
  "baseGeneration": 0
}
```

```bash
codename tunnel connect --dry-run --from-stdin -o json < tunnel.json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
codename tunnel show --tunnel-id "$TUNNEL" -o json
```

적용하면 worker가 Cloudflare에 원격 관리형 터널을 만들고, 서명한 작업으로 에지 에이전트가 `cloudflared`를 시작합니다. `tunnel show`의 `status.phase`는 `Pending → Provisioning → Connected`로 진행합니다. `status.connectorCount`가 등록한 커넥터 수와 같아야 정상입니다. 전체 상태값은 `Pending`·`Provisioning`·`Connected`·`Disconnected`·`Rotating`·`Deleting`·`Deleted`·`Failed`입니다.

## 4. 도메인을 터널로 연결(라우트)

앱이 이미 배포돼 있어야 합니다([첫 앱 배포](first-deployment.md)). 라우트의 `exposure.mode`를 `tunnel`로 두고 터널 UID를 지정합니다.

```json
{
  "name": "hello-public",
  "spec": {
    "host": "hello.example.com",
    "applicationRef": "00000000-0000-4000-8000-0000000000d1",
    "service": "web",
    "port": "http",
    "exposure": {"mode": "tunnel", "tunnelRef": "00000000-0000-4000-8000-0000000000e1"},
    "dns": {"mode": "managed", "providerAccountRef": "00000000-0000-4000-8000-0000000000b1"},
    "routing": {"mode": "single", "groupRefs": ["00000000-0000-4000-8000-0000000000a1"]}
  },
  "baseGeneration": 0
}
```

```bash
codename route set --dry-run --from-stdin -o json < route.json
codename plan show "$PLAN" -o json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
codename route verify --route-id "$ROUTE" -o json
```

- 호스트는 Cloudflare Universal SSL이 덮는 **최상위 또는 한 단계 하위 도메인**(`example.com`, `hello.example.com`)을 쓰십시오. 두 단계 이상은 유료 인증서나 사용자 인증서가 없으면 계획이 거부됩니다. PR 프리뷰처럼 이름이 길어지는 경우 하이픈으로 이은 평평한 이름을 쓰십시오.
- 에지 Traefik은 터널 경로의 호스트에 인증서를 요청하지 않습니다. `cloudflared`에서 에지까지는 같은 호스트의 내부 Docker 네트워크로만 연결되고 호스트를 넘는 평문 HTTP는 쓰지 않습니다.
- `route verify`는 DNS·TLS·공개 응답을 확인합니다. 공급자 API가 보고한 값, 권한 이름 서버와 공용 리졸버가 본 값, 실제 HTTPS 응답은 서로 다른 결과로 따로 저장됩니다. 프록시된 CNAME은 공용 리졸버에서 원본 CNAME과 같게 보이지 않으므로 이 값을 비교하지 않고 HTTPS 응답으로 판정합니다.

### 관리 DNS(`managed`)가 하는 일

- 레코드는 `<터널 ID>.cfargotunnel.com`을 가리키는 **프록시 CNAME**입니다.
- 만든 레코드의 comment에 `codename:<설치 ID 앞 8자>:<라우트 ID>`를 남깁니다. **이 표식이 없는 기존 레코드는 바꾸거나 지우지 않고 충돌로 보고합니다.** 같은 이름의 레코드가 이미 있으면 직접 정리한 뒤 다시 적용하십시오.
- 레코드 상태는 `Pending → Written → Propagating → Verified`이고 실패하면 `Failed`, 제품 밖에서 변경됐거나 소유자를 잃으면 `Orphaned`입니다. 전파는 기본 10분까지 기다립니다. 공급자의 429·5xx는 최대 5회(1·2·4·8초 지터)까지 재시도하며, 쓰기 응답을 잃으면 값과 소유 표식을 다시 읽어 결과를 확정합니다. 다른 경로로 대체하지 않습니다.
- 라우트에서 `route show`의 `status.dnsRecords`로 레코드별 상태와 값(`managedValue`, `observedValue`)을 확인합니다.

### 수동 DNS(`manual`)

`dns.mode`를 `manual`로 두면 Codename은 DNS를 쓰지 않습니다. 계획이 보여 주는 값으로 직접 **프록시된 CNAME**(`호스트` → `<터널 ID>.cfargotunnel.com`)을 만들고 `route verify`로 확인하십시오. 호스트를 처음 연결할 때는 소유 증명용 TXT(`_codename-verify.<호스트>`)가 요구됩니다. 이름과 값은 계획의 `ownershipChallenge`에 `txtName`·`txtValue`·`expiresAt`(7일)로 나옵니다. 권위 이름 서버와 공용 리졸버에서 모두 보여야 통과하며 실패하면 `E-ROUTE-002`입니다. 결속된 뒤에는 TXT를 지워도 됩니다. 관리 DNS는 승인한 계정의 존 관리 권한으로 소유를 확인하므로 TXT가 필요 없습니다.

## 운영

### 커넥터 감시

worker가 5분마다 Cloudflare의 연결 목록을 읽어 커넥터별 `client_id`와 `origin_ip`를 등록한 에지 노드와 비교합니다. 맞지 않는 연결이 있으면 경보합니다. 훔친 커넥터 토큰으로 낯선 곳에서 붙은 연결을 찾기 위한 것입니다. `tunnel show`의 `connectorCount`와 최근 확인 시각(`lastCheckedAt`)으로 현황을 볼 수 있습니다.

### 토큰 회전

계획은 `tunnel rotate`로 만듭니다. `baseGeneration`은 `tunnel show`의 `metadata.generation`입니다.

```bash
echo '{"baseGeneration": 3, "compromised": false}' |
  codename tunnel rotate --tunnel-id "$TUNNEL" --dry-run --from-stdin -o json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
```

- **정상 회전**(`compromised: false`): 새 커넥터 토큰을 발급해 새 버전으로 커넥터를 다시 시작하고, 새 연결 수가 등록한 커넥터 수와 같아진 것을 확인한 뒤 남은 이전 연결을 지웁니다. Cloudflare에서 이전 토큰으로 새 연결이 불가능해지는 시점과 이전 연결이 사라지는 시점을 각각 관측합니다. 새 커넥터가 공개 응답을 내는 것도 완료 조건입니다. 상태는 `Rotating`을 거쳐 `Connected`로 돌아옵니다.
- **침해 회전**(`compromised: true`): 터널 토큰이 유출됐다고 의심될 때 씁니다. 토큰을 바꾸고 **기존 연결을 전부 끊은 뒤** 커넥터를 다시 배포하고 낯선 연결이 0개인 것을 확인합니다. 커넥터가 하나뿐이면 잠깐 서비스가 끊깁니다. 계획의 영향 표시를 읽고 적용하십시오.
- 토큰만 바꾸면 이미 떠 있는 이전 커넥터는 재시작 전까지 살아 있습니다. 이전 연결을 지우는 단계가 완료됐는지 `tunnel show`로 확인하십시오.
- API 토큰(1단계에서 만든 값)이 유출됐다면 Cloudflare 대시보드에서 해당 토큰을 즉시 삭제하십시오. 이후 새 토큰으로 `secret set`을 다시 실행하고 `provider-account verify`로 확인합니다. 기존 계정에 새 시크릿 버전을 이어 쓰는 세부 동작은 실계정 시험 전이라 아직 검증하지 못했습니다.

### 삭제와 DNS 정리

제품 밖에서 DNS 레코드가 남은 채 터널이 멈추거나 지워지면 방문자가 Cloudflare **오류 1016**을 보게 됩니다. 그래서 삭제는 아래 순서를 따릅니다.

1. 라우트를 먼저 지웁니다. 파괴적 계획이므로 서버가 계획에 묶은 대상 이름을 `--confirm`으로 확인해야 합니다. 라우트 삭제는 이 라우트가 소유한 DNS 레코드를 회수한 것이 확인된 뒤 라우트와 호스트 예약을 해제합니다. 수동 DNS는 직접 만든 레코드를 직접 지우십시오.

   ```bash
   echo '{"baseGeneration": 2}' | codename route delete --route-id "$ROUTE" --dry-run --from-stdin -o json
   codename plan apply "$PLAN" --if-match "\"$DIGEST\"" --confirm hello-public
   ```

2. 터널을 지웁니다. **라우트가 남아 있으면 `E-TUN-001`로 거부됩니다.** 적용하면 원격 터널과 소유 커넥터를 정리하고 `Deleted`를 기록합니다. 같은 그룹에는 그 뒤에야 새 터널을 만들 수 있습니다.

   ```bash
   echo '{"baseGeneration": 3}' | codename tunnel delete --tunnel-id "$TUNNEL" --dry-run --from-stdin -o json
   codename plan apply "$PLAN" --if-match "\"$DIGEST\"" --confirm home-edge
   ```

3. 더는 쓰지 않으면 공급자 계정을 폐기하고 Cloudflare에서 토큰도 삭제합니다. 폐기는 사람의 MFA가 필요한 파괴적 계획이며 새 승인·발급·공급자 송신을 막습니다. 이미 만든 원격 자원의 정리는 별도입니다.

   ```bash
   echo '{"reason": "더는 사용하지 않음"}' |
     codename provider-account revoke --provider-account-id "$ACCOUNT" --dry-run --from-stdin -o json
   ```

삭제가 중간에 멈추면(결과 불명, 공급자 장애) 작업이 `Held`로 남고 DNS와 원격 터널이 보존됩니다. `codename operation wait`로 상태를 보고 [오류 해결 안내서](problems.md)를 따르십시오. 같은 변경을 `Succeeded` 확인 전에 다시 접수하지 마십시오.

### 노출 경로 바꾸기

라우트를 `edge`에서 `tunnel`로(또는 반대로) 바꾸는 것은 승인한 작업으로 진행됩니다. 새 경로를 먼저 준비해 검증한 뒤 DNS를 교체하고, 이전 레코드의 TTL(프록시 레코드는 300초) 동안 두 경로를 함께 유지한 뒤 이전 경로를 걷습니다. 검증이 실패하면 이전 레코드를 복원하고, 결과를 확인할 수 없으면 두 경로를 유지한 채 `Held`로 둡니다. 전환 중 라우트의 `status.pendingChange`와 `pendingExposure`로 진행을 봅니다.

## 문제 해결

| 증상 | 원인 | 조치 |
| --- | --- | --- |
| `provider-account connect`·`verify`가 `E-PROVIDER-001` | 토큰이 사용자 토큰이거나, 허용 범위가 정확히 한 계정·승인한 존이 아니거나, 필요한 권한이 없음. 존이 다른 계정 소속 | 위 [API 토큰 만들기](#api-토큰-만들기)대로 토큰을 다시 만들고 계정·존 ID를 대조한 뒤 `verify` |
| 공급자 API 호출이 `E-PROVIDER-002` | Cloudflare 오류·10초 기한 초과·리다이렉트(3xx는 따라가지 않음) | 결과가 불명하면 같은 변경을 다시 보내지 말고 Cloudflare 대시보드에서 실제 터널·레코드가 만들어졌는지 확인합니다. 429·5xx는 자동 재시도가 끝난 뒤에 이 오류가 됩니다 |
| `tunnel connect`가 `E-TUN-001` | 그룹에 이미 터널이 있음, 에지 서버가 없는 그룹, 공급자 계정 불일치, 라우트가 남은 터널 삭제 | `tunnel list --group-ref`와 `placement-group list`로 대조합니다. 삭제는 라우트를 먼저 지웁니다 |
| 터널이 `Provisioning`에 머물거나 `connectorCount`가 **0** | 커넥터가 시작되지 않았거나 Cloudflare에 연결하지 못함 | ① 에지 서버가 CP에 연결돼 있는지(`server show`·`codename-agent status`) ② 에지 호스트에서 `cloudflared` 컨테이너가 떠 있는지와 로그 ③ 에지에서 Cloudflare로 나가는 연결(아웃바운드 7844/TCP·UDP)이 방화벽에 막히지 않았는지 ④ worker의 터널 커넥터 설정([deploy/systemd/README.md](../deploy/systemd/README.md))이 빠지지 않았는지 ⑤ 작업이 `RetryWait`로 대기 중이면 `codename operation list`·`operation wait`로 확인 |
| 방문자가 Cloudflare **오류 1016**(Origin DNS error) | DNS 레코드가 가리키는 터널이 없음. 터널·라우트를 제품 밖에서 지웠거나 터널 삭제 뒤 DNS가 남음 | `codename route show`와 Cloudflare DNS에서 `*.cfargotunnel.com` CNAME이 존재하는 터널 ID를 가리키는지 확인합니다. 제품이 소유한 레코드면 라우트를 지워 회수합니다. 소유 표식이 없는 레코드는 직접 지웁니다 |
| 앱이 502 등 오류 응답 | 커넥터는 연결됐지만 에지 Traefik이나 앱이 응답하지 않음 | `route verify` 결과의 백엔드·TLS·공개 응답 조건을 보고 앱 상태와 [앱 로그](workload-logs.md)를 확인합니다 |
| `route set` 계획이 거부됨(`E-REQ-006`) | 두 단계 이상 하위 도메인이고 고급 인증서가 없음, 터널이 이 그룹의 것이 아님, `managed`인데 존이 승인 목록에 없음 | 호스트를 한 단계로 줄이거나 존을 `zoneRefs`에 포함합니다 |
| `E-ROUTE-001` | 호스트가 관리 주소·다른 조직의 라우트·예약 이름과 겹침 | `route list`와 관리 주소를 대조하고 다른 호스트를 씁니다 |
| `E-ROUTE-002`, `route verify`가 오래 끝나지 않음 | DNS 전파 대기(최대 10분), 소유 TXT 불일치, 인증서·백엔드 문제 | 상태가 `Propagating`이면 기다리고, 그 밖에는 `status.dnsRecords`의 관측값과 TXT를 점검합니다 |
| 기존 레코드와 충돌 | 같은 이름의 레코드에 제품의 소유 표식이 없음 | 레코드를 직접 지우거나 다른 호스트를 씁니다. 제품은 소유하지 않은 레코드를 바꾸지 않습니다 |

## 한계

- 터널 하나가 Docker 배치 그룹 하나에 대응합니다. 커넥터는 에지 서버에만 배치됩니다.
- 공급자 계정 하나에는 하나의 Cloudflare 계정만 묶입니다. 다른 DNS 공급자(Route 53 등)와 DNS-01 와일드카드는 아직 없습니다.
- 소유하지 않은 레코드가 바뀌는지 주기적으로 비교하는 기능과, 제품 밖에서 지워진 서버의 매달린 A 레코드 점검은 베타 범위입니다.
- 앱 노출용 Tailscale Serve·Funnel과 외부 터널(`external`) 계약도 이 버전에는 없습니다.
