# Codename

Docker 서버 여러 대와 기존 k3s 클러스터를 하나의 컨트롤 플레인으로 다루는 셀프호스팅 PaaS. 제품명은 미정이며 코드명 `Codename`을 쓴다.

English: [docs/en/README.md](docs/en/README.md) — English edition of the core user docs (alpha).

## 시작하기

v0.1 공개 알파를 준비하고 있다. 개발 빌드는 평가용이며 운영 사용은 권장하지 않는다. [지원 범위와 로드맵](docs/README.md#지원-범위와-로드맵)과 [검증 기록](docs/alpha-lab-notes.md)에서 현재 범위를 확인할 수 있다.

- [문서 시작 페이지](docs/README.md): 제품 소개, 지원 범위, 읽는 순서
- [빠른 시작](docs/quickstart.md)에서 설치, 첫 관리자 등록, 서버 추가, 첫 앱과 HTTPS 설정, 로그 조회를 다룬다.
- [Hello 예제](docs/examples/hello/README.md)로 두 버전을 차례로 배포하고 이전 리비전으로 복귀한다.
- [개념](docs/concepts.md): 조직·프로젝트·환경·앱, 릴리스, 계획과 승인, AI·MCP 안전장치
- [PostgreSQL과 Compose](docs/data-workloads.md), [노드 예약 백업](docs/workload-backup-schedule.md), [GitHub PR 미리보기](docs/pr-previews.md)
- [개발용 앱 템플릿](docs/app-templates.md), [미리보기 접속과 공유](docs/preview-access.md), [서버 자원 추이](docs/fleet-observability.md)
- [웹 콘솔](docs/web-console.md), [CLI 사용법](docs/cli.md), [MCP 사용법](docs/mcp.md)
- 공인 IP 없이 쓰기(알파 `preview`): [사설 접속과 터널 선택](docs/private-networking.md), [Cloudflare Tunnel](docs/cloudflare-tunnel.md), [Tailscale](docs/tailscale.md)
- 운영: [업그레이드](docs/upgrade.md), [복구](docs/recovery.md), [오류 코드별 조치](docs/problems.md)
- [지원과 상용 제공](docs/support.md), [자주 묻는 질문](docs/faq.md)

## 저장소 구성

백엔드와 프론트엔드, 설계 문서를 한 저장소에 둔다. Go 모듈(`github.com/codename-dev/codename`)은 저장소 최상위다.

| 경로 | 내용 |
|---|---|
| `cmd/`, `internal/` | Go 백엔드. 컨트롤 플레인 `codename-server`, 노드 에이전트 `codename-agent`, CLI·MCP `codename` |
| `api/` | REST(OpenAPI 3.1)와 에이전트(protobuf) 계약, 코드 생성 |
| `db/` | PostgreSQL 마이그레이션과 sqlc 쿼리 |
| `deploy/` | systemd 유닛, 역할 계정, Helm 차트, 설치 스크립트 |
| `test/` | 통합·계약·E2E 시험 |
| `scripts/`, `tools/` | 실험실·출시 스크립트, 개발 도구 잠금 |
| `web/` | 웹 콘솔(React·Vite). 앱과 인프라를 관리하고 계획을 검토·승인·적용한다. 빌드 결과를 `codename-server`에 내장해 관리 출처에서 제공한다. 승격 조건(판정 web-ui-v02 R-6)은 브라우저 시험으로 확인한다. 개발 안내는 [`web/README.md`](web/README.md), 사용 안내는 [`docs/web-console.md`](docs/web-console.md) |
| `docs/` | 사용자 문서. 설치·운영·CLI·MCP·웹 콘솔·지원 안내. 시작은 [`docs/README.md`](docs/README.md) |
| `docs/design/` | 설계 원본. 결정 로그, PRD, 아키텍처, 보안, 구현 청사진, 설계 판정(`rulings/`) |

## 개발

- [출시 개발 계획](docs/release-plan.md) · [v0.1 공개 알파 판정표](docs/alpha-acceptance.md). 설치와 서명부터 정식 출시까지 남은 작업과 검증 기준을 정리했다.
- 검사와 시험 실행: [`docs/ci.md`](docs/ci.md). PR 검사 전체는 `make check`다.
- 현재 상태와 설계 기준: [`docs/design/README.md`](docs/design/README.md), 구현 청사진 [`docs/design/12-impl-blueprint.md`](docs/design/12-impl-blueprint.md).
- 웹 UI의 세션·서빙 규칙: [`docs/design/rulings/web-ui-v02.md`](docs/design/rulings/web-ui-v02.md).

## 라이선스

[Apache License 2.0](LICENSE). 설계 근거는 [`docs/design/11-risk-legal.md`](docs/design/11-risk-legal.md) §3.2다.
