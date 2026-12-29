# Codename

A self-hosted PaaS that manages several Docker servers and an existing k3s cluster from a single control plane. The product name is undecided; we use the code name `Codename`.

> **Status: alpha stage, not yet publicly released.** The v0.1 backend scope is implemented, but there is no stable release. Interfaces, installation steps and defaults can still change. Most documentation is available only in Korean; the pages translated into English are listed below, and links to pages that have no English edition point to the Korean original.

## English documentation

| Page | Content |
|---|---|
| [Quickstart](quickstart.md) | Verify a signed package and use the CLI wizard through Hello deployment and rollback |
| [Single-host control plane installation](control-plane-install.md) | Install the four roles and choose bundled or external PostgreSQL 18 |
| [First administrator registration and resume](first-admin.md) | Set up the first administrator and MFA with the setup token |
| [Administrator passkeys](passkeys.md) | Register and revoke keys, verify individual actions and recover after device loss |
| [OIDC sign-in](oidc.md) | Register a provider, map existing accounts, restrict password sign-in and retain emergency access |
| [Node installation](node-install.md) | Install and register a node agent |
| [Server status and resource history](fleet-observability.md) | Inspect recent CPU, memory, disk and network readings, gaps and session changes |
| [First deployment](first-deployment.md) | Deploy the first application |
| [Web console](web-console.md) | Manage infrastructure, review changes and recover deployments |
| [PostgreSQL and Compose](data-workloads.md) | Configure a private database, deploy a service group and restore data |
| [Development app templates](app-templates.md) | Review and apply plans for PostgreSQL, Uptime Kuma and Umami |
| [Node backup schedules](workload-backup-schedule.md) | Review daily jobs, resume uploads and test restores |
| [GitHub PR previews](pr-previews.md) | Configure intake, dedicated file secrets, deployment and cleanup |
| [Preview access and sharing](preview-access.md) | Set up a dedicated edge, open a deployed PR and revoke links |
| [Notifications](operation-notifications.md) | Send alerts to an approved webhook or Discord channel |
| [Project readers](project-members.md) | Register an account, issue and accept a one-time invitation, review and revoke access |
| [Hello example](hello.md) | Verify two releases over HTTPS and roll back to the original revision |
| [OCI approval](oci-approval.md) | Sign the reviewed image digest and attach the approval in CI |
| [OCI public key registration](oci-trust-install.md) | Verify the independent key binding and reload the worker and API |
| [CLI](cli.md) | The `codename` command line |
| [MCP](mcp.md) | The `codename` MCP server for AI clients |
| [Recovery](recovery.md) | Recovery procedures |

## Korean-only pages

These pages have no English edition yet.

- [Concepts](../concepts.md)
- [Upgrade](../upgrade.md)
- [Support](../support.md)
- [FAQ](../faq.md)

## Repository layout

The backend, the frontend and the design documents live in one repository. The Go module (`github.com/codename-dev/codename`) is the repository root.

| Path | Content |
|---|---|
| `cmd/`, `internal/` | Go backend. The control plane `codename-server`, the node agent `codename-agent`, and the CLI/MCP `codename` |
| `api/` | REST (OpenAPI 3.1) and agent (protobuf) contracts, and code generation |
| `db/` | PostgreSQL migrations and sqlc queries |
| `deploy/` | systemd units, role accounts, Helm chart, installation scripts |
| `test/` | Integration, contract and E2E tests |
| `scripts/`, `tools/` | Lab and release scripts, pinned development tools |
| `web/` | The React/Vite console is embedded in `codename-server` and served from the management origin. It supports reviewed changes and [administrator passkeys](passkeys.md). See the [development guide](../../web/README.md) and [web console guide](web-console.md). |
| `docs/` | Installation, operations, CLI and MCP guides |
| `docs/en/` | English edition of the core user guides |
| `docs/design/` | Design sources: decision log, PRD, architecture, security, implementation blueprint, design rulings (`rulings/`). Korean only |

## Development

- Running checks and tests: [`docs/ci.md`](../ci.md) (Korean). The full PR check is `make check`.
- Current status and design baseline: [`docs/design/README.md`](../design/README.md) (Korean), implementation blueprint [`docs/design/12-impl-blueprint.md`](../design/12-impl-blueprint.md) (Korean).
- Session and serving rules of the web UI: [`docs/design/rulings/web-ui-v02.md`](../design/rulings/web-ui-v02.md) (Korean).

## License

[Apache License 2.0](../../LICENSE). The rationale is in [`docs/design/11-risk-legal.md`](../design/11-risk-legal.md) §3.2 (Korean).
