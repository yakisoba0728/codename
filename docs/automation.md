# 외부 CI와 자동화로 배포하기

CI 파이프라인이나 `git push`에서 Codename 배포를 시작하는 두 가지 방법과, 각 방법에 필요한 토큰·승인·정리 절차를 설명합니다. 명령과 JSON 필드는 `codename <명령> --help`와 [OpenAPI](../api/openapi/openapi.yaml)에 있는 것만 사용합니다. 이 안내의 호스트와 UUID는 자리 표시자입니다. 토큰 값은 문서나 저장소에 적지 않고 `$CODENAME_TOKEN` 같은 CI 비밀 변수로만 다룹니다.

먼저 [CLI 사용법](cli.md)의 연결 설정과 [첫 OCI 앱 배포](first-deployment.md)를 따라 앱 한 개를 사람이 직접 배포해 봅니다. 아래 절차는 그 앱을 자동화로 옮기는 단계입니다. 명령은 Bash와 jq를 사용합니다.

## 어떤 방법을 쓸지

| 방법 | 빌드하는 곳 | 배포를 시작하는 것 | 자격 |
|---|---|---|---|
| [외부 CI가 이미지를 빌드](#외부-ci가-이미지를-빌드하는-경우) | GitHub Actions 같은 외부 CI | CI가 이미지 다이제스트를 제출한다 | 앱 하나에 한정한 `ci` 토큰 |
| [GitHub 브랜치 push](#github-브랜치-push로-배포하는-경우) | Codename 빌드 풀 | 승인한 브랜치의 push 웹훅 | 토큰 없음. 서명 웹훅 |

## 토큰 종류와 할 수 있는 일

`codename token create --kind`는 `pat`, `ci`, `ai`, `enrollment`, `confirmation`을 받습니다. 자동화 배포에는 `ci`와 `pat`을 씁니다. 토큰은 조직 관리자만 발급하며, 발급·조회·회수는 사람의 MFA가 필요한 사람 전용 작업입니다. 자동화 토큰으로는 토큰을 만들거나 회수할 수 없습니다.

| 종류 | 범위 | `scopes` | 기본·최대 유효 기간 | 서버가 허용하는 계획 |
|---|---|---|---|---|
| `ci` | 프로젝트·환경·앱 한 개를 모두 지정해야 한다 | `artifacts:write`, `releases:write`, `operations:read` 중에서만 | 7일·30일 | 이미지 다이제스트 제출(`artifact submit`)과 작업 조회뿐이다 |
| `pat` | 조직, 프로젝트나 환경까지 좁힐 수 있다. 앱은 지정할 수 없다 | 위임 가능한 범위 중 최대 32개 | 30일·90일 | 위임한 범위 안의 `safe`·`change` 계획 |

- `ci` 토큰은 `releases:write`를 담을 수 있지만 서버는 `ci` 토큰의 `app deploy`를 거부합니다. CI 토큰으로 할 수 있는 쓰기는 `artifact submit` 하나입니다. 같은 이유로 `applications:read`를 줄 수 없어 앱 세대를 읽는 `app status`와 `artifact list`도 쓸 수 없습니다.
- `ci`와 `pat` 토큰으로는 `sensitive`·`destructive` 위험의 계획을 만들 수 없습니다. 거부는 `E-AUTH-002`로 나오거나 대상이 숨겨져 `E-RES-001`로 나올 수 있습니다. 이런 변경은 사람이 합니다. 예를 들어 `source connect`와 `registry set`은 `sensitive`입니다.
- 적용 요청은 계획을 만든 토큰으로만 보낼 수 있습니다. CI 안에서는 `artifact submit`이 계획 생성과 적용을 한 번에 처리하므로 계획을 따로 다룰 일이 없습니다.

## 외부 CI가 이미지를 빌드하는 경우

### 1. 한 번만 하는 사람 작업

사람이 먼저 다음을 마칩니다.

1. 이미지를 올릴 레지스트리를 조직에 등록합니다(`codename registry set`). 등록 절차는 [첫 OCI 앱 배포](first-deployment.md#앱-선언)와 `codename registry set --help`를 봅니다. 아래에서 `REGISTRY`는 이 레지스트리의 UID(`codename registry list -o json`)입니다. CI 러너가 이 레지스트리에 이미지를 푸시할 수 있어야 합니다.
2. 앱을 선언해 둡니다. `APP`은 앱 UID(`codename app list -o json`), `PROJECT`와 `ENVIRONMENT`는 앱이 있는 프로젝트와 환경의 UID입니다. 앱은 같은 조직의 등록 레지스트리 저장소를 이미지 소스로 가져야 합니다.
3. 토큰 요청 본문을 만듭니다. `ci` 토큰은 이 세 UID가 모두 필요합니다.

```bash
cat > ci-token.json <<EOF
{
  "projectRef": "$PROJECT",
  "environmentRef": "$ENVIRONMENT",
  "applicationRef": "$APP",
  "scopes": ["artifacts:write", "operations:read"],
  "ttlSeconds": 2592000
}
EOF
```

`kind`는 `--kind ci`가 채웁니다. `ttlSeconds`는 60 이상 2592000(30일) 이하이고 생략하면 604800(7일)입니다. 이 흐름의 `ci` 토큰에는 `artifacts:write`와 `operations:read`면 충분합니다. 배포를 함께 자동화하려면 아래 [배포까지 자동화하려면](#배포까지-자동화하려면)을 봅니다.

4. 토큰을 발급해 새 비공개 파일에 한 번만 기록합니다. 비대화식 MFA는 본문을 `--request-file`로, TOTP 코드를 `--totp-stdin`으로 넘깁니다([사람 세션과 동작별 MFA](cli.md#사람-세션과-동작별-mfa)).

```bash
umask 077
codename token create --kind ci --request-file ci-token.json \
  --credential-file ./ci-token.secret --totp-stdin -o json
```

응답은 토큰 값을 제외한 `metadata`(`uid`, `kind`, `expiresAt`, `scopes`)를 담습니다. 토큰 값은 발급 응답에 한 번만 나오며 다시 조회할 수 없습니다. `ci-token.secret`의 내용을 CI 비밀 저장소에 옮기고 파일은 지웁니다. `metadata.uid`는 나중에 [회수](#토큰-관리)할 때 필요하니 기록해 둡니다.

### 2. CI 비밀과 변수

CLI가 읽는 환경 변수는 다음과 같습니다([연결 설정](cli.md#연결-설정)).

| 이름 | 용도 | 저장 위치 |
|---|---|---|
| `CODENAME_TOKEN` | 위에서 발급한 `ci` 토큰 | 비밀 |
| `CODENAME_SERVER` | 관리 HTTPS 출처. `CODENAME_TOKEN`을 쓸 때 반드시 지정한다 | 변수 |
| `CODENAME_ORG`, `CODENAME_PROJECT`, `CODENAME_ENVIRONMENT` | 조직·프로젝트·환경 UUID | 변수 |
| `CODENAME_NONINTERACTIVE=1` | 확인 프롬프트를 쓰지 않는다 | 변수 |
| `CODENAME_CA_FILE` | 사설 CA를 쓰는 서버일 때 CA PEM의 절대 경로 | 변수 |

`APP`과 `REGISTRY`는 CLI 환경 변수가 아니라 이 안내의 스크립트 변수입니다. 레지스트리에 푸시할 계정과 비밀번호는 별도 CI 비밀로 둡니다. `CODENAME_TOKEN`이 있으면 저장 컨텍스트를 쓰지 않으므로 러너에서 `codename context`나 `auth login`을 할 필요가 없습니다.

### 3. CI 단계

1. 이미지를 빌드하고 **레지스트리에 푸시한 뒤** 매니페스트 다이제스트를 얻습니다. [OCI 이미지 승인 절차](oci-approval.md)에 따라 해당 다이제스트와 플랫폼에 서명하고 승인 파일을 첨부합니다. 첫 실행 전에는 운영자가 제어면에 해당 레지스트리 세대의 공개 키를 등록해야 합니다.
2. `codename artifact submit`으로 그 다이제스트를 제출합니다. 태그가 아니라 `sha256:` 다이제스트를 보냅니다. 서버가 등록 레지스트리에서 매니페스트를 확인해 기록하며, 지금 확인할 수 없거나 수집 중인 다이제스트는 거부합니다.
3. 종료 코드로 성공을 판단합니다.

`artifact submit` 본문의 필드는 `digest`(`sha256:` + 64자리 16진수), `registryRef`(레지스트리 UID), `baseGeneration`(앱의 현재 `metadata.generation`)이 필수이고 `sourceSha`(40자리 커밋 SHA)는 선택입니다. 계획 생성과 적용을 한 번에 하려면 `--dry-run`을 빼고 `--yes`를 붙입니다. 기본값인 `--wait`가 작업 종료까지 기다립니다.

`baseGeneration`이 앱의 현재 세대와 다르면 서버가 `E-PLAN-003`(종료 5)으로 거부합니다. `ci` 토큰은 앱을 읽을 수 없으므로 이 값을 CI 변수로 넘겨야 합니다. 사람이 `codename app status "$APP" -o json | jq '.metadata.generation'`으로 읽어 갱신합니다. 앱 설정이 자주 바뀐다면 [배포까지 자동화하려면](#배포까지-자동화하려면)의 `pat` 토큰이 세대를 직접 읽을 수 있어 편합니다.

일반 셸 순서는 다음과 같습니다.

```bash
set -euo pipefail
export CODENAME_NONINTERACTIVE=1

IMAGE=registry.example.test/team/hello
GIT_SHA=$(git rev-parse HEAD)
echo "$REGISTRY_PASSWORD" | docker login registry.example.test -u "$REGISTRY_USER" --password-stdin
docker buildx build --push --tag "$IMAGE:$GIT_SHA" --metadata-file meta.json .
DIGEST=$(jq -er '."containerimage.digest"' meta.json)

jq -n --arg g "$BASE_GENERATION" --arg r "$REGISTRY" --arg d "$DIGEST" --arg s "$GIT_SHA" \
  '{baseGeneration: ($g|tonumber), registryRef: $r, digest: $d, sourceSha: $s}' > artifact.json
codename artifact submit "$APP" --request-file artifact.json --yes -o json
```

`sourceSha`는 40자리 소문자 16진수 커밋 SHA일 때만 넣습니다. 쓰지 않으려면 `jq`의 `sourceSha: $s`와 `--arg s`를 지웁니다.

이미지 전용 앱에서 관리자가 같은 앱·레지스트리·digest를 승인해 배포하면 리비전의 `spec.sourceSha`에 CI가 제출한 값이 남습니다. 이 값은 CI가 제공한 출처 정보입니다. GitHub 연결 앱에서 승인 브랜치의 커밋을 관측하거나 빌드를 승인하는 데 쓰이지 않습니다. CI 토큰으로 산출물을 제출해도 배포는 시작되지 않습니다.

작업을 기다리지 않고 접수만 받으려면 `--no-wait`를 붙이고 응답의 `metadata.uid`로 `codename operation wait "$OPERATION" -o ndjson`을 이어 실행합니다. `ci` 토큰은 `operations:read`로 이 조회를 할 수 있습니다. `--timeout`(기본 10분)을 넘기면 `E-CLI-002`(종료 6)와 작업 ID가 남으므로 같은 명령으로 이어서 기다리면 됩니다. `Succeeded`가 확인되기 전에는 같은 다이제스트를 다시 제출하지 않습니다.

### 종료 코드

CI 단계는 `codename`의 종료 코드로 성공과 실패를 가릅니다. 0이 아니면 단계가 실패합니다. 값의 뜻은 [종료 코드](cli.md#종료-코드) 표를 따릅니다. 자동화에서 자주 마주치는 값만 옮기면 다음과 같습니다.

| 종료 | 자동화에서 보통 의미 |
|---|---|
| 3 | 토큰이 만료·회수됐거나 범위가 부족하다 |
| 5 | `baseGeneration`이 오래됐거나 같은 변경과 충돌한다 |
| 6 | 대기 시간 초과. 작업 ID로 `operation wait`를 이어 간다 |
| 7 | 사람의 승인이 필요하다. [승인](#승인이-필요한-자동화) 참조 |
| 8 | 작업이 `Failed`·`PartiallyApplied`·`Held`·`Cancelled`로 끝났다 |

### GitHub Actions 예시

`actions/checkout`만 외부 액션으로 쓰고 나머지는 `run:` 단계입니다. `codename` 바이너리는 러너에 미리 설치해 둔 것으로 가정합니다. 설치 파일은 [컨트롤 플레인 설치](control-plane-install.md)에서 받은 번들에 들어 있습니다. 러너에서 쓸 방법은 환경에 맞게 정합니다.

```yaml
name: deploy
on:
  push:
    branches: [main]

jobs:
  submit:
    runs-on: ubuntu-latest
    env:
      CODENAME_SERVER: ${{ vars.CODENAME_SERVER }}
      CODENAME_ORG: ${{ vars.CODENAME_ORG }}
      CODENAME_PROJECT: ${{ vars.CODENAME_PROJECT }}
      CODENAME_ENVIRONMENT: ${{ vars.CODENAME_ENVIRONMENT }}
      CODENAME_TOKEN: ${{ secrets.CODENAME_TOKEN }}
      CODENAME_NONINTERACTIVE: "1"
      APP: ${{ vars.CODENAME_APP }}
      REGISTRY: ${{ vars.CODENAME_REGISTRY }}
      BASE_GENERATION: ${{ vars.CODENAME_BASE_GENERATION }}
      REGISTRY_USER: ${{ secrets.REGISTRY_USER }}
      REGISTRY_PASSWORD: ${{ secrets.REGISTRY_PASSWORD }}
      IMAGE: registry.example.test/team/hello
    steps:
      - uses: actions/checkout@v4
      - name: Build and push
        run: |
          echo "$REGISTRY_PASSWORD" | docker login registry.example.test -u "$REGISTRY_USER" --password-stdin
          docker buildx build --push --tag "$IMAGE:$GITHUB_SHA" --metadata-file meta.json .
          echo "DIGEST=$(jq -er '."containerimage.digest"' meta.json)" >> "$GITHUB_ENV"
      - name: Submit digest
        run: |
          jq -n --arg g "$BASE_GENERATION" --arg r "$REGISTRY" --arg d "$DIGEST" --arg s "$GITHUB_SHA" \
            '{baseGeneration: ($g|tonumber), registryRef: $r, digest: $d, sourceSha: $s}' > artifact.json
          codename artifact submit "$APP" --request-file artifact.json --yes -o json
```

`CODENAME_TOKEN`은 저장소 비밀에만 두고 로그에 출력하지 않습니다. CLI도 응답에 자격 문자열이 섞여 있으면 출력하지 않습니다.

### 배포까지 자동화하려면

`artifact submit`은 이미지를 앱의 등록 이미지로 기록할 뿐 배포하지 않습니다. 배포는 `codename app deploy`로 한 번 더 요청합니다. `ci` 토큰으로는 할 수 없으므로 다음 둘 중 하나를 고릅니다.

- **사람이 배포한다**: CI가 제출한 다이제스트를 사람이 `codename artifact list -o json`에서 확인하고 [첫 OCI 앱 배포](first-deployment.md#이미지-등록과-배포)의 `app deploy`로 배포합니다. 운영 환경에 권장합니다.
- **같은 파이프라인이 배포한다**: `ci` 대신 환경 하나로 좁힌 `pat` 토큰을 씁니다. `pat`은 앱 단위로 좁힐 수 없어 해당 환경의 모든 앱에 같은 권한이 생기므로, 배포 자동화를 허용할 환경에만 발급합니다.

```bash
cat > pat-token.json <<EOF
{
  "projectRef": "$PROJECT",
  "environmentRef": "$ENVIRONMENT",
  "scopes": ["applications:read", "artifacts:write", "releases:write", "operations:read"],
  "ttlSeconds": 604800
}
EOF
umask 077
codename token create --kind pat --request-file pat-token.json \
  --credential-file ./pat-token.secret --totp-stdin -o json
```

`pat`은 앱 세대를 읽을 수 있어 `baseGeneration`을 CI 변수로 넘기지 않아도 됩니다. 제출 뒤에는 세대를 다시 읽고 배포합니다([첫 OCI 앱 배포](first-deployment.md#이미지-등록과-배포)와 같은 방식).

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg r "$REGISTRY" --arg d "$DIGEST" \
  '{baseGeneration:$g,registryRef:$r,digest:$d}' > artifact.json
codename artifact submit "$APP" --request-file artifact.json --yes -o json

generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg d "$DIGEST" \
  '{baseGeneration:$g,oci:{digest:$d}}' > deploy.json
codename app deploy "$APP" --request-file deploy.json --yes -o json
```

`app deploy --yes`는 계획을 만들어 적용하고 작업이 끝날 때까지 기다립니다. 결과는 종료 코드와 마지막 `Operation`의 `status.phase`로 판단합니다. 롤백이나 위험이 높은 변경은 자동화하지 않고 사람이 [계획 검토와 적용](cli.md#계획-검토와-적용) 절차로 처리합니다.

## GitHub 브랜치 push로 배포하는 경우

Codename이 GitHub App 웹훅을 받아 승인한 브랜치의 push마다 빌드·배포 작업을 만듭니다. CI 파이프라인도 토큰도 필요 없습니다.

### 연결 (사람이 한 번)

`source connect`는 `sensitive` 계획이므로 사람이 만들고 적용합니다. 요청 본문(`GitHubSourcePlan`)의 필드는 다음과 같습니다.

| 필드 | 값 |
|---|---|
| `name` | 소스 연결 이름 |
| `appId`, `installationId`, `repositoryId` | GitHub App ID, 설치 ID, 저장소 ID. 모두 숫자 문자열 |
| `approvedBranch` | 승인할 브랜치 이름 하나. 다른 브랜치의 push는 배포하지 않는다 |
| `privateKeyRef` | GitHub App 개인 키를 `purpose: source-key`로 저장한 비밀 참조 UID |
| `webhookSecretRef` | 웹훅 시크릿을 `purpose: webhook`으로 저장한 비밀 참조 UID |
| `baseGeneration` | 새 연결은 0, 기존 연결 변경은 현재 세대 |

```bash
codename source connect --request-file source.json --dry-run -o json
codename plan show "$PLAN" -o json
codename plan apply "$PLAN" --plan-digest "$DIGEST"
codename source list -o json
```

비밀 참조는 `codename secret set`으로 만듭니다(`--purpose source-key`, `--purpose webhook`). 목록의 각 소스에는 `webhookPath`가 있을 수 있습니다. 이 값은 `/api/v1/hooks/github/<소스 UID>` 형식이며, GitHub App의 웹훅 URL은 운영자가 정한 public 웹훅 입구의 origin 뒤에 이 값을 그대로 붙인 것입니다. 웹훅 시크릿은 GitHub App에 지정한 값과 같아야 하며 응답에는 나오지 않습니다. `webhookPath`가 없는 설치는 승인 브랜치의 변경을 폴링으로 확인합니다. [PR 미리보기](pr-previews.md)에는 `pull_request` 웹훅과 별도의 접수 설정이 필요합니다.

앱은 선언에서 연결한 소스를 가리켜야 합니다. `source.git.sourceRef`에 소스 UID를, `ref`에 승인한 브랜치를 적습니다([예제 모음](examples/README.md)의 `git-dockerfile.json`). 브랜치 push 배포에는 빌드 풀이 필요하며 `evaluation` 구성에서는 이미지 배포만 됩니다([첫 OCI 앱 배포](first-deployment.md#이미지-등록과-배포) 끝부분).

### push가 들어오면

- 수신 엔드포인트(`receiveGitHubWebhook`, `POST /api/v1/hooks/github/{hookId}`)는 `X-GitHub-Event`(`push`, `pull_request` 또는 `ping`), `X-GitHub-Delivery`, `X-Hub-Signature-256` 헤더와 1 MiB 이하의 JSON 본문을 요구하고, 영속 접수 뒤 `202`로 `deliveryId`와 `deduplicated`를 돌려줍니다. 서명이 틀리면 접수 단계에서 거부될 수 있고, 처리 단계에서 다시 검증합니다.
- 검증은 웹훅 시크릿 HMAC-SHA256 서명, 저장소 ID와 설치 ID 일치, `ref`가 승인한 브랜치와 같은지, 브랜치 삭제가 아닌지를 봅니다. 하나라도 맞지 않으면 실행하지 않습니다.
- 같은 전달 ID나 같은 본문의 재전송은 한 번만 접수합니다.
- 검증을 통과하면 공급자에서 다시 확인한 최신 커밋(head)으로 그 소스에 연결된 앱마다 `deploy` 작업을 만듭니다. 위험은 `change`이며 사람의 승인이나 MFA를 기다리지 않습니다. 앱에 다른 작업이 진행 중이면 그 작업이 끝날 때까지 미루고, 그동안 더 새 커밋이 오면 최신 커밋으로 교체합니다.
- 설치가 복원이나 업그레이드 실패 등으로 잠겨 있으면 작업을 만들지 못합니다.
- 수동 `app deploy`를 승인하면 이전에 대기하던 GitHub 관측은 무효화됩니다.

### 결과 확인

```bash
codename operation list --application-ref "$APP" -o json
codename operation wait "$OPERATION" -o ndjson
codename event list --application-ref "$APP" -o json
codename app status "$APP" -o json
```

push 직후 작업이 보이지 않으면 GitHub의 웹훅 전달 기록(응답 코드)과 `E-*` 오류 코드를 먼저 봅니다. 응답 `202`와 `deduplicated: true`는 같은 전달이 이미 접수됐다는 뜻입니다. 오류 코드별 조치는 [오류 코드별 조치](problems.md)를 따릅니다. 앱 로그는 [앱 로그](workload-logs.md)에 있습니다.

## 승인이 필요한 자동화

계획의 `status.phase`가 `AwaitingApproval`이면 `status.requiredApprovals`를 확인합니다. `--dry-run`이나 AI 토큰으로 계획을 만들면 계획만 출력합니다. 바로 적용하는 명령이나 `plan apply`가 승인을 기다리는 경우에는 적용 요청과 MFA 없이 종료 코드 7로 끝납니다. `ci`·`pat` 토큰으로는 `sensitive` 이상의 계획을 만들 수 없습니다. [토큰 종류](#토큰-종류와-할-수-있는-일)와 [MCP 사용법](mcp.md)도 참고하세요.

### 요청자가 검토 자료 준비

`PLAN_ID`는 계획의 `metadata.uid`입니다. 계획을 만든 자격으로 아래 명령을 실행합니다. 검토자에게 조직과 범위, 대상, 변경 전후, 영향·위험, 만료 시각, 계획 ID와 `status.digest`를 안전한 경로로 전달합니다. 토큰이나 MFA 코드를 공유하지 않습니다. 사람이 만든 보류 작업의 `skip`·`rollback`에도 다른 사람의 승인이 필요합니다.

```bash
codename plan show "$PLAN_ID" -o json
```

### 다른 사람이 승인 또는 거부

권한이 있는 사람이 자신의 세션으로 승인 목록을 엽니다. `ORG_ID`는 대상 조직 UUID입니다. `spec.planRef`와 `spec.planDigest`가 검토한 계획의 ID와 digest에 모두 일치하는 요청을 찾고, 그 요청의 `metadata.uid`를 `APPROVAL_ID`에 넣습니다. 웹의 승인함에서도 확인할 수 있습니다. 다른 사람이 만든 계획을 직접 읽을 수 없으면 요청자의 검토 자료와 대조합니다.

```bash
codename approval list --org-id "$ORG_ID"
codename approval show "$APPROVAL_ID" --org-id "$ORG_ID"
```

만료 전 `Pending`인 요청에서 **한 가지**를 선택합니다. `DIGEST`에는 검토한 `sha256:`와 소문자 16진수 64자를 넣습니다. 승인하려면 다음 명령을 실행합니다.

```bash
codename approval approve "$APPROVAL_ID" --org-id "$ORG_ID" --plan-digest "$DIGEST"
```

거부하려면 다음 명령을 실행합니다. 거부한 계획은 적용할 수 없습니다.

```bash
codename approval deny "$APPROVAL_ID" --org-id "$ORG_ID" --plan-digest "$DIGEST"
```

각 결정에는 승인 요청 ID와 digest에 결속된 [새 MFA](cli.md#사람-세션과-동작별-mfa)가 필요합니다. 선택 사항인 사유를 남기려면 `{"reason":"검토 완료"}`처럼 512자 이하의 사유를 담은 JSON 파일을 `--request-file`로 지정합니다. 기존 `--if-match`도 큰따옴표가 포함된 강한 ETag를 받습니다. `--plan-digest`와 함께 쓸 수 없습니다.

### 원래 요청자가 적용

승인만으로 작업이 시작되지는 않습니다. 승인 요청이 `Approved`가 되면 계획을 만든 자격으로 다시 조회합니다. 같은 ID와 digest의 계획이 `Ready`인지 확인하고 만료 전에 적용합니다. `--approval-ref`는 사용할 승인 요청의 ID를 명시합니다. 사람이 계획한 보류 해제는 적용할 때 요청자의 새 MFA도 필요합니다. 파괴적 변경은 대상 확인 절차를 따릅니다.

```bash
codename plan show "$PLAN_ID"
codename plan apply "$PLAN_ID" --plan-digest "$DIGEST" --approval-ref "$APPROVAL_ID"
```

비대화식 적용의 확인 옵션과 작업 추적은 [계획 검토와 적용](cli.md#계획-검토와-적용)을 따릅니다. 거부·만료되거나 대상이 바뀌면 같은 승인 ID를 다른 계획에 재사용할 수 없습니다.

## 토큰 관리

```bash
codename token list --kind ci -o json
codename token revoke --token-id "$TOKEN_ID" --request-file empty.json --totp-stdin
```

- `token list`는 토큰 값을 제외한 메타데이터(`uid`, `kind`, `projectRef`, `environmentRef`, `expiresAt`, `revokedAt`, `scopes`)를 돌려줍니다. `--kind`로 종류를 거르고 `--page-size`·`--page-token`으로 넘깁니다. `ci` 토큰이 묶인 앱(`applicationRef`)은 이 목록에 나오지 않으므로 발급 때 만든 `metadata.uid`를 기록해 둡니다.
- `token revoke`의 본문은 빈 객체 `{}`입니다(`echo '{}' > empty.json`). 회수하면 응답의 `revokedAt`이 채워지고 새 사용이 차단됩니다.
- API에는 토큰을 갱신하거나 만료를 연장하는 동작이 없습니다. 만료 전에 새 토큰을 발급하고, CI 비밀을 교체해 파이프라인이 성공하는 것을 확인한 뒤 이전 토큰을 회수합니다. `ci` 토큰의 기본 유효 기간은 7일, 최대는 30일입니다. 그에 맞춰 교체 주기를 정합니다.
- 토큰이 새어 나갔다고 의심되면 바로 회수합니다. 이미 시작된 작업은 계속될 수 있으므로 `codename operation list`로 확인합니다.
