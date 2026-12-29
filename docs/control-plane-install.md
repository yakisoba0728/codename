# 단일 호스트 컨트롤 플레인 설치

[후보 설치기](../deploy/install/install.py)는 서명한 v0.1 후보를 확인하고 서버·CLI·goose와 전용 PostgreSQL을 준비한다. 네 역할 설치와 기동, 이관, 관리 API의 로컬 상태 조회에는 기존 `codename-server install control-plane plan|preflight|apply`를 사용한다. 서버에 [역할별 배포 파일](../deploy/roles/README.md)이 내장되어 있다.

## 빈 호스트에서 설치기로 시작하기

[빠른 시작](quickstart.md#첫-실행-마법사로-hello-배포하기)은 설치와 첫 관리자 등록 뒤 노드 연결, Hello 배포와 복귀까지 이어집니다.
다음은 공식 RC 압축 파일을 직접 검증하는 예입니다. 전용 Ubuntu 24.04 amd64 호스트에 systemd, Python 3.12,
iproute2를 준비하고 새 Docker를 선택하면 iptables도 준비하세요. 설치기와 후보, 도구는 링크 없이 root 소유로 두고
상위 디렉터리를 포함해 그룹·기타 쓰기 권한을 제거합니다. 신뢰할 수 있는 별도 경로에서 받은 설치기, 커밋과 RC 버전을 사용하세요.

```bash
read -r -p '독립적으로 확인한 예상 커밋 SHA 40자리 입력 ' SHA
read -r -p '독립적으로 확인한 RC 버전 입력 ' RC
candidate() {
  sudo /usr/bin/python3 -I /root/install.py \
    --archive /root/candidate-linux-amd64.tar.gz --source "$SHA" \
    --version "$RC" --fetch-cosign "$@"
}
candidate --verify-only
candidate --bundled --fetch-docker --isolation evaluation --gateway-ip 10.0.0.5 --first-admin owner
```

`--verify-only`는 서명과 버전을 확인하고 호스트나 DB 구성 없이 종료합니다.
`--archive`는 `/var/lib` 아래 비공개 임시 경로를 사용하며 경로 이탈, 링크와 중복 파일을 거부합니다.
`--bundle`로 이미 푼 디렉터리를 지정할 수도 있습니다. `--fetch-cosign`은 GitHub에서
고정 SHA-256의 cosign v3.1.6을 내려받아 이번 실행에만 사용합니다.
미리 준비했다면 `--cosign /절대/경로`로 교체하세요. 공식 RC의 서명 검증에는 별도 네트워크 연결이 필요할 수 있습니다.

| 데이터베이스와 호스트 | 선택할 옵션 |
| --- | --- |
| 기존 로컬 Docker에 전용 PostgreSQL 생성 | `--bundled` |
| Docker가 없는 새 제어면 | `--bundled --fetch-docker` |
| 새 제어면에 고정 Docker 파일을 별도로 준비함 | `--bundled --docker-archive /root/docker-29.10.1.tgz` |
| Docker Hub에 연결할 수 없는 제어면 | `--bundled --postgres-archive /root/postgres.tar`와 기존 Docker 또는 `--docker-archive` |
| 외부 전용 PostgreSQL 18 | `--database-admin-dsn-file /root/codename-db-admin.dsn` |

새 Docker를 선택하면 [버전 잠금](../tools/versions.lock)과 설치기 양쪽에서 Linux x86_64용 29.10.1 압축 파일의
SHA-256을 대조합니다. `--fetch-docker`는 `download.docker.com`에서 해당 압축 파일을 받습니다.
설치기는 기존 Docker 실행 파일·데이터·서비스를 인수하지 않습니다. 전용 도구는 `/usr/local/libexec/codename/docker`,
유닛은 `codename-docker.service`, 데이터는 `/var/lib/codename-install/engine-data`에 둡니다.
제어면의 관리 소켓은 root 그룹 전용입니다. Docker가 호스트의 네트워크와 방화벽 규칙을 관리하므로
적용 전에 충돌 여부를 확인하세요. 전용 CLI로 상태를 확인할 때는 `sudo /usr/local/libexec/codename/docker/docker version`을 사용합니다.

**오프라인에서 PostgreSQL 준비하기**. 네트워크에 연결된 준비 호스트의 Docker에서 고정된 인덱스와 Linux amd64 레이어를 저장합니다. 인덱스가 유지되는 containerd 이미지 저장소를 사용합니다.

```bash
PG_IMAGE=docker.io/library/postgres@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328
docker image pull --platform linux/amd64 "$PG_IMAGE"
docker image save --output postgres.tar "$PG_IMAGE"
```

압축하지 않은 tar 파일을 후보와 분리해 설치 호스트의 root 전용 경로에 둡니다. 설치 계획과 적용에 `--postgres-archive /root/postgres.tar`를 추가합니다. 설치기는 512 MiB 이하의 입력에서 고정된 인덱스와 해당 플랫폼이 참조하는 파일만 검증해 가져옵니다. 입력의 태그와 다른 이미지는 무시합니다. 아카이브 지정 시 Docker Hub에서 대체 이미지를 받지 않습니다. 재개할 때 이미지가 이미 캐시에 있으면 이 옵션을 생략할 수 있습니다. Docker와 Cosign도 직접 준비하면 두 도구를 다운로드하지 않습니다. 공식 후보의 서명 검증에 필요한 연결은 별도로 확인합니다.

실제 사설 주소와 옵션을 검토한 뒤 마지막 명령에 `--apply`를 추가하고 `install`을 입력하세요.
`--first-admin owner`는 서버 기동 확인 후 설치 호스트 터미널에서 기존 `codename setup`으로 이어갑니다.
`--yes`와 함께 쓸 수 없습니다. 다른 문자로 된 계정 이름이나 비대화형 등록은 [별도 등록 명령](first-admin.md)을 사용합니다.

설치 기록이 남은 경우 아래처럼 재개합니다. 원래 패키지·커밋·신뢰 입력과 Docker 옵션은 다시 지정해야 합니다.
기록한 UUID, 주소, 격리 프로필, DB 종류와 경로·포트만 복원하며 확인이나 비밀 값을 기억하지 않습니다.

```bash
candidate --resume --fetch-docker --first-admin owner --apply
```

기존 Docker 또는 외부 DB를 썼다면 `--fetch-docker`를 빼세요. 중단 전에 기록이 저장되지 않았다면
처음 명령을 재검토하세요. 이미 준비된 서비스를 바꾸거나 중지한 DB·Docker를 자동으로 다시 기동하지 않습니다.
제어면 서비스 등록을 제거해도 전용 Docker 엔진과 DB 데이터는 보존됩니다.

## 서명한 후보에서 시작하기

Ubuntu 24.04 LTS amd64 전용 호스트에 systemd, Python 3.12, iproute2와 아래의 시스템 도구를 준비한다. 기존 Docker로 번들 DB를 사용하는 아래 예제는 이 호스트의 Docker Engine과 `/usr/bin/docker`, 표준 소켓 `/run/docker.sock`을 사용한다. 외부 DB를 고르면 Docker를 호출하지 않는다.

1. [후보 패키지](../scripts/release/README.md)를 별도 디렉터리(예시에서는 `/root/candidate`)에 푼다. 설치기 `/root/install.py`는 별도로 신뢰한 소스에서 준비한다. 검증 전에는 패키지 안의 스크립트나 실행 파일을 실행하지 않는다.
2. Linux amd64 cosign v3.1.6을 `/usr/local/bin/cosign`에 준비한다. 다른 위치는 `--cosign /절대/경로`로 지정한다. 설치기는 소스의 `tools/runner-tool-releases.lock`에 고정된 SHA-256(`318a99ade4156a0c4113aa983b46c0a0830fa7896a096c63121ee47b610a94c6`)을 확인한다. 설치기와 도구, 입력 파일, 후보와 상위 디렉터리는 모두 root 소유로 두고 그룹·기타 쓰기 권한과 링크를 허용하지 않는다. 후보 실행 파일의 실행 권한은 보존한다.
3. 로컬 시험에서는 빌드 담당자에게 별도로 받은 40자리 소문자 커밋 SHA를 `SHA`에 지정하고, 별도로 신뢰한 cosign **공개 키**를 `/root/candidate-trust.pub`에 둔다. 패키지 안의 공개 키나 `SOURCE_COMMIT`을 신뢰 근거로 사용하지 않는다.

다음 한 명령으로 같은 호스트에 평가용 DB와 컨트롤 플레인을 설치한다. 계획을 확인한 뒤 터미널에 `install`을 입력한다. `--apply`를 빼면 서명 검증과 호스트 점검, 계획 출력까지만 수행한다. 자동화에서는 검토한 명령에 `--apply --yes`를 사용한다.

```bash
sudo /usr/bin/python3 -I /root/install.py --bundle /root/candidate \
  --source "$SHA" --local-key /root/candidate-trust.pub \
  --bundled --isolation evaluation --apply
```

외부 PostgreSQL 18을 사용하려면 아래의 전용 DB와 관리자 파일을 먼저 준비한다. 사설망의 노드가 접속할 주소가 필요하면 처음부터 이 호스트의 실제 사설 IPv4로 `--gateway-ip`를 지정한다.

```bash
sudo /usr/bin/python3 -I /root/install.py --bundle /root/candidate \
  --source "$SHA" --local-key /root/candidate-trust.pub \
  --database-admin-dsn-file /root/codename-db-admin.dsn --gateway-ip 10.0.0.5 --apply
```

- 로컬 시험은 `CHANNEL=local`, `VERSION=local-<SHA>`와 시험 키를 사용한다. 공식 RC는 `--local-key ...`를 `--version v0.1.0-rc.1`처럼 예상 RC 버전으로 바꾼다. 이 모드는 `CHANNEL=rc`와 [출시 워크플로의 신원·발급자](../scripts/release/README.md)를 요구한다. 로컬 키로 대체하지 않는다. 이 절차는 후보 설치용이며 공개 채널 승격·TUF 판정을 대신하지 않는다.
- 설치기는 `SHA256SUMS.sigstore.json` 및 `linux-amd64/<실행 파일>.sigstore.json`으로 매니페스트와 서버·CLI·에이전트·goose를 검증하고, 전체 파일 목록·체크섬·BOM·도구 잠금·버전 출력을 대조한다. 에이전트 설치는 [노드 설치](node-install.md)에서 진행한다.
- `--bundled`는 [D-008의 PostgreSQL 18.7 이미지](../tools/versions.lock)를 digest로 고정한다. 이미지와 별도 아카이브가 모두 없으면 DNS와 Docker Hub HTTPS를 점검하고 확인 후 내려받는다. 전용 브리지와 컨테이너 이름은 `codename-pg-<설치 UUID>`다. DB는 호스트의 `127.0.0.1:15432`로 연결하며 다른 포트는 `--postgres-port`로 처음부터 지정한다. `--restart unless-stopped`를 사용한다. 1 GiB 평가는 미리 빌드한 이미지 배포 전용이다.
- 설치기가 첫 적용 시 UUID를 생성한다. 따로 관리하려면 처음부터 `--installation UUID`를 준다. **중단 후에는 원래 패키지와 같은 명령으로 재실행한다.** `/var/lib/codename-install`의 root 전용 기록이 패키지·옵션과 Docker 자원 ID를 고정한다. 다른 설치나 변경된 파일을 덮어쓰지 않는다. 기존 DB·Docker 자원이나 실패한 단계의 데이터를 자동 삭제하지 않는다.
- 번들 DB의 데이터는 `/var/lib/codename-install/data`에 있다. 관리자 URL `admin.dsn`과 읽기 전용으로 마운트하는 `postgres.password`는 같은 상위 디렉터리의 root 소유 `0400` 파일이다. **컨테이너를 다시 시작할 때도 비밀번호 파일이 필요하다.** 기록과 데이터를 임의로 수정하거나 제거하지 않는다. 중지된 DB는 원인을 확인한 뒤 기록된 컨테이너를 직접 기동한다. 새 컨테이너로 대체하지 않는다.

성공하면 [설치 후 인계](#설치-후-인계)로 이동한다. 관리자 DB 접속·권한과 실제 기동 검사는 적용 중 실행하는 서버 `preflight`, `apply` 단계에서 완료한다.

## 먼저 준비할 항목

번들 DB를 선택하면 전용 DB와 관리자 URL 파일은 설치기가 만든다. 다음 목록의 수동 DB 준비는 외부 DB를 사용할 때만 필요하다.

- Ubuntu 24.04 LTS amd64 전용 호스트를 systemd로 부팅한다. `systemctl`, `systemd-sysusers`, `systemd-tmpfiles`, `df`, `ss`가 `/usr/bin`에 있어야 한다. 신규 설치에는 기존 `/etc/codename`, `/run/codename`, 같은 이름의 서비스 계정이나 사용자 지정 유닛을 사용하지 않는다.
- 후보 설치기가 `/usr/local/bin/codename-server`, `/usr/local/bin/codename`과 [고정 도구 목록](../tools/versions.lock)의 goose v3.30.2를 `/usr/local/libexec/codename/goose`에 root 소유 `0755`로 배치한다. 개별 명령을 직접 쓸 때만 별도로 검증한 실행 파일을 미리 준비한다. 도구와 상위 디렉터리는 root만 변경할 수 있어야 한다.
- 쓰기 가능한 PostgreSQL 18 서버에 비어 있는 전용 DB를 먼저 만든다. 이 자동 설치 경로는 클러스터에 기존 Codename 기반 역할이 없는 상태를 지원한다. 관리자에게는 DB 소유권과 역할 생성 권한이 필요하다. 백업 역할에 `BYPASSRLS`를 부여할 수 있어야 하며, 역할별 로그인과 멤버십도 생성할 수 있어야 한다. 전용 클러스터의 초기 관리자를 사용한다. DBA가 미리 역할을 만든 환경이나 복원은 [기존 개별 명령](../deploy/roles/README.md)을 따른다.
- 관리자 PostgreSQL URL 하나를 `/root/codename-db-admin.dsn` 같은 root 소유 `0400` 일반 파일에 둔다. 상위 경로는 root가 관리하며 심볼릭 링크를 두지 않는다. 이 입력과 goose는 설치 디렉터리 밖에 둔다. 비밀번호를 인자나 셸 이력에 넣지 않는다. URL 형식은 `postgresql://USER:PASSWORD@db.internal:5432/codename?sslmode=verify-full&sslrootcert=/etc/ssl/certs/db-ca.pem`이다. 특수 문자는 URL 인코딩한다. 사용자와 DB를 명시하고 단일 호스트만 쓴다. 추가 옵션은 `connect_timeout`을 허용한다. `sslrootcert`를 지정한다면 네 역할과 goose가 읽을 수 있는 공개 CA 절대 경로를 쓴다. 루프백 IP 리터럴에만 `sslmode=disable`을 허용한다.
- 관리 API는 `https://127.0.0.1:7400`으로 고정한다. 게이트웨이는 기본 `127.0.0.1`의 운영 mTLS `7443/tcp`와 등록·복귀 TLS `7444/tcp`를 쓴다. 다른 호스트의 노드를 연결하려면 처음부터 `--gateway-ip`에 이 호스트에 할당된 RFC 1918 IPv4 주소를 지정한다. 접근할 노드만 해당 두 포트에 닿도록 네트워크를 미리 준비한다. 관리 주소는 그대로 유지된다.
- 관리자 DSN 파일은 `/root`에 둘 수 있다. DSN이 가리키는 `sslrootcert` 파일은 서비스에서도 읽어야 한다. `ProtectHome`과 `PrivateTmp`로 가려지는 `/root`, `/home`, `/run/user`, `/tmp`, `/var/tmp` 아래의 경로는 설치 전에 거부한다. 심볼릭 링크를 사용한다면 실제 대상도 서비스에서 읽을 수 있어야 한다.

## 설치 순서

후보 설치기가 실행하는 각 단계는 다음과 같다. 후보 설치기를 사용했다면 이 예시로 새 설치를 시작하지 않는다.

설치 UUID는 한 번만 생성해 기록한다. 예시의 주소는 실제 사설 IP로 바꾸거나, 같은 호스트에서만 평가할 때는 `--gateway-ip`를 생략한다. 아래는 Bash 예시다.

```bash
installation_id=$(cat /proc/sys/kernel/random/uuid)
printf '%s\n' "$installation_id"
server=/usr/local/bin/codename-server
options=(--installation "$installation_id"
         --database-admin-dsn-file /root/codename-db-admin.dsn
         --isolation standard --gateway-ip 10.0.0.5)

"$server" install control-plane plan "${options[@]}"
sudo "$server" install control-plane preflight "${options[@]}"
sudo "$server" install control-plane apply "${options[@]}"
```

1. `plan`은 인자를 검사하고 설치 경로, DB 준비 순서, 리스너 주소와 기동할 서비스를 출력한다. 일반 사용자로 실행할 수 있다. 입력 파일을 열거나 DB, systemd에 접속하지 않는다.
2. `preflight`는 root에서 서버 실행 파일과 도구, OS, 메모리, 디스크와 inode, 기존 설정 충돌을 검사한다. TCP 포트는 잠시 바인딩했다가 닫는다. 재시도 중 이미 열린 포트는 해당 systemd 유닛의 주 프로세스가 소유해야 한다. DB 버전·쓰기 가능 여부·권한·기존 역할과 설치 호스트 간 시각 차이를 조회한다. 1분 넘게 차이 나면 시간을 동기화한다. 새 역할이나 파일은 만들지 않는다.
3. `apply`는 점검을 다시 실행하고 설치 잠금을 얻는다. 계정을 만들고 실제 UID로 역할 설정과 IPC 상대를 연결한다. 작업 서명 키, 노드 CA, 별도의 관리 CA와 TLS 인증서, 신원 키, 등록용 MAC 키 및 용도별 시크릿 키를 생성한다. 역할별 디렉터리는 `0700`, 역할의 키와 설정은 `0400`이다. 같은 파일시스템에서 임시 디렉터리를 완성한 뒤 `/etc/codename`에 한 번에 배치한다.
4. 기존 `install database`와 같은 경로로 로그인 7개와 `/etc/codename/db/initial`의 UID별 `0600` 자격 파일, River 접근 정책과 내장 이관을 준비한다. 이어서 `init`의 설치 행·최초 서명 키 등록·설정 토큰 발급 절차를 실행한다.
5. systemd 템플릿과 역할별 drop-in을 설치하고 `/run/codename` 아래 IPC 경로를 만든다. systemd가 읽은 템플릿, drop-in, 사용자와 그룹을 확인한 뒤 `signer`, `worker`, `gateway`, `api` 순으로 부팅 시 자동 실행을 켜고 기동한다. 최대 1분 동안 각 유닛의 주 프로세스가 해당 TCP 포트와 IPC 소켓에서 수신 중인지 확인하고 API UID로 로컬 상태를 조회한다.

공통 UID는 `peers.env`에 둔다. API, worker, signer는 각 역할의 `environment`도 읽는다. API는 `/run/codename/transition/review.sock`으로 signer에 배포 전환과 보류된 작업의 재시도 조건을 확인한다. worker는 `/run/codename/sign/edge.sock`으로 경로 서명을 요청한다. signer는 `CODENAME_ROLE_CONFIG`로 지정한 `signer/server.json`을 함께 읽어 노드 등록과 일반 작업 서명도 제공한다. [앱 로그 수집](workload-logs.md)은 Docker 노드에서 별도로 켠다.

성공 시 관리 주소와 파일 경로만 안내하고 초기 자격 내용은 출력하지 않는다. 종료 코드 `0`은 성공, `1`은 점검 또는 실행 실패, `2`는 인자나 실행 사용자 오류다.

## 설치 후 인계

- 첫 관리자 설정에는 `/etc/codename/setup-token`을 사용한다. root 소유 `0600` 파일이며 [첫 관리자 등록과 재개](first-admin.md) 절차로 MFA 설정을 마친다. 상태는 `sudo -u codename-api /usr/local/bin/codename-server status --socket /run/codename/bootstrap/local.sock`으로 확인한다.
- 관리 클라이언트에 `/etc/codename/management-ca.pem`을 신뢰할 CA로 지정한다. 노드용 `/etc/codename/ca.pem`은 별도다. 작업 서명 키 ID는 `work-initial`, 공개 키는 `/etc/codename/work.pub`이다.
- `/etc/codename/recovery-master.age`는 root 소유 `0400` 복구용 마스터 키 사본이다. 안전한 오프라인 위치에 옮기고 보관을 확인한다. 초기 DB 준비가 완료된 뒤 관리자 DSN도 런타임과 분리해 보관한다. 설정 토큰과 마스터 키 사본은 설치 재실행으로 다시 만들지 않는다.

초기 설정이 끝나면 [로컬 진단](local-diagnostics.md)으로 네 역할의 파일을 확인하고
[노드 설치](node-install.md)를 진행한다. 등록 승인 후 [서버 상태](fleet-observability.md)에서
연결과 표본 시각을 확인한다.

## 중단 후 재실행

후보 설치기로 시작했다면 위의 한 명령을 다시 사용한다. 설치기 자체는 이미 배치한 실행 파일도 다시 검사한다. 개별 서버 명령을 쓰는 경우에는 설치를 시작한 릴리스에서 같은 UUID와 같은 인자로 `preflight`, `apply`를 다시 실행한다. UUID 생성 줄은 다시 실행하지 않는다. `/etc/codename/control-plane-install.json`은 root 전용 진행 기록이다. 직접 편집하지 않는다. `database` 단계가 기록된 뒤 개별 서버 명령에는 원래의 관리자 DSN과 goose 경로를 인자로 유지하되 두 파일을 다시 준비할 필요는 없다.

| 마지막 완료 단계 | 재실행 동작 |
| --- | --- |
| 설정 배치 전 | 동일한 sysusers 파일과 이미 만든 계정을 재사용한다. 공개되지 않은 임시 디렉터리는 사용하지 않는다. |
| `configured` | 기존 UID, 원본 설정과 키, DB 대상과 남아 있는 로그인 목록을 대조한다. 동일한 로그인으로 DB 준비와 미완료 이관을 재시도한다. |
| `database` | 설치 행과 최초 작업 키가 이미 커밋됐다면 같은 미완료 설치인지 확인한다. 이미 게시된 토큰 파일을 보존한다. |
| `setup` | 새 토큰을 발급하지 않고 기동 절차를 재시도한다. drop-in 설치 중 남은 임시 파일은 무시하고 누락된 파일만 배치한다. 이미 기동한 역할을 중지하지 않는다. |
| `running` | 설치 파일, systemd가 읽은 설정과 부팅 시 자동 실행 여부를 확인한다. `apply`는 기동 상태도 확인하며 중지된 서비스를 다시 시작하지 않는다. |

유닛 설정 불일치가 보고되면 해당 역할의 `systemctl cat codename-server@signer.service`와 같이 실제 템플릿과 추가 drop-in을 확인한다. 다른 디렉터리의 인스턴스 유닛이나 추가 drop-in을 자동으로 삭제하지 않는다. 원본 구성을 복원했다면 `sudo systemctl daemon-reload` 후 재시도한다.

다른 설치 UUID, 변경된 역할 UID·경로·파일·권한 또는 충돌하는 서비스가 있으면 멈춘다. 원본을 복원하고 해당 역할의 `systemctl status`와 `journalctl -u`를 확인한다. 실패 시 기존 데이터, DB 역할, 이미 완료한 이관과 기동된 서비스는 자동으로 삭제하거나 되돌리지 않는다. 첫 관리자 생성 전 토큰이 만료됐다면 다음 명령으로 명시적으로 재발급한다. 이전 토큰은 폐기된다.

```bash
sudo "$server" init --resume --installation "$installation_id" \
  --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
  --identity-key-file /etc/codename/identity.key
```

## 지원 범위와 한계

- 기본 `standard`는 워크로드와 호스트를 분리하며 2 GiB 환경을 기준으로 한다. `evaluation`은 신뢰하는 단일 팀용이다. 1 GiB에서는 이미지 배포만 사용한다. 커널 예약분을 고려해 `MemTotal` 기준 하한을 각각 1,800 MiB와 900 MiB로 두었다. `/etc`, `/run`, 임시 경로 각각에서 최소 64 MiB와 512개 inode를 확인한다. 이 하한은 설치 작업용 여유 공간이며 DB·로그·빌드 저장 공간은 별도로 산정한다.
- 후보 설치기의 실행 파일과 진행 기록을 놓는 파일시스템은 Linux `O_TMPFILE`을 지원해야 한다. 실행 파일 크기 외에 번들 데이터 경로에 512 MiB, 이미지가 없으면 Docker 저장소에 1 GiB의 여유 공간을 추가로 검사한다.
- 개별 서버 명령은 PostgreSQL 자체 설치나 Docker 작업을 수행하지 않는다. 후보 설치기는 번들 DB와 별도 워크로드 호스트의 `--node-only` 모드에서 Docker를 사용한다. 외부 방화벽·DNS·사설망 설정, 클라우드 자원 생성, 수동 설치의 자동 인수, 업그레이드, 복원, 공개 관리 접속 및 Tailscale 가입은 지원하지 않는다.
- 공급 접수·에지 중계·공급자 접수 IPC와 worker 릴리스 롤아웃 설정을 포함한다. [조직별 OCI 신뢰 키](oci-trust-install.md)·공급자 자격·노드 등록·백업 대상은 별도로 구성한다. 최초 서버 인증서와 작업 서명 키의 유효 기간은 365일, 노드 CA는 5년이다. 관리 CA 개인키는 발급 직후 폐기한다. 자동 갱신 및 수동 변경의 병합은 설치 명령 범위 밖이다.

## 외부 제품 동작의 근거

- [systemd-sysusers](research/sources-control-plane-install.md#자료-1)와 [systemd-tmpfiles](research/sources-control-plane-install.md#자료-2)의 지정 파일 처리와 `--create --prefix` 동작을 따른다.
- [systemctl](research/sources-control-plane-install.md#자료-3)의 `daemon-reload`, 인스턴스 유닛 `enable --now`, `is-active`, `show` 동작을 기준으로 기동과 확인을 분리했다.
- PostgreSQL 18의 [연결 URL](research/sources-control-plane-install.md#자료-4), [TLS 인증서 검증](research/sources-control-plane-install.md#자료-5), [역할 생성 권한](research/sources-control-plane-install.md#자료-6)을 참조했다. 지원하는 URL 옵션과 루프백 예외는 이 설치 명령의 범위다.
- [goose 공식 사용법](research/sources-control-plane-install.md#자료-7)에서 환경 파일과 `up` 실행 방식을 확인했다. 구체적인 이관 순서와 버전 검증은 저장소의 기존 이관 실행기를 사용한다.

## 서비스 등록 제거와 재가동

이 버전의 설치기가 서비스 템플릿과 자동 기동 링크가 없는 상태에서 설치를 시작한 호스트에 적용한다. 기존 수동 설치나 소유 기록이 없는 구버전 설치는 제거를 거절한다. 적용하기 전에 진행 중인 배포·백업을 정리하고 관리 API 중단 시간을 확보한다.

```sh
sudo "$server" uninstall control-plane plan --installation "$installation_id"
sudo "$server" uninstall control-plane apply --installation "$installation_id"
```

설치 ID, 원래 계정, 설정 파일, systemd가 읽은 유닛과 자동 기동 링크를 확인한다. 적용하면 API, 게이트웨이, 워커, 서명자 순서로 중지하고 설치기가 만든 네 개의 자동 기동 링크를 제거한다. 중간에 실패하면 같은 ID로 제거를 다시 적용한다. 수동 별칭이나 다른 자동 기동 경로가 남아 있으면 운영자가 해당 설정을 확인해야 한다.

PostgreSQL, 계정, 설정과 키, systemd 템플릿과 역할 설정, 바이너리, 앱과 데이터를 보존한다. 다시 기동하려면 설치 때 쓴 옵션으로 `install control-plane apply`를 실행한다. 이 경로에서는 DB 초기화와 첫 관리자 생성을 반복하지 않는다. 노드의 로컬 실행 환경 제거는 [노드 설치 안내](node-install.md)를 따른다.
