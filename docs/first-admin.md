# 첫 관리자 등록과 이어하기

[컨트롤 플레인 설치](control-plane-install.md)를 마친 Linux 호스트에서 API 서비스를 시작하고
인증 앱을 준비하세요. 첫 관리자 한 명만 로컬 Unix 소켓으로 등록합니다. 관리 포트를 외부에 열거나
설정 토큰을 복사할 필요가 없습니다. 두 번째 호스트를 연결하려면 설치할 때부터 `--gateway-ip`에
노드에서 도달할 수 있는 사설 IPv4 주소를 지정해야 합니다.

[후보 설치기](control-plane-install.md)의 `--first-admin owner`를 선택하면 기동 확인 뒤 이 호스트에서 동일한 등록 절차를 시작합니다.
등록이 끝나면 비밀 값을 전달하지 않고 일반 사용자로 전환합니다. 새 Hello 환경을 함께 준비하려면
[첫 실행 마법사](quickstart.md#프로필과-노드)의 `codename first-run --local --context team --account owner`를 사용하세요.
마법사는 첫 관리자를 생성하거나 복구하지 않습니다.

## 처음 등록할 때

설치 호스트에서 다음 명령을 실행하세요. `--status`의 `next`가 `begin`이면 계속합니다.
다른 값이면 [도중에 끊겼을 때](#도중에-끊겼을-때)를 먼저 확인하세요.

```sh
sudo /usr/local/bin/codename setup --status -o json
sudo /usr/local/bin/codename setup --account owner
```

1. `owner`는 로그인할 계정 이름입니다. 공백과 제어 문자 없이 UTF-8 기준 254바이트까지 쓸 수 있습니다.
   비밀번호는 12자 이상, UTF-8 기준 1,024바이트 이하로 두 번 입력합니다. 입력한 글자는 보이지 않습니다.
2. 안내에 나온 `/run/.codename-setup-*` 파일을 신뢰하는 인증 앱 등록 도구로 가져오세요.
   이 파일에는 TOTP 등록 URI 한 줄만 들어 있습니다. root 전용 `0600`이며 번호를 입력하거나
   프롬프트를 중단하거나 시간이 지나면 CLI가 지웁니다. 앱이 파일을 직접 받지 못하면 파일을 직접 읽는
   로컬 오프라인 등록 도구를 사용하세요. URI를 터미널에 출력하거나 명령 인자, 셸 기록, 로그에 넣지 마세요.
3. 인증 앱의 시간 기반 TOTP(SHA-1, 30초) 번호 6자리를 입력하세요. `phase=Ready`와 `next=done`을 확인합니다.
   첫 관리자 등록과 일반 사용자 로그인은 별도입니다.

`setup`은 `/usr/local/bin/codename-server init --first-admin`의 파일 입력을 사용합니다.
서버 도구가 `codename-api` 권한으로 `/run/codename/bootstrap/local.sock`에 접속하고,
`/etc/codename/setup-token`과 임시 등록 파일은 root가 관리합니다. 계정·소켓·경로가 다른
설치에는 아래 [직접 호출](#경로를-바꾼-설치)을 사용하세요.

### 복구 파일 두 개 보관하기

| 출력 필드와 기본 경로 | 용도와 확인 사항 |
| --- | --- |
| `recoveryKitFile` · `/etc/codename/recovery-master.age` | 설치 때 만든 백업 복구용 마스터 키 사본입니다. CLI는 root 소유, `0400`, 일반 파일 여부와 크기만 확인합니다. |
| `recoveryCodesFile` · `/etc/codename/setup-token.recovery-codes` | 첫 관리자 로그인에 쓸 일회용 복구 코드 10개가 한 줄씩 들어 있습니다. 서버 도구는 root 소유, `0600`과 10줄 형식을 확인합니다. 각 코드의 사용 여부는 조회하지 않습니다. |

각 파일을 설치 호스트 밖의 안전한 오프라인 위치로 옮기고 보관본을 확인하세요.
내용을 화면에 표시하거나 진단 자료에 첨부하지 마세요. 이미 옮긴 파일은 상태 조회에 표시되지 않을 수 있습니다.
등록 완료 직후 응답을 잃거나 저장에 실패해도 서버는 코드를 다시 보여주지 않습니다.
`Ready`인데 코드 파일을 찾지 못하면 기존 보관 위치를 확인하고 인증 앱의 계정을 유지하세요.

## 접속 프로필과 첫 로그인

이제 **일반 사용자**로 잠금이 해제된 OS 키링이 있는 환경에서 실행합니다. 인증 앱의 번호가 바뀔 때까지
기다렸다가 새 번호를 쓰세요. 같은 호스트에서는 다음 명령이 관리 주소 `https://127.0.0.1:7400`과
설치된 공개 관리 CA `/etc/codename/management-ca.pem`을 선택합니다.

```sh
codename auth login --local --context team --account owner
codename context show
codename auth status -o json
codename status -o json
codename org list -o json
```

- 로그인에 성공하면 `team` 컨텍스트를 만들거나 갱신하고 활성화합니다. 연결 정보와 검증에 쓴 공개 CA 사본은
  사용자 설정 디렉터리에, 세션은 OS 키링에 저장합니다. 기존 컨텍스트의 서버나 CA가 다르면 새 이름을 사용하기 전에
  설치를 다시 확인하세요. `--local`은 SSH 경유, `CODENAME_TOKEN`, 다른 서버·CA 설정과 함께 쓸 수 없습니다.
- `auth status`의 `mfaVerified`가 `true`인지, `status`의 `accessProfile`이 `local`이고
  `publicExposure`가 `false`인지 확인하세요. 조직 목록에서 의도한 조직의 `metadata.uid`를 골라
  `export CODENAME_ORG='<조직 UUID>'`로 지정하세요. 이어서 [두 번째 서버 등록과 자원 조회](node-install.md)를 진행합니다.
  `codename token create --node-config-file`로 등록 토큰과 설치 설정을 별도 파일에 준비할 수 있습니다.
  기존 노드의 인증서가 만료됐다면 [같은 신원으로 복귀](node-install.md#인증서-만료-후-복귀)하세요.
  영구 퇴역 시에는 [에이전트 폐기와 서버 해제](node-install.md#에이전트-폐기와-서버-해제)를 따르세요.
- 자동화에서는 로그인 계정 소유의 별도 `0600` 파일 두 개를 준비합니다. 하나에는 비밀번호 한 줄을,
  다른 하나에는 등록 때 사용하지 않은 새 TOTP 6자리를 둡니다. 같은 운영체제 키링이 필요합니다.

```sh
codename auth login --local --context team --account owner --non-interactive \
  --password-file /private/password --totp-file /private/login-code
```

입력 파일은 호출자가 관리하고 사용 직후 지우세요. 표준 입력을 쓰는 기존 연동은
`--account owner --from-stdin`으로 비밀번호와 새 번호를 두 줄로 전달하거나, `--account` 없이
`--from-stdin`으로 `account`, `password`, `totp` JSON을 전달할 수 있습니다. 파일 옵션과 섞지 마세요.
자격 값을 명령줄·환경 변수·기록에 남기지 마세요.

**서버에 키링이 없다면** 키링을 사용할 수 있는 관리 PC에서 로그인하세요. 설치 호스트의 공개 관리 CA만
신뢰할 수 있는 경로로 가져오고 SSH 에이전트 또는 `--ssh-identity`를 준비합니다. 예시의 SSH 호스트를 바꾸고
첫 연결에서 SSH 호스트 키 지문을 별도 경로로 대조하세요. 비대화식 첫 연결에는 확인한 `--ssh-fingerprint`를 지정합니다.

```sh
CODENAME_SERVER=https://127.0.0.1:7400 CODENAME_CA_FILE="$HOME/codename-management-ca.pem" \
  codename auth login --ssh ops@cp.example.test --context team --account owner
codename auth status -o json
codename status -o json
```

SSH 설정과 관리 CA가 컨텍스트에 저장되므로 이후 명령에는 두 환경 변수가 필요 없습니다.
[CLI 연결 설정](cli.md#연결-설정)에서 환경 변수와 컨텍스트의 우선순위를 확인하세요.

HTTPS 관리 호스트 이름을 쓰는 설치에서는 로그인한 뒤 [관리자 패스키](passkeys.md)를 추가해 웹 승인과 적용을 확인할 수 있습니다. IP 주소로 접속하는 기본 설치에서는 TOTP를 사용하세요.

## 도중에 끊겼을 때

`sudo codename setup --status -o json`은 등록을 바꾸거나 파일을 지우지 않습니다.
다른 터미널에서 등록 중이라면 해당 작업을 마치거나 중단한 뒤 `next`를 확인하세요.

| `phase` | `next` | 다음 동작 |
| --- | --- | --- |
| `Pending` | `begin` | `sudo codename setup --account owner`를 실행하세요. 서버가 이때 설정 토큰을 검증합니다. |
| `Pending` | `verify` | `expiresAt` 전에 `sudo codename setup --resume`을 실행하세요. 앱에 이미 등록했다면 새 번호만 입력하세요. |
| `Pending` | `renew` | 설치 때 쓴 UUID와 아래 명령으로 설정 토큰을 다시 발급하세요. |
| `Ready` | `done` | 등록이 끝났습니다. 임시 등록 파일이 남아 있으면 `sudo codename setup --resume`으로 번호 없이 정리하세요. 계정과 복구 코드를 다시 만들지 않습니다. |

설정 토큰은 발급 후 10분 안에 한 번 사용합니다. 등록을 시작하면 서버 도구는 사용한 토큰과 등록 정보를
`/etc/codename/setup-token.pending`(root 전용 `0600`)에 보관하고 원본 토큰 파일을 지웁니다.
**이 파일 전체를 인증 앱에 넘기지 마세요.** 등록 시작 후 5분 안에 인증해야 합니다.
번호가 거부되면 시계를 확인하고 새 번호로 재개하세요. 기존 복구 코드 파일이 있으면 안전한 위치로 옮기세요.
강제 종료 후에는 명령이 종료된 것을 확인하고 남은 `/run/.codename-setup-*` 파일도 보호해 정리하세요.

시작 직후 응답을 잃으면 이미 사용한 토큰 파일이 남아 `begin`으로 표시될 수 있습니다.
같은 계정으로 재시도한 뒤 `renew`가 나오면 아래 절차를 따르세요.
`codename-server init --resume`은 기존 미완료 등록을 무효화합니다. 새 등록 URI로 앱 항목을 교체하세요.

```sh
sudo /usr/local/bin/codename-server init --resume --installation "$installation_id" \
  --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
  --identity-key-file /etc/codename/identity.key \
  --setup-token-file /etc/codename/setup-token
sudo codename setup --account owner
```

## 설치 프로그램에서 호출할 때

비밀번호와 인증 번호를 각각 root 소유 `0600` 일반 파일 한 줄로 준비하세요. 절대 경로를 사용하고
다른 사용자가 쓸 수 없는 root 소유 디렉터리에 두세요. 예시는 `/run/first-admin`을 `0700`으로 미리 준비한 경우입니다.

```sh
sudo codename setup --account owner --password-file /run/first-admin/password \
  --totp-uri-file /run/first-admin/authenticator.uri --non-interactive -o json
# 인증 앱으로 URI를 가져온 뒤 새 번호 파일을 준비합니다.
sudo codename setup --resume --totp-file /run/first-admin/code --non-interactive -o json
```

첫 호출은 `verify`에서 멈춥니다. `--totp-uri-file`은 URI만 담은 새 `0600` 파일을 만들며 기존 파일은
덮어쓰지 않습니다. 같은 계정으로 재개할 때는 이 옵션을 생략하거나 다른 새 경로를 쓰세요.
이때 비밀번호 파일을 다시 읽지 않습니다. `done`에서는 두 호출 모두 입력 파일을 읽지 않습니다.
파일 입력과 내보낸 URI는 호출자가 사용 직후 지워야 합니다.

`-o json`은 표준 출력에 JSON 한 줄을 씁니다. 안내는 표준 오류로 보냅니다. 종료 코드 0은 조회 또는
해당 단계가 성공했다는 뜻입니다. `renew` 조회도 성공이므로 완료 여부는 `next=done`으로 판단하세요.
잘못된 인자나 실행 권한은 2, 인증 거부·만료는 3입니다. 그 밖의 오류나 출력 중단 시에는 API 서비스와 경로를
확인하고 `--status`부터 다시 조회하세요.

### 경로를 바꾼 설치

[역할 배치](../deploy/roles/README.md#설치-db-초기화와-설정-토큰)로 직접 설치했다면
root 셸에서 실제 API 계정, 소켓과 토큰 경로로 서버 도구의 파일 입력을 사용하세요.
이 도구는 잘못된 인자·권한에 2, 그 밖의 실패에 1을 반환합니다.

```sh
first_admin() {
  /usr/local/bin/codename-server init --first-admin --api-uid "$(id -u codename-api)" \
    --socket /run/codename/bootstrap/local.sock --setup-token-file /etc/codename/setup-token "$@"
}
first_admin --status
first_admin --account owner --password-file /run/first-admin/password
# 연동 도구로 pendingFile JSON의 totpURI 필드만 인증 앱에 전달합니다.
first_admin --resume --totp-file /run/first-admin/code
```
