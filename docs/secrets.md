# 환경 변수와 시크릿

앱에 값을 넘기는 방법은 두 가지입니다. 일반 환경 변수는 앱 선언에 평문으로 적고, 시크릿은 값을 쓰기 전용으로 저장한 뒤 선언에서는 참조만 적습니다. 시크릿은 저장한 뒤 어느 API·CLI·웹 화면에서도 값을 다시 읽을 수 없으므로 입력과 회수를 계획·적용 절차로 다룹니다.

명령의 연결 설정과 출력 형식은 [CLI](cli.md), 계획 적용과 동작별 MFA는 [사람 세션과 동작별 MFA](cli.md#사람-세션과-동작별-mfa)를 따릅니다. 예제의 `ORG_ID`, `PROJECT_ID`, `ENVIRONMENT_ID`에는 대상 범위의 UUID를 넣습니다. 저장한 컨텍스트와 환경 변수에도 범위가 있을 수 있으므로 먼저 `codename context show`와 현재 설정을 확인합니다.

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

시크릿은 `SecretRef` 리소스 하나에 값 버전이 쌓이는 구조입니다. 한 범위(조직·프로젝트·환경) 안에서 `spec.key`는 고유합니다. 키는 영문 대문자나 밑줄로 시작하고 대문자·숫자·밑줄을 64자까지 쓸 수 있습니다. `--project`와 `--environment`를 함께 지정하면 해당 환경에 저장합니다. 조직 범위로 저장할 때는 프로젝트와 환경 기본값도 없어야 합니다.

용도(`--purpose`)는 값을 처음 넣을 때 정하고 이후 같은 키에는 같은 용도만 쓸 수 있습니다. 다른 용도를 주면 `E-SECRET-001`로 거부합니다. 용도는 `runtime`, `build`, `registry-pull`, `registry-push`, `source-key`, `webhook`, `notification`, `backup`, `provider-cloudflare`, `provider-tailscale`입니다.

### 값 입력

값은 인자나 파일 경로가 아니라 표준 입력으로만 받습니다. 값을 셸 이력에 남기지 않으려면 입력을 변수에 읽은 뒤 `printf`로 흘려 넣습니다. `read -s`는 화면에 표시하지 않고, 변수는 이력에 값 대신 이름만 남깁니다.

```bash
IFS= read -rs SECRET_VALUE
printf '%s' "$SECRET_VALUE" | codename secret set DATABASE_URL \
  --org-id "$ORG_ID" --project "$PROJECT_ID" --environment "$ENVIRONMENT_ID" \
  --purpose runtime --base-generation 0 --from-stdin --dry-run -o json
unset SECRET_VALUE
```

- `echo`는 끝에 줄바꿈을 붙이고, CLI는 표준 입력을 그대로 값으로 보냅니다. 줄바꿈까지 값에 들어가므로 `printf '%s'`를 씁니다.
- CLI는 UTF-8로 인코딩한 1~65,536바이트의 값을 받습니다. 빈 표준 입력은 서버에 보내기 전에 거부합니다.
- `--base-generation`은 새 키는 `0`, 이미 있는 키는 `secret show`의 `metadata.generation`입니다. 다르면 `E-PLAN-003`으로 거부됩니다.
- 값을 파일에서 읽을 때는 `< secret.txt`로 넘기되 파일 권한을 `0600`으로 두고 쓴 뒤 지웁니다.

### 계획 검토와 적용

`--dry-run`은 서버에 계획만 만듭니다. `secret set`은 이때 값을 암호화해 계획에 결속합니다. 계획의 `metadata.uid`를 `PLAN_ID`로 두고 대상 범위·변경 내용·위험·만료 시각을 검토합니다. `DIGEST`에는 확인한 `status.digest` 전체(`sha256:`와 소문자 16진수 64자)를 넣습니다. 계획마다 두 값을 새로 확인합니다.

```bash
codename plan show "$PLAN_ID" -o json
```

- `Ready`이면 계획을 만든 주체가 적용합니다. 아래 명령에서 셸은 변수 주위의 따옴표를 제거합니다. 다이제스트 자체에 따옴표를 넣지 않습니다.
- `AwaitingApproval`이면 먼저 [사람의 승인·거부 절차](automation.md#승인이-필요한-자동화)를 따릅니다. 승인자가 검토할 수 있도록 계획 ID·digest와 변경 내용을 안전하게 전달합니다. `Approved`인 승인 요청의 `metadata.uid`를 `APPROVAL_ID`로 두고, 원래 요청자가 아래 적용 명령에 `--approval-ref "$APPROVAL_ID"`를 추가합니다. 거부됐거나 만료된 요청은 적용할 수 없습니다.
- `secret revoke`는 [회수](#회수)의 대상 이름 확인도 필요합니다.

```bash
codename plan apply "$PLAN_ID" --plan-digest "$DIGEST"
```

사람이 `secret set` 계획을 적용할 때는 새 MFA가 필요합니다. 대화식에서는 CLI가 코드를 묻습니다. 비대화식에서는 검토 뒤 `plan apply`에 `--yes --totp-stdin`을 추가하고 표준 입력으로 코드 한 줄을 전달합니다. `secret set`의 `--from-stdin`은 값에 쓰므로 `--totp-stdin`과 함께 쓸 수 없습니다. AI 토큰은 `secrets:write-value` 권한과 명시적인 위임, 사람의 승인이 있어야 값을 설정할 수 있습니다. 만료된 계획에 연결된 값은 폐기됩니다.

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

`secret show`에서 대상 `SecretRef`의 `metadata.uid`를 `SECRET_ID`로, 사용할 `runtime` 버전 번호를 `VERSION`으로 정합니다. 아래 예제는 선택한 환경의 `hello` 앱에서 `web` 서비스에 `DATABASE_URL_FILE`로 경로를 전달합니다.

```bash
codename secret show "$SECRET_ID" --org-id "$ORG_ID" -o json
codename secret bind "$SECRET_ID" --org-id "$ORG_ID" \
  --project "$PROJECT_ID" --environment "$ENVIRONMENT_ID" \
  --app-name hello --service web --key DATABASE_URL \
  --version "$VERSION" --delivery file --dry-run
```

- `--app-name`과 `--app-id` 중 하나를 씁니다. 이름을 쓰면 선택한 환경에서 앱을 찾습니다. `--service` 기본값은 `web`입니다.
- `--version`은 1 이상의 버전 **번호**입니다. `--delivery` 기본값은 `file`입니다. 환경 변수로 값을 읽는 앱에는 `--delivery compat`를 선택합니다.
- `--base-generation`은 **앱**의 `metadata.generation`입니다. 생략하면 CLI가 선택한 환경에서 앱을 조회합니다. `--idempotency-key`를 직접 지정할 때는 `--app-id`와 검토한 앱 세대를 함께 지정합니다.
- JSON 본문을 쓸 때는 위의 연결 옵션 대신 `--request-file bind.json` 또는 `--from-stdin`을 씁니다. 본문에는 `applicationRef`, `baseGeneration`, `service`, `key`, `version`, `delivery`를 넣습니다.

[계획을 검토하고 적용](#계획-검토와-적용)하면 해당 서비스의 `env`에 시크릿 참조, `secretDelivery`에 전달 방식이 기록됩니다. 버전이 고정되고 앱 세대가 올라갑니다. 앱에서 접근할 수 있는 범위인지, 서비스와 버전이 있는지, 보류되거나 회수되지 않았는지 확인합니다. 앱에 진행 중인 다른 변경이 있으면 적용이 거부됩니다.

연결을 바꾼 뒤 새 리비전을 배포해야 실행 환경에 반영됩니다. 나중에 `secret set`으로 새 버전을 만들면 고정된 연결도 새 번호로 다시 계획하고 적용한 뒤 배포합니다.

## 회수

복원 후 `status.needsReview`가 `true`인 시크릿은 전달이 보류됩니다. 버전 번호가 남아 있어도 새 값 입력과 연결이 차단됩니다. `secret list`의 **검토** 열과 `secret show`의 보류 안내를 먼저 확인합니다. `Pending`은 아직 값이 없는 참조에도 표시되므로 보류 여부는 `needsReview`로 구분합니다.

```bash
codename secret list --org-id "$ORG_ID"
codename secret show "$SECRET_ID" --org-id "$ORG_ID"
codename secret show "$SECRET_ID" --org-id "$ORG_ID" -o json
```

1. `status.usedBy`와 앱 선언·외부 연동을 함께 확인합니다. 직접 적은 참조가 목록에 없을 수 있습니다. **회수는 이 시크릿의 모든 버전에 적용됩니다.** 기존 자격을 사용하는 서비스의 교체 순서를 정합니다.
2. `SECRET_GENERATION`에는 방금 확인한 **시크릿**의 `metadata.generation`을 넣습니다. 보류 상태의 상세 표는 이 값이 채워진 계획 명령도 보여 줍니다.

   ```bash
   codename secret revoke "$SECRET_ID" --org-id "$ORG_ID" \
     --base-generation "$SECRET_GENERATION" --dry-run
   ```

3. 새 `PLAN_ID`로 `plan show`를 실행합니다. `status.subjectName`이 대상 시크릿 UID와 일치하는지 확인하고 이 값을 `SUBJECT_NAME`에, 검토한 `status.digest`를 `DIGEST`에 넣습니다. `AwaitingApproval`이면 먼저 같은 계획의 승인을 받고 아래 적용 명령에 `--approval-ref "$APPROVAL_ID"`를 추가합니다. 대화식에서는 `--confirm`을 생략하고 직접 이름을 입력할 수 있습니다. `--yes`만으로는 대상 확인을 대신할 수 없습니다.

   ```bash
   codename plan show "$PLAN_ID" -o json
   codename plan apply "$PLAN_ID" --plan-digest "$DIGEST" --confirm "$SUBJECT_NAME"
   codename secret show "$SECRET_ID" --org-id "$ORG_ID" -o json
   ```

4. 적용이 성공하면 회수 전 버전은 사용할 수 없고 `needsReview`는 `false`가 됩니다. 같은 키·용도·범위에 [새 값을 입력](#값-입력)하려면 다시 조회한 `metadata.generation`을 `secret set --base-generation`에 넣습니다. 새 계획을 검토·적용하고 `Ready`와 새 버전 번호를 확인합니다. 고정된 서비스 연결과 자격 버전 참조도 교체합니다.

회수 후에는 다음 제약이 있습니다.

- 실행 중인 컨테이너는 이 계획이 중지하거나 다시 시작하지 않습니다. 이미 전달한 값은 컨테이너가 계속 갖고 있습니다.
- 회수한 버전을 가진 리비전은 값을 다시 전달할 수 없습니다. 그 리비전을 새로 배치하거나 되돌리는 동작은 `E-SECRET-001`로 거부됩니다.
- 회수한 시크릿을 참조하는 선언은 새 배포를 준비하는 단계에서 거부됩니다(최신 유효 버전을 찾지 못함). 참조를 선언에서 빼거나 새 값을 `secret set`으로 넣습니다.

## 조회

```bash
codename secret list --org-id "$ORG_ID" -o json
codename secret show "$SECRET_ID" --org-id "$ORG_ID" -o json
```

`secret list`는 `--project-ref`, `--environment-ref`, `--page-size`, `--page-token`으로 거릅니다. 응답은 `SecretRef`이고 값은 없습니다.

| 필드 | 뜻 |
|---|---|
| `metadata.uid` | 선언의 `secretRef`와 `--secret-ref-id`에 쓰는 UID |
| `metadata.generation` | `secret set`·`secret revoke`의 `--base-generation`에 쓰는 시크릿 세대. `secret bind`는 앱 세대를 사용 |
| `metadata.project`, `metadata.environment` | 범위. 조직 범위이면 없음 |
| `spec.key` | 시크릿 키 |
| `spec.version`, `status.version` | 회수되지 않은 최신 버전 번호. 해당 버전이 없으면 생략 |
| `status.phase` | 유효한 버전이 있고 검토가 끝났으면 `Ready`, 값이 없거나 검토 대기 중이면 `Pending` |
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
