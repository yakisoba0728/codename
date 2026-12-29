# PR 프리뷰 열기와 공유 링크 회수

[English](en/preview-access.md) · [에지 설치](edge-install.md) · [프로젝트 회원](project-members.md) · [설계 판정 D-070](design/00-decisions.md#d-070-pr-프리뷰-접근-증표와-에지-집행-d-026-보강)

기본 상태에서는 접속 기능이 꺼져 있습니다. 운영자가 아래의 전용 도메인, 서명자와 에지를 준비하면
같은 저장소의 PR로 배포한 앱을 열 수 있습니다. **주소만 아는 사람은 앱에 접근할 수 없습니다.**

## 열기와 회수

1. 고정된 HTTPS 관리 주소에서 사람 계정으로 로그인합니다. 관리자는 앱의 배포가 끝난 PR에서 **접속 및 공유**를 선택합니다.
   읽기 회원은 초대받은 프로젝트의 환경과 앱을 연 뒤 **PR 번호별 미리보기 접속**을 선택합니다.
   세대와 커밋을 확인한 다음 **미리보기 열기**로 같은 탭에서 이동합니다.
2. 관리자는 **공유 링크 만들기**에서 유효 시간을 정한 뒤 새로 인증합니다. URL은 발급 직후 한 번만 복사할 수 있습니다.
   링크를 받은 사람은 로그인 없이 여러 번 열 수 있습니다. 공개 이슈, 로그나 분석 도구에 넣지 마세요.
3. 공유를 끝내려면 같은 화면의 링크 ID와 만료 시각을 확인하고 **회수**를 선택해 다시 인증합니다.
   응답이 유실되었으면 목록을 새로 고치고 해당 ID를 회수하세요. 같은 요청을 반복해도 원래 URL은 다시 표시되지 않습니다.

CLI에서는 같은 관리 출처의 사람 세션을 사용합니다. 아래 Bash 예에서 조직, 프로젝트와 프리뷰 그룹의 UUID를 먼저 지정합니다.
`status`의 PR 번호, 현재 세대와 전체 소문자 SHA를 확인해 각각 `NUMBER`, `GENERATION`, `HEAD_SHA`에 넣습니다.
회수할 때는 `share` 또는 `status` 결과의 링크 UUID를 `LINK_ID`에 넣습니다. 각 명령은 필요한 경우에만 실행합니다.

```bash
scope=(--org-id "$ORG" --project-id "$PROJECT" --preview-group-id "$GROUP")
codename preview status "${scope[@]}" -o json

pr=(--number "$NUMBER" --generation "$GENERATION" --head-sha "$HEAD_SHA")
codename preview open "${scope[@]}" "${pr[@]}" --link-file member.url
codename preview share "${scope[@]}" "${pr[@]}" --ttl-seconds 3600 --link-file share.url
codename preview revoke "${scope[@]}" "${pr[@]}" --link-id "$LINK_ID"
```

`--link-file`은 새 보호 파일을 만듭니다. 파일의 **전체 URL**을 신뢰하는 브라우저에서 열고, 더 이상 필요하지 않으면 안전하게 제거합니다.
멤버 URL은 발급 후 **60초 이내 한 번**만 열 수 있습니다. 프리뷰 멤버 세션은 최대 12시간이며 원래 로그인과 프리뷰 중 먼저 끝나는 시각을 넘지 않습니다.
공유 링크는 기본 1시간, 최대 7일이며 프리뷰가 먼저 끝나면 함께 만료됩니다. 새 커밋, 재개, PR 종료, 권한 회수, 신뢰 세대 변경 뒤에는
기존 링크나 쿠키를 재사용할 수 없습니다.

## 운영자가 준비할 범위

- 하나의 명시된 설치·조직·프리뷰 그룹, 단일 등록 에지와 전용 DNS 영역을 사용합니다. 관리 주소는 이 영역 밖에 둡니다.
  전용 영역을 일반 라우트, 관리 도메인이나 사용자 콘텐츠와 공유하지 마세요.
  예를 들어 앱 `blog`의 PR 17은 `pr-17-blog-preview.pr.example.test`를 사용합니다. 첫 라벨은 63자 이하여야 합니다.
- 운영자가 별도로 DNS와 HTTPS 인증서, Traefik의 전용 HTTPS 진입점 및 파일 공급자를 준비합니다.
  프리뷰 설정은 DNS 레코드나 인증서를 만들지 않습니다. Traefik과 검증기는 같은 루프백 네트워크를 사용해야 합니다.
  원래 Host를 유지하고, 외부의 전달 헤더를 신뢰하지 않으며, TLS 종료 후 `X-Forwarded-Proto: https`를 보냅니다.
  교환 요청의 본문·쿠키·응답과 서명 파일이 로그나 진단 자료에 들어가지 않도록 합니다.
- 프리뷰 배치 그룹에 지정된 에지가 필요합니다. 현재 지원 범위는 검증된 PR 빌드, Docker 웹 서비스 한 개,
  복제본 한 개, HTTP 포트 한 개, 별도 일반 라우트가 없는 배포입니다. 레지스트리의 별도 풀 자격이 필요한 앱은 지원하지 않습니다.
  서버의 사설 주소, 에지의 `peers` 또는 `peerRanges`와 워크로드가 서명한 최신 실제 게시 포트가 일치해야 합니다.
- 단일 에지의 영속 저널을 유지합니다. 여러 독립 프록시 사이에 교환 코드를 분산하지 마세요.
  서명자에서 에지로 서명 상태를 읽기 전용으로 전달할 경로가 필요합니다. 이 기능에는 원격 파일 전송기가 포함되지 않습니다.

## 관리 API와 서명자

두 Linux 서비스는 서로 다른 일반 사용자로 실행합니다. 각 서비스의 `CODENAME_PREVIEW_ACCESS_FILE`에
해당 사용자 소유의 모드 `0400` JSON 파일 절대 경로를 지정합니다. 이 변수 자체를 생략하면 해당 역할에서 기능이 꺼집니다.
예시의 UUID, UID, 등록 세대, 키, 경로와 영역은 실제 설치 정보로 바꿉니다. `groupId`에는 프리뷰 그룹의 ID를 사용합니다.

API 설정의 예입니다. `peerUid`는 서명자 UID입니다.

```json
{
  "scope": {
    "installationId": "<installation UUID>",
    "orgId": "<organization UUID>",
    "groupId": "<preview group UUID>",
    "agentId": "<edge agent UUID>",
    "enrollmentGeneration": 1,
    "zone": "pr.example.test"
  },
  "socket": "/run/codename/preview-ipc/signer.sock",
  "peerUid": 32002,
  "publicKey": "<64 lowercase hexadecimal characters>"
}
```

서명자 설정은 같은 `scope`, `socket`, `publicKey`를 사용합니다. 아래 필드를 병합하며 `peerUid`는 API UID로 바꿉니다.

```json
{
  "peerUid": 32001,
  "seedFile": "/etc/codename/preview-keys/preview.seed",
  "stateFile": "/var/lib/codename/preview-state/preview-access.v1"
}
```

- 기존 작업 서명 키와 구분한 전용 Ed25519 키를 사용합니다. 시드 파일은 서명자 소유의 원시 32바이트 단일 일반 파일이고
  권한은 `0400` 또는 `0600`입니다. API와 에지에는 공개 키만 둡니다.
- 키, 소켓과 서명 상태는 각각 다른 디렉터리에 둡니다. 소켓과 상태 디렉터리는 서명자 소유로 두고 전용 그룹을 구분합니다.
  예를 들어 각각 모드 `2750`으로 두고 API는 소켓 그룹에, 읽기 전용 전달 계정은 상태 그룹에 둡니다.
  서명자는 소켓을 `0660`, 상태 파일을 `0640`으로 만듭니다.
- 관리 API는 로컬 TLS 또는 루프백에서 들어오는 설정된 TLS 종료 경로만 허용합니다. 프리뷰 자격으로 관리 API를 호출할 수 없습니다.

## 에지

등록한 Docker 에지의 `CODENAME_AGENT_RUNTIME_CONFIG_JSON`에서 기존 `edge` 객체의 **`preview` 필드 값**으로 다음을 지정합니다.
기존 세션 등록 정보와 저널을 유지합니다. 별도 에지 세션 파일을 쓰는 배포는 `CODENAME_AGENT_EDGE_SESSION_FILE`을 유지합니다.

```json
{
  "groupId": "<preview group UUID>",
  "zone": "pr.example.test",
  "listener": "127.0.0.1:17742",
  "publicKey": "<same public key>",
  "stateFile": "/run/codename-preview/preview-access.v1",
  "publishHttps": true
}
```

리스너는 Traefik과 관리 API가 쓰지 않는 전용 루프백 포트여야 합니다. 에지가 읽는 파일은 서명자가 원자적으로 교체하는
`preview-access.v1`과 바이트 단위로 같아야 합니다. 디렉터리 전체를 읽기 전용으로 연결하거나 보호된 전달 경로에서 원자적으로 교체합니다.
파일에 그룹 쓰기나 기타 사용자 권한을 부여하지 않습니다. 서명자는 약 10초마다 상태를 갱신합니다.
서명자와 에지의 시각이 일치해야 하며, 상태는 발급과 수신 중 이른 시각으로부터 60초 뒤에 만료됩니다.

## 상태 확인과 장애 대응

- 활성 배포의 서명된 워크로드 보고를 검증하면 에지는 해당 호스트의 잠긴 교환 화면을 게시합니다.
  직접 주소만 열면 잠금 안내가 표시됩니다. 관리 화면에서 같은 세대를 열면 예약 경로가 URL 조각을 지운 뒤 코드를 교환합니다.
  호스트 전용 쿠키 `__Host-codename-preview`는 `Secure`, `HttpOnly`, `SameSite=Lax`입니다.
  앱에는 쿠키, 인증 헤더와 교환 본문을 전달하지 않습니다. 앱 자체의 쿠키 로그인과 서비스 워커는 지원되지 않습니다.
- 목록에 배포가 보여도 서명자가 현재 리비전, 완료된 작업, 에이전트 세션 및 사설 게시 포트를 검증할 수 없으면 발급하지 않습니다.
  관리 출처, 그룹과 에지 등록 세대, 최근 보고, 전용 공개 키, 상태 파일 전달, 저널 권한과 Traefik 설정을 확인합니다.
- 교환할 수 없으면 URL의 일부를 다시 보내지 말고 관리 화면에서 새로 엽니다. 공유 링크를 잃으면 ID로 회수한 뒤 새로 발급합니다.
  회수나 만료는 진행 중인 요청과 WebSocket·SSE 양방향에도 적용됩니다. 에지 연결이 끊겨도 기존 승인 상태는 최대 60초만 유효합니다.
  에지를 재시작하면 브라우저 세션은 사라지며 이미 사용한 코드와 회수 순번은 저널에 남습니다.
- 기능을 해제하려면 먼저 공유 링크를 회수하고 해당 그룹의 자동 배포를 해제합니다. 상태 반영을 확인한 뒤 에지의
  `preview` 필드와 각 역할의 전용 환경 변수를 제거합니다. 이전 PR이 점유한 이름은 다른 그룹이 재사용하지 못하도록 예약을 유지합니다.
