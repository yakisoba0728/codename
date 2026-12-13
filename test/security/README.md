# 보안 부정 시험

SEC-REQ 부정 시험은 일반 단위 시험(`make test`)에 포함된다. 이 묶음만 따로 돌릴 때는 다음을 실행한다.

```sh
go test -count=1 -run '^TestSecurity_' ./internal/transport/egress ./internal/platform/execargv ./internal/platform/log ./test/contract/mcp
```

| 요구 사항 | 시험 | 거부 관측 |
| --- | --- | --- |
| SEC-REQ-010·011 | egress | 허용 범위 이탈, 사설·메타데이터 주소, DNS 재해석, 리다이렉트, 응답 한도 위반을 거부한다. |
| SEC-REQ-001·027 | argv | 셸·스크립트·비허용 옵션·환경을 차단하고 실행 시간과 입출력 한도를 적용한다. |
| SEC-REQ-009 | 로그 | 카나리, 인증 값, 터미널 제어 문자가 JSON 로그에 나타나지 않는다. |
| SEC-REQ-024·030 | MCP | D-063 읽기 전용 프로필에서 쓰기 도구 등록을 막고, 비신뢰 출력의 제어 문자·카나리를 지운다. `approvalRef` 없는 적용은 계획에 결속된 사람 승인만 한 번 소비하고, 계획 생성자의 자기 승인과 잠금 대기 중 만료된 승인을 거부한다. |

### Critical 권고 회귀 시험

공개 권고(GHSA)별 공격 요청과 정상 대조군은 `test/e2e`와 `test/integration/docker`에 있고, 실환경 suite로 실행한다(`docs/ci.md`). `e2e-*` 네 suite는 출시 전 스모크인 `e2e` 그룹(`make test-e2e`)에, `docker`는 `docker` 그룹에 들어 있다.

| suite | 시험 | 범위 |
| --- | --- | --- |
| `e2e-cp` | `TestCriticalAdvisories`, `TestAdvisoryProductContracts` | 컨트롤 플레인 (PostgreSQL), 제품 계약(CT-POL·VOL·EDGE·SEC) |
| `e2e-advisories` | `TestRuntimeAdvisories` | 워커·게이트웨이·서명자·에이전트 런타임 |
| `e2e-deploy` | `TestDeployAdvisories` | 배포 경로 (개인 레지스트리 포함) |
| `e2e-builder` | `TestBuilderAdvisories` | 등록된 출시 빌더의 RunBuild·웹훅·AI 빌드 (BuildKit, 호스트 Docker에 고정 빌더 이미지) |
| `docker` | `TestDockerRouteAdvisories`, `TestDockerAdvisoryPlacements` | Docker 런타임의 경로·배치 권고 (DinD) |

`e2e-cp`의 정상 대조군(`spec/validate`)은 승인된 GitHub 소스 연결(`sourceRef`)과 레지스트리 계정(`build.registryRef`)을 가진 Git 애플리케이션이다. `.git`으로 끝나는 URL이나 이 참조가 빠진 문서는 제품이 거부하므로 대조군이 될 수 없다.

하위 시험 이름은 `<시험>/<시나리오>/<권고 ID>/<셀>`이므로 `RUN`으로 권고 하나만 고를 수 있다.

```sh
make test-suite SUITE=e2e-cp RUN='^TestCriticalAdvisories$/E2E-13'
```

### 에이전트 업그레이드

`test/integration/agentupgrade`의 UP-F-02 시험은 출시 빌드 에이전트가 일회용 systemd 컨테이너에서 자기 `codename-agent upgrade`로 N→N+1 전환을 검증·설치·재시작하는 여정이다(rulings/agent-upgrade-keyless-cell.md). `CODENAME_TEST_AGENT_UPGRADE_CANDIDATE`(N)와 `CODENAME_TEST_AGENT_UPGRADE_NEXT`(N+1)는 `scripts/release/local-candidate.sh <커밋 SHA>` 출력 디렉터리다. 이 스크립트는 그 커밋을 `git archive`로 빌드하고 `SOURCE_COMMIT`·`BOM.tsv`·바이너리를 나열한 `SHA256SUMS`에 서명한다. 여정은 `BOM.tsv`의 에이전트 digest와 같은 바이너리만 받는다. `CODENAME_TEST_RC_CANDIDATE_SHA`로 후보를 지정하면 N의 `SHA256SUMS`가 `CODENAME_TEST_RC_CANDIDATE_PUBLIC_KEY`(번들 밖에서 받은 후보 서명 공개 키)로 오프라인 검증돼야 하고, `SOURCE_COMMIT`·`BOM.tsv`·에이전트가 그 목록의 digest와 같아야 하며, `SOURCE_COMMIT`이 후보 SHA여야 한다. 키가 없거나 하나라도 다르면 여정이 실패한다. 여정은 `release bundle: source=<SHA>` 줄을 남긴다. `CODENAME_TEST_COSIGN`은 고정 cosign(`scripts/lab/install-tool cosign`)이다. 신뢰 앵커(TUF root, Fulcio·CT·Rekor 공개 키, trusted root)는 실행마다 새로 만들어 그 호스트의 설치 설정에만 쓰고, 이름은 `.test` 아래에 둔다. 제품 코드·플래그·빌드에는 시험 앵커가 없다. 공개 Sigstore 서명과 공개 TUF 채널의 출시 서명 대조는 **공개 서명 대기 · 미실행**이며, 공개 앵커의 argv 근거는 `TestUPF09RealCosign`이 대신한다.
