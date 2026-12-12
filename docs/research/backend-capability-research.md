# 셀프호스팅 배포 플랫폼의 백엔드 기능과 구현 우선순위

**조사일 2026-12-13(KST) · 코드 기준 `f3aa6166a897e181e0c887670c86d56f80019655`**

이 글의 구현 상태와 줄 번호는 위 기준 커밋에 고정되어 있다. 조사 뒤 추가한 설치 명령, 워커 큐, 로그와 백업 예약은 [백엔드 통합판 운영 준비](backend-integration.md)를 참고한다.

**장기 빌드 중에도 다른 앱의 배포와 복구가 진행되는지 먼저 검증한다.** 다음으로 단일 Docker 호스트의 첫 배포와 앱 데이터 복원을 완성하고, 릴리스 명령·Compose·리뷰 배포 순으로 확장하는 것을 권한다. 새 Git 공급자나 자동 확장을 추가하면 한꺼번에 처리할 작업과 장애 유형이 늘어난다. 따라서 먼저 큐 대기와 복구 동작을 측정해야 한다.

우선순위는 첫 배포의 준비 비용, 실패가 데이터·트래픽에 미치는 영향, 후속 기능이 재사용할 범위로 정했다. 사용량과 시장점유율은 평가하지 않았다.

[제품 비교](#1-공식-문서에서-확인한-운영-동작) · [현재 코드와 병렬 작업](#2-기준-커밋에서-확인한-범위) · [확장 제약](#3-확장할-때-먼저-걸리는-제약) · [구현 후보](#4-구현-후보와-완료-기준) · [후속 확장](#5-후속-확장을-여는-조건) · [검증 목록](#6-구현을-마쳤다고-판단할-증거)

| 순서 | 사용자가 확인할 결과 | 근거와 선행 조건 |
|---|---|---|
| 선행 | 긴 빌드 중에도 다른 앱의 배포·취소가 진행된다. 실패한 릴리스를 어디까지 되돌릴지 알 수 있다. | [워커와 큐](#3-확장할-때-먼저-걸리는-제약), [롤백과 복구 증거](#41-현재-릴리스의-복구-가능성부터-표시한다) |
| 1차 | 단일 호스트에서 별도 레지스트리 없이 Git 앱을 띄우고, PostgreSQL과 파일을 새 대상으로 복원해 확인한다. | [현재 Git 결속 조건](../../internal/cp/rest/spec_git_binding.go#L51), [설치 단위 백업 정책](../../internal/adapters/postgres/backup_plans.go#L216). D-065와 P-12·13의 v0.2 목표 |
| 2차 | 전환 전 마이그레이션 결과를 확인하고, 이미지 기반 Compose 묶음을 한 호스트에서 실행한다. | [릴리스 명령 예약 계약](../../api/openapi/openapi.yaml#L10115), [선언 검증](../../internal/cp/rest/specs.go#L102). P-16·11의 v0.3 목표 |
| 3차 | 같은 저장소 PR을 독립 주소에서 검토하고, 종료 시 회수한다. CI에서 동일한 배포를 추적한다. | [수신 이벤트 제한](../../internal/cp/rest/webhook.go#L60), [기존 CI 경로](../../deploy/systemd/README.md#L59). P-14·15의 v0.4, F-API-008의 v0.5 목표 |
| 병행 검증 | 무상태 Docker 복제본을 줄이고 노드 교체·업그레이드를 중단·재개할 수 있다. | [실행 중 스케일 제한](../../internal/adapters/postgres/live_scale.go#L52), [호스트 업데이트](../../internal/cp/local/upgrade/upgrade.go). 축소 일정은 추가 제안 |

**조사 범위**　공급자 공식 문서 80개를 직접 열람했다. 네 플랫폼 문서 77개와 GitHub의 API·웹훅 문서 3개다. Railway는 관리형 서비스 관점에서 비교했다. 설치판·요금제·버전별 실기 검증과 배포·성능 시험은 수행하지 않았다. 내부 자료는 2026-12-13에 위 커밋과 대조했다. 구현·테스트 코드의 존재, 과거 시험 결과, 이번 제안을 구별했다.

[저장소가 지정한 설계 정본](../../README.md)은 저장소 밖의 `final/`에 있다. 아래 D 번호는 `00-decisions.md`, P 및 F 번호는 `01-prd.md` §2.1·§6·§8, E2E 번호는 `06-quality-release.md` §6.1을 가리킨다. 버전은 `09-mvp-plan.md` §2·§4, 계약 변경 경로는 `12-impl-blueprint.md` §4~8과 대조했다. 버전 표기는 설계상 첫 제공 목표다. 제안한 변경은 별도 계약 검토가 필요하다.

## 1. 공식 문서에서 확인한 운영 동작

### 1.1 저장소에서 빌드와 리뷰 배포까지

| 제품 · 확인일 | 입력, 빌드, 저장소 | 변경 선택과 PR 수명 |
|---|---|---|
| Coolify · 2026-12-13 | [빌드 전략](https://coolify.io/docs/applications/builds/overview)은 Nixpacks·Railpack·정적 파일·Dockerfile·Compose를 구분한다. 기존 이미지로 빌드를 건너뛸 수 있고 별도 빌드 서버의 산출물은 레지스트리로 전달한다. | [GitHub App·GitLab 자동 배포](https://coolify.io/docs/applications/deployments/automatic-deployments)는 브랜치·경로를 보고 대기 중인 이전 웹훅 배포를 정리할 수 있다. 수동 배포에는 경로 필터가 적용되지 않는다. [PR별 컨테이너와 주소](https://coolify.io/docs/applications/deployments/preview-deployments)를 만들고 닫힘·병합 때 자체 생성한 네트워크·볼륨도 회수한다. |
| Dokploy · 2026-12-13 | [여섯 빌드 방식](https://docs.dokploy.com/docs/core/applications/build-type)에 Railpack·Dockerfile·Heroku·Paketo 등이 있다. [별도 빌드 서버](https://docs.dokploy.com/docs/core/remote-servers/build-server)는 애플리케이션용이며 Compose는 제외한다. [배포 큐](https://docs.dokploy.com/docs/core/deployments-queue)에서 대기 취소와 실행 중 빌드 중단을 구분한다. | [GitHub·GitLab·Bitbucket·Gitea 웹훅](https://docs.dokploy.com/docs/core/auto-deploy)과 [경로 패턴](https://docs.dokploy.com/docs/core/watch-paths)을 지원한다. [GitHub 리뷰 배포](https://docs.dokploy.com/docs/core/applications/preview-deployments)는 대상 브랜치·라벨·개수 제한을 적용하고 PR 종료 시 정리한다. |
| CapRover · 2026-12-13 | [소스 아카이브와 captain-definition 또는 기존 이미지](https://caprover.com/docs/deployments)를 받는다. [Git push 웹훅](https://caprover.com/docs/deployments/git)이 설정한 브랜치를 가져와 빌드한다. | [CI에서 미리 빌드한 이미지와 앱별 토큰을 사용하는 경로](https://caprover.com/docs/deployments/ci-cd)는 확인했다. 이 문서와 Git 배포 가이드에서 PR별 자동 생성·회수 계약은 확인하지 못했다. |
| Railway · 2026-12-13 | [GitHub·로컬 디렉터리·이미지](https://docs.railway.com/services.md)를 받으며 [Railpack 또는 저장소의 Dockerfile](https://docs.railway.com/builds.md)로 빌드한다. [GitHub Actions 완료를 기다리는 설정](https://docs.railway.com/deployments/github-autodeploys.md)이 있다. | [모노레포 경로](https://docs.railway.com/deployments/monorepo.md)와 [PR 환경](https://docs.railway.com/environments)을 연결한다. 선택적으로 변경 서비스와 참조 변수로 연결된 의존 서비스를 배포한다. 병합·닫힘 때 환경을 삭제한다. |

### 1.2 배포 성공과 롤백이 의미하는 것

| 제품 · 확인일 | 전환과 실패 처리 | 돌아가는 범위 |
|---|---|---|
| Coolify · 2026-12-13 | [롤링 업데이트](https://coolify.io/docs/applications/deployments/rolling-updates)는 설정된 헬스체크 실패 시 이전 컨테이너를 유지한다. 검사 미설정 시 기동을 준비 완료로 보며 Compose에는 같은 절차가 적용되지 않는다. | [롤백](https://coolify.io/docs/applications/deployments/rollbacks)은 남아 있는 이전 이미지에 현재 런타임 설정을 적용한다. DB 마이그레이션과 영속 데이터는 유지된다. |
| Dokploy · 2026-12-13 | [Swarm 자동 롤백](https://docs.dokploy.com/docs/core/applications/rollbacks)은 배포 중 헬스체크 실패를 기준으로 직전 버전에 복귀한다. | 같은 [롤백 가이드](https://docs.dokploy.com/docs/core/applications/rollbacks)는 배포별 이미지를 레지스트리에 저장해 선택한 버전으로 수동 복귀하는 경로도 설명한다. 변수와 DB의 동시 복원은 이 근거에서 확인되지 않는다. |
| CapRover · 2026-12-13 | [Swarm 업데이트](https://caprover.com/docs/scaling)는 일반적으로 무상태 앱에서 새 작업을 먼저 시작하고 마운트가 있는 앱에서는 기존 작업을 먼저 멈춘다. | [버전 이력에서 이미지 복귀](https://caprover.com/docs/deployments/builds-logs)를 선택해도 환경 변수·도메인·볼륨·DB 스키마는 과거 상태로 돌아가지 않는다. |
| Railway · 2026-12-13 | [빌드 후 배포 전 명령](https://docs.railway.com/deployments/pre-deploy-command.md)이 실패하면 자동 재시도 없이 배포가 멈춘다. [배포 헬스체크](https://docs.railway.com/deployments/healthchecks.md)는 2xx를 기다리며 전환 후 지속 감시는 별도다. | [성공 배포로의 롤백](https://docs.railway.com/deployments/deployment-actions)은 이미지와 사용자 변수를 함께 복원한다. 플랜별 보존 기간이 지난 배포는 대상에서 빠진다. |

**설계에 줄 영향**　릴리스 계획에 이미지, 적용할 변수·시크릿 버전, 유지되는 볼륨, 이미 실행한 데이터 변경을 구분해 표시한다. 이전 이미지가 남아 있어도 DB 호환성은 별도 판단이 필요하다. [현재 롤백 후보 선택](../../internal/adapters/postgres/rollback.go#L26)과 [데이터 복구 정책](../../internal/adapters/postgres/backup_plans.go#L216)을 함께 본 제안이다(2026-12-13).

### 1.3 서비스·네트워크·확장

| 제품 · 확인일 | 서비스와 설정 | 배치와 네트워크의 한계 |
|---|---|---|
| Coolify · 2026-12-13 | [Compose 서비스와 템플릿](https://coolify.io/docs/services/how-services-work), [빌드·실행·프리뷰 변수](https://coolify.io/docs/applications/configuration/environment-variables), [HTTP·HTTPS 도메인의 대상 컨테이너](https://coolify.io/docs/core/networking/domains)를 지정한다. | [여러 서버로 같은 이미지 배포](https://coolify.io/docs/core/infrastructure/scaling/multi-server-deployments)에는 각 서버의 레지스트리 접근이 필요하다. 서버 추가 후 트래픽을 분산할 계층도 구성해야 한다. |
| Dokploy · 2026-12-13 | [Compose와 Swarm Stack](https://docs.dokploy.com/docs/core/docker-compose)의 지원 키가 다르다. [서비스별 도메인](https://docs.dokploy.com/docs/core/docker-compose/domains), [공유·서비스 변수](https://docs.dokploy.com/docs/core/variables), [여러 DNS 공급자](https://docs.dokploy.com/docs/core/dns-providers)를 제공한다. | [기본 공유 오버레이와 개별 네트워크](https://docs.dokploy.com/docs/core/networks)를 구성한다. [Swarm의 분산 복제](https://docs.dokploy.com/docs/core/applications/high-availability)는 앱의 가용성을 높인다. 단일 노드 DB의 장애는 별도로 처리해야 한다. |
| CapRover · 2026-12-13 | [실험적 Compose 가져오기](https://caprover.com/docs/deployments/other/docker-compose)는 일부 키만 앱으로 변환하며 무시되는 키가 있다. [DB 템플릿·내부 서비스명과 포트](https://caprover.com/docs/data-persistence/deploy-databases), [사용자 도메인과 HTTPS](https://caprover.com/docs/domains)를 지원한다. | [복제 수](https://caprover.com/docs/scaling)는 Swarm 작업 수다. [로컬 볼륨·바인드 마운트](https://caprover.com/docs/data-persistence)를 쓰는 앱은 데이터가 있는 노드에 고정하며 이동 전 데이터 이관이 필요하다. |
| Railway · 2026-12-13 | [서비스 간 변수 참조](https://docs.railway.com/variables.md), [검토 후 변경 적용](https://docs.railway.com/deployments/staged-changes.md), [환경 내 사설 DNS와 리전 간 통신](https://docs.railway.com/networking/private-networking.md)을 제공한다. | [수동 복제 수와 여러 리전](https://docs.railway.com/deployments/scaling.md)을 지원한다. [일반 서비스 볼륨의 제약](https://docs.railway.com/volumes/reference.md)은 복제본과의 동시 사용을 제외한다. [관리형 PostgreSQL HA 전환](https://docs.railway.com/databases/postgresql.md)은 별도 절차다. |

### 1.4 무엇을 백업하고 어디에 복원하는가

| 제품 · 확인일 | 관리 상태 | 애플리케이션 데이터 |
|---|---|---|
| Coolify · 2026-12-13 | [인스턴스 백업](https://coolify.io/docs/core/backup-and-recovery/instance-backup)과 [인스턴스 복원](https://coolify.io/docs/core/backup-and-recovery/instance-restore)은 플랫폼 설정과 배포 이력을 다룬다. 앱·DB·볼륨의 내용은 제외한다. | [엔진별 덤프와 선택적 S3 전송](https://coolify.io/docs/databases/backups), [엔진별 복원 범위](https://coolify.io/docs/databases/restore)가 있다. [마운트의 파일 백업](https://coolify.io/docs/core/persistent-storage/storage-mounts/backups)은 쓰기가 계속되는 경우 일관성에 한계가 있다. |
| Dokploy · 2026-12-13 | [Dokploy 파일과 자체 DB의 S3 백업·복원](https://docs.dokploy.com/docs/core/backups)을 지원한다. [프로젝트 내보내기](https://docs.dokploy.com/docs/core/project-export-import)는 구성 이전용이며 DB·볼륨 내용과 백업 이력은 제외한다. | [PostgreSQL 등 예약 백업](https://docs.dokploy.com/docs/core/databases/backups)과 [S3에서 DB 복원](https://docs.dokploy.com/docs/core/databases/restore)을 제공한다. [볼륨 백업](https://docs.dokploy.com/docs/core/volume-backups)은 Docker named volume으로 한정한다. |
| CapRover · 2026-12-13 | [서버 백업](https://caprover.com/docs/server/backup)은 관리 데이터 디렉터리와 클러스터 메타데이터를 포함한다. 로컬 빌드 이미지는 기본적으로 빠지며 내장 레지스트리가 같은 디렉터리에 있는 경우는 예외다. | [지정한 마운트 경로의 데이터](https://caprover.com/docs/data-persistence)와 DB의 일관된 덤프는 운영자가 별도로 보존·검증해야 한다. |
| Railway · 2026-12-13 | [볼륨 복구](https://docs.railway.com/volumes/backups)는 사용자 서비스 대상이다. 관리형 플랫폼 자체의 재설치·복구 절차는 비교 범위에서 제외했다. | [수동·일·주·월 백업](https://docs.railway.com/volumes/backups)은 같은 프로젝트·환경에서 복원한다. [PostgreSQL 시점 복구](https://docs.railway.com/volumes/point-in-time-recovery.md)는 기본 백업과 WAL을 써서 별도 서비스를 만든다. 보관 공백이 있으면 가능한 복구 구간이 달라진다. |

### 1.5 관측·업그레이드·자동화

| 제품 · 확인일 | 관측과 알림 | 업데이트와 외부 자동화 |
|---|---|---|
| Coolify · 2026-12-13 | [Sentinel의 호스트별 수집·보존](https://coolify.io/docs/core/observability/monitoring/metrics)과 [배포·백업·서버 사건별 채널](https://coolify.io/docs/core/notifications/overview)이 있다. Compose와 원클릭 서비스에는 전용 자원 차트 제약이 있다. | [자체 호스팅 인스턴스 업데이트](https://coolify.io/docs/core/instance-management/update)는 관리 대상 앱·서버를 함께 갱신하지 않는다. [팀 권한 토큰](https://coolify.io/docs/api/overview)으로 [CI 배포 웹훅](https://coolify.io/docs/core/automation/deploy-webhooks)을 호출한다. |
| Dokploy · 2026-12-13 | [서버·컨테이너 수집 주기](https://docs.dokploy.com/docs/core/monitoring)를 조절하고 [Vector로 로그·메트릭을 외부 전송](https://docs.dokploy.com/docs/core/logs-and-metrics)한다. [배포 알림 채널](https://docs.dokploy.com/docs/core/overview)도 제공한다. | [수동 업그레이드](https://docs.dokploy.com/docs/core/manual-installation)에서 Traefik 갱신은 별도로 선택한다. [API 키 헤더](https://docs.dokploy.com/docs/api)로 프로젝트를 조회하고 [자동 배포](https://docs.dokploy.com/docs/core/auto-deploy)를 요청할 수 있다. |
| CapRover · 2026-12-13 | [NetData](https://caprover.com/docs/server/netdata)로 CPU·메모리·디스크·네트워크를 관찰하고 알림 목적지를 설정한다. | [업그레이드](https://caprover.com/docs/server/upgrade) 전에 호스트 Docker API와 목표 버전의 호환성을 비교한다. [CI/CD](https://caprover.com/docs/deployments/ci-cd)는 앱별 토큰으로 CLI·API에서 이미지를 배포한다. 전체 관리 기능의 공개 API 동등성은 미확인이다. |
| Railway · 2026-12-13 | [서비스 메트릭](https://docs.railway.com/observability/metrics.md)과 [프로젝트별 배포·알림 웹훅](https://docs.railway.com/observability/webhooks.md)을 제공한다. | [공개 GraphQL API](https://docs.railway.com/integrations/api)와 [기존 배포 재실행](https://docs.railway.com/integrations/api/manage-deployments.md)을 지원한다. [점검 시간대 자동 갱신](https://docs.railway.com/deployments/image-auto-updates.md)의 대상은 Docker 이미지 서비스다. |

## 2. 기준 커밋에서 확인한 범위

### 2.1 이미 있는 경로와 아직 열리지 않은 경로

[OpenAPI](../../api/openapi/openapi.yaml)의 `operationId` 집합을 [리스너별 노출 목록](../../internal/cp/rest/exposure.yaml)과 대조했다. 2026-12-13 기준 134개가 일치한다. 관리 130개, 로컬 Unix 소켓 3개, GitHub 웹훅 1개다. 이 수치는 등록된 작업 수다. 아래의 릴리스 명령처럼 스키마에 필드가 있어도 실행이 차단된 경우가 있다.

| 영역 · 확인일 | 코드로 확인한 경로 | 설계와의 차이 또는 유지할 제약 |
|---|---|---|
| Git · 2026-12-13 | [수신기](../../internal/cp/rest/webhook.go#L60)는 `ping`·`push`만 받는다. [ETag 폴링과 조회 순번](../../internal/cp/worker/supply/poll.go#L55), [관측 전이](../../db/schema/0001_init.sql#L1852), [진행 중인 앱의 보류·대체](../../internal/adapters/postgres/trigger_deferred.go)가 있다. | D-051·F-SRC-010은 브랜치 상태가 바뀔 때마다 전이 번호를 부여한다. A→B→A에서 마지막 A도 새 전이다. [연결 스키마](../../db/schema/0001_init.sql#L562)는 GitHub App과 승인 브랜치를 요구한다. GitLab·Gitea, 경로별 선택, PR 수명 처리는 별개다. |
| 빌드·OCI · 2026-12-13 | [Git·이미지와 Dockerfile 계약](../../api/openapi/openapi.yaml#L9772), [전용 BuildKit](../../deploy/systemd/README.md#L7), [외부 CI의 서명된 OCI 승인 산출물](../../deploy/systemd/README.md#L59), [아티팩트 제출 계획](../../internal/cp/rest/supply_plans.go#L113)이 있다. | [Git 계획](../../internal/cp/rest/spec_git_binding.go#L51)은 앱 수준의 `sourceRef`·`registryRef`와 push 자격 버전을 확인한다. `context`는 빌드 입력 경로다. 변경 경로 필터와 용도가 다르다. 로컬 전달은 D-065, Railpack은 F-BLD-002(Next)다. |
| 서비스·볼륨 · 2026-12-13 | [서비스](../../api/openapi/openapi.yaml#L9930)는 `web`·`worker`와 가용성 유형, 프로브, 자원, 변수, 마운트를 표현한다. [선언과 번들 매핑](../../internal/cp/rest/spec_plans.go#L166)에 앱·경로·볼륨 참조가 있다. [볼륨](../../api/openapi/openapi.yaml#L11297)은 서버 지정 `ReadWriteOnce`이며 [Docker 실행기](../../internal/adapters/docker/storage.go)는 로컬 소유권을 대조한다. | 선언을 가져오는 기능만으로 Compose 원본의 병합·의존 순서·부분 실패를 처리할 수 없다. 기존 볼륨과 애플리케이션 역시 관리형 PostgreSQL의 생성·덤프·새 대상 복원을 보장하지 않는다. D-020·025가 각각 요구하는 추가 단계다. |
| 릴리스 · 2026-12-13 | [리비전 확정](../../internal/adapters/postgres/supply_revision.go), [준비·검증·전환·드레인](../../internal/cp/bootstrap/product_rollout.go#L84), [마지막 정상 및 그 직전 후보 선택](../../internal/adapters/postgres/rollback.go#L26), [보호할 digest](../../internal/domain/releases/protection.go)가 있다. | [ReleaseCommandSpec](../../api/openapi/openapi.yaml#L10115), [민감 작업 분류](../../internal/domain/plans/deploy/review.go#L146), [실행 이력 테이블](../../db/schema/0001_init.sql#L2009)은 선반영됐다. [v0.1 선언 검사](../../internal/cp/rest/specs.go#L165)는 `release`를 422로 거부한다. F-DEP-006의 실행은 v0.3 목표다. |
| 확장·진입점 · 2026-12-13 | [CLI 계약](../cli.md#실행-중인-앱의-복제-수-변경)과 [실행 중 배치 검증](../../internal/adapters/postgres/live_scale.go#L52)은 서버 고정·볼륨이 없는 `replicated`로 한정한다. Docker는 호스트당 하나씩 최대 32개로 증설한다. Kubernetes는 연결된 적격 커넥터 하나, 비밀 참조 없는 리비전에서 1~100개로 조절한다. | [Docker 에지 전환](../../internal/adapters/traefik/transition.go), [Kubernetes 라우트](../../internal/adapters/kubernetes/route.go), [DNS·터널 처리](../../internal/cp/bootstrap/route_network.go)가 있다. Docker 축소는 차단된다. [Swarm 실행기](../../internal/adapters/swarm/executor.go)는 명시적으로 미지원이다. D-064에 따라 런타임 실증과 공개 지원 등급도 분리한다. |
| 운영·자동화 · 2026-12-13 | [CLI의 계획 검토·적용](../cli.md#계획-검토와-적용), [작업 상태·로그 스트림](../../internal/cp/rest/streaming.go), [승인과 정책 재검사](../../internal/domain/plans/apply.go), [로컬 CP 업그레이드](../../internal/cp/local/upgrade/upgrade.go)와 [에이전트 업그레이드](../../internal/agent/bootstrap/upgrade.go)가 있다. | [MCP](../mcp.md#도구-묶음과-알파-읽기-전용-게이트)는 토큰과 도구 묶음에 따라 달라진다. [알파 읽기 전용 시험](../../test/e2e/README.md) 통과를 쓰기 여정 P-9 통과로 집계하지 않는다(D-063). 호스트별 업데이트와 플릿 전체의 순차 업데이트도 따로 검증한다. |

### 2.2 병렬 구현과의 경계

아래 일곱 항목은 **2026-12-13 조사 착수 시 병렬 구현 중이라고 전달받은 범위**다. 표의 근거는 기준 커밋에만 있다. 다른 작업트리의 진행률·완료 여부를 추정하지 않았다. 통합 후 마지막 열을 다시 확인하고 후속 작업에서 중복 구현을 피한다.

| 병렬 항목 | 기준 커밋의 근거 · 2026-12-13 | 통합 시 확인할 결과 |
|---|---|---|
| 첫 관리자 | [부트스트랩 시작·완료](../../internal/cp/rest/identity.go#L86), [로컬 리스너](../../internal/cp/rest/exposure.yaml) | 미완료 설정을 재개해도 첫 소유자가 한 명만 생기고 MFA 등록 후 로그인한다. |
| 컨트롤 플레인(CP) 설치 | [설치 사전 검사·DB 명령](../../internal/cp/bootstrap/install.go), [초기화·재개](../../internal/cp/bootstrap/install_bootstrap.go) | 빈 호스트와 기존 Docker 호스트에서 중단·재실행 후 네 역할이 준비되고 비소유 자원이 보존된다. |
| 노드 설치 | [등록 명령과 재개 상태](../../internal/agent/bootstrap/enroll.go), [등록·승인 시험](../../test/e2e/role_enrollment_test.go) | 설치에서 지문 승인과 첫 세션까지 같은 노드 ID로 이어지고, 재시작해도 중복 등록되지 않는다. |
| 로그 | [로컬 스풀 입력](../../deploy/roles/README.md#L353), [승인·커서](../../internal/cp/bootstrap/log_grants.go), [프레임·누락 처리](../../internal/cp/bootstrap/logs.go) | 실제 빌드·실행 로그가 새 배포와 자동으로 연결되고, 단절 후 재개·누락 표시·페이지 경계를 확인한다. |
| 서버 상태 | [서버 응답의 마지막 접속 시각과 상태](../../internal/cp/rest/fleet_views.go#L50), [서명된 자원 관측](../../internal/cp/bootstrap/resource_observation.go) | CPU·메모리·디스크에 관측 시각이 붙고 만료·단절·미수집을 0 사용량과 구분한다. |
| 알림 | [채널 조회](../../internal/cp/rest/notifications.go), [시험 전송](../../internal/cp/bootstrap/notification_delivery.go), [사건과 전달 이력](../../db/schema/0001_init.sql#L1738) | 실제 실패가 채널별 한 사건으로 기록되고 전송 재시도와 최종 실패를 추적한다. 시험 전송과 구분한다. |
| 일일 백업 | [설치 ID와 daily를 요구하는 정책](../../internal/adapters/postgres/backup_plans.go#L216), [생성·검증 실행기](../../internal/cp/bootstrap/backup_job_worker.go), [예약 키](../../db/schema/0001_init.sql#L1644), [로컬 복원](../../internal/cp/bootstrap/restore_commands.go) | CP 예약이 재기동·중복 실행 시 한 회차로 수렴하는지 확인한다. P-12·13의 앱 DB·볼륨 복구는 별도 검증한다. |

## 3. 확장할 때 먼저 걸리는 제약

표의 왼쪽은 소스에서 확인한 동작이다. 오른쪽은 그 동작에서 예상한 영향과 검증 방법이다. 아래 부하 수치는 재현용으로 제안한 시험 조건이다.

| 확인한 동작 · 2026-12-13 | 예상 영향과 재현 방법 | 먼저 바꿀 지점과 판정 |
|---|---|---|
| [GitHub 조회](../../internal/cp/worker/supply/poll.go#L38)는 브랜치를 순회하며 개별 읽기 시한은 최대 20초다. [River 주기](../../internal/adapters/queue/river.go#L151)는 폴링 1분, 웹훅 처리 5초다. | 느린 브랜치 4개가 각각 20초를 쓰면 단순 합만 80초다. 1분 주기를 최신 상태 도착 보장으로 볼 수 없다. | 만기별 작업과 설치별 동시 요청 상한, 지연 분산, 공급자 재시도 시각을 둔다. 4개의 지연 대상과 정상 20개를 섞어 정상 대상의 첫 조회가 다음 주기 전에 시작되는지, 같은 ref의 늦은 응답이 최신 관측을 덮지 않는지 본다. |
| [소스별 앱 조회](../../db/queries/webhooks.sql#L104)는 101개까지 읽는다. [트리거 처리](../../internal/adapters/postgres/trigger.go#L46)는 100개 초과 시 `E-RUN-002`로 중단하고 앱별로 세대와 진행 작업을 확인한다. | 같은 소스에 많은 앱이 연결되면 경로상 한 앱만 바뀌어도 전체 관측이 막힐 수 있다. 99·100·101개에서 경계를 재현한다. | 100개 제한을 유지하는 동안 연결 계획에서 초과를 미리 알린다. 확대 시 전이별 대상 집합과 처리 커서를 보존한다. 101개 중 2개만 변경하고 중간에 재시작해 빌드 2건, 사유 있는 건너뜀 99건, 중복 0건을 확인한다. |
| [워커 조립](../../internal/cp/bootstrap/supply_worker.go#L14)과 [River 설정](../../internal/adapters/queue/river.go#L55)에서 동시성 기본값은 프로세스의 큐별 1이다. 공급자·백업 큐는 분리할 수 있다. [빌드 풀](../../internal/adapters/postgres/build_pool.go#L17)은 트랜잭션 안에서 슬롯을 잡고 콜백을 실행하며 [빌드 완료 대기](../../internal/cp/bootstrap/runbuild_worker.go#L298)는 200ms 간격으로 결과를 찾고 5초마다 임대를 갱신한다. | 긴 빌드가 기본 큐와 DB 연결을 오래 점유할 수 있다. 풀의 슬롯 상한과 실제 처리량은 다르다. 두 조직, 빌드 8건, 일반 배포·취소 각 1건으로 대기 시간·연결 풀 대기·열린 트랜잭션 시간을 기록한다. | 빌드와 관측을 일반 작업에서 분리하고, 실행 슬롯을 만료·갱신 가능한 영속 예약으로 전환한 뒤 짧은 트랜잭션에서 결과를 확정한다. 동시성 2 설정에서 빌드 2건 이하, 다른 조직 작업은 첫 장기 빌드 완료 전 착수, 워커 종료·재전달 후 동일 단계의 중복 실행 0건을 요구한다. |
| [제품 구성](../../internal/cp/bootstrap/product.go#L41)은 GitHub와 레지스트리 정리 설정을 각각 한 객체로 받는다. [GitHub 조회](../../internal/cp/bootstrap/product_supply.go#L35)와 [레지스트리 정리](../../deploy/roles/README.md#L118)는 조직과 계정 범위에 묶인다. | 한 프로세스에 조직과 저장소를 추가할 때 단일 설정 교체만으로는 독립적인 폴링·정리 주기를 표현하기 어렵다. | 조직·연결·버전별 작업 목록을 페이지로 읽고 각 작업에서 유효성을 다시 확인한다. 두 조직에 같은 이름의 저장소를 두고 한쪽을 비활성화해도 다른 쪽 조회와 보호 대상 산출물이 유지돼야 한다. |
| [로그 승인](../../internal/cp/bootstrap/log_grants.go#L18)은 설정 목록을 최대 256개로 검사하고 한 세션의 허용 목록에서 5초 단위로 한 소스를 고른다. [로그와 관측 저장소](../../db/schema/0001_init.sql#L1655)는 PostgreSQL에 있다. | 같은 에이전트에 12개가 고정돼 있다면 선택 순환에 약 60초가 걸린다. 실제 전송 지연은 통합 후 측정해야 한다. | 병렬 로그 구현을 합친 뒤 1·12·64개에서 마지막 커서 지연, 누락 건수, 저장 증가량을 비교한다. 여러 소스에 바이트 예산을 나눠 주고 수집기 중단 중에도 다른 소스의 커서와 배포가 전진해야 한다. |

각 시험에서 후보 SHA, 데이터 크기, 조직·워커·DB 연결 수, 큐별 가장 오래된 대기 시간, p50·p95, 실패·재시도·중복 건수와 원시 관측을 남긴다. 조회 실패와 건너뛴 표본 수를 전체 시도 수와 함께 남긴다. 위 변경은 [영속 발행함](../../db/schema/0001_init.sql#L1533), [단계 임대](../../internal/domain/operations/step.go), [영수증 처리](../../internal/domain/operations/receipts.go)의 순서와 중복 판정을 보존해야 한다(2026-12-13).

## 4. 구현 후보와 완료 기준

구현 방법과 완료 기준을 제안한다. `02-architecture.md` §8·§9와 부록 A.9의 예약 작업명은 그대로 인용했다(2026-12-13). [현재 노출 목록](../../internal/cp/rest/exposure.yaml)에 없는 작업은 해당 버전에서 계약과 실행기를 함께 추가해야 한다. 신규 테이블명·필드명과 부하 시험 규모는 구현 검토용 예시다.

### 4.1 현재 릴리스의 복구 가능성부터 표시한다

**선행 · P-5·6, F-DEP-004, F-REG-004**　[현재 후보 선택](../../internal/adapters/postgres/rollback.go#L26)은 마지막 정상과 그 직전 리비전으로 제한된다. [레지스트리 정리 질의](../../db/queries/registry_collection.sql#L7)는 리비전 참조가 남은 digest를 삭제 후보에서 제외한다(2026-12-13). 따라서 레지스트리에 보존된 이미지가 더 많아도 모두 롤백할 수 있는 것은 아니다. F-DEP-004에서 사람이 선택할 수 있는 다른 보호 리비전의 범위를 먼저 확정해야 한다.

- **데이터·API**　`getRelease`와 `planReleaseRollback`에 배치별 서비스 중인 리비전, 복귀 후보, 이미지 확인 시각, 변수·시크릿 참조 차이, 남는 데이터 변경, 차단 사유를 넣는다. [기존 시크릿 결속](../../internal/adapters/postgres/deployment_secrets.go)에서 버전만 비교한다. 후보 확대는 보존 정책과 권한을 먼저 결정한다.
- **워커**　계획 생성 때 이미지 가용성을 확인하고 적용 직전 대상 세대와 폐기 여부를 재검사한다. [정리 예약](../../internal/adapters/postgres/registry_collection.go#L64)과 경쟁하면 새 참조를 만들기 전에 다시 판단한다. 이미 전환한 배치와 실패한 배치를 구분하고 정상 배치에 자동 복귀를 전파하지 않는다.
- **완료**　[빌드·정리](../../test/e2e/role_gc_test.go), [반복 전환](../../test/e2e/role_traffic_test.go), [비밀 변경](../../test/e2e/role_deploy_test.go) 시험에 이미지 삭제 응답 유실·이전 비밀 폐기·전환 후 취소를 더한다. 재빌드 0건, 폐기 버전 재사용 0건, 재시작 뒤 실제 라우트와 배치 이력 일치, 지원 조건의 롤백 p95 60초 이내를 확인한다(F-DEP-004).

### 4.2 같은 호스트에서 빌드한 이미지를 곧바로 실행한다

**1차 · D-019·065, F-BLD-001·006**　[Git 선언 검사](../../internal/cp/rest/spec_git_binding.go#L51)뿐 아니라 [아티팩트의 필수 registry_id](../../db/schema/0001_init.sql#L621)와 [RunBuild 목적지](../../api/proto/codename/agent/v1/work.proto#L257)까지 바뀐다(2026-12-13). 빌더와 실행 에이전트가 같은 서버라는 증거, 대상별 보관 공간과 정리 정책이 선행 조건이다.

- **데이터·API**　아티팩트의 전달 위치를 외부 레지스트리 또는 서버에 묶인 로컬 OCI 저장소로 구분한다. 각 종류의 필수 참조와 유일 키를 분리한다. `validateSpec`·`diffSpec`·`planSpecApply`에서 서버 ID, 빌더·런타임 역할, 대상 플랫폼, 여유 공간을 검토한다. 기존 외부 경로를 기본값으로 유지한다.
- **워커**　[빌더 전용 엔진](../../deploy/systemd/README.md#L7)에서 만든 OCI 결과를 같은 호스트의 별도 실행 엔진이 확인 가능한 형태로 전달한다. 빌더 영수증의 manifest digest와 플랫폼을 적재 전후에 대조한다. Docker 이미지 ID와 OCI manifest digest를 따로 기록한다. 재시작·롤백이 참조하는 이미지는 정리 대상에서 뺀다.
- **완료**　단일 호스트에서 결과 이미지의 외부 push·pull 없이 두 리비전을 배포하고 첫 리비전으로 복귀한다. 호스트 추가·로컬 이미지 유실·호스트 불일치는 전환 전에 멈추며 기존 트래픽이 유지된다. [1 GiB 평가 환경](../../test/e2e/role_evaluation_test.go)은 사전 제작 이미지 전용으로 둔다. 준비 시간 포함 첫 배포 p90 15분 목표는 D-065 조건에서 별도 측정한다.

### 4.3 PostgreSQL과 파일을 복원 가능한 서비스로 제공한다

**1차 · P-12·13, D-020, F-BAK-001·002·006·008·009**　[현행 정책](../../db/schema/0001_init.sql#L1595)의 예약은 설치 백업에 연결된다. [설치 백업 워커](../../internal/cp/bootstrap/backup_job_worker.go#L33)는 호스트의 실행기 소켓을 사용한다(2026-12-13). 앱 데이터의 위치와 소유 범위는 워크로드 서버·환경에 있다. CP 복구 키트와 앱 복원 권한을 분리한다.

1. **생성과 연결**　`DataService` 선언에 한 가지 지원 PostgreSQL 버전·이미지 digest, 고정 서버, `VolumeClaim`, 내부 주소, 파일 전용 자격 참조를 둔다. [선언 검증](../../internal/cp/rest/specs.go#L102)과 [저장소 결속 검사](../../internal/adapters/postgres/spec_configuration.go#L360)를 확장한다. A.9의 `listDataService`·`getDataService`에 실제 준비 상태, 마지막 연결 확인 시각, 백업 상태를 노출한다.
2. **예약과 실행**　앱 정책에 환경·대상 종류·대상 ID·세대·보존 기간·저장 위치를 명시한다. CP의 [예약 유일 키](../../db/schema/0001_init.sql#L1644) 원칙을 재사용하되 앱 정책의 외래 키를 분리한다. 수동·예약 생성은 같은 작업으로 실행한다. DB는 제한된 `pg_dump`를 age로 암호화해 승인된 S3 호환 목적지에 올린다. 볼륨은 모든 쓰기 주체를 식별하고 중지 확인 후 보관한다. 중단 전 실행 중이던 서비스만 재개하고 재개 실패도 별도 기록한다.
3. **복원과 리허설**　A.9의 `planBackupRestore`에서 항상 새 DB나 새 볼륨, 필요한 공간, 예상 중지 범위, 리허설 여부를 검토한다. [기존 검증 이력](../../db/queries/backup_jobs.sql#L63)과 구분해 실제 복원 대상, 소요 시간, 표본·권한·앱 읽기 결과를 남긴다. 마지막 백업 성공, 파일 검증, 실제 복원 성공의 시각을 구분한다. 운영 연결을 바꾸려면 별도 계획을 요구한다.
4. **완료**　예약 중복·업로드 실패·저장 공간 부족·워커 재시작을 넣고 회차별 결과 한 건과 누락 알림을 확인한다. E2E-08에서 새 DB의 행 수·표본·소유권·앱 읽기, 새 볼륨의 체크섬·UID/GID·모드를 대조한다. 원본 변경과 자동 라우트 전환은 0건이어야 한다. 리허설 정리 실패가 남으면 대상과 재시도 방법을 조회할 수 있어야 한다.

[Railway의 시점 복구](https://docs.railway.com/volumes/point-in-time-recovery.md)(2026-12-13)를 후속 기준으로 삼는다. 백업 파일 복원 성공을 확인한 뒤에만 기본 백업·WAL 연속 구간·실제 도달 시각을 기록하는 F-BAK-007을 검토한다. WAL이 빠진 구간의 복구는 보장하지 않는다.

### 4.4 전환 전 명령을 한 번 실행하고 결과 불명을 보존한다

**2차 · P-16, F-DEP-006**　[기존 실행 이력](../../db/schema/0001_init.sql#L2009)에는 `run_id`, 리비전별 `run_no`, `command_digest`, `idempotent`, `ResultUnknown`이 있다. [취소 질의](../../db/queries/cancellation.sql#L43)도 이 이력을 참조한다(2026-12-13). 실제 실행과 재시작 뒤 판정이 남아 있다.

- **데이터·API**　`release.command`와 `idempotent`를 지원 버전에서만 열고 승인된 argv, 실행할 첫 배치, 이전 실행 ID와 결과를 계획에 포함한다. `release_command_runs`와 `Operation`을 연결해 리비전·명령별 실행 이력을 찾는다. 명시적 재실행에는 민감 작업 승인을 요구한다.
- **워커**　첫 트래픽 전환 전에 우선순위가 가장 높은 배치에서 실행권을 한 번 획득한다. 전용 서명 작업에 이미지 digest와 실행 ID를 결속하고 `CODENAME_RELEASE_RUN_ID`를 전달한다. 동일 리비전의 성공은 건너뛰고 확정 실패는 `idempotent: true`인 경우에만 자동 재시도한다. 응답 유실 시 기존 라우트를 보존하고 `Held`로 둔다.
- **완료**　두 배치·세 복제본에서도 정상 실행은 한 번이다. 동일 리비전 재배포, 실패, 결과 보고 직전 단절, 늦은 영수증, 취소를 각각 시험한다. 결과 불명 중 자동 재실행과 전환은 0건이다. 앱 DB 변경을 이미지 롤백으로 취소했다고 표시하지 않는다.

### 4.5 Compose를 검증된 묶음으로 받고 템플릿에 재사용한다

**2차 → 3차 · P-11·15, D-025·039·062**　[현재 번들 매핑](../../internal/cp/rest/spec_plans.go#L166)은 선언 참조를 바꾸는 경로다. [CapRover의 일부 필드 무시](https://caprover.com/docs/deployments/other/docker-compose)와 [Coolify의 롤링 제외](https://coolify.io/docs/applications/deployments/rolling-updates)는 사용자에게 명시해야 할 호환성 차이를 보여 준다(2026-12-13).

- **데이터·API**　A.9의 `listNativeStack`·`getNativeStack`·`planNativeStackApply`를 추가한다. `NativeStack`에는 비밀을 제거한 원본의 순서, 소스 리비전, 변수 참조, 정규화된 결과 digest, 서비스별 이미지·마운트·포트·라우트를 둔다. 미지원 키와 충돌은 파일·필드 경로로 돌려준다.
- **워커**　단일 Docker 호스트에서 이미지 기반 허용 목록을 적용한다. 파일 참조를 읽기 전과 병합 후, 실행 직전에 같은 정책을 검사한다. 서비스 의존 순서를 풀고 단계별 결과를 기록한다. 재실행은 같은 계획에서 만든 자원만 이어받는다. 중단 예상 시간과 데이터 보존 범위를 미리 보여 준다.
- **완료**　고정한 compose-go 예제로 다중 파일·변수 우선순위가 일치하고 순환 의존·미지원 `build`·외부 파일·포트 충돌은 실행 전 거부된다. 두 서비스 중 하나가 실패해도 기존 볼륨과 무관한 스택은 그대로다. 복구 후 서비스별 도메인과 데이터 보존을 대조한다.
- **다음 단계**　`listTemplate`·`getTemplate`·`planTemplateInstall`은 같은 검증기와 변경 계획을 사용한다. F-TPL-001의 PostgreSQL·Umami·Uptime Kuma부터 서명 OCI 버전과 매개변수 타입을 고정한다. 정상 설치·기동, 만료·철회 차단, 재설치 시 데이터 보존을 각 템플릿에서 검증한다.

### 4.6 같은 저장소의 PR에만 독립 환경을 할당한다

**3차 · P-14, D-026·070, F-PRV-001·006~008**　[현재 웹훅](../../internal/cp/rest/webhook.go#L60)에 PR 사건을 더하려면 운영 브랜치의 [빌드 트리거](../../internal/adapters/postgres/trigger.go)와 다른 상태 관리가 필요하다. [Coolify](https://coolify.io/docs/applications/deployments/preview-deployments)와 [Dokploy](https://docs.dokploy.com/docs/core/applications/preview-deployments)의 회수 동작을 참고했다(2026-12-13).

- **데이터·API**　조직·앱·저장소 ID·PR 번호로 현재 프리뷰를 식별하고 세대, head SHA, 만료 시각, 전용 환경·그룹·라우트·발급물 참조와 정리 단계를 남긴다. A.9의 `listPreview`·`planPreviewRevoke`를 제공한다. `issuePreviewExchange`·`createPreviewShare`는 사람 세션 전용이다.
- **워커**　수신 또는 사설 프로필의 주기적 동기화에서 공급자의 최신 PR 상태와 원본·대상 저장소를 대조한다. 같은 저장소의 단일 웹 서비스만 전용 Docker 그룹의 용량 한도 안에서 실행한다. 프리뷰에 필요한 변수·시크릿은 별도로 받는다. 종료·TTL에는 접근 회수 → 경로 철회 → 워크로드·전용 자원 삭제 순으로 진행한다. 각 단계에서 세대를 대조하고 실패한 정리는 다시 시도한다.
- **완료**　E2E-07에서 열기·연속 갱신·닫기·재개·늦은 정리를 반복한다. PR당 활성 주소 1개, 만료 후 소유 자원 잔여 0개, 외부 포크 빌드와 운영 DB·시크릿 사용 0건을 확인한다. 멤버 교환 코드는 60초 안에 한 번, 세션은 최대 12시간, 공유 링크는 최대 7일이다. 회수 후 열린 WebSocket·SSE를 포함해 60초 이내에 접근이 닫히고 이전 세대의 정리 작업은 재개한 환경을 삭제하지 않아야 한다(D-070).
- **범위 구분**　[Railway의 의존 서비스 동반 배포](https://docs.railway.com/environments)(2026-12-13)는 참조 관계와 비용 한도가 필요하다. F-PRV-003 다중 서비스와 F-PRV-004 데이터 프로필은 단일 서비스의 회수 검증 뒤에 검토한다.

### 4.7 Git과 CI에서 불필요한 빌드를 줄이고 배포 결과를 추적한다

**3차와 후속 · F-SRC-015, F-API-008(v0.5), F-SRC-009·013(Next)**　[기존 OCI 승인 형식](../../deploy/systemd/README.md#L59)과 [앱별 보류 트리거](../../db/migrations/0155_deferred_github_triggers.sql)를 재사용한다(2026-12-13). 경로 필터를 3차의 필수 의존성으로 두지 않는다.

| 단계 | 데이터와 API | 워커와 완료 판정 |
|---|---|---|
| 앱별 CI 작업 | GitHub Action에서 승인 산출물, 앱·환경, digest, 원본 SHA와 멱등 키를 기존 `planArtifactSubmit`·배포 계획·`applyChangePlan`에 연결한다. 계획·작업 ID와 검토 필요 상태를 출력한다. | 재실행 시 수락된 작업을 다시 조회한다. 동일한 요청을 두 번 보내도 배포는 한 번이고, 승인 대기 중에는 성공을 보고하지 않는다. 외부 CI의 결과와 REST·CLI의 종료 상태가 일치한다. |
| 변경 범위와 CI 대기 | 앱별 포함·제외 경로, 규칙 세대, 기준 SHA·대상 SHA, 판단 근거와 필수 검사 결과를 전이별로 저장한다. `getOperation`이나 사건 조회에서 실행·대기·건너뜀·비교 불완전을 구별한다. | 웹훅과 폴링은 같은 판정기를 거친다. 이전 빌드가 보류됐으면 마지막으로 반영한 기준부터 누적 변경을 비교한다. 결과가 잘렸으면 전체 대상 빌드로 전환한다. 필수 CI 미확인은 대기하며 예전 SHA의 성공으로 새 SHA를 풀지 않는다. |
| 상태 회신 | 저장소·커밋·앱·환경별 외부 상태 ID와 마지막 전달 순번을 저장한다. 승인된 상태와 접근 제한이 적용된 프리뷰 주소만 내보낸다. | 배포 처리와 분리한 전달 워커가 같은 상태 항목을 갱신한다. 전송 장애 중에도 배포가 완료되고 재전송 뒤 중복 댓글과 늦은 성공에 의한 최신 실패 덮어쓰기가 0건이어야 한다. |

**경계 시험**　GitHub [두 커밋 비교](https://docs.github.com/en/rest/commits/commits#compare-two-commits)는 전체 변경 파일 중 최대 300개를 첫 페이지에만 싣는다. [PR 파일 목록](https://docs.github.com/en/rest/pulls/pulls#list-pull-requests-files)은 최대 3,000개이며 [push 본문의 커밋 배열](https://docs.github.com/en/webhooks/webhook-events-and-payloads#push)은 최대 2,048개다(각각 2026-12-13). 상한에 닿아 완전성을 증명하지 못한 비교, 이름 변경·삭제, 공통 잠금 파일, 강제 갱신, A→B→A, 폴링만 있는 환경을 시험한다. 변경 앱 누락과 관측 전이별 중복 배포가 모두 0건이어야 한다.

### 4.8 Docker 축소와 노드 교체를 트래픽 검증에 연결한다

**병행 검증 · F-SCL-001, F-RTE-014, F-SRV-010·F-PLC-008(v0.8)**　[실행 중 증설](../../internal/adapters/postgres/live_scale.go#L52), [이동 계획의 재검사](../../internal/cp/worker/rollout/relocation.go), [노드·라우트 관측 대조](../../internal/cp/worker/rollout/serving.go)를 재사용한다(2026-12-13). 축소는 추가 제안이며 노드 비우기와 출시 시점을 묶을 필요는 없다.

- **데이터·API**　`planAppScale`·`explainPlacement`에서 유지·회수할 슬롯과 호스트, 남는 준비 복제 수, 경로별 예상 변화, 중단 사유를 보여 준다. 승인된 대상·세대·드레인 증거·예약 해제 여부를 슬롯별로 저장한다. 노드 작업은 A.9의 `planServerCordon`과 `planServerDrain`을 구분한다.
- **워커**　축소 시 남는 백엔드의 사설 도달성 및 준비를 확인하고 [에지의 실제 대상 집합](../../internal/adapters/traefik/health.go)을 바꾼 뒤 전환 확인 → 연결 드레인 → 기존 작업 종료 → 예약 해제 순으로 처리한다. 노드 교체는 대체 용량과 새 복제본 검증이 먼저다. 응답이 유실되면 실제 경로를 다시 관측한다. 고정 볼륨과 단일 쓰기 서비스는 자동 이동 대상에서 뺀다.
- **완료**　[증설 시험](../../test/integration/postgres/docker_replica_scale_up_test.go)에 3→2→1, 다중 경로 중 한 경로 실패, 취소·재시작, 마지막 노드 단절을 더한다. 승인 외 호스트 종료·예약 조기 해제·경로가 남은 대상 삭제는 0건이다. [실제 트래픽 시험](../../test/e2e/role_traffic_test.go)에서 정상 조건의 요청 오류와 누락을 집계하고, 기본 탐침 장애 시 제외 15초·안정 응답 30초 목표를 별도 확인한다.
- **노출 검증**　[경로 검증](../../internal/cp/bootstrap/route_verify.go)과 [터널 워커](../../internal/cp/bootstrap/tunnel_worker.go)를 연결해 DNS 소유 확인, 커넥터 연결, 외부 HTTPS·WebSocket, 백엔드 준비를 각각 기록한다. E2E-24에서는 관리 포트를 공개하지 않고 Git 폴링에서 앱 공개까지 완료한다. DNS 변경 후 실패 시 이 작업이 만든 레코드만 보상한다(D-047·051).

### 4.9 관측·알림을 실제 복구 작업까지 이어 준다

**병렬 구현 통합 후 · F-OBS-002·004·005, F-PLT-010**　[기존 사건](../../internal/domain/observability/events.go)과 [전달 시도](../../db/schema/0001_init.sql#L1756)를 기준으로 한다. [Dokploy의 외부 전송](https://docs.dokploy.com/docs/core/logs-and-metrics)과 [Railway의 프로젝트 웹훅](https://docs.railway.com/observability/webhooks.md)은 후속 확장 사례다(2026-12-13).

- **데이터·API**　릴리스·대상·작업 ID에 관측 시각, 표본 기간, 마지막 정상 시각, 오류 분류, 소스별 누락과 전송 결과를 연결한다. `getServer`·`getRelease`·`listEvents`에서 실패한 배포의 해당 로그 구간과 복귀 후보를 찾아갈 수 있게 한다. 무응답과 정상 수치 0을 구분한다.
- **워커**　정해진 시간 구간의 반복 실패를 같은 사건으로 모으고 복구 사건을 연계한다. 주기적 프로브는 배포 직후 검사와 별개로 둔다. 로그·지표 집계는 원본 보존 시간, 대상별 시계열 수, 큐 적체 한도를 두고 구간별로 축약한다. 일반 외부 이벤트 구독(F-API-006)과 관측 데이터 내보내기(F-OBS-008)는 운영 실패 알림과 각각 독립된 전송 작업으로 둔다.
- **완료**　크래시 반복 → 알림 수신 실패 → 재시도 → 복구를 재현한다. 같은 사건 ID로 실패와 복구를 추적하고, 외부 수집기가 멈춰도 배포와 내부 조회는 완료된다. 지연 및 유실 표본은 표시하며 대상 철회 후에는 추가 전송이 없어야 한다. 채팅 1종 추가는 v0.5 목표다.

### 4.10 CP 복구와 에이전트 업데이트를 함께 리허설한다

**선행 증거 · P-10, D-057·058, F-PLT-001·003·004**　[로컬 CP 전환 저널](../../internal/cp/local/upgrade/upgrade.go#L19), [노드 명령](../../internal/agent/bootstrap/upgrade.go), [복원 후 신뢰 처리](../../internal/cp/bootstrap/restore_trust.go)가 출발점이다. [CapRover의 호환성 확인](https://caprover.com/docs/server/upgrade)과 [Dokploy의 별도 프록시 갱신](https://docs.dokploy.com/docs/core/manual-installation)처럼 구성요소마다 실패·복귀 조건이 다르다(2026-12-13).

- **데이터·조회**　설치·노드별 현재 버전, 후보 digest, 호환 범위, 마지막 검증 백업·체크포인트, 필요한 여유 공간, 중단 단계와 재개 사유를 조회한다. 플랫폼·프록시·DB·앱 이미지 버전을 분리한다. CP 업그레이드·복원은 기존 호스트 로컬 명령으로 유지한다.
- **실행**　먼저 별도 호스트에서 CP 복원과 새 신뢰 세대의 노드 재승인을 연습한다. 업그레이드에서는 쓰기 보류·백업·스키마 확장·활성화·호환 복귀별 결과를 기록한다. 에이전트는 소수 노드부터 적용하고 새 세션·작업 영수증·실제 앱 응답 확인 후 다음 묶음으로 진행한다.
- **완료**　[고정 릴리스 여정](../../internal/cp/local/upgrade/journey_test.go)을 바탕으로 E2E-13·18·19를 같은 후보에서 수행한다. 중간 강제 종료 후 수락 작업 유실과 이중 적용이 모두 0건이어야 한다. N/N-1 혼재 중 첫 묶음 실패는 후속 노드 적용을 멈춘다. 호환 범위 밖에서는 자동 DB 되감기를 금지한다. 복원은 새 CP의 잠금 해제까지 걸린 시간과 실제 되살린 마지막 데이터 시점을 각각 기록한다.

## 5. 후속 확장을 여는 조건

중복 투자를 줄이려면 아래 순서로 독립적인 의사결정을 내린다. 버전·기능 ID는 설계 기준이고, 각 행의 검증 방법은 제안이다. 확인일은 2026-12-13이다.

| 후보 | 먼저 필요한 것 | 최소 변경과 완료 판정 |
|---|---|---|
| 기존 환경 가져오기 · F-MIG-005(v0.7) | [Dokploy의 암호화된 .dokploy 파일](https://docs.dokploy.com/docs/core/project-export-import)은 설정과 자격을 포함할 수 있다. [Coolify의 coolify.json](https://coolify.io/docs/cli/command-reference/commands/config/export)은 환경 구성용이다. [앱 이전 안내](https://coolify.io/docs/applications/operations/migrate-between-instances)는 별도의 데이터 이관과 임시 주소 검증을 요구한다. | [자체 번들](../../internal/cp/rest/spec_plans.go#L23)과 형식을 구분한다. 공급자·형식 버전·입력 digest별 분석 결과를 `createImportPlan`·`getImportPlan`에서 조회하고 `planImportStage`는 새 대상만 준비한다. 원본 변경 0건, 미지원 필드·시크릿 재입력·데이터 이전 목록 일치, 임시 주소에서 동일 digest 응답을 확인한다. 실제 파일 버전별 호환성은 미확인이다. |
| 다른 Git 공급자 · F-SRC-002·003(Next) | [현재 연결](../../db/schema/0001_init.sql#L562)의 GitHub 고유 식별자와 관측·중복 판정을 분리한다. | 공급자별 연결 정보, 저장소 식별자, head 조회 및 이벤트 정규화를 어댑터로 둔다. 먼저 GitLab push를 연결하고 중복·브랜치 되돌림·폴링 누락 보정을 GitHub와 같은 시험으로 통과시킨다. MR 프리뷰는 별도 승인한다. |
| 자동 빌드와 이미지 갱신 · F-BLD-002·003, F-REG-006·007(Next) | [Dockerfile 빌드 계약](../../api/openapi/openapi.yaml#L9805)에 빌드 전략과 감지 결과를 추가한다. [Railway의 이미지 갱신](https://docs.railway.com/deployments/image-auto-updates.md)은 시간대와 적용 대상을 정하는 참고 사례다. | Railpack 버전·감지 이유·입력 digest를 저장하고 미감지는 Dockerfile 안내로 끝낸다. 태그 감시는 이전·새 digest 비교 계획만 생성하는 방식부터 시작한다. 지원 샘플은 같은 배포·복귀 시험을 통과하고 동일 digest 재통지는 작업을 만들지 않는다. |
| 예약 앱 작업 · F-DEP-020(v0.8) | §4.4의 실행 이력·결과 불명 처리와 §4.9의 실패 알림이 필요하다. [현재 예약](../../db/schema/0001_init.sql#L1644)은 백업 정책에 묶인다. | 앱 작업 전용 스케줄과 시간대·동시 실행·누락 회차 정책을 둔다. 이미지와 명령 digest를 고정하고 재기동과 일광절약시간 전환에서 회차별 중복 0건을 검증한다. 호스트 명령은 범위에서 제외한다. |
| 무상태 자동 보충과 자동 확장 · F-PLC-007(Next), F-SCL-003·004(Later) | [현재 배치 검증](../../internal/adapters/postgres/live_scale.go#L52), §4.8의 축소와 §4.9의 지표 신선도가 필요하다. | 먼저 이전 복제본 종료가 확인된 무상태 앱만 보충한다. 그 뒤 상하한·대기 시간·단일 조정 주체를 둔다. 지표 만료, 노드 상태 불명, 수동 변경 중에는 자동 조정 0건을 요구한다. |
| 동일 이미지의 환경 승격 · F-DEP-013(Later) | [아티팩트와 환경의 결속](../../db/schema/0001_init.sql#L621), §4.1의 복귀 가능성 검사가 필요하다. | 소스 릴리스와 digest만 참조한다. 대상 환경에 별도 승인·플랫폼·변수·시크릿·라우트 검사를 수행한다. 재빌드 0건, 원본 시크릿 복사 0건, 대상 정책 변경 시 적용 보류를 확인한다. |

## 6. 구현을 마쳤다고 판단할 증거

[계약 이관 안내](../../api/README.md), [빌드·시험 대상](../../Makefile#L27), [역할별 시험 기록](../../test/e2e/ROLE-JOURNEYS.md#L3)을 2026-12-13에 대조했다. 아래는 후속 구현에서 실행할 검증 목록이다.

1. **계약의 출처**　`02-architecture.md` A.9와 `12-impl-blueprint.md`의 작업표에 버전·대상·위험·사람 전용 예외를 먼저 맞춘다. OpenAPI, 리스너 노출 목록, 정책, CLI·MCP 카탈로그와 예제를 함께 갱신한다. 서명 작업이 바뀌면 [에이전트 계약](../../api/proto/codename/agent/v1/work.proto)과 고정 벡터, 이전 버전의 미지원 응답을 검사한다. `make check-contracts`, `make check-generated`, `make test-parity`로 확인한다.
2. **영속성**　신규 테이블의 조직·환경 외래 키, RLS와 역할 권한, 세대·멱등 키, 대기열 조회 인덱스를 포함한다. 변경 적용과 [작업 발행](../../internal/adapters/queue/dispatch.go)은 중간 종료 뒤에도 재개돼야 한다. `make test-migrations`와 [큐 통합 시험](../../test/integration/queue/README.md)에서 빈 설치, 직전 버전 승격, 중복 전달, 취소·만료 직후 늦은 보고를 확인한다.
3. **실제 동작**　[REST·CLI·MCP 동등성 시험](../../test/integration/postgres/api_surface_parity_test.go#L92), `make test-docker`, `make test-k3s`, `make test-upgrade-restore`, `make test-e2e` 중 변경 경로를 실행한다. API 성공에 더해 실제 라우트 응답·실행 이미지·저장 데이터·승인 작업 ID를 대조한다. 과거와 같은 조건으로 재현할 수 있도록 후보 SHA·런타임·원시 표본과 건너뜀 사유를 보관한다.
4. **과거 증거의 한계**　[역할 여정 표](../../test/e2e/ROLE-JOURNEYS.md#L11)는 이전 후보에서 E2E-06·10의 실패와 E2E-15의 일부 건너뜀을 기록한다. [당시 판정 방식](../../test/e2e/ROLE-JOURNEYS.md#L76)에서는 증거 수집 전용 여정이 전체 잡의 합격 조건에서 빠졌다. 이 기록만으로 기준 커밋의 성공·실패를 판정할 수 없다. 병렬 작업을 합친 커밋에서 해당 여정과 E2E-01·02·13·18·19·24·29를 각각 다시 판정한다.
