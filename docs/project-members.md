# 프로젝트 읽기 회원 초대와 회수

[English](en/project-members.md) · [설계 판정](design/rulings/project-reader-membership.md) · [사람 계정 로그인](first-admin.md)

조직 관리자는 기존 계정에 **조직 내 프로젝트 하나의 읽기 권한**을 부여할 수 있습니다.
회원은 해당 프로젝트의 모든 환경과 앱의 구성·상태를 볼 수 있습니다. 앱 설정에 평문 비밀을 넣지 마세요.
배포, 승인, 로그, 시크릿, 인프라, 토큰 관리와 회원 명부는 열리지 않습니다. 관리자 승격은 지원하지 않습니다.

## 계정 준비

이미 로그인할 수 있다면 새 계정을 만들지 마세요. 초대받을 사람이 콘솔의 초대 수락 화면에서 내 계정 ID를 확인하거나
`codename auth status -o json`의 `subjectRef`를 관리자에게 전달합니다. 조직이 하나도 없어도 가능합니다.

필요한 경우에만 설치 호스트의 운영자가 **기록되지 않는 전용 터미널**에서 다음을 실행합니다.
설치된 API 서비스 계정을 쓰며 첫 관리자 등록을 마친 상태여야 합니다.

```sh
sudo -u codename-api /usr/local/bin/codename-server member-account \
  --administrator owner --account reader
```

1. 기존 관리자가 비밀번호를 입력합니다. 새 사용자는 자신의 비밀번호를 두 번 입력하고, 화면에 표시되는 키를 본인의 인증 앱에 등록한 뒤 새 계정의 6자리 번호를 입력합니다.
2. 기존 관리자가 새 인증 번호로 확인합니다. 서로의 인증 정보를 볼 수 없도록 하세요. 등록 키와 복구 코드 10개는 터미널에만 한 번 표시됩니다. 새 사용자가 안전하게 보관합니다.
3. 성공하면 표준 출력에 `userRef`가 나옵니다. **이 단계에서는 세션과 조직 권한이 생기지 않습니다.** 사용자가 관리 주소에 이미 허용된 접속 경로에서 자신의 계정으로 로그인합니다. 사용자에게 호스트 접근 권한을 부여할 필요는 없습니다.

등록이 끝난 뒤 복구 코드 표시만 실패했다면 같은 계정을 재등록하지 마세요. 먼저 본인이 로그인하여 계정 상태를 확인하세요.

## 관리자 작업

콘솔의 조직 설정에서 계정 UUID와 프로젝트를 확인하고, 조회 범위에 동의한 뒤 새 인증 번호로 초대 코드를 발급합니다.
CLI에서는 아래 변수에 조직·프로젝트·계정 UUID를 넣고 `GEN`에는 방금 조회한 프로젝트의 `metadata.generation`을 넣으세요.
사람 계정으로 로그인한 터미널에서 작업마다 새 인증 앱 번호를 입력합니다.

```sh
codename org list -o json
codename project list --org-id "$ORG" -o json
codename project show --org-id "$ORG" --project-id "$PROJECT" -o json
codename member list --org-id "$ORG"
codename member invites --org-id "$ORG"

private_dir=$(mktemp -d) || exit 1
codename member invite --org-id "$ORG" --user-id "$USER_ID" \
  --project-id "$PROJECT" --base-generation "$GEN" \
  --invite-file "$private_dir/invite.code"
```

`invite`의 출력에서 초대 `id`를 확인합니다. **조직 ID, 프로젝트 ID, 초대 ID와 일회용 코드**를 본인 확인을 마친 수신자에게 비공개로 전달하세요.
이메일은 발송되지 않습니다. 코드는 10분간 유효하며 새 파일(`0600`)에만 기록됩니다. 기존 파일은 덮어쓰지 않습니다.
코드를 명령행, URL, 화면 캡처, 작업 기록에 남기지 마세요. 콘솔에서 코드를 닫거나 파일을 잃어버리면 목록에서 취소한 뒤 새로 발급합니다.
목록이 길면 `--page-size`와 결과의 `--page-token`을 사용하세요.

## 수신자 작업

본인 계정으로 콘솔에서 초대를 수락하거나, 받은 코드 한 줄을 본인만 읽을 수 있는 일반 파일(`0600`)에 저장합니다.
`CODE_FILE`은 그 파일의 경로입니다. 조직과 프로젝트를 확인한 뒤 실행하세요.

```sh
codename member accept --org-id "$ORG" --invitation-id "$INVITE_ID" \
  --project-id "$PROJECT" --invite-file "$CODE_FILE"
```

수락 즉시 이 계정의 모든 로그인 세션이 끝납니다. 양쪽 모두 코드 파일을 안전하게 폐기하세요.
다시 로그인하면 콘솔에서 허용된 프로젝트의 환경과 앱을 탐색할 수 있습니다. CLI에서는 다음을 사용합니다.

```sh
codename org list -o json
codename project list --org-id "$ORG"
codename env list --org-id "$ORG" --project-id "$PROJECT"
codename app list --org-id "$ORG" --project-id "$PROJECT" --environment-id "$ENV"
```

## 취소와 회수

`Pending`인 초대만 취소할 수 있습니다. 프로젝트 세대나 인증·정책이 변경되었거나 전달이 불확실하면 목록을 먼저 확인하세요.
만료된 초대는 사용할 수 없습니다. 이미 수락한 경우에는 회원 권한을 회수해야 합니다.

```sh
# 아직 사용하지 않은 초대 취소
codename member cancel --org-id "$ORG" --invitation-id "$INVITE_ID"

# 수락한 회원의 권한을 영구 회수
codename member revoke --org-id "$ORG" --user-id "$USER_ID"
```

**회수하면 이 계정을 같은 조직에 다시 초대할 수 없습니다.** 계정의 모든 세션과 이 조직에서 해당 계정이 발급한 토큰은 무효화됩니다.
계정과 앱 데이터는 보존됩니다. 취소·수락·회수는 활성 항목의 세대 `1`을 사용합니다.
관리자 자신이나 다른 관리자의 권한은 이 명령으로 회수할 수 없습니다.
