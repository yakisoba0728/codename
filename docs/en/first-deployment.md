# Deploy your first app to a Docker node

Use Bash to deploy an HTTP app named `hello` and check it before you expose it to the internet.
You can select the server, placement group, registry and app by name. A public domain and a separate edge
agent are only needed for the [HTTPS steps](#connect-a-domain-over-https).
Prepare an OCI image that serves HTTP on port 8080 and a CI job that can publish a [signed approval](#declaring-the-app).

## Use the wizard for Hello

For a private Docker workload and a public registry repository, follow the [guided quickstart](quickstart.md).
The wizard checks a saved human session and local management profile, and uses the same API, plan confirmation, separate approvals and MFA as the commands below. It rejects `--yes`. Only `first-run status` accepts non-interactive use.

```bash
codename first-run --context team --image "$IMAGE"
codename first-run status -o json
codename first-run hello --digest "$IMAGE_DIGEST"
```

Before the digest command, check the node is Ready and complete [CI approval](oci-approval.md) and [public key registration](oci-trust-install.md).
Omit `--digest` to stop after preparing the `primary` group and the `hello` application with a readiness probe on `/ready`. Existing mismatched group membership, app declarations and registry bindings stop the flow. Repeat any custom `--server-name`, `--group-name` and `--registry-name` on subsequent commands as appropriate.
Compare `rollbackRevision` in `codename first-run status` with the recorded healthy revision and restore it with `codename first-run hello --rollback-to "$V1_REVISION"`.

## Checking the target and the plan

### On a new installation

Follow [Start from a signed candidate](control-plane-install.md#start-from-a-signed-candidate) to verify the
bundle with an independently trusted installer. The `--bundled --isolation evaluation` options provision
dedicated PostgreSQL 18.7 in local Docker. If a node or the edge will run on another host, set `--gateway-ip`
to the control plane host's reachable private IPv4 address during installation.

On the installation host, check the [first administrator setup](first-admin.md) status.

```bash
sudo /usr/local/bin/codename setup --status -o json
```

Start registration only when the status check reports `next=begin`.

```bash
sudo /usr/local/bin/codename setup --account owner
```

Set a password, enroll your authenticator using the temporary file and check for `next=done`.
Keep the recovery key copy and one-time recovery codes safe offline. Switch to a regular user with
an unlocked OS keyring and use a fresh TOTP code. If you're already signed in, start with `context show`.

```bash
codename auth login --local --context team --account owner
codename context show
codename auth status -o json
codename status -o json
codename org list
```

`--local` uses `https://127.0.0.1:7400` and the installed management CA. On a host without a keyring,
[sign in over SSH from an administrator's workstation](first-admin.md#connection-profile-and-first-login).
Saving a scope requires a human login. Clear `CODENAME_TOKEN` and any conflicting `CODENAME_*` overrides first.

### Review and apply one plan at a time

**Every `--dry-run` command below creates a plan on the server.** Finish these steps each time before continuing.

1. Check the scope, target, changes, risk and expiry in the default table output. Add `-o table` if your default differs.
2. When the plan is `Ready`, run the complete `codename plan apply <plan ID> --plan-digest <reviewed plan digest>`
   line printed by the CLI. It contains the plan's `metadata.uid` and `status.digest`. The digest needs no extra
   ETag quotes. The CLI reads the plan again and checks the digest. Confirm the change and enter a fresh TOTP if prompted.
3. Wait for `Succeeded`. If the connection drops, resume with the printed `codename operation wait <operation ID>` command.

For `AwaitingApproval`, run the suggested `codename plan show <plan ID>` again after approval.
Create and review a new plan if the old one expires or changes. For `Held` or `PartiallyApplied`, check
`codename operation show <operation ID>` and the [error guide](../problems.md) (Korean) before retrying.

### Select the working scope

The initial organization is `default`. If the project and environment already exist, select all three levels
and skip to [Prepare the node and placement group](#prepare-the-node-and-placement-group).

```bash
codename context set-scope --org-name default --project-name storefront --environment-name staging
```

For a new project, select the organization, then review and apply the project plan.

```bash
codename context set-scope --org-name default
codename project create --name storefront --dry-run
```

Select the project, then review and apply the environment plan.

```bash
codename context set-scope --project-name storefront
codename env create --name staging --dry-run
```

Once creation succeeds, select the environment and check the saved scope.

```bash
codename context set-scope --environment-name staging
codename context show
```

`set-scope` verifies saved parents again. Selecting only a parent clears any previous child selections.
Subsequent commands use the saved scope.

## Prepare the node and placement group

**For public HTTPS, follow [Docker edge setup](../edge-install.md) (Korean) before issuing the first token.** The workload must be configured with a relay and allowed edge addresses from the start. If both nodes and the group are already registered, verify your scope and group membership and skip creation.

Follow [node installation](node-install.md) to enroll `node-2`, compare its fingerprint, approve it and
start its agent. Check that `spec.roles` includes `workload` and that the server is `Ready`.

```bash
codename server list -o json
codename placement-group list -o json
codename registry list -o json
```

If this environment already has access to a group, check its members and skip creation.
Registering a group in the organization with `placement-group set` does not grant environment access.
Use `placement-group apply` to create a group in the selected environment. If the name is taken,
choose another name and use it in the remaining steps.

```bash
codename placement-group apply --name primary --server-name node-2 --dry-run
```

- To select up to 100 Docker members, repeat `--server-name` or repeat `--server-id`. Choose one form.
  Use the server's `metadata.uid` for IDs. Kubernetes groups use `--cluster-id` alone.
- The 100-server limit includes a dedicated edge. A dual-role server counts once. Select the edge with `--edge-server-name` or `--edge-server-id`.
  If you've already [enrolled the edge](../edge-install.md) (Korean), add `--edge-server-name edge-1` now.
- The CLI checks every server page in the organization for exact names and verifies the required roles.
  If a name is missing or ambiguous, check `server list` and your context. For retries with a fixed
  `--idempotency-key`, use immutable IDs from the first request and keep the inputs unchanged.

## Declaring the app

The [Hello example](hello.md) includes two versions for deployment and rollback. Use `--health-path /ready` for Hello.
Prepare a prebuilt OCI image that the node can pull from an anonymously readable HTTPS repository.
The container should listen on HTTP port 8080 and return success at `/`. Enter a real, fully qualified
image name such as `registry.example.test/team/hello:v1`, replacing the example host and repository.
For a private registry, prepare a [pull secret](../secrets.md) (Korean) and pass its version ID to
`registry set` with `--pull-credential-id`.

```bash
read -r -p 'Registry host/repository:tag: ' IMAGE
codename registry set --name images --image "$IMAGE" --dry-run
```

Apply the plan and compare `origin` and `repository` in `codename registry list -o json`.
If the repository is already registered, skip `registry set` and replace `images` below with its existing name.

**The first revision requires a signed OCI approval.** Follow the [CI signing procedure](oci-approval.md).
For a managed single-host installation, [register the trust file](oci-trust-install.md) for the
organization, registry and generation. For manually configured services, set `CODENAME_OCI_TRUST_KEYS_FILE`
on both the API and worker. Have CI sign the digest and platforms and publish the
approval artifact in the same repository. The `artifact submit` command does not create that signature.

Create a new app using the same image.

```bash
codename app create hello --image "$IMAGE" --group-name primary --port 8080 --health-path / --dry-run
```

Review the `web` service, the `http` port and one placement named `default`. After applying, check the
declaration with `codename app status hello -o json`. Deployment starts the container in the next step.
For multiple services, volumes or workers, see the [declaration examples](../examples/README.md) (Korean).

## Registering the image and deploying

Get the manifest digest from your image push output or registry. Include `sha256:` and all 64 lowercase
hexadecimal digits. Use the same image digest in both commands below. Each plan has its own `--plan-digest`.

```bash
read -r -p 'Image manifest digest (include sha256:): ' IMAGE_DIGEST
codename artifact submit hello --registry-name images --digest "$IMAGE_DIGEST" --dry-run
```

Apply the artifact plan and check the digest in the artifact list. Then review and apply the deployment plan.

```bash
codename artifact list -o json
codename app deploy hello --registry-name images --digest "$IMAGE_DIGEST" --dry-run
```

The CLI finds `hello` in the selected environment and reads its current generation for each plan.
To deploy a new version from this repository, publish its signed approval and repeat these steps with the new digest.
For a separate app with a GitHub source and a build pool, use `app deploy` with the full commit SHA in
`--source-sha` and an approved `--build-pool-id` if needed. Image-only `evaluation` installations cannot request builds.

## Verifying and rolling back

```bash
codename app status hello -o json
codename release list hello -o json
codename revision list hello -o json
codename app logs hello --service web --limit 100 -o json
```

Check for one ready replica of `web` in `readyReplicas` and the intended active revision in the release's
`status.placements`. Use `codename app logs hello --service web --follow` for live logs and `Ctrl+C` to stop.
Docker collects up to 4 MiB of stdout and stderr per app and service by default.
See [application logs](../workload-logs.md) (Korean).

After a second deployment, review and apply this plan to return to a previous healthy revision.

```bash
codename release rollback hello --previous --dry-run
```

The CLI automatically selects a single placement. If there are several, find the desired `placementRef`
in `status.placements` from `app status` and pass one `--placement-id` at a time.
Recheck app status, releases and the actual response. A rollback leaves external database contents unchanged.

## Connect a domain over HTTPS

**Enroll a separate [Traefik edge agent](../edge-install.md) (Korean) before publishing.** Workload enrollment
alone does not provide HTTPS. If the group already has an edge, skip to route creation.
Otherwise, use `codename placement-group list -o json` to check the group's current `metadata.generation`,
members and region. Include the full desired configuration in the update. This example assumes one member,
`node-2`, and no region. Review and apply the group plan first.

```bash
read -r -p 'Current generation of primary: ' GROUP_GENERATION
codename placement-group apply --name primary --base-generation "$GROUP_GENERATION" \
  --server-name node-2 --edge-server-name edge-1 --dry-run
```

Point the app's A or AAAA record at the public edge address. Allow inbound TCP 80 for HTTP-01 and
443 for HTTPS. Choose a hostname distinct from the management host and omit the scheme and path.

```bash
read -r -p 'App hostname (for example, app.example.com): ' APP_HOST
codename route set --name hello-public --host "$APP_HOST" --app-name hello --group-name primary --dry-run
```

The defaults select the `http` port on `web`, direct edge exposure and manual DNS.
For the first binding, **before applying**, publish the TXT record using `txtName` and `txtValue` from
`status.ownershipChallenge` and wait for DNS propagation. If the plan expires, recheck the new TXT value.
Apply the reviewed plan and verify the route.

```bash
codename route list -o json
curl --fail --show-error "https://$APP_HOST/"
```

Check that `status.phase` is `Reconciled` and that the app responds as expected. The certificate expiry and
last probe time may stay empty until the next observation. See [domain diagnostics](../domains.md#확인) (Korean).
