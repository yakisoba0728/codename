# Preview and plan a private app from a development template

[한국어](../app-templates.md) · [Design decision in Korean](../design/rulings/development-app-templates.md)

**These three examples have no official support or runtime certification.** The CLI ships a fixed development snapshot with test signatures. It verifies the exact index pin, signatures, expiry, revocations, OCI manifest and document locally. There is no public catalog, official release signature or online revocation feed. An expired snapshot requires a current CLI build. Never change the clock to use an expired example.

## Choose an example

```bash
codename template list
codename template show uptime-kuma
codename template show uptime-kuma -o json
```

Use the selected row's `version` and **template** `digest`. The `image` index, `platformDigest` for Linux amd64 and the eventual change plan digest serve different purposes. Each example creates **one** private application with a single replica on one Docker server. The target must have at least one CPU, 1 GiB total RAM and the listed workload capabilities. This matrix accepts workload compatibility version `0.2.0` only. The capacity check does not reserve resources.

| Example and sample output | Inputs in addition to the server and group | Before deployment |
|---|---|---|
| [PostgreSQL 18.7](../examples/template-postgresql.json) | `--volume-claim-id` and `--password-secret-id` | Use a new local claim and the environment runtime SecretRef ID. The existing PostgreSQL profile delivers the password as a file. |
| [Uptime Kuma 2.5.13 rootless](../examples/template-uptime-kuma.json) | `--volume-claim-id` | Use a new local claim for `/app/data`. Only a fresh volume for the pinned image is initialized with UID and GID 10000 and mode 0700. Docker socket monitors and embedded MariaDB are outside this example. |
| [Umami 3.5.1](../examples/template-umami.json) | `--database-url-secret-id` and `--app-secret-id` | Supply two different operator-managed runtime SecretRefs for `DATABASE_URL` and `APP_SECRET` via `compat`. Use a dedicated, authorized application account on a reachable PostgreSQL database. |

Select the [environment, workload server and group](first-deployment.md). Use `metadata.uid` for each reference. For an app with storage, prepare an unused `ReadWriteOnce` claim of at least 1 GiB on that server. For example, review `codename volume-claim create status-data --server-id "$SERVER" --size 2Gi --dry-run` and apply its ordinary plan first. Check `codename volume-claim list -o json` and `codename secret list -o json`.

For PostgreSQL, [prepare the password](data-workloads.md#private-postgresql-18) separately. For Umami, pipe each value privately to `codename secret set KEY --purpose runtime --base-generation 0 --from-stdin --dry-run` in the selected project and environment. Apply each reviewed secret plan. Keep values out of flags and rendered files. Never use a database administrator credential or copy a platform-generated file-only secret to an environment variable.

## Preview offline

This Bash example assumes an organization registry with an [approved image](oci-approval.md). Set `MIRROR` to the untagged `host/repository@sha256:…` preserving the complete upstream image index digest. If your organization has approved the exact upstream reference, omit `--image`. Set `VERSION` and `TEMPLATE_DIGEST` from `template show uptime-kuma` and supply your group, server and claim IDs.

```bash
args=(status --template uptime-kuma --template-version "$VERSION"
  --template-digest "$TEMPLATE_DIGEST" --accept-development
  --group-id "$GROUP" --server-id "$SERVER" --volume-claim-id "$CLAIM"
  --image "$MIRROR")
codename template preview "${args[@]}" -o json
codename template render "${args[@]}" --spec-file status.json
```

The file must be new. It contains an ordinary `SpecPlan` with `baseGenerations["Application/status"] = 0`. Console import reviews that declaration independently. The file carries no template authority, node attestation or live reference checks.

## Check the node and review the plan

On the enrolled workload server, have the node owner set `NODE` to the existing trusted state directory and run the following in a private directory.

```bash
(
  umask 077
  set -C
  codename-agent template-target --state-dir "$NODE" > status-target.json
)
```

Transfer the report securely to the management machine. It contains public enrollment identifiers and observed engine capacity. Leave keys and node state on the server. The report expires after 15 minutes or at certificate expiry, whichever comes first. Use a new filename for a fresh report.

```bash
codename template plan "${args[@]}" --target-file status-target.json -o json
```

This creates a server plan. Check the organization, project, environment, server, single `add /Application/status` change, expiry and `status.digest`. Save the generated request ID printed on stderr as `REQUEST_KEY`, or reuse the `--idempotency-key` you supplied. After any required approvals, set `PLAN_DIGEST` to the reviewed plan digest. Repeat the same inputs with a current report.

```bash
codename template apply "${args[@]}" --target-file status-target.json \
  --idempotency-key "$REQUEST_KEY" --plan-digest "$PLAN_DIGEST"
```

The CLI rechecks the catalog, agent enrollment, target, group, claim and secret versions after confirmation and MFA. If anything changed during review, check the references and review a new plan. For a retry, keep the same request key and digest. An already applied plan identifies its original operation. Generic `plan apply` has no template-specific checks.

## Submit the image and deploy

Wait for the declaration operation to succeed. For this mirror example, use the registered repository name and `IMAGE_DIGEST` from the image index. Review and apply **each** ordinary plan with `codename plan apply "$PLAN" --plan-digest "$DIGEST"` and wait for success before continuing.

```bash
IMAGE_DIGEST=${MIRROR##*@}
codename artifact submit status --registry-name "$REGISTRY" --digest "$IMAGE_DIGEST" --dry-run
codename app deploy status --registry-name "$REGISTRY" --digest "$IMAGE_DIGEST" --dry-run
codename app status status -o json
```

For PostgreSQL use [data-service submit and deploy](data-workloads.md#private-postgresql-18). Check readiness privately, including Kuma HTTP 3001 or Umami HTTP 3000 `/api/heartbeat`. Set up the administrator and change any initial password before considering a separate `Route`. No template opens a host port, creates DNS or restores data. Verify backups and [restore to a new target](data-workloads.md#restore-to-a-new-target) separately.

### Before deployment

- **Kuma** skips the copy of image ownership onto a new `/app/data` volume. Existing volumes keep their ownership and data. If an earlier attempt failed with a write permission error, preserve the data and plan with a new claim.
- **Umami** needs PostgreSQL access from its private app network. The template does not connect networks, create a database or provision an account. A `DATABASE_URL` alone cannot connect an isolated app to an external database or another app. Confirm reachability before deploying.

See the [image and configuration references](../research/sources-app-templates.md) and [isolated test scope](../design/rulings/development-app-templates.md). Normal registry, signature and deployment checks apply.
