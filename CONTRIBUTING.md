# Contributing to Codename

Thanks for helping. Codename is a self-hosted PaaS: a Go control plane (`codename-server`), a node agent (`codename-agent`), a CLI/MCP server (`codename`), and a React web console in `web/`. It is licensed under [Apache-2.0](LICENSE).

The project language is English for code, commit messages, issues, and pull requests on the public surface. The design documents under `docs/design/` and user guides under `docs/` are written in Korean; you can open issues and PRs in Korean too. 한국어 기여 환영합니다 — 아래 [한국어 요약](#한국어-요약)을 참고하세요.

By taking part you agree to the [Code of Conduct](CODE_OF_CONDUCT.md). Never report vulnerability details in a public issue: see [SECURITY.md](SECURITY.md).

## Where to start

- **Questions and ideas:** GitHub Discussions are not enabled yet (TODO(owner): enable them or name another channel). Until then, propose ideas with the feature request form and see [SUPPORT.md](SUPPORT.md) for what is available.
- **Bugs:** open an issue with the bug report form. Attach only locally sanitized output and synthetic examples (see [Sanitize before you share](#sanitize-before-you-share)).
- **First pull request:** documentation fixes, verification-matrix gaps, and templates are good first contributions. `good first issue` items list a completion condition and how to verify it.
- **Large changes:** discuss the design first in a feature request issue, then send the PR that changes the contract together with its tests and docs.

## Development setup

Requirements: Go (the toolchain pinned in `go.mod`; CI uses `GOTOOLCHAIN=local`), `make`, Python 3 for the lab scripts, and Docker for real-environment suites. Node (the exact version in `web/.nvmrc`) is only needed when you touch `web/`.

```sh
export GOWORK=off GOTOOLCHAIN=local
make check          # everything a PR check runs: lint vet build test arch-lint check-generated
make help           # all targets and the real-environment suite list
```

`make check` is the same sequence CI runs on every pull request. Details, including the three CI tiers, are in [docs/ci.md](docs/ci.md) (Korean).

| Gate | Command | When |
|---|---|---|
| Format and lint | `make lint` | every change |
| Vet | `make vet` | every change |
| Unit tests (`-race`) | `make test` | every change |
| Package boundaries | `make arch-lint` | every change; rules live in `.go-arch-lint.yml` |
| Generated files | `make check-generated` | after touching `api/`, `db/`, or sqlc queries; regenerate with `make generate` |
| API contracts | `make check-contracts` | when you change OpenAPI or protobuf |
| Web checks | `cd web && npm ci --ignore-scripts && npm run check && npm run build` | when you touch `web/` |
| Embedded web bundle | `make web-dist` | in the **same commit** that changes `web/src` or `web/package-lock.json` |

Rules worth knowing before you push:

- `internal/cp/webui/dist/` and `dist.sha256` are generated. Never edit them by hand.
- New Go modules need a reason, alternatives, maintenance status, and license in the PR, and an entry in [DEPENDENCIES.md](DEPENDENCIES.md), which holds the license allowlist. [docs/design/11-risk-legal.md](docs/design/11-risk-legal.md) lists the forbidden licenses for shipped binaries. New modules need maintainer approval.
- Real-environment suites (PostgreSQL, Docker, k3s, end to end) run on demand and before releases, not on every PR: `make test-suite SUITE=pg`, `make test-postgres`, and so on (`docs/ci.md`). Add a new integration test package to the suite table in `scripts/lab/suite.py`.
- Documentation-only PRs skip the Go checks; `ci-ok` is the single required check.

## Commits and pull requests

- **Commit messages:** English [Conventional Commits](https://www.conventionalcommits.org/): `type(scope): summary` such as `fix(agent): report cancellation, not EOF, on a canceled session`. Explain the why in the body. Keep commits small and each one green.
- **Code comments:** English and sparing; say why, not what.
- **PR body:** the template asks for a summary, the changes, and how you verified them (the template is in Korean, English is fine too).
- **Tests and docs move with the change.** A behavior or contract change updates its tests and the affected guide in the same PR.
- Keep the PR focused. Unrelated cleanups go in separate PRs.

### Sign-off (DCO, recommended)

We recommend a [Developer Certificate of Origin 1.1](https://developercertificate.org/) sign-off on every commit to code, docs, or templates. No automated check enforces it today, and the policy is still pending the owner's decision (D-002):

```sh
git commit -s -m "fix(cp): reject expired enrollment tokens"
```

This appends `Signed-off-by: Your Name <you@example.com>`, using a real name and an email (a GitHub noreply address is fine) that you are happy to see in public history. You keep your copyright; there is no CLA and no copyright assignment.

To fix commits that are missing it:

```sh
git commit --amend -s --no-edit          # last commit
git rebase --signoff main                # every commit on your branch
git push --force-with-lease
```

### Third-party and AI-assisted contributions

You are responsible for everything you submit. Code, text, or templates from a third party, an employer, or an AI assistant must have a source and terms you have verified and are allowed to submit under Apache-2.0. State the origin and license of third-party material in the PR. Do not paste generated output you have not read, run, and understood.

## How design rulings work

The design documents in [docs/design/](docs/design/README.md) are the source of truth: the decision log (`00-decisions.md`), PRD, architecture, security, and the implementation blueprint (`12-impl-blueprint.md`). Behavior that contradicts a recorded decision is a bug in either the code or the decision.

- When code and a decision disagree, or a decision is silent, a **ruling** settles it. Rulings live in [docs/design/rulings/](docs/design/rulings/) as dated documents with the basis, the conclusion, and what it affects.
- Propose a ruling in a PR that changes the document and the code together, or open an issue first for anything larger.
- Breaking compatibility, changing the free/paid boundary, and changing the data or permission model go through a **public RFC** with a 14-day comment period. The decision, its reasons, the comments, and the version it takes effect in are recorded.
- Urgent security fixes are handled privately and documented after coordinated disclosure.

Maintainers hold final responsibility for releases, merges, and security disclosure. Area reviewers are appointed from contributors with verified contributions and review experience over the last 90 days.

## Templates and translations

- **Templates:** a template proposal states upstream, license, maintainer, image origin, required ports and permissions, expected resources, and the storage, update, and restore path. Automated checks for schema and rendering, source and license, and image digest and SBOM policy are planned together with the official templates (v0.4); today a human review checks them along with the runtimes and CPU architectures you actually tested.
- **Translations:** record the source document's version or commit and keep terminology consistent (`Codename`, `codename`, runtime names, code blocks, links). One source path per PR.

## Sanitize before you share

Issues and PRs are public. Never include secrets, tokens, private keys, customer data, internal domains, or full configuration files. `codename support-bundle` prints a locally sanitized summary and sends nothing; review it before attaching ([docs/local-diagnostics.md](docs/local-diagnostics.md)).

## 한국어 요약

- 커밋 메시지는 영어 Conventional Commits(`type(scope): summary`)로 쓰고, 커밋마다 `git commit -s`로 DCO 1.1 `Signed-off-by:`를 남기기를 권장합니다(아직 자동 검사나 필수 조건은 아닙니다). CLA는 없습니다.
- PR 전에 `make check`를 실행합니다. `web/src`나 `package-lock.json`을 바꾸면 같은 커밋에서 `make web-dist`로 내장 번들을 갱신합니다. 자세한 내용은 [docs/ci.md](docs/ci.md)입니다.
- 설계 원본은 `docs/design/`입니다. 결정과 다른 동작이나 공백은 `docs/design/rulings/`의 판정으로 정리하고, 호환성 단절·무료/유료 경계·데이터/권한 모델 변경은 14일 공개 RFC를 거칩니다.
- 제3자·AI 보조 결과물도 출처와 라이선스를 확인한 뒤에만 제출합니다. 공개 이슈와 PR에는 시크릿·내부 도메인·고객 데이터를 넣지 마세요. 취약점은 [SECURITY.md](SECURITY.md)의 안내에 따라 신고합니다.
- 이슈와 PR은 한국어로 써도 됩니다.
