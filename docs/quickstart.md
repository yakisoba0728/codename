# 빠른 시작

새 서버에 Codename을 설치하고 첫 앱을 HTTPS로 공개한 뒤 로그를 보기까지의 경로입니다. 각 단계는 핵심 명령만 보여 주고, 예외 상황은 상세 가이드로 안내합니다. 준비된 환경이면 15분 안팎이 목표이며, DNS 전파나 이미지 준비 시간은 그 밖입니다.

> 알파(v0.1)입니다. 운영 사용은 권장하지 않으며, 사용 범위는 [문서 시작 페이지](README.md#지원-범위와-로드맵)를 확인하세요. 모든 변경 명령은 **계획 → 검토 → 적용** 순서로 실행합니다([개념](concepts.md#계획에서-적용까지)).

## 준비물

| 항목 | 내용 |
| --- | --- |
| 컨트롤 플레인(CP) 호스트 | Ubuntu 24.04 LTS amd64, systemd. 기본 `standard` 프로필은 2 GiB 이상 |
| PostgreSQL 18 | CP 전용 빈 DB와 관리자 계정. 설치 도구가 DB를 대신 설치하지 않습니다 |
| 워크로드 노드 | Linux 서버 한 대 이상, Docker Engine(API 1.57 이상). CP와 같은 호스트에 둘 수도 있습니다(`evaluation`) |
| 바이너리 | 검증을 마친 `codename-server`, `codename`, `codename-agent`와 goose([설치 준비](control-plane-install.md#먼저-준비할-항목)) |
| 배포할 이미지 | HTTP 8080을 수신하는 OCI 이미지의 저장소와 `sha256:` 매니페스트 다이제스트 |
| 도메인 | 앱에 연결할 도메인과 DNS 편집 권한 |
| 인증 앱 | TOTP(6자리, 30초, SHA-1)를 지원하는 앱 |

## 1. 컨트롤 플레인 설치

CP 호스트에서 설치 UUID를 한 번만 만들고, 같은 인자로 `plan`, `preflight`, `apply`를 순서대로 실행합니다. `plan`은 아무것도 바꾸지 않습니다.

```bash
installation_id=$(cat /proc/sys/kernel/random/uuid)
server=/usr/local/bin/codename-server
options=(--installation "$installation_id"
         --database-admin-dsn-file /root/codename-db-admin.dsn
         --isolation standard)

"$server" install control-plane plan "${options[@]}"
sudo "$server" install control-plane preflight "${options[@]}"
sudo "$server" install control-plane apply "${options[@]}"
```

- 다른 호스트의 노드를 연결하려면 처음부터 `--gateway-ip <사설 IPv4>`를 지정하세요. 나중에 바꾸는 경로는 지원하지 않습니다.
- 설치가 끝나면 `/etc/codename/setup-token`(설정 토큰), `/etc/codename/management-ca.pem`(관리 CA), `/etc/codename/recovery-master.age`(복구용 마스터 키 사본)가 생깁니다. **마스터 키 사본은 설치 호스트 밖의 안전한 오프라인 위치로 옮기고 보관을 확인하세요.**
- 중간에 끊기면 같은 UUID와 인자로 `preflight`, `apply`를 다시 실행합니다. UUID 생성 줄은 다시 실행하지 않습니다.

상세: [컨트롤 플레인 설치](control-plane-install.md)

## 2. 첫 관리자 등록

설치 호스트의 root 터미널에서 실행합니다. 등록은 로컬 Unix 소켓으로만 이루어지며 관리 포트를 외부에 열 필요가 없습니다.

```bash
api_uid=$(id -u codename-api)
socket=/run/codename/bootstrap/local.sock
token=/etc/codename/setup-token

first_admin() {
  codename-server init --first-admin --api-uid "$api_uid" \
    --socket "$socket" --setup-token-file "$token" "$@"
}

first_admin --status
first_admin --account owner
```

비밀번호(12자 이상)를 두 번 입력한 뒤, 표시된 키를 인증 앱에 수동으로 추가하고 6자리 번호를 입력합니다. `"phase":"Ready"`가 나오면 끝입니다. 출력된 `recoveryCodesFile`의 일회용 복구 코드 10개는 설치 호스트 밖의 안전한 곳으로 옮기세요. 설정 토큰은 발급 후 10분 안에 사용해야 합니다. 도중에 끊겼을 때의 이어하기는 [첫 관리자 등록](first-admin.md#도중에-끊겼을-때)을 보세요.

## 3. CLI 연결과 로그인

관리 API는 단일 호스트 설치에서 `https://127.0.0.1:7400`입니다. 관리 클라이언트에 관리 CA를 신뢰 CA로 지정합니다. 기본 조직은 설치 때 `default`라는 이름으로 만들어집니다.

```bash
sudo install -m 0644 /etc/codename/management-ca.pem ~/codename-management-ca.pem
export CODENAME_SERVER=https://127.0.0.1:7400
export CODENAME_CA_FILE=$HOME/codename-management-ca.pem
```

로그인은 `account`, `password`, `totp`를 담은 JSON을 표준 입력으로 받습니다. 파일은 소유자 전용(`0600`)으로 만들고 쓴 직후 지우세요. 로그인하면 컨텍스트(`team` 등 지정한 이름)가 만들어져 활성화되고, 세션은 OS 키링에 저장됩니다. 컨텍스트와 환경 변수 규칙은 [CLI 사용법](cli.md#연결-설정)을 따릅니다.

```bash
printf '{"account":"owner","password":"…","totp":"123456"}' > login.json && chmod 600 login.json
codename auth login --context team --from-stdin < login.json && rm -f login.json
codename auth status
codename status
export CODENAME_ORG=$(codename org list -o json | jq -er '.items[0].metadata.uid')
```

다른 컴퓨터에서 접속한다면 `codename auth login --ssh <사용자@호스트>`로 SSH 경유 로그인을 쓸 수 있습니다([CLI 사용법](cli.md)).

## 4. 계획을 만들고 적용하는 방법

이후 모든 변경은 아래 형태입니다. `--dry-run`은 서버에 계획만 만듭니다. 계획의 대상과 차이를 확인한 뒤 검토한 digest를 `--if-match`에 넣어 적용합니다.

```bash
codename plan show "$PLAN" -o json                # 대상·차이·위험 검토
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
```

`PLAN`은 계획의 `metadata.uid`, `DIGEST`는 검토한 `status.digest`입니다. 동작별 MFA가 필요한 변경은 CLI가 TOTP를 요청합니다. 다른 사람의 승인이 필요하면 종료 코드 7로 끝나며, 승인 뒤 같은 계획을 다시 적용합니다.

프로젝트와 환경을 만듭니다(예: `storefront`/`production`).

```bash
echo '{"name":"storefront","baseGeneration":0}' \
  | codename project create --org-id "$CODENAME_ORG" --dry-run --from-stdin -o json
# 계획을 검토·적용한 뒤 프로젝트 UUID를 CODENAME_PROJECT에 지정
echo '{"name":"production","baseGeneration":0}' \
  | codename env create --org-id "$CODENAME_ORG" --project-id "$CODENAME_PROJECT" --dry-run --from-stdin -o json
# 적용한 뒤 환경 UUID를 CODENAME_ENVIRONMENT에 지정
```

## 5. 서버 추가

워크로드 노드를 등록합니다. 먼저 관리 호스트에서 서버와 배치 그룹을 만들고, 일회용 등록 토큰을 발급합니다. 이어서 노드에서 `codename-agent install`로 접수한 다음, 관리 호스트에서 노드 터미널에 표시된 지문을 대조해 승인합니다.

### 서버와 배치 그룹 만들기

`codename server add`는 서버와 그 Docker 배치 대상(Target)을 함께 만듭니다. `privateAddress`에는 관리 호스트와 에지가 닿을 수 있는 노드의 사설 IP를 넣습니다. 다른 사설망 공급자를 쓰는 경로는 [사설 네트워크](private-networking.md)를 보세요.

```bash
jq -n '{name:"node-1", baseGeneration:0,
        spec:{roles:["workload"], network:{provider:"byo", privateAddress:"10.0.0.11"}}}' \
  | codename server add --org-id "$CODENAME_ORG" --dry-run --from-stdin -o json
# 계획을 §4처럼 검토·적용한 뒤 서버 UUID를 SERVER_ID에 지정
export SERVER_ID=$(codename server list --org-id "$CODENAME_ORG" -o json \
  | jq -er '.items[] | select(.metadata.name=="node-1") | .metadata.uid')
codename target list --org-id "$CODENAME_ORG" -o json     # 노드 설치에 쓸 TargetID: spec.serverRef가 이 서버인 항목의 metadata.uid
```

배치 그룹은 서버가 `Ready`가 되기 전에도 만들 수 있습니다. 그룹의 `targetRefs`에는 Target UUID가 아니라 **서버 UUID**를 `kind: Server`로 넣습니다.

```bash
jq -n --arg server "$SERVER_ID" \
  '{name:"default", baseGeneration:0,
    spec:{runtime:"docker", targetRefs:[{kind:"Server", uid:$server}]}}' \
  | codename placement-group set --org-id "$CODENAME_ORG" --dry-run --from-stdin -o json
# 계획을 검토·적용한 뒤 `placement-group list`에서 배치 그룹 UUID 확인
```

### 등록 토큰과 승인

`token create`는 동작별 MFA(TOTP)를 요청합니다. 토큰은 소유자 전용 임시 디렉터리에 한 번만 기록합니다.

```bash
# 관리 호스트: 서버 UUID는 위에서 지정한 SERVER_ID
umask 077
work=$(mktemp -d)
codename token create --kind enrollment --target-kind Server --target-id "$SERVER_ID" \
  --roles workload --ttl 10m --credential-file "$work/token" -o json

# 노드: /etc/codename/node.json 준비 후, 토큰은 표준 입력으로만 전달
codename-agent install --state-dir /var/lib/codename-node --config /etc/codename/node.json \
  < /run/codename/enrollment-token

# 관리 호스트: 노드에 표시된 지문과 `enrollment show`의 지문이 전부 같을 때만 승인
codename enrollment show --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" -o json
```

승인(`codename enrollment approve`)에는 지문에 결속한 MFA 증명이 필요합니다. 요청 본문을 만드는 절차와 에이전트 실행, 재접속은 [노드 설치](node-install.md)의 3~4단계를 따르세요. 연결되면 [서버 상태](fleet-observability.md)가 `Ready`로 바뀝니다.

```bash
codename server list -o json
codename placement-group list -o json     # 앱을 놓을 배치 그룹 UUID 확인
```

앱 로그를 보려면 배포 전에 [앱 로그 수집](workload-logs.md#수집-켜기)을 켜 두세요.

## 6. 첫 앱 배포

[예제 선언](examples/application.json)을 `application.json`으로 복사해 `groupRef`(배치 그룹 UUID)와 `source.image`(등록한 저장소의 이미지)를 바꿉니다. 레지스트리를 아직 등록하지 않았다면 `codename registry set`으로 먼저 등록합니다.

```bash
codename spec validate --from-stdin -o json < application.json
jq '. + {baseGenerations: {"Application/hello": 0}}' application.json > create.json
codename spec apply --request-file create.json --dry-run -o json     # 계획 검토 후 적용
codename app list -o json                                              # APP UUID 확인
```

이어서 이미지 다이제스트를 등록(`codename artifact submit`)하고 배포(`codename app deploy`)합니다. 두 단계도 각각 `--dry-run` 계획을 검토한 뒤 적용합니다. 전체 요청 본문은 [첫 앱 배포](first-deployment.md#이미지-등록과-배포)에 있습니다. 적용한 작업은 이렇게 따라갑니다.

```bash
codename operation wait "$OPERATION"
codename app status "$APP" -o json
codename release list "$APP" -o json
```

## 7. 도메인과 HTTPS

앱 포트를 도메인에 연결합니다. 아래는 공인 IP가 있는 에지 호스트에서 수동 DNS로 연결하는 예입니다.

```bash
jq -n --arg app "$APP" --arg group "$GROUP" \
  '{name:"hello", baseGeneration:0, spec:{
      host:"app.example.com", applicationRef:$app, service:"web", port:"http",
      exposure:{mode:"edge"}, dns:{mode:"manual"},
      routing:{mode:"single", groupRefs:[$group]}}}' > route.json
codename route set --request-file route.json --dry-run -o json
```

- 첫 수동 DNS 연결의 계획은 **소유권 확인용 TXT 레코드의 이름·값·만료**를 돌려줍니다. DNS에 TXT를 추가한 뒤 계획을 적용하세요. 앱 주소를 에지 호스트의 공인 IP로 가리키는 A 레코드도 필요합니다.
- 인증서는 Let's Encrypt(HTTP-01)로 발급하므로 에지 호스트의 80/tcp가 인터넷에서 닿아야 합니다.
- Cloudflare DNS를 자동으로 관리하려면 `dns.mode`를 `managed`로 하고 `providerAccountRef`에 공급자 계정(`codename provider-account connect`)을 지정합니다. 공인 IP가 없는 호스트는 `exposure.mode: tunnel`(Cloudflare Tunnel, `codename tunnel connect`) 경로가 있으나, 이 경로의 사용자 안내서는 아직 없습니다. 설계는 [`10 §4.12`](design/10-launch-community.md#412-터널로-공개하기)를 보세요.
- 적용 후에는 상태를 확인합니다. 반영 직후에는 다음 탐침까지 인증서 만료일이 비어 있을 수 있습니다.

```bash
codename route list -o json
codename route show "$ROUTE" -o json
curl -I https://app.example.com/
```

## 8. 로그 보기

```bash
codename app logs "$APP" --service web --limit 100 -o json
codename app logs "$APP" --service web --follow
```

로그 본문은 앱이 쓴 비신뢰 텍스트로 취급되며, 비밀로 보이는 값은 가려질 수 있습니다. 조회 범위와 저장 한계는 [앱 로그](workload-logs.md)를 보세요. 이전 정상 릴리스로 복귀하는 방법은 [첫 앱 배포](first-deployment.md#확인과-복귀)에 있습니다.

## 웹 콘솔로 확인하기

관리 출처를 브라우저로 열면 같은 상태를 화면으로 볼 수 있습니다. 웹 콘솔은 조회 전용이며, 각 화면이 해당 변경에 쓸 CLI 명령을 보여 줍니다. 접속과 로그인은 [웹 콘솔](web-console.md)을 보세요.

## 다음 단계

- 백업을 만들고 복구 리허설을 해 두세요: [복구](recovery.md), [`codename backup`](cli.md)
- 업그레이드 절차를 미리 읽어 두세요: [업그레이드](upgrade.md)
- 문제가 생기면: [오류 코드별 조치](problems.md), [로컬 진단](local-diagnostics.md), [지원](support.md)
- 개념이 헷갈리면: [개념](concepts.md)
