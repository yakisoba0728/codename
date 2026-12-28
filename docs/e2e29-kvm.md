# E2E-29 · 1 GiB evaluation KVM 수동 리허설

[공개 알파 판정표](alpha-acceptance.md) · [VM 구성 판정](design/rulings/e2e29-vm.md) · [06 §6.1·6.4](design/06-quality-release.md) · [실행 도구](../scripts/lab/e2e29/run.py)

로컬 서명 후보 하나를 새 KVM 게스트에 설치한다. 관측기는 호스트에서 빌드 거부를 검사하고 준비된 OCI 다이제스트의 배포 계획을 만든 뒤 적용한다. 마지막으로 실제 에지 응답을 확인한다. **`run`이 끝까지 성공한 경우만** 같은 SHA와 배포물에 대한 E2E-29 증거로 검토한다. 설치 실험, WSL에서 직접 돌린 제품, 모의 응답, 다른 후보의 기록은 구분한다. CI 스케줄과 QR-11 유휴 예산은 이 절차의 대상에서 제외한다.

## 1. 준비

- Linux amd64의 비특권 사용자에게 이미 사용 가능한 KVM, QEMU x86 및 `qemu-img`, `cloud-localds`, OpenSSH 클라이언트, Python 3.11 이상, Bash, GNU coreutils가 필요하다. `/dev/kvm`에 접근할 수 없으면 중단한다. TCG 대체, 호스트 설정 변경, 기존 VM 연결은 지원하지 않는다.
- Ubuntu 24.04 amd64 cloud image의 **독립 qcow2**와 배포처의 서명된 체크섬을 준비한다. 아래 예의 `IMAGE_DIR`에는 `noble-server-cloudimg-amd64.img`, `SHA256SUMS`, `SHA256SUMS.gpg`가 있어야 한다. 날짜가 다른 이미지는 새 BOM으로 기록한다. 임시 파일은 로컬 Linux 파일시스템에 두고 24 GiB 가상 디스크와 설치 입력을 위한 여유를 확보한다.
- [로컬 후보 절차](../scripts/release/README.md)로 만든 번들 `BUNDLE`, 그 밖에서 검증해 둔 공개 키 `PUBLIC_KEY`, 사전에 확정한 40자리 `SHA`를 지정한다. 후보와 같은 버전 잠금 파일을 가진 검증용 체크아웃을 쓴다. 서명 개인 키는 필요 없다. 검증은 [저장소의 검증기](../scripts/release/verify-local-candidate.sh)로 호스트와 게스트 양쪽에서 수행한다.
- [버전 잠금](../tools/versions.lock)의 Linux amd64 Docker 29.10.1 정적 tar.gz를 `DOCKER_TGZ`로 준비한다. 같은 파일이 참조하는 PostgreSQL 18.7 인덱스가 로컬 Docker의 containerd 이미지 저장소에 있어야 한다. 아래 명령은 원격 레지스트리를 변경하지 않는다. Docker 이미지 ID와 인덱스가 다른 저장소의 변환된 tar는 사용할 수 없다.

저장소 루트에서 Bash로 실행한다. `LAB`은 이번 실험만을 위한 **절대 경로**다. 같은 실행의 증거 디렉터리를 재사용하지 않는다.

```bash
set -euo pipefail
umask 077
: "$IMAGE_DIR" "$BUNDLE" "$PUBLIC_KEY" "$SHA" "$DOCKER_TGZ"
LAB=$(mktemp -d)
export TMPDIR="$LAB" GOMAXPROCS=2
BASE="$IMAGE_DIR/noble-server-cloudimg-amd64.img"
gpgv --keyring /usr/share/keyrings/ubuntu-cloudimage-keyring.gpg \
  "$IMAGE_DIR/SHA256SUMS.gpg" "$IMAGE_DIR/SHA256SUMS"
BASE_SHA=$(awk '$2=="*noble-server-cloudimg-amd64.img" || $2=="noble-server-cloudimg-amd64.img" {print $1}' \
  "$IMAGE_DIR/SHA256SUMS")
printf '%s  %s\n' "$BASE_SHA" "$BASE" | sha256sum -c -
COSIGN=$(scripts/lab/install-tool cosign)
PG=$(awk -F'|' '$1=="image" && $2=="postgres" {print $3 "@" $4}' tools/versions.lock)
docker image save "$PG" -o "$LAB/postgres.tar"
tool=(python3 -I scripts/lab/e2e29/run.py)
base=(--base "$BASE" --base-sha256 "$BASE_SHA")
rc=(--sha "$SHA" --bundle "$BUNDLE" --public-key "$PUBLIC_KEY" --cosign "$COSIGN"
    --docker-archive "$DOCKER_TGZ" --postgres-archive "$LAB/postgres.tar")
python3 -I scripts/lab/e2e29/test_rehearsal.py
go test ./internal/cp/rest -run '^TestEvaluationRefusesGitBuildBeforePlanning$' -count=1
```

도구 시험에는 OpenSSL도 필요하다. VM 없이 서명 검증, 표집이나 제품 배포가 완료됐다고 판정하지 않는다. KVM이 준비되면 필요한 단계만 선택한다. 각 명령은 독립 VM을 만들며 앞 단계의 디스크를 이어 쓰지 않는다.

```bash
"${tool[@]}" boot "${base[@]}" --output "$LAB/boot" || test "$?" = 3
"${tool[@]}" install "${base[@]}" "${rc[@]}" --output "$LAB/install" || test "$?" = 3
# 전체 판정은 별도의 외부 랩이 준비된 다음 아래 명령으로 수행한다.
"${tool[@]}" run "${base[@]}" "${rc[@]}" --output "$LAB/attempt-1"
```

가능한 점검을 구분한다. `boot`는 QMP로 KVM 활성화, 1024 MiB, 2 vCPU와 게스트 NIC의 SSH·443 전달을 확인하고 게스트 부팅 ID, 메모리와 스왑을 읽는다. `install`은 [게스트 설치 단계](../scripts/lab/e2e29/install.sh)에서 독립적으로 준비한 [제품 설치기](../deploy/install/install.py)를 후보 원본과 대조한다. VM에서 제품의 `--bundled --isolation evaluation` 계획과 적용을 실행한 뒤 PostgreSQL 18.7과 네 서비스, 실행 바이너리의 해시를 확인한다. 두 명령 모두 정상 완료 시 E2E 결과는 `not_run`, 종료 코드는 3이다.

### 격리된 실행 컨테이너에서 설치만 확인하기

호스트에는 QEMU가 없고 기존 로컬 실행 이미지가 KVM 장치 사용을 허용하는 환경에서 시험한 방식이다. `RUNNER_ID`에는 Ubuntu 24.04에 `qemu-system-x86 qemu-utils seabios cloud-image-utils openssh-client ca-certificates python3`가 준비된 신뢰하는 로컬 이미지의 전체 ID를 지정한다. KVM 그룹은 일회용 컨테이너 프로세스에만 부여한다. 호스트의 계정·장치 권한을 바꾸거나 Docker 소켓을 전달하지 않는다. 관측기와 QEMU가 같은 네트워크 공간에 있고 게스트의 Docker는 게스트 커널에서 실행된다. 아래 예는 외부 랩에 연결하지 않으므로 설치까지만 확인한다.

```bash
mkdir -m 700 "$LAB/runs"
docker run --rm --pull=never --network none --read-only --cap-drop=ALL \
  --security-opt=no-new-privileges --user "$(id -u):$(id -g)" \
  --device /dev/kvm:/dev/kvm:rw --group-add "$(stat -c %g /dev/kvm)" \
  --tmpfs /tmp:exec,nosuid,nodev,mode=1777 -e HOME=/tmp -e TMPDIR=/runs -e GOMAXPROCS=2 \
  -v "$PWD/scripts/lab/e2e29:/src/scripts/lab/e2e29:ro" -v "$PWD/tools:/src/tools:ro" \
  -v "$PWD/scripts/release/verify-local-candidate.sh:/src/scripts/release/verify-local-candidate.sh:ro" \
  -v "$BASE:/base.img:ro" -v "$BUNDLE:/bundle:ro" -v "$COSIGN:/cosign:ro" \
  -v "$PUBLIC_KEY:/trusted.pub:ro" -v "$DOCKER_TGZ:/docker.tgz:ro" \
  -v "$LAB/postgres.tar:/postgres.tar:ro" -v "$LAB/runs:/runs" -w /src "$RUNNER_ID" \
  python3 -I scripts/lab/e2e29/run.py install --base /base.img --base-sha256 "$BASE_SHA" \
  --sha "$SHA" --bundle /bundle --cosign /cosign --public-key /trusted.pub \
  --docker-archive /docker.tgz --postgres-archive /postgres.tar --output /runs/installed || test "$?" = 3
```

## 2. 전체 실행의 수동 준비 구간

`run`은 설치 뒤 일시 경로 `STATE`, SSH 명령, 설치 UUID, 실행별 `FIXTURE_MARKER`를 출력하고 입력을 기다린다. 다른 터미널에서 같은 호스트의 출력된 경로를 `STATE`로 지정한다. 다음 절차는 **이 VM과 이번 실행 전용 랩**에 한정한다.

1. `ssh -F "$STATE/ssh.conf" guest`로 접속해 [첫 관리자 등록](first-admin.md)을 진행한다. 설치 토큰은 10분 안에 사용한다. 관측기와 CLI는 호스트에서 실행한다. [CLI 로그인](cli.md)에서 관리 출처는 `https://127.0.0.1:7400`, CA는 `$STATE/management-ca.pem`이다. 예시는 아래와 같다. 로그인 JSON은 [빠른 시작 §3](quickstart.md)의 사람 계정과 TOTP를 담은 소유자 전용 파일이며 사용 후 삭제한다.
2. [프로젝트·환경과 서버 등록](quickstart.md), [노드 설치 및 지문 승인](node-install.md), [에이전트 구성](../deploy/systemd/README.md)을 따른다. 같은 VM에서 후보의 `/usr/local/bin/codename-agent`로 Docker `workload`와 `edge` 세션을 각각 하나씩 실행한다. 워크로드는 `/run/docker.sock`을 사용한다. 에지는 잠금 파일의 Traefik을 게스트 NIC의 443에 연결하고 사전 발급한 랩 인증서를 사용한다. 라우트에 사용하는 에지와 워크로드의 피어 주소·범위, Docker uplink는 [역할 시험의 배선 예](../test/e2e/role_edge_test.go)를 참고한다. uplink가 필요하면 고정 BusyBox와 제품의 `codename-runtime-uplink`를 쓴다. DinD, 별도 빌더 프로세스, 게스트 내 시험 서버는 제외한다.
3. Git·DNS·CA·레지스트리는 VM 밖의 전용 랩에서 서비스한다. 게스트가 제품의 송신 정책과 TLS 검증을 유지한 채 연결할 수 있어야 한다. 랩 CA 공개 인증서와 설치별 자격만 배치한다. 비공개 레지스트리의 읽기 자격과 서명 공개 키는 [OCI 신뢰 설정](../deploy/systemd/README.md#외부-ci의-oci-digest-배포)을 따른다. 제품 환경 변수, PostgreSQL 매개변수, GC 설정이나 커널을 튜닝하지 않는다.
4. 같은 조직·프로젝트·환경에 [Git 앱](examples/README.md)과 [이미지 앱](first-deployment.md)을 각각 새로 선언한다. Git 소스와 빌드 풀에는 유효한 참조가 필요하다. 빌더 서버는 등록 정보만 만들고 실행하지 않는다. [GitHub 연결 설정](../internal/cp/bootstrap/product_supply.go)의 `GitHub.Intake`는 설치된 worker의 `SupplyIntake`와 같아야 한다. 앱을 만든 뒤 승인 브랜치를 폴링하도록 한다. 외부 랩이 응답한 원시 기록 중 아래 다섯 필드만 `$STATE/git-response.json`으로 추출한다. `time_ns`는 관측기와 같은 시계로 응답 시각을 잰 Unix 나노초다. 임의 시각이나 추측한 SHA를 쓰지 않는다.
5. 외부에서 [참조 앱](../test/e2e/revisionfixture/main.go)을 Linux amd64 이미지로 만든다. 이번 실행의 `FIXTURE_MARKER`가 컨테이너 환경에 포함되도록 이미지에 지정하고 포트 8080, 준비 경로 `/ready`, 복제본 1개로 설정한다. [아티팩트 제출](first-deployment.md#이미지-등록과-배포)과 [에지 라우트](domains.md)의 소유권 확인까지 마친다. **배포는 도구가 수행한다.** 사전 승인된 이미지와 라우트가 있는 평가 환경을 쓰고, 별도 승인이나 추가 MFA가 필요할 때 정책을 완화하지 않는다. 에지 공개 CA PEM은 `$STATE/edge-ca.pem`에 둔다.
6. 아래 형식으로 `$STATE/request.json`을 만든다. 입력 JSON에는 자격을 넣지 않는다. 설치용 셸을 종료한 뒤 원래 터미널에서 Enter를 누르고 새 관리 세션에 쓸 계정과 비밀번호, 새 TOTP를 입력한다. 도구는 조회한 앱의 세대와 승인한 digest로 계획을 만들고 해당 ETag를 적용한다. 응답 본문, 세션 토큰, 복구 코드, 개인 키는 증거에 저장하지 않는다.

```bash
export CODENAME_SERVER=https://127.0.0.1:7400 CODENAME_CA_FILE="$STATE/management-ca.pem"
port=$(awk '$1=="Port" {print $2}' "$STATE/ssh.conf")
pin=$(ssh-keygen -lf "$STATE/host.pub" | awk '{print $2}')
"$BUNDLE/linux-amd64/codename" auth login --context e2e29 --from-stdin \
  --ssh "ubuntu@127.0.0.1:$port" --ssh-identity "$STATE/client" --ssh-fingerprint "$pin" < "$LOGIN_JSON"
```

`git-response.json` 예시

```json
{"repository_id":"42","ref":"refs/heads/main","status":200,"sha":"0123456789abcdef0123456789abcdef01234567","time_ns":1798480800000000000}
```

`request.json` 예시

```json
{
  "org": "00000000-0000-4000-8000-000000000001",
  "project": "00000000-0000-4000-8000-000000000002",
  "environment": "00000000-0000-4000-8000-000000000003",
  "git_app": "00000000-0000-4000-8000-000000000004",
  "oci_app": "00000000-0000-4000-8000-000000000005",
  "build_pool": "00000000-0000-4000-8000-000000000006",
  "source_sha": "0123456789abcdef0123456789abcdef01234567",
  "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "host": "app.lab.example.test"
}
```

## 3. 판정과 보존

- **접수 전 거부** · 먼저 실제 앱과 풀, 외부 Git 응답, 승인 브랜치 조회와 River 폴링 시도를 확인한다. [평가 프로필](../internal/adapters/postgres/github_lookup.go)은 HEAD를 기록하기 전에 거부하므로 DB의 `head_sha`는 비어 있어야 한다. 관리 API 요청은 `422 E-RUN-002`, 요청 ID 일치, 빌더 최소 `2 GiB 이상` 안내가 필요하다. [읽기 전용 SQL](../scripts/lab/e2e29/effects.sql)로 요청 전·직후·HTTPS 뒤 해당 Git 앱의 배포 계획과 작업, DB 전체의 `RunBuild` 의도가 모두 0인지 확인한다. 합성 UUID에 대한 422만으로는 통과할 수 없다.
- **실제 배포** · [기존 작업 기한](../test/e2e/role_supply_test.go) 3분, 외부 관측 10분을 넘기면 실패다. 사전에 관리자가 승인한 이미지 digest, 작업, 활성 리비전, 대상, 에이전트 및 서명된 `ApplyRoute` 완료 영수증을 [DB에서 대조](../scripts/lab/e2e29/serving.sql)한다. SSH 전달은 루프백 관리 API 전용이다. HTTPS는 QMP로 확인한 `127.0.0.1:임시포트 → 10.0.2.15:443` 경로에서 라우트 SNI·Host와 랩 CA를 사용한다. 새 TLS 연결로 250 ms 간격 20회 모두 200이어야 한다. 빌드 ID, 실행 표지와 Docker 인스턴스 이름은 매회 한 번씩만 나타나고 일치해야 한다.
- **측정** · 부팅·설치 뒤, 실제 관측 시작부터 끝까지 짧은 SSH 명령으로 표집한다. 주기 표집은 한 번이 끝난 뒤 1초를 기다린다. 수동 준비 구간은 연속 표집하지 않는다. 최저 `MemAvailable`은 표본의 최솟값이다. 모든 `postgres` PID와 CP 네 역할, 에이전트, Docker·containerd와 shim, 에지·앱의 VmRSS를 KiB 단위로 기록한다. 메모리 수치 자체에는 합격선을 두지 않는다. 스왑이 있거나 VM이 바뀌거나 표집이 누락되거나 관측기·게스트 시계 역행을 관찰하면 무효다. 관측기 시계는 약 50 ms마다 확인한다. `/proc/vmstat`의 `oom_kill`과 커널 저널 OOM 표지는 각각 0이어야 한다.
- **기록** · 새 출력 폴더의 `report.json`과 `samples.jsonl`을 접근 제한 저장소에 보관한다. 종료 코드 0은 `passed`, 1은 `failed`, 2는 `invalid`, 3은 `not_run`이다. 검증 전 실패하면 표본이 없을 수 있다. 보고서가 없거나 정리가 확인되지 않으면 보류한다. QEMU, 관리용 SSH 자식, 키·seed·overlay가 든 전용 임시 디렉터리를 정리한다. 강제 종료 시 남은 자원과 이번 실행에 쓴 외부 랩의 자원·CLI 컨텍스트는 소유자를 확인하고 따로 정리한다.
- **수용** · 판정표에 후보 SHA, manifest와 설치 패키지 digest, 이미지 체크섬, 실행자·시각, 캐시와 DNS 상태, 외부 랩 원본 증거, 정리 결과를 연결한다. 외부 Git 발신 기록과 랩 배치는 운영자가 원본과 대조한다. 표집 사이의 짧은 프로세스나 시계 변동은 놓칠 수 있다. 첫 실패를 덮어쓰지 않는다. 인프라 원인과 기존 기록 위치를 남긴 경우에만 같은 SHA·BOM으로 새 디렉터리에 한 번 재실행한다. 후보를 바꾸면 처음부터 다시 검증한다.
