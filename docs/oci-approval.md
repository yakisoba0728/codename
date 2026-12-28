# 외부 CI에서 OCI 이미지 승인하기

이미지를 레지스트리에 올린 뒤 CI가 **이미지 다이제스트와 플랫폼 목록**에 서명한다. 제어면은 등록된 조직, 레지스트리 ID, 세대 번호와 저장소 경로를 확인하고 승인을 검증한다. 승인 파일을 첨부한 뒤 [첫 앱 배포](first-deployment.md#이미지-등록과-배포)의 `artifact submit`과 `app deploy`를 순서대로 진행한다.

## 1. 배포 대상을 확인한다

관리 호스트에서 `registry set` 계획을 적용한 뒤 다음 명령으로 조직과 레지스트리를 확인한다.

```bash
codename context show
codename registry list -o json
```

목록에서 `name`, `origin`, `repository`가 모두 맞는 행을 선택한다. 아래 `ORG`에는 조직 UUID, `REGISTRY`에는 해당 행의 `uid`를 지정한다. 해당 레지스트리의 현재 세대는 상세 조회에서도 확인할 수 있다.

```bash
codename registry show --org "$ORG" --registry-id "$REGISTRY" -o json
```

`generation`을 `REGISTRY_GENERATION`에 저장한다. 구버전 서버에서 이 필드가 빠지면 서버와 CLI의 버전을 먼저 확인한다. 숫자를 추측하지 않는다. 예를 들어 원본이 `https://registry.example.test`이고 경로가 `team/hello`이면 이미지 이름은 `registry.example.test/team/hello:v1`과 같은 형태다.

## 2. CI 전용 키를 한 번 만든다

신뢰하는 CI 환경에서만 실행한다. 이미 전용 Ed25519 PKCS#8 PEM 키를 보관하고 있다면 이 단계는 생략한다.

```bash
umask 077
keys=$(mktemp -d)
codename artifact keygen --ci-key-file "$keys/ci.pem"
```

`ci.pem`을 CI 비밀 저장소에 넣고, 작업마다 비공개 파일로 주입해 `CI_KEY_FILE`에 경로를 지정한다. Linux에서는 파일 소유자만 읽을 수 있게 한다. 개인 키를 빌드 산출물, 로그, 제어면에 복사하지 않는다. 관리자 토큰이나 제품 릴리스용 서명 키는 이 용도에 쓰지 않는다. 임시 작업 환경은 키를 보관한 뒤 폐기한다.

## 3. 검토한 이미지를 서명한다

CI에서 `IMAGE`는 푸시한 이미지 참조, `IMAGE_DIGEST`는 레지스트리가 확인한 매니페스트 또는 인덱스의 `sha256:` 다이제스트다. 이미지 설정 객체나 로컬 이미지 ID를 넣지 않는다. 다음 예는 Linux amd64 전용 이미지다. arm64 전용이면 `linux/arm64`를, 두 플랫폼을 모두 포함한 인덱스에는 `--platform linux/amd64 --platform linux/arm64`를 쓴다. 실제로 포함된 플랫폼과 일치해야 한다.

```bash
set -eu
umask 077
out=$(mktemp -d)
codename artifact sign --org "$ORG" --registry-id "$REGISTRY" \
  --registry-generation "$REGISTRY_GENERATION" \
  --image "$IMAGE" --digest "$IMAGE_DIGEST" --platform linux/amd64 \
  --ci-key-file "$CI_KEY_FILE" --annotation-file "$out/approval.json" \
  --trust-file "$out/trust.json" -o json > "$out/signed.json"
jq -e '{organization,registry,registryGeneration,subject,platforms,artifactType,publicKeySha256,trustFileSha256}' "$out/signed.json"
```

`keygen`과 `sign`은 네트워크에 접속하지 않는다. 저장된 로그인 설정을 읽지 않으므로 `--org`를 직접 지정한다. CI는 빌드 출처, 플랫폼, 서명 결과의 `subject`와 푸시 결과를 먼저 대조한다. 출력 파일은 덮어쓸 수 없다.

| 파일 | 사용할 곳 |
| --- | --- |
| `approval.json` | ORAS에 넘길 매니페스트 주석. 서명과 플랫폼 목록이 들어 있다. |
| `trust.json` | 조직·레지스트리·세대와 공개 키 한 건. 처음 등록하거나 결합이 바뀔 때만 `--trust-file`이 필요하다. |
| `signed.json` | 검토할 이미지 대상을 포함한 명령 결과. 첨부할 때 `subject`와 `artifactType`을 읽는다. |

## 4. 제어면에 공개 키를 등록한다

`trustFileSha256`은 줄바꿈까지 포함한 파일 전체의 값이다. `publicKeySha256`은 공개 키 32바이트의 지문이다. `--trust-file`을 생략하면 파일 해시는 출력하지 않는다. CI가 확인한 두 값을 파일과 분리된 인증 경로로 운영자에게 전달한다.

첫 설정에서는 운영자가 CI에 등록한 공개 키와 `trust.json`의 `PublicKey`를 별도 경로로 대조하고 조직·레지스트리·세대 번호도 확인한다. 신뢰 파일은 [설치 서버의 OCI 승인 키 등록](oci-trust-install.md)에 따라 API와 worker에 반영한다. [역할별 설정 형식](../deploy/systemd/README.md#외부-ci의-oci-digest-배포)도 참고할 수 있다.

동일한 결합에 서로 다른 키 두 개를 등록할 수 없다. 레지스트리 설정 변경 뒤에는 새 세대를 조회하고 해당 세대에 대한 신뢰 키와 새 승인을 준비한다. 다른 레지스트리나 이전 세대의 신뢰 항목을 새 파일 한 개로 덮어쓰지 않는다.

## 5. 승인 파일을 같은 저장소에 첨부한다

CI에 저장소 게시 권한이 있어야 한다. 다음은 [ORAS attach](research/sources-control-plane-install.md#자료-8)를 쓰는 예다. 로컬 OCI 레이아웃에서는 ORAS 1.5.0으로 주석과 대상 다이제스트가 보존되는 것을 확인했다. 기존 승인 객체가 있다면 먼저 대상과 서명을 대조한다. 같은 다이제스트에 승인 객체를 중복으로 만들지 않는다.

```bash
subject=$(jq -er '.subject' "$out/signed.json")
artifact_type=$(jq -er '.artifactType' "$out/signed.json")
oras attach --artifact-type "$artifact_type" \
  --annotation-file "$out/approval.json" "$subject"
```

첨부에 성공하면 승인한 이미지의 `IMAGE_DIGEST`를 앱에 제출한다. 계획 검토 시 표시되는 `--plan-digest`는 각 변경 계획의 확인값이다. 이미지 승인이나 레지스트리 세대 확인에 실패하면 같은 작업을 반복하기 전에 대상 저장소, 다이제스트, 플랫폼, API·worker의 공개 키를 대조한다. CI 토큰 범위와 배포 승인은 [자동화](automation.md)를 따른다.
