# Deploy PostgreSQL and Compose, recover application data

[한국어](../data-workloads.md) · [Design decision in Korean](../design/rulings/data-workload-operations.md)

Select an environment and Docker group as in [First deployment](first-deployment.md). Use your IDs and paths in the Bash examples.
**Each management CLI `--dry-run` or `compose plan` creates a server plan.** Check scope, generation and interruption risk, obtain any approvals,
then run `codename plan apply "$PLAN" --plan-digest "$DIGEST"`. Wait for `Succeeded` before the next step.

## Private PostgreSQL 18

Mirror the complete catalog image index without changing its digest. Set `PG_IMAGE` to
`registry.example.test/team/postgres@sha256:<64 hex digits from the catalog>`. After registering the repository, publish the
[OCI approval](../oci-approval.md) there. The upstream image also requires the normal organization registry and signature checks.

```bash
codename data-service catalog -o json
codename registry set --name pg --image "$PG_IMAGE" --dry-run
codename volume-claim create main-pg --size 20Gi --server-name node-2 --dry-run
codename data-service password main --dry-run
codename volume-claim list -o json
codename secret list -o json
codename data-service create main --version 18 --image "$PG_IMAGE" --group-name primary \
  --volume-claim-id "$CLAIM" --password-secret-id "$SECRET" --dry-run
codename data-service submit main --registry-name pg --dry-run
codename data-service deploy main --registry-name pg --dry-run
codename data-service status main -o json
```

Use the environment's `metadata.uid` values for claim `main-pg` and secret `PG_MAIN_PASSWORD` as `CLAIM` and `SECRET`. Apply the original password plan. The value cannot be retrieved later.
For PostgreSQL and Compose, supply the reference ID of an environment-scoped `runtime` secret whose current generation is ready. The release revision pins its version.
The single writer stays on the claim's server. `volume-claim resize main-pg --claim-id "$CLAIM" --base-generation "$CLAIM_GEN" --size 40Gi --dry-run` increases declared size only. Manage filesystem quotas separately.
`data-service restart main --dry-run` reviews an interruption. Changing just the secret cannot rotate an initialized database password.

### Connect one application

Use `applicationRef` from the database status for `DB_APP` and the consumer's `metadata.generation` for `GEN`.
Choose a single-service `replicated` app with one replica in the same organization, project, environment, group and server. It must have no volumes or Compose network.

```bash
codename app status api -o json
codename data-service bind api --database-id "$DB_APP" --base-generation "$GEN" --dry-run
codename artifact submit api --registry-name images --digest "$API_DIGEST" --dry-run
codename app deploy api --registry-name images --digest "$API_DIGEST" --dry-run
```

The private bridge links the ready database and its one approved consumer. No database host port or uplink is created.
Use `PGHOST`, `PGPORT`, `PGUSER` and `PGDATABASE`. The application must read the file named by `POSTGRES_PASSWORD_FILE`.
Only bind a trusted app because the default `postgres` role is administrative. Use `--database recovered` to select a restored database.
To disconnect, apply `data-service unbind api --database-id "$DB_APP" --base-generation "$GEN" --dry-run` with the current generation.
After either change, resubmit the image and deploy even if its digest is unchanged. Removing the binding retains the server pin.

## Deploy Compose services

Declare one TCP `expose` port per service in `compose.yaml`. Register the repository first. Include `sha256:` in `API_DIGEST`.

```yaml
services:
  api:
    image: registry.example.test/team/api:v1
    expose: [8080]
    environment:
      MODE: production
      API_TOKEN: ${TOKEN}
    deploy:
      resources:
        limits: {cpus: '0.25', memory: 128m}
```

```bash
stack=(shop -f compose.yaml --digest "api=$API_DIGEST" --public-env MODE
       --secret-ref "TOKEN=$TOKEN_REF" --health-path api=/ready)
placement=(--group-name primary --server-name node-2)
codename compose validate "${stack[@]}" -o json
codename compose plan "${stack[@]}" "${placement[@]}"
codename compose submit shop-api --registry-name images --dry-run
codename compose deploy shop-api --registry-name images --dry-run
```

`validate` checks local deployment support offline. Apply the plan returned by `plan` or run `compose apply` with the same options.
One plan defines up to 50 `shop-SERVICE` apps on one server. Services share private DNS within their Compose project. Submit, deploy and restart each app separately.
Set `--generation api=7` to update an existing app at its reviewed generation. Values selected with `--public-env` are visible in the plan. A secret reference must occupy the full value. The example app reads `API_TOKEN_FILE`.
The parser ignores host environment variables. Explicit `--env-file` and service `env_file` paths stay in the Compose directory.
Map each writable volume with `--volume-claim cache="$CLAIM"` on a service without file secrets. Host ports and mounts, extra networks, command overrides, `depends_on` and automatic restart policies are rejected. Supply `--health-path` to replace an existing health check.

### Review the conversion in the web console

Select **Import Docker Compose** on the environment page, then select the Docker group and a ready workload server. Use their UUIDs as `GROUP_ID` and `SERVER_ID`. Keep the `stack` arguments from the preceding example.

```bash
codename compose render "${stack[@]}" --group-id "$GROUP_ID" --server-id "$SERVER_ID" --spec-file codename-shop.json
```

The command runs locally and writes a new JSON file up to 1 MiB. It refuses to overwrite an existing file. Check public variables and resource references before sharing the output. Choose the file under **Configuration JSON** to compare the declarations. The server validates current generations, placement and secret references during review. Apply the plan and submit and deploy each app's image separately.

## Back up on the workload node

Run as the enrolled node owner with the agent's state directory `NODE`. Use separate absolute paths. Prepare the archive store `STORE`, key directory `KEYS` and parent of `RECOVERY` with mode `0700`.

```bash
codename-agent backup init --key-dir "$KEYS" --recovery-file "$RECOVERY"
local_args=(--state-dir "$NODE" --directory "$STORE" --key-dir "$KEYS")
db=(--environment-id "$ENV_ID" --application-id "$DB_APP" --claim-id "$CLAIM" --kind postgresql)
codename-agent backup create "${local_args[@]}" "${db[@]}" --if-due --dry-run
codename-agent backup create "${local_args[@]}" "${db[@]}" --if-due --confirm-plan "$CAPTURE"
```

Run `init` once. Keep `RECOVERY` offline and preserve `signing.pub` and `recipient` for recovery.
Set `CAPTURE` to the reviewed `confirmPlan`. The running writer, claim and applied journal must agree. Review a fresh plan after placement, revision, generation, key or enrollment changes.
An existing scheduler can call `--if-due`. One successful capture per approved plan per UTC day produces a signed receipt. Repeated calls return the same verified `id`. No schedule is installed.
See [Schedule application backups on a Docker node](workload-backup-schedule.md) for signed jobs, optional systemd timers, automatic S3 retries and last success checks.
For a one-off capture, omit the flag in both calls. `--max-bytes` limits ciphertext to 32 GiB by default and accepts up to 1 TiB. Commands time out after four hours.
PostgreSQL uses `pg_dump` for one logical database. `--database` defaults to `postgres`. Roles, grants, WAL and point-in-time recovery are outside this backup.
For ordinary files use `--kind volume` with the writer's app and claim. Copying stops the writer temporarily. Use the logical backup for production PostgreSQL.

```bash
files=(--kind volume --environment-id "$ENV_ID" --application-id "$WRITER" --claim-id "$FILES")
codename-agent backup create "${local_args[@]}" "${files[@]}" --if-due --dry-run
codename-agent backup create "${local_args[@]}" "${files[@]}" --if-due --confirm-plan "$VOLUME_CAPTURE"
```

## Store ciphertext on S3

The matching `codename-server` binary performs the transfer offline from the control plane. Set `S3_FILE` to a `0400` or `0600` file in a separate `0700` directory.
Read the installation and organization IDs from the node plan. Temporary credentials also accept `session_token`. The only archive key needed for transfer is the verification public key.

```json
{
  "installation": "<installation-uuid>", "organization": "<organization-uuid>",
  "endpoint": "https://s3.example.test", "bucket": "app-archives", "prefix": "shop/nightly",
  "region": "us-east-1", "access_key_id": "<access-key-id>", "secret_key": "<secret-key>"
}
```

```bash
set -o pipefail
remote=(--credential-file "$S3_FILE" --verification-key-file "$KEYS/signing.pub")
codename-agent backup create "${local_args[@]}" "${db[@]}" --if-due --confirm-plan "$CAPTURE" |
  codename-server workload-archive upload "${remote[@]}" --directory "$STORE" --id -
codename-server workload-archive upload "${remote[@]}" --directory "$STORE" --id "$ARCHIVE"
codename-server workload-archive verify "${remote[@]}" --directory "$STORE" --id "$ARCHIVE"
codename-server workload-archive download "${remote[@]}" --directory "$FRESH" --id "$ARCHIVE"
```

An existing scheduler may run the pipeline above. For files, substitute `files` and `VOLUME_CAPTURE` for `db` and `CAPTURE`. The second upload command shows a manual retry. Retain its returned `id` separately as `ARCHIVE`. Access stays under `prefix/workloads-v1/archives/ID/`.
Upload needs read and conditional write access. Verification and download need only read access. Retry an interrupted transfer with the same ID. The upload compares existing parts byte for byte and resumes at the first gap. Conflicting objects cannot be replaced.
Remote verification checks the signature and both ciphertexts. Download into a new `0700` directory `FRESH` with room for temporary and final ciphertext. No automatic pruning runs.
For an older capture missing the transfer signature, run `codename-agent backup prepare-upload` once on the source using the same arguments as `verify` below.

## Restore to a new target

For local archives use `STORE` in place of `FRESH`. Select a running target writer and its current claim in the same installation, organization and environment.

```bash
read_args=(--state-dir "$NODE" --directory "$FRESH" --key-dir "$KEYS" --recovery-file "$RECOVERY")
codename-agent backup list "${read_args[@]}"
codename-agent backup verify "${read_args[@]}" --id "$ARCHIVE"
restore=("${read_args[@]}" "${db[@]}" --id "$ARCHIVE" --new-database recovered)
codename-agent backup restore "${restore[@]}" --dry-run
codename-agent backup restore "${restore[@]}" --confirm-plan "$RESTORE"
```

`verify` checks signatures, decryption and volume evidence or the database dump header. Database restore planning also runs the target's `pg_restore` over the complete dump.
Use the same catalog digest and a fresh database name. Set `RESTORE` to this plan's `confirmPlan`. The import runs in a single transaction in a staging database. A successful check precedes the final rename.

Declare an unused claim on the target writer's server and apply its plan. Use its `metadata.uid` as `NEW_CLAIM`.
Set `VOLUME_RESTORE` to the new volume plan's `confirmPlan`. Plan the separate mount only after `restored`.

```bash
codename volume-claim create restored-files --server-name node-2 --size 20Gi --dry-run
codename volume-claim list -o json
codename-agent backup verify "${read_args[@]}" --id "$VOLUME_ARCHIVE"
restore_files=("${read_args[@]}" "${files[@]}" --id "$VOLUME_ARCHIVE" --new-claim-id "$NEW_CLAIM")
codename-agent backup restore "${restore_files[@]}" --dry-run
codename-agent backup restore "${restore_files[@]}" --confirm-plan "$VOLUME_RESTORE"
codename volume-claim attach shop-files --claim-id "$NEW_CLAIM" --mount-path /recovered \
  --base-generation "$WRITER_GEN" --dry-run
```

The original mount stays in place. Resubmit and deploy the app, then check `/recovered`. Recovery and writer startup errors return failure. An interrupted volume initialization stays blocked from deployment until verified.

## Control plane policy

This policy protects **only the control plane database**. Use the node workflow for application data.
`BACKUP_SECRET` is the organization-scoped `backup` SecretRef ID. Use `--credential-id` instead when supplying an exact secret version ID.

```bash
codename backup-destination set --name archive --endpoint https://s3.example.test \
  --bucket cp-archives --credential-secret-id "$BACKUP_SECRET" --dry-run
codename backup-destination verify "$DEST"
codename backup-policy set --name daily --installation-id "$INSTALLATION" \
  --destination-id "$DEST" --retention-days 30 --dry-run
codename backup create --policy-id "$POLICY" --dry-run
codename backup verify "$BACKUP" --dry-run
```

`backup-destination verify` checks storage immediately and returns a nonzero status on failure. See [Control plane recovery](recovery.md).
