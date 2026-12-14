# 단일 호스트 컨트롤 플레인 설치

`codename-server install control-plane`은 검증한 서버 바이너리에서 직접 실행한다. 새 설치의 네 역할과 전용 PostgreSQL 18 데이터베이스를 준비하고, 관리 API의 로컬 상태 조회까지 확인한다. 서버에 [역할별 배포 파일](../deploy/roles/README.md)이 내장되므로 설치 호스트에 소스 트리나 개발용 VM 스크립트가 필요하지 않다.

## 먼저 준비할 항목

- Ubuntu 24.04 LTS amd64 전용 호스트를 systemd로 부팅한다. `systemctl`, `systemd-sysusers`, `systemd-tmpfiles`, `df`, `ss`가 `/usr/bin`에 있어야 한다. 신규 설치에는 기존 `/etc/codename`, `/run/codename`, 같은 이름의 서비스 계정이나 사용자 지정 유닛을 사용하지 않는다.
- 릴리스 서명과 체크섬을 별도로 확인한 뒤 `codename-server`를 `/usr/local/bin/codename-server`에 root 소유 `0755`로 설치한다. [고정 도구 목록](../tools/versions.lock)의 goose v3.30.2를 `/usr/local/libexec/codename/goose`에 둔다. 다른 위치를 쓰면 모든 단계에 `--goose /절대/경로`를 지정한다. 도구와 상위 디렉터리는 root만 변경할 수 있어야 한다.
- 쓰기 가능한 PostgreSQL 18 서버에 비어 있는 전용 DB를 먼저 만든다. 이 자동 설치 경로는 클러스터에 기존 Codename 기반 역할이 없는 상태를 지원한다. 관리자에게는 DB 소유권과 역할 생성 권한이 필요하다. 백업 역할에 `BYPASSRLS`를 부여할 수 있어야 하며, 역할별 로그인과 멤버십도 생성할 수 있어야 한다. 전용 클러스터의 초기 관리자를 사용한다. DBA가 미리 역할을 만든 환경이나 복원은 [기존 개별 명령](../deploy/roles/README.md)을 따른다.
- 관리자 PostgreSQL URL 하나를 `/root/codename-db-admin.dsn` 같은 root 소유 `0400` 일반 파일에 둔다. 상위 경로는 root가 관리하며 심볼릭 링크를 두지 않는다. 이 입력과 goose는 설치 디렉터리 밖에 둔다. 비밀번호를 인자나 셸 이력에 넣지 않는다. URL 형식은 `postgresql://USER:PASSWORD@db.internal:5432/codename?sslmode=verify-full&sslrootcert=/etc/ssl/certs/db-ca.pem`이다. 특수 문자는 URL 인코딩한다. 사용자와 DB를 명시하고 단일 호스트만 쓴다. 추가 옵션은 `connect_timeout`을 허용한다. `sslrootcert`를 지정한다면 네 역할과 goose가 읽을 수 있는 공개 CA 절대 경로를 쓴다. 루프백 IP 리터럴에만 `sslmode=disable`을 허용한다.
- 관리 API는 `https://127.0.0.1:7400`으로 고정한다. 게이트웨이는 기본 `127.0.0.1`의 운영 mTLS `7443/tcp`와 등록·복귀 TLS `7444/tcp`를 쓴다. 다른 호스트의 노드를 연결하려면 처음부터 `--gateway-ip`에 이 호스트에 할당된 RFC 1918 IPv4 주소를 지정한다. 접근할 노드만 해당 두 포트에 닿도록 네트워크를 미리 준비한다. 관리 주소는 그대로 유지된다.
- 관리자 DSN 파일은 `/root`에 둘 수 있다. DSN이 가리키는 `sslrootcert` 파일은 서비스에서도 읽어야 한다. `ProtectHome`과 `PrivateTmp`로 가려지는 `/root`, `/home`, `/run/user`, `/tmp`, `/var/tmp` 아래의 경로는 설치 전에 거부한다. 심볼릭 링크를 사용한다면 실제 대상도 서비스에서 읽을 수 있어야 한다.

## 설치 순서

로컬 출시 후보를 사용한다면 [후보 검증](../scripts/release/README.md)을 마친 디렉터리를 `BUNDLE`로 지정하고 다음과 같이 설치한다. 새 후보에는 잠금 파일과 같은 버전의 goose가 들어 있다.

```bash
sudo install -d -m 0755 /usr/local/libexec/codename
sudo install -m 0755 "$BUNDLE/linux-amd64/goose" /usr/local/libexec/codename/goose
sudo install -m 0755 "$BUNDLE/linux-amd64/codename-server" /usr/local/bin/codename-server
sudo install -m 0755 "$BUNDLE/linux-amd64/codename" /usr/local/bin/codename
```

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

설치를 시작한 릴리스에서 같은 UUID와 같은 인자로 `preflight`, `apply`를 다시 실행한다. UUID 생성 줄은 다시 실행하지 않는다. `/etc/codename/control-plane-install.json`은 root 전용 진행 기록이다. 직접 편집하지 않는다. `database` 단계가 기록된 뒤에는 원래의 관리자 DSN과 goose 경로를 인자로 유지하되 두 파일을 다시 준비할 필요는 없다.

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
- PostgreSQL 자체 설치, 컨테이너 이미지 다운로드, Docker·클러스터 변경, 방화벽·DNS·사설망 설정, 레지스트리 도달성 검사, 클라우드 자원 생성은 수행하지 않는다. DB 계정과 권한의 실제 생성 가능 여부는 적용 시 최종 확인한다. 수동 설치의 자동 인수, 업그레이드, 복원, 공개 관리 접속 및 Tailscale 가입은 지원하지 않는다.
- 공급 접수·에지 중계·공급자 접수 IPC와 worker 릴리스 롤아웃 설정을 포함한다. 조직별 OCI 신뢰 키·공급자 자격·노드 등록·백업 대상은 별도로 구성한다. 최초 서버 인증서와 작업 서명 키의 유효 기간은 365일, 노드 CA는 5년이다. 관리 CA 개인키는 발급 직후 폐기한다. 자동 갱신 및 수동 변경의 병합은 설치 명령 범위 밖이다.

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
