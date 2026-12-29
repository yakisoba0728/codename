# Schedule application backups on a Docker node

[한국어](../workload-backup-schedule.md) · [Manual backup and restore](data-workloads.md) · [Node installation](node-install.md)

**Control plane policies do not protect app databases or volumes.** A node owner can approve one daily job per writer and claim. The job stores signed, encrypted archives locally and can also upload them to S3. SC-13 **Node commands** helps select IDs and prepare commands. The console has no access to node schedules, recovery keys or results.

- **PostgreSQL** uses `pg_dump` on one managed database, `postgres` by default. It excludes other databases, roles, grants and WAL. It cannot provide point-in-time recovery.
- **File volume** stops the writer temporarily and checks that it restarts. Choose a maintenance window. Do not use this path for a live database or a volume that needs application-specific consistency checks.

## 1. Identify the writer and prepare private paths

In the selected environment on the management host, run the relevant queries or use the console picker.

```bash
codename data-service status main -o json
codename app status shop-files -o json
codename volume-claim list -o json
```

Set `ENV_ID` to the environment UUID. Use `applicationRef` and `volumeClaimRef` from database status for `APP_ID` and `CLAIM_ID`. For files, use the writer's `metadata.uid` and its writable mount's `claimRef`. Compare the claim's `serverRef` with the enrolled workload host. Check the live generation separately during review.

The Bash examples use the dedicated account and state path from the node guide. That account needs access to the Docker socket, which gives host-level control. Use the verified Linux bundle for this release as `BUNDLE`. Stop on any error. Replace `pg-main` consistently with a fresh instance name, for example `shop-files`. Use 1–32 lowercase letters, digits or hyphens starting with a letter.

**Node administrator**, verify any existing base is a trusted root-owned directory accessible to the node account. Create a new job directory. Never change ownership of an existing job.

```bash
BASE=/var/lib/codename-workload-backups
NAME=pg-main
ROOT=$BASE/job-$NAME
if [ ! -e "$BASE" ] && [ ! -L "$BASE" ]; then
  sudo install -d -m 0750 -o root -g codename-node "$BASE"
fi
sudo mkdir -m 0700 -- "$ROOT" &&
  sudo chown codename-node:codename-node "$ROOT"
```

For S3 only, a node-only install also needs the matching transfer executable at the fixed path below. Check its provenance and version if it is already installed. The command only installs into an unused path. Do not start a control plane role.

```bash
tool=/usr/local/bin/codename-server
test ! -e "$tool" && test ! -L "$tool" &&
  sudo install -o root -g root -m 0755 "$BUNDLE/linux-amd64/codename-server" "$tool"
```

**Node owner**, set the variables below in your own shell. Check that this is the enrolled Docker workload host. Use a separate private filesystem location for `RECOVERY_FILE`, a new file in a `0700` directory outside the job and agent state.

```bash
umask 077
NAME=pg-main
ROOT=/var/lib/codename-workload-backups/job-$NAME
NODE=/var/lib/codename-node
JOB=$ROOT/schedule
STORE=$ROOT/store
KEYS=$ROOT/keys
S3_FILE=$ROOT/s3/credentials.json
codename-agent backup --help
codename-agent status --state-dir "$NODE" --json
```

Run initialization **once** for a fresh job. Move the recovery identity offline immediately. Save copies of `signing.pub` and `recipient` separately with the recovery instructions. Keep `signing.seed` private on the source. No recovery identity is needed by the timer.

```bash
mkdir -m 0700 -- "$JOB" "$STORE" "$KEYS" "$ROOT/s3" &&
  codename-agent backup init --key-dir "$KEYS" --recovery-file "$RECOVERY_FILE"
```

## 2. Approve one fixed plan

Choose **one** writer array. For the managed `postgres` database use the first. To capture another single database add `--database NAME` to that array only during scheduling.

```bash
writer=(--kind postgresql --environment-id "$ENV_ID" --application-id "$APP_ID" --claim-id "$CLAIM_ID")
```

For ordinary files use this array instead.

```bash
writer=(--kind volume --environment-id "$ENV_ID" --application-id "$APP_ID" --claim-id "$CLAIM_ID")
```

Start with a local review. The time is the earliest daily capture time in UTC. The default ciphertext limit is 32 GiB. To change it, include `--max-bytes N` in the plan and use the same byte limit for later verification, transfer and restore commands. The maximum is 1 TiB.

```bash
plan=(--job-dir "$JOB" --at 02:30 --state-dir "$NODE" --directory "$STORE" --key-dir "$KEYS" "${writer[@]}")
storage=(--local-only)
codename-agent backup schedule "${plan[@]}" "${storage[@]}" --dry-run
```

For local storage only, keep `storage` unchanged and proceed to approval. A local copy alone cannot survive loss of the host.

**Optional S3 copy.** Use `schedule.capture.Applied.Installation` and `Organization` from the review. Supply the [credential file](data-workloads.md#store-ciphertext-on-s3) at `S3_FILE` with mode `0400` or `0600`. Use an HTTPS endpoint and a dedicated bucket prefix. Allow reads and conditional writes below `prefix/workloads-v1/archives/`. Keep credentials out of arguments, unit files, logs and the console. The separate transfer process reads the file. The agent receives only the paths and verified storage coordinates.

```bash
storage=(--credential-file "$S3_FILE")
remote=("${storage[@]}" --verification-key-file "$KEYS/signing.pub")
codename-server workload-archive --help
codename-server workload-archive inspect --directory "$STORE" "${remote[@]}"
codename-agent backup schedule "${plan[@]}" "${storage[@]}" --dry-run
```

`inspect` checks local configuration only. Review the **last** plan's UTC time, paths, agent, enrollment, trust, installation, organization, target, app, revision, claim, generation, fence, writer instance, image digest, database and signing identity. For S3 compare the endpoint, region, bucket, prefix and verification key as well. Set `SCHEDULE_PLAN` to the reviewed `confirmPlan` from that exact plan.

```bash
codename-agent backup schedule "${plan[@]}" "${storage[@]}" --confirm-plan "$SCHEDULE_PLAN"
codename-agent backup status --job-dir "$JOB"
```

Approval creates a signed `schedule.json` in `JOB`. It cannot replace another job and does not start a timer. Keep the job ID, destination digest and successful archive IDs independently of this host. The credential bytes can rotate in the same private file. A different destination or verification key requires new approval.

## 3. Run from a timer or an existing scheduler

**Node administrator**, install both templates once per host. If present, compare them with the verified bundle before reuse. The templates expect `codename-node`, `/var/lib/codename-node`, `/usr/local/bin` and the job layout above. For a different installation review the account, executable and writable paths together before enabling anything.

```bash
NAME=pg-main
UNIT=codename-workload-backup@$NAME
install_workload_template() {
  local file=codename-workload-backup@.$1
  local target=/etc/systemd/system/$file
  test ! -e "$target" && test ! -L "$target" &&
    sudo install -o root -g root -m 0644 "$BUNDLE/deploy/systemd/$file" "$target"
}
install_workload_template service &&
  install_workload_template timer &&
  sudo systemctl daemon-reload
```

Enable the specific approved instance. Never enable a second instance for the same writer and claim.

```bash
sudo systemctl enable --now "$UNIT.timer"
systemctl status "$UNIT.timer"
```

The timer checks every 15 minutes and at 23:59 UTC. The first check at or after the approved time captures that UTC day. A late wake-up can run today's due job. It cannot backfill missed dates. The service waits up to eight hours for the job plus shutdown time.

**Node owner**, these are also the non-interactive commands for an existing scheduler and for manual retries. Schedule only `run`. A retry can capture today's data if due, including a writer pause for files.

```bash
codename-agent backup run --job-dir "$JOB"
codename-agent backup status --job-dir "$JOB" --pending
```

`run` checks the signed job and the enrolled host against the live writer. It holds a job lock and uses the deployment writer lock for capture. It uses the same daily receipt as `backup create --if-due` with the same capture plan, store and keys. The receipt is checked against both ciphertexts before reuse. Changing the plan or store starts a different daily history.

## 4. Read status and recover failures

`status` checks the signed state offline. Check timer activation independently. Monitor nonzero exits, the age of `lastSuccess.createdAt`, `pendingCount` and local free space. No automatic pruning runs.

| Field or phase | What to do |
| --- | --- |
| `lastCapture` | The newest local capture. `lastSuccess` names the newest completed capture at the selected destination. S3 requires verified remote readback. Neither proves a restore drill. |
| `not-due` result | No new capture or transfer was needed. Check `lastSuccess` separately. |
| `upload-failed` or `upload-pending` | Keep the local store intact. Check tool version, network, permissions, file and destination pin. Retry `run` with the same job. It reuses each ID, checks existing parts and refuses conflicting objects. |
| `capture-failed` or `capture-and-upload-failed` | Check the writer, disk space and size limit. Inspect the queue even if the latest dump failed. |
| `review-required` | Check host, clock, enrollment, Docker access and writer state. A changed generation, fence, target, revision or key needs a new plan in a new directory. |
| `attention` or interrupted `capturing` | Check writer health first. A valid signed daily receipt is recovered on the next run, even across midnight. Follow the steps below if the receipt is absent. |

A remote outage need not stop new local captures. Each run attempts the newest pending archive and up to three rotating older entries. At 4,096 outstanding archives, drain the queue before capturing more. A busy job rejects another run. An unreadable or invalid signed job must be investigated before any replacement.

**Before retiring or repairing a job**, have the administrator disable the timer and wait for the service to finish. Keep all original files. A stopped oneshot service may show as inactive.

```bash
sudo systemctl disable --now "$UNIT.timer"
systemctl status "$UNIT.service"
```

For a retired job use `status --pending` to list each remaining `id`. As the owner, use the original `remote` array, set `ARCHIVE_ID` to one ID and `DESTINATION_DIGEST` to the approved `destinationDigest`. Repeat for every entry and keep the verified results. A manual transfer does not rewrite the retired job's history.

```bash
pin=(--destination-digest "$DESTINATION_DIGEST")
codename-server workload-archive upload --directory "$STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
codename-server workload-archive verify --directory "$STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
```

For an interrupted capture check `captureStartedAt` and `incompleteId`. Restore access to the offline recovery file only for the inspection. Identify the archive before verifying it.

```bash
local_read=(--state-dir "$NODE" --key-dir "$KEYS" --directory "$STORE" --recovery-file "$RECOVERY_FILE")
codename-agent backup list "${local_read[@]}"
codename-agent backup verify "${local_read[@]}" --id "$ARCHIVE_ID"
```

Only if a valid local capture lacks its transfer signature, prepare it once with the original signing key. Then use the pinned upload above if needed.

```bash
codename-agent backup prepare-upload "${local_read[@]}" --id "$ARCHIVE_ID"
```

After inspecting the writer and preserving any archives, the owner can explicitly abandon the automatic retry for a day **without** a receipt. Set `INCOMPLETE_DAY` to the UTC date from `captureStartedAt` in `YYYY-MM-DD` form. A corrupt receipt cannot be skipped. A valid receipt takes precedence. Skipping neither deletes data nor records success. A later day that is already due can run immediately.

```bash
codename-agent backup run --job-dir "$JOB" --skip-incomplete "$INCOMPLETE_DAY"
```

## 5. Verify and restore to a new target

Use `lastSuccess.id` or an independently saved `ARCHIVE_ID` of 64 lowercase hex characters. A control plane backup UUID is unrelated. On an enrolled restore host in the same installation, organization and environment, set `NODE`, `KEYS` and `RECOVERY_FILE`. Restore the original public key and recipient to the private key directory. No signing seed is needed for restore.

For local archives set `READ_STORE=$STORE`. For S3, select a fresh empty `0700` directory `FRESH_STORE` with space for temporary and final ciphertext. Use read-only credentials for the approved destination and the independently recorded digest.

```bash
remote=(--credential-file "$S3_FILE" --verification-key-file "$KEYS/signing.pub")
pin=(--destination-digest "$DESTINATION_DIGEST")
codename-server workload-archive verify --directory "$FRESH_STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
codename-server workload-archive download --directory "$FRESH_STORE" "${remote[@]}" "${pin[@]}" --id "$ARCHIVE_ID"
READ_STORE=$FRESH_STORE
```

Verify decryption and content before reviewing a restore.

```bash
read_args=(--state-dir "$NODE" --directory "$READ_STORE" --key-dir "$KEYS" --recovery-file "$RECOVERY_FILE")
codename-agent backup verify "${read_args[@]}" --id "$ARCHIVE_ID"
```

Rebuild `writer` from step 2 using the **target host's current writer** and existing claim in the same environment. Omit `--database` when restoring. For PostgreSQL use the same catalog image digest and an unused `NEW_DATABASE` other than `postgres` or the source name.

```bash
target=(--new-database "$NEW_DATABASE")
```

For files, [declare a fresh unused claim](data-workloads.md#restore-to-a-new-target) on the target writer's server. Use its UUID as `NEW_CLAIM_ID`.

```bash
target=(--new-claim-id "$NEW_CLAIM_ID")
```

Review the source and destination in the new plan. PostgreSQL planning also checks the complete dump with the target's `pg_restore`.

```bash
restore=("${read_args[@]}" --id "$ARCHIVE_ID" "${writer[@]}" "${target[@]}")
codename-agent backup restore "${restore[@]}" --dry-run
```

Set `RESTORE_PLAN` to this restore's `confirmPlan`. Wait for `restored`. Check the recovered data and application behavior before approving a separate reference or mount change. Keep only one writer active and return the recovery identity offline.

```bash
codename-agent backup restore "${restore[@]}" --confirm-plan "$RESTORE_PLAN"
```
