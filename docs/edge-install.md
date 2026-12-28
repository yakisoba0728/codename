# Docker 앱을 위한 HTTPS 에지 설치

이 절차는 운영자가 준비한 Traefik과 사설망을 사용한다. 에지 에이전트는 승인된 라우트를 Traefik 파일 공급자에 반영하고, 워크로드 에이전트는 Docker 앱 앞에 전용 릴레이를 띄운다. 두 노드의 등록 설정은 관리 호스트의 `codename token create`가 생성한다. Traefik 설치, DNS 변경과 인증서 계정 관리는 운영자가 담당한다.

## 주소와 역할 결정

아래 예의 IP와 포트 범위는 실제 호스트 설정에 맞게 바꾼다. 두 노드는 별도 서버 ID, 등록 토큰, 영속 상태 디렉터리를 사용한다.

| 예시 | 쓰임 |
| --- | --- |
| `10.0.0.11` | 워크로드 서버 `node-2`의 사설 IPv4. 서버 등록 시 지정한 사설 주소와 `--uplink-address`에 같은 값을 쓴다. |
| `10.0.0.12` | 에지 서버 `edge-1`에서 워크로드에 연결할 때 보이는 출발지 IPv4. 주소 변환을 사용한다면 워크로드 쪽에서 관측하는 주소를 쓴다. |
| `32768-60999` | 예시 워크로드의 Docker 동적 게시 포트 범위. 에지의 `--edge-peer`에는 실제 게시 범위만 지정한다. 앱의 컨테이너 포트와 다르다. |
| `127.0.0.1:443` | 에지 에이전트가 같은 호스트의 HTTPS 라우트 동작을 확인하는 로컬 주소 |
| `127.0.0.1:8080` | Traefik 관리 API. 로컬에서만 접근할 수 있게 구성한다. |

[CP 설치](control-plane-install.md) 시 `--gateway-ip`를 지정해 노드가 게이트웨이의 7444와 7443에 접속할 수 있도록 한다. 두 노드 사이의 사설 경로를 확인한다. DNS의 공개 주소는 에지 호스트를 가리키며 외부 HTTP-01 요청과 HTTPS 트래픽은 각각 80, 443 포트에서 받는다.

## Traefik 준비

- 에지 전용 실행 계정에 라우트 루트 `/var/lib/codename-routes`를 준비한다. 실제 디렉터리를 사용하고 다른 사용자에게 쓰기 권한을 주지 않는다. 에이전트 상태 `/var/lib/codename-edge`와 라우트 루트는 서로의 하위 경로가 될 수 없다.
- 에이전트가 `--prepare-only` 중에 만드는 `/var/lib/codename-routes/dynamic`을 Traefik 파일 공급자가 감시하도록 설정한다. Traefik이 컨테이너에서 실행되면 이 디렉터리가 읽히도록 마운트한다. 에이전트의 인증서와 개인키가 있는 상태 디렉터리는 마운트하지 않는다.
- HTTPS 진입점 이름 `websecure`와 HTTP-01을 사용하는 ACME 리졸버 이름 `public`을 예로 든다. 실제 구성의 이름을 아래 명령에 지정한다. 에지 에이전트가 관리 API와 HTTPS에 모두 루프백으로 접근할 수 있어야 한다. 컨테이너 네트워크를 분리했다면 두 리스너의 호스트 쪽 주소를 지정한다.
- `--edge-reserved-host`로 이 에지가 앱에 할당해서는 안 되는 호스트 이름을 추가할 수 있다. 여러 개면 반복한다.

## 관리 호스트에서 두 노드 준비

[첫 관리자 로그인](first-admin.md#접속-프로필과-첫-로그인)을 마친 뒤 대상 조직과 현재 설치 UUID, 신뢰 세대를 확인한다. `INSTALLATION_ID`와 `TRUST_GENERATION`은 [노드 설치](node-install.md#1-관리-호스트에서-발급)의 값을 사용한다. 아래 생성 명령은 새 서버에만 사용한다. 이미 조직·프로젝트·환경을 선택했다면 `context set-scope --org-name default`는 건너뛴다.

```sh
codename context set-scope --org-name default
codename server add --name node-2 --roles workload --private-address 10.0.0.11 --dry-run
```

위 계획을 [검토하고 적용](cli.md#계획-검토와-적용)한 후 에지 서버 계획도 따로 적용한다.

```sh
codename server add --name edge-1 --roles edge --private-address 10.0.0.12 --dry-run
```

`codename server list -o json`에서 각 서버의 `metadata.uid`를 확인해 `SERVER_ID`와 `EDGE_SERVER_ID`에 지정한다. 두 경우 모두 서버 UUID를 쓴다. CLI가 해당 서버에 연결된 Docker 대상 UUID를 찾아 설정에 기록한다. 배치 그룹을 만들 때는 서버 이름을 사용할 수 있다.

```sh
umask 077
work=$(mktemp -d) || exit 1
sudo cat /etc/codename/work.pub > "$work/work.pub" || exit 1
relay='docker.io/library/busybox@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec'
```

릴레이는 [시험에 고정한 이미지](../tools/versions.lock)의 예다. 대상 플랫폼에 준비한 이미지의 태그 없는 `저장소@sha256:다이제스트`를 사용한다. 첫 작업 서명 키를 교체했다면 현재 공개 키 파일과 `--signing-key-id`를 사용한다.

### 워크로드 등록 설정

첫 워크로드를 등록할 때 [기본 발급 명령](node-install.md#1-관리-호스트에서-발급)에 아래의 릴레이 옵션을 포함한다. 기존 서버에 이미 등록을 완료한 경우에는 이 명령으로 기존 설치를 덮어쓸 수 없다.

```sh
codename token create --kind enrollment --target-id "$SERVER_ID" --roles workload \
  --ttl 10m --credential-file "$work/workload.token" --node-config-file "$work/workload.json" \
  --installation-id "$INSTALLATION_ID" --trust-generation "$TRUST_GENERATION" \
  --signing-public-key-file "$work/work.pub" \
  --uplink-address 10.0.0.11 --uplink-peer 10.0.0.12 --uplink-image "$relay" \
  -o json > "$work/workload-issued.json" || exit 1
```

설정과 일회용 토큰을 워크로드 서버에만 전달한다. [등록과 승인](node-install.md#2-노드에서-준비하고-등록)을 마치고 실행한다. 허용하는 에지가 여러 대면 `--uplink-peer`를 반복한다. 잘못된 주소, 중복 주소, 태그만 있는 릴레이 이미지는 거절된다.

### 에지 등록 설정

에지 서버에서 준비가 끝났을 때 새 토큰을 발급한다. 워크로드에 사용한 토큰과 파일을 재사용하지 않는다.

```sh
codename token create --kind enrollment --target-id "$EDGE_SERVER_ID" --roles edge \
  --ttl 10m --credential-file "$work/edge.token" --node-config-file "$work/edge.json" \
  --installation-id "$INSTALLATION_ID" --trust-generation "$TRUST_GENERATION" \
  --signing-public-key-file "$work/work.pub" \
  --edge-directory /var/lib/codename-routes --edge-listener 127.0.0.1:443 \
  --edge-api 127.0.0.1:8080 --edge-entry-point websecure --edge-acme-resolver public \
  --edge-peer 10.0.0.11:32768-60999 -o json > "$work/edge-issued.json" || exit 1
```

`--edge-peer`는 사설 IP와 단일 포트 또는 포트 범위를 받는다. 워크로드가 여러 대면 반복한다. 이 설치 경로는 기존 Traefik의 HTTPS 진입점을 사용한다. 에지에 Docker 소켓이나 워크로드 로그 설정은 필요하지 않다.

## 에지에서 설치하고 시작하기

노드 CA 공개 인증서를 `/etc/codename/node-ca.pem`에, 생성된 설정을 `/etc/codename/edge.json`에 둔다. 일회용 토큰은 에지 계정 전용 임시 파일로 전달한다. 노드의 실제 상태 디렉터리와 상위 디렉터리 권한은 [설치 준비](node-install.md#준비)를 따르며 전용 계정으로 실행한다.

```sh
state=/var/lib/codename-edge
codename-agent install --state-dir "$state" --config /etc/codename/edge.json --prepare-only
codename-agent status --state-dir "$state"
codename-agent install --state-dir "$state" < /run/codename/edge.token
```

`prepared`가 된 뒤 등록 명령이 출력한 지문 전체를 관리 호스트에서 독립적으로 대조한다. 이번에는 `edge-issued.json`의 등록 ID와 에지 서버 UUID를 사용한다.

```sh
codename enrollment show --enrollment-id "$ENROLLMENT_ID" -o json
codename enrollment approve --enrollment-id "$ENROLLMENT_ID" \
  --target-kind Server --target-id "$EDGE_SERVER_ID" --fingerprint "$FINGERPRINT"
```

등록이 끝나면 양쪽에 남은 일회용 토큰 파일을 폐기한다. 에지에서 `enrolled`를 확인하고 Traefik과 에이전트를 실행한다.

```sh
codename-agent status --state-dir "$state"
set -a
. "$state/agent.env"
set +a
exec codename-agent --gateway "$CODENAME_GATEWAY"
```

재시작 시 같은 상태 디렉터리와 `agent.env`를 사용한다. 설치 직후 환경 파일만 누락된 경우 `codename-agent install --state-dir "$state"`로 로컬 상태에서 복구할 수 있다. 다른 에이전트의 세션 환경 변수는 제거한 새 셸에서 실행한다.

## 앱 공개와 확인

두 서버가 연결되면 관리 호스트에서 대상 환경을 먼저 선택한다. 조직만 선택하면 이전에 저장했던 프로젝트와 환경은 지워진다. [빠른 시작](quickstart.md)에서 프로젝트와 환경을 만든 뒤 실제 이름을 사용한다.

```sh
codename context set-scope --org-name default --project-name storefront --environment-name staging
codename placement-group list -o json
```

선택한 환경에서 사용할 수 있는 그룹이 이미 있으면 현재 서버 목록과 에지를 확인한다. 기존 그룹에 에지를 추가하려면 [그룹 변경 절차](first-deployment.md#선택-사항--도메인과-https)를 따른다. 새 그룹은 아래 계획을 검토하고 적용한다. 조직에만 등록된 그룹과 이름이 겹치면 다른 이름을 정해 이후 명령에도 사용한다.

```sh
codename placement-group apply --name primary --server-name node-2 \
  --edge-server-name edge-1 --dry-run
```

[첫 앱 배포](first-deployment.md)에서 그룹 이름으로 `primary`를 사용한다. 배포 후 [도메인 연결](domains.md)에 따라 실제 도메인으로 라우트 계획을 만들고 소유권 TXT를 등록한 뒤 적용한다.

```sh
codename route set --name hello --app-name hello --group-name primary --host "$HOST" --dry-run
```

`codename route show "$ROUTE_ID" -o json`에서 현재 세대의 조정 상태와 마지막 탐침, 인증서 만료일을 확인한다. 외부에서 `curl -fsS "https://$HOST/"`로 앱 응답을 확인한다. 응답이 없다면 Traefik이 감시하는 경로, 두 로컬 포트, 리졸버 이름, 양쪽의 사설 주소와 실제 게시 포트부터 대조한다.
