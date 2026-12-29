# Workload node installation and reconnection

`codename-agent install` prepares the initial configuration on one Linux node and connects to an existing enrollment receiver. When the operator verifies the fingerprint and approves, the agent receives a certificate and generates the runtime `agent.env` in the same directory. `codename-agent status` reads the local state without any network connection.

**For public HTTPS, read the [Docker edge setup](../edge-install.md) (Korean) before issuing the first token.** Choose the relay image and allowed edge addresses when you generate the workload configuration. You cannot overwrite an enrolled node with a different installation configuration.

## Preparation

- To enroll a second server, choose a private IPv4 address with `--gateway-ip` during [control plane installation](control-plane-install.md). The node needs access to ports 7444 and 7443 on that address. Keep management on `127.0.0.1:7400`. Use a new server UUID and a fresh persistent state directory for each new node.
- Following the [role layout](../../deploy/roles/README.md) (Korean), set up enrollment token issuance, the signer and the gateway, and first register the server and the Docker placement target. See [creating a server and placement group](../quickstart.md#서버와-배치-그룹-만들기) (Korean) for the request and plan review steps. The node must be able to reach the enrollment HTTPS origin (default 7444) and the operational mTLS origin (default 7443).
- The node needs a verified `codename-agent` and a Linux Docker Engine. The install command only queries the version over the Unix socket. It checks for Linux and a negotiated API of 1.57 or later, using the same criteria as the runtime. Check the [Docker Engine API version table](../research/sources-node-install.md#자료-1) (Korean) and the server value in `docker version`. For example, Docker 29.10 supports 1.57. According to [Docker's Linux privilege notes](../research/sources-node-install.md#자료-2) (Korean), the `docker` group of a typical root-owned daemon has host-root-level privileges.
- Use the same dedicated account for installation and execution. It must be able to access the socket and create the state directory. Prepare the parent path in advance. The state directory must be a real directory at an absolute path with mode `0700`. Each directory on the path must be owned by root or the run account, and shared write is allowed only in sticky parent directories. Use a persistent filesystem that supports local locks and hard links. Use normalized absolute paths for the configuration and the CA, too.

## Connect a first workload with the wizard

**On the workload host**, define the `candidate` function from [the quickstart](quickstart.md#verify-the-candidate-on-both-hosts) using the same signed package and independent trust inputs. On Ubuntu 24.04 amd64 with an existing Docker Engine, `/usr/bin/docker` and `/run/docker.sock`, the installer checks Linux amd64, Engine API 1.57 or later and the existing binary, then installs only the verified `/usr/local/bin/codename-agent`.

```bash
candidate --node-only
candidate --node-only --apply
```

For a **dedicated node without Docker**, prepare iptables and a dedicated run account, then use the following command instead. Here `codename-node` is an existing non-root account with its own unshared primary group of the same name. The installer creates no accounts and changes no memberships. Docker socket access grants root-equivalent privileges on this host. Review the selected group at an interactive terminal. This mode rejects `--yes`.

```bash
candidate --node-only --fetch-docker --node-user codename-node --apply
```

Use `--docker-archive /root/docker-29.10.1.tgz` instead of `--fetch-docker` for a pre-positioned pinned archive. After interruption repeat the same command with the same package, trust inputs, account and Docker option. The engine state lives in `/var/lib/codename-node-install` and the unit is `codename-docker.service`. Prepare a separate private state directory for the agent. Use the following example only for a new path. If the path already exists, check for a previous installation first.

```bash
sudo install -d -m 0700 -o codename-node -g codename-node /var/lib/codename-node
```

**On the management host**, use the saved human scope from `codename first-run`. This example assumes a verified initial `work-initial` key and trust generation 1. Use the recorded installation UUID and actual node private IP. For a remote management PC transfer the verified public `work.pub` securely instead of using `sudo cat`. For relays, edge, rotated keys or different paths use the individual commands below.

```bash
umask 077
work=$(mktemp -d) || exit 1
sudo cat /etc/codename/work.pub > "$work/work.pub" || exit 1
codename first-run join --join-dir "$work" --installation-id "$INSTALLATION_ID" \
  --trust-generation 1 --private-address 10.0.0.12
```

The default server is `node-2`. Confirm the server plan separately from grant issuance. The wizard distinguishes the server and Docker target IDs. Before issuing the grant, compare the displayed work key fingerprint against `sudo sha256sum /etc/codename/work.pub` obtained directly from the trusted installation host.

Keep `join.json` on this host and use `node.json`, the separate `token` and public node CA for [node preparation](#2-prepare-and-enroll-on-the-node). An empty `join.json` can mean a grant was issued before the response was lost. Preserve it and check the original enrollment.

While the node waits for a result, use `codename first-run approve --join-dir "$work"` in the management terminal. Independently compare the enrollment ID, target ID and full CSR fingerprint from a trusted node terminal. Instead of typing the fingerprint, securely transfer the node's `codename-agent status --state-dir /var/lib/codename-node --json` output via an independent channel. Keep it in an owner-only `0600` file and supply `--node-status-file "$work/status.json"`. If you changed `--server-name`, use the same name for approval and subsequent reads. Proceed to [running and reconnecting](#4-running-and-reconnecting) after approval. Skip the individual issuance and approval commands below.

## 1. Issue on the management host

Use an organization operator's human session after [first login](first-admin.md#connection-profile-and-first-login)
or [CLI connection setup](cli.md#connection-settings). Set `CODENAME_ORG` to the intended organization UUID.
Verify the organization, node name and private address, and distinguish the two IDs below. The examples use `jq`.

For a new server, substitute its private address and a new name. The command proposes a plan with the
default `workload` role and `byo` network. Review the target and diff before confirming creation of both the
server and its Docker placement target. Add `--dry-run` for review only. Skip this step for an existing server.

```sh
codename server add --org-id "$CODENAME_ORG" --name node-2 --private-address 10.0.0.12
```

```sh
umask 077
work=$(mktemp -d) || exit 1
codename server list --org-id "$CODENAME_ORG" -o json
codename target list --org-id "$CODENAME_ORG" -o json
```

Set `SERVER_ID` to the second server's `metadata.uid`, for example the UID for `node-2`. Use it for issuance and approval.
With `--node-config-file` the CLI checks all pages of Docker placement targets in this organization.
It records the `metadata.uid` of the target whose `spec.serverRef` matches that server UUID as `TargetID`.
If the match is missing or ambiguous, issuance stops. Check the result of applying the server creation plan.

Set `INSTALLATION_ID` to the UUID recorded during installation. Confirm the current trust generation with the
installation administrator and set `TRUST_GENERATION`. The first line below copies only the 32-byte Ed25519
**public key** for `work-initial` on a default installation host. On a remote management host, place a verified
`work.pub` in `$work/work.pub` and skip the first line. After rotation, use the current public key and specify
`--signing-key-id`. Keep the CA private key and signing seed on their original host.

```sh
sudo cat /etc/codename/work.pub > "$work/work.pub" || exit 1
codename token create --org-id "$CODENAME_ORG" --kind enrollment \
  --target-id "$SERVER_ID" --ttl 10m --credential-file "$work/token" \
  --node-config-file "$work/node.json" --installation-id "$INSTALLATION_ID" \
  --trust-generation "$TRUST_GENERATION" --signing-public-key-file "$work/work.pub" \
  -o json > "$work/issued.json" || exit 1
ENROLLMENT_ID=$(jq -er '.metadata.uid' "$work/issued.json") || exit 1
TARGET_ID=$(jq -er '.TargetID' "$work/node.json") || exit 1
jq '{metadata, enrollmentURL, caFingerprint}' "$work/issued.json"
jq '{InstallationID, OrganizationID, TargetID, Gateway, TrustGeneration}' "$work/node.json"
```

Token issuance requires per-action MFA. Enter a fresh code when prompted. For non-interactive use add
`--non-interactive --totp-stdin` and supply one line from a separate private file or pipe.
`metadata.uid` is the enrollment ID. Check `TargetID`, the enrollment address, CA fingerprint and expiry time.
The operational gateway defaults to port 7443 on the enrollment host. For a different address, specify
`--gateway https://gateway.example.test:7443` when issuing the token. The absolute paths in `--node-ca-file` and
`--node-docker-socket` refer to the destination node. The example below shows their defaults.

The CLI writes separate new `0600` files for the token and configuration. Both `issued.json` and `node.json`
exclude the token. Existing files are preserved. If you lose the issuance response or a write fails,
check the existing enrollment before requesting another token. Securely deliver the token to
`/run/codename/enrollment-token` for the run account on that node alone. Discard temporary token copies
at both ends after intake.

## 2. Prepare and enroll on the node

Place the generated `$work/node.json` at `/etc/codename/node.json` on the node and the installation host's
public node CA `/etc/codename/ca.pem` at `/etc/codename/node-ca.pem`. The run account must be able to read
both files. The management CA `management-ca.pem` is separate. The example below shows the generated format.
If preparing it by hand, substitute actual addresses, UUIDs, keys and fingerprints. The CA fingerprint is
the SHA-256 of the DER certificate with an optional `sha256:` prefix. The public key is 32 bytes in lowercase hex.

```json
{
  "Role": "workload",
  "InstallationID": "00000000-0000-4000-8000-000000000001",
  "OrganizationID": "00000000-0000-4000-8000-00000000000a",
  "TargetID": "00000000-0000-4000-8000-0000000000a5",
  "TrustGeneration": 1,
  "SigningKeyID": "work-initial",
  "SigningPublicKey": "1111111111111111111111111111111111111111111111111111111111111111",
  "CA": "/etc/codename/node-ca.pem",
  "CAFingerprint": "sha256:2222222222222222222222222222222222222222222222222222222222222222",
  "EnrollmentAddress": "https://gateway.example.test:7444",
  "Gateway": "https://gateway.example.test:7443",
  "DockerSocket": "/var/run/docker.sock"
}
```

To collect [Docker application logs](../workload-logs.md) (Korean), collection is on by default at 4 MiB (4194304 bytes) per app or service. To turn it off, add `--node-log-bytes -1` when generating the file, or set `"WorkloadLogBytes": -1` in the JSON before the first installation. To change the bound, specify 65,536 to 67,108,864 bytes; an absent value or 0 means the default. The installer rejects out-of-range values, and non-zero values for the Kubernetes connector, before enrollment. The generated `agent.env` is used to verify the installation state, so do not edit it by hand.

```sh
state=/var/lib/codename-node
codename-agent install --state-dir "$state" --config /etc/codename/node.json --prepare-only
codename-agent status --state-dir "$state"
codename-agent install --state-dir "$state" < /run/codename/enrollment-token
```

If you drop `--prepare-only` from the first command and give the token on standard input, it enrolls in one step. The prepare step sends no request to the control plane (CP). It stores owner-only files in the order `ca.pem`, `install.json`, `session.json`, so afterwards you can pass only `--state-dir`. The enroll command reads the token only from standard input. Do not put the token in the configuration, in execution arguments or in environment variables.

The agent reads an existing `node.key` if there is one and otherwise generates an Ed25519 key. It stores the CSR and a separate X25519 sealing key and prints the CSR fingerprint. Once the request is accepted, it shows the enrollment ID and waits for the approval result. You can run `status` in another terminal. A second `install` in the same directory fails to get the lock and exits.

## 3. Compare the fingerprint and approve on the management host

Check that the `ENROLLMENT_ID` from issuance matches the ID shown on the node. Read the entire
`fingerprint` from `codename-agent status --state-dir "$state" --json` on the **trusted node terminal**.
Set `FINGERPRINT` to that value including `sha256:` and all 64 lowercase hexadecimal digits.
Automatically copying it from the management API would defeat the independent comparison.

```sh
codename enrollment show --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" -o json
```

In the same organization's human session, check the `Pending` phase, server UUID, expiry, absence of
unresolved quarantine and the complete fingerprint. Stop on any mismatch. Use this command for initial enrollment.

```sh
codename enrollment approve --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" \
  --target-kind Server --target-id "$SERVER_ID" --fingerprint "$FINGERPRINT" -o json
```

The CLI fetches the enrollment again, checks the reviewed target and fingerprint, and requests MFA bound
to the organization, enrollment ID and fingerprint. Enter a fresh code to approve with the observed generation
and fingerprint. For automation, use `--non-interactive --totp-stdin` with a fresh code as in step 1.
Use the separate procedures for quarantine incidents and [returning after certificate expiry](#returning-after-certificate-expiry). The existing reviewed
`--request-file` and `--step-up-file` workflow remains available and cannot be combined with the fingerprint options.

If you lose the response, check `enrollment show` first. At `Approved`, avoid approving again or reusing the token.
If the node stopped in `awaiting-result`, [resume with the same key and receipt](#judging-the-state-after-an-interruption).

## 4. Running and reconnecting

When a previously established session loses its clock reference after a large wall-clock adjustment or prolonged drift, the agent stops accepting new work and reconnects. A fresh handshake and a new lease are required to resume. Check clock synchronization if `clock-refresh` recurs. Check the operation status before resubmitting any change.

When the install command on the node succeeds, `agent.env` is created. Run the following in a fresh shell of the dedicated account. It reads only the file generated on that node. The environment file holds no token or private key.

```sh
state=/var/lib/codename-node
codename-agent status --state-dir "$state"
set -a
. "$state/agent.env"
set +a
exec codename-agent --gateway "$CODENAME_GATEWAY"
```

The Docker environment gets `CODENAME_GATEWAY`, `STATE_DIRECTORY`, `CODENAME_AGENT_SESSION_CONFIG` and `CODENAME_AGENT_RUNTIME_CONFIG_JSON`. After a restart it uses the same state directory and `journal.db`. When the operational connection drops, the existing workload session reconnects. If the process exits, start it again with the same environment. Set `AGENT_ID` on the management host to the `agentId` in the installed node’s `status --json` output. Check the state observed by the CP with `codename agent show --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" -o json`.

In a separate management shell, check the connection and [latest resource sample and recent history](fleet-observability.md) on the second server.

```sh
codename server list --org-id "$CODENAME_ORG" -o json
codename server show "$SERVER_ID" --org-id "$CODENAME_ORG" -o json \
  | jq '{server: .metadata.uid, phase: .status.phase, lastSeenAt: .status.lastSeenAt, metrics: .status.metrics}'
```

Confirm the server UUID and `Ready` phase. `lastSeenAt` records heartbeat receipt and `metrics.observedAt` records sample time.
Missing `cpuMillicores`, `memoryBytes`, `diskBytes` or a missing sample mean that no value is available.
If `server show` reports `Unknown` or the first CPU value is absent, check again after the next heartbeat.
`agent show` can report `Unknown` for an approved identity. Use the server’s `status.phase` to check connectivity.

For systemd, follow the [EnvironmentFile rules](../research/sources-node-install.md#자료-3) (Korean) and use `EnvironmentFile=/var/lib/codename-node/agent.env` and `ExecStart=/usr/local/bin/codename-agent --gateway ${CODENAME_GATEWAY}`. The [existing example unit](../../deploy/systemd/codename-agent.service) uses `DynamicUser=yes` and a different environment file path. Adjust the dedicated user, the state path and write permissions, and the Docker socket access permission to your actual installation. The install command does not create or change OS accounts, packages, services or clusters.

### Judging the state after an interruption

`status` decides from local files. It does not check the live CP approval or workload readiness. It exits with code 0 on success, and 2 for argument or configuration errors or for a failed or aborted enrollment. Output goes to standard error.

For automation, read the single JSON object it prints only when the exit code of `status --json` is 0. Error messages keep the existing text format.

```sh
if result=$(codename-agent status --state-dir "$state" --json 2>&1); then
  printf '%s\n' "$result" | jq -r '.phase'
else
  printf '%s\n' "$result" >&2
  exit 2
fi
```

It always provides `phase`, `role` and `targetId`. While waiting for the result it adds `enrollmentId`, `fingerprint` (including `sha256:`) and `requestExpiresAt`. After enrollment it provides `agentId`, `generation` and `certificateExpiresAt`, and if there is a verified environment file it shows its absolute path in `environment`. Expiry times are in RFC 3339 format, in UTC.

| Local state | Next action |
|---|---|
| `preparation-incomplete` | It stopped after storing the CA and the installation configuration, before writing the session. Finish preparation with `codename-agent install --state-dir "$state" --prepare-only`. |
| `prepared` | There is no stored receipt. Run `install` with the token on standard input. |
| `awaiting-result` | Query the result with the same key and receipt using `codename-agent install --state-dir "$state" < /dev/null`. If it was already approved, it receives the certificate. The query works even when Docker is stopped. |
| `configuration-missing` | Enrollment is complete but the environment file is missing. Re-create `agent.env` with `codename-agent install --state-dir "$state" --prepare-only`. |
| `enrolled` | The certificate and the runtime configuration exist. Re-running does not read a token or request enrollment. |
| `return-required` | The certificate has expired. If `environment missing` is shown, or the JSON has no `environment`, first restore the environment file as above. See [returning after certificate expiry](#returning-after-certificate-expiry). |

- If only `ca.pem` was stored during the initial preparation, specify the original `--config` again. If there is no session but a receipt, certificate, journal or return record remains, a session is not created automatically. Check your backups.
- `status` does not repair files. `install --prepare-only` does not query the enrollment result and restores a missing environment file only on an already enrolled node. This repair needs no token, Docker connection or CP access. A regular `install` can also repair it. An existing file with different content or permissions is not overwritten.
- On transient connection failures the enroll command retries at 10-second intervals. Even if it ends with an undetermined result or an abort, the existing state is preserved. When the CP definitively rejects or expires the request, the receipt is cleared and the two keys are kept. The operator can issue a new token and proceed again.
- If the connection drops right after the CP consumed the token and before the receipt was stored, there may be no result-query challenge locally. In that case you cannot conclude from `prepared` alone that the token is unused. The operator checks the CP state by enrollment ID, cleans up the existing request, and issues a new token if needed.
- If the installation input changes or a file is corrupted, the existing key, configuration and certificate are not overwritten. Check the administrator configuration and your backups. A separate directory created with the legacy `enroll` alone is not migrated automatically. `enrollment.json` and the post-return `current.json` contain the sealed private key. Protect the entire state, including the journal, on the same node's persistent storage, and do not replicate it to another host and run both at the same time.

## Returning after certificate expiry

When the node reports `return-required` in `status --json`, keep its identity and skip token issuance.
Check its `agentId` and `targetId` against the original `AGENT_ID` and Docker placement `TARGET_ID`.
Start the agent with the same state directory and `agent.env`. It uses its existing key to request a return
and writes evidence for the operator to `$state/return-request.json`.

Transfer **only this file** from the trusted node over an authenticated channel. Set `RETURN_FILE` to the
path of a `0600` copy owned by the CLI user or root. Keep `pending.json`, `current.json`, `enrollment.json`
and `node.key` on the node. They can contain private keys. Set `TRUST_GENERATION` to the current trust
generation confirmed independently by the installation operator.

```sh
jq -e --arg agent "$AGENT_ID" --arg target "$TARGET_ID" \
  '.AgentID == $agent and .TargetID == $target' "$RETURN_FILE" || exit 1
jq '{EnrollmentGeneration, TrustGeneration, fingerprint: ("sha256:" + .CSRDigest)}' "$RETURN_FILE"
codename agent show --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" -o json
codename enrollment list --org-id "$CODENAME_ORG" -o json \
  | jq --arg server "$SERVER_ID" '{nextPageToken, requests: [.items[] | select(.phase == "Pending" and .targetRef.kind == "Server" and .targetRef.uid == $server)]}'
```

Follow `nextPageToken` with `--page-token` if present. Set `RETURN_ID` to the `uid` of the single unexpired
request matching the server and full new CSR fingerprint. This ID differs from the original agent ID.
Stop if the identity or generations differ or there is an unresolved quarantine.

```sh
codename enrollment approve --org-id "$CODENAME_ORG" --enrollment-id "$RETURN_ID" \
  --target-id "$SERVER_ID" --return-request-file "$RETURN_FILE" \
  --trust-generation "$TRUST_GENERATION" -o json
```

Before requesting fresh MFA in a human session, the CLI checks the original agent and enrollment generation,
certificate expiry, placement to server mapping, the supplied trust generation against the receipt, the pending
CSR fingerprint and quarantine status. The CP verifies the previous certificate, key proofs and live trust
generation. Omit `--fingerprint` when using the file. A revoked identity cannot return. Investigate an identity
quarantine separately. This command never releases one.

If you lose the reply, check `enrollment show --enrollment-id "$RETURN_ID"`. After `Approved`, keep the agent
running with the same configuration until it receives its certificate. In `agent show`, confirm the original
agent ID, `metadata.generation` advanced by one and a new `status.certificateExpiresAt`. In `server show`,
check `Ready` and fresh resource samples.

## Kubernetes connector

The `--node-config-file` option applies only to Docker workload servers. For a connector, use a fresh
working directory and issue just the token. Set `CLUSTER_ID` to the registered cluster UUID.

```sh
umask 077
work=$(mktemp -d) || exit 1
codename token create --org-id "$CODENAME_ORG" --kind enrollment \
  --target-kind Cluster --target-id "$CLUSTER_ID" --roles cluster-connector --ttl 10m \
  --credential-file "$work/token" -o json > "$work/issued.json" || exit 1
ENROLLMENT_ID=$(jq -er '.metadata.uid' "$work/issued.json") || exit 1
```

Approve with `--target-kind Cluster --target-id "$CLUSTER_ID"` as well. For `TargetID`, use the placement target UUID of that cluster. In the installation JSON above, change `Role` to `cluster-connector`, remove `DockerSocket`, and add the following `Kubernetes` object. Match the path and routing values to the `runtime.json` of the [connector chart](../../deploy/helm/kubernetes/connector/templates/agent.yaml) and to the actual mounts.

```json
{
  "Kubernetes": {
    "serviceAccount": {
      "server": "https://kubernetes.default.svc",
      "caFile": "/kubernetes/ca.crt",
      "tokenFile": "/kubernetes/token"
    },
    "routing": {
      "Namespace": "workloads", "WorkloadServiceAccount": "codename-workload",
      "Profile": "gateway", "Class": "gateway-class", "Controller": "example.test/gateway",
      "gatewayName": "local", "gatewayNamespace": "workloads",
      "gatewayListener": "https", "listener": "https", "TLSSecret": "gateway-tls",
      "networkProbeImage": "docker.io/library/busybox@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec"
    }
  }
}
```

This command prepares the local configuration of the Gateway profile and connects the session through `enrollmentFile`. Do not set `CODENAME_AGENT_SESSION_CONFIG` in the connector's runtime environment. Following [how a Pod uses its ServiceAccount](../research/sources-node-install.md#자료-4) (Korean), specify an address that matches the API server certificate, and the CA and token file paths of that cluster. Keep the raw token inside the connector. The Kubernetes API is not called during installation. Service account access, RBAC, routing and network evidence are verified by the running connector. This command does not change the existing Helm installation flow.

## Revoking an agent and decommissioning a server

Permanent retirement is irreversible. For a planned retirement, first move placements and routes and resolve
managed volumes and open enrollments. Record the node's existing containers, images and volumes. Set `SERVER_NAME`
to the name verified in your inventory and check `SERVER_ID`, `AGENT_ID` and the organization. To remove just
the runtime configuration, see [local removal](#removing-and-restoring-the-local-runtime-configuration).

### 1. Review agent revocation

Use a human session with organization administrator access. This example covers a planned retirement with no
indication of compromise. The CLI checks `--server-id` and uses the current enrollment generation and a planned
retirement reason. If a key may have leaked, add `--compromised` under your incident response
procedure and review certificate revocation and potentially exposed resources. Keep secrets out of the reason.

```sh
umask 077
review=$(mktemp -d) || exit 1
codename secret list --org-id "$CODENAME_ORG" -o json > "$review/secrets-before.json" || exit 1
codename agent revoke --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" \
  --server-id "$SERVER_ID" --dry-run -o json > "$review/revoke.json" || exit 1
jq '{target: .spec.subjectRef, status}' "$review/revoke.json"
```

Confirm that both `spec.subjectRef.uid` and `status.subjectName` match the original agent UUID. Review the enrollment
generation, sealing key, impact and expiry. Proceed only with a `Ready` plan. The command passes the reviewed digest
with its double quotes. `--yes` alone is insufficient.

```sh
REVOKE_PLAN=$(jq -er '.metadata.uid' "$review/revoke.json") || exit 1
REVOKE_ETAG=$(jq -er '.status.digest | strings | @json' "$review/revoke.json") || exit 1
codename plan apply "$REVOKE_PLAN" --org "$CODENAME_ORG" --if-match "$REVOKE_ETAG" \
  --confirm "$AGENT_ID" --no-wait -o json || exit 1
codename agent show --org-id "$CODENAME_ORG" --agent-id "$AGENT_ID" -o json
```

Check for `Succeeded` in the operation's `status.phase` and `Decommissioned` on the agent. Confirm that an online
session loses access within 60 seconds and disable automatic restart in the service manager. Local `status` may
still show `enrolled` because it reads the certificate and configuration on disk.

### 2. Review removal and check the audit log

Make a new plan using the current server generation. You can also run this preview before revocation to find blockers.

```sh
codename server remove "$SERVER_ID" --org-id "$CODENAME_ORG" --name "$SERVER_NAME" \
  --dry-run -o json > "$review/remove.json" || exit 1
jq '{target: .spec.subjectRef, status}' "$review/remove.json"
```

Stop if the plan still lists `assignments`, `retained-volumes`, `edge-routes`, `live-agent` or `open-enrollment`.
Check the server UUID, name, diff, risk and `Ready` phase before applying. Use fresh MFA for each plan.
For unattended use add `--non-interactive --totp-stdin` to each `plan apply` and supply one fresh code
on a separate private input stream.

```sh
REMOVE_PLAN=$(jq -er '.metadata.uid' "$review/remove.json") || exit 1
REMOVE_ETAG=$(jq -er '.status.digest | strings | @json' "$review/remove.json") || exit 1
codename plan apply "$REMOVE_PLAN" --org "$CODENAME_ORG" --if-match "$REMOVE_ETAG" \
  --confirm "$SERVER_NAME" --no-wait -o json || exit 1
codename server show "$SERVER_ID" --org-id "$CODENAME_ORG" -o json
codename audit list --org-id "$CODENAME_ORG" --action agent.revoke -o json
codename audit list --org-id "$CODENAME_ORG" --action applyChangePlan -o json \
  | jq --arg a "$REVOKE_PLAN" --arg b "$REMOVE_PLAN" \
      '{nextPageToken, applies: [.items[] | select(.planRef == $a or .planRef == $b)]}'
codename secret list --org-id "$CODENAME_ORG" -o json > "$review/secrets-after.json" || exit 1
cmp -s "$review/secrets-before.json" "$review/secrets-after.json"
```

Verify `Decommissioned` on the server, `allowed` for both `planRef` values and the same `requestId` for the
revocation apply and `agent.revoke`. This example assumes a single page of secret metadata. If a list includes
`nextPageToken`, keep the same filters and follow it with `--page-token` even if `items` is empty. The CLI filters
dotted event names such as `agent.revoke` within each returned page. Exit code 0 from `cmp -s`
means the files match. Compare the node's Docker inventory as well.

With `--no-wait`, exit code 0 means acceptance. For an incomplete or lost reply, use `codename plan show "$REVOKE_PLAN" -o json`
or `codename plan show "$REMOVE_PLAN" -o json` and pass `status.operationRef` to `codename operation show`.
Reconcile the resource state and audit entries. If the agent has already been revoked, resolve remaining blockers
and review only a new server removal plan. Local keys, journals and Docker resources remain on the node.

## Removing and restoring the local runtime configuration

Configure the service manager not to restart the agent, and stop the running agent. Review the plan with the account and the state directory used at installation.

```sh
codename-agent uninstall --state-dir "$STATE_DIRECTORY"
codename-agent uninstall --state-dir "$STATE_DIRECTORY" --apply
codename-agent status --state-dir "$STATE_DIRECTORY" --json
```

`--apply` removes only an `agent.env` that matches what is regenerated from the installation record. It stops on a directory that is running or being installed, and on files the operator modified. Always stop older agents that do not use the new lock first.

The server enrollment, certificates, keys, journal, logs, Docker containers, images and volumes, and Kubernetes resources are kept. The service unit and the binaries are kept too. If the certificate is still valid, the state changes to `configuration-missing`. On the same node you can restore the runtime configuration with `codename-agent install --state-dir "$STATE_DIRECTORY" --prepare-only`. For permanent retirement, [revoke the agent and decommission the server](#revoking-an-agent-and-decommissioning-a-server).
