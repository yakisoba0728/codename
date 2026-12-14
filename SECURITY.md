# Security Policy

Codename is a self-hosted PaaS whose control plane and node agents hold deployment credentials, so we treat security reports as the highest-priority work. 한국어로 신고해도 됩니다. 아래 영문 안내와 같은 절차를 적용합니다.

## Supported versions

Codename is in **alpha** (v0.1 line). Alpha builds are not recommended for production use.

| Version | Supported |
|---|---|
| Latest `v0.1.x` alpha tag | Yes — security fixes land here |
| Older alpha tags | No — upgrade to the latest tag |
| `nightly` builds and `main` | No — no support level; reports are still welcome |

Once a stable line exists, security patches ship for the current release (N), and High/Critical fixes are backported to N-1 only (D-036). This table will be updated with each release; the authoritative list of supported tags is the one pinned in the release notes.

## Reporting a vulnerability

**Do not open a public issue, discussion, or pull request for a suspected vulnerability.**

1. **Preferred — GitHub private vulnerability reporting.** Go to the repository's **Security** tab → **Report a vulnerability**
   (<https://github.com/yakisoba0728/codename/security/advisories/new>). This opens a private advisory where we coordinate impact, mitigation, and the fix with you.
2. **Fallback — email.** If you cannot use GitHub, write to **「사용자 확인 필요: 보안 연락처 이메일 주소」**. Include the same information as below. If you want encryption, ask for a key in a first message that contains no technical details.

### What to include

Send the minimum evidence that shows the impact:

- Affected version or tag, OS and CPU, runtime (Docker / k3s), and topology (control plane and node count).
- The component involved (control plane, agent, CLI/MCP, web console, installer or update path).
- Steps to reproduce, or a proof of concept that targets only an installation you own.
- What an attacker gains and which trust boundary is crossed.

**Remove before sending:** real secrets, tokens, private keys, customer data, internal hostnames and domains, and full configuration files. Use synthetic values. `codename support-bundle` produces a sanitized local summary; see [docs/local-diagnostics.md](docs/local-diagnostics.md). Do not attach anything you have not reviewed.

## What to expect

These are targets, not a service-level agreement.

| Step | Target |
|---|---|
| Acknowledgement of your report | within 2 business days |
| Initial impact assessment and next update | within 7 days |
| Fix for Critical severity | 7 days |
| Fix for High severity | 30 days |

An urgent report (for example, remote unauthenticated access or key compromise) takes priority over everything else once we confirm it. Business days follow the maintainers' KST weekday calendar.

We coordinate disclosure with you. When a fix ships, we publish a signed advisory with affected versions, the fixed version, the minimum safe version (`minSafeVersion`), and what operators should do. CVE identifiers are requested through GitHub's CNA where applicable. You choose whether to be credited in the advisory.

There is no bug bounty at this stage (D-033). We offer coordinated disclosure and optional credit. If a bounty is introduced later, its period, scope, reward table, and rules will be announced before it starts.

## Scope

In scope — installations you own, or have written permission to test, running a supported tag:

- The control plane (`codename-server`) and its management API, including authentication, MFA, tokens, and authorization boundaries.
- The **web console** served by the control plane (session handling, CSRF/XSS, the embedded bundle).
- The **agent protocol** between control plane and node agent (`codename-agent`): the outbound mTLS gateway, enrollment, node identity, secret delivery, and operation envelopes.
- The CLI and the MCP server (`codename`, including `codename mcp serve`): AI token scope, plan/apply approval, and prompt-injection paths that lead to unapproved changes.
- The install and update supply chain: release signing, TUF metadata, digest verification, installer scripts.
- Official catalog and template validation.
- Tunnel and private-access integrations as configured by Codename (Cloudflare Tunnel, Tailscale), including accidental exposure of the management interface.

Out of scope:

- Other people's servers, any public demo or production Cloud service, and anything you do not own or have written permission to test.
- Denial of service through traffic flooding, social engineering, and access to other users' data.
- Vulnerabilities in upstream software (Docker, k3s, Traefik, PostgreSQL, and so on). Report those to the upstream maintainers; tell us if the impact crosses a Codename boundary and we will assess that part.
- Findings that need root on the control plane host, or an already compromised operator account, without crossing a Codename trust boundary.

「사용자 확인 필요: 설계에 안전 항만(safe harbor) 문구가 없다. 선의의 연구를 법적 조치 대상으로 삼지 않겠다는 약속을 넣을지 사용자가 정해야 한다.」

## 한국어 안내

- 지원 버전은 알파 `v0.1.x` 최신 태그뿐이며, 운영 사용은 권장하지 않습니다.
- 취약점은 공개 이슈로 올리지 말고 GitHub의 **Security → Report a vulnerability**로 비공개 신고해 주세요. 대체 경로는 「사용자 확인 필요: 보안 연락처 이메일 주소」입니다.
- 접수 확인은 영업일 2일 이내, 초기 영향과 다음 업데이트는 7일 이내를 목표로 합니다. 수정 목표는 Critical 7일, High 30일이며 SLA가 아닙니다.
- 신고서에서 시크릿·토큰·고객 데이터·내부 도메인을 제거해 주세요. 현재는 버그 바운티가 없고, 조율 공개와 선택형 크레딧을 운영합니다.
