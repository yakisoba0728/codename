# 워크로드 노드 설치와 재접속

`codename-agent install`은 Linux의 한 노드에서 초기 설정을 준비하고 기존 등록 수신기에
접속한다. 운영자가 지문을 확인하고 승인하면 에이전트가 인증서를 받아 같은 디렉터리에
실행용 `agent.env`를 생성한다. `codename-agent status`는 네트워크 연결 없이 로컬 상태를 읽는다.

## 준비

- [역할 배치](../deploy/roles/README.md)에 따라 등록 토큰 발급, signer, gateway를 구성하고
  서버와 Docker 배치 대상을 먼저 등록한다. `codename server add --dry-run --from-stdin`이
  서버와 Docker 배치 대상을 함께 만들고, `codename placement-group set --dry-run --from-stdin`이
  배치 그룹을 만든다. 요청 본문과 적용 절차는 [빠른 시작](quickstart.md#서버와-배치-그룹-만들기)을 따른다. 노드에서 등록용 HTTPS 원본(기본 7444)과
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

## 1. 관리 호스트에서 발급

[CLI 연결 설정](cli.md#연결-설정)을 마친 조직 운영자의 사람 세션으로 실행한다.
`SERVER_ID`는 서버의 `metadata.uid`다. 아래 명령은 동작별 MFA를 요청하고
토큰을 새 파일에 한 번 기록한다. 예제의 변수는 실제 환경 값으로 지정한다.

```sh
umask 077
work=$(mktemp -d)
codename server list -o json
codename target list -o json
codename token create --kind enrollment --target-kind Server --target-id "$SERVER_ID" \
  --roles workload --ttl 10m --credential-file "$work/token" -o json
```

발급 응답의 `metadata.uid`(등록 ID), `enrollmentURL`, `caFingerprint`, 만료 시각을 확인한다.
설치 JSON의 **TargetID는 대상 목록에서 `spec.serverRef`가 이 서버인 항목의 `metadata.uid`**다.
설치 ID, 조직 ID, 현재 신뢰 세대, 작업 서명 키 ID와 Ed25519 공개 키, 노드 CA 공개 PEM,
운영 gateway 주소는 신뢰하는 설치 관리 경로에서 받는다. CA 개인키와 서명 seed는 노드에 두지 않는다.
일회용 토큰은 보호된 경로로 해당 노드에만 전달하고 접수 후 양쪽의 임시 파일을 폐기한다.

## 2. 노드에서 준비하고 등록

예를 들어 `/etc/codename/node.json`을 아래 형식으로 준비한다. 예시 주소·UUID·키·지문을
실제 값으로 바꾼다. CA 지문은 DER 인증서의 SHA-256이며 `sha256:` 접두사를 생략해도 된다.
공개 키는 32바이트를 소문자 16진수로 쓴다. 역할과 Docker 소켓의 기본값은 아래와 같다.

```json
{
  "Role": "workload",
  "InstallationID": "00000000-0000-4000-8000-000000000001",
  "OrganizationID": "00000000-0000-4000-8000-00000000000a",
  "TargetID": "00000000-0000-4000-8000-0000000000a5",
  "TrustGeneration": 1,
  "SigningKeyID": "work-1",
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

`CODENAME_ORG`에는 발급한 조직 UUID를, `ENROLLMENT_ID`에는 발급 응답과 노드에
표시된 동일한 등록 ID를 지정한다. `Pending` 상태와 대상, 만료 시각을 확인하고
**노드 터미널에 표시된 지문 전체**를 별도로 대조한다. 불일치하면 승인하지 않는다.

```sh
codename enrollment show --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" -o json > "$work/pending.json"
cat "$work/pending.json"
```

초기 등록을 승인할 때는 확인한 지문을 `sha256:`부터 `FINGERPRINT`에 입력한다.
다음 예제는 Python 3으로 [기존 승인 digest](../internal/domain/trust/registration.go)와
요청 본문을 만든다. 격리 사건이나 만료 복귀에는 이 예제를 사용하지 않는다.
`auth reauth`의 TOTP 입력과 승인 모두 발급한 조직의 같은 사람 세션으로 진행한다.

```sh
set -e
python3 - "$work" "$CODENAME_ORG" "$ENROLLMENT_ID" "$FINGERPRINT" <<'PY'
import hashlib, json, pathlib, re, sys, uuid
directory, org, request, fp = sys.argv[1:]
root = pathlib.Path(directory)
item = json.loads((root / "pending.json").read_text())
if (item["uid"] != request or item["phase"] != "Pending" or item.get("identityQuarantine")
        or not re.fullmatch(r"sha256:[a-f0-9]{64}", fp) or item["fingerprint"] != fp):
    raise SystemExit("등록 ID, 상태, 격리 여부 또는 지문을 다시 확인하세요.")
payload = (b"codename/approveEnrollment/v1\x00" + uuid.UUID(request).bytes + uuid.UUID(org).bytes
           + bytes.fromhex(fp[7:]) + bytes(16))
intent = {"operation": "approveEnrollment", "orgRef": org, "targetRef": request,
          "requestDigest": "sha256:" + hashlib.sha256(payload).hexdigest()}
(root / "intent.json").write_text(json.dumps(intent))
(root / "approve.json").write_text(json.dumps({"fingerprint": fp, "baseGeneration": item["generation"]}))
PY
codename auth reauth --step-up "$work/intent.json" --proof-file "$work/proof"
codename enrollment approve --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" \
  --request-file "$work/approve.json" --step-up-file "$work/proof" -o json
```

## 4. 실행과 재접속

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
`codename agent show --agent-id "$AGENT_ID" -o json`으로 CP가 관측한 상태를 확인한다.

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
| `return-required` | 인증서가 만료됐다. `environment missing`이 표시되거나 JSON에 `environment`가 없으면 먼저 위와 같이 환경 파일을 복구한다. 같은 실행 설정으로 시작해 `return-request.json`의 지문과 관리 화면의 복귀 요청을 대조한다. |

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

## Kubernetes 커넥터

`--target-kind Cluster --target-id "$CLUSTER_ID" --roles cluster-connector`로 발급한다.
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

## 로컬 실행 설정 제거와 복구

서비스 관리자가 에이전트를 다시 시작하지 않도록 설정하고 실행 중인 에이전트를 중지한다. 설치 때 사용한 계정과 상태 디렉터리로 계획을 확인한다.

```sh
codename-agent uninstall --state-dir "$STATE_DIRECTORY"
codename-agent uninstall --state-dir "$STATE_DIRECTORY" --apply
codename-agent status --state-dir "$STATE_DIRECTORY" --json
```

`--apply`는 설치 기록에서 다시 생성한 내용과 일치하는 `agent.env`만 제거한다. 실행 중이거나 설치가 진행 중인 디렉터리, 운영자가 수정한 파일에서는 중단한다. 새 잠금을 쓰지 않는 구버전 에이전트는 반드시 먼저 중지한다.

서버 등록, 인증서, 키, 저널, 로그, Docker 컨테이너·이미지·볼륨 및 Kubernetes 리소스는 유지된다. 서비스 유닛과 바이너리도 유지한다. 인증서가 유효하다면 상태가 `configuration-missing`으로 바뀐다. 같은 노드에서 `codename-agent install --state-dir "$STATE_DIRECTORY" --prepare-only`로 실행 설정을 복구할 수 있다. 영구 폐기는 CP에서 배치 이전과 등록 해제를 별도로 진행한다.
