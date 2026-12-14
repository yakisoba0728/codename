# 환경 변수와 시크릿

앱에 값을 넘기는 방법은 두 가지입니다. 일반 환경 변수는 앱 선언에 평문으로 적고, 시크릿은 값을 쓰기 전용으로 저장한 뒤 선언에서는 참조만 적습니다. 시크릿은 저장한 뒤 어느 API·CLI·웹 화면에서도 값을 다시 읽을 수 없으므로 입력과 회수를 계획·적용 절차로 다룹니다.

명령의 연결 설정과 출력 형식은 [CLI](cli.md), 계획 적용과 동작별 MFA는 [CLI의 사람 세션과 동작별 MFA](cli.md#사람-세션과-동작별-mfa)를 따릅니다. 이 문서의 UID는 `00000000-0000-4000-8000-00000000000N` 형태의 자리 표시자이고 값은 `example-only-value` 같은 예시입니다.

## 무엇을 어디에 두는가

| | 일반 환경 변수 | 시크릿 |
|---|---|---|
| 값이 있는 곳 | 앱 선언의 `spec.services.<서비스>.env` | 암호화한 저장소. 선언에는 참조 UID만 있음 |
| 값 조회 | 앱 선언을 읽으면 보임 | 어느 표면에서도 불가 |
| 바꾸는 방법 | 앱 선언을 다시 적용 | `secret set`으로 새 버전 입력 |
| 버전 | 앱 세대(`generation`)만 있음 | 시크릿마다 1부터 증가하는 버전 |
| 용도 | 없음 | `purpose`로 등록한 한 가지 용도에만 사용 |
| 쓸 수 있는 곳 | 서비스 `env` | 용도별 사용처(아래 [용도별 사용처](#용도별-사용처)) |

값이 비밀이 아니면 일반 환경 변수를 씁니다. 로그·화면에 나와도 되는 설정(`APP_ENV` 같은 값)이 여기에 맞습니다. 비밀번호·토큰·키는 시크릿으로 둡니다. 빈 문자열을 넘기려면 일반 환경 변수로 적어야 합니다. 시크릿 값은 길이 1 이상이어야 합니다.

## 일반 환경 변수

서비스의 `env`에 `이름: "값"`으로 적습니다. 서비스마다 최대 128개이고 값은 8192자까지입니다. 아래는 [`examples/secret-env.json`](examples/secret-env.json)의 일부입니다.

```json
"env": {
  "APP_ENV": "production",
  "DATABASE_URL": {"secretRef": "00000000-0000-4000-8000-000000000004"}
}
```

- `"APP_ENV": "production"`처럼 문자열이면 일반 환경 변수입니다.
- `{"secretRef": "<UID>"}`처럼 개체이면 시크릿 참조입니다. UID는 시크릿(`SecretRef`)의 `metadata.uid`입니다.
- 앱 선언을 만들고 바꾸는 방법은 [예제 앱 선언](examples/README.md)의 적용 방법을 따릅니다.

## 시크릿 설정

시크릿은 `SecretRef` 리소스 하나에 값 버전이 쌓이는 구조입니다. `SecretRef`는 `spec.key`(대문자·숫자·밑줄, 64자 이하, 예: `DATABASE_URL`)로 식별합니다. 한 범위(조직·프로젝트·환경) 안에서 키는 하나입니다. 범위는 `--project`, `--environment`를 주면 좁혀지고 주지 않으면 조직 범위입니다.

용도(`--purpose`)는 값을 처음 넣을 때 정하고 이후 같은 키에는 같은 용도만 쓸 수 있습니다. 다른 용도를 주면 `E-SECRET-001`로 거부합니다. 용도는 `runtime`, `build`, `registry-pull`, `registry-push`, `source-key`, `webhook`, `notification`, `backup`, `provider-cloudflare`, `provider-tailscale`입니다.

### 값 입력

값은 인자나 파일 경로가 아니라 표준 입력으로만 받습니다. 값을 셸 이력에 남기지 않으려면 입력을 변수에 읽은 뒤 `printf`로 흘려 넣습니다. `read -s`는 화면에 표시하지 않고, 변수는 이력에 값 대신 이름만 남깁니다.

```bash
read -rs SECRET_VALUE
printf '%s' "$SECRET_VALUE" | codename secret set DATABASE_URL \
  --org-id 00000000-0000-4000-8000-000000000001 \
  --purpose runtime --base-generation 0 --from-stdin --dry-run -o json
unset SECRET_VALUE
```

- `echo`는 끝에 줄바꿈을 붙이고, CLI는 표준 입력을 그대로 값으로 보냅니다. 줄바꿈까지 값에 들어가므로 `printf '%s'`를 씁니다.
- 값은 UTF-8이어야 하고 64KiB 이하입니다. 길이가 0이면 `E-REQ-006`입니다.
- `--base-generation`은 새 키는 `0`, 이미 있는 키는 `secret show`의 `metadata.generation`입니다. 다르면 `E-PLAN-003`으로 거부됩니다.
- 값을 파일에서 읽을 때는 `< secret.txt`로 넘기되 파일 권한을 `0600`으로 두고 쓴 뒤 지웁니다.

### 계획 검토와 적용

```bash
codename plan show <계획 ID>
codename plan apply <계획 ID> --if-match '"sha256:…"'
```

`secret set --dry-run`이 계획을 만듭니다. 이 시점에 값은 암호화해 계획에 결속하고, 계획·응답·로그에는 값도 파생값도 남지 않습니다. `plan show`로 대상과 위험을 검토하고, 확인한 digest를 `--if-match`에 넣어 `plan apply`로 적용하면 새 버전이 생깁니다.

- 사람이 입력한 값은 적용할 때 그 계획의 digest에 결속한 새 TOTP가 필요합니다. 값은 나중에 읽어 확인할 수 없기 때문입니다. 대화식에서는 CLI가 TTY로 코드를 묻습니다. TTY가 없으면 위처럼 계획만 만든 뒤 `plan apply --totp-stdin`으로 코드를 한 줄 넘깁니다. `secret set`에서는 `--from-stdin`이 값을 읽으므로 `--totp-stdin`을 함께 쓸 수 없습니다. 자세한 흐름은 [사람 세션과 동작별 MFA](cli.md#사람-세션과-동작별-mfa)를 봅니다.
- `--dry-run`을 빼고 `--yes`를 주면 만들기부터 적용까지 한 번에 진행합니다. 이때도 TOTP 확인은 거칩니다.
- AI 토큰이 넣는 값(`secrets:write-value`)은 값을 명시적으로 위임했을 때만 가능하고, 계획에 사람의 승인이 필요합니다. 자세한 내용은 [개념](concepts.md)의 AI 항목을 봅니다.
- 계획은 일정 시간 안에 적용하지 않으면 만료되고 값도 함께 폐기됩니다. 만료되면 같은 명령으로 다시 만듭니다.

새 시크릿 키를 미리 선언해 둘 수도 있습니다. [`examples/secret-env-refs.json`](examples/secret-env-refs.json)의 `SecretRef` 선언은 값 없는 참조만 만들고, 값은 위 `secret set`으로 따로 넣습니다. 선언은 새로 만들 때만 쓰고 `version`은 적지 않습니다.

### 버전

값을 넣을 때마다 `SecretRef`의 버전이 1씩 올라갑니다. 이전 버전도 남아 있으며 결속할 때 번호로 고를 수 있습니다. 버전마다 UUID가 있고, 그 값은 값을 넣은 계획의 UID와 같습니다. 알림·백업 목적지처럼 `credentialRef`에 버전 UUID를 넣는 곳(아래)에는 이 UID를 씁니다.

## 서비스에 연결하기

시크릿을 서비스에 연결하는 방법은 두 가지입니다.

1. 앱 선언의 `env`에 `{"secretRef": "<SecretRef UID>"}`를 적고, 필요하면 `secretDelivery`로 전달 방식을 지정해 앱 선언을 적용합니다. 값 버전은 배포 때 가장 최근 버전으로 고정됩니다.
2. `secret bind`로 서비스·환경 변수 이름·버전·전달 방식을 한 번에 지정합니다.

### 전달 방식

`secretDelivery`(`env`와 같은 이름의 키로)에 `file` 또는 `compat`를 적습니다. 적지 않으면 `compat`입니다.

| 방식 | 컨테이너 안에서 |
|---|---|
| `compat` | 진입 래퍼가 파일을 읽어 환경 변수 `KEY`로 앱 프로세스에 넘깁니다. 컨테이너 생성 환경에는 값이 없습니다. |
| `file` | 권한이 제한된 파일로 두고 환경 변수 `KEY_FILE`이 그 경로를 가리킵니다. 앱이 파일을 읽어야 합니다. |

같은 키의 `KEY_FILE`을 `env`에 함께 적으면 배치 때 `E-SECRET-001`로 거부합니다. 플랫폼이 만드는 시크릿은 `file`만 쓸 수 있습니다.

### `secret bind`

```bash
cat > bind.json <<'EOF'
{
  "baseGeneration": 3,
  "applicationRef": "00000000-0000-4000-8000-000000000008",
  "service": "web",
  "key": "DATABASE_URL",
  "version": 1,
  "delivery": "compat"
}
EOF
codename secret bind \
  --org-id 00000000-0000-4000-8000-000000000001 \
  --secret-ref-id 00000000-0000-4000-8000-000000000004 \
  --request-file bind.json --dry-run -o json
```

| 필드 | 의미 |
|---|---|
| `baseGeneration` | 앱의 `metadata.generation` |
| `applicationRef` | 앱 UID |
| `service` | 앱 선언의 서비스 이름 |
| `key` | 서비스에서 쓸 환경 변수 이름 |
| `version` | 고정할 시크릿 버전 번호(1 이상). 회수한 버전은 쓸 수 없음 |
| `delivery` | `file` 또는 `compat` |

`plan show`·`plan apply`는 위와 같습니다. 적용하면 해당 서비스의 `env[key]`가 `{"secretRef": ...}`로 바뀌고 `secretDelivery[key]`와 고정 버전이 기록되며 앱 세대가 올라갑니다. 계획 단계에서 시크릿이 앱과 같은 범위에 있는지, 검토가 필요한 상태가 아닌지, 서비스가 있는지, 고른 버전이 회수되지 않았는지를 확인합니다. 앱에 진행 중인 다른 변경이 있으면 적용이 거부됩니다.

연결하는 동작은 선언과 서비스 설정을 바꿀 뿐 실행 중인 컨테이너에 값을 바로 넣지 않습니다. 새 값은 이 선언으로 새 리비전을 배포할 때 전달됩니다.

## 회수

`secret revoke`는 그 시크릿의 모든 버전을 회수합니다. 값은 삭제된 것으로 간주하고 더는 전달하지 않습니다.

```bash
echo '{"baseGeneration": 1}' | codename secret revoke \
  --org-id 00000000-0000-4000-8000-000000000001 \
  --secret-ref-id 00000000-0000-4000-8000-000000000004 \
  --from-stdin --dry-run -o json
```

`baseGeneration`은 `secret show`의 `metadata.generation`입니다. 파괴적 변경이므로 `plan apply`에는 `plan show`의 `status.subjectName`을 `--confirm`으로 넣습니다(시크릿은 UID).

회수한 뒤의 동작은 코드 기준으로 다음과 같습니다.

- 실행 중인 컨테이너는 이 계획이 중지하거나 다시 시작하지 않습니다. 이미 전달한 값은 컨테이너가 계속 갖고 있습니다.
- 회수한 버전을 가진 리비전은 값을 다시 전달할 수 없습니다. 그 리비전을 새로 배치하거나 되돌리는 동작은 `E-SECRET-001`로 거부됩니다.
- 회수한 시크릿을 참조하는 선언은 새 배포를 준비하는 단계에서 거부됩니다(최신 유효 버전을 찾지 못함). 참조를 선언에서 빼거나 새 값을 `secret set`으로 넣습니다.
- 새 값을 넣으려면 같은 키에 `secret set`을 다시 실행합니다. 회수한 버전이 살아나지는 않습니다.

## 조회

```bash
codename secret list --org-id 00000000-0000-4000-8000-000000000001 -o json
codename secret show --org-id 00000000-0000-4000-8000-000000000001 \
  --secret-ref-id 00000000-0000-4000-8000-000000000004 -o json
```

`secret list`는 `--project-ref`, `--environment-ref`, `--page-size`, `--page-token`으로 거릅니다. 응답은 `SecretRef`이고 값은 없습니다.

| 필드 | 뜻 |
|---|---|
| `metadata.uid` | 선언의 `secretRef`와 `--secret-ref-id`에 쓰는 UID |
| `metadata.generation` | `--base-generation`과 revoke의 `baseGeneration`에 쓰는 세대 |
| `metadata.project`, `metadata.environment` | 범위. 조직 범위이면 없음 |
| `spec.key` | 시크릿 키 |
| `spec.version`, `status.version` | 현재 시크릿 버전 번호 |
| `status.phase` | 값이 있으면 `Ready`, 없으면 `Pending` |
| `status.usedBy[]` | `secret bind`로 연결한 앱(`kind`, `uid`). 선언의 `env`에 직접 적은 참조는 나오지 않음 |
| `status.needsReview` | 검토가 필요하면 `true`. 이때는 새 값 입력(`E-SECRET-001`)과 연결(`E-RES-001`), 배포 전달이 거부됨 |

계획(`plan show`)이나 응답 어디에도 값·길이·해시 같은 파생값은 나오지 않습니다. 잃어버린 값을 되찾는 기능은 없으므로 원본은 따로 보관합니다.

## 용도별 사용처

| 용도 | 쓰이는 곳 |
|---|---|
| `runtime` | 서비스 `env`의 `secretRef`. 위 [서비스에 연결하기](#서비스에-연결하기) |
| `build` | Git 소스 앱의 `build.secrets[]`에 시크릿 UID를 적어 빌드에 넘깁니다. 빌드 작업에는 이 용도의 값만 가고 런타임 값은 가지 않습니다. |
| `registry-pull`, `registry-push` | 레지스트리 계정의 `pullCredentialRef`, `pushCredentialRef`. `codename registry set`으로 지정합니다. |
| `source-key`, `webhook` | Git 소스 연결의 비공개 키(`privateKeyRef`)와 웹훅 시크릿(`webhookSecretRef`) |
| `notification` | 알림 채널의 `credentialRef`. [운영 알림](operation-notifications.md)을 봅니다. |
| `backup` | 백업 목적지의 `credentialRef`. `codename backup-destination set`으로 지정합니다. |
| `provider-cloudflare`, `provider-tailscale` | 공급자 계정의 `credentialRef` |

`runtime`과 `build`는 시크릿 UID를, 그 밖의 `credentialRef`·`…Ref` 필드는 값을 넣은 계획의 UID인 **버전 UUID**를 받습니다. 용도가 맞지 않는 시크릿을 넣으면 `E-SECRET-001`입니다.

## 문제 해결

| 코드 | 상황과 조치 |
|---|---|
| [`E-SECRET-001`](problems.md) | 값·버전·용도·범위가 맞지 않습니다. 같은 키에 다른 용도를 썼거나, 회수한 버전을 연결·배치했거나, `KEY_FILE`을 함께 적었거나, 검토가 필요한 시크릿일 때 나옵니다. 값을 출력하지 말고 `secret show`로 버전·`needsReview`를 확인합니다. |
| [`E-REQ-006`](problems.md) | 값이 비었거나 키·용도 형식이 틀렸습니다. 빈 값은 일반 환경 변수로 적습니다. |
| [`E-RES-001`](problems.md) | 시크릿이나 앱이 없거나 이 범위에서 보이지 않습니다. `secret list`로 UID를 확인합니다. |
| [`E-PLAN-001`](problems.md) | 검토한 digest와 다릅니다. `plan show`로 다시 확인하고 새 digest를 씁니다. |
| [`E-PLAN-003`](problems.md) | `--base-generation`·`baseGeneration`이 현재 세대와 다르거나 검토 뒤 대상이 바뀌었습니다. 최신 `metadata.generation`을 확인해 계획을 다시 만듭니다. |
| [`E-APPROVAL-001`](problems.md) | AI가 만든 값 입력 등 사람 승인이 필요합니다. 승인 뒤 같은 계획을 적용합니다. |
| [`E-CLI-001`](problems.md) | `--purpose`, `--base-generation` 누락이나 `--from-stdin`·`--totp-stdin` 충돌 같은 플래그 오류입니다. `codename secret set --help`를 확인합니다. |

코드 전체 목록은 [문제 코드](problems.md)에 있습니다.
