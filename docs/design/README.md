# Codename 최종 상태 문서

> 이 폴더(`docs/design/`)는 설계 원본이다. 2026-12-14에 저장소 밖 설계 작업 폴더의 `final/`과 설계 판정 `review/rulings/*.md`를 그대로 옮겼다. 그 밖의 작업 기록(`review/`의 검토·증거, `handoff/`, `goal.md`, `PROGRESS.md` 등)은 저장소에 넣지 않았고, 그쪽을 가리키던 링크는 글자만 남겼다. 설계 판정은 [`rulings/`](rulings/)에 있다.

**현재 상태(2026-12-14) · 구현 완료 · 목표 D 조건부 합격 유지.** 공개 `main`은 `c17134e3`다. 목표 D 판정과 아래 [최종 검증](#최종-검증)·[구현 범위](#구현-범위)·[구현 라운드와 게이트](#구현-라운드와-게이트)의 결과는 최종 후보 `62f6d404` 기준이고, 그 뒤 판정을 다시 내리지 않았다. 2026-12-08까지의 첫머리 기록은 [이전 상태 기록](#이전-상태-기록-2026-12-08)에 그대로 옮겼다. 완료 조건 · D단계 최종 판정 · 진행 기록 · 통합 인수 기록

2026-12-14에 PR 10개를 `main`에 병합했다.

- [#1](https://github.com/yakisoba0728/codename/pull/1) 감사 수정·릴리스 신뢰성·3단 CI·E2E 경량화·go1.27.5(`2d4e1505`)
- [#2](https://github.com/yakisoba0728/codename/pull/2) actions/checkout 7.0.1
- [#3](https://github.com/yakisoba0728/codename/pull/3) Go 모듈 18개 갱신
- [#4](https://github.com/yakisoba0728/codename/pull/4) GitHub 러너에서 e2e 스모크 수정
- [#5](https://github.com/yakisoba0728/codename/pull/5) k3s·Docker 제품 suite 분리
- [#6](https://github.com/yakisoba0728/codename/pull/6) x/mod 0.44.0
- [#7](https://github.com/yakisoba0728/codename/pull/7) 실행되지 않던 시험 5개 삭제
- [#8](https://github.com/yakisoba0728/codename/pull/8) 의존성 기록을 go.mod에 맞춤
- [#9](https://github.com/yakisoba0728/codename/pull/9) `DEPENDENCIES.md`에서 버전 열을 빼고 `go.mod`를 기준으로 삼음
- [#10](https://github.com/yakisoba0728/codename/pull/10) E2E-29와 함께 사라진 `evaluation` Git 빌드 거부 검사를 단위 시험으로 복원

CI는 GitHub-hosted 러너에서 돈다. 구성은 PR #1의 3단 CI다. [D-072](00-decisions.md)

- `ci.yml`은 PR 게이트다. `main` 브랜치 보호의 필수 검사는 `ci-ok` 하나이고, 필수 리뷰는 없다.
- `integration.yml`은 수동 실행과 `v*` 태그에서 실환경 suite를 돈다. 그룹은 `all`·`postgres`·`docker`·`k3s`·`build`·`e2e`다. 그룹에 속한 suite는 28개이고, `all`은 여기에 이관 동등성 검사(`equivalence`)를 더한다. `mixed`와 `e2e-journeys`는 그룹 밖 수동 suite다.
- `security.yml`은 매주 govulncheck를 돈다.
- Dependabot은 Go 모듈을 매주, GitHub Actions를 매월 갱신 PR로 올린다.

**실환경 결과.** 2026-12-14에 `main` `0553e0fc`에서 `group=all` 전체 실행 [49266876475](https://github.com/yakisoba0728/codename/actions/runs/49266876475)가 통과했다. 그룹 suite 28개, 이관 동등성 검사, 계획 잡까지 잡 30개가 모두 성공했고, 실행 시간은 약 30분이다. 가장 오래 걸린 suite는 `docker-r4`(약 26분)와 `docker-held`(약 24분)다. 이후 `main`에 들어간 #9·#10은 문서와 단위 시험만 바꿨다. 그룹 밖 `mixed`와 `e2e-journeys`는 이 실행에 포함되지 않는다.

**저장소와 문서 정리.** 2026-12-14에 `main` 밖의 원격 브랜치를 모두 지웠다. 지우기 전의 백업 번들은 로컬 `backups/2026-12-14/`에 있다. 같은 날 설계 문서를 코드에 맞췄다. 대상은 OpenAPI·proto 원천, 패키지 트리, 의존성 표, CI 설명, D-072 등 결정 개정이다.

## 이전 상태 기록 (2026-12-08)

아래는 2026-12-08 당시의 첫머리를 바꾸지 않고 옮긴 것이다. 여기 나오는 CI 실행과 잡 이름은 PR #1 이전 구성이다.

**구현 완료 · 최종 검증 완료 · 목표 D 조건부 합격.** 공개 `main`은 `7803db10`(`7803db10aed0512338977e9e4c5b97dc1080157c`)이다. 2026-12-08에 `fb4af0e8`에서 전진했다(조상 확인 `fb4af0e8` ⊂ `7803db10`). 승격 이력은 `b3f8666f` → `c645b177` → `508c2ec1` → `62f6d404` → `fb4af0e8` → `7803db10`이다. `fb4af0e8`은 D-058 개정(2026-12-07)의 root 정족수 1 구현이다. Presubmit [47809550753](https://github.com/yakisoba0728/codename/actions/runs/47809550753)·[47811689338](https://github.com/yakisoba0728/codename/actions/runs/47811689338)과 Full CI [47809550974](https://github.com/yakisoba0728/codename/actions/runs/47809550974)가 통과했다. `7803db10`은 후속 묶음 2를 담는다. 들어간 것은 다음과 같다. 후속 목록의 N4~N8과 N3 R-3. E2E-29 VM 설치 드라이버와 VM 밖 관측기. N9 시험 대기. 동작을 바꾸지 않는 리팩터. 실패 후보 정리 후속 R-1~R-3(M5·M6·M7, M1의 보존 목록 원소). E2E-04 실제 발급과 `serving_certificate` 만료 보고. 수신함 과대 프레임 거부. E2E-15 `resolve-held` ETag. Presubmit [47896914164](https://github.com/yakisoba0728/codename/actions/runs/47896914164)이 통과했다. Full CI [47896914264](https://github.com/yakisoba0728/codename/actions/runs/47896914264)는 시도 2에서 모든 잡과 집계 `ci-required`가 통과했다. 실행 결론 표기만 `startup_failure`로 남았다. `fb4af0e8`·`7803db10`에서는 원격 RC를 다시 돌리지 않았다. 2차 통합 `734dc2db`는 CI 검증 중이다. 아래 RC 47750364713과 최종 검증 결과는 `62f6d404` 기준이다. R0~R6 구현, 최종 검증에서 나온 수정, `508c2ec1` 뒤의 [후속 묶음](#508c2ec1-뒤-후속-묶음)을 모두 `main`에 올렸다. 독립 검증과 재검증, 권고 원장 343셀, D-035 VM 결과는 [최종 검증](#최종-검증) 절에 있다. 차단·높음은 0건이다. 판정은 조건부 합격이다. 중간 이하 결함이 남았고, v0.1 RC 시나리오 E2E-04·15·29를 [충족하지 못했다](#남은-위험과-다음-할-일). `62f6d404`의 원격 RC [47750364713](https://github.com/yakisoba0728/codename/actions/runs/47750364713)에서 RC 원장은 ready=True다(셀 343/343, 권고 96/96, 증거 미완료 0). `ir6-e2e-roles`의 필수 9개(E2E-02·03·05·06·09·10·11·14·23)와 E2E-25가 통과했다. `ir6-e2e` 잡과 집계 `ci-required`의 실패 사유는 E2E-24 하나뿐이다. 사용자 자원(`CODENAME_E2E_VM`·`CLOUDFLARE`·`TAILSCALE`)이 설정되지 않았다. 완료 조건 · D단계 최종 판정 · 진행 기록 · 통합 인수 기록

같은 SHA에서 원격 CI가 통과했다.

- Presubmit [47750327100](https://github.com/yakisoba0728/codename/actions/runs/47750327100)이 첫 시도에 통과했다. 잡 6개 가운데 4개가 통과했고 2개는 건너뛰었다.
- 통합 배치(Full CI) [47750327023](https://github.com/yakisoba0728/codename/actions/runs/47750327023)이 첫 시도에 통과했다. 잡 41개 가운데 39개가 통과했고 `prepare-cache`·`sbom` 2개는 건너뛰었다.
- 커버리지 원장의 핵심 46개 패키지가 모두 80% 하한을 넘었다(배치 47750327023의 `ci-required` 집계). PostgreSQL 81.1%, Gateway 88.5%, Signer 82.4%, Docker 어댑터 82.5%이고, 가장 낮은 패키지는 Cloudflare 어댑터(80.2%)다. 후속 묶음 중에 PostgreSQL(79.8%)과 Docker 어댑터(75.9%)가 하한 밑으로 내려가 시험을 더했다(`91b931ae`·`e1c7f9ca`).
- 직전 `main` `508c2ec1`은 Presubmit [47627765690](https://github.com/yakisoba0728/codename/actions/runs/47627765690)·[47630488339](https://github.com/yakisoba0728/codename/actions/runs/47630488339)와 Full CI [47627765619](https://github.com/yakisoba0728/codename/actions/runs/47627765619)를 통과했다. Full CI의 첫 시도에서는 `product-k3s`가 러너의 github.com 연결 시간 초과(`curl: (28)`)로 실패했고, 재실행에서 통과했다.

## `508c2ec1` 뒤 후속 묶음

2026-12-07 01:32 KST에 `508c2ec1`을 기준으로 시작해 `62f6d404`로 `main`에 들어갔다. 커밋은 병합을 빼고 53개다. OpenAPI·Agent v1 proto·DB 이관은 바뀌지 않았다. 항목별 경과는 진행 기록의 2026-12-07 항목에 있다.

- **R4 세션 견고성.** 최종 수정분 재검증의 높음 ①②를 고쳤다. 노드는 게이트웨이의 응답 상한보다 오래 기다린다. 판정 없는 서명자 호출은 한 프레임 기한 안에 `unavailable`로 끝낸다. 핸드셰이크·lease·Confirm·등록·갱신·키 교체에서 일시 오류와 권위 거부를 나눴다. 전송이 끝나거나 핸드셰이크가 응답 없이 끝나면 다시 접속한다. 함께 `EnrollmentPoll` 간헐 실패의 원인을 고쳤다. 첫 등록 인증서를 발급 시각보다 먼저 활성화하던 초 경계 결함이다(`219d5c86`).
- **E2E-05 Docker 다중 복제.** 복제본 슬롯을 서로 다른 노드에 한 번에 예약한다. 슬롯마다 단계를 승인·서명한다. 라우트 전환은 다른 슬롯의 백엔드를 이어받는다. 장애 때는 결손을 표시하고 자동 보충은 하지 않는다. 수동 재배치는 v0.8 범위로 판정했다([판정](rulings/e2e05-manual-relocation.md)).
- **E2E-10 Docker 런타임 시크릿.** `EnsureRevision`에 키·버전·모드를 서명하고, 값은 `DeliverSecret`으로 봉인해 전달한다. 전달 영수증을 결속한다. 모드는 `file`(tmpfs 0400)과 `compat`이다.
- **E2E-09 실패 후보 폐기.** 전환 전에 실패한 후보는 같은 작업이 종결 전에 서명된 `RetireRevision`으로 걷는다([판정](rulings/e2e09-failed-candidate-retire.md)). `TestR4ProductDiscardsFailedCandidate`를 `product-docker` 필수 목록에 넣었다.
- **E2E-06 ready 보고와 E2E-15·29 증거.** Docker ready 보고를 워크로드별로 받는다. 재사용 OCI 리비전의 해석 결함을 고쳤다. 수집 중인 digest의 재제출은 충돌(409)로 답한다. `evaluation` 설치는 Git 빌드를 접수 전에 거부한다(`E-RUN-002`, 2 GiB 안내).
- **RC 원장 스테이징.** RC 잡이 BuildKit 이미지, k3s gateway 픽스처, 에이전트 업그레이드 후보를 준비해 CI에서 원장 343셀을 끝까지 돈다. 얕은 체크아웃에서 고정 커밋을 확보하고, 역할·E2E 잡의 고정 이미지를 전수 대조한다.
- **역할 여정 잡 분리.** RC 6의 `ir6-e2e-roles`가 출시 `worker`·`gateway`·`signer`와 에이전트 세션을 띄워 v0.1 여정을 돈다. 잡 통과에는 필수 9개가 필요하다. E2E-04·15·29는 증거만 수집한다. [역할 여정 기록](https://github.com/yakisoba0728/codename/blob/62f6d404e29d90441cbea474f18dfe874d6afec8/test/e2e/ROLE-JOURNEYS.md)
- **시험 플레이크 수정 5건(시험만 변경).** 커밋 중인 spool 단계 파일을 두 번 세던 집계(`f89e24c9`), 시간 창으로 세던 에이전트 업그레이드 유닛 시작 횟수(`bde6a1a1`), 끊긴 k3s port-forward의 재기동(`a02df88f`), 그리고 앞의 두 수정이 깬 의존 경계(`273e70e2`)와 lint 예외(`2a427f42`)의 정리다.
- **그 밖.** 독립 재검증 두 번에서 나온 수정(취소 경합, 정리 서명 증거, 복제 배치의 터널·다중 라우트 승인 전 거부 등), 커버리지 시험, PostgreSQL smoke 실패 진단, BuildKit 호스트 네트워크 정책 준비 실패 진단, edge 토큰 경로, 빌더 이전 문서가 들어갔다.

## 시스템 개요

Codename은 독립 Docker 서버와 기존 k3s를 관리하는 셀프호스팅 PaaS다. 컨트롤 플레인은 PostgreSQL 18과 River를 사용하고 API·worker·gateway·signer를 별도 권한으로 실행한다. 에이전트는 아웃바운드 mTLS로 연결해 승인된 서명 작업을 실행한다. API·CLI·로컬 stdio MCP는 같은 서버 인가·계획·적용 계약을 사용한다. 공개 경로에는 Traefik과 Cloudflare Tunnel·DNS를, 사설 접근에는 Tailscale을 사용한다. [아키텍처](02-architecture.md) · [보안 경계](03-security.md)

## 최종 검증

**검증 완료 · 원격 RC 완료.** 항목별 담당·증거 경로·판정은 D단계 최종 판정에 모은다. 검증에서 나온 결함은 고친 뒤 영향 범위를 다시 검증했다. 그래서 후보 SHA가 `b3f8666f`에서 `c645b177`을 거쳐 `508c2ec1`로 바뀌었다. 후속 묶음에서는 `621f8bc2` → `b67c6f00` → `51e5fa9c` → `02fa1608` → `643518c8` → `afbcf8d6` → `62f6d404` 순서로 후보를 다시 고정했다. `62f6d404`에서는 Presubmit·Full CI·원격 RC를 한 번씩 돌렸고, RC 안에서 원장 343셀이 끝까지 돌았다. D-035 VM은 `62f6d404`에서 다시 돌리지 않았다.

| 검증 | 범위 | 보고 위치 | 결과 |
|---|---|---|---|
| 독립 검증 A | `e049c4fc..d7bf4fba` 28커밋. 보류 해제 경로, 취소 정산, 롤아웃 보강 | 보고서 | **조건부 합격**(차단·높음 0, 중간 1, 낮음 2, 사소 1). F-A1~F-A4는 `da833615`·`30063514`에서 고쳤고, 통합 재검증이 해소를 확인했다. |
| 독립 검증 B | `d7bf4fba..b3f8666f` 49커밋. K Gateway 라우트, 권고 원장·cosign, 커넥터 세션 종료 지연 원인 | 보고서 | **조건부 합격**(높음 1, 중간 3, 낮음 3). 높음 F1은 서명 이력이 있는 K 라우트를 커넥터 폐기·클러스터 해체 뒤 삭제할 수 없는 결함이다. F1~F7은 `b5b5cca1`에서 고쳤다. |
| 수정분 재검증 | `b3f8666f..b5b5cca1` 12커밋. 검증 B의 F1~F7 수정 | 보고서 | **조건부 합격.** F1·F3·F4·F5·F7 해소를 확인했다. F2를 덜 고친 중간 R1(프레임 상한 10초)과 낮음 R2는 `ad10f5d3`에서 고쳤다. R4 관찰(전환 시험 1회 실패)은 [남는 위험 R4](#남은-위험과-다음-할-일)로 이어졌다. |
| 통합 재검증 | `b5b5cca1..3dab89ac`. 수정 통합, VM 빌더 결함, CI 분할·캐시, 원장 병렬화 | 보고서 | **불합격 → 해소.** 차단 B1(E2E 하네스의 BuildKit 이미지 미적재)과 B2(커버리지 모드 stderr 비교)는 `94fb69ca`·`5b3f1106`에서 고쳤다. `c645b177` Full CI [47558703225](https://github.com/yakisoba0728/codename/actions/runs/47558703225) 통과로 해소를 확인했다. 높음은 0건이다. R1·R2·F-A1~F-A4 해소를 확인했다. 중간 M1(k3s 전환 뒤 `Held`)은 R4다. |
| 최종 수정분 재검증 | `c645b177..508c2ec1` 6커밋. 빌더 고정 시스템 계정(`f069ef8a`), R4 일시 오류 분리·커넥터 재접속(`ab1e813d`·`f0b55f69`·`cb777ea2`) | 보고서 | **검증자 판정 불합격(차단 0, 높음 2) → 오케스트레이터가 R4 남는 위험으로 분류.** 두 높음은 새 재접속 완화가 「서명자 장애가 약 10초 이상 이어질 때」를 덮지 못한다는 범위 지적이다. 그 경우 동작은 이전 `main`(`c645b177`)과 같다. 세션이 끝나고 배포는 `Held`로 남아 안전이 유지되므로 회귀가 아니다. R4는 결함 상한(3회)을 넘어 승격 차단에서 뺐다. 안전 경계·영수증 멱등성·빌더 유닛 하드닝은 문제가 없었다. 두 높음은 후속 묶음에서 고쳤다. |
| 후속 재검증 1차 | `508c2ec1..621f8bc2` 157파일. 세션 견고성, Docker 다중 복제·런타임 시크릿, 실패 후보 폐기, 역할 여정 잡 | 보고서 | **차단 1, 높음 6, 중간 7, 낮음 1 → 대응.** 차단 C1은 `ir6-e2e-roles`가 지금 증거로는 통과할 수 없다는 지적이다. C1·H1~H6·M2~M4·L1은 `b67c6f00`까지 고쳤다. M1·M5·M6·M7은 [후속 목록](#남은-위험과-다음-할-일)으로 넘겼다. |
| 후속 재검증 2차 | `621f8bc2..b67c6f00` 62파일. 1차 지적 수정분과 CI 실패 수정분 | 보고서 | **차단 0, 높음 1(N1), 중간 4(N2~N5), 낮음 2(N6·N7) → 대응.** 1차의 H1·H2·H3·H5·H6·M2·M3·M4·L1은 해소됐고, C1·H4는 부분 해소다. N1은 역할 잡이 v0.1 RC 시나리오 E2E-04·15·29를 판정에서 뺀다는 지적이다. 오케스트레이터는 잡 녹색을 RC 수용 근거로 쓰지 않기로 하고, 세 시나리오를 미충족으로 이 문서에 적었다. N2는 이번 변경의 회귀라 `f72a5345`에서 고쳤다. 보고서의 N7(새 `integration` 태그 시험이 CI에서 돌지 않음)은 `91b931ae`에서 CI `postgres` 잡에 연결했다. N3~N6은 후속 목록이다. 후속 목록의 N7~N9는 진행 기록이 나중에 붙인 번호이고, 이 보고서의 N7과 다르다. `b67c6f00` 뒤의 변경(N2 수정, 커버리지 시험, RC 스테이징, 시험 수정)은 독립 재검증 없이 CI와 RC로 확인했다. |
| 권고 원장 | `62f6d404`의 RC 원장(CI). `508c2ec1`의 v0.1 343셀 로컬 엄격 판정과 `b3f8666f` 재판정 | RC [47750364713](https://github.com/yakisoba0728/codename/actions/runs/47750364713) `ir6-e2e` · `508c2ec1` 보고서 · 증거 | **합격.** `62f6d404` RC 원장은 ready=True, 셀 343/343, 권고 96/96, 증거 미완료 0이다. CI RC 잡만으로 원장을 끝까지 돈 것은 이번이 처음이다. 앞선 후보에서는 얕은 체크아웃의 커밋 확보 실패(`02fa1608`), UP-F-02 시험 플레이크로 342/343(`643518c8`), 보안 게이트 실패로 ready=False(`afbcf8d6`, 셀·권고는 모두 통과)가 있었다. `508c2ec1` 로컬 2차 전체 실행(2026-12-06 18:30:48~18:46:40 KST, 952초)도 ready=True, 343/343, 96/96이었다. 그 1차 실행은 실행 디렉터리 권한 775 때문에 2셀이 돌지 않았다(운영 실수). `b3f8666f` 재판정도 343/343·96/96이었다(증거). |
| D-035 VM | `b3f8666f` 전체 매트릭스(로컬 후보 서명, KVM 혼합 8 VM, 별도 K Gateway·Ingress, UP-F-02 T5, O-1)와 `508c2ec1` 부분 재실행(K 라우트 4회, 배포 유닛 빌더 전원 차단) | `508c2ec1` 절 · `b3f8666f` 절 | **합격(`508c2ec1`까지).** `508c2ec1`에서 두 셀이 합격했다. K 라우트는 4/4이고, 빌더 전원 차단은 배포 유닛을 그대로 써서 6기준을 충족했다. 직전 `c645b177` 실행에서는 K 라우트 2/4, 배포 유닛 빌더가 불합격이었다. 그 수정이 `f069ef8a`와 `ab1e813d`·`f0b55f69`·`cb777ea2`다. 전체 매트릭스는 `b3f8666f` 절을 인용한다. 그 절의 중간 결함 2건(빌더 재시도 지연, K 라우트 `Held`)은 이번 재실행에서 재현되지 않았다. 4/4는 실패가 재현되지 않은 결과이고, 새 재접속 경로가 `Held`를 막은 직접 관측은 아니다. `62f6d404`에서는 VM을 다시 돌리지 않았다. 후속 묶음의 Docker 다중 복제·런타임 시크릿·실패 후보 폐기에는 VM 증거가 없고, CI 제품 시험과 RC 역할 여정이 근거다. |
| 원격 RC | 최종 SHA `62f6d404`에서 IR-6 RC 한 번 | [47750364713](https://github.com/yakisoba0728/codename/actions/runs/47750364713) | **`ir6-e2e`만 실패(E2E-24 사용자 자원 미설정) · 원장 ready=True · 역할 여정 필수 9개 통과.** 첫 시도, 2026-12-07 04:35:37Z 시작, 잡 67개. 64잡 통과, `prepare-cache` 건너뜀, `ir6-e2e`와 집계 `ci-required` 실패다. 실패 원인은 「필수 E2E 미통과 ['E2E-24']」 하나뿐이다. E2E-24는 `CODENAME_E2E_VM`·`CLOUDFLARE`·`TAILSCALE` 실계정이 없어 미설정으로 건너뛰었다(사용자 결정 대기). 이 결과는 RC 연속 실행 전부터 예상했다. 원장은 ready=True, 셀 343/343, 권고 96/96, 증거 미완료 0이다. E2E-25는 `passed`다. `sec`·`vuln`·`sbom`이 통과했다. `ir6-e2e-roles`(후보 `62f6d404`, `dirty=false`)의 필수 9개 E2E-02·03·05·06·09·10·11·14·23이 모두 `passed`다. 증거 수집 대상은 E2E-04 `skipped`, E2E-15 `failed`, E2E-29 `skipped`이고, 잡 판정에서 빠진다. 잡 녹색은 이 세 시나리오의 RC 수용이 아니다([남은 위험](#남은-위험과-다음-할-일) 1). 앞선 후보 RC [47712519425](https://github.com/yakisoba0728/codename/actions/runs/47712519425)·[47718884211](https://github.com/yakisoba0728/codename/actions/runs/47718884211)·[47739841956](https://github.com/yakisoba0728/codename/actions/runs/47739841956)은 CI 준비 결함, 시험 플레이크, 정적 게이트 실패로 끝났고, 고친 결과가 `62f6d404`다. 직전 `main` `508c2ec1`의 RC [47634977357](https://github.com/yakisoba0728/codename/actions/runs/47634977357)은 D단계 참고 기록에 있다. E2E 판정 |

- **최종 후보 SHA:** `62f6d404`(`62f6d404e29d90441cbea474f18dfe874d6afec8`). `b3f8666f` → `c645b177` → `508c2ec1` → `62f6d404` 순서로 빨리감기 승격했다. 이 전진은 조상 확인(`508c2ec1` ⊂ `62f6d404`) 뒤 2026-12-07 14:47 KST에 했다. 그 뒤 `main`은 `fb4af0e8`(D-058 root 정족수 구현, `update` 패키지와 시험만 변경, Presubmit·Full CI 통과, 원격 RC 재실행 없음)과 `7803db10`(후속 묶음 2, Presubmit·Full CI 전 잡 통과, 원격 RC 재실행 없음)으로 전진했다. 2차 통합 `734dc2db`는 검증 중이다.
- **열린 결함:** 차단 0, 높음 0. 높음 0은 오케스트레이터 분류 기준이다. 후속 재검증 2차의 높음 N1은 고치지 않았다. 대신 역할 잡 녹색을 RC 수용 근거로 쓰지 않고 E2E-04·15·29를 v0.1 RC 미충족 시나리오로 적는 것으로 처리했다. 중간 이하로 남은 것은 M1(잔여 회수 단계·K)·N3(R-1·R-2)·N9(제품 쪽 재검토)와 E2E-06 manifest 응답 항목 등이다. M5~M7·N4~N8은 `main` `7803db10`에서 고쳤다. 목록은 [남은 위험과 다음 할 일](#남은-위험과-다음-할-일)에 있다.
- **최종 결론:** 목표 D는 **조건부 합격**이다. 차단·높음은 0건이고 중간 이하가 남았다. 원격 RC 47750364713에서 원장 ready=True, 역할 여정 필수 9개, E2E-25가 통과했다. v0.1 RC 시나리오 E2E-04·15·29는 미충족이다. 참조 VM·미조립 8개(E2E-01·13·16~20·22)는 기존 증거 매핑만 있다. E2E-24 실계정과 공개 HTTPS는 **사용자 자원 대기 · 미실행**이다. D단계 최종 결론

## 구현 범위

| 범위 | `62f6d404` 상태 | 근거 |
|---|---|---|
| 구현 회차 | R0~R6을 모두 구현했다. 회차별 게이트는 [아래 표](#구현-라운드와-게이트)에 있다. `508c2ec1` 뒤의 추가 구현은 [후속 묶음](#508c2ec1-뒤-후속-묶음)에 있다. | [12 §13 작업 분할과 게이트](12-impl-blueprint.md#13-ir-0ir-6-작업-분할과-게이트) |
| REST·CLI·MCP | 세 표면이 OpenAPI 134개 작업(133경로)을 같은 인가·계획·적용 계약으로 쓴다. 작업별 CLI 명령과 MCP 노출은 OpenAPI 확장이 정하고, `tools/parity`가 양방향으로 대조한다. 후속 묶음에서 OpenAPI는 바뀌지 않았다. | [OpenAPI](blueprint/openapi.yaml) · [CLI](../cli.md) · [MCP](../mcp.md) |
| DB 이관 | `0001_init`부터 `0157_signing_route_history`까지 파일 89개다. 후속 묶음에서 이관은 추가되지 않았다. 초기 DDL과 전체 이관의 최종 카탈로그는 C-3에서 맞췄고, `postgres-equivalence` 잡이 검사한다. | [C-3 판정](rulings/c3-ddl-equivalence.md) · [DB 원본](blueprint/schema) |
| 청사진 핀 | 구현이 고정한 청사진 파일 26개(OpenAPI, Agent v1 proto, 서명 전상 벡터, DB 검증 픽스처 등)의 sha256이 지금 청사진과 같다. 청사진 v1 후속 동기화를 받았다. | 후속 판정 · [동기화 요청](rulings/blueprint-followup-sync.md) |
| 오류 코드 | 사용자 결정 #22의 `E-BUILD-001`·`E-BUILD-002`가 들어 있다. | [구현 요청](rulings/build-error-codes.md) |

## 구현 라운드와 게이트

잡 이름은 `62f6d404` 통합 배치 [47750327023](https://github.com/yakisoba0728/codename/actions/runs/47750327023)의 잡이고, 모두 첫 시도에 통과했다. 「최종 검증 결과」의 판정 근거는 D단계 최종 판정에 있다. 원격 RC 47750364713은 `ir6-e2e`만 실패했다([최종 검증](#최종-검증)).

| 회차 | 구현과 근거 | `62f6d404` 배치 잡 | 최종 검증 결과 |
|---|---|---|---|
| R0 · 공통 뼈대와 CI | 공통 모듈, 게이트, 의존 경계 검사, GitHub-hosted 잡 샤딩. R0 독립 검증 · CI 실측 | `build-boot`·`generated`·`lint`·`vet`·`contracts-boundaries`·`unit-race-0`~`3`·`ci-required` | 합격. 커버리지 46/46 |
| R1 · PostgreSQL·인증·REST | 이관 `0001`~`0157`, RLS, 역할별 로그인, 설정 토큰, REST 134개 작업. C-3 초기 DDL 동등성. R1 독립 검증 · [C-3 판정](rulings/c3-ddl-equivalence.md) | `postgres`·`postgres-equivalence` | 합격. 동등성·이관 변경 없음(`b3f8666f` 이후 이관 추가 0) |
| R2 · 에이전트 신뢰와 큐 | mTLS 등록·승인·복귀·갱신·폐기, 봉인 키, 서명 작업·영수증·큐. 후속 묶음에서 세션 일시 오류 분리와 재접속, `EnrollmentPoll` 초 경계 결함 수정. R2 독립 검증 · [S-2 판정](rulings/s2-checkpoint-key.md) · 후속 재검증 2차 | `postgres-r2-route`·`postgres-r2-enrollment`·`postgres-r2-product`·`postgres-queue`·`product-enrollment`·`product-k3s-enrollment` | 조건부 합격. 표준 구성의 일시 오류 분리는 해소. 기존 결함 N5·N8과 `queueReport` 원인 로그(N7)가 남음 |
| R3 · Docker·k3s·Traefik | Docker 적합성, 커넥터가 발급하는 k3s Gateway 라우트(이관 0157), v0.1 Ingress 조회 전용, K-3·K-5. R3 독립 검증 · [K 라우트 판정](rulings/k-gateway-route.md) | `docker-conformance`·`docker-dind`·`k3s-gateway`·`k3s-ingress`·`postgres-routing`·`product-docker`·`product-k3s` | 합격. 검증 B의 F1·F3·F4 해소, VM K 라우트 4/4(`508c2ec1`). 공개 HTTPS는 [미실행 항목](#미실행-항목) |
| R4 · BuildKit·OCI·롤아웃 | Git 앱 결속과 RunBuild, 멀티서버·다중 라우트, 지속 Ready·롤백, 앱 단위 직렬화, 보류 사유별 해제, B6 비공개 ImagePull, S-3 채택. 후속 묶음에서 Docker 다중 복제(E2E-05)와 실패 후보 폐기(E2E-09). [배포 직렬화](rulings/deploy-serialization.md) · [보류 해제](rulings/held-resolution.md) · [실패 후보 정리](rulings/e2e09-failed-candidate-retire.md) · Docker 인수 기록 | `docker-rollout`·`product-runbuild`·`product-docker`·`product-k3s-transition`·`product-docker-held-authority`·`product-docker-held-retry` | 조건부 합격. VM 배포 유닛 빌더 합격(`508c2ec1`). 정리 잔여 회수(M1), 작업 단계 표시(M5), 결손 관측(M6), 정리 보류(M7), 전환 시험 타이밍(N9)이 중간으로 남음 |
| R5 · 시크릿·공급자·로그·복구 | 시크릿 전달, 공급자·DNS·TLS, 에지, 로그, 백업과 S-2b 체크포인트·복원 리허설. 후속 묶음에서 Docker 런타임 시크릿 전달(E2E-10). 공급자는 합성 계약 시험까지 했다. 복구 DB 검증 · S-2b 검증 · 공급자 하네스 | `postgres-backup`·`product-docker` | 조건부 합격. 단절 중 시크릿 전달(N3)과 수백 개 시크릿의 신선도 창(N4)이 중간으로 남음. 실계정 셀은 [미실행 항목](#미실행-항목) |
| R6 · CLI·MCP·E2E·강화 | 출시 CLI와 로컬 stdio MCP, 제품 E2E, 웹훅 수신, 권고 원장 v0.1 343셀, 에이전트 업그레이드 여정, RC 역할 여정 잡. E2E 인수 기록 · 권고 원장 · [업그레이드 셀 판정](rulings/agent-upgrade-keyless-cell.md) · [역할 여정 기록](https://github.com/yakisoba0728/codename/blob/62f6d404e29d90441cbea474f18dfe874d6afec8/test/e2e/ROLE-JOURNEYS.md) | `product-cp-e2e`·`product-runtime-e2e`·`product-runtime-e2e-deploy`·`product-runtime-advisories`·`ir6-agentupgrade`·`sec` | 조건부 합격. RC 원장 343/343, 역할 여정 필수 9개와 E2E-25 통과. E2E-04·15·29 미충족, E2E-24는 사용자 자원 대기 |

## 사용자 결정 22건

시한과 대안은 [결정 로그 §1](00-decisions.md#1-사용자-확인-필요-요약-아침-10분용)을 따른다. 「확인 대기」 행은 현재 설계안(임시결정)을 요약한다. 설계와 구현은 이 임시결정을 기준으로 진행했다. #18의 공개 승인 이후 실행 상태는 진행 기록을 우선한다.

| # | 결정 | 현재 기준 | 상태 |
|---|---|---|---|
| 1 | 제품명 | 코드명 Codename. Nodtug을 우선 정밀 조사 | 사용자 보류(2026-12-07) · 첫 공개 태그·공개 서명 전 필요. D-045 신원 치환도 함께 보류 |
| 2 | 라이선스 | Apache-2.0 + DCO 단일 | 확인 대기 |
| 3 | 공개 순서·알파 구성 | W33 비공개 프리뷰, W59 API·CLI·MCP 공개 알파, W83 베타(P50) | 출시 순서 확인 대기. 저장소 공개는 #18 |
| 4 | Swarm 시점 | v0.6 프리뷰, 1.0 GA | 확인 대기 |
| 5 | 주당 투입 | 주 4인-일 가정 | 확인 대기 |
| 6 | 첫 수익·가격 | 셀프호스팅 진단·지원 계약부터, 관리형 가격은 가설 | 확인 대기 |
| 7 | 무료/유료 경계 | 셀프호스팅 기능·서버 수 무료, 지원·관리형을 유료화 | 확인 대기 |
| 8 | 비밀 전달 기본값 | 사용자 시크릿 `compat`, 플랫폼 생성 비밀 `file` | 확인 대기 |
| 9 | 만료 인증서 복귀 | 운영자 승인 기본, 자동 유예 기본 0일 | 확인 대기 |
| 10 | 외부 보안 감사 | 1.0 출시 조건, 확보 경로와 유료 예산 별도 | 확인 대기 |
| 11 | 공식 템플릿 수 | 베타 3~5개, 1.0까지 최대 10개 | 확인 대기 |
| 12 | 텔레메트리 | 사용통계·진단 각각 opt-in, 식별자 없는 업데이트 확인 기본 켬 | 확인 대기 |
| 13 | LTS | 1.0 뒤 수요에 따라 결정. 이전에는 N·N-1 마이너 보안 패치 | 확인 대기 |
| 14 | 관리 화면 노출 | localhost·사설망·tailnet 기본, 공개 모드는 명시 선택과 MFA | 확인 대기 |
| 15 | AI/MCP 쓰기 | 모든 환경 보호 기본, 보호 환경의 변경도 사람 승인 | 확인 대기 |
| 16 | 판매·청구 주체 | 사용자 사업자의 직접 B2B 청구 | 확인 대기 |
| 17 | 관리형 Cloud 운영 | 미납·반환·삭제, Free 한도와 과금·채용 가설 | 확인 대기 |
| 18 | 구현 저장소 공개 | 현 이력과 문서 공개, GitHub-hosted로 전환 | 공개 완료 · 2026-12-08 기록의 `main`은 `7803db10`, 현재 `main`은 [맨 위](#codename-최종-상태-문서) 참조. 출시 아티팩트는 로컬 후보 서명(2026-12-04 사용자 결정). 공개 출시 서명은 #1 보류로 대기. 하드웨어 키는 사용자 보유 YubiKey 2개, root 정족수 1, 하나는 예비로 확정(2026-12-07 사용자 결정, 추가 구매 없음) |
| 19 | 실계정 공급자 시험 | Cloudflare 시험 계정·존과 Tailscale 시험 tailnet | 알파 전까지 보류(2026-12-07 사용자 결정). 실계정 셀은 사용자 자원 대기 · 미실행. 공급자 계약 시험 통과 |
| 20 | 복구·신원 교체 뒤 기준 | 현재 신원의 서명 증거를 사람이 MFA로 채택 | 확정. S-3 채택 구현, `62f6d404` 제품 전환 시험(`product-k3s-transition`) 통과. 이 시험은 앞선 후보에서 타이밍 때문에 간헐 실패했다(후속 N9) |
| 21 | 제3 네임스페이스 RBAC | `namespaces` list·watch, 네임스페이스별 SSRR, 불완전 시 조회 전용 | 확정. K-5 구현, `62f6d404` 제품 k3s(`product-k3s`) 통과 |
| 22 | 빌드 실패 전용 오류 코드 | `E-BUILD-001`(빌드 실패, `user_build`)·`E-BUILD-002`(빌드 하나의 상한 초과, `resource`)를 첫 알파 출시 전에 더함. 작업 상태로만 전달하고 CLI 종료 1 | 확정. 정본·구현 반영 완료(`62f6d404`) |

## 공개 서명 전 필요한 결정

첫 공개 태그와 공개 출시 서명 전에 사용자가 아래 두 가지를 정해야 한다. 2026-12-07에 사용자가 둘 다 **보류**했다. 그래서 첫 공개 태그와 공개 출시 서명도 기다린다. 공개한 뒤 이름을 바꾸면 서명 신원·모듈 경로·이미지 경로를 이관해야 한다. 신원이 바뀌면 설치마다 `upgrade.json`도 고쳐야 한다. 그래서 공개 전에 한 번에 바꾼다.

1. **제품명(결정 #1, D-001) · 사용자 보류(2026-12-07).** Nodtug 정밀 조사 결과로 최종명을 확정한다. 확정하면 같은 날 도메인·GitHub 조직·패키지 이름을 확보하고, 코드명 치환표대로 한 번에 바꾼다. [D-001](00-decisions.md#d-001-제품명과-임시-코드명)
2. **신원 교체(D-045) · #1과 함께 보류(2026-12-07).** 아래 두 값의 조직·저장소는 D-001 임시값이다. 보류 동안 임시값을 그대로 쓴다. 첫 공개 태그 전에 치환표로 한 번만 바꾼다. 브랜치 `refs/heads/main`과 발급자는 바꾸지 않는다. [D-045](00-decisions.md#d-045-구현-착수-방식) · [D-058](00-decisions.md#d-058-업그레이드-실행-주체와-릴리스-서명-키)
   - Go 모듈 경로: `github.com/codename-dev/codename`
   - 출시 서명 신원: `https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main`

공개 서명에는 자원도 필요하다. 하드웨어 보안 키(D-058 8항)는 2026-12-07 사용자 결정으로 확정했다. 사용자가 보유한 YubiKey 2개를 쓰고 추가 구매는 없다. root 정족수는 1이라 키 하나로 서명하고, 나머지 하나는 예비로 다른 장소에 둔다. 키 하나가 침해되면 서명 공지와 수동 재설치로 회복한다. 구현은 [구현 요청](rulings/d058-root-quorum.md)에 따라 정족수 1을 받도록 고쳤다. `main` `fb4af0e8`에 반영했다(CI 통과). 또 보호 브랜치 릴리스 워크플로가 필요하다. 그 전까지 출시 아티팩트는 로컬 후보 서명만 한다.

## 미실행 항목

아래 두 항목은 필요한 사용자 자원이 없어 실행하지 않았다. 사용자가 2026-12-07에 **알파 전까지 보류**로 정했다. 다른 항목의 검증은 막지 않는다. RC 판정 기준(원장 ready=True, 역할 필수 9개 통과, 실패는 E2E-24의 사용자 자원 공백뿐)은 바뀌지 않는다. 시험 계정·존·tailnet의 준비와 비용 승인은 사용자 결정 #19다. [06 §6](06-quality-release.md#6-종단-간장애-주입부하-검증) · 실계정 하네스

| 항목 | 상태 | 필요한 자원 | 확인할 것 |
|---|---|---|---|
| E2E-24 실계정 | **사용자 자원 대기 · 미실행** · 알파 전까지 보류(2026-12-07 사용자 결정) | 시험 전용 Cloudflare 계정과 위임 DNS 존, Tailscale 시험 tailnet, 플랜·도메인 비용 승인 | 공인 IP 없는 CP·서버 가입, Git push(폴링) 배포, 터널 앱 공개. 최소 권한, 노드별 터널, 삭제 후 잔류 0 |
| 공개 HTTPS | **사용자 자원 대기 · 미실행** · 알파 전까지 보류(2026-12-07 사용자 결정) | 위와 같은 실계정 존, 공인 DNS·TLS | 공개 도메인과 공인 인증서로 외부 망에서 접속. 발급·갱신과 공급자 회수 |

## 알려진 제약

v0.1 범위에서 정본이 정한 제약이다. 결함이 아니다. 풀려면 각 항목에 적은 조건을 갖춰야 한다.

- **Ingress는 v0.1에서 조회 전용이다.** K 공개 경로는 클러스터 검증을 통과한 기존 k3s의 Gateway 무상태 배치다. Ingress 프로필은 시험용 실험 구성에서만 켜진다. 켜도 첫 효과 단계가 쓰기 전에 `E-RUN-002`로 거부된다. Ingress를 열려면 전환 확인, N-17 선택자 복원, `ingress_controller` 증명, Ingress 라우트 발급을 Gateway 수준으로 갖춰야 한다. 별도 승인 모델과 함께 v0.3 공개 전에 정한다(D-064). [판정 보충 3](rulings/k-gateway-route.md#보충-3-ingress의-전환-확인과-복원) · [12 §3.1](12-impl-blueprint.md#31-모델과-런타임)
- **클러스터 검증 신선도.** 커넥터는 작업을 실행하는 동안 클러스터 검증 보고를 다음 주기로 미룬다. 긴 Apply 동안 서명 관측이 25초를 넘으면 `verifyCluster`는 배포 불가이고 K 라우트 계획은 `E-RUN-002`다. 작업이 끝나면 밀린 보고가 곧바로 나간다. 쓰기는 커넥터가 효과 단계마다 다시 검증한다. 25초와 증거의 10분 재검증·15분 만료(#21)는 그대로다. Apply 중 갱신은 이 거부가 운영을 실제로 막을 때 후속으로 정한다. [판정 보충 4](rulings/k-gateway-route.md#보충-4-클러스터-검증-신선도) · [D-029](00-decisions.md#d-029-kubernetes-정책-집행-책임-03-g-004-해결)
- **K 라우트 범위.** K 라우트의 그룹을 바꾸는 계획(D↔K, 다른 클러스터)은 `E-RUN-001`이다. 지우고 새로 만든다. 라우트가 가리키는 K 배치를 없애는 계획은 `409 E-RES-002`이고, 라우트를 먼저 지운다. DNS 기본은 수동이다. 관리 DNS는 Gateway 주소 근거(`RouteAddressEvidence`)를 쓴다. [R-KR2](rulings/k-gateway-route.md#r-kr2-cp-계획) · [R-KR9](rulings/k-gateway-route.md#r-kr9-배치-제거와-그룹-변경)
- **K 증거 범위.** 커넥터 증거로 확인하는 것은 PSA 라벨과 cert-manager 설치까지다. 저장 암호화를 `disable`한 뒤에도 운영자 증명이 최대 30일 남을 수 있다. [런타임 경계](02-architecture.md#64-k3s와-swarm의-운영-경계)
- **Docker 복제 배치.** 복제본 슬롯은 서로 다른 노드에 놓는다. 노드를 잃으면 에지가 그 슬롯을 빼고 결손(목표 대비 서빙 수)을 표시한다. 살아 있는 노드에 슬롯을 다시 채우지 않는다(D-012). 복제 배치에 터널 하나나 같은 포트의 라우트 둘을 붙이는 계획은 승인 전에 `E-REQ-006`으로 거부한다. 복제 배치의 재시작·증설·터널 지원은 후속 구현이다. [수동 재배치 판정](rulings/e2e05-manual-relocation.md)
- **장애 뒤 수동 재배치는 v0.8부터다.** 운영자 재배치는 F-PLC-008(v0.8)과 함께 연다. v0.8 전에 서버를 영구히 잃으면 앱은 결손 상태로 계속 서비스하고(D-012 7항 fail-static), 운영자는 원래 서버를 복구한다. 알파에서도 이 현행 기준을 유지한다. **확정(2026-12-07 사용자 결정)**. [판정 3](rulings/e2e05-manual-relocation.md#판정-3-알파의-영구-손실)
- **배타 서비스의 실패 후보 정리.** `singleton`·`stateful`·고정 포트·단일 쓰기 볼륨 서비스는 `Prepare`에서 이전 컨테이너를 멈춘다. `Verify`가 실패하면 후보는 정리하지만 이전 컨테이너는 다시 시작하지 않는다. 다시 시작할지는 열린 질의 Q-1이다. [열린 질의](rulings/e2e09-failed-candidate-retire.md#열린-질의)
- **외부 PostgreSQL.** 단일 writer와 확인 커밋을 보전하는 전환, 백업용 역할 준비가 필요하다. [복구·재신뢰](02-architecture.md#9-백업복원과-재신뢰)
- **MCP와 AI 쓰기.** v0.1의 MCP는 로컬 stdio다. 원격 MCP(OAuth)는 v0.7이다. 모든 환경은 보호 상태로 만들어지고, 보호 환경의 AI `change`는 사람 승인 뒤 실행한다(#15). [MCP](../mcp.md) · [D-063](00-decisions.md#d-063-절삭과-출시-게이트)
- **후속 제품 단계.** Swarm(v0.6 프리뷰), 웹 UI(v0.2·v0.3), 자동 HA는 각 후속 단계에서 판정한다.
- **에이전트 업그레이드의 공개 서명 여정.** 로컬 후보의 여정은 일회용 실험 앵커로 관측한다. 공개 good trusted root와 D-058 출시 신원으로 같은 여정을 다시 하는 일은 **공개 서명 대기 · 미실행**이다. 이 여정은 첫 공개 서명 배포를 막지만, 로컬 후보 판정은 막지 않는다. [판정](rulings/agent-upgrade-keyless-cell.md)

## 남은 위험과 다음 할 일

1. **v0.1 RC 시나리오 미충족 E2E-04·15·29(잡 녹색 ≠ RC 수용).** `ir6-e2e-roles`는 세 여정을 증거 수집 대상으로만 돌리고 잡 판정에서 뺀다. 06 §6.1은 세 시나리오의 첫 RC를 v0.1로 둔다. 그래서 잡이 녹색이어도 세 시나리오는 v0.1 RC 시나리오로 충족하지 않았고, 시나리오 통과로 세지 않는다(후속 재검증 2차 N1, 오케스트레이터 판정). [역할 여정 기록](https://github.com/yakisoba0728/codename/blob/62f6d404e29d90441cbea474f18dfe874d6afec8/test/e2e/ROLE-JOURNEYS.md)
   - E2E-04: 제품 여정에 Docker ACME와 k3s cert-manager 실제 발급이 연결되지 않았다. 사전 발행한 랩 TLS로 제품 HTTPS·WebSocket은 관측했다. RC 47750364713에서 `skipped`다. 브랜치 `feat/e2e04-issuance` `0f50f847`이 두 발급을 여정에 연결했다. 제품 쪽 `serving_certificate` 만료 보고와 함께 `main` `7803db10`에 들어갔다. 원격 RC를 다시 돌리기 전이라 RC 수용 증거는 아직 없다. 발급 단언의 형태와 제품 쪽 만료 기록은 [E2E-04 판정](rulings/e2e04-issuance.md)에서 정했다.
   - E2E-15: 실제 앱 로그 스풀·상한과 중단된 작업의 임대 회수를 묶는 단언이 연결되지 않았다. RC 47750364713의 `409 E-PLAN-003`은 경합 계획이 아니라 취소 계획의 적용에서 났고, 계획 뒤 worker의 첫 단계 임대로 결속 대상이 바뀐 하네스 경합이다(N10, 계약대로의 거부). 남은 두 전제는 판정했다([E2E-15 판정](rulings/e2e15-cancel-logs.md)): v0.1에 Docker 워크로드 stdout·stderr 수집이 필요하고(제품 구현 필요), 임대 뒤 취소의 기대 경로는 `Held(result-unknown)` → 재연결 → `resolve-held` 건너뛰기 → `Cancelled` → 새 배포다. `main` `7803db10`에 `resolve-held` 계획의 ETag 반환과 보류 경로 구동이 들어갔다. Docker 워크로드 로그 수집은 아직 `main` 밖이고, 여정은 통과하지 않았다.
   - E2E-29: 실제 1 GiB VM과 외부 관측기에서 같은 단언을 하는 드라이버가 연결되지 않았다. 제품 쪽 거부(`evaluation` 설치의 Git 빌드 접수 전 `E-RUN-002`)는 들어갔다. RC 47750364713에서 `skipped`다. VM 안에 둘 구성, 하네스 위치, RC 수용 형태(로컬 KVM 실행 기록)는 [E2E-29 판정](rulings/e2e29-vm.md)에서 정했다. `main` `7803db10`에 `deploy/roles` 절차의 VM 설치 드라이버와 VM 밖 관측기가 들어갔다. VM 안 하네스로 돌린 실행은 무효로 기록했다. RC 수용 기록은 아직 없다.
   - 참조 VM·미조립 8개(E2E-01·13·16~20·22)는 기존 원장·제품 시험·VM 보고서에 매핑만 했고, 시나리오 단위 통과 증거가 없다.
   - 다음 할 일: 세 여정의 구현과 연결. 연결되면 필수 목록으로 옮긴다.
2. **R4 · 커넥터 세션 견고성(표준 구성에서 해소).** `508c2ec1`의 남는 위험 R4는 서명자 장애가 약 10초 이상 이어질 때 재접속 완화가 듣지 않는 문제였다(최종 수정분 재검증). 후속 묶음에서 기한을 맞추고 핸드셰이크의 일시 오류를 나눴다([후속 묶음](#508c2ec1-뒤-후속-묶음)). 후속 재검증 2차는 표준 구성(`server.json`, `gatewaySessions`)에서 일시 장애가 거부로 바뀌는 경로를 찾지 못했다. 남은 것은 후속 목록의 N5·N7·N8·N9다. `62f6d404`의 VM K 라우트 재실행은 하지 않았다.
3. **후속 목록(중간 이하, 비차단).** 출시 차단은 아니다. 다음 후속 묶음에서 다룬다. M은 후속 재검증 1차, N3~N6은 2차의 번호다. N7~N9는 진행 기록의 번호다.
   - M1. 실패 후보 정리의 잔여 인스턴스 회수(판정 R-3)와 K 후보의 같은 규칙(R-5)이 빠졌다. 전환 전 K 후보와 Docker 정리 잔여를 다음 작업에서 회수하는 경로가 없다. 판정은 둘 다 v0.1 필수, E2E-09 비차단으로 둔다. `main` `7803db10`에 보존 목록 원소(순번·작업·후보 표지)가 들어갔다. 잔여 회수 단계와 K(R-5)는 아직이다.
   - M5. `Verify` 실패 뒤 정리하는 동안 작업 API가 단계를 `Drain`으로 표시한다. 실패 단계와 실패 분류를 유지해야 한다(판정 R-6, D-012). → `main` `7803db10`에서 고쳤다.
   - M6. 결손 API가 새 관측이 없는 라우트와 이전 관측을 현재 서빙으로 셀 수 있다. 관측 기한이 없다. → `main` `7803db10`에서 고쳤다(세션 리스보다 오래된 에지 관측 제외).
   - M7. 작업 주체가 폐기되거나 정책 세대가 바뀌면 실패 후보 정리도 `principal-revoked`·`policy-changed`로 보류될 수 있다. → `main` `7803db10`에서 고쳤다(정리는 세션 리스의 정책 세대로 서명).
   - N3. 노드가 끊긴 채 시크릿 전달이 `pending`으로 만료되면 작업이 `Unknown`으로 정산되어 `Held`로 넘어간다. 판정을 마쳤다([N3 판정](rulings/n3-secret-delivery-held.md)): 새 세션이 검증되면 이전 세션의 전달은 효과 없음으로 확정하고 다음 전달 단계로 다시 보낸다. 구현이 남았다. R-3(Rejected 전달의 한 번 재발급)은 `main` `7803db10`에 들어갔다. R-1·R-2는 브랜치에서 진행 중이다.
   - N4. 허용 상한에 가까운 수백 개 런타임 시크릿은 신선도 창(29.5분) 안에 끝난다는 보장이 없고, 넘으면 수렴하지 않는다. → `main` `7803db10`에서 고쳤다.
   - N5. 환경 변수(`CODENAME_GATEWAY_SIGNER_SOCKET`)로 구성한 역할 분리 게이트웨이는 핸드셰이크의 IPC 실패를 `Denied`로 바꾼다(기존 결함). → `main` `7803db10`에서 고쳤다.
   - N6. 노드의 시크릿 봉투 보관 상한(1,000개)이 30분 보관 때문에 버려진 전달로 찰 수 있다(낮음). → `main` `7803db10`에서 고쳤다.
   - N7. `queueReport`의 Inbox 삽입 실패는 원인 로그와 이름 붙은 `reason` 없이 `unavailable`로 세션을 끝낸다. → `main` `7803db10`에서 고쳤다.
   - N8. `gatewayInbox.Insert`의 `ErrDenied`(설치 불일치)가 `unavailable`로 바뀐다(기존 결함). → `main` `7803db10`에서 고쳤다. 과대 프레임 거부도 함께 들어갔다.
   - N9. `product-k3s-transition`이 타이밍에 민감하다. apply가 `422 E-RUN-002`가 되는 간헐 실패가 있다(`afbcf8d6`에서 1/3 통과). 원인은 낡은 클러스터 검증이 아니다. S-3 채택 계획의 apply가 `signer` 전환 검토를 다시 돌릴 때 생긴다. 하트비트의 관측 순번 하한(K-3)은 `signer`에 바로 커밋되는데, 그 순번의 서명 관측은 gateway 수신함 → `worker`를 거쳐 늦게 저장된다. 그 사이에 apply가 오면 「하한 이상의 저장 관측 없음」으로 거부된다(`fix/k3s-transition-timing` `75c0adcd`). 하한은 그대로 두고, apply가 요청 한도 안에서 검토를 다시 요청하도록 판정했다([N9 판정](rulings/n9-transition-review.md)). `main` `7803db10`에는 시험 대기만 들어갔다. 제품 쪽 재검토(R-1~R-4)는 아직이다.
   - E2E-06: 「매니페스트 조회(GET)가 200으로 답하고 `problem`이 빠짐」은 판정을 마쳤다([E2E-06 판정](rulings/e2e06-manifest-problem.md)). 200을 돌려준 요청은 레지스트리가 아니라 작업 조회(`GET /api/v1/operations/{id}`)다. 200과 `problem` 없음은 정본대로다. 남은 구현은 `Verify` 준비 마감 실패에 근거가 있을 때 `failureClass`(`user_health`)를 남기는 일이다.
   - 복제 배치의 재시작·증설·터널 지원.
   - E2E-04·15·29 구현(위 1).
   - 이전 목록에서 남은 것: 정상 중지에도 게이트웨이 로그가 `code=permission_denied`로 찍히는 문제(낮음, 이번 로그 라벨 변경으로 닫혔는지 확인하지 않음), 처리 중 프레임이 종료 사유를 덮는 문제와 격리 조회 재시도가 인증서 만료 시각을 반영하지 않는 문제(이번 묶음에서 해소 여부를 따로 확인하지 않음), `ir4-supply`의 BuildKit 호스트 네트워크 정책 준비 시간 초과(진단만 추가, 원인 미관측), 시험 정리(시험 중복 제거, PostgreSQL 템플릿 확대).
   - 이번 묶음으로 닫은 이전 항목: lease·Confirm 등의 일시 오류 매핑, 단일 프레임 기한, 갱신 후보 재접속 간격, `EnrollmentPoll` 간헐 실패, CI RC 원장 완주, `test-postgres-smoke` 실패 진단 출력, cloudflared 토큰 경로, 빌더 이전 문서.
4. **사용자 결정(2026-12-07).** 대기하던 네 가지에 사용자가 답했다.
   - 제품 이름(결정 #1): **사용자 보류**. 첫 공개 태그·공개 출시 서명 전에 필요하다. D-045 신원 교체도 함께 보류하고, 그동안 임시값 `github.com/codename-dev/codename`을 쓴다. [공개 서명 전 필요한 결정](#공개-서명-전-필요한-결정)
   - 하드웨어 키(D-058 8항): **확정**. 사용자 보유 YubiKey 2개, root 정족수 1(키 하나로 서명), 하나는 예비, 추가 구매 없음. 키 하나가 침해되면 수동 재설치로 회복한다. 구현은 `main` `fb4af0e8`에 반영했다(CI 통과)([구현 요청](rulings/d058-root-quorum.md)).
   - E2E-24와 공개 HTTPS에 쓸 실계정·도메인(#19): **알파 전까지 보류**. [미실행 항목](#미실행-항목)의 두 항목은 **사용자 자원 대기 · 미실행**으로 남는다. RC 판정 기준은 그대로다.
   - 알파에서 서버를 영구히 잃었을 때의 재배치: **현행 유지로 확정**. 재배치는 v0.8(F-PLC-008)부터이고, 그 전에는 결손 상태로 계속 서비스하고 원래 서버를 복구한다. [E2E-05 판정 3](rulings/e2e05-manual-relocation.md#판정-3-알파의-영구-손실)
5. **나머지 사용자 결정.** #2~#17의 「확인 대기」 행은 각 시한 전에 확인을 받는다.

## 설계 판정 목록

구현 중 나온 정본 질의는 `review/rulings/`에서 판정했다. 판정은 기존 결정의 보강으로 00·02·03·12와 기계 판독 청사진에 반영했다. 같은 디렉터리의 `.diff` 파일 16개는 정본에 반영할 때 남긴 차이 기록이다.

| 판정 | 내용 |
|---|---|
| [일괄 판정 초안](rulings/batch-ruling-draft.md) · [독립 검토](rulings/batch-ruling-review-opus.md) | 설계 동결 A단계의 일괄 판정 A01~A42. 반영은 00 [B.13.10](00-decisions.md#b1310-일괄-설계-판정-a01a42와-초안-밖-x1x52026-12-04) |
| [C-2 준비](rulings/c2-prep.md) | 정본 후보 흡수와 청사진 한 번 갱신 |
| [C-3 DDL 동등성](rulings/c3-ddl-equivalence.md) | 승인된 이관 정의를 초기 DDL에 옮겨 새 설치와 승격 설치의 카탈로그를 같게 함 |
| [ImagePull 계약 초안](rulings/imagepull-contract-draft.md) · [확정 계약](rulings/imagepull-contract.md) | Docker 워크로드의 digest 고정 비공개 레지스트리 pull(B6) |
| [S-2 체크포인트 키](rulings/s2-checkpoint-key.md) | 온라인 폐기를 서명 체인에 남기는 체크포인트 서명 키의 경계(D-057 보강) |
| [S-3·K-5 요구사항](rulings/s3-k5-requirements.md) | 사용자 결정 #20 운영자 채택과 #21 제3 네임스페이스 증명의 구현 요구 |
| [청사진 후속 동기화](rulings/blueprint-followup-sync.md) | 청사진 v1 후속으로 바뀐 정본 파일 3개의 구현 핀 동기화 |
| [빌드 실패 오류 코드](rulings/build-error-codes.md) | 사용자 결정 #22의 `E-BUILD-001`·`E-BUILD-002` 구현 요청 |
| [AI 서명과 킬 스위치](rulings/ai-signing-kill-switch.md) | AI가 만든 계획의 서명·실행과 E2E-25 킬 스위치 대조군 |
| [웹훅 훅 ID 노출](rulings/webhook-hook-exposure.md) | 훅 ID는 소스 연결 UID이고 수신 경로는 읽기 전용 `webhookPath`로 알림 |
| [배포 직렬화](rulings/deploy-serialization.md) | 직렬화 범위는 Application. 진행 중 롤백 거부와 409 본문 |
| [보류 해제](rulings/held-resolution.md) | 보류 사유별 해제 경로 셋. 취소는 `Held`를 풀지 않음 |
| [권고 셀 집행 경계](rulings/advisory-runtime-cell-boundary.md) | 권고 원장의 셀 분류는 권고 고유 검사의 위치로 정함 |
| [에이전트 업그레이드 셀](rulings/agent-upgrade-keyless-cell.md) | 일회용 실험 앵커로 실제 설치 여정을 관측. 출시 신원 브랜치는 `refs/heads/main`(D-058 보강 V2) |
| [K Gateway 라우트](rulings/k-gateway-route.md) | 커넥터가 `ApplyRoute`를 받아 HTTPRoute를 발급. 보충 4건(호스트 검사, 확인 실패 복원, Ingress 제약, 검증 신선도) |
| [실패 후보 정리](rulings/e2e09-failed-candidate-retire.md) | 전환 전에 실패한 별개 후보는 같은 작업이 종결 전에 `RetireRevision`으로 걷음(E2E-09, D-012 해석). 배타 서비스의 이전 컨테이너 재시작은 열린 질의 |
| [수동 재배치 시점](rulings/e2e05-manual-relocation.md) | 장애 뒤 운영자 재배치는 F-PLC-008(v0.8)부터. v0.1 E2E-05는 제외·안정 응답·결손 표시·자동 보충 0·복귀 재편입까지. 알파의 영구 손실도 현행 유지(2026-12-07 사용자 확정) |
| [D-058 root 정족수](rulings/d058-root-quorum.md) | 사용자 결정(2026-12-07) 하드웨어 키 2개·root 정족수 1의 구현 요청. 클라이언트 정책 하한(root 키 2개 이상, 정족수 1 이상·키 수 미만), UP-F-09 시험 시나리오, 침해 때 수동 재설치 |
| [E2E-06 실패 작업 응답](rulings/e2e06-manifest-problem.md) | 200을 돌려준 요청은 작업 조회다(레지스트리 manifest 탐침은 정상). 실패한 작업의 조회는 200, `problem`은 안정 코드가 있을 때만 싣고 `Verify` 준비 마감 초과는 `problem` 없이 CLI 8. `failureClass`는 서명 보고가 미준비를 보이면 `user_health`, 근거가 없으면 미분류. 구현 요건 R-1~R-3 |
| [E2E-15 취소와 앱 로그](rulings/e2e15-cancel-logs.md) | v0.1 Docker 런타임 로그의 원천은 워크로드 stdout·stderr(F-OBS-001). 세션 구성의 고정 원천·로컬 소켓은 보조이고 E2E-15 증거가 아니다. 단절 중 임대한 작업의 취소는 정지 뒤 `Held(result-unknown)`, 재연결의 저널 머리 기록(미수락 입증) 뒤 `resolve-held` 건너뛰기로 `Cancelled`, 새 배포로 재개. 영수증이 재생되면 사람의 해제 없이 정산. 구현 요건 R-1~R-5 |
| [N3 시크릿 전달 보류](rulings/n3-secret-delivery-held.md) | 같은 단계 키의 새 attempt는 직전 Rejected 또는 적용된 재시도 해제일 때만(「효과 없음 확인」의 뜻). Rejected는 한 번 자동 재발급, 다시 Rejected면 `Failed`. 작업 노드로 가는 세션 결속 전달은 새 세션 검증으로 효과 없음을 확정해 다음 전달 단계로 재전달(사람의 해제 없음). 그 밖의 `DeliverSecret` 보류에는 재시도 해제. 구현 요건 R-1~R-6. 보충: 영수증 없는 세션 결속 전달은 미수락 입증으로 확정, 서명 세션 DDL 없음 |
| [E2E-04 인증서 발급·만료](rulings/e2e04-issuance.md) | K Issuer·Certificate는 운영자 몫. 여정 중 cert-manager가 발급한 인증서가 Secret·승인된 CertificateRequest·제품 라우트 응답 leaf와 같으면 「K cert-manager 실제 발급」 충족. v0.1은 `certificateExpiresAt`을 채우고, 원천은 라우트 탐침이 검증한 leaf(`ResourceObservation.serving_certificate` 30, 와이어 선택 필드 추가). 구현 요건 R-1~R-5 |
| [실패 후보 정리 후속](rulings/failed-candidate-followups.md) | 정리·잔여 회수는 서명 때 세션 리스의 정책 세대로 결속하고 `policy-changed`로 보류하지 않음. Docker 결손 표시는 30초 안의 에지 관측만 사용. 잔여 회수는 `Prepare`로 해석하는 별도 물리 단계 띠, 보존 목록 원소에 재시작 순번·만든 작업. Docker 미준비 보고를 받아 저장하고 `user_health` 근거로 사용. 구현 요건 R-1~R-7 |
| [E2E-29 1 GiB VM](rulings/e2e29-vm.md) | VM 안에는 `evaluation` 단일 호스트 설치(CP 네 역할·번들 PostgreSQL·워크로드·에지 에이전트·Docker Engine·앱)만 둠. 시험 프로세스·관측기·랩 레지스트리는 VM 밖, DinD 노드 불가. v0.1 RC 수용은 같은 서명 후보의 로컬 KVM 재실행 기록, CI는 VM 없는 거부 단언. 구현 요건 R-1~R-6. 보충: 공급 접수·에지 중계 소켓, OCI 신뢰 키 파일 경로, `worker` 릴리스 롤아웃은 출하 기본값 |
| [N9 채택 적용의 관측 저장 대기](rulings/n9-transition-review.md) | `product-k3s-transition` 간헐 `422 E-RUN-002`의 원인은 K-3 하한(하트비트로 `signer`에 바로 커밋)과 서명 관측 저장(수신함 → `worker`) 사이 구간이다. 하한 미달의 닫힌 실패는 정본 그대로, 저장 지연만으로 서명된 적용이 거부되는 것은 가용성 결함. `api`가 그 조건 하나만 실패할 때 요청 한도(15초) 안에서 검토를 다시 요청하고, 끝까지 없으면 계획·일회 MFA를 소비하지 않는 `retryable: true`로 답함. 구현 요구 R-1~R-3. 새 결정·OpenAPI·DDL 변경 없음 |
| [후속 잔여 묶음 wave3](rulings/wave3-residuals.md) | 다섯 가지를 정함. ① 코드 없는 `Failed`는 CLI에서 「코드 없음」과 종결 작업 문서로 보이고 종료 8이다. ② 수신함 256 KiB 초과는 거부 종료(`inbox-frame-too-large`)이고, 노드 보고는 만들 때 256 KiB 안이다. DB 역할 불일치는 기동 점검으로 막는다. ③ 미분류 dispatch 오류는 고정 라벨로 남기고, 취소 뒤 서명 거부는 `E-WORK-003`이다. ④ 정리 재발행은 미수락 입증 뒤이고, 잔여 인스턴스는 조건 `RetainedInstances`(OpenAPI 변경 없음)로 보인다. ⑤ hello 저널 스키마는 협상 값이고, 로그 소켓은 경로를 설정했을 때만 켜진다 |
| [웹 UI v0.2 1차](rulings/web-ui-v02.md) | 웹 세션은 `__Host-` `HttpOnly` 쿠키와 CSRF·Origin이다(메모리 Bearer는 개발 전용). `api`가 관리 출처에서 내장 번들을 nonce CSP·`frame-ancestors 'none'`으로 제공한다. SC-11 첫 관리자는 설치 호스트 전용이고, NDJSON은 쿠키와 Fetch Metadata로 지키며 티켓이 없다. 생성기 전용 npm 예외 2건은 허용한다. main 승격 조건은 OpenAPI·청사진 동기화, 웹 CI 잡, SEC-REQ-012·028 브라우저 시험이다 |
| [v0.4 PR 프리뷰](rulings/pr-previews-v04.md) | 정본이 열어 둔 것만 정함. 웹훅은 신호이고 공급자에서 다시 읽은 PR 상태로 전이하며 순서는 읽기 전에 받은 PR별 조회 펜스다. 같은 저장소·승인 브랜치 대상만 받는다. PR마다 후보 세대를 두고, 배포는 (세대, head)가 현재와 같을 때만, 정리는 자기 세대 이하 자원만 지운다. TTL 기준·기본값, 만료 뒤 재개, 호스트 길이 초과, 접근 세대는 사용자 확인 필요 |

## 산출물과 결정 기준

| 문서 | 찾을 내용 |
|---|---|
| [00 결정 로그](00-decisions.md) | §1 사용자 확인, §2 결정 색인, 부록 B의 QA 판정과 보강 |
| [01 PRD](01-prd.md) | 기능 ID, 범위와 수용 조건 |
| [02 아키텍처](02-architecture.md) | 구성 요소·신뢰 경계와 부록 A 등록부 |
| [03 보안](03-security.md) | 위협 모델, SEC-REQ, 복구·권한 경계 |
| [04 사업](04-business.md) | 과금·지원·관리형 서비스 조건 |
| [05 UX](05-ux.md) | CLI·MCP·API 사용자 흐름과 오류 표시 |
| [06 품질·릴리스](06-quality-release.md) | 게이트, 적합성·RC 시험, 출시 판정 |
| [07 이전·템플릿](07-migration-templates.md) | 이전 범위와 공식 템플릿 |
| [08 네이밍](08-naming.md) | 공개·내부 이름 사용 관례 |
| [09 MVP 계획](09-mvp-plan.md) | 단계·일정·회차와 선행 조건 |
| [10 출시·커뮤니티](10-launch-community.md) | 프리뷰와 공개 운영 계획 |
| [11 위험·법무](11-risk-legal.md) | 위험 원장, 상표·라이선스 검토 |
| [12 구현 청사진](12-impl-blueprint.md) | 패키지 경계, 역할·오류·서명 계약, 회차별 구현·시험 |
| [blueprint](blueprint) | [OpenAPI](blueprint/openapi.yaml), [Agent v1 proto](blueprint/proto/codename/agent/v1), [DB 원본](blueprint/schema), [검증기·벡터](blueprint/verification) |
| backend · handoff · review | 구현·운영 문서(구현 기준은 공개 `main`), SHA별 시험 증거, 독립 판정 |

계약을 확인할 때는 00 §2에서 결정 번호를 찾고, 본문의 최신 개정·보강과 B.13.10의 구현 전달을 읽는다. 구현 중의 판정은 [설계 판정 목록](#설계-판정-목록)에 있다. 변경은 기존 결정에 보강으로 기록하고 02·03·12와 기계 판독 청사진을 함께 맞춘다. 동결 당시의 해시는 별도 보존한다. 마지막 동결 QA는 차단·높음·중간 0건이었으며 낮음 6건을 후속으로 넘겼다. 동결 해시 · QA9 판정

## 운영 시작 절차

1. 참조 Linux 환경에서 고정 도구·이미지와 PostgreSQL 18을 준비한다. `backend/`에서 `make ci-preflight`로 개발·검증 환경을 점검한다. 외부 DB 설치는 배치 문서의 역할 준비 조건을 먼저 확인한다. CI 실행 안내 · [역할별 배치](../../deploy/roles/README.md)
2. 설치 호스트의 로컬 root에서 `codename-server install database`로 역할·로그인·이관을 준비한다. 저장 키 초기화와 DB 부트스트랩의 두 `codename-server init` 경로를 따르고 설정 토큰과 키트를 보호한다. 각 상시 CP 역할을 전용 비root 계정으로 시작하고 로컬 초기 설정 경로에서 첫 관리자와 MFA를 등록한다. [설치 절차](../../deploy/roles/README.md#설치-db-초기화와-설정-토큰) · [systemd](../../deploy/systemd/README.md)
3. CLI 컨텍스트로 로그인하고 대상·배치 그룹을 만든다. 짧은 등록 토큰을 발급해 표준 입력으로 노드를 등록하고 지문 확인과 MFA 승인 뒤 운영 연결을 확인한다. k3s는 커넥터 설치 후 `cluster verify`를 통과한 환경에서 배포한다. [CLI](../cli.md) · [커넥터 차트](../../deploy/helm/kubernetes/README.md)
4. 승인한 OCI digest 배포를 계획·적용하고 실제 서비스 상태를 확인한다. MCP는 `codename mcp serve`를 로컬 stdio로 연결한다. 표준 백업에는 DB 백업과 다른 자격·위치의 체크포인트를 설정하고, 격리된 호스트에서 복원 리허설을 한다. 리허설에서는 백업 뒤의 온라인 폐기가 체크포인트로 다시 적용되는지(S-2b) 확인한다. [MCP](../mcp.md) · [백업·복원](12-impl-blueprint.md#83-백업복원로컬-업그레이드)

이 문서의 검증 결과는 최종 후보 `62f6d404` 기준이고, 원격 RC 47750364713의 결과까지 반영했다. 공개 `main`은 그 뒤 `fb4af0e8`(D-058 root 정족수 구현)과 `7803db10`(후속 묶음 2)을 거쳤다. 둘 다 당시 CI를 통과했고, 원격 RC는 다시 돌리지 않았다. 2026-12-14의 `main`과 CI 구성은 [맨 위 현재 상태](#codename-최종-상태-문서)를 따른다. 미완 항목은 통과 증거가 있을 때만 닫는다.
