# 워크로드 노드 설치와 재접속

`codename-agent install`은 Linux의 한 노드에서 초기 설정을 준비하고 기존 등록 수신기에
접속한다. 운영자가 지문을 확인하고 승인하면 에이전트가 인증서를 받아 같은 디렉터리에
실행용 `agent.env`를 생성한다. `codename-agent status`는 네트워크 연결 없이 로컬 상태를 읽는다.

**HTTPS로 앱을 공개할 계획이면 첫 토큰을 발급하기 전에 [에지 설치](edge-install.md)를 먼저 읽는다.** 워크로드가 받아들일 에지 주소와 릴레이 이미지, 에지의 게시 포트 범위를 등록 설정에 넣어야 한다. 등록을 마친 뒤 다른 설정으로 같은 상태 디렉터리를 덮어쓸 수 없다.

## 준비

- 두 번째 서버를 연결할 때는 [컨트롤 플레인 설치](control-plane-install.md) 시점에 `--gateway-ip`로
  사설 IPv4 주소를 지정한다. 노드에서 해당 주소의 7444와 7443에 접근할 수 있어야 한다.
  관리 API는 계속 `127.0.0.1:7400`에 둔다. 노드마다 새 서버 UUID와 빈 영속 상태 디렉터리를 쓴다.
- [역할 배치](../deploy/roles/README.md)에 따라 등록 토큰 발급, signer, gateway를 구성하고
  아래와 같이 서버와 Docker 배치 대상을 등록한다. 배치 그룹은 [빠른 시작](quickstart.md#서버와-배치-그룹-만들기)을 따른다.
  노드에서 등록용 HTTPS 원본(기본 7444)과
  운영 mTLS 원본(기본 7443)에 접속할 수 있어야 한다.
- 노드에는 검증한 `codename-agent`와 Linux Docker Engine이 필요하다. 설치 명령은 Unix 소켓에서
  버전만 조회한다. 런타임과 같은 기준으로 Linux 및 협상된 API 1.57 이상을 확인한다.
  [Docker Engine API 버전 표](research/sources-node-install.md#자료-1)와
  `docker version`의 서버 값을 확인한다. 예를 들어 Docker 29.10은 1.57을 지원한다.
  [Docker의 Linux 권한 안내](research/sources-node-install.md#자료-2)에 따르면
  일반적인 root 소유 데몬의 `docker` 그룹에는 호스트 root 수준의 권한이 있다.
- 설치와 실행에는 같은 전용 계정을 쓴다. 소켓에 접근할 수 있고 상태 디렉터리를 만들 수
  있어야 한다. 상위 경로는 미리 준비한다. 상태 디렉터리는 절대 경로의 실제 디렉터리로
  모드가 `0700`이어야 한다. 경로의 각 디렉터리는 root 또는 실행 계정이 소유하며,
  공유 쓰기는 sticky 상위 디렉터리에서만 허용한다. 로컬 잠금과 하드 링크를 지원하는
  영속 파일시스템을 쓴다. 설정과 CA 경로도 정규화된 절대 경로를 쓴다.

## 첫 노드를 마법사로 연결하기

[빠른 시작](quickstart.md#첫-실행-마법사로-hello-배포하기)의 `candidate` 함수를 같은 서명 패키지와 별도로 신뢰한 입력으로
**워크로드 호스트에서** 준비합니다. 설치 대상은 Ubuntu 24.04 amd64입니다.
기존 Docker Engine과 `/usr/bin/docker`, `/run/docker.sock`이 있으면 아래처럼 Linux amd64, API 1.57 이상과
기존 파일의 일치 여부를 확인하고 검증된 `/usr/local/bin/codename-agent`만 설치합니다.

```bash
candidate --node-only
candidate --node-only --apply
```

Docker가 없는 **전용 노드**에서는 iptables와 별도 실행 계정을 준비하고 다음 경로를 대신 사용합니다.
`codename-node`는 이미 존재하는 비루트 계정의 예입니다. 기본 그룹 이름이 계정과 같고 다른 사용자가 없어야 합니다.
설치기는 계정과 그룹을 만들거나 변경하지 않습니다. 소켓 접근이 호스트 root 수준의 권한을 부여하므로
반드시 터미널에서 계획과 그룹을 확인하세요. 이 모드에는 `--yes`를 쓸 수 없습니다.

```bash
candidate --node-only --fetch-docker --node-user codename-node --apply
```

`--fetch-docker` 대신 `--docker-archive /root/docker-29.10.1.tgz`로 고정 압축 파일을 제공할 수 있습니다.
중단되면 패키지와 신뢰 입력, 계정과 Docker 옵션을 유지해 같은 명령을 다시 실행합니다.
진행 상태는 `/var/lib/codename-node-install`, 전용 Docker 유닛은 `codename-docker.service`입니다.
별도 에이전트 상태 디렉터리는 아래 예시처럼 실행 계정 소유로 준비하세요.
기존 경로의 소유권이나 권한을 바꾸지 말고 경로가 있다면 먼저 기존 설치 여부를 확인합니다.

```bash
sudo install -d -m 0700 -o codename-node -g codename-node /var/lib/codename-node
```

**관리 호스트**에서는 `codename first-run`으로 범위를 저장한 사람 계정을 사용합니다.
처음 설치한 `work-initial`과 신뢰 세대 1을 확인한 경우에만 다음 예를 따릅니다.
설치 UUID와 노드의 사설 IP는 실제 값으로 바꾸세요. 관리 PC에서는 제어면의 공개 `work.pub`를 안전하게 전달받아
`sudo cat` 줄 대신 사용합니다. 릴레이·에지 설정, 키 교체, 다른 경로가 필요하면 아래 개별 명령을 사용합니다.

```bash
umask 077
work=$(mktemp -d) || exit 1
sudo cat /etc/codename/work.pub > "$work/work.pub" || exit 1
codename first-run join --join-dir "$work" --installation-id "$INSTALLATION_ID" \
  --trust-generation 1 --private-address 10.0.0.12
```

기본 서버 이름은 `node-2`입니다. 서버와 Docker 대상 ID를 구분하고 신규 서버 계획과 가입 파일 발급을 따로 확인합니다.
발급 직전 표시된 작업 공개 키의 SHA-256을 신뢰하는 설치 호스트에서 직접 확인한 `sudo sha256sum /etc/codename/work.pub` 결과와 대조하세요.
`join.json`은 발급한 곳에 보관하고 아래 [노드 준비](#2-노드에서-준비하고-등록)에서 `node.json`, `token`과 공개 노드 CA만 사용하세요.
발급 결과가 불분명하면 빈 `join.json`도 지우지 말고 기존 가입을 확인합니다.

노드가 결과를 기다릴 때 관리 터미널에서 `codename first-run approve --join-dir "$work"`를 실행합니다.
신뢰하는 노드 터미널에서 가입 ID, 대상 ID와 CSR 지문을 별도로 확인하세요.
직접 입력 대신 해당 노드의 `codename-agent status --state-dir /var/lib/codename-node --json` 출력을
별도 경로로 전달받아 소유자 전용 `0600` 파일로 보관하고 `--node-status-file "$work/status.json"`을 지정할 수 있습니다.
`--server-name`을 변경했다면 승인과 후속 조회에도 같은 이름을 지정합니다.
승인 후에는 [기동 및 재접속](#4-실행과-재접속)으로 진행합니다. 아래 개별 발급·승인 명령을 중복 실행하지 마세요.

## 1. 관리 호스트에서 발급

[첫 관리자 로그인](first-admin.md#접속-프로필과-첫-로그인) 또는 [CLI 연결 설정](cli.md#연결-설정)을
마친 조직 운영자의 사람 세션을 사용한다. `CODENAME_ORG`는 대상 조직 UUID다.
조직·노드 이름·사설 주소를 확인하고 아래 두 ID를 구분한다. 명령 예시는 `jq`를 사용한다.

서버가 아직 없다면 실제 사설 주소와 새 이름을 지정한다. 다음 명령은 기본값인 `workload` 역할과
`byo` 네트워크로 계획을 제시한다. 대상과 차이를 검토하고 확인하면 서버와 Docker 배치 대상이 함께 생성된다.
`--dry-run`을 붙이면 계획만 만든다. 기존 서버라면 이 단계를 건너뛴다.

```sh
codename server add --org-id "$CODENAME_ORG" --name node-2 --private-address 10.0.0.12
```

```sh
umask 077
work=$(mktemp -d) || exit 1
codename server list --org-id "$CODENAME_ORG" -o json
codename target list --org-id "$CODENAME_ORG" -o json
```

`SERVER_ID`에는 두 번째 서버(예를 들어 `node-2`)의 `metadata.uid`를 지정한다. 토큰 발급과 승인에 쓴다.
`--node-config-file`을 지정하면 CLI가 같은 조직의 Docker 배치 대상을 모든 페이지에서 찾아
`spec.serverRef`가 이 서버 UUID인 대상의 `metadata.uid`를 `TargetID`에 기록한다.
일치하는 대상이 없거나 여러 개라면 발급 전에 중단한다. 서버 생성 계획의 적용 결과를 확인한다.

설치 시 기록한 UUID를 `INSTALLATION_ID`에, 설치 관리자가 확인한 현재 신뢰 세대를
`TRUST_GENERATION`에 지정한다. 아래는 기본 설치 호스트에서 최초 작업 서명 키 `work-initial`의
32바이트 Ed25519 **공개 키**만 복사하는 예다. 원격 관리 호스트라면 검증한 `work.pub`를
`$work/work.pub`에 미리 두고 첫 줄을 건너뛴다. 키를 교체했다면 현재 공개 키와
`--signing-key-id`를 사용한다. CA 개인키와 서명 seed는 읽거나 전달하지 않는다.

```sh
sudo cat /etc/codename/work.pub > "$work/work.pub" || exit 1
codename token create --org-id "$CODENAME_ORG" --kind enrollment \
  --target-id "$SERVER_ID" --ttl 10m --credential-file "$work/token" \
  --node-config-file "$work/node.json" --installation-id "$INSTALLATION_ID" \
  --trust-generation "$TRUST_GENERATION" --signing-public-key-file "$work/work.pub" \
  -o json > "$work/issued.json" || exit 1
ENROLLMENT_ID=$(jq -er '.metadata.uid' "$work/issued.json") || exit 1
TARGET_ID=$(jq -er '.TargetID' "$work/node.json") || exit 1
jq '{metadata, enrollmentURL, caFingerprint}' "$work/issued.json"
jq '{InstallationID, OrganizationID, TargetID, Gateway, TrustGeneration}' "$work/node.json"
```

토큰 발급에는 동작별 MFA가 필요하다. CLI가 요청할 때 새 인증 번호를 입력한다. 비대화식으로는
`--non-interactive --totp-stdin`을 추가하고 별도의 비공개 파일 또는 파이프에서 번호를 한 줄로 공급한다.
`metadata.uid`가 등록 ID다. `TargetID`, 등록 주소, CA 지문과 만료 시각을 대조한다.
등록 주소와 같은 호스트의 7443 포트를 운영 게이트웨이로 사용한다. 다른 주소라면 발급 전에
`--gateway https://gateway.example.test:7443`으로 지정한다. `--node-ca-file`과 `--node-docker-socket`은
대상 노드의 절대 경로다. 기본값은 아래 예와 같다.
워크로드의 [앱 로그](workload-logs.md)는 기본 4 MiB다. `--node-log-bytes`에 바이트 수를 지정하거나 `-1`로 수집을 끌 수 있다.

토큰과 설정은 서로 다른 새 `0600` 파일에 기록된다. `issued.json`과 `node.json`에는 토큰이 없다.
기존 파일을 덮어쓰지 않는다. 발급 결과를 잃거나 저장에 실패하면 새 토큰을 요청하기 전에
기존 등록 상태를 확인한다. 보호된 경로로 토큰을 해당 노드의 실행 계정에만
`/run/codename/enrollment-token`으로 전달한다. 접수 후 양쪽의 임시 토큰 파일을 폐기한다.

## 2. 노드에서 준비하고 등록

생성된 `$work/node.json`을 노드의 `/etc/codename/node.json`에, 설치 호스트의 공개 노드 CA
`/etc/codename/ca.pem`을 `/etc/codename/node-ca.pem`에 둔다. 두 파일은 실행 계정이 읽을 수 있어야 한다.
관리용 `management-ca.pem`은 별도다. 아래는 생성되는 설정의 형식을 보여주는 예다.
직접 준비해야 한다면 주소·UUID·키·지문을 실제 값으로 바꾼다. CA 지문은 DER 인증서의 SHA-256이며
`sha256:` 접두사를 생략해도 된다. 공개 키는 32바이트를 소문자 16진수로 쓴다.

```json
{
  "Role": "workload",
  "InstallationID": "00000000-0000-4000-8000-000000000001",
  "OrganizationID": "00000000-0000-4000-8000-00000000000a",
  "TargetID": "00000000-0000-4000-8000-0000000000a5",
  "TrustGeneration": 1,
  "SigningKeyID": "work-initial",
  "SigningPublicKey": "1111111111111111111111111111111111111111111111111111111111111111",
  "CA": "/etc/codename/node-ca.pem",
  "CAFingerprint": "sha256:2222222222222222222222222222222222222222222222222222222222222222",
  "EnrollmentAddress": "https://gateway.example.test:7444",
  "Gateway": "https://gateway.example.test:7443",
  "DockerSocket": "/var/run/docker.sock"
}
```

[Docker 앱 로그](workload-logs.md)는 기본으로 앱·서비스별 4 MiB까지 수집한다.
끄려면 첫 설치 전에 위 JSON에 `"WorkloadLogBytes": -1`을 추가한다. 다른 상한은
앱·서비스별 65,536~67,108,864바이트로 지정한다. 값이 없거나 0이면 기본값이다.
설치기는 범위 밖의 값과
Kubernetes 커넥터의 0이 아닌 값을 등록 전에 거절한다. 생성한 `agent.env`는
설치 상태 검증에 쓰므로 직접 편집하지 않는다.

```sh
state=/var/lib/codename-node
codename-agent install --state-dir "$state" --config /etc/codename/node.json --prepare-only
codename-agent status --state-dir "$state"
codename-agent install --state-dir "$state" < /run/codename/enrollment-token
```

최초 명령에서 `--prepare-only`를 빼고 토큰을 표준 입력으로 주면 한 번에 등록한다.
준비 단계는 CP에 요청을 보내지 않는다. `ca.pem`, `install.json`, `session.json` 순서로
소유자 전용 파일을 저장하므로 이후에는 `--state-dir`만 지정해도 된다. 등록 명령은
표준 입력에서만 토큰을 읽는다. 토큰은 설정·실행 인자·환경 변수에 넣지 않는다.

에이전트는 기존 `node.key`가 있으면 읽고 없으면 Ed25519 키를 생성한다.
CSR과 별도의 X25519 봉인 키를 저장하고 CSR 지문을 출력한다. 접수되면 등록 ID를
표시하고 승인 결과를 기다린다. 다른 터미널에서 `status`를 실행할 수 있다.
같은 디렉터리에서 두 번째 `install`은 잠금을 얻지 못하고 종료한다.

## 3. 관리 호스트에서 지문 대조와 승인

발급 응답의 `ENROLLMENT_ID`와 노드의 등록 ID가 같은지 확인한다. 운영자가 신뢰하는
**노드 터미널**의 `codename-agent status --state-dir "$state" --json`에서 `fingerprint` 전체를 읽는다.
`sha256:`부터 소문자 16진수 64자 끝까지 `FINGERPRINT`에 지정한다. 관리 API 응답을 이 변수에
자동으로 복사하면 독립적으로 대조할 수 없다.

```sh
codename enrollment show --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" -o json
```

같은 조직의 사람 세션에서 `Pending` 상태, 서버 UUID, 만료 시각, 미해제 격리 사건이 없는지와
지문 전체를 대조한다. 하나라도 다르면 승인하지 않는다. 최초 등록만 다음 명령으로 승인한다.

```sh
codename enrollment approve --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" \
  --target-kind Server --target-id "$SERVER_ID" --fingerprint "$FINGERPRINT" -o json
```

CLI는 등록을 다시 조회해 검토한 대상과 지문을 확인하고 해당 조직·등록 ID·지문에 묶인 MFA 증명을
요청한다. 새 번호를 입력하면 조회한 세대와 지문으로 승인한다. 비대화식에서는 1단계와 같이
`--non-interactive --totp-stdin`으로 새 번호를 따로 공급한다. 격리 사건과 [인증서 만료 후 복귀](#인증서-만료-후-복귀)는 이 절차에서 제외한다.
직접 검토한 `--request-file`과 `--step-up-file` 경로도 유지되며 지문 옵션과 섞을 수 없다.

응답을 잃었으면 `enrollment show`로 확인한다. `Approved`이면 다시 승인하거나 토큰을 재사용하지 않는다.
노드가 `awaiting-result` 상태로 중단됐다면 [중단 후 판단](#중단-후-판단)에 따라 같은 키와 접수증으로 계속한다.

## 4. 실행과 재접속

세션을 맺은 뒤 시스템 시각이 급변하거나 장시간 누적된 오차 때문에 기준 시각을 신뢰할 수 없게 되면 에이전트가 새 작업을 멈추고 다시 연결한다. 새 연결에서 시간 검증을 마치고 임대를 받아야 실행을 재개한다. `clock-refresh`가 자주 보이면 시각 동기화를 확인한다. 실행 중이었던 변경은 작업 상태와 적용 결과부터 확인한다.

노드의 설치 명령이 성공하면 `agent.env`가 생긴다. 전용 계정의 새 셸에서 다음과 같이 실행한다.
해당 노드에서 생성한 파일만 읽는다. 환경 파일은 토큰이나 개인키를 담지 않는다.

```sh
state=/var/lib/codename-node
codename-agent status --state-dir "$state"
set -a
. "$state/agent.env"
set +a
exec codename-agent --gateway "$CODENAME_GATEWAY"
```

Docker 환경에는 `CODENAME_GATEWAY`, `STATE_DIRECTORY`, `CODENAME_AGENT_SESSION_CONFIG`,
`CODENAME_AGENT_RUNTIME_CONFIG_JSON`이 들어간다. 재시작해도 같은 상태 디렉터리와
`journal.db`를 사용한다. 운영 연결이 끊기면 기존 워크로드 세션이 다시 연결한다.
프로세스가 종료되면 같은 환경으로 다시 시작한다. 관리 호스트에서는
설치가 완료된 노드의 `status --json`에 나온 `agentId`를 `AGENT_ID`에 지정하고
`codename agent show --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" -o json`으로 CP의 관측 상태를 확인한다.

다른 관리 셸에서 다음과 같이 두 번째 서버의 연결과 [최신 자원 표본](fleet-observability.md)을 확인한다.

```sh
codename server list --org-id "$CODENAME_ORG" -o json
codename server show "$SERVER_ID" --org-id "$CODENAME_ORG" -o json \
  | jq '{server: .metadata.uid, phase: .status.phase, lastSeenAt: .status.lastSeenAt, metrics: .status.metrics}'
```

서버 UUID와 `Ready`를 확인한 뒤 `lastSeenAt`(하트비트 수신)과 `metrics.observedAt`(표본 수집)을 구분한다.
`cpuMillicores`, `memoryBytes`, `diskBytes` 중 일부나 표본 전체가 없으면 0으로 해석하지 않는다.
`server show`가 `Unknown`이거나 첫 CPU 값이 없으면 다음 하트비트 뒤에 다시 조회한다.
`agent show`는 승인된 신원에도 `Unknown`을 표시할 수 있다. 연결 상태는 서버의 `status.phase`로 판단한다.

systemd에서는 [EnvironmentFile 규칙](research/sources-node-install.md#자료-3)에
따라 `EnvironmentFile=/var/lib/codename-node/agent.env`와
`ExecStart=/usr/local/bin/codename-agent --gateway ${CODENAME_GATEWAY}`를 사용한다.
[기존 예시 유닛](../deploy/systemd/codename-agent.service)은 `DynamicUser=yes`와 다른 환경 파일
경로를 사용한다. 전용 사용자, 상태 경로와 쓰기 권한, Docker 소켓 접근 권한을 실제 설치에 맞춘다.
설치 명령은 OS 계정·패키지·서비스·클러스터를 만들거나 변경하지 않는다.

### 중단 후 판단

`status`는 로컬 파일을 읽어 판정한다. 실시간 CP 승인 여부나 워크로드 준비 여부는 확인하지 않는다.
성공하면 종료 코드 0, 인자·설정 오류나 등록 실패·중단이면 2다. 출력은 표준 오류로 보낸다.

자동화할 때는 `status --json`의 종료 코드가 0일 때만 출력된 JSON 객체 하나를 읽는다.
오류 메시지는 기존 텍스트 형식을 유지한다.

```sh
if result=$(codename-agent status --state-dir "$state" --json 2>&1); then
  printf '%s\n' "$result" | jq -r '.phase'
else
  printf '%s\n' "$result" >&2
  exit 2
fi
```

항상 `phase`, `role`, `targetId`를 제공한다. 결과를 기다리는 동안에는 `enrollmentId`,
`fingerprint`(`sha256:` 포함), `requestExpiresAt`을 추가한다. 등록 후에는 `agentId`,
`generation`, `certificateExpiresAt`을 제공하고 검증한 환경 파일이 있으면 `environment`에
절대 경로를 표시한다. 만료 시각은 UTC 기준 RFC 3339 형식이다.

| 로컬 상태 | 다음 동작 |
|---|---|
| `preparation-incomplete` | CA와 설치 설정을 저장한 뒤 세션을 쓰기 전에 중단됐다. `codename-agent install --state-dir "$state" --prepare-only`로 준비를 마친다. |
| `prepared` | 저장된 접수증이 없다. 토큰을 표준 입력으로 넣어 `install`을 실행한다. |
| `awaiting-result` | `codename-agent install --state-dir "$state" < /dev/null`로 같은 키와 접수증으로 결과를 조회한다. 이미 승인됐으면 인증서를 받는다. Docker가 중지돼도 조회할 수 있다. |
| `configuration-missing` | 등록이 완료됐지만 환경 파일이 없다. `codename-agent install --state-dir "$state" --prepare-only`로 `agent.env`를 다시 만든다. |
| `enrolled` | 인증서와 실행 설정이 있다. 재실행해도 토큰을 읽거나 등록을 요청하지 않는다. |
| `return-required` | 인증서가 만료됐다. `environment missing`이 표시되거나 JSON에 `environment`가 없으면 먼저 위와 같이 환경 파일을 복구한다. [인증서 만료 후 복귀](#인증서-만료-후-복귀)를 따른다. |

- 최초 준비 중 `ca.pem`만 저장됐다면 원래 `--config`를 다시 지정한다. 세션이 없는데 접수증,
  인증서, 저널 또는 복귀 기록이 남아 있으면 자동으로 세션을 만들지 않는다. 백업을 확인한다.
- `status`는 파일을 복구하지 않는다. `install --prepare-only`는 등록 결과를 조회하지 않고
  이미 등록된 노드에서만 누락된 환경 파일을 복구한다. 이 복구에는 토큰, Docker 연결, CP 접속이
  필요 없다. 일반 `install`로도 복구할 수 있다. 내용이나 권한이 다른 기존 파일은 덮어쓰지 않는다.
- 일시적인 연결 실패에는 등록 명령이 10초 간격으로 재시도한다. 결과 미확정이나 중단으로
  끝나도 기존 상태를 보존한다. CP가 거절·만료를 확정하면 접수증을 비우고 두 키는 유지한다.
  운영자가 새 토큰을 발급해 다시 진행할 수 있다.
- CP가 토큰을 소비한 직후 접수증 저장 전에 연결이 끊기면 로컬에 결과 조회용 challenge가
  없을 수 있다. 이때 `prepared`만으로 토큰의 미사용을 판단할 수 없다. 운영자가 등록 ID로
  CP 상태를 확인하고 기존 요청을 정리한 뒤 필요하면 새 토큰을 발급한다.
- 설치 입력을 바꾸거나 파일이 손상되면 기존 키·설정·인증서를 덮어쓰지 않는다.
  관리자 설정과 백업을 확인한다. 기존 `enroll`만으로 만든 별도 디렉터리는 자동 이전하지 않는다.
  `enrollment.json`과 복귀 후 `current.json`에는 봉인 개인키가 들어 있다. 저널을 포함한
  전체 상태를 같은 노드의 영속 저장소에 보호하고 다른 호스트에 복제해 동시에 실행하지 않는다.

## 인증서 만료 후 복귀

노드의 `status --json`이 `return-required`이면 새 토큰을 발급하지 않는다. 노드의
`agentId`와 `targetId`가 원래 기록한 `AGENT_ID`와 Docker 배치 대상 `TARGET_ID`인지
확인하고 같은 상태 디렉터리와 `agent.env`로 에이전트를 실행한다. 에이전트가 기존 키로
복귀를 요청하고 `$state/return-request.json`에 운영자가 대조할 정보를 쓴다.

신뢰하는 노드에서 **이 파일 하나만** 인증된 경로로 관리 호스트에 전달한다.
`RETURN_FILE`은 실행 계정 또는 root 소유인 `0600` 사본의 경로다. `pending.json`,
`current.json`, `enrollment.json`, `node.key`는 개인키를 포함할 수 있어 전송하지 않는다.
설치 관리자가 별도로 확인한 현재 신뢰 세대를 `TRUST_GENERATION`에 지정한다.

```sh
jq -e --arg agent "$AGENT_ID" --arg target "$TARGET_ID" \
  '.AgentID == $agent and .TargetID == $target' "$RETURN_FILE" || exit 1
jq '{EnrollmentGeneration, TrustGeneration, fingerprint: ("sha256:" + .CSRDigest)}' "$RETURN_FILE"
codename agent show --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" -o json
codename enrollment list --org-id "$CODENAME_ORG" -o json \
  | jq --arg server "$SERVER_ID" '{nextPageToken, requests: [.items[] | select(.phase == "Pending" and .targetRef.kind == "Server" and .targetRef.uid == $server)]}'
```

`nextPageToken`이 있으면 `--page-token`으로 다음 페이지도 확인한다. 서버와 새 CSR 지문
전체가 일치하는 유효한 요청이 정확히 하나일 때만 그 `uid`를 `RETURN_ID`에 지정한다.
이 값은 원래 에이전트 ID와 다르다. 미해제 격리 사건이 있거나 신원·세대가 다르면 중단한다.

```sh
codename enrollment approve --org-id "$CODENAME_ORG" --enrollment-id "$RETURN_ID" \
  --target-id "$SERVER_ID" --return-request-file "$RETURN_FILE" \
  --trust-generation "$TRUST_GENERATION" -o json
```

CLI가 사람 세션에서 기존 에이전트·등록 세대, 인증서 만료, 배치 대상과 서버 연결,
신뢰 세대 입력값과 노드 기록, 대기 요청의 지문과 격리 여부를 대조한 뒤 새 MFA를 요청한다.
CP가 기존 인증서·키 증명과 실제 신뢰 세대를 검증한다. `--fingerprint`와 섞지 않는다.
폐기된 신원은 복귀시킬 수 없다. 격리는 별도 사고 대응으로 조사하며 이 명령은 해제하지 않는다.

응답을 잃으면 `enrollment show --enrollment-id "$RETURN_ID"`로 결과를 확인한다.
`Approved` 후 노드가 인증서를 받을 때까지 같은 실행 설정을 유지한다. `agent show`에서 원래
에이전트 ID와 한 단계 오른 `metadata.generation`, 새 `status.certificateExpiresAt`을 보고
`server show`에서 `Ready`와 갱신된 자원 표본을 확인한다.

## Kubernetes 커넥터

`--node-config-file`은 Docker 워크로드 서버에만 사용한다. 커넥터는 새 작업 디렉터리를 만들고
노드 설정 옵션 없이 토큰만 발급한다. `CLUSTER_ID`는 등록된 클러스터의 UUID다.

```sh
umask 077
work=$(mktemp -d) || exit 1
codename token create --org-id "$CODENAME_ORG" --kind enrollment \
  --target-kind Cluster --target-id "$CLUSTER_ID" --roles cluster-connector --ttl 10m \
  --credential-file "$work/token" -o json > "$work/issued.json" || exit 1
ENROLLMENT_ID=$(jq -er '.metadata.uid' "$work/issued.json") || exit 1
```

승인할 때도 `--target-kind Cluster --target-id "$CLUSTER_ID"`로 지정한다.
`TargetID`에는 해당 클러스터의 배치 대상 UUID를 쓴다. 위 설치 JSON의 `Role`을
`cluster-connector`로 바꾸고 `DockerSocket`을 제거한 뒤 다음 `Kubernetes` 객체를 추가한다.
경로·라우팅 값은 [커넥터 차트](../deploy/helm/kubernetes/connector/templates/agent.yaml)의
`runtime.json`과 실제 마운트에 맞춘다.

```json
{
  "Kubernetes": {
    "serviceAccount": {
      "server": "https://kubernetes.default.svc",
      "caFile": "/kubernetes/ca.crt",
      "tokenFile": "/kubernetes/token"
    },
    "routing": {
      "Namespace": "workloads", "WorkloadServiceAccount": "codename-workload",
      "Profile": "gateway", "Class": "gateway-class", "Controller": "example.test/gateway",
      "gatewayName": "local", "gatewayNamespace": "workloads",
      "gatewayListener": "https", "listener": "https", "TLSSecret": "gateway-tls",
      "networkProbeImage": "docker.io/library/busybox@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec"
    }
  }
}
```

이 명령은 Gateway 프로필의 로컬 설정을 준비하고 `enrollmentFile`로 세션을 연결한다.
커넥터 실행 환경에는 `CODENAME_AGENT_SESSION_CONFIG`를 설정하지 않는다.
[Pod의 ServiceAccount 사용법](research/sources-node-install.md#자료-4)에 따라
API 서버 인증서와 일치하는 주소, 해당 클러스터의 CA와 토큰 파일 경로를 지정한다. 토큰 원문은
커넥터 안에 둔다. 설치 중에는 Kubernetes API를 호출하지 않는다. 서비스 계정 접근, RBAC,
라우팅과 네트워크 증거는 실행 중 커넥터가 확인한다. 이 명령은 기존 Helm 설치 흐름을 변경하지 않는다.

## 에이전트 폐기와 서버 해제

영구 해제는 되돌릴 수 없다. 계획한 퇴역이라면 먼저 배치와 경로를 이전하고 관리 대상 볼륨과
열린 등록 요청을 정리한다. 노드에서 기존 컨테이너·이미지·볼륨 목록을 기록한다. `SERVER_NAME`은
자산 목록에서 확인한 서버 이름이다. `SERVER_ID`, `AGENT_ID`와 조직도 다시 확인한다.
일시적으로 실행 설정만 지우려면 [로컬 설정 제거](#로컬-실행-설정-제거와-복구)를 따른다.

### 1. 에이전트 폐기 검토

조직 운영자의 사람 세션을 사용한다. 아래는 침해 정황이 없는 계획 퇴역 예시다.
`--server-id`로 대상 서버를 대조하고 현재 등록 세대와 계획 퇴역 사유를 적용한다. 키 유출이
의심되면 사고 대응 절차에서 `--compromised`를 추가해 인증서 폐기와
노출 가능성이 있는 자원의 범위를 별도로 검토한다. 사유에 기밀을 넣지 않는다.

```sh
umask 077
review=$(mktemp -d) || exit 1
codename secret list --org-id "$CODENAME_ORG" -o json > "$review/secrets-before.json" || exit 1
codename agent revoke --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" \
  --server-id "$SERVER_ID" --dry-run -o json > "$review/revoke.json" || exit 1
jq '{target: .spec.subjectRef, status}' "$review/revoke.json"
```

`spec.subjectRef.uid`와 `status.subjectName`이 모두 원래 에이전트 UUID인지 확인한다.
등록 세대·봉인 키·영향 범위·만료 시각을 검토하고 `Ready`인 계획에만 진행한다. 아래 명령은
검토한 digest를 큰따옴표째 전달한다. `--yes`만으로는 적용할 수 없다.

```sh
REVOKE_PLAN=$(jq -er '.metadata.uid' "$review/revoke.json") || exit 1
REVOKE_ETAG=$(jq -er '.status.digest | strings | @json' "$review/revoke.json") || exit 1
codename plan apply "$REVOKE_PLAN" --org "$CODENAME_ORG" --if-match "$REVOKE_ETAG" \
  --confirm "$AGENT_ID" --no-wait -o json || exit 1
codename agent show --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" -o json
```

작업의 `status.phase`가 `Succeeded`인지, 에이전트가 `Decommissioned`인지 확인한다.
온라인 연결이 60초 안에 차단되는지 확인하고 서비스 관리자의 자동 재시작을 중지한다.
노드의 `status`는 로컬 인증서와 설정을 보므로 한동안 `enrolled`로 표시될 수 있다.

### 2. 서버 해제 검토와 감사 대조

서버의 최신 세대로 계획을 다시 만든다. 같은 명령으로 폐기 전에도 차단 사유를 확인할 수 있다.

```sh
codename server remove "$SERVER_ID" --org-id "$CODENAME_ORG" --name "$SERVER_NAME" \
  --dry-run -o json > "$review/remove.json" || exit 1
jq '{target: .spec.subjectRef, status}' "$review/remove.json"
```

`assignments`, `retained-volumes`, `edge-routes`, `live-agent` 또는 `open-enrollment`가
남아 있으면 중단한다. 서버 UUID와 이름, 차이, 위험, `Ready` 상태를 확인한 뒤 적용한다.
각 계획에 새 MFA를 사용한다. 비대화식이면 각 `plan apply`에 `--non-interactive --totp-stdin`을
추가하고 별도 보호 입력에서 새 번호 한 줄을 공급한다.

```sh
REMOVE_PLAN=$(jq -er '.metadata.uid' "$review/remove.json") || exit 1
REMOVE_ETAG=$(jq -er '.status.digest | strings | @json' "$review/remove.json") || exit 1
codename plan apply "$REMOVE_PLAN" --org "$CODENAME_ORG" --if-match "$REMOVE_ETAG" \
  --confirm "$SERVER_NAME" --no-wait -o json || exit 1
codename server show "$SERVER_ID" --org-id "$CODENAME_ORG" -o json
codename audit list --org-id "$CODENAME_ORG" --action agent.revoke -o json
codename audit list --org-id "$CODENAME_ORG" --action applyChangePlan -o json \
  | jq --arg a "$REVOKE_PLAN" --arg b "$REMOVE_PLAN" \
      '{nextPageToken, applies: [.items[] | select(.planRef == $a or .planRef == $b)]}'
codename secret list --org-id "$CODENAME_ORG" -o json > "$review/secrets-after.json" || exit 1
cmp -s "$review/secrets-before.json" "$review/secrets-after.json"
```

서버가 `Decommissioned`인지, 두 `planRef`의 `result`가 `allowed`인지,
폐기 적용과 `agent.revoke`의 `requestId`가 같은지 대조한다. 위 예시는 시크릿 메타데이터가
한 페이지인 경우다. `agent.revoke`처럼 점이 있는 동작은 CLI가 가져온 페이지 안에서 대조한다.
`items`가 비어 있어도 `nextPageToken`이 있으면 같은 필터와 `--page-token`으로 다음 페이지를 확인한다.
`cmp -s`의 종료 코드 0은 두 파일이 같다는 뜻이다. 노드의 Docker 목록도 대조한다.

`--no-wait`의 종료 코드 0은 접수 성공이다. 응답을 잃었거나 완료되지 않았으면 `codename plan show "$REVOKE_PLAN" -o json`
또는 `codename plan show "$REMOVE_PLAN" -o json`의 `status.operationRef`로 `codename operation show`를
조회하고 실제 상태와 감사를 대조한다. 폐기는 완료됐지만 해제가 막혔으면 차단 사유를 정리하고
서버 해제만 새로 검토한다. 서버 해제로 로컬 키·저널·Docker 자원이 지워지지 않는다.

## 로컬 실행 설정 제거와 복구

서비스 관리자가 에이전트를 다시 시작하지 않도록 설정하고 실행 중인 에이전트를 중지한다. 설치 때 사용한 계정과 상태 디렉터리로 계획을 확인한다.

```sh
codename-agent uninstall --state-dir "$STATE_DIRECTORY"
codename-agent uninstall --state-dir "$STATE_DIRECTORY" --apply
codename-agent status --state-dir "$STATE_DIRECTORY" --json
```

`--apply`는 설치 기록에서 다시 생성한 내용과 일치하는 `agent.env`만 제거한다. 실행 중이거나 설치가 진행 중인 디렉터리, 운영자가 수정한 파일에서는 중단한다. 새 잠금을 쓰지 않는 구버전 에이전트는 반드시 먼저 중지한다.

서버 등록, 인증서, 키, 저널, 로그, Docker 컨테이너·이미지·볼륨 및 Kubernetes 리소스는 유지된다. 서비스 유닛과 바이너리도 유지한다. 인증서가 유효하다면 상태가 `configuration-missing`으로 바뀐다. 같은 노드에서 `codename-agent install --state-dir "$STATE_DIRECTORY" --prepare-only`로 실행 설정을 복구할 수 있다. 영구 퇴역은 [에이전트 폐기와 서버 해제](#에이전트-폐기와-서버-해제)를 따른다.
