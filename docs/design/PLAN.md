# (이전됨)

진행 기록은 루트의 `PROGRESS.md`로 옮겼다. 이 파일은 02:05~03:10 초기 계획 사본이며 더 이상 갱신하지 않는다.

# 야간 자율 진행 계획 (2026-12-03 02:05 시작, 약 5시간)
지시: 끝까지 진행 + 자체 QA. 모델 비율 Claude(Opus 5.5 max) 1 : GPT(6.2 Sol max) 3.

## 1단계 리뷰 (review/)
- [x] 00-brief.md 공통 브리프 (오케스트레이터)
- [x] 01-team-comparison.md — GPT 완료 02:30 (결정 후보 64건)
- [x] 02-consistency-claude.md — GPT 완료 02:35 (108건, 차단 14)
- [x] 03-consistency-gpt.md — GPT 완료 02:25 (65건, 차단 4)
- [x] 04-competitive-coverage.md — GPT 완료 02:33 (경쟁 20종·기능 139·Top30)
- [x] 05-security-regression.md — GPT 완료 02:19 (SEC-REQ 27, PostgreSQL 기본 제안)
- [x] 06-effort-estimate.md — GPT 완료 02:27 (권고 MVP P50 64주, 공개 알파 55주)
- [x] design/05-ux.md — Claude UX 완료 02:11 (3,610줄)
- [x] design/07-migration-templates.md — Claude 마이그레이션 완료 02:03

## 2단계 결정 (final/)
- [~] 00-decisions.md — Claude E 실행 중(02:13 시작, 리뷰 완성 시 steer 필요)

## 3단계 통합 설계 (final/, 결정 로그 기준)
- [ ] 01-prd.md (통합 기능 백로그) — GPT
- [ ] 02-architecture.md — GPT
- [ ] 03-security.md (+SEC-REQ) — GPT
- [ ] 04-business.md + 08 네이밍 결론 — GPT
- [ ] 05-ux.md + 07-migration-templates.md — GPT
- [ ] 06-quality-release.md — GPT
- [ ] 09-mvp-plan.md (F: WBS·주간 일정) — GPT

## 4단계 QA
- [ ] QA 교차 검증 GPT ×2, 최종 레드팀 Claude ×1 → review/qa-*.md
- [ ] 수정 반영
- [ ] final/README.md 아침 요약 (오케스트레이터)

목표 비율: Claude 4~5 (UX, 마이그레이션, E, 최종 QA[, 1]) : GPT 13~15

## 5단계 후속 (사용자 허용: 끝난 뒤 추가 계획·구현 세부 설계 진행 가능, 코드 구현은 아님)
후보: 구현 세부 설계(DB 스키마·API 명세·에이전트 프로토콜 메시지 정의·디렉터리 구조), 출시/커뮤니티 계획(런치 체크리스트, 문서 사이트 IA), 위험 레지스터, 법무·상표 체크리스트
※ 모델 비율 1:3은 이 야간 작업 동안만. 사용자 기상 후엔 다시 모델 물어봄.
- [x] 10-launch-community.md — GPT 완료 (문서 경로 100, 콘텐츠 26주, MCP·터널 반영; 신규기능 공개주차 미확정 → 결정 로그 확정 후 보정)
- [x] 11-risk-legal.md — GPT 완료 (위험 24, 체크리스트 15, Nodtug 1순위, Apache-2.0+DCO)

- [~] review/07-tech-verification.md — GPT (라이브러리·외부 API 최신 검증, 청사진 입력)

## 6단계 백엔드 구현 (사용자 지시 02:45, 약 10시간 자율)
- 계획·QA 포화 후 착수. 프론트엔드 없음. 백엔드 + CLI, Docker·k3s 동시
- 구현: GPT 6.2 Sol xhigh 병렬 / 검증: Opus 5.5 max, 라운드 N 검증 ∥ 라운드 N+1 구현
- 저장소: ./backend (git) + 비공개 GitHub push. 임시 결정·코드명 사용
- 테스트: 호스트 k3s v1.37.2 설치됨(traefik/servicelb 비활성, KUBECONFIG=/etc/rancher/k3s/k3s.yaml), Docker 29
- 품질 원칙(02:50): 깊게 구현·엄격 검증, 속도보다 품질. 코드 전에 구조(패키지·인터페이스·공통 모듈) 먼저 고정 → 그에 맞춰 작성·수정. 중복 코드·과잉 주석 금지(검증 항목에 포함)

## 전체 단계 구조 (02:55 확정, 사용자에게 보고함)
P0 조사 ✅ → P1 팀별 설계 ✅ → P2 교차 리뷰 ✅ → **P3 결정 로그 ⏳** → P4 통합 설계 → P5 설계 QA 루프 → P6 구현 청사진 → P7 구현 라운드 R0~R6 → P8 아침 보고
- 공통 사이클: 계획(오케스트레이터) → 작성/구현 → 독립 검증(다른 모델, 작성자 요약 안 줌) → 수정(같은 작성자 스레드) → 재검증(바뀐 부분) → 확정
- P5 종료 조건: 차단·높음 0, 새 중간 ≤3 → 포화
- P7 라운드: R0 뼈대·공통모듈·게이트 / R1 DB·인증권한·API골격 / R2 에이전트 프로토콜·mTLS·서명작업·큐 / R3 Docker∥k3s 어댑터·라우팅 / R4 빌드·배포·롤백·PlacementGroup / R5 시크릿·도메인TLS·로그·백업 / R6 CLI·e2e·하드닝
- P7 게이트: build·vet·staticcheck·golangci-lint(dupl 포함)·import 경계·test -race·govulncheck·gosec·실제 Docker/k3s 통합 시험
- 파이프라인: Rn 검증 ∥ Rn+1 구현(동결된 인터페이스에만 의존). 구현자는 worktree 분리·패키지 소유권 분리

## 사용자 추가 요구 (03:00) → 결정 로그 D-046/D-047로 반영 지시함
- API·CLI·MCP 3종 공식 지원(기능 동등, MCP 쓰기는 plan→apply·범위 토큰·감사·시크릿 읽기 금지)
- Cloudflare Tunnel·Tailscale 터널/사설망 자체 지원 + DNS 자동 설정
- 구현 라운드 반영: R5에 터널·DNS 공급자, R6에 CLI+MCP 서버(같은 API 계약 위 얇은 표면)
