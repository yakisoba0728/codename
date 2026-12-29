# Docker 노드에 첫 앱 배포하기

`hello`라는 HTTP 앱을 한 명의 운영자가 Bash에서 배포하는 예제입니다. 먼저 공개 도메인 없이
컨테이너를 실행하고, 필요하면 별도 에지로 HTTPS를 연결합니다. 서버, 그룹, 앱과 레지스트리는 이름으로 선택합니다.
HTTP 8080에서 응답하는 OCI 이미지와 [승인 서명](#앱-선언)을 게시할 CI를 준비하세요.

## Hello는 첫 실행 마법사로 배포하기

새 단일 Docker 노드와 공개 저장소에는 [빠른 시작의 마법사](quickstart.md#첫-실행-마법사로-hello-배포하기)를 사용할 수 있습니다.
아래 개별 명령과 같은 API, 계획 확인, 별도 승인 및 MFA를 거칩니다. `first-run`은 기존 사람 계정의 로컬 관리 프로필을 확인하며
`--yes`를 받지 않습니다. `first-run status`만 비대화형으로 조회할 수 있습니다.

```bash
codename first-run --context team --image "$IMAGE"
codename first-run status -o json
codename first-run hello --digest "$IMAGE_DIGEST"
```

마지막 명령 전에는 노드 `Ready`, [CI 서명](oci-approval.md)과 [공개 키 등록](oci-trust-install.md)을 확인합니다.
`--digest`를 빼면 `primary` 배치 그룹, `hello` 앱과 `/ready` 준비 상태 검사를 만드는 단계에서 멈춥니다.
기존 그룹의 멤버, 앱 선언 또는 저장소가 다르면 변경하지 않습니다. 다른 이름을 선택하려면 필요한 명령마다
`--server-name`, `--group-name`, `--registry-name`을 맞추세요.
이전 정상 리비전은 `codename first-run status`의 `rollbackRevision`을 대조한 뒤
`codename first-run hello --rollback-to "$V1_REVISION"`으로 지정합니다.

## 대상과 계획 확인

### 처음 설치한다면

[컨트롤 플레인 설치](control-plane-install.md#서명한-후보에서-시작하기)에 따라 신뢰한 설치기로
서명된 후보를 검증하세요. `--bundled --isolation evaluation`은 로컬 Docker에 전용 PostgreSQL 18.7을 준비합니다.
다른 호스트의 노드나 에지를 연결하려면 설치할 때부터 `--gateway-ip`로 설치 호스트의 사설 IPv4를 지정하세요.
[빠른 시작](quickstart.md)에 설치 명령과 준비물이 있습니다.

설치 호스트에서 [첫 관리자 등록](first-admin.md) 상태를 확인합니다.

```bash
sudo /usr/local/bin/codename setup --status -o json
```

`next=begin`일 때만 등록을 시작하세요.

```bash
sudo /usr/local/bin/codename setup --account owner
```

비밀번호와 인증 앱을 설정하고 `next=done`을 확인합니다. 복구 키 사본과 일회용 복구 코드를 오프라인에 보관하세요.
이후에는 OS 키링을 잠금 해제한 일반 사용자로 새 TOTP를 사용합니다. 이미 로그인했다면 `context show`부터 확인하세요.

```bash
codename auth login --local --context team --account owner
codename context show
codename auth status -o json
codename status -o json
codename org list
```

설치 호스트의 기본 관리 주소는 `https://127.0.0.1:7400`입니다. `--local`은 설치된 관리 CA를 사용합니다.
서버에서 키링을 쓸 수 없다면 [관리 PC에서 SSH로 로그인](first-admin.md#접속-프로필과-첫-로그인)하세요.
범위 저장에는 `CODENAME_TOKEN`을 쓰지 않는 사람 세션이 필요합니다. 충돌하는 `CODENAME_*` 환경 변수는 먼저 해제하세요.

### 계획 한 건씩 적용하기

아래의 **모든 `--dry-run` 명령은 서버에 계획만 만듭니다.** 매번 다음 절차를 마친 뒤 다음 명령을 실행하세요.

1. 기본 표 출력에서 관리 대상과 범위, 변경 사항, 위험, 만료 시각을 검토합니다. 출력 형식이 다르면 `-o table`을 붙이세요.
2. `Ready`인 계획의 출력 끝에 있는 `codename plan apply <계획 ID> --plan-digest <계획 다이제스트>`를 그대로 실행합니다.
   인자는 계획의 `metadata.uid`와 검토한 `status.digest`입니다. 다이제스트에 ETag용 큰따옴표를 더하지 않습니다.
   CLI가 계획을 다시 조회해 다이제스트를 확인합니다. 변경을 확인하고 필요하면 새 TOTP를 입력하세요.
3. 작업이 `Succeeded`로 끝나는지 봅니다. 대기 중 연결이 끊기면 출력된 `codename operation wait <작업 ID>`로 이어 봅니다.

`AwaitingApproval`이면 승인 뒤 같은 `codename plan show <계획 ID>`를 다시 실행합니다.
만료되거나 변경된 계획은 새로 만들고 다시 검토하세요. `Held`나 `PartiallyApplied`이면
[오류 안내](problems.md)와 `codename operation show <작업 ID>`에서 원인을 먼저 확인합니다.

### 작업 범위 선택

새 설치의 기본 조직은 `default`입니다. 프로젝트와 환경이 이미 있다면 아래 한 줄로 선택하고 노드 준비로 넘어가세요.

```bash
codename context set-scope --org-name default --project-name storefront --environment-name staging
```

처음이라면 조직부터 선택해 프로젝트를 만들고 계획을 적용합니다.

```bash
codename context set-scope --org-name default
codename project create --name storefront --dry-run
```

프로젝트를 선택하고 환경 생성 계획도 적용합니다.

```bash
codename context set-scope --project-name storefront
codename env create --name staging --dry-run
```

환경 생성이 성공하면 환경을 선택하고 저장된 범위를 확인합니다.

```bash
codename context set-scope --environment-name staging
codename context show
```

`set-scope`는 저장한 상위 범위를 다시 확인합니다. 상위 범위만 선택하면 기존 하위 선택은 지워집니다.
이후 명령은 선택한 컨텍스트를 사용합니다.

## 노드와 배치 그룹 준비

**HTTPS를 사용할 계획이면 등록 토큰을 처음 만들기 전에 [에지 설치](edge-install.md)를 따르세요.** 워크로드의 릴레이와 에지 주소를 함께 설정해야 합니다. 거기서 두 노드와 그룹을 만들었다면 아래에서 재등록하지 말고 범위와 멤버만 확인하세요.

[노드 설치](node-install.md)를 따라 `node-2`를 등록하고, 지문을 대조해 승인한 뒤 에이전트를 기동하세요.
서버 목록에서 `spec.roles`에 `workload`가 있고 연결 상태가 `Ready`인지 확인합니다.

```bash
codename server list -o json
codename placement-group list -o json
codename registry list -o json
```

현재 환경에 사용 권한이 있는 그룹이라면 멤버를 확인한 뒤 생성 단계를 건너뜁니다.
`placement-group set`으로 조직에 등록한 그룹에는 환경 사용 권한이 자동으로 생기지 않습니다.
새 그룹은 이 환경에서 `placement-group apply`로 만드세요. 같은 이름의 그룹이 이미 있다면 다른 이름을 정하고 이후 명령에도 같은 이름을 사용합니다.

```bash
codename placement-group apply --name primary --server-name node-2 --dry-run
```

- Docker 멤버는 `--server-name`을 반복하거나 `--server-id`를 반복해 최대 100개까지 지정합니다.
  두 방식과 Kubernetes용 `--cluster-id` 중 하나를 고릅니다. ID를 쓸 때는 서버의 `metadata.uid`를 사용합니다.
- 에지 전용 서버도 100개 한도에 포함되며 두 역할을 겸한 서버는 한 번만 셉니다. Docker 에지는 `--edge-server-name` 또는 `--edge-server-id` 중 하나를 지정합니다.
  이미 [에지를 등록](edge-install.md)했다면 위 명령에 `--edge-server-name edge-1`을 추가할 수 있습니다.
- CLI는 선택한 조직의 모든 서버 페이지에서 정확히 일치하는 이름과 역할을 확인합니다.
  이름이 없거나 모호하면 `server list`와 컨텍스트를 확인하세요. 고정 `--idempotency-key`로 재시도할 때는
  처음부터 같은 ID와 입력값을 사용합니다.

## 앱 선언

이미지가 없다면 [Hello 예제](examples/hello/README.md)로 두 버전을 만들어 배포와 복귀를 확인할 수 있습니다.
이 예제는 노드에서 가져올 수 있는 사전 빌드 OCI 이미지와 인증 없이 읽을 수 있는 HTTPS 저장소를 사용합니다.
컨테이너는 HTTP 8080에서 수신하고 `/`에 성공 응답을 보내야 합니다. 이미지 이름은
`registry.example.test/team/hello:v1`처럼 호스트와 저장소를 포함해 실제 값으로 입력하세요.
비공개 저장소에는 [가져오기용 비밀](secrets.md)을 준비하고 `registry set`에 `--pull-credential-id`로 비밀 버전 ID를 지정합니다.

```bash
read -r -p '레지스트리 호스트/저장소:태그 입력: ' IMAGE
codename registry set --name images --image "$IMAGE" --dry-run
```

저장소를 등록한 뒤 `codename registry list -o json`에서 `origin`과 `repository`를 대조하세요.
이미 등록했다면 생성 명령은 생략하고 이후 `images`를 해당 이름으로 바꿉니다.

**첫 리비전을 만들려면 OCI 승인 서명이 필요합니다.** [외부 CI의 OCI 서명 절차](oci-approval.md)를 따릅니다.
단일 호스트 설치에서는 [공개 키 등록 명령](oci-trust-install.md)으로 API와 worker에 같은 조직·레지스트리·세대의 키를 설정합니다.
직접 관리하는 서비스는 [역할별 설정](../deploy/systemd/README.md#외부-ci의-oci-digest-배포)을 따릅니다. CI에서 배포할
다이제스트와 플랫폼 정보에 서명하고 승인 산출물을 같은 저장소에 게시해야 합니다. `artifact submit`은 이 서명을 만들지 않습니다.

이제 같은 이미지로 새 앱을 만듭니다.

```bash
codename app create hello --image "$IMAGE" --group-name primary --port 8080 --health-path / --dry-run
```

계획에는 `web` 서비스, `http` 포트와 `default` 배치 하나가 생깁니다. 적용한 뒤 `codename app status hello -o json`에서
선언을 확인하세요. 실제 컨테이너는 다음 배포에서 시작합니다. 여러 서비스, 볼륨과 워커가 필요하면
[선언 예제](examples/README.md)를 참고하세요.

## 이미지 등록과 배포

이미지 푸시 결과나 레지스트리에서 매니페스트 다이제스트(`sha256:`와 소문자 16진수 64자리)를 확인합니다.
이미지 다이제스트는 아래 두 명령에서 같습니다. 각 계획을 적용할 때 쓰는 `--plan-digest`는 해당 계획 출력에서 가져오세요.

```bash
read -r -p '이미지 매니페스트 다이제스트(sha256: 포함): ' IMAGE_DIGEST
codename artifact submit hello --registry-name images --digest "$IMAGE_DIGEST" --dry-run
```

등록 계획을 적용합니다. 아티팩트 목록에서 다이제스트를 확인하고 배포 계획도 검토한 뒤 적용하세요.

```bash
codename artifact list -o json
codename app deploy hello --registry-name images --digest "$IMAGE_DIGEST" --dry-run
```

CLI가 선택한 환경에서 `hello`를 찾고 매번 현재 앱 세대를 조회합니다. 다음 버전은 같은 저장소에 올린 새
다이제스트에 대한 승인 산출물을 게시하고 이 두 단계를 반복합니다. GitHub 소스와 빌드 풀이 연결된 별도 앱에서는 `app deploy`에
`--source-sha`로 전체 커밋 SHA를, 필요하면 `--build-pool-id`로 승인된 풀을 지정합니다.
이미지 전용 `evaluation` 설치에서는 빌드를 요청할 수 없습니다.

## 확인과 복귀

```bash
codename app status hello -o json
codename release list hello -o json
codename revision list hello -o json
codename app logs hello --service web --limit 100 -o json
```

`web`의 `readyReplicas`가 1이고 릴리스의 `status.placements`에서 활성 리비전이 의도한 버전인지 확인하세요.
`codename app logs hello --service web --follow`로 추적하고 `Ctrl+C`로 끝냅니다.
Docker는 기본으로 앱·서비스별 표준 출력과 표준 오류를 4 MiB까지 수집합니다([앱 로그](workload-logs.md)).

두 번째 배포 후 이전 정상 리비전으로 돌아가려면 다음 계획을 검토하고 적용합니다.

```bash
codename release rollback hello --previous --dry-run
```

배치가 하나면 CLI가 대상을 자동으로 선택합니다. 여러 개라면 `app status`의 `status.placements`에서
원하는 `placementRef`를 확인하고 `--placement-id`로 한 개씩 지정하세요. 적용 후 상태, 릴리스와 실제 응답을
다시 확인합니다. 앱 복귀는 외부 데이터베이스의 내용을 되돌리지 않습니다.

## 선택 사항 — 도메인과 HTTPS

먼저 [Traefik 에지 등록](edge-install.md)을 별도로 마치세요. `workload` 에이전트만으로는 공개할 수 없습니다.
그룹에 에지가 이미 연결되어 있으면 라우트 생성으로 넘어갑니다. 나중에 추가할 때는
`codename placement-group list -o json`에서 `primary`의 현재 `metadata.generation`, 모든 멤버와 리전을 확인하세요.
다음은 멤버가 `node-2` 하나이고 리전이 없는 그룹을 갱신하는 예입니다. 기존 설정을 모두 포함해 계획을 적용합니다.

```bash
read -r -p 'primary의 현재 generation: ' GROUP_GENERATION
codename placement-group apply --name primary --base-generation "$GROUP_GENERATION" \
  --server-name node-2 --edge-server-name edge-1 --dry-run
```

앱 전용 호스트의 A/AAAA를 에지 공인 주소로 연결하고 TCP 80(HTTP-01)과 443(HTTPS)에 외부에서 접근할 수 있게 합니다.
호스트 이름에는 스킴이나 경로를 넣지 않습니다.

```bash
read -r -p '앱 호스트 이름(예: app.example.com): ' APP_HOST
codename route set --name hello-public --host "$APP_HOST" --app-name hello --group-name primary --dry-run
```

기본값은 `web`의 `http` 포트, 직접 에지 연결과 수동 DNS입니다. 첫 연결에서는 **적용 전에**
계획의 `status.ownershipChallenge`에 있는 `txtName`과 `txtValue`를 DNS에 추가하고 전파를 확인합니다.
계획이 만료되면 새 계획의 TXT 값을 다시 확인하세요. 검토한 계획을 적용한 뒤 다음을 실행합니다.

```bash
codename route list -o json
curl --fail --show-error "https://$APP_HOST/"
```

`status.phase`가 `Reconciled`이며 실제 앱이 응답하는지 확인하세요. 인증서 만료일과 마지막 탐침은
다음 관측 뒤에 표시될 수 있습니다. 자세한 진단은 [도메인과 HTTPS](domains.md#확인)를 보세요.
