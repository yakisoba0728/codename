# D-035 로컬 출시 후보

Ubuntu Linux amd64 호스트에서 실행한다. `SHA`는 이 저장소에 있는 40자리 커밋이다. `scripts/lab/install-tool`이 해당 커밋의 잠금 파일에 맞춰 Go 보조 도구를 준비한다. 로컬 cosign 개인 키와 공개 키는 작업트리 밖에 둔다. cosign에 키 암호를 입력하거나 호출 환경에서 `COSIGN_PASSWORD`를 전달한다.

```sh
CANDIDATE_SHA="$SHA" CANDIDATE_KEY="$KEY" CANDIDATE_PUBLIC_KEY="$PUB" make release-local-candidate
```

기본 출력은 `dist/local-candidate/$SHA`다. `CANDIDATE_OUT`으로 새 출력 디렉터리를, `CANDIDATE_REGISTRY_PORT`로 루프백 포트(기본 32500)를 지정할 수 있다. CLI·CP·에이전트의 SHA-256과 커넥터의 OCI 인덱스·플랫폼 digest는 `BOM.tsv`에 있다. 출력에는 OCI 레이아웃, SPDX SBOM, 설치 파일, Cosign 검증 번들과 OCI 서명이 포함된다. 베이스 이미지는 후보의 잠금 파일에 있는 플랫폼 digest를 쓴다. 서명한 설치 패키지의 OCI 참조와 tar blob digest는 `PACKAGE_OCI`와 `PACKAGE_BLOB_DIGEST`에 있다. 저장소는 127.0.0.1에서만 듣는다.

새 로컬 후보는 `CHANNEL=local`과 `VERSION=local-<40자리 SHA>`를 기록한다. `codename version`, `codename-server version`, `codename-agent version`으로 빌드한 버전을 확인한다. 실행 파일 옆의 `.sigstore.json`은 해당 파일을 로컬 시험 키로 서명한 번들이다. 이 후보는 공개 업데이트 채널로 승격할 수 없다. `scripts/release/test-local-candidate.sh`로 시험용 서명과 파일 일치 검사를 재현한다.

게스트에 패키지와 검증 도구를 전달하고 별도 경로로 신뢰한 공개 키를 제공한다. 설치 전에 다음 명령을 실행한다.

```sh
scripts/release/verify-local-candidate.sh "$BUNDLE" "$SHA" "$COSIGN" "$TRUSTED_PUB"
```

검증기는 신뢰하는 소스에서 미리 준비한다. 컨트롤 플레인 설치기를 포함하는 새 후보에는 세 제품 바이너리와 고정 버전의 `linux-amd64/goose`가 들어 있다. 검증기는 네 파일의 실행 권한과 SPDX 문서 유무, `BOM.tsv`의 각 다이제스트를 검사한다. 게스트는 검증한 번들의 [설치 절차](../../docs/control-plane-install.md)에 따라 진행한다. 이전 후보에만 goose를 별도로 준비한다. PostgreSQL 서버는 설치 패키지에 들어 있지 않다.

`VERIFY.txt`는 호스트에서 재검증할 명령이다. VM에서는 SSH 포트 전달로 같은 루프백 주소를 사용한다. `VERIFY.txt`의 패키지 OCI 서명을 확인한 뒤 레지스트리의 manifest를 확인한다. 고정된 digest로 tar blob을 가져오고 검증한 공개 키로 패키지의 체크섬 매니페스트를 검사한다. 같은 방법으로 커넥터 OCI 서명을 검사하고 digest로 pull할 수 있다. 로컬 키 서명은 키의 신뢰를 근거로 검증한다. 공개 출시에는 별도의 승인 서명과 채널 검증이 필요하다.

재현성 대조는 같은 SHA를 새 디렉터리와 포트로 다시 빌드해 `BOM.tsv`를 비교한다. 서명 생성값과 Syft 문서 식별자·생성 시각은 실행마다 달라질 수 있다. 검증 뒤 해당 실행의 컨테이너를 정리한다.

```sh
docker rm -fv "$(cat "$BUNDLE/REGISTRY_ID")"
```

## 공개 서명 출시 (`release.yml`)

위의 로컬 후보는 로컬 키로 서명한 시험용이다. 공개 출시 후보는 `.github/workflows/release.yml`이 만든다. 같은 빌드 단계(`go build -trimpath`, Syft SBOM, 커넥터 이미지, `BOM.tsv`)를 `ci-build.sh`로 실행하고 서명은 키 없이(keyless) 한다. 서명 신원은 `https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main`, 발급자는 `https://token.actions.githubusercontent.com`이며 둘 다 정확히 일치시킨다(D-058). 로컬 후보는 지정한 SHA의 옛 리비전도 빌드해야 해서 `local-candidate.sh`를 고치지 않고 빌드 단계를 `ci-build.sh`에 따로 두었다. 둘의 빌드 명령은 같게 유지한다.

| 파일 | 역할 |
| --- | --- |
| `ci-plan.sh` | 시작 조건: `main`, 저장소, 트리거, 채널·버전, 소스 커밋이 보호 브랜치에 있는지, 태그 중복 |
| `ci-build.sh` | 서명 없는 한 번의 빌드. 루프백 OCI 저장소가 필요하다(`registry-image`가 고정 이미지를 알려 준다) |
| `publish-layout.go` | 빌드한 커넥터 OCI 레이아웃을 digest 그대로 `ghcr.io`로 올린다 |
| `ci-sign.sh` | keyless 서명·증명·검증. `sign` 잡만 `id-token: write`를 가진다 |

개발 저장소 `yakisoba0728/codename`에서는 수동 실행의 기본값인 `publish=false`로 계획 검사만 할 수 있다. 이때 빌드·서명·게시·태그 생성은 모두 건너뛴다. `publish=true`는 공식 저장소에서만 허용한다. 원격 태그 목록을 확인할 수 없으면 검사를 중단한다. 로컬에서는 `scripts/release/test-ci-plan.sh`로 네트워크 없이 판정 규칙을 시험할 수 있다.

실행은 Actions 탭의 「Release」를 `main`에서 `workflow_dispatch`로 한다. 입력은 `publish`(기본값 `false`), `channel`(`rc`·`nightly`), `version`(`vX.Y.Z-rc.N`), `source`다. `source`를 비우면 `main`의 실행 커밋이고, N-1 백포트는 이 저장소의 보호 브랜치에 있는 커밋을 40자리 SHA로 준다. 유지 보수 브랜치에서 실행하지 않는다. 신원이 달라 설치 쪽이 거부한다. nightly는 같은 워크플로를 `schedule`로도 실행한다.

공식 출시의 결과물은 `ghcr.io/<저장소>/connector@<index digest>`(서명, SLSA 출처 증명, SPDX SBOM), `ghcr.io/<저장소>/install@<digest>`(설치 패키지, 서명), 실행 요약의 digest 목록, `release-signed` 아티팩트다. 서명 잡이 성공한 뒤에만 소스 커밋에 태그를 만든다.

`ci-sign.sh`는 `BOM.tsv`를 실행 파일·OCI 인덱스·linux/amd64 매니페스트와 대조하고 Syft의 SPDX 문서가 같은 파일이나 매니페스트를 가리키는지 확인한다. `codename`, `codename-server`, `codename-agent`, `goose` 각각에 대해 `linux-amd64/<이름>` 원본을 서명하고 바로 옆에 `<이름>.sigstore.json`을 둔다. `attestations/`에는 파일별 SLSA 출처와 SPDX 증명을 따로 둔다. 서명·증명·체크섬 검증을 모두 통과해야 첫 레지스트리 게시를 시작한다. 이후 단계에서 실패해도 후속 게시와 태그 생성은 멈춘다. 이미 게시한 OCI 객체는 자동 삭제하지 않는다.

설치 패키지와 `release-signed`의 `SHA256SUMS`에는 네 원본과 서명 번들, 증명이 모두 들어간다. `release-signed`의 목록에는 패키지 게시 뒤에 확정된 `PACKAGE_OCI`와 `PACKAGE_BLOB_DIGEST`도 들어가므로 다시 서명한다. 채널 게시 도구는 서버·에이전트 각각의 원본과 번들을 같은 바이트로 `targets/<채널>/linux/amd64/<이름>/<버전>`과 `<버전>.sigstore.json`에 대응시킨다. 업데이트 클라이언트는 원본 256 MiB, 번들 1 MiB까지 받는다.

아티팩트 루트에서 다음과 같이 확인한다.

```sh
IDENTITY=https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main
ISSUER=https://token.actions.githubusercontent.com
cosign verify-blob --bundle SHA256SUMS.sigstore.json --certificate-identity "$IDENTITY" --certificate-oidc-issuer "$ISSUER" SHA256SUMS
sha256sum --check --strict SHA256SUMS
for name in codename codename-server codename-agent goose; do
    file="linux-amd64/$name"
    cosign verify-blob --certificate-identity "$IDENTITY" --certificate-oidc-issuer "$ISSUER" \
        --bundle "$file.sigstore.json" "$file" || exit 1
done
cosign verify --certificate-identity "$IDENTITY" --certificate-oidc-issuer "$ISSUER" "$(cat CONNECTOR_IMAGE)"
```

Linux amd64에서 Go 모듈 캐시와 고정 Cosign을 준비한 뒤 `scripts/release/test-ci-sign.sh "$(scripts/lab/install-tool cosign)"`으로 오프라인 계약 시험을 실행한다. CI 서명 서비스와 레지스트리 호출은 대역으로 바꾼다. 시험마다 만든 격리 Sigstore·TUF 키로 서버·에이전트의 정상 번들, 서로 바꾼 번들, 누락된 번들을 시험한다. [업데이트 다운로드](../../internal/platform/update/repository.go)와 [오프라인 검증](../../internal/platform/update/keyless.go)은 실제 코드와 고정 Cosign을 사용한다.

### 워크플로 밖의 단계

CI keyless 서명만으로는 출시하지 않는다. 워크플로는 아래를 하지 않고, 하는 척도 하지 않는다. 각 단계는 사람이 하고 기록을 남긴다.

1. 서명한 후보 digest를 고정해 실제 VM에서 설치·업그레이드(N-2 → N-1 → N 경로)를 검사한다.
2. RC를 48시간 이상 관찰한다(D-036 2항). nightly는 관찰 대상이 아니다.
3. 같은 서명 digest를 beta·stable로 승격한다. 다시 빌드하지 않는다.
4. [채널 준비 도구](channel/README.md)로 오프라인 TUF root·targets 서명과 온라인 snapshot·timestamp 갱신을 준비한다. 하드웨어 키 검토를 마친 세대만 게시한다(D-058).

저장소 설정(코드로 만들 수 없음): `main`의 브랜치 보호, 태그 보호 규칙(워크플로만 태그를 만들 수 있게), `release.yml` 변경 경보, 하드웨어 2FA. 조직·저장소 이름은 D-001 임시값이라 바뀌면 `release.yml`의 저장소 조건, `ci-plan.sh`·`ci-sign.sh`의 저장소 이름, 계획 시험, 설치·검증 설정의 신원 문자열을 한 번에 바꾼다.
