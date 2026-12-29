# Single-host control plane installation

The [candidate installer](../../deploy/install/install.py) verifies a signed v0.1 candidate and prepares the server, CLI, goose and a dedicated PostgreSQL database. It invokes the existing `codename-server install control-plane plan|preflight|apply` commands to install and start the four roles, run migrations and check the local management API. The server embeds the [role deployment files](../../deploy/roles/README.md).

## Start on an empty host

The [quickstart](quickstart.md) continues through registration, enrollment, a signed deployment and rollback. For an official RC archive, prepare a dedicated Ubuntu 24.04 amd64 host with systemd, Python 3.12, iproute2 and, for a new Docker installation, iptables. Use protected root-owned paths without links or group or other write access. Obtain the installer, expected commit and RC version independently of the candidate.

```bash
read -r -p 'Independently verified 40-character source commit ' SHA
read -r -p 'Independently verified RC version ' RC
candidate() {
  sudo /usr/bin/python3 -I /root/install.py \
    --archive /root/candidate-linux-amd64.tar.gz --source "$SHA" \
    --version "$RC" --fetch-cosign "$@"
}
candidate --verify-only
candidate --bundled --fetch-docker --isolation evaluation --gateway-ip 10.0.0.5 --first-admin owner
```

`--verify-only` checks signatures and versions, then exits before host or database configuration. `--archive` uses private staging under `/var/lib` and rejects traversal, links and duplicate files. Use `--bundle` for a pre-extracted directory. `--fetch-cosign` downloads SHA-256-pinned cosign v3.1.6 from GitHub for this invocation. Substitute `--cosign /absolute/path` for a pre-positioned executable. Official RC signature verification may still need network access.

| Database and host | Options |
| --- | --- |
| Dedicated PostgreSQL on an existing local Docker Engine | `--bundled` |
| Fresh control plane with no Docker | `--bundled --fetch-docker` |
| Fresh host with a separately supplied pinned Docker archive | `--bundled --docker-archive /root/docker-29.10.1.tgz` |
| No Docker Hub access | `--bundled --postgres-archive /root/postgres.tar` with existing Docker or `--docker-archive` |
| Dedicated external PostgreSQL 18 | `--database-admin-dsn-file /root/codename-db-admin.dsn` |

**Prepare PostgreSQL offline.** On a connected staging host, use Docker with a containerd image store that retains the pinned index.

```bash
PG_IMAGE=docker.io/library/postgres@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328
docker image pull --platform linux/amd64 "$PG_IMAGE"
docker image save --output postgres.tar "$PG_IMAGE"
```

Transfer the uncompressed tar file separately to a protected root-owned path. Include `--postgres-archive /root/postgres.tar` in the plan and apply commands. The installer accepts up to 512 MiB, checks the pinned index and rebuilds the Linux amd64 image from its referenced blobs. It discards input tags and unrelated images and never falls back to Docker Hub when this option is present. You may omit the option on resume once the image is cached. Supply Docker and Cosign locally to avoid downloading those tools. Official signature verification can still require network access.

The installer and the candidate's signed [version lock](../../tools/versions.lock) must agree on the SHA-256 of the Linux x86_64 Docker 29.10.1 archive. `--fetch-docker` downloads that file from `download.docker.com`. The installer refuses to take over existing Docker binaries, data or services. The managed binaries live in `/usr/local/libexec/codename/docker`. The `codename-docker.service` unit uses `/var/lib/codename-install/engine-data` and a socket restricted to the root group. Docker manages host networking and firewall rules. Review possible conflicts before applying. Inspect the daemon with `sudo /usr/local/libexec/codename/docker/docker version`.

Review the plan with the actual private address, append `--apply` to the final command and type `install`. `--first-admin owner` continues into the installed local `codename setup` terminal after startup checks. This requires interactive confirmation and cannot be combined with `--yes`. Use [standalone registration](first-admin.md) for a non-ASCII account name or non-interactive registration.

If an installation record exists, resume as follows. Supply the original package, source, trust input and Docker option again. The installer restores the recorded UUID, IP, isolation profile and database selection, including port or admin file path. It does not remember confirmation or supply login credentials.

```bash
candidate --resume --fetch-docker --first-admin owner --apply
```

Omit `--fetch-docker` for an existing engine or an external database. If interrupted before the selection was saved, review the original plan again. A stopped, previously prepared database or engine requires operator attention. Removing the control plane service registrations leaves the dedicated Docker Engine and database data intact.

## Start from a signed candidate

Use a dedicated Ubuntu 24.04 LTS amd64 host with systemd, Python 3.12, iproute2 and the system tools listed below. The bundled PostgreSQL example here uses an existing local Docker Engine, `/usr/bin/docker` and the standard `/run/docker.sock` socket. The external database path makes no Docker calls.

1. Unpack the [candidate](../../scripts/release/README.md) into its own directory, here `/root/candidate`. Obtain `/root/install.py` from a separately trusted source. Do not run scripts or binaries from the package before verification.
2. Place Linux amd64 cosign v3.1.6 in `/usr/local/bin/cosign`, or use `--cosign /absolute/path`. The installer checks the SHA-256 pinned in the source repository's `tools/runner-tool-releases.lock` (`318a99ade4156a0c4113aa983b46c0a0830fa7896a096c63121ee47b610a94c6`). Root must own the installer, tools, inputs, candidate files and parent directories. Disallow links and group or other write access. Preserve executable permissions on the candidate binaries.
3. For a local test, set `SHA` to the 40-character lowercase source commit supplied independently by the builder. Place the independently trusted cosign **public key** in `/root/candidate-trust.pub`. Do not derive trust from the package's public key or `SOURCE_COMMIT`.

Run this command to install the evaluation profile with a database on the same host. Review the plan and type `install` at the terminal. Omit `--apply` for verification, host checks and a plan only. Use `--apply --yes` for a reviewed unattended installation.

```bash
sudo /usr/bin/python3 -I /root/install.py --bundle /root/candidate \
  --source "$SHA" --local-key /root/candidate-trust.pub \
  --bundled --isolation evaluation --apply
```

For external PostgreSQL 18, prepare the dedicated database and administrator file described below. To accept connections from nodes on a private network, set `--gateway-ip` to this host's actual private IPv4 address from the start.

```bash
sudo /usr/bin/python3 -I /root/install.py --bundle /root/candidate \
  --source "$SHA" --local-key /root/candidate-trust.pub \
  --database-admin-dsn-file /root/codename-db-admin.dsn --gateway-ip 10.0.0.5 --apply
```

- Local tests require `CHANNEL=local`, `VERSION=local-<SHA>` and the test key. For an official RC, replace `--local-key ...` with the expected version, for example `--version v0.1.0-rc.1`. This mode requires `CHANNEL=rc` and the [release workflow identity and issuer](../../scripts/release/README.md). It never falls back to local keys. Public channel promotion and TUF acceptance are separate steps.
- The installer checks `SHA256SUMS.sigstore.json` and `linux-amd64/<binary>.sigstore.json` for the manifest, server, CLI, agent and goose. It compares the complete file inventory, checksums, BOM, tool pins and executable versions. Follow [node installation](node-install.md) to install the agent separately.
- `--bundled` pins the [D-008 PostgreSQL 18.7 image](../../tools/versions.lock) by digest. If both the cached image and the archive are absent, the installer checks DNS and Docker Hub HTTPS access, then pulls the image after confirmation. The private bridge and container are both named `codename-pg-<installation UUID>`. The host connects on `127.0.0.1:15432`. Use `--postgres-port` from the start to choose another port. The container uses `--restart unless-stopped`. On 1 GiB, evaluation supports prebuilt image deployments only.
- The first apply generates the UUID unless you supply `--installation UUID`. **After an interruption, repeat the same command with the original package.** Root-only records in `/var/lib/codename-install` bind the package, options and Docker resource IDs. The installer refuses to overwrite a different installation or changed files. It never automatically deletes existing databases, Docker resources or partially prepared data.
- Bundled database files live in `/var/lib/codename-install/data`. The administrator URL `admin.dsn` and the read-only mounted `postgres.password` are root-owned `0400` files in the parent directory. **The container needs the password file on restart.** Preserve the installation records and data. If the database is stopped, check why and start the recorded container manually. Do not replace it.

On success, continue to [handover](#handover-after-installation). Server `preflight` and `apply` complete database access, privilege and startup checks during application of the plan.

## What to prepare first

The bundled option creates the dedicated database and administrator URL file. The manual database preparation below applies only to external PostgreSQL.

- Boot a dedicated Ubuntu 24.04 LTS amd64 host with systemd. `systemctl`, `systemd-sysusers`, `systemd-tmpfiles`, `df` and `ss` must be in `/usr/bin`. A new installation must not have an existing `/etc/codename`, `/run/codename`, service accounts with the same names, or custom units.
- The candidate installer places `/usr/local/bin/codename-server`, `/usr/local/bin/codename` and [pinned](../../tools/versions.lock) goose v3.30.2 at `/usr/local/libexec/codename/goose`, all owned by root with mode `0755`. Prepare separately verified binaries in advance only if running the individual commands directly. The tools and their parent directories must be writable only by root.
- Create an empty dedicated database on a writable PostgreSQL 18 server beforehand. This automated installation path supports a cluster that has no existing Codename-based roles. The administrator needs database ownership and role-creation privileges. It must be able to grant `BYPASSRLS` to the backup role and to create per-role logins and memberships. Use the initial administrator of a dedicated cluster. For environments where a DBA has created the roles in advance, and for restores, follow the [existing individual commands](../../deploy/roles/README.md).
- Put one administrator PostgreSQL URL in a root-owned `0400` regular file such as `/root/codename-db-admin.dsn`. The parent path is managed by root and contains no symbolic links. Keep this input and goose outside the installation directories. Do not put the password in arguments or shell history. The URL format is `postgresql://USER:PASSWORD@db.internal:5432/codename?sslmode=verify-full&sslrootcert=/etc/ssl/certs/db-ca.pem`. URL-encode special characters. Specify the user and the database, and use a single host only. `connect_timeout` is the only additional option allowed. If you specify `sslrootcert`, use the absolute path of a public CA file that the four roles and goose can read. `sslmode=disable` is allowed only for loopback IP literals.
- The management API is fixed at `https://127.0.0.1:7400`. By default the gateway uses operational mTLS on `127.0.0.1:7443/tcp` and registration/return TLS on `7444/tcp`. To connect nodes on other hosts, pass an RFC 1918 IPv4 address assigned to this host in `--gateway-ip` from the start, and prepare the network in advance so that only the nodes that need access can reach those two ports. The management address stays the same.
- The administrator DSN file may live under `/root`. The `sslrootcert` file that the DSN points to must also be readable by the services. Paths under `/root`, `/home`, `/run/user`, `/tmp` and `/var/tmp`, which are hidden by `ProtectHome` and `PrivateTmp`, are rejected before installation. If you use a symbolic link, its real target must also be readable by the services.

## Installation steps

These are the steps the candidate installer runs. If you used the installer, do not start a new installation with this example.

Generate and record the installation UUID exactly once. Replace the example address with a real private IP, or omit `--gateway-ip` when you only evaluate on the same host. The following is a Bash example.

```bash
installation_id=$(cat /proc/sys/kernel/random/uuid)
printf '%s\n' "$installation_id"
server=/usr/local/bin/codename-server
options=(--installation "$installation_id"
         --database-admin-dsn-file /root/codename-db-admin.dsn
         --isolation standard --gateway-ip 10.0.0.5)

"$server" install control-plane plan "${options[@]}"
sudo "$server" install control-plane preflight "${options[@]}"
sudo "$server" install control-plane apply "${options[@]}"
```

1. `plan` checks the arguments and prints the installation paths, the database preparation order, the listener addresses and the services that will be started. It can be run as a regular user. It does not open the input files or connect to the database or systemd.
2. `preflight` runs as root and checks the server executable and tools, the OS, memory, disk and inodes, and conflicts with existing configuration. TCP ports are bound briefly and then closed. If a port is already open during a retry, the main process of the corresponding systemd unit must own it. It queries the database version, whether it is writable, privileges, existing roles, and the clock difference with the installation host. If the difference exceeds one minute, synchronize the time. It creates no new roles or files.
3. `apply` re-runs the checks and acquires the installation lock. It creates the accounts and wires the role configuration and IPC peers with the real UIDs. It generates the job-signing key, the node CA, a separate management CA with its TLS certificate, the identity key, the registration MAC key and purpose-specific secret keys. Per-role directories are `0700`; each role's keys and configuration are `0400`. A temporary directory is completed on the same filesystem and then placed under `/etc/codename` in one step.
4. Through the same path as the existing `install database`, it prepares seven logins, per-UID `0600` credential files in `/etc/codename/db/initial`, the River access policy and the embedded migrations. It then runs the `init` procedure: installation row, registration of the first signing key, and issuing the setup token.
5. It installs the systemd template and per-role drop-ins and creates the IPC paths under `/run/codename`. After verifying the template, drop-ins, user and group that systemd has read, it enables start at boot and starts `signer`, `worker`, `gateway` and `api`, in that order. For up to one minute it checks that the main process of each unit is listening on its TCP port and IPC socket, and queries the local status as the API UID.

The common UIDs are kept in `peers.env`. The API, worker and signer also read their own role's `environment`. The API asks the signer, over `/run/codename/transition/review.sock`, to confirm deployment transitions and the retry conditions of held jobs. The worker requests path signing over `/run/codename/sign/edge.sock`. The signer also reads `signer/server.json`, named by `CODENAME_ROLE_CONFIG`, and serves node registration and ordinary job signing. [Application log collection](../workload-logs.md) is enabled separately on Docker nodes.

On success it prints only the management address and file paths, not the contents of the initial credentials. Exit code `0` means success, `1` means a check or execution failure, and `2` means an argument or run-as-user error.

## Handover after installation

- Use `/etc/codename/setup-token` for the first administrator setup. It is a root-owned `0600` file; finish the MFA setup with the procedure in [First administrator registration and resume](first-admin.md). Check the state with `sudo -u codename-api /usr/local/bin/codename-server status --socket /run/codename/bootstrap/local.sock`.
- Give management clients `/etc/codename/management-ca.pem` as the CA to trust. The node-facing `/etc/codename/ca.pem` is separate. The job-signing key ID is `work-initial` and the public key is `/etc/codename/work.pub`.
- `/etc/codename/recovery-master.age` is a root-owned `0400` copy of the recovery master key. Move it to a safe offline location and confirm it is stored. Once the initial database preparation is complete, also keep the administrator DSN separate from the runtime. The setup token and the master key copy are not regenerated when the installation is re-run.

When the initial setup is finished, check the files of the four roles with [local diagnostics](../local-diagnostics.md) (Korean) and continue with [node installation](node-install.md). After a registration is approved, check the connection and the sample time in [server status](fleet-observability.md).

## Re-running after an interruption

If you started with the candidate installer, repeat the same command. It also verifies the installed executables again. When using the server commands directly, re-run `preflight` and `apply` from the original release with the same UUID and arguments. Do not re-run the UUID generation line. Never edit the root-only progress record `/etc/codename/control-plane-install.json` by hand. After the `database` step has been recorded, the individual server commands still take the original administrator DSN and goose paths as arguments, but no longer require those two files.

| Last completed step | Behavior on re-run |
| --- | --- |
| Before configuration placement | Reuses the identical sysusers file and the accounts already created. Temporary directories that were never published are not used. |
| `configured` | Compares the existing UIDs, the original configuration and keys, the database target and the remaining login list. Retries the database preparation and the unfinished migrations with the same logins. |
| `database` | If the installation row and the first job key have already been committed, confirms that it is the same unfinished installation. Preserves the token file that was already published. |
| `setup` | Retries the startup procedure without issuing a new token. Ignores leftover temporary files from the drop-in installation and places only the missing files. Does not stop roles that are already running. |
| `running` | Verifies the installed files, the configuration systemd has read and whether start at boot is enabled. `apply` also verifies the running state and does not restart stopped services. |

If a unit configuration mismatch is reported, inspect the actual template and any additional drop-ins of that role, for example with `systemctl cat codename-server@signer.service`. Instance units in other directories and additional drop-ins are not deleted automatically. After restoring the original configuration, retry following `sudo systemctl daemon-reload`.

It stops if there is a different installation UUID, a changed role UID, path, file or permission, or a conflicting service. Restore the original, then check `systemctl status` and `journalctl -u` for that role. On failure, existing data, database roles, completed migrations and started services are not deleted or rolled back automatically. If the token has expired before the first administrator is created, re-issue it explicitly with the following command. The previous token is revoked.

```bash
sudo "$server" init --resume --installation "$installation_id" \
  --recovery-dsn-file /etc/codename/db/initial/recovery.dsn \
  --identity-key-file /etc/codename/identity.key
```

## Supported scope and limits

- The default `standard` isolation separates workloads from the host and is sized for a 2 GiB environment. `evaluation` is for a single trusted team. On 1 GiB, use image deployments only. Allowing for kernel reservations, the lower bounds on `MemTotal` are 1,800 MiB and 900 MiB respectively. At least 64 MiB and 512 inodes are checked on each of `/etc`, `/run` and the temporary paths. These bounds are headroom for installation work; storage for the database, logs and builds is sized separately.
- Filesystems holding the installed executables and progress records must support Linux `O_TMPFILE`. The candidate installer checks space for the executables, an additional 512 MiB for bundled data and, when the image is missing, 1 GiB for Docker storage.
- The individual server commands do not install PostgreSQL or use Docker. The candidate installer uses Docker for the bundled database and for `--node-only` on a separate workload host. Configuring external firewalls, DNS or private networks, creating cloud resources, adopting manual installations, upgrades, restores, public management access and Tailscale enrollment are outside this procedure.
- It includes the supply intake, edge relay and provider intake IPC and the worker release rollout configuration. Per-organization OCI trust keys, provider credentials, node registration and backup targets are configured separately. The initial server certificate and the job-signing key are valid for 365 days; the node CA for 5 years. The management CA private key is discarded right after issuance. Automatic renewal and merging of manual changes are outside the scope of the installation command.

## Basis for external product behavior

The sources are in Korean.

- It follows the handling of designated files and the `--create --prefix` behavior of [systemd-sysusers](../research/sources-control-plane-install.md#자료-1) and [systemd-tmpfiles](../research/sources-control-plane-install.md#자료-2).
- Starting and verifying are separated based on the `daemon-reload`, instance-unit `enable --now`, `is-active` and `show` behavior of [systemctl](../research/sources-control-plane-install.md#자료-3).
- It refers to PostgreSQL 18's [connection URL](../research/sources-control-plane-install.md#자료-4), [TLS certificate verification](../research/sources-control-plane-install.md#자료-5) and [role creation privileges](../research/sources-control-plane-install.md#자료-6). The supported URL options and the loopback exception are the scope of this installation command.
- The environment file and `up` execution method were confirmed from the [official goose usage](../research/sources-control-plane-install.md#자료-7). The concrete migration order and version verification use the repository's existing migration runner.

## Uninstalling the service registration and restarting

This applies to hosts where this version of the installer started the installation from a state with no service templates and no auto-start links. Manual installations and older installations without an ownership record are refused. Before applying, finish any deployments and backups in progress and reserve downtime for the management API.

```sh
sudo "$server" uninstall control-plane plan --installation "$installation_id"
sudo "$server" uninstall control-plane apply --installation "$installation_id"
```

It checks the installation ID, the original accounts, the configuration files, the units systemd has read and the auto-start links. Applying stops the API, gateway, worker and signer in that order and removes the four auto-start links the installer created. If it fails midway, apply the removal again with the same ID. If a manual alias or another auto-start path remains, the operator must check that configuration.

PostgreSQL, accounts, configuration and keys, the systemd template and role configuration, binaries, apps and data are preserved. To start again, run `install control-plane apply` with the options used at installation. This path does not repeat database initialization or first administrator creation. For removing the local runtime environment of a node, follow the [node installation guide](node-install.md).
