# CI와 시험 실행

CI는 세 단계로 나뉜다. PR마다 도는 검사는 빠르게 끝나는 것만 두고, 실제 PostgreSQL·Docker·k3s가 필요한 시험은 필요할 때와 출시 전에 실행한다.

| 단계 | 언제 | 무엇 | 워크플로 |
| --- | --- | --- | --- |
| PR 검사 | 모든 PR, main push | gofmt·golangci-lint·vet, 아키텍처 의존 검사, 빌드, 생성물 일치, 단위 시험(`-race`, 2샤드), 실제 브라우저 스모크(러너의 Chrome). `web/`이나 내장 번들이 바뀌면 웹 검사(생성 타입·라이선스·소스 규칙·tsc·vitest·출하 번들 검사·커밋된 내장 번들과 바이트 대조) | `.github/workflows/ci.yml` |
| 실환경 시험 | 수동 실행, `v*` 태그 | `scripts/lab/suite.py`의 suite를 잡 하나씩 병렬 실행 | `.github/workflows/integration.yml` |
| 보안 스캔 | 매주 월요일, 수동 | govulncheck. PR을 막지 않는다. 의존성 갱신은 Dependabot이 PR로 연다 | `.github/workflows/security.yml`, `.github/dependabot.yml` |
| 서명 출시 | `main`의 수동 실행(`workflow_dispatch`), nightly만 매일 예약 | 한 번 빌드한 CLI·컨트롤 플레인·에이전트·커넥터 이미지의 SBOM·SLSA 출처 증명·keyless cosign 서명, 서명 뒤 보호 태그. 아래 「서명 출시」 | `.github/workflows/release.yml` |

브랜치 보호에는 `ci.yml`의 `ci-ok` 잡 하나만 필수로 등록한다. 문서(`*.md`, `docs/`)나 `web/`만 바뀐 PR은 Go 검사를 건너뛴다. 웹 검사(`web` 잡)는 `web/`, `ci.yml`, `api/openapi/openapi.yaml`, 내장 번들(`internal/cp/webui/dist/`, `dist.sha256`)이 바뀔 때만 돈다. 로컬에서는 `web/`에서 `npm run check`와 `npm run build`로 같은 검사를 한다(`web/README.md`). Go 빌드·모듈·golangci-lint 캐시는 잡별 키로 main push에서만 저장하고 PR은 복원만 한다.

### 브라우저 스모크

`browser` 잡은 Go 검사가 도는 PR마다 `internal/cp/rest`의 `TestWebUIBrowserSmoke`를 실행한다. 이 시험은 러너에 깔린 Chrome(`/opt/google/chrome/chrome`)을 headless로 띄우고, 관리 라우트가 내장 번들과 쿠키 세션을 TLS 루프백 출처에서 서빙하는 모습을 연다. 확인 항목은 판정 [web-ui-v02](design/rulings/web-ui-v02.md) R-6 5·7과 06 §11.1 UI-12의 기본 스모크다.

- 응답마다 새로운 `index.html` nonce
- SC-11이 API를 부르지 않음
- 다른 출처·같은 사이트 다른 출처의 쓰기·JSON과 NDJSON 읽기·프레임 거부
- CSRF 없는 로그아웃과 쿠키+Bearer·쿠키 두 개 거부
- 세션 회수 뒤 열린 NDJSON 스트림의 `revoked` 종료
- 관리 출처가 바뀐 뒤 이전 쿠키 거부

브라우저를 내려받지 않는다. `CODENAME_TEST_BROWSER`가 없으면 시험이 건너뛰므로 잡이 실행 파일부터 확인한다. 실제 컨트롤 플레인과 적대적 데이터로 같은 항목을 보는 시험은 실환경 `e2e` 그룹의 `e2e-web`이다(`test/e2e/README.md`의 웹 UI 브라우저 시험).

### 내장 웹 번들

관리 출처가 제공하는 웹 UI는 `internal/cp/webui/dist/`에 커밋된 빌드 결과를 `go:embed`한 것이다(판정 [web-ui-v02](design/rulings/web-ui-v02.md) R-2·R-11). Go 잡과 릴리스 빌드는 Node를 쓰지 않는다. 대신 `web` 잡이 `npm ci --ignore-scripts` → `npm run build`로 다시 빌드한 결과를 커밋된 `dist/`·`dist.sha256`과 바이트 단위로 대조하고(`node scripts/embed-dist.mjs --check`), 한 번 더 지우고 빌드해 같은지 본다. 다르면 실패한다.

- `web/src`나 `web/package-lock.json`을 바꾼 커밋은 같은 커밋에서 `make web-dist`로 번들을 갱신한다. 번들만 고치거나 소스만 고쳐도 `web` 잡이 실패한다.
- `internal/cp/webui/dist/`와 `dist.sha256`은 생성물이다. 손으로 고치지 않는다.
- Go 시험(`internal/cp/webui`)이 내장 파일이 `dist.sha256`과 같은지 본다. Node 없이 돈다.

### 서명 출시

`release.yml`은 D-058의 출시 신원 `https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main`으로 서명한다. 발급자는 `https://token.actions.githubusercontent.com`이다. 수동 실행은 기본으로 계획만 검사한다. 개발 저장소 `yakisoba0728/codename`에서는 `main`에서 이 검사만 허용한다. 공식 저장소 `codename-dev/codename`에서만 `publish=true`로 수동 출시를 요청하거나 예약 실행으로 nightly를 만들 수 있다. 서명 신원은 D-001·D-058을 따라 첫 공개 태그 전에 확정한다.

| 잡 | 권한 | 하는 일 |
| --- | --- | --- |
| `plan` | `contents: read` | `ci-plan.sh`가 채널·버전·소스를 판정한다. 소스 커밋은 이 저장소의 보호 브랜치에 이미 있는 것만 받는다(N-1 백포트). 태그가 이미 있거나 조회에 실패하면 멈춘다 |
| `build` | `contents: read` | `ci-build.sh`가 소스 커밋을 한 번 빌드한다: 바이너리 셋과 goose, 바이너리별 SPDX SBOM, 커넥터 OCI 이미지, `BOM.tsv`. 서명 자격이 없고 결과 tar의 SHA-256을 출력으로 고정한다 |
| `sign` | `id-token: write`, `packages: write` | 빌드 결과의 SHA-256을 확인한 뒤 `ci-sign.sh`가 커넥터 이미지를 `ghcr.io`에 게시하고 keyless로 서명·증명한다(SLSA 출처 증명, SPDX SBOM). 바이너리별 증명과 서명한 `SHA256SUMS`, 설치 패키지 OCI blob의 서명, 정확한 신원·발급자로 검증까지 한다 |
| `tag` | `contents: write` | 서명이 모두 끝난 뒤 소스 커밋에 태그를 만든다. 사람이 할 단계를 실행 요약에 남긴다 |

입력은 `publish`(기본값 `false`), `channel`(`rc` 또는 `nightly`), `version`(`vX.Y.Z-rc.N`), `source`(비우면 `main`의 이 실행 커밋)다. nightly는 `nightly-<날짜>-<SHA 앞 7자리>` 태그를 쓴다. stable·beta는 RC의 같은 서명 digest를 승격한 것이라 이 워크플로로 다시 빌드하지 않는다. 실제 VM 검사, 48시간 관찰, 승격, 하드웨어 키의 오프라인 TUF root·targets 서명은 워크플로 밖의 수동 단계다(`scripts/release/README.md`). 저장소 쪽에서는 `main`의 브랜치 보호, 태그 보호(워크플로의 `GITHUB_TOKEN`만 태그를 만들 수 있게)와 `release.yml` 변경 경보가 필요하다.

## 로컬에서

```sh
make check          # PR 검사 전체: lint vet build test arch-lint check-generated
make web-dist       # 웹 번들 갱신(Node 필요): npm ci, build, internal/cp/webui/dist 복사, dist.sha256
make help           # 타깃과 실환경 suite 목록
```

실환경 시험은 로컬 Docker(default context)가 필요하다. k3s suite는 Docker 안에 일회용 k3s를 띄우고, `mixed`만 호스트 k3s(`/etc/rancher/k3s/k3s.yaml`)를 쓴다.

```sh
make test-suite SUITE=pg                      # suite 하나
make test-suite SUITE=docker-r4 RUN='^TestR4ProductDockerLifecycle$'   # 시험 하나
make test-postgres                            # 그룹 하나 (postgres, docker, k3s, build, e2e)
make test-release                             # 출시 전 전체
python3 -I scripts/lab/suite.py --list        # suite 설명
```

각 suite는 필요한 `CODENAME_TEST_*` 스위치를 켜고, goose·어댑터 바이너리·DinD 이미지 같은 픽스처를 준비한 뒤 `go test`나 해당 하니스 스크립트를 실행한다. 종료 코드는 시험 결과 그대로다. 실행 ID 라벨(`codename.example/ir0-gate`)이 붙은 컨테이너·네트워크·볼륨은 끝날 때 지운다. 실행 중 `-race`가 필요하면 `python3 -I scripts/lab/suite.py <suite> --race`를 쓴다.

`e2e` 그룹은 출시 전 스모크다. 출시 바이너리 스택의 기동·등록(`e2e-stack`), 트래픽 중 노드 단절 여정 하나(`e2e-traffic`, E2E-05), 보안 권고 회귀, 웹 UI 브라우저 보안(`e2e-web`)만 돈다. 예제의 빌드부터 설치형 CLI 배포, HTTPS 교체와 복귀까지는 `python3 -I scripts/lab/suite.py e2e-hello`로 실행한다. 나머지 사용자 여정은 그룹 밖의 `e2e-journeys`로 필요할 때 하나씩 실행한다(`python3 -I scripts/lab/suite.py e2e-journeys --run '^TestE2E09$'`). 여정 목록과 준비물은 `test/e2e/README.md`에 있다.

E2E·제품 시험은 시험 안에서 `go`로 픽스처를 빌드하는데, 실행 경계가 `PATH`의 `go`를 상위 디렉터리까지 root나 현재 사용자만 쓸 수 있을 때만 실행한다. 그룹 쓰기 권한이 있는 디렉터리에 받은 Go 도구 체인을 쓰면 `invalid executable policy`로 멈춘다.

보안 권고 회귀 시험은 `e2e` 그룹의 `e2e-cp`·`e2e-advisories`·`e2e-deploy`·`e2e-builder`와 `docker` suite에 나뉘어 있다. 웹 UI를 실제 브라우저로 보는 보안 시험은 같은 그룹의 `e2e-web`이다. GitHub 러너의 Chrome을 쓰고, 로컬에서는 `CODENAME_TEST_BROWSER`에 Chrome·Chromium 실행 파일의 절대 경로를 준다. suite별 시험과 범위는 `test/security/README.md`의 권고 suite 표를 따른다. `e2e-builder`는 호스트 Docker에 고정 BuildKit·DinD 이미지를 받아 둔다(`scripts/lab/prepare-runner images buildkit docker`).

한 시험은 한 suite에만 속한다. 예전 CI는 같은 시험을 여러 잡에서 다시 돌렸는데(예: PostgreSQL 통합 시험을 세 번), 지금은 suite 표(`scripts/lab/suite.py`의 `SUITES`)가 유일한 목록이다. 새 통합 시험 패키지를 추가하면 이 표에 등록한다.

## 출시 시험 전 점검

Linux amd64 작업 복사본에서 `make release-preflight`를 실행한다. [사전 검사](../scripts/lab/alpha-preflight.py)는 Go 도구 체인, 필수 명령, PostgreSQL 18 덤프·복원 클라이언트, Docker 엔진과 주요 잠금 이미지의 로컬 digest를 확인한다. 프로그램과 이미지를 설치하거나 시간 설정을 변경하지 않는다. `missingPinnedImages`가 비어 있지 않으면 필요한 이름을 `scripts/lab/prepare-runner images <이름> ...`에 전달해 준비할 수 있다. 사전 캐시가 필수인 시험은 `python3 -I scripts/lab/alpha-preflight.py --require-images`로 실행한다. 외부 레지스트리 접근과 실제 공급자 권한은 각 흐름에서 따로 검증한다.

UTC와 단조 시계를 100ms 간격으로 70초간 관측한다. 로컬에서 약 32초 간격으로 나타난 역행을 두 주기 이상 관찰하도록 정했다. UTC 역행 또는 두 시계의 진행 차이가 1초 이상이면 `invalid`, 관측 간격이 1초 이상 벌어지거나 전체 시간이 70초보다 짧으면 `incomplete`, 도구나 필수 캐시가 없으면 `blocked`다. `pass`만 종료 코드 0을 반환한다. `--clock-only --seconds 300`으로 시계만 별도 측정할 수 있다. 사전 검사 결과는 시험 도중의 시각을 보증하지 않으므로 실제 측정 구간에도 관측기를 둔다. 긴급 복구를 포함한 제품의 임대·시간 검증은 그대로 둔다.

검사 자체는 `python3 -I -B scripts/lab/test-alpha-preflight.py`로 재현한다. WSL 감지와 KVM 장치 존재는 환경 정보다. 가상 머신 기동과 외부 인증서 검사는 [후보 판정표](alpha-acceptance.md)를 따른다.

## 그 밖의 검사

| 명령 | 내용 |
| --- | --- |
| `make check-contracts` | OpenAPI·protobuf 호환성과 계약 대조 (API를 바꿀 때 수동 실행) |
| `make test-migrations-equivalence` | 고정 초기 DDL과 전체 Goose 이관 결과 비교 (실환경 워크플로 `all`에 포함) |
| `make vuln` | govulncheck |
| `make test-perf-<profile>` | 성능 측정 (`test/e2e/README.md`) |
| `make release-local-candidate CANDIDATE_SHA=<sha>` | 로컬 서명 후보 빌드 (`scripts/release/README.md`) |

도구 버전은 `tools/versions.lock`에 고정하고 `scripts/lab/install-tool <이름>`으로 설치한다.
