# Codename 문서

Codename은 내 서버 여러 대와 기존 k3s 클러스터를 하나의 컨트롤 플레인에서 다루는 셀프호스팅 PaaS입니다. 제품명은 미정이며 코드명 `Codename`을 씁니다. 이 문서는 도입을 검토하는 분과 처음 설치하는 운영자를 위한 시작 페이지입니다.

English: [docs/en](en/README.md)

> **v0.1 공개 알파를 준비하고 있습니다.** 컨트롤 플레인, 노드 에이전트와 CLI·MCP를 개발 환경에서 평가할 수 있습니다. 웹 콘솔에서 앱과 서버를 관리하고 변경 계획을 검토·승인·적용할 수 있습니다. 운영 환경에서의 사용은 권장하지 않습니다. [지원 범위와 로드맵](#지원-범위와-로드맵)과 [개발 빌드 검증 기록](alpha-lab-notes.md)을 확인하세요.

첫 배포는 [빠른 시작](quickstart.md)을 따르세요. 배포할 이미지가 없다면 [Hello 예제](examples/hello/README.md)로 두 버전 교체와 이전 버전 복귀를 확인할 수 있습니다.

## 누구를 위한 제품입니까

- 자기 서버(VPS, 미니 PC, 사내 VM)에 앱을 배포하고 직접 운영하는 소규모 개발팀, 에이전시, 홈랩 운영자
- 서버가 두 대 이상이거나 기존 k3s가 있어서 한 곳에서 배포·복귀·상태 확인을 하고 싶은 팀
- AI 에이전트(MCP)에 배포와 조회를 맡기되, 사람의 승인 경계를 유지하고 싶은 팀

앱과 데이터는 고객이 소유한 서버와 클러스터에 남습니다. 컨트롤 플레인은 관리와 상태 기록을 맡고, 각 서버의 에이전트가 허용된 범위의 작업만 수행합니다([개념](concepts.md)).

## 무엇을 할 수 있습니까

| 하고 싶은 일 | 현재 개발판에서 쓰는 방법 |
| --- | --- |
| 컨트롤 플레인 설치와 첫 관리자 등록(MFA) | `codename-server install control-plane`, `codename-server init --first-admin` |
| 서버(Docker 호스트) 추가 | 등록 토큰 발급 → `codename-agent install` → 지문 확인 후 승인 |
| OCI 이미지 배포, 롤링 업데이트, 이전 릴리스로 복귀 | `codename spec apply`, `codename app deploy`, `codename release rollback` |
| 내 도메인에 HTTPS 연결 | `codename route set`(수동 DNS 또는 Cloudflare 관리 DNS) |
| 앱 로그 조회와 추적 | `codename app logs --follow` |
| 서버 연결 상태와 자원 추이 확인 | `codename server list`, [서버별 최근 한 시간](fleet-observability.md) |
| 컨트롤 플레인 백업과 복구 리허설 | `codename backup create`, `codename-server restore` |
| 웹에서 앱·인프라 관리와 변경 검토 | 관리 출처의 [웹 콘솔](web-console.md), [관리자 패스키](passkeys.md), [OIDC 로그인](oidc.md) |
| AI 클라이언트로 조회·배포 계획 검토 | [로컬 stdio와 선택형 원격 MCP](mcp.md) |
| 데이터베이스와 여러 서비스 배포 | [PostgreSQL과 Compose](data-workloads.md), [노드별 예약 백업](workload-backup-schedule.md) |
| GitHub PR별 배포와 자동 정리 | 별도 Docker 그룹에서 [PR 미리보기](pr-previews.md) |

배포는 **계획(`ChangePlan`) → 검토 → 적용** 순서로 진행합니다. 웹 콘솔에서 승인해도 별도 적용이 필요합니다([개념](concepts.md#계획에서-적용까지)). 패스키 등록과 회수는 새 인증 앱 코드로 확인하면 즉시 반영됩니다.

## 지원 범위와 로드맵

아래는 결정 [D-017](design/00-decisions.md#d-017-런타임-지원-등급표)에서 정한 공개 알파의 런타임별 지원 목표입니다.

| 런타임 | 알파 등급 | 범위 |
| --- | --- | --- |
| 독립 Docker 호스트(여러 대) | `preview` | 무상태 웹·워커 배포, 롤링, 롤백, 사용자 도메인과 자동 TLS(ACME) |
| 기존 k3s | `preview` | Gateway API 경로. 표준 Ingress 호환은 구현·검증 중이며 v0.3에 공개 예정 |
| Docker Swarm | 미지원 | v0.6에 `preview`로 제공 예정 |

등급 정의는 `preview`(시험용) → `beta` → `ga` 순입니다. 위 표 밖의 조합은 지원 대상이 아닙니다. 컨트롤 플레인 호스트는 Ubuntu 24.04 LTS amd64이며 PostgreSQL 18이 필요합니다([설치 조건](control-plane-install.md#먼저-준비할-항목)).

아래 버전은 [MVP 계획 §2](design/09-mvp-plan.md#2-단계별-기능-id)의 공개 목표입니다. 일부 기능은 개발판에서 먼저 사용할 수 있습니다. 공식 배포물의 지원 범위는 해당 버전의 릴리스 안내를 기준으로 확인합니다.

| 공개 목표 | 개발판에서 확인할 수 있는 범위 |
| --- | --- |
| v0.2~v0.3 | 웹에서 변경 계획 생성·검토·승인·적용, PostgreSQL 앱과 새 대상 복원, DB·볼륨 백업, Compose 부분집합 |
| v0.4 | [개발용 앱 템플릿](app-templates.md), GitHub PR 미리보기와 자동 정리, 선택형 [비공개 접속·공유](preview-access.md). 공식 템플릿의 배포와 지원 판정은 별도입니다. |
| v0.5 | Discord와 HTTPS 웹훅 알림, 전송 기록 |
| v0.6 | 프로젝트 단위 읽기 초대와 회수. Docker Swarm과 전체 팀 역할은 후속 범위입니다. |
| v0.7 | 선택형 OIDC 로그인, 원격 MCP. 타 플랫폼 가져오기는 후속 범위입니다. |
| v0.8~1.0 | 런타임 간 이전과 작업 예약, 지원 등급 판정 및 arm64 출시가 예정되어 있습니다. |

첫 관리자는 설치 호스트에서 등록합니다. 다른 사용자는 [프로젝트 읽기 회원](project-members.md)으로 초대해 한 프로젝트를 공유할 수 있습니다.

## 읽는 순서

처음이라면 아래 순서를 권합니다.

1. [빠른 시작](quickstart.md): 설치부터 첫 앱, 도메인, 로그까지 한 번에 훑는 경로
2. [개념](concepts.md): 조직·프로젝트·환경·앱, 릴리스·리비전, 배치 그룹, 계획과 승인
3. 상세 가이드(필요한 때 펼쳐 봅니다)
   - [컨트롤 플레인 설치](control-plane-install.md), [첫 관리자 등록](first-admin.md), [노드 설치](node-install.md)
   - [첫 앱 배포와 롤백](first-deployment.md), [앱 로그](workload-logs.md)
4. 운영
   - [웹 콘솔](web-console.md), [CLI 사용법](cli.md), [MCP 사용법](mcp.md)
   - [서버 상태와 자원 관측](fleet-observability.md), [운영 알림](operation-notifications.md)
   - [업그레이드](upgrade.md), [복구 리허설과 운영 전환](recovery.md)
5. 문제가 생겼을 때: [오류 코드별 조치](problems.md), [로컬 진단과 지원 번들](local-diagnostics.md), [지원과 상용 제공](support.md), [자주 묻는 질문](faq.md)

## 문서 목록

| 문서 | 내용 |
| --- | --- |
| [빠른 시작](quickstart.md) | 15분 경로: 설치, 첫 관리자, 서버 추가, 첫 배포, 도메인·TLS, 로그 |
| [개념](concepts.md) | 리소스 모델, 계획·적용, 서명·승인, AI·MCP 안전장치 |
| [컨트롤 플레인 설치](control-plane-install.md) | 단일 호스트 설치, 중단 후 재실행, 제거 |
| [첫 관리자 등록](first-admin.md) | 설정 토큰, 비밀번호, TOTP, 복구 코드 |
| [관리자 패스키](passkeys.md) | 웹에서 등록·회수, 승인과 적용 시 본인 확인, 기기 분실과 복구 |
| [OIDC 로그인](oidc.md) | 제공자 등록, 기존 계정 연결, 일반 암호 로그인 제한과 비상 관리자 접속 |
| [노드 설치](node-install.md) | 등록 토큰, 에이전트 설치, 지문 승인, 재접속 |
| [Docker HTTPS 에지 설치](edge-install.md) | Traefik 준비, 워크로드와 에지 각각의 등록 설정, 배치 그룹과 앱 응답 확인 |
| [첫 앱 배포](first-deployment.md) | 선언, 이미지 등록, 배포, 확인, 롤백 |
| [PostgreSQL과 Compose 배포](data-workloads.md) | 데이터 서비스 연결, Compose 변환과 배포, 새 대상 복원 |
| [개발용 앱 템플릿](app-templates.md) | PostgreSQL, Uptime Kuma, Umami 계획 생성과 적용 |
| [노드 예약 백업](workload-backup-schedule.md) | 서명한 일일 작업, 미전송 백업 확인과 전송 재개 |
| [GitHub PR 미리보기](pr-previews.md) | 후보 접수, 전용 변수, 커밋 교체와 자동 정리 |
| [미리보기 접속과 공유](preview-access.md) | 전용 에지 설정, 프로젝트 회원 접속, 링크 발급과 회수 |
| [프로젝트 읽기 회원](project-members.md) | 무권한 계정 등록, 일회용 초대, 수락, 조회와 회수 |
| [사설 접속과 터널 선택](private-networking.md) | 공인 IP 없이 쓰는 접속 프로필, 노출 범위, 보안 trade-off |
| [Cloudflare Tunnel](cloudflare-tunnel.md) | 최소 권한 토큰, 터널·라우트·DNS, 토큰 회전, 문제 해결 |
| [Tailscale](tailscale.md) | tailnet 가입, ACL, 관리 접속, 문제 해결 |
| [앱 로그](workload-logs.md) | Docker 로그 수집과 조회, 저장 한계 |
| [도메인·라우트·HTTPS](domains.md) | 라우트, DNS(수동·Cloudflare), 인증서 확인, 삭제 |
| [환경 변수와 시크릿](secrets.md) | 일반 변수와 쓰기 전용 시크릿, 결속·회수, 버전과 전달 방식 |
| [CI·자동 배포](automation.md) | 자동화 토큰, CI에서 이미지 등록, GitHub push 배포, 승인 흐름 |
| [웹 콘솔](web-console.md) | 접속, 로그인, 화면별 안내, 보안 성질 |
| [CLI 사용법](cli.md) | 연결 설정, 출력 형식, 종료 코드, MFA |
| [MCP 사용법](mcp.md) | 로컬 MCP 서버, 도구 묶음, 승인 규칙 |
| [서버 상태와 자원 관측](fleet-observability.md) | 연결 상태와 자원 표본 읽는 법 |
| [운영 알림](operation-notifications.md) | 작업 실패 알림 |
| [업그레이드](upgrade.md) | 컨트롤 플레인·에이전트 업그레이드와 복귀 |
| [복구](recovery.md) | 컨트롤 플레인 복구 리허설과 운영 전환 |
| [로컬 진단](local-diagnostics.md) | `codename doctor`, 지원 번들 |
| [오류 해결](problems.md) | 오류 코드별 원인과 조치 |
| [지원과 상용 제공](support.md) | 지원 계약, 범위, 고객 동의, 관리형 Cloud 계획 |
| [자주 묻는 질문](faq.md) | 도입 검토 시 자주 나오는 질문 |
| [CI와 시험](ci.md) | 개발·시험 실행(기여자용) |

## 설계 문서

제품이 어떻게 설계됐는지는 [`design/`](design/README.md)에 있습니다. 결정 로그([00](design/00-decisions.md)), 제품 요구사항([01](design/01-prd.md)), 보안([03](design/03-security.md)), 사업([04](design/04-business.md))이 기준 문서입니다. 사용자 문서와 설계 문서가 다르면 설계 문서가 정본이며, 알려 주시면 이 문서를 고칩니다.

## 문서 표기

- 명령 예시의 `$VAR`, `<값>`은 실제 환경 값으로 바꿔 쓰는 자리 표시입니다.
- 「사용자 확인 필요」는 설계가 아직 소유자의 결정을 기다리는 항목입니다. 값이 정해지기 전에는 이 문서도 숫자를 정하지 않습니다.
