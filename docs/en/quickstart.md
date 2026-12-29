# Quickstart

Deploy the [Hello example](hello.md) to a private Docker workload, replace v1 with v2, then restore v1. This path uses a dedicated control plane, a separate node and an external CI job that can push and sign a public Linux amd64 image. It creates no public route. For a private registry, multiple replicas or a public domain, use the [individual deployment commands](first-deployment.md). Plan edge access **before** issuing an enrollment grant.

Use Bash in the indicated terminal. Stop on an error. No stage accepts a password, session token, enrollment token or private signing key as a command-line value.

## Verify the candidate on both hosts

Prepare dedicated Ubuntu 24.04 LTS amd64 hosts with systemd, Python 3.12 and iproute2. Obtain the [installer](../../deploy/install/install.py), expected source commit and trust anchor separately from the candidate. Use protected root-owned paths without links or group or other write access.

For a local test candidate, define this function in each host's shell. Use only the public key obtained independently from the builder.

```bash
read -r -p 'Independently verified 40-character source commit ' SHA
candidate() {
  sudo /usr/bin/python3 -I /root/install.py --bundle /root/candidate \
    --source "$SHA" --local-key /root/candidate-trust.pub --fetch-cosign "$@"
}
candidate --verify-only
```

For an official release candidate, use `--archive /root/candidate-linux-amd64.tar.gz` in place of the directory and `--version "$RC"` in place of the local key. Set `RC` to the independently expected RC version. The installer verifies the release workflow identity. It stages archives privately and checks the signed inventory and executables before running any package code. See [installation options and offline inputs](control-plane-install.md).

## Install and register the first administrator

On the control plane use the actual private IPv4 address accessible from the node on TCP ports 7443 and 7444. Management stays on loopback. The example provisions a dedicated PostgreSQL 18.7 container using an existing local Docker Engine. On a fresh host with iptables and **no Docker**, add `--fetch-docker`. For an external PostgreSQL 18 database, replace `--bundled` with `--database-admin-dsn-file /root/codename-db-admin.dsn` and omit Docker options.

```bash
candidate --bundled --gateway-ip 10.0.0.5 --isolation evaluation --first-admin owner --apply
```

Omit `--apply` to stop after checking the host and displaying the plan. Review the choices before typing `install`. Note the installation UUID. Follow the local [first administrator prompts](first-admin.md) to set the password and TOTP, then store the recovery kit and codes offline. No setup credentials enter the web console.

After an interrupted installation use `candidate --resume --first-admin owner --apply` with the original package and the same Docker option if selected. If only registration was interrupted, check `sudo codename setup --status -o json`. For `next=verify` run `sudo codename setup --resume`. For `renew` follow the [recovery instructions](first-admin.md#if-you-were-interrupted). Proceed only with `phase=Ready` and `next=done`.

## Save the profile and registry

Use a regular account with an unlocked OS keyring. Clear token, server and scope overrides. Substitute the actual registry host and repository reserved for this exercise. The wizard verifies the human session and local management profile. Review the `default` organization, each missing project and environment, the saved scope and the registry plan individually.

```bash
read -r -p 'Registry host and repository, e.g. registry.example.test/team/hello ' REPOSITORY
codename first-run --local --context team --account owner --image "$REPOSITORY:v1"
codename first-run status -o json
```

If the installation host lacks a keyring, use the management workstation instead. Independently verify the public management CA and the SSH host key as described in [connection profiles](first-admin.md#connection-profile-and-first-login). Replace the login line above with the following, using the actual SSH destination.

```bash
CODENAME_SERVER=https://127.0.0.1:7400 CODENAME_CA_FILE="$HOME/codename-management-ca.pem" \
  codename first-run --ssh ops@cp.example.test --context team --account owner --image "$REPOSITORY:v1"
```

Already signed in? Use `codename first-run --context team --image "$REPOSITORY:v1"`. The defaults are project `storefront`, environment `staging` and registry `images`. Override them with `--project-name`, `--environment-name` and `--registry-name`. The wizard refuses to redirect an existing scope or replace an existing registry binding.

## Connect a node

**On the workload node**, prepare a dedicated run account. If Docker already runs there, check that this account can use its socket, and run `candidate --node-only --apply`. On an empty node with iptables, use the following command instead. Here `codename-node` is an existing non-root account with an unshared primary group of the same name. Review the grant of root-equivalent access on this dedicated host.

```bash
candidate --node-only --fetch-docker --node-user codename-node --apply
```

**On the management host**, use the actual node private address. This example assumes an initial `work-initial` signing key and verified trust generation 1. After rotation, use the [current key and generation](node-install.md#1-issue-on-the-management-host). For a remote management workstation, securely supply the verified 32-byte public `work.pub` and skip the `sudo cat` line.

```bash
umask 077
work=$(mktemp -d) || exit 1
sudo cat /etc/codename/work.pub > "$work/work.pub" || exit 1
read -r -p 'Recorded installation UUID ' INSTALLATION_ID
codename first-run join --join-dir "$work" --installation-id "$INSTALLATION_ID" \
  --trust-generation 1 --private-address 10.0.0.12
```

Review creation of `node-2` and its Docker target. Compare the work public key fingerprint with the installation host, then confirm issuance of a 10-minute enrollment grant with a fresh TOTP. Keep `join.json` on this management host. Securely deliver `node.json`, the installation host's **public node CA** `/etc/codename/ca.pem` and the separate one-time `token` to the [node paths](node-install.md#2-prepare-and-enroll-on-the-node). The node CA differs from the management CA.

**As the dedicated node account**, prepare a private persistent state directory and leave the install command running. Keep the token off the command line and out of the environment.

```bash
state=/var/lib/codename-node
codename-agent install --state-dir "$state" --config /etc/codename/node.json < /run/codename/enrollment-token
```

**On the management host**, run `codename first-run approve --join-dir "$work"`. Compare the enrollment ID and target with `codename-agent status --state-dir /var/lib/codename-node --json` from a trusted node terminal. Enter the full CSR fingerprint from that terminal. Alternatively, transfer that node status file independently, keep it private, and pass `--node-status-file "$work/status.json"`. Never copy the fingerprint from the management API. Confirm and enter a fresh TOTP.

**On the node**, wait for enrollment to finish. Discard temporary token copies on both sides after intake. In a fresh shell of the same dedicated account, load only the environment file generated on this node.

```bash
state=/var/lib/codename-node
codename-agent status --state-dir "$state"
set -a
. "$state/agent.env"
set +a
exec codename-agent --gateway "$CODENAME_GATEWAY"
```

## Deploy and verify v1

On the management host, check `serverPhase=Ready`. Prepare a single `primary` Docker placement group and the `hello` app with one replica on port 8080 and readiness path `/ready`. A missing group is created in the selected environment. A conflicting declaration or group stops the wizard.

```bash
codename first-run status -o json
codename first-run hello -o json
```

Compare `organization`, `registry`, `registryGeneration` and `imageRepository` with the intended CI target. In CI, [build and push the two versions](hello.md), [sign the v1 manifest and attach its approval](oci-approval.md). Have the operator separately [register the CI public key](oci-trust-install.md) and reload the worker and API. You can also skip the preparation command and let the digest command create missing resources after the registry has been reviewed.

```bash
read -r -p 'Approved v1 manifest digest including sha256: ' V1
codename first-run hello --digest "$V1"
codename first-run status -o json
codename app logs hello --service web --limit 100
```

Review the submission and deployment plans separately. Check `next=ready`, `readyReplicas=1` and the exact `digest`. Record `activeRevision` as the v1 revision ID. The wizard reads the revision's actual artifact. The local image ID and each plan's confirmation digest identify different objects.

## Replace and restore

Push v2 to the same repository. Sign the new manifest and attach its approval. Reuse the CI public key binding only while the organization, registry generation and CI key are unchanged.

```bash
read -r -p 'Approved v2 manifest digest including sha256: ' V2
codename first-run hello --digest "$V2"
codename first-run status -o json
```

Confirm v2 is active and healthy. Proceed only if `rollbackRevision` equals the recorded v1 revision ID.

```bash
read -r -p 'Recorded v1 revision ID ' V1_REVISION
codename first-run hello --rollback-to "$V1_REVISION"
codename first-run status -o json
```

Verify `activeRevision` and the live digest are v1 again. Repeating the same target does not toggle versions. App rollback leaves persistent data unchanged.

## Resume safely

- `first-run status` uses read-only requests and supports `--non-interactive -o json`. Its `next` field identifies the next checkpoint. Use the same context and custom `--server-name`, `--registry-name` or `--group-name` on subsequent commands where applicable.
- If an apply was interrupted, first use the printed `codename operation wait` command. For `AwaitingApproval`, get the required separate approval and follow the printed `codename plan apply` instruction. Resolve held or failed operations before resuming. Then repeat the same wizard command. It rereads current state, skips completed resources and refuses mismatches.
- If grant issuance was interrupted, keep the private directory and check the existing enrollment before issuing another grant. An empty `join.json` reserves a possibly successful issuance. Use [node recovery](node-install.md#judging-the-state-after-an-interruption) to resume a pending install. Never enroll an existing agent as a new node.
- See [individual deployment commands](first-deployment.md) for custom applications, private registries, HTTPS and detailed troubleshooting.
