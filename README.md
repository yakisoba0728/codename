# Codename

Docker 서버 여러 대와 기존 k3s 클러스터를 하나의 컨트롤 플레인으로 다루는 셀프호스팅 PaaS. 제품명은 미정이며 코드명 `Codename`을 쓴다.

## 시작하기

알파(v0.1) 단계이며 운영 사용은 권장하지 않는다. 지원 범위와 로드맵은 [`docs/README.md`](docs/README.md#지원-범위와-로드맵)에 있다.

- [문서 시작 페이지](docs/README.md): 제품 소개, 지원 범위, 읽는 순서
- [빠른 시작](docs/quickstart.md): 설치 → 첫 관리자 → 서버 추가 → 첫 앱 → 도메인·TLS → 로그
- [개념](docs/concepts.md): 조직·프로젝트·환경·앱, 릴리스, 계획과 승인, AI·MCP 안전장치
- [웹 콘솔](docs/web-console.md), [CLI 사용법](docs/cli.md), [MCP 사용법](docs/mcp.md)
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
| `web/` | 웹 콘솔(v0.2, React·Vite). 조회 전용이며 변경은 CLI·MCP로 한다. 빌드 결과를 `codename-server`에 내장해 관리 출처에서 제공한다. 승격 조건(판정 web-ui-v02 R-6)은 브라우저 시험으로 확인한다. 개발 안내는 [`web/README.md`](web/README.md), 사용 안내는 [`docs/web-console.md`](docs/web-console.md) |
| `docs/` | 사용자 문서. 설치·운영·CLI·MCP·웹 콘솔·지원 안내. 시작은 [`docs/README.md`](docs/README.md) |
| `docs/design/` | 설계 원본. 결정 로그, PRD, 아키텍처, 보안, 구현 청사진, 설계 판정(`rulings/`) |

## 사용 안내

- 설치 순서: [컨트롤 플레인](docs/control-plane-install.md), [첫 관리자](docs/first-admin.md), [노드](docs/node-install.md), [첫 앱 배포](docs/first-deployment.md).
- 공인 IP 없이 쓰기(알파 `preview`): [사설 접속과 터널 선택](docs/private-networking.md), [Cloudflare Tunnel로 앱 공개](docs/cloudflare-tunnel.md), [Tailscale로 서버 연결·관리](docs/tailscale.md).

## 개발

- 검사와 시험 실행: [`docs/ci.md`](docs/ci.md). PR 검사 전체는 `make check`다.
- 현재 상태와 설계 기준: [`docs/design/README.md`](docs/design/README.md), 구현 청사진 [`docs/design/12-impl-blueprint.md`](docs/design/12-impl-blueprint.md).
- 웹 UI의 세션·서빙 규칙: [`docs/design/rulings/web-ui-v02.md`](docs/design/rulings/web-ui-v02.md).

## 라이선스

[Apache License 2.0](LICENSE). 설계 근거는 [`docs/design/11-risk-legal.md`](docs/design/11-risk-legal.md) §3.2다.
