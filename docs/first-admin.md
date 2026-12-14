# 첫 관리자 등록과 이어하기

새 설치에서 처음 한 번, **설치 호스트의 root 터미널**에서 실행합니다. 인증 앱을 준비하세요.
등록은 로컬 Unix 소켓을 사용합니다. 관리 포트를 외부에 열 필요가 없습니다.

[컨트롤 플레인 설치](control-plane-install.md)를 완료하거나 [설치 DB 초기화와 설정 토큰](../deploy/roles/README.md#설치-db-초기화와-설정-토큰) 단계까지
마치고 API 서비스를 시작하세요. 아래 예시는 API 서비스 계정이 `codename-api`이고
`CODENAME_BOOTSTRAP_SOCKET`이 `/run/codename/bootstrap/local.sock`인 설치입니다.
설치할 때 경로를 바꿨다면 아래 두 경로도 같은 값으로 바꾸세요.

```sh
api_uid=$(id -u codename-api)
socket=/run/codename/bootstrap/local.sock
token=/etc/codename/setup-token

first_admin() {
  codename-server init --first-admin --api-uid "$api_uid" \
    --socket "$socket" --setup-token-file "$token" "$@"
}

first_admin --status
```

위 함수는 현재 셸에서만 유효합니다. 새 터미널을 열었다면 이 부분을 다시 실행하세요.
설정 토큰을 API 계정에 복사하거나 파일 권한을 바꿀 필요가 없습니다.

## 처음 등록할 때

1. `first_admin --account owner`를 실행하세요. `owner` 대신 로그인할 계정 이름을 써도 됩니다.
   공백 없이 UTF-8 기준 254바이트까지 사용할 수 있습니다.
2. 비밀번호를 두 번 입력하세요. 입력한 글자는 보이지 않습니다. 12자 이상, UTF-8 기준 1,024바이트 이하입니다.
3. 인증 앱에서 계정을 수동으로 추가하고 터미널에 표시된 키를 입력하세요.
   시간 기반(TOTP), 6자리, 30초, SHA-1을 선택하고 앱에 표시된 숫자 6자리를 터미널에 입력하세요.
   등록 키가 보이는 동안에는 화면을 공유하거나 기록하지 마세요.
4. `"phase":"Ready"`가 나오면 등록이 끝났습니다. `recoveryCodesFile`에 표시된 파일에는
   일회용 복구 코드 10개가 한 줄에 하나씩 들어 있습니다. 설치 호스트 밖의 안전한 장소로 옮기세요.
   이 코드는 설치 때 만든 백업 복구 키트와 용도가 다릅니다.

등록만으로 로그인되지는 않습니다. [일반 CLI 로그인](cli.md#사람-세션과-동작별-mfa)을 할 때는
인증 앱의 번호가 바뀔 때까지 기다렸다가 새 번호를 사용하세요.

## 도중에 끊겼을 때

먼저 같은 API 계정과 소켓, 설정 토큰 경로로 `first_admin --status`를 실행하고 `next`를 확인하세요.
상태 조회는 등록을 변경하거나 파일을 지우지 않습니다. 다른 터미널에서 등록 중이라면 해당 작업을 마치거나
중단한 뒤 다시 조회하세요.

| `phase` | `next` | 다음 동작 |
| --- | --- | --- |
| `Pending` | `begin` | 설정 토큰 파일이 있습니다. `first_admin --account owner`를 실행하세요. 서버가 이때 토큰의 유효성을 확인합니다. |
| `Pending` | `verify` | `first_admin --resume`을 실행하세요. 같은 등록 키가 표시됩니다. 앱에 이미 추가했다면 현재 번호만 입력하세요. |
| `Pending` | `renew` | 아래 절차로 설정 토큰을 다시 발급하세요. |
| `Ready` | `done` | 등록이 끝났습니다. 다시 실행해도 계정이나 복구 코드를 새로 만들지 않습니다. |

설정 토큰은 발급 후 10분 이내에 사용하세요. 등록을 시작하면 토큰 파일 대신 같은 폴더의
`setup-token.pending`에 등록 정보가 저장됩니다. 이 파일을 공유하거나 로그에 남기지 마세요.
인증 번호를 입력할 수 있는 시간은 등록 시작 후 5분입니다. `expiresAt` 전에 중단하거나
번호를 잘못 입력했다면 `first_admin --resume`으로 이어갈 수 있습니다.
완료하면 임시 파일을 지웁니다. `Ready`인데 임시 파일 정리 안내가 나오면 `first_admin --resume`을 실행하세요.
이미 등록이 끝났으므로 인증 번호 없이 임시 파일만 정리합니다. 파일을 확인할 수 없다는 오류가 나오면
등록 때 사용한 API 계정과 소켓 경로, 파일 소유자와 권한을 확인하세요. 확인되지 않은 파일은 지우지 않습니다.

등록 시작 요청 직후 응답을 잃으면 토큰 파일이 남아 `begin`으로 표시될 수 있습니다. 이때도 토큰을
이미 사용했을 수 있습니다. 같은 계정으로 다시 시작했을 때 재발급 안내가 나오면 아래 절차를 따르세요.

**토큰이나 등록 시간이 만료됐다면** 설치에 쓴 UUID와 파일로 아래 명령을 실행하세요.
`init --resume`은 기존 등록을 무효화하고 새 토큰을 발급합니다.
인증 앱에 앞서 추가한 미완료 항목이 있다면 새 등록 키로 바꾸세요.

```sh
codename-server init --resume --installation "$installation_id" \
  --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
  --identity-key-file /etc/codename/identity.key \
  --setup-token-file "$token"
first_admin --account owner
```

`codename-server install control-plane`은 신원 키를 `/etc/codename/identity.key`에 만듭니다. [역할 배치](../deploy/roles/README.md)로 직접 설치했다면 그때 정한 키 경로를 쓰세요.

`Ready`는 서버에 첫 관리자가 등록됐다는 뜻입니다. `recoveryCodesFile`은 같은 폴더의
`setup-token.recovery-codes`에서 파일 소유자, 권한과 복구 코드 10줄의 형식을 확인했을 때만 표시됩니다.
각 코드의 사용 가능 여부는 조회하지 않습니다. 완료 직후 응답을 잃거나 디스크에 쓰지 못한 경우,
파일을 옮겼거나 내용이 잘린 경우에는 이 항목이 없을 수 있습니다. 서버는 코드를 다시 보여주지 않습니다.
먼저 기존 보관 장소를 확인하고 인증 앱의 계정을 유지하세요.

등록을 마치기 전에 복구 코드 파일이 이미 있으면 CLI는 인증 번호를 읽기 전에 멈춥니다.
기존 파일을 안전한 위치로 옮긴 뒤 `first_admin --resume`으로 이어가세요.

## 설치 프로그램에서 호출할 때

대화형 등록에는 위의 `--account` 호출을 사용합니다. 파일 입력은 두 번에 나누어 실행합니다.
비밀번호와 인증 번호는 각각 root 소유 `0600` 일반 파일에 한 줄로 준비하세요.
모든 경로는 절대 경로를 씁니다. 파일을 둔 디렉터리는 root가 소유하고 다른 사용자가 쓸 수 없어야 합니다.

```sh
first_admin --account owner --password-file /root/first-admin.password
# 인증 앱 등록 후 새 번호를 별도 파일에 저장한 다음 실행합니다.
first_admin --resume --totp-file /root/first-admin.totp
```

첫 호출로 새 등록을 시작하면 `verify`에서 멈춥니다. 이때 사람이 `first_admin --resume`으로 터미널에서 이어가도 됩니다.
같은 계정으로 첫 호출을 반복하면 진행 중인 등록을 그대로 사용합니다. 이때 비밀번호 파일은 다시 읽지 않습니다.
이미 등록이 끝났다면 두 호출 모두 입력 파일을 읽지 않습니다. 임시 파일 정리까지 마치면 `done`을 반환합니다.
등록 도구와 연동한다면 `pendingFile`의 JSON에서 `totpURI`만 인증 앱에 전달하세요.
비밀번호와 인증 번호 입력 파일은 호출한 쪽에서 사용 직후 지우세요.
설정 토큰, 임시 등록 정보, 복구 코드 파일은 모두 root 소유 `0600`입니다.

자동화에서는 `--password-file`과 `--totp-file`을 각 단계에 명시하세요. 옵션을 생략하면 입력이 필요할 때
터미널을 사용합니다. 경로로 빈 문자열을 넘기면 잘못된 인자로 처리합니다.

성공하면 종료 코드 0과 함께 표준 출력에 한 줄짜리 JSON을 씁니다. 안내와 오류는 표준 오류에 씁니다.
`--status`에서 `renew`가 나와도 조회 자체는 성공입니다. 등록 완료는 `next`가 `done`일 때만 판단하고,
복구 코드 보관 여부는 따로 확인하세요. 잘못된 인자나 실행 권한은 2, 나머지 실패는 1로 종료합니다.
종료 코드 1이거나 출력이 끊겼다면 API 서비스와 경로를 확인한 뒤 `--status`부터 다시 조회하세요.
