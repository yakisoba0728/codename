# Codename

Docker 서버 여러 대와 기존 k3s 클러스터를 하나의 컨트롤 플레인으로 다루는 셀프호스팅 PaaS. 제품명은 미정이며 코드명 `Codename`을 쓴다.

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
| `web/` | 웹 UI(v0.2, React·Vite 골격). 아직 개발 도구이며, 출시 조건(판정 web-ui-v02 R-6)을 채우면 빌드 결과를 `codename-server`에 내장해 관리 출처에서 제공한다. 안내는 [`web/README.md`](web/README.md) |
| `docs/` | 설치·운영·CLI·MCP 안내 |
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
