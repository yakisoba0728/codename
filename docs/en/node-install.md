# Workload node installation and reconnection

`codename-agent install` prepares the initial configuration on one Linux node and connects to an existing enrollment receiver. When the operator verifies the fingerprint and approves, the agent receives a certificate and generates the runtime `agent.env` in the same directory. `codename-agent status` reads the local state without any network connection.

## Preparation

- Following the [role layout](../../deploy/roles/README.md) (Korean), set up enrollment token issuance, the signer and the gateway, and first register the server and the Docker placement target. The node must be able to reach the enrollment HTTPS origin (default 7444) and the operational mTLS origin (default 7443).
- The node needs a verified `codename-agent` and a Linux Docker Engine. The install command only queries the version over the Unix socket. It checks for Linux and a negotiated API of 1.57 or later, using the same criteria as the runtime. Check the [Docker Engine API version table](../research/sources-node-install.md#자료-1) (Korean) and the server value in `docker version`. For example, Docker 29.10 supports 1.57. According to [Docker's Linux privilege notes](../research/sources-node-install.md#자료-2) (Korean), the `docker` group of a typical root-owned daemon has host-root-level privileges.
- Use the same dedicated account for installation and execution. It must be able to access the socket and create the state directory. Prepare the parent path in advance. The state directory must be a real directory at an absolute path with mode `0700`. Each directory on the path must be owned by root or the run account, and shared write is allowed only in sticky parent directories. Use a persistent filesystem that supports local locks and hard links. Use normalized absolute paths for the configuration and the CA, too.

## 1. Issue on the management host

Run this with the human session of an organization operator who has finished [CLI connection setup](cli.md#connection-settings). `SERVER_ID` is the server's `metadata.uid`. The commands below request per-action MFA and write the token once to a new file. Set the variables in the example to values from your environment.

```sh
umask 077
work=$(mktemp -d)
codename server list -o json
codename target list -o json
codename token create --kind enrollment --target-kind Server --target-id "$SERVER_ID" \
  --roles workload --ttl 10m --credential-file "$work/token" -o json
```

Check the `metadata.uid` (the enrollment ID), `enrollmentURL`, `caFingerprint` and expiry time in the issue response. The **TargetID in the installation JSON is the `metadata.uid` of the target-list entry whose `spec.serverRef` is this server**. Obtain the installation ID, the organization ID, the current trust generation, the job-signing key ID and its Ed25519 public key, the node CA public PEM and the operational gateway address from a trusted installation management path. Do not keep the CA private key or the signing seed on the node. Deliver the one-time token only to that node over a protected path, and discard the temporary files on both sides after intake.

## 2. Prepare and enroll on the node

For example, prepare `/etc/codename/node.json` in the format below. Replace the example addresses, UUIDs, keys and fingerprints with real values. The CA fingerprint is the SHA-256 of the DER certificate; the `sha256:` prefix may be omitted. Write the public key as 32 bytes in lowercase hexadecimal. The defaults for the role and the Docker socket are as below.

```json
{
  "Role": "workload",
  "InstallationID": "00000000-0000-4000-8000-000000000001",
  "OrganizationID": "00000000-0000-4000-8000-00000000000a",
  "TargetID": "00000000-0000-4000-8000-0000000000a5",
  "TrustGeneration": 1,
  "SigningKeyID": "work-1",
  "SigningPublicKey": "1111111111111111111111111111111111111111111111111111111111111111",
  "CA": "/etc/codename/node-ca.pem",
  "CAFingerprint": "sha256:2222222222222222222222222222222222222222222222222222222222222222",
  "EnrollmentAddress": "https://gateway.example.test:7444",
  "Gateway": "https://gateway.example.test:7443",
  "DockerSocket": "/var/run/docker.sock"
}
```

To collect [Docker application logs](../workload-logs.md) (Korean), collection is on by default at 4 MiB (4194304 bytes) per app or service. To turn it off, add `"WorkloadLogBytes": -1` to the JSON above before the first installation. To change the bound, specify 65,536 to 67,108,864 bytes; an absent value or 0 means the default. The installer rejects out-of-range values, and non-zero values for the Kubernetes connector, before enrollment. The generated `agent.env` is used to verify the installation state, so do not edit it by hand.

```sh
state=/var/lib/codename-node
codename-agent install --state-dir "$state" --config /etc/codename/node.json --prepare-only
codename-agent status --state-dir "$state"
codename-agent install --state-dir "$state" < /run/codename/enrollment-token
```

If you drop `--prepare-only` from the first command and give the token on standard input, it enrolls in one step. The prepare step sends no request to the control plane (CP). It stores owner-only files in the order `ca.pem`, `install.json`, `session.json`, so afterwards you can pass only `--state-dir`. The enroll command reads the token only from standard input. Do not put the token in the configuration, in execution arguments or in environment variables.

The agent reads an existing `node.key` if there is one and otherwise generates an Ed25519 key. It stores the CSR and a separate X25519 sealing key and prints the CSR fingerprint. Once the request is accepted, it shows the enrollment ID and waits for the approval result. You can run `status` in another terminal. A second `install` in the same directory fails to get the lock and exits.

## 3. Compare the fingerprint and approve on the management host

Set `CODENAME_ORG` to the UUID of the organization that issued the token, and `ENROLLMENT_ID` to the same enrollment ID shown in the issue response and on the node. Check the `Pending` state, the target and the expiry time, and separately compare **the full fingerprint shown in the node terminal**. If they do not match, do not approve.

```sh
codename enrollment show --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" -o json > "$work/pending.json"
cat "$work/pending.json"
```

When approving an initial enrollment, enter the fingerprint you verified, starting from `sha256:`, as `FINGERPRINT`. The following example uses Python 3 to build the [existing approval digest](../../internal/domain/trust/registration.go) and the request body. Do not use this example for quarantine incidents or expired returns. Both the TOTP entry for `auth reauth` and the approval are done in the same human session of the organization that issued the token.

```sh
set -e
python3 - "$work" "$CODENAME_ORG" "$ENROLLMENT_ID" "$FINGERPRINT" <<'PY'
import hashlib, json, pathlib, re, sys, uuid
directory, org, request, fp = sys.argv[1:]
root = pathlib.Path(directory)
item = json.loads((root / "pending.json").read_text())
if (item["uid"] != request or item["phase"] != "Pending" or item.get("identityQuarantine")
        or not re.fullmatch(r"sha256:[a-f0-9]{64}", fp) or item["fingerprint"] != fp):
    raise SystemExit("Re-check the enrollment ID, phase, quarantine status or fingerprint.")
payload = (b"codename/approveEnrollment/v1\x00" + uuid.UUID(request).bytes + uuid.UUID(org).bytes
           + bytes.fromhex(fp[7:]) + bytes(16))
intent = {"operation": "approveEnrollment", "orgRef": org, "targetRef": request,
          "requestDigest": "sha256:" + hashlib.sha256(payload).hexdigest()}
(root / "intent.json").write_text(json.dumps(intent))
(root / "approve.json").write_text(json.dumps({"fingerprint": fp, "baseGeneration": item["generation"]}))
PY
codename auth reauth --step-up "$work/intent.json" --proof-file "$work/proof"
codename enrollment approve --org-id "$CODENAME_ORG" --enrollment-id "$ENROLLMENT_ID" \
  --request-file "$work/approve.json" --step-up-file "$work/proof" -o json
```

## 4. Running and reconnecting

When the install command on the node succeeds, `agent.env` is created. Run the following in a fresh shell of the dedicated account. It reads only the file generated on that node. The environment file holds no token or private key.

```sh
state=/var/lib/codename-node
codename-agent status --state-dir "$state"
set -a
. "$state/agent.env"
set +a
exec codename-agent --gateway "$CODENAME_GATEWAY"
```

The Docker environment gets `CODENAME_GATEWAY`, `STATE_DIRECTORY`, `CODENAME_AGENT_SESSION_CONFIG` and `CODENAME_AGENT_RUNTIME_CONFIG_JSON`. After a restart it uses the same state directory and `journal.db`. When the operational connection drops, the existing workload session reconnects. If the process exits, start it again with the same environment. On the management host, check the state the CP has observed with `codename agent show --agent-id "$AGENT_ID" -o json`.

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
| `return-required` | The certificate has expired. If `environment missing` is shown, or the JSON has no `environment`, first restore the environment file as above. Start with the same runtime configuration and compare the fingerprint in `return-request.json` with the return request in the management console. |

- If only `ca.pem` was stored during the initial preparation, specify the original `--config` again. If there is no session but a receipt, certificate, journal or return record remains, a session is not created automatically. Check your backups.
- `status` does not repair files. `install --prepare-only` does not query the enrollment result and restores a missing environment file only on an already enrolled node. This repair needs no token, Docker connection or CP access. A regular `install` can also repair it. An existing file with different content or permissions is not overwritten.
- On transient connection failures the enroll command retries at 10-second intervals. Even if it ends with an undetermined result or an abort, the existing state is preserved. When the CP definitively rejects or expires the request, the receipt is cleared and the two keys are kept. The operator can issue a new token and proceed again.
- If the connection drops right after the CP consumed the token and before the receipt was stored, there may be no result-query challenge locally. In that case you cannot conclude from `prepared` alone that the token is unused. The operator checks the CP state by enrollment ID, cleans up the existing request, and issues a new token if needed.
- If the installation input changes or a file is corrupted, the existing key, configuration and certificate are not overwritten. Check the administrator configuration and your backups. A separate directory created with the legacy `enroll` alone is not migrated automatically. `enrollment.json` and the post-return `current.json` contain the sealed private key. Protect the entire state, including the journal, on the same node's persistent storage, and do not replicate it to another host and run both at the same time.

## Kubernetes connector

Issue with `--target-kind Cluster --target-id "$CLUSTER_ID" --roles cluster-connector`. For `TargetID`, use the placement target UUID of that cluster. In the installation JSON above, change `Role` to `cluster-connector`, remove `DockerSocket`, and add the following `Kubernetes` object. Match the path and routing values to the `runtime.json` of the [connector chart](../../deploy/helm/kubernetes/connector/templates/agent.yaml) and to the actual mounts.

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

## Removing and restoring the local runtime configuration

Configure the service manager not to restart the agent, and stop the running agent. Review the plan with the account and the state directory used at installation.

```sh
codename-agent uninstall --state-dir "$STATE_DIRECTORY"
codename-agent uninstall --state-dir "$STATE_DIRECTORY" --apply
codename-agent status --state-dir "$STATE_DIRECTORY" --json
```

`--apply` removes only an `agent.env` that matches what is regenerated from the installation record. It stops on a directory that is running or being installed, and on files the operator modified. Always stop older agents that do not use the new lock first.

The server enrollment, certificates, keys, journal, logs, Docker containers, images and volumes, and Kubernetes resources are kept. The service unit and the binaries are kept too. If the certificate is still valid, the state changes to `configuration-missing`. On the same node you can restore the runtime configuration with `codename-agent install --state-dir "$STATE_DIRECTORY" --prepare-only`. For permanent decommissioning, move the placements and deregister on the CP separately.
