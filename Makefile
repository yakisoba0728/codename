# 빠른 검사(check)는 PR마다, 실환경 시험(test-*)은 필요할 때와 출시 전에 실행한다. 자세한 내용은 docs/ci.md.
.DEFAULT_GOAL := check
SHELL := bash
.SHELLFLAGS := -euo pipefail -c

export GOWORK := off
export GOTOOLCHAIN := local
BLUEPRINT_DIR ?= $(abspath docs/design/blueprint)
export BLUEPRINT_DIR

TOOL := ./scripts/lab/install-tool
SUITE_RUNNER := python3 -I scripts/lab/suite.py
TAGS := integration,e2e,deploy,cpperformance,k3s_inventory
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: help check lint vet build test arch-lint generate check-generated check-contracts vuln \
	web-dist check-web-dist sync-postgres gen-sql test-suite test-postgres test-docker test-k3s test-build test-e2e test-release \
	test-migrations-equivalence release-local-candidate release-preflight

help: ## 타깃 목록
	@grep -E '^[a-z][a-zA-Z0-9_% -]*:.*## ' $(MAKEFILE_LIST) | sed -E 's/^([^:]+):.*## (.*)/\1\t\2/' | \
		awk -F'\t' '{printf "  %-28s %s\n", $$1, $$2}'
	@echo; $(SUITE_RUNNER) --list

## PR 검사

check: lint vet build test arch-lint check-generated ## PR 검사 전체 (CI와 같은 순서)

lint: ## gofmt·golangci-lint (통합 시험 태그 포함)
	@files=$$(git ls-files -z '*.go' | xargs -0 gofmt -l); test -z "$$files" || { echo "$$files"; echo 'gofmt 필요'; exit 1; }
	@lint=$$($(TOOL) golangci-lint); "$$lint" run ./... && \
		"$$lint" run --build-tags=$(TAGS) --enable-only=depguard,forbidigo ./...

vet: ## go vet (통합 시험 태그 포함)
	go vet ./...
	go vet -tags=$(TAGS) ./...

build: ## 모든 패키지와 세 바이너리 빌드
	CGO_ENABLED=0 go build -trimpath ./...
	CGO_ENABLED=0 go build -trimpath -tags=$(TAGS) ./...
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/ ./cmd/...

test: ## 단위 시험 (-race)
	go test -race -count=1 ./...

arch-lint: ## 패키지 의존 방향과 배포 바이너리 전이 의존
	@arch=$$($(TOOL) go-arch-lint); GOFLAGS=-tags=integration "$$arch" check --arch-file .go-arch-lint.yml
	CGO_ENABLED=0 python3 -I tools/quality/binary-deps.py

web-dist: ## 웹 번들을 다시 빌드해 internal/cp/webui/dist와 dist.sha256 갱신 (web/src나 package-lock.json을 바꾼 커밋마다)
	cd web && npm ci --ignore-scripts && npm run build && node scripts/embed-dist.mjs

check-web-dist: ## web/dist(방금 빌드한 결과)가 커밋된 internal/cp/webui/dist와 같은지 (Node 필요, CI web 잡이 사용)
	cd web && node scripts/embed-dist.mjs --check

generate: ## OpenAPI·protobuf·sqlc 생성물 갱신
	api/generate.sh
	test/integration/postgres/sqlc generate

check-generated: ## 생성물이 원본과 일치하는지 확인
	api/generate.sh --check
	BLUEPRINT_SOURCE=pinned db/migrations/sync-blueprint check
	test/integration/postgres/sqlc check

check-contracts: ## OpenAPI·protobuf 호환성과 계약 대조 (수동)
	test/contract/check.sh --contracts-only

vuln: ## govulncheck (주간 예약 실행과 같은 검사)
	@scanner=$$($(TOOL) govulncheck); "$$scanner" ./...

sync-postgres: ## 설계 원천에서 이관본과 sqlc 생성물 갱신
	db/migrations/sync-blueprint sync
	test/integration/postgres/sqlc generate

gen-sql: ## sqlc 생성물 갱신
	test/integration/postgres/sqlc generate

## 실환경 시험 (수동·출시 전)

test-suite: ## 실환경 suite 하나 실행: make test-suite SUITE=pg [RUN=정규식]
	$(SUITE_RUNNER) "$${SUITE:?SUITE를 지정하세요 (make help)}" $(if $(RUN),--run '$(RUN)')

test-postgres test-docker test-k3s test-build test-e2e: test-%: ## 그룹 안의 suite를 차례로 실행
	@failed=(); for suite in $$($(SUITE_RUNNER) --groups $*); do \
		$(SUITE_RUNNER) "$$suite" || failed+=("$$suite"); done; \
		if (( $${#failed[@]} )); then echo "실패: $${failed[*]}"; exit 1; fi

test-migrations-equivalence: ## 고정 초기 DDL과 전체 Goose 이관 결과 비교
	@goose=$$($(TOOL) goose); BLUEPRINT_SOURCE=pinned CN_TEST_GOOSE="$$goose" db/migrations/sync-blueprint equivalence-all

test-release: ## 출시 전 전체 실환경 시험 (모든 그룹)
	@failed=(); for group in postgres docker k3s build e2e; do \
		$(MAKE) --no-print-directory test-$$group || failed+=("$$group"); done; \
		$(MAKE) --no-print-directory test-migrations-equivalence || failed+=(equivalence); \
		if (( $${#failed[@]} )); then echo "실패한 그룹: $${failed[*]}"; exit 1; fi

## 출시·성능

release-preflight: ## 외부 의존성·로컬 캐시와 UTC 역행 점검 (관찰 70초)
	@python3 -I scripts/lab/alpha-preflight.py

release-local-candidate: ## 고정 SHA에서 로컬 서명 후보 빌드
	@./scripts/release/local-candidate.sh "$${CANDIDATE_SHA:?CANDIDATE_SHA에 40자리 커밋 SHA를 지정하세요.}"

test-perf-%: ## 성능 측정 (edge, dind, cp, queue, revocation, k3s-gateway, k3s-ingress, mixed)
	@umask 022 && python3 -E -B test/e2e/run_performance.py $*
