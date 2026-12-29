# 설치된 제어면에 OCI 승인 공개 키 등록하기

[단일 호스트 설치](control-plane-install.md)를 마친 뒤, 첫 이미지 제출 전에 제어면 호스트에서 실행합니다. worker가 레지스트리의 승인 서명을 확인하고 API가 같은 서명을 다시 검증합니다. 두 역할 모두 **조직 UUID·레지스트리 UUID·레지스트리 세대**에 해당하는 공개 키가 필요합니다.

## 설치기로 등록하고 재시작하기

첫 관리자 등록까지 마친 설치 호스트에서는 `install.py trust`가 기존 설치 기록에서 UUID를 읽습니다.
아래 [CI 대조 항목](#1-ci에서-확인할-값)을 먼저 확인하세요. 제어면에 전달할 파일은 공개 `trust.json` 한 개입니다.
CI 개인 키는 CI에만 둡니다. 파일과 별도로 인증한 경로에서 받은 `trustFileSha256`과 `publicKeySha256`을 각각 확인하세요.

```bash
trust_dir=$(sudo mktemp -d /root/codename-oci.XXXXXXXX) || exit 1
sudo install -o root -g root -m 0600 -- ./trust.json "$trust_dir/trust.json" || exit 1
read -r -p 'CI에서 별도 확인한 trustFileSha256 64자리 입력 ' trust_sha
review_key() {
  sudo /usr/bin/python3 -I /root/install.py trust \
    --trust-file "$trust_dir/trust.json" --sha256 "$trust_sha" "$@"
}
review_key
```

설치·조직·레지스트리 UUID와 세대, 공개 키 지문을 대조하세요. 레지스트리 정보는 `codename first-run status -o json`
또는 `codename registry show`에서 확인합니다. 등록 명령은 현재 레지스트리나 DB를 조회하지 않습니다.
일치할 때만 이미지 제출을 중단하고 아래 명령을 실행한 뒤 `trust`를 입력하세요.

```bash
review_key --apply --restart
```

설치기는 잠금을 잡고 계획을 다시 확인합니다. 키를 기록하고 같은 키가 설치됐는지 재조회한 뒤 worker, API 순서로
재시작하고 각 서비스 및 로컬 등록 상태를 점검합니다. `--restart`를 빼면 파일까지만 반영합니다.
키 기록 또는 재조회에 실패했다면 서비스를 재시작하지 말고 저장 공간과 보호 파일을 확인해 같은 입력으로 재시도하세요.
재시작 도중 중단됐다면 원인을 확인하고 제출을 멈춘 상태에서 동일 명령으로 재시도하세요.
`--restart`를 명시하면 이미 설치된 키라도 두 서비스를 다시 시작합니다. 개별 명령 경로는 아래와 같습니다.

## 1. CI에서 확인할 값

CI에서 `codename artifact sign --trust-file trust.json`으로 만든 `trust.json`만 관리 호스트로 전달합니다. 서명용 개인 키와 레지스트리 게시용 자격은 CI에 보관합니다. OCI 승인 주석 파일은 레지스트리에 승인 산출물을 게시할 때 사용합니다.

신뢰할 수 있는 CI 작업의 `artifact sign -o json` 결과에서 `trustFileSha256`, `publicKeySha256`과 조직·레지스트리·세대를 확인합니다. 아래 명령으로 파일과 대조한 뒤 인증된 별도 경로로 운영자에게 전달합니다.

```bash
sha256sum -- trust.json
python3 -I - <<'PY'
import base64, hashlib, json
with open("trust.json", "rb") as source:
    binding, = json.load(source)
print(binding["Organization"], binding["Registry"], binding["Generation"])
key = base64.b64decode(binding["PublicKey"], validate=True)
print("Ed25519 SHA-256", hashlib.sha256(key).hexdigest())
PY
```

`--sha256`에 쓸 값은 첫 줄의 **파일 전체 SHA-256**입니다. 마지막 줄은 실제 공개 키 32바이트의 지문입니다. 전달받은 파일에서 다시 계산한 값만으로 출처를 판단하지 마세요. 조직과 레지스트리 ID, 현재 세대는 관리 클라이언트의 `codename registry list -o json`과 대상 조직 기록에서 대조합니다. 등록 명령은 레지스트리나 DB를 조회하지 않습니다.

## 2. 호스트에서 변경 내용 확인

설치한 `/usr/local/bin/codename-server install oci-trust --help`에 명령이 표시되는지 확인합니다. 이전 버전이면 [업그레이드 절차](upgrade.md)로 먼저 올립니다. 설치, 제거, 업그레이드, 배포 중에는 등록과 재시작을 피합니다.

아래는 Bash 예시입니다. 현재 디렉터리에 전달받은 일반 파일 `trust.json`을 두고 root 전용 새 디렉터리에 복사합니다. 이미 안전하게 전달한 파일이 있으면 해당 절대 경로를 사용합니다. 입력은 `/etc/codename` 밖에 있는 root 소유 `0600` 일반 파일이어야 합니다. 경로에 심볼릭 링크를 두거나 파일에 하드 링크를 만들지 마세요.

```bash
trust_dir=$(sudo mktemp -d /root/codename-oci.XXXXXXXX) &&
  sudo install -o root -g root -m 0600 -- ./trust.json "$trust_dir/trust.json"
```

복사가 성공하면 설치 때 기록한 UUID와 CI에서 별도로 확인한 소문자 64자리 해시를 입력합니다. 후보 설치기가 UUID를 생성했다면 `sudo grep '^CODENAME_INSTALLATION_ID=' /etc/codename/api/environment`로 대상 호스트의 값을 확인합니다. 새 UUID를 만들지 않습니다.

```bash
read -r -p '설치 UUID 입력 ' installation_id
read -r -p 'CI에서 확인한 trust.json SHA-256 입력 ' trust_sha
register_oci_trust() {
  sudo /usr/local/bin/codename-server install oci-trust \
    --installation "$installation_id" \
    --trust-file "$trust_dir/trust.json" --sha256 "$trust_sha" "$@"
}
register_oci_trust
```

기본 실행은 파일을 쓰지 않습니다. 출력에 표시된 설치·조직·레지스트리 UUID, 세대와 공개 키 지문을 확인합니다. `dry-run`이면 추가할 수 있고 `unchanged`이면 양쪽에 이미 같은 키가 있습니다. 종료 코드가 0이고 모든 값이 일치할 때만 적용합니다.

## 3. 적용하고 직접 재시작

```bash
register_oci_trust --apply && register_oci_trust
```

적용 성공 후 두 번째 명령이 `unchanged`를 보여야 합니다. 이는 디스크 상태를 확인합니다. 실행 중인 프로세스는 시작할 때 키를 읽습니다. **새로 추가했거나 이전 적용 뒤 재시작을 마치지 못했다면** 이미지 제출을 잠시 중단하고 아래 순서대로 실행합니다. 한 단계라도 실패하면 다음 단계로 진행하지 않습니다.

```bash
sudo systemctl restart codename-server@worker.service &&
  sudo systemctl is-active codename-server@worker.service &&
  sudo systemctl restart codename-server@api.service &&
  sudo systemctl is-active codename-server@api.service &&
  sudo -u codename-api /usr/local/bin/codename-server status \
    --socket /run/codename/bootstrap/local.sock
```

유닛 파일은 바뀌지 않으므로 `daemon-reload`가 필요 없습니다. 두 서비스가 정상인지 확인한 뒤 CI가 같은 저장소에 게시한 승인 산출물과 이미지 다이제스트로 [이미지 등록과 배포](first-deployment.md#이미지-등록과-배포)를 진행합니다. 실제 서명 검증 결과는 제출 작업이 끝난 뒤 아티팩트와 리비전에서 확인합니다.

## 재실행과 복구

- 같은 세 값에 같은 키를 다시 적용해도 기존 파일은 바뀌지 않습니다. 이미지 다이제스트만 바뀌었다면 같은 키를 다시 등록할 필요가 없습니다. 레지스트리 세대가 바뀌면 새 세대로 서명하고 새 결합을 추가합니다. 기존 결합은 유지하며 최대 100개까지 등록합니다.
- 같은 결합에 다른 공개 키가 있으면 교체하지 않습니다. CI 키와 현재 세대를 다시 확인합니다. 이 명령에는 삭제·강제 교체 기능이 없습니다. 잘못된 키나 침해가 의심되면 해당 이미지 제출을 중단하고 신뢰 설정을 검토합니다.
- 설치기가 관리하는 `running` 상태와 원래 서비스 UID, 유닛, 공급 설정이 필요합니다. 추가 drop-in이나 변경된 환경 파일은 덮어쓰지 않습니다. `CODENAME_OCI_TRUST_KEYS_FILE`을 별도로 설정한 서비스는 [기존 수동 구성](../deploy/systemd/README.md#외부-ci의-oci-digest-배포)을 우선합니다. 설치 기록이나 해시를 직접 고치지 마세요.
- `/etc/codename/oci-trust.d/` 아래에 결합별로 두 파일을 준비해 한 번에 공개합니다. 디렉터리는 root 소유 `0755`이며, 각 `api.json`과 `worker.json`은 해당 역할 소유 `0400`입니다. 하위 디렉터리 이름은 설치 UUID와 두 사본에 공통인 파일 내용으로 결정됩니다. 백업에는 검증한 원본, 해시와 등록 목록을 별도로 보관합니다.
- 쓰기 실패나 전원 중단 후에는 재시작을 보류하고 여유 공간과 오류를 확인합니다. 같은 입력으로 기본 실행과 `--apply`를 다시 수행합니다. 공개 전 중단된 준비 디렉터리 `/etc/codename/.oci-trust-*`는 서비스가 읽지 않습니다. 한쪽 파일 누락, 링크, 소유자·권한 또는 내용 불일치가 있으면 자동으로 복구하지 않습니다. 해당 설치에 대해 검증한 원본 두 사본과 권한을 복원하고 다시 확인합니다.
- 재시작에 실패하면 `sudo journalctl -u codename-server@worker.service -u codename-server@api.service -n 100 --no-pager`로 확인하고, 두 서비스를 모두 정상화할 때까지 제출을 보류합니다. 기능을 지원하지 않는 버전으로 복귀하면 이 디렉터리의 키를 읽지 않습니다. 업그레이드나 복귀 뒤에는 지원 여부와 기본 실행 결과를 다시 확인합니다.
