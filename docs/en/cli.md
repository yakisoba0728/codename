# Using the Codename CLI

> Example conventions: in a ` ```console ` block, a line that starts with `$ ` is a command, and everything up to the next `$ ` line is all the output that command leaves in the terminal. A trailing `2>&1` at the end of a command shows stderr too, and `; echo $?` appends the exit code. All blocks continue from the top as one shell session, and [`test/contract/cli/docs_test.go`](../../test/contract/cli/docs_test.go) runs them against a fake management server and compares them character for character. CI runs the Korean original, [`docs/cli.md`](../cli.md). The output on this page comes from the same session run with an English locale and is not checked by CI.

The alpha `codename` is a CLI for people and automation that calls the management API directly. For the local server that AI clients use, see [Using MCP](mcp.md#running).

To connect an app to a database or deploy multiple services, see [Deploy PostgreSQL and Compose, recover application data](data-workloads.md). The guide also covers backups on the workload node and recovery from S3 to a new target.
[Development app templates](app-templates.md) explains how to preview pinned PostgreSQL, Uptime Kuma and Umami examples, check the node and references, and plan a new app.
For daily capture and transfer retries, see [Schedule application backups on a Docker node](workload-backup-schedule.md) for `codename-agent backup schedule`, `run` and `status`.

If you are new, read the [quickstart](../quickstart.md) and [concepts](../concepts.md) (Korean) first. On a new environment, go through [control plane installation](control-plane-install.md), [first administrator registration](first-admin.md) and [node installation](node-install.md). [Deploying your first OCI app](first-deployment.md) lets you follow along from declaration to rollback. During operation, refer to [recovery rehearsal and cutover](recovery.md), [server status and resource history](fleet-observability.md), and, in Korean, [app logs](../workload-logs.md), [operation notifications](../operation-notifications.md), [local diagnostics](../local-diagnostics.md), [per-error-code remedies](../problems.md) and [Operation list and dispatcher measurements](../research/backend-scaling.md). The installation and upgrade order and constraints are summarized in [backend integration operations readiness](../research/backend-integration.md), and the status at the time of research and follow-up proposals in [backend capability comparison and expansion order](../research/backend-capability-research.md) (both Korean).

## Connection settings

The precedence of settings is flag > `CODENAME_*` environment variable > stored context > default.

| Environment variable | Flag | Meaning |
|---|---|---|
| `CODENAME_SERVER` | `--server` | Management HTTPS origin. Accepts only `https://host[:port]`; a path, query or user info is rejected |
| `CODENAME_TOKEN` | none | Credential. When this value is used, `CODENAME_SERVER` must equal the origin actually connected to |
| `CODENAME_ORG`, `CODENAME_PROJECT`, `CODENAME_ENVIRONMENT` | `--org`, `--project`, `--environment` | Default organization, project and environment UUIDs. Flags such as a command's `--org-id`, and positional arguments, take precedence |
| `CODENAME_CONTEXT` | `--context` | Stored context name |
| `CODENAME_OUTPUT` | `-o`, `--output` | Output format `table` (default), `json`, `yaml`, `ndjson` |
| `CODENAME_NONINTERACTIVE=1` | `--non-interactive` | Do not use confirmation prompts |
| `CODENAME_CA_FILE` | none | Absolute path of a private CA PEM. Specify together with `CODENAME_SERVER` |
| `LC_ALL`, `LC_MESSAGES`, `LANG` | `--lang` | Korean if it starts with `ko`; English messages otherwise |

`CODENAME_TOKEN` is injected from a protected environment such as a CI secret store, and is already present in the example session below. If the origin or organization conflicts with the stored context or credential, the command ends with `E-CLI-001` (exit 2) before any network call.

```console
$ export CODENAME_SERVER=https://manage.codename.example
$ export CODENAME_ORG=00000000-0000-4000-8000-000000000001
$ export CODENAME_PROJECT=00000000-0000-4000-8000-000000000002
$ export CODENAME_ENVIRONMENT=00000000-0000-4000-8000-000000000003
$ export LANG=en_US.UTF-8
```

### Stored contexts

In `codename/contexts.json` in the user configuration directory (default `~/.config/codename/contexts.json` on Linux), each context name holds `server`, `organization`, `project`, `environment`, `output`, `credentialRef` and `caFile`. The file must be owner-only (0600) and the directory must not be writable by group or others. Check and switch with `codename context list`, `codename context show` and `codename context use <name>`. For the selected context that has a `credentialRef`, `codename context credential set` stores `CODENAME_TOKEN` in the OS keyring, taken from the `CODENAME_SERVER` and `CODENAME_ORG` that equal the context's `server` and `organization`. After that, this context uses the keyring credential without environment variables.

To check the configuration before connecting to the management API, use `codename doctor` and `codename support-bundle` from [local diagnostics and the support bundle](../local-diagnostics.md) (Korean).

### Saving a default scope

After saving a human session in the keyring, run `codename context set-scope --org-name default --project-name storefront --environment-name production` and check `codename context show`. Supply one exact name or UUID per level. The UUID flags are `--org`, `--project` and `--environment`. Each selection must resolve to one resource within its parent.

- With just `--environment-name staging`, the CLI verifies the saved organization and project again. Selecting just a project clears the environment. Selecting just an organization clears both the project and environment.
- Unset `CODENAME_TOKEN` and conflicting scope variables. To switch organizations, log in with a separate context.
- If you logged in without an organization, `defaultOrganization` stores the selected ID and preserves the original keyring account. Use a separate configuration for older clients that do not recognize this field.

## Checking the management connection

`codename status` queries `GET /api/v1/access` for the management access profile, whether it is public, the listen addresses and ports, the management TLS termination, the administrator MFA and the login rate limit state. If `publicExposure` in the response is `true`, it writes a public-exposure warning to stderr. Query the app state with `codename app status` and the human session with `codename auth status`.

```console
$ codename status 2>&1
Warning: the management endpoint is publicly exposed.
- The account-wide guessing limit is the throughput of one reserved Argon2id slot. Administrator TOTP is required for public exposure and backs up this limit.
- During a sustained attack, the owner may be unable to sign in through the public endpoint. In testing, 0 of 12 owner sign-ins succeeded during the attack.
- Users sharing a /64 share the same limit. An attacker with a /53 or larger block can rotate source keys between attempts.
- Response timing differences remain. Users behind a proxy may appear as one source and share the same limit.
FIELD                     VALUE
accessProfile             public
adminMfaConfigured        true
isolationProfile          standard
listenAddresses           ["203.0.113.10"]
listenPorts               [443,80]
loginRateLimitEnabled     true
managementOrigin          https://manage.codename.example
managementTlsTermination  local
publicExposure            true
```

## Output formats

- `table`: an object is written in two columns, `FIELD` and `VALUE`; a list in the columns `NAME`, `ID` and `STATUS`. Nested values are written as JSON.
- `json`: writes one response object on one line, in key order. The structure is the same as the OpenAPI response schema.
- `yaml`: writes the same structure as JSON in YAML.
- `ndjson`: only for `app logs` and `operation wait`. Other API commands fail with `E-CLI-001` (exit 2).

Automation should branch on JSON fields and exit codes, not on table columns or translated wording. If a credential string is mixed into a response, it is not printed and the command ends with `E-PLATFORM-001` (exit 9).

```console
$ codename org list
NAME    ID                                    STATUS
studio  00000000-0000-4000-8000-000000000001  Ready
$ codename org list -o json
{"items":[{"apiVersion":"codename.example/v1alpha1","kind":"Organization","metadata":{"createdAt":"2026-12-03T00:00:00Z","generation":1,"name":"studio","resourceVersion":"rv-1","uid":"00000000-0000-4000-8000-000000000001","updatedAt":"2026-12-03T00:00:00Z"},"spec":{},"status":{"conditions":[],"observedGeneration":1,"phase":"Ready"}}]}
```

## Reviewing and applying a plan

A change command first creates a `ChangePlan`. Review the diff, the risk and the digest with `codename plan show`, then copy `status.digest` into `codename plan apply "$PLAN" --plan-digest "$DIGEST"`. The CLI adds the required double quotes. If you already have a quoted value, pass it to `--if-match` instead. The flags are mutually exclusive. Just before applying, the plan is queried again, and if the digest differs the command ends with `E-PLAN-001` (exit 5) without sending an apply request.

```console
$ codename plan show 00000000-0000-4000-8000-000000000041
FIELD       VALUE
apiVersion  codename.example/v1alpha1
kind        ChangePlan
metadata    {"createdAt":"2026-12-03T00:00:00Z","environment":"00000000-0000-4000-8000-000000000003","generation":1,"name":"deploy-web","org":"00000000-0000-4000-8000-000000000001","project":"00000000-0000-4000-8000-000000000002","resourceVersion":"rv-1","uid":"00000000-0000-4000-8000-000000000041","updatedAt":"2026-12-03T00:00:00Z"}
spec        {"subjectRef":{"kind":"Application","uid":"00000000-0000-4000-8000-000000000042"}}
status      {"baseGeneration":7,"conditions":[],"diff":[],"digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","expiresAt":"2026-12-03T00:15:00Z","impact":"rolling","irreversible":false,"observedGeneration":1,"phase":"Ready","requiredApprovals":[],"risk":"change"}
$ codename plan apply 00000000-0000-4000-8000-000000000041 --plan-digest sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --yes --no-wait 2>&1
Review change plan 00000000-0000-4000-8000-000000000041 sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
Management origin https://manage.codename.example
Organization 00000000-0000-4000-8000-000000000001
Project 00000000-0000-4000-8000-000000000002
Environment 00000000-0000-4000-8000-000000000003
Target Application 00000000-0000-4000-8000-000000000042
FIELD       VALUE
apiVersion  codename.example/v1alpha1
kind        Operation
metadata    {"createdAt":"2026-12-03T00:00:00Z","environment":"00000000-0000-4000-8000-000000000003","generation":1,"name":"deploy-web","org":"00000000-0000-4000-8000-000000000001","project":"00000000-0000-4000-8000-000000000002","resourceVersion":"rv-1","uid":"00000000-0000-4000-8000-000000000044","updatedAt":"2026-12-03T00:00:00Z"}
spec        {"planRef":"00000000-0000-4000-8000-000000000041","subjectRef":{"kind":"Application","uid":"00000000-0000-4000-8000-000000000042"},"type":"deploy"}
status      {"conditions":[],"observedGeneration":0,"phase":"Queued"}
```

- `--wait` (the default) waits until the Operation finishes and prints the final `Operation`. `--no-wait` prints the accepted `Operation` immediately.
- If `--timeout` (default 10 minutes) is exceeded, it leaves `E-CLI-002` (exit 6) and the Operation ID. Continue tracking with `codename operation wait <Operation ID>`.
- With the default `table` output, waiting writes progress lines to stderr: one line with the Operation ID and the command to resume tracking when the wait starts, then one line per progress record with the elapsed time (`MM:SS`) and the phase (`Build step 2`). Consecutive identical phases collapse into one line, and skipped records are reported. There are no color codes or overwriting, and stdout and the exit code are unchanged. `-o json` and `-o yaml` keep stderr quiet too.
- `operation wait -o ndjson` prints the progress record one line at a time. `-o json` and `-o yaml` print the one final Operation on success. If a hold event arrives, query the Operation again to check its current state.
- If a `Failed` Operation has a registered error code, that code's exit value is used. For example, `E-BUILD-001` and `E-RUN-002` exit with 1. If there is no code or it is unknown, it exits with 8, and JSON and YAML print the received Operation as is.
- `PartiallyApplied` and `Held` end with `E-WORK-002`, and `Cancelled` with `E-WORK-003` (exit 8).
- A plan that needs someone else's approval has `status.phase` of `AwaitingApproval` and a `person` entry in `requiredApprovals`. A `skip` or `rollback` of a hold resolution created by a person is also covered. For such a plan, MFA is not asked for and no apply request is sent. The command that creates the plan prints the plan, and `plan apply` prints `E-APPROVAL-001`. Both exit with 7 and leave the plan ID, the number of approvals required and the resume command on stderr. Share the plan ID, changes and risks with the reviewer. The reviewer checks the plan ID and digest with `codename approval list` and `codename approval show "$APPROVAL"`. After approval, the original requester checks the plan again and runs `codename plan apply "$PLAN" --plan-digest "$DIGEST" --approval-ref "$APPROVAL"`.

### Resolving a held deployment

In a human session, run `codename operation show "$OP"` and check the reason, effects already applied and current `metadata.generation`. Set `GEN` to that generation, choose one of the displayed values for `RESOLUTION` and document the decision in `REASON` without credentials. Review the plan created by `codename operation resolve-held "$OP" --base-generation "$GEN" --resolution "$RESOLUTION" --reason "$REASON" --dry-run`.

A policy change rules out `retry`. A `rollback` requires a release. Both `skip` and `rollback` require another person's approval, and applying any resolution requires MFA. Restore the history on the installation host for `cp-history-regressed`. Check the operation again if its state changes.

### Changing the replica count of a running app

`codename app scale` plans a change from the target placement's `placementRef`, the current app's `baseGeneration` and the desired total replica count `replicas`. It applies to a `replicated` service with no server pinning or volume attachment. Use a different positive count to scale a running placement. For zero replicas and recovery, see [Stop and resume a Docker app](../design/rulings/docker-stop-resume.md#stop-and-resume-a-docker-app).

| Runtime | Supported range | Conditions to apply |
|---|---|---|
| Docker | Scale up or down within 1 to 32 | Each new replica needs a separate ready host. A shrink retires excess slots after removing them from the routes. To retry a partial shrink, use the latest generation and the same desired count. Eligible single-placement apps without routes can also stop at zero. |
| Kubernetes | Scale up or down within 1 to 100 | Requires one connected connector that supports replica count changes. The request is rejected if the current Revision references a secret. |

Unsupported changes are rejected before the desired state is stored. After a request is accepted, run `codename operation wait` with the returned Operation ID to check the deployment result.

## Non-interactive use

- The non-interactive CLI reads stdin only when it is designated by `--from-stdin`, `--step-up-stdin`, `--totp-stdin` or a command's separate input flag.
- Confirm a regular plan on a TTY or use `--yes`. A destructive plan must match exactly the target name the server bound to the plan. In non-interactive mode use `--confirm <target name>`.
- An apply that needs per-action MFA ends with `E-AUTH-003` (exit 3). If you have a one-time MFA proof (43 characters), pass it on stdin with `--step-up-stdin`.
- For scripts, add `--non-interactive` or `CODENAME_NONINTERACTIVE=1` and read the result with `-o json`.

```console
$ codename plan apply 00000000-0000-4000-8000-000000000041 --plan-digest sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa --non-interactive -o json; echo $?
{"code":"E-CLI-001","detail":"Required input is missing (--yes / --confirm)","retryable":false,"title":"Invalid flags, conflicting context, or missing confirmation","type":"https://docs.codename.example/problems/E-CLI-001"}
2
```

## Reading logs

`codename app logs` (short form `codename logs`) reads app logs. Give the app ID as a positional argument; the organization, project and environment come from the environment variables above. Narrow the range with `--service`, `--release-ref`, `--from` and `--until` (RFC 3339), `--limit` (1 to 1000) and `--cursor`.

- `-o json`, `yaml` and `table` give one page with `items`, `cursor` and `truncated`. For the next page, put the `cursor` value into `--cursor`.
- `-o ndjson` or `--follow` gives an NDJSON stream with one record per line. `kind` is one of `log`, `gap`, `progress`, `heartbeat` and `end`.
- If more than 8 streams per principal (64 per server) are open, the server rejects the open with `429 E-AUTH-004` and `Retry-After`. The CLI prints that too many streams are open, names the `Retry-After` seconds, exits with code 1 and does not reopen automatically. Close other `logs --follow` sessions or browser tabs and run it again.
- When `--follow` reaches the server's record-count limit or connection deadline, it continues reading with the same query conditions from the cursor of the last record it printed. The `limit` and `deadline` end records between connections are not printed.
- The resume position is updated only by a `log`, `gap` or `progress` that was printed as a whole line. `heartbeat` and `end` do not change the position. If the user cancels the follow, the exit code is 6. In automation, receive the NDJSON on standard output and the diagnostics on standard error separately.
- If the `reason` of `end` is `revoked`, it is `E-STREAM-002` (exit 3); if it is `unavailable`, or a record is cut off in the middle of a line, it is `E-PLATFORM-002` (exit 9).
- The log body is untrusted text written by the app and is held in an `entry` block with `untrusted: true`.

```console
$ codename logs 00000000-0000-4000-8000-000000000042 --limit 2 -o ndjson
{"kind":"log","cursor":"c1","at":"2026-12-03T00:00:00Z","stream":"runtime","entry":{"untrusted":true,"source":"runtime","text":"listening on :8080","truncated":false}}
{"kind":"log","cursor":"c2","at":"2026-12-03T00:00:01Z","stream":"runtime","entry":{"untrusted":true,"source":"runtime","text":"GET /healthz 200","truncated":false}}
{"kind":"end","at":"2026-12-03T00:00:01Z","cursor":"c2","reason":"complete"}
```

## Exit codes

| Exit | Meaning | Representative error codes |
|---|---|---|
| 0 | Success. With `--no-wait`, successfully accepted | |
| 1 | Request failed | `E-REQ-006`, `E-AUTH-004` |
| 2 | Invalid command or request, missing confirmation | `E-CLI-001`, `E-REQ-001` |
| 3 | Authentication or authorization | `E-AUTH-001`, `E-AUTH-002`, `E-AUTH-003`, `E-STREAM-002` |
| 4 | Target not found | `E-RES-001` |
| 5 | Conflict or failed precondition | `E-RES-002`, `E-PLAN-001` |
| 6 | Wait timed out or was interrupted | `E-CLI-002` |
| 7 | Human approval required | `E-APPROVAL-001` |
| 8 | Remote Operation failed | `E-WORK-002`, `E-WORK-003` |
| 9 | Server or connection failure | `E-PLATFORM-001`, `E-PLATFORM-002` |
| 10 | `spec diff --exit-code` found differences | |

The [error registry](../../internal/platform/errcode/registry.go) is the source of truth for the full mapping between error codes and exit codes. With `-o json` or `-o yaml` the error is written to stdout as a Problem object; with `table`, stderr gets a card with the code, cause, impact, remedy (the next command or step), and documentation URL plus the request ID; with `ndjson`, one line `code  description  documentation URL`. For the same errors from MCP tools, see [MCP error handling](mcp.md#error-handling).

```console
$ codename plan show 00000000-0000-4000-8000-000000000049 2>&1; echo $?
E-RES-001 Resource does not exist or is hidden
Cause Resource does not exist or is hidden
Impact The command could not complete
Remedy Confirm the ID in the selected environment's list; if it is not there, ask the owner to check the target and read access
Details https://docs.codename.example/problems/E-RES-001
Request 00000000-0000-4000-8000-000000000005
4
```


## Human sessions and per-action MFA

An administrator selects one project with `member invite`. The recipient uses `member accept`.
See [Invite and remove a project reader](project-members.md) for account registration, private handoff, lists and revocation.

- `auth login --from-stdin` reads JSON containing `account`, `password` and `totp`. The login session is kept in the keyring of the selected context.
- For `approval approve` and `approval deny`, pass the reviewed value using `--plan-digest "$DIGEST"` or a quoted `--if-match`. The CLI requests MFA bound to the approval ID and the plan digest.
- `token create` and `token revoke` bind the MFA to the digest of the JSON body to be sent. Save the issued token to a new private file with `--credential-file`.
- Issue an enrollment token with `token create --kind enrollment --target-kind Server --target-id <server UUID> --roles workload --ttl 2m --credential-file <new file>`. For a cluster, use `--target-kind Cluster --roles cluster-connector`. The default validity is 10 minutes, and you can specify from 1 to 10 minutes. Use the enrollment URL and the CA fingerprint from the issue response for the agent installation.
- For non-interactive MFA, specify the JSON body with `--request-file` and pass one line with the code via `--totp-stdin`. In interactive use, the CLI asks for the code on the TTY.
- A person's `secret set` and backup plans need MFA bound to the digest of the plan being applied. Even while reading input from stdin, the CLI asks for the TOTP on the controlling TTY. If there is no TTY, only create the plan and then apply it with `plan apply --totp-stdin`.
- For a separate action proof, pass JSON containing `intent` and `totp` to `auth reauth --proof-file <path> --from-stdin`. A proof file read through `--step-up-file` is deleted.
