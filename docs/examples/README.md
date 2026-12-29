# 예제 앱 선언

현재 선언 형식(`codename spec`)의 시작용 예제 모음입니다. 각 파일은 `documents`가 있는 JSON 객체입니다. `go test ./internal/cp/rest/`가 이 디렉터리의 `*.json`을 실제 검증기와 요청 계약에 통과시켜 형식이 어긋나면 CI가 실패합니다. 새 예제는 파일만 추가하면 같은 시험에 자동으로 들어갑니다.

일반 예제의 자리 표시자는 아래 표에 따라 환경의 실제 값으로 바꾸어 사용합니다. [PostgreSQL과 Compose](../data-workloads.md)는 별도 CLI로 일반 앱 선언을 만듭니다.

## 개발용 템플릿 출력

[PostgreSQL](template-postgresql.json) · [Uptime Kuma](template-uptime-kuma.json) · [Umami](template-umami.json)는 `template render main`이 만든 독립적인 신규 생성 예시입니다. 각 파일에 `baseGenerations`가 있으며 모두 같은 앱 이름을 사용합니다. 아래 일반 예제 표와 다른 가상 ID를 사용하므로 그대로 적용하지 마세요. [개발용 앱 템플릿](../app-templates.md) 절차를 따라 실제 ID로 다시 렌더링하고 계획을 검토하세요. 출력 JSON에는 템플릿 서명이나 노드 검증 결과가 들어 있지 않습니다.

HTTP 8080에서 실행할 이미지도 필요하다면 [Hello 예제](hello/README.md)의 두 버전으로 첫 배포와 롤백을 확인할 수 있습니다.

## 예제 목록

| 파일 | 보여 주는 것 | 선행 조건 |
|---|---|---|
| [`application.json`](application.json) | 가장 작은 앱 한 개. [첫 배포 안내](../first-deployment.md)의 출발점 | 없음 |
| [`static-site.json`](static-site.json) | nginx-unprivileged 같은 정적 사이트. 8080 수신, 준비·생존 점검, 자원 요청과 한도, 복제 2개 | 없음 |
| [`http-echo.json`](http-echo.json) | `traefik/whoami` 같은 HTTP 에코. 헬스 경로 `/health` 점검으로 배포 확인과 라우팅 시험에 씀 | 없음 |
| [`uptime-kuma.json`](uptime-kuma.json) | 볼륨이 필요한 단일 컨테이너(Uptime Kuma). `stateful` 서비스, 볼륨 마운트, 서버 고정 | [`uptime-kuma-volume.json`](uptime-kuma-volume.json)을 먼저 적용 |
| [`git-dockerfile.json`](git-dockerfile.json) | Git 소스를 Dockerfile로 빌드하는 앱 | 소스 연결과 레지스트리 등록 |
| [`worker.json`](worker.json) | 포트와 라우트가 없는 백그라운드 워커. `singleton`, 평문 환경 변수 | 없음 |
| [`secret-env.json`](secret-env.json) | 비밀을 값이 아니라 참조로 연결하는 앱. 환경 변수 `secretRef`와 `secretDelivery` | [`secret-env-refs.json`](secret-env-refs.json)을 먼저 적용 |
| [`route.json`](route.json) | 이미 만든 앱에 공개 호스트를 연결하는 라우트 | 앱이 만들어져 있어야 함 |

볼륨과 비밀은 다른 선언이 UID로 가리키므로, 앞 단계를 적용해 UID를 받은 뒤 두 번째 파일에 넣습니다. 한 번에 적용하면 존재하지 않는 참조로 거절됩니다.

## 바꿀 값

예제의 UID는 모두 `00000000-0000-4000-8000-00000000000N` 형태의 자리 표시자입니다. 아래 표대로 실제 값으로 바꿉니다.

| 자리 표시자 끝자리 | 바꿀 값 | 확인 명령 |
|---|---|---|
| `…0001` | 배치 그룹 UID (`groupRef`, `routing.groupRefs`) | `codename placement-group list -o json` |
| `…0002` | 볼륨과 앱을 고정할 서버 UID (`serverRef`) | `codename server list -o json` |
| `…0003` | 볼륨 클레임 UID (`claimRef`) | 볼륨 적용 뒤 `codename volume-claim list -o json` |
| `…0004`, `…0005` | 비밀 참조 UID (`secretRef`) | 비밀 참조 적용 뒤 `codename secret list -o json` |
| `…0006` | Git 소스 연결 UID (`source.git.sourceRef`) | `codename source list -o json` |
| `…0007` | 빌드 결과를 올릴 레지스트리 계정 UID (`build.registryRef`) | `codename registry list -o json` |
| `…0008` | 라우트를 연결할 앱 UID (`applicationRef`) | `codename app list -o json` |

그 밖에 확인할 값은 다음과 같습니다.

- **이미지**: `registry.example.test/...`는 자리 표시자입니다. 조직에 등록된 레지스트리 계정의 원본(`https://호스트`)과 저장소에 맞는 이미지로 바꿉니다. 공개 이미지(`nginxinc/nginx-unprivileged`, `traefik/whoami`, `louislam/uptime-kuma`)를 쓸 때는 등록한 레지스트리로 미러링한 뒤 그 경로를 적습니다. 태그는 예시이므로 사용하는 버전으로 바꿉니다.
- **이미지 다이제스트**: 선언에는 태그만 적고 다이제스트는 적지 않습니다. 배포 때 `codename artifact submit`으로 등록한 `sha256:` 다이제스트를 `codename app deploy`에 지정해 고정합니다. 절차는 [첫 배포 안내](../first-deployment.md#이미지-등록과-배포)에 있습니다.
- **Git 소스**: `source.git.url`은 `https://호스트/소유자/저장소` 형태이고 `.git`을 붙이지 않습니다. `ref`는 연결한 소스에서 승인한 브랜치여야 합니다.
- **호스트 이름**: `route.json`의 `www.example.test`는 실제 도메인으로 바꾸고 DNS는 `dns.mode`에 맞게 준비합니다.
- **앱·리소스 이름**: `metadata.name`은 환경 안에서 종류별로 유일해야 합니다.
- **복제 수와 자원**: 서비스 `availability`가 `replicated`일 때만 `replicas`를 1보다 크게 둘 수 있습니다.

## 적용 방법

[CLI 접속 설정](../cli.md)에 관리 주소, 조직, 프로젝트, 환경을 지정한 뒤 작업 디렉터리에 예제를 복사해 값을 바꿉니다. 아래는 `static-site.json` 기준입니다. 쓰기 명령은 `--dry-run`으로 계획만 만들고, 계획을 검토한 뒤 `codename plan apply`로 적용합니다.

```bash
codename spec validate --from-stdin -o json < static-site.json
codename spec diff --from-stdin -o json < static-site.json
```

`validate` 응답의 `valid`가 참인지, `diff`가 의도한 신규 선언만 보여 주는지 확인합니다. 신규 선언의 기준 세대는 0이므로 선언마다 `종류/이름` 키로 0을 넣은 요청 파일을 만듭니다.

```bash
jq '{documents: .documents,
     baseGenerations: (.documents | map({key: "\(.kind)/\(.metadata.name)", value: 0}) | from_entries)}' \
  static-site.json > create.json
codename spec apply --request-file create.json --dry-run -o json
```

응답의 `metadata.uid`가 계획 ID(`PLAN`), `status.digest`가 검토한 계획 digest(`DIGEST`)입니다. 대상과 차이를 확인한 뒤 따옴표를 포함한 digest를 `--if-match`에 넣어 적용합니다.

```bash
codename plan show "$PLAN" -o json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
```

이미 있는 선언을 바꿀 때는 `0` 대신 현재 `metadata.generation`을 넣습니다. 앱이 만들어진 뒤의 이미지 등록과 배포, 로그 확인, 롤백은 [첫 배포 안내](../first-deployment.md)를 따릅니다.

### 볼륨이 필요한 앱 (Uptime Kuma)

볼륨 클레임을 먼저 적용해 UID를 받고, 앱 선언의 `claimRef`에 넣습니다. 볼륨은 한 서버에 묶이므로 `uptime-kuma-volume.json`의 `serverRef`와 `uptime-kuma.json`의 `placements[].scheduling.serverRef`를 같은 서버 UID로 맞춥니다. 크기(`size`)는 늘릴 수만 있고 줄이거나 서버를 바꿀 수 없습니다. 데이터는 `/app/data`에 저장되므로 볼륨 안에 남습니다.

```bash
jq '{documents: .documents, baseGenerations: {"VolumeClaim/uptime-kuma-data": 0}}' \
  uptime-kuma-volume.json > volume.json
codename spec apply --request-file volume.json --dry-run -o json
# 계획을 적용한 뒤
codename volume-claim list -o json
```

### 비밀을 참조로 연결하는 앱

`secret-env-refs.json`으로 비밀 참조(`SecretRef`)를 먼저 만들고 `codename secret list -o json`에서 UID를 확인해 `secret-env.json`의 `secretRef`에 넣습니다. 비밀 값은 선언 파일에 쓰지 않고 `codename secret set`이 stdin으로만 받습니다(사람이 적용하는 계획에는 MFA가 필요합니다. [CLI 사용법](../cli.md#비대화식-사용) 참고). 값 등록과 서비스 연결은 `codename secret set --help`, `codename secret bind --help`에서 요청 형식을 확인합니다. `secretDelivery`의 `file`은 값을 파일로 전달하고 `compat`은 환경 변수 호환 방식입니다.

### Git 소스 앱

`git-dockerfile.json`을 적용하려면 조직에 Git 소스 연결과 푸시 권한이 있는 레지스트리 계정이 있어야 합니다. 없다면 `codename source connect`와 `codename registry set`으로 먼저 계획을 만들어 적용하고, 만들어진 UID를 `source list`, `registry list`로 확인합니다. 두 명령의 요청 형식은 `--help`와 OpenAPI의 `planSourceConnect`, `planRegistrySet`을 따릅니다. 배포 때는 [첫 배포 안내](../first-deployment.md#이미지-등록과-배포)의 Git 소스 설명대로 `git` 객체에 승인한 커밋의 전체 `sourceSha`를 지정합니다.

### 라우트

`route.json`은 앱을 만든 뒤 앱 UID를 `applicationRef`에 넣어 같은 방법으로 적용합니다. `service`와 `port`는 앱 선언의 서비스 이름과 포트 이름(`web`, `http`)과 일치해야 합니다. 적용 후 `codename route list`와 `codename route show "$ROUTE" -o json`으로 조정 상태와 인증서 만료일을 확인합니다.
