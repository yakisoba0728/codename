# 빠른 시작

서명된 설치 후보로 컨트롤 플레인을 설치하고 Docker 노드에서 `hello` 앱을 실행합니다.
앱이 정상 동작하는지 확인한 뒤, 원할 때만 [도메인과 HTTPS](#7-도메인과-https)를 연결합니다.
이 예제는 [알파 평가용](README.md#지원-범위와-로드맵)입니다. 명령은 Bash에서 한 단계씩 실행하세요.
시작 전에 HTTP 8080에서 응답하는 OCI 이미지와 [이미지 승인 서명](#6-첫-앱-배포)을 게시할 CI를 준비하세요.
배포할 이미지가 없다면 [Hello 예제의 두 버전](examples/hello/README.md)으로 시작할 수 있습니다.

## 1. 컨트롤 플레인 설치

- 전용 Ubuntu 24.04 LTS amd64 호스트에 systemd, Python 3.12, iproute2, Docker Engine과 CLI를 준비합니다.
  `--bundled`를 쓰면 설치기가 로컬 Docker에 전용 PostgreSQL 18.7을 준비합니다.
- [서명한 후보 설치 준비](control-plane-install.md#서명한-후보에서-시작하기)에 따라
  `/root/candidate`와 고정 버전의 cosign을 준비하세요. `/root/install.py`, 예상 소스 커밋과 공개 키는
  패키지와 별도로 신뢰할 수 있는 경로에서 받습니다. 검증 전에는 패키지 안의 파일을 실행하지 마세요.
- 이 예제는 다른 호스트의 노드를 연결합니다. `GATEWAY_IP`를 **설치 호스트에 할당된 사설 IPv4**로 바꾸세요.
  노드는 이 주소의 TCP 7444와 7443에 접근해야 합니다. 같은 호스트에서만 평가하면 `--gateway-ip`를 생략할 수 있습니다.

```bash
read -r -p '별도로 확인한 소스 커밋 SHA 40자리: ' SHA
GATEWAY_IP=10.0.0.5
sudo /usr/bin/python3 -I /root/install.py --bundle /root/candidate \
  --source "$SHA" --local-key /root/candidate-trust.pub \
  --bundled --isolation evaluation --gateway-ip "$GATEWAY_IP" --apply
```

`--local-key`는 로컬 시험 후보용입니다. 공식 RC는 이 옵션과 키 경로를 `--version`과 별도로 확인한
RC 버전으로 교체하세요. 설치 계획을 확인한 뒤 `install`을 입력합니다. `--apply`를 빼면 점검과 계획에서 멈춥니다.
완료 시 표시되는 설치 UUID는 노드 등록용으로 기록하세요. 중단됐다면 원래 패키지와 같은 옵션으로 재실행합니다.

## 2. 첫 관리자 등록

설치 호스트에서 설정 토큰의 유효 시간(10분) 안에 시작하세요.

```bash
sudo /usr/local/bin/codename setup --status -o json
```

`next`가 `begin`일 때만 첫 관리자 등록을 시작합니다.

```bash
sudo /usr/local/bin/codename setup --account owner
```

비밀번호를 두 번 입력하고 안내된 임시 파일을 신뢰하는 인증 앱 등록 도구로 읽어 TOTP를 설정하세요.
등록 URI는 화면이나 셸 기록에 남기지 않습니다. 6자리 번호를 입력한 뒤 `phase=Ready`, `next=done`을 확인합니다.
`recoveryKitFile`과 `recoveryCodesFile`은 호스트 밖의 안전한 오프라인 위치에 보관하세요.
등록 재개와 토큰 갱신은 [첫 관리자 등록](first-admin.md#도중에-끊겼을-때)을 따르세요.

## 3. 로그인과 기본 조직 선택

이제 설치 호스트에서 OS 키링을 잠금 해제한 **일반 사용자**로 실행합니다. 기존 `CODENAME_TOKEN`,
서버·CA·범위 환경 변수의 영향을 받지 않는 셸에서 새 TOTP로 로그인하세요.
`--local`은 `https://127.0.0.1:7400`과 설치된 관리 CA를 사용합니다.
키링이 없는 서버는 [관리 PC에서 SSH로 로그인](first-admin.md#접속-프로필과-첫-로그인)하세요.

```bash
codename auth login --local --context team --account owner
codename auth status -o json
codename status -o json
codename org list
codename context set-scope --org-name default
```

`mfaVerified`가 `true`, `accessProfile`이 `local`, `publicExposure`가 `false`인지 확인합니다.
새 설치의 기본 조직은 `default`입니다. `context set-scope`는 로그인한 컨텍스트에 확인된 ID를 저장합니다.

## 4. 프로젝트와 환경 만들기

**아래에서 `--dry-run`을 실행할 때마다 멈추고 해당 계획을 적용한 뒤 다음 단계로 넘어가세요.**
기본 표 출력에서 범위, 대상, 변경 사항, 위험과 만료 시각을 확인합니다. `Ready`이면 출력 마지막의
`codename plan apply <계획 ID> --plan-digest <검토한 계획 다이제스트>` 한 줄을 그대로 실행합니다.
계획 ID나 다이제스트를 따로 옮겨 적을 필요가 없습니다. 확인 요청에 답하고 필요하면 새 TOTP를 입력하세요.

- `AwaitingApproval`이면 [다른 사람의 승인](automation.md#승인이-필요한-자동화)을 받은 뒤 같은 계획을 다시 검토합니다. `codename approval show`에 표시된 `--approval-ref`를 포함해 적용합니다.
- 적용은 기본으로 작업을 기다립니다. 연결이 끊기면 출력된 `codename operation wait <작업 ID>`로 이어 봅니다.
  `Succeeded`를 확인하기 전에 같은 변경을 다시 요청하지 마세요.

먼저 프로젝트 생성 계획을 만들고 적용합니다.

```bash
codename project create --name storefront --dry-run
```

프로젝트를 선택한 뒤 환경 생성 계획을 만들고 적용합니다.

```bash
codename context set-scope --project-name storefront
codename env create --name staging --dry-run
```

환경 생성 작업이 `Succeeded`로 끝나면 해당 환경을 선택하고 저장된 범위를 확인합니다.

```bash
codename context set-scope --environment-name staging
codename context show
```

이미 두 리소스가 있다면 생성 단계를 건너뛰고 `codename context set-scope --org-name default --project-name storefront --environment-name staging`으로 한 번에 선택하세요.
상위 범위만 다시 선택하면 생략한 하위 범위는 지워집니다.

## 5. Docker 노드 준비

### 서버와 배치 그룹 만들기

**외부 HTTPS를 쓰려면 첫 등록 토큰을 만들기 전에 [에지 설치](edge-install.md)로 이동하세요.** 워크로드 노드의 릴레이와 허용할 에지 IP를 처음부터 설정합니다. 에지 설치에서 두 노드와 `primary` 그룹을 만들었다면 이 절의 생성 명령은 건너뛰고 `codename context show`로 `storefront`와 `staging`을 확인한 뒤 6단계로 진행하세요. 공개하지 않을 때는 아래 워크로드만 등록하면 됩니다.

[노드 설치](node-install.md)에 따라 Linux Docker 노드(Engine API 1.57 이상)를 `node-2`라는 이름으로
등록하고 지문 대조, 승인, 에이전트 기동을 마치세요. 실제 서버 이름이 다르면 아래 명령에도 그 이름을 사용합니다.

```bash
codename server list -o json
```

`node-2`가 `workload` 역할이고 연결 상태가 `Ready`이면 선택한 환경에서 그룹 계획을 만들고 적용합니다.
`placement-group apply`로 새 그룹을 만들면 해당 환경에 사용 권한이 생깁니다. 조직에만 등록된 그룹과 이름이 겹치면 새 이름을 정해 이후 명령에도 사용하세요.

```bash
codename placement-group apply --name primary --server-name node-2 --dry-run
```

여러 노드를 포함하면 `--server-name node-2 --server-name node-3`처럼 반복합니다.
이미 [Traefik 에지 등록](edge-install.md)을 마쳤다면 그룹을 만들 때 `--edge-server-name edge-1`을 추가할 수 있습니다.

## 6. 첫 앱 배포

노드에서 가져올 수 있고 컨테이너의 HTTP 8080에서 `/` 요청에 성공하는 이미지를 준비하세요.
예시 `registry.example.test/team/hello:v1`을 실제 전체 이미지 이름으로 바꿉니다.
아래 예제는 인증 없이 읽을 수 있는 저장소를 사용합니다.

```bash
read -r -p '레지스트리 호스트/저장소:태그 입력: ' IMAGE
codename registry set --name images --image "$IMAGE" --dry-run
```

저장소 등록을 적용한 뒤 `codename registry list -o json`에서 원본과 저장소를 대조합니다.
이미 등록했다면 생성 명령은 건너뛰고 이후 `--registry-name`에 기존 이름을 사용하세요.

**첫 이미지 배포 전에는 OCI 승인 설정도 필요합니다.** [외부 CI의 OCI 서명 절차](oci-approval.md)에 따라
API와 worker에 해당 조직·레지스트리·세대의 신뢰 공개 키를 설정하세요. CI에서 이미지 다이제스트와 플랫폼 정보에
서명하고 승인 산출물을 같은 저장소에 게시합니다. 처음에는 [공개 키 등록 명령](oci-trust-install.md)을 사용합니다. `artifact submit`은 승인 서명을 만들지 않습니다.

이제 같은 이미지로 앱을 만듭니다.

```bash
codename app create hello --image "$IMAGE" --group-name primary --port 8080 --health-path / --dry-run
```

앱 생성 계획을 적용합니다. 이어서 이미지 푸시 결과에서 해당 매니페스트의 `sha256:`와 소문자 16진수
64자리를 함께 가져옵니다. 이 값은 계획마다 달라지는 `--plan-digest`와 용도가 다릅니다.

```bash
read -r -p '이미지 매니페스트 다이제스트(sha256: 포함): ' IMAGE_DIGEST
codename artifact submit hello --registry-name images --digest "$IMAGE_DIGEST" --dry-run
```

이미지 등록 계획을 적용하고 `artifact list`에서 같은 다이제스트를 확인한 뒤 배포 계획을 만들고 적용합니다.

```bash
codename artifact list -o json
codename app deploy hello --registry-name images --digest "$IMAGE_DIGEST" --dry-run
```

배포 작업이 완료되면 앱과 릴리스 상태, 최근 로그를 확인하세요.

```bash
codename app status hello -o json
codename release list hello -o json
codename app logs hello --service web --limit 100 -o json
```

`web`의 준비된 복제본 수(`readyReplicas`)가 1이고 릴리스가 의도한 리비전을 실행하는지 확인하세요.
여기까지는 공개 도메인이 필요 없습니다. [첫 앱 배포](first-deployment.md)에 각 단계의 확인 방법이 있습니다.

## 7. 도메인과 HTTPS

**공개 전에 별도 [Traefik 에지 등록](edge-install.md)을 완료하세요.** 워크로드 등록만으로는 HTTPS를 제공할 수 없습니다.
워크로드에 릴레이가 설정돼 있고 그룹에 에지를 이미 지정했다면 아래 변경은 건너뜁니다. 나중에 추가할 때는 `codename placement-group list -o json`에서
`primary`의 `metadata.generation`과 현재 구성을 확인하세요. 이 예제는 멤버가 `node-2` 하나인 그룹입니다.
기존 멤버와 리전도 모두 포함해 변경 계획을 검토하고 적용합니다.

```bash
read -r -p 'primary의 현재 generation: ' GROUP_GENERATION
codename placement-group apply --name primary --base-generation "$GROUP_GENERATION" \
  --server-name node-2 --edge-server-name edge-1 --dry-run
```

관리 주소와 다른 앱 호스트 이름을 고르고 A/AAAA 레코드를 에지의 공인 주소로 연결합니다.
인터넷에서 에지의 TCP 80(HTTP-01)과 443(HTTPS)에 접근할 수 있어야 합니다.

```bash
read -r -p '앱 호스트 이름(예: app.example.com): ' APP_HOST
codename route set --name hello-public --host "$APP_HOST" --app-name hello --group-name primary --dry-run
```

기본 경로는 `web` 서비스의 `http` 포트와 수동 DNS입니다. **적용 전에** 계획에 표시된 TXT 이름과 값을
DNS에 등록하고 전파를 확인하세요. 그 뒤 검토한 계획을 적용합니다. 계획이 만료됐다면 새 계획과 TXT 값을 확인합니다.

```bash
codename route list -o json
curl --fail --show-error "https://$APP_HOST/"
```

라우트의 `status.phase`가 `Reconciled`이고 실제 앱이 응답하는지 확인합니다.
인증서 만료일은 다음 탐침 뒤에 표시될 수 있습니다. 자세한 절차는 [도메인과 HTTPS](domains.md)를 보세요.

## 8. 로그와 복귀

```bash
codename app logs hello --service web --follow
```

`Ctrl+C`로 추적을 끝냅니다. Docker는 기본으로 표준 출력과 표준 오류를 수집합니다([로그 설정](workload-logs.md)).
승인된 새 다이제스트로 6단계의 이미지 등록과 배포를 반복한 뒤 이전 정상 버전으로 돌아가려면 다음 계획을 검토하고 적용하세요.

```bash
codename release rollback hello --previous --dry-run
```

`codename app status hello`와 `codename release list hello`로 다시 확인합니다.
복귀는 외부 데이터베이스를 되돌리지 않습니다. [복귀 대상 확인](first-deployment.md#확인과-복귀),
[오류별 조치](problems.md), [백업과 복구](recovery.md), [업그레이드](upgrade.md)도 참고하세요.
