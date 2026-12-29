# Deploy, replace and roll back Hello

Use this small HTTP app to try two versions of the same service. It listens on port 8080, runs as UID 65532 and stores no data. The home page displays the version. `GET /ready` returns `ok` and `GET /version.txt` returns `v1` or `v2`.

For one private Docker node, use the build steps below with the [guided quickstart](quickstart.md#deploy-and-verify-v1).
`codename first-run hello --digest "$IMAGE_DIGEST"` prepares missing resources and asks you to review submission and deployment separately.
Record v1's `activeRevision` from `codename first-run status -o json`, deploy v2, then use `codename first-run hello --rollback-to "$V1_REVISION"`
only after confirming the reported `rollbackRevision` matches your record.

## Build and check both versions

Use Bash and Docker Buildx on a Linux amd64 build host. Start at the repository root. The [Dockerfile](../examples/hello/Dockerfile) uses the BusyBox image pinned in [versions.lock](../../tools/versions.lock). The first build may download that image. Supply the registry host and repository without a tag, for example `registry.example.test/team/hello`. Use tags reserved for this exercise.

```bash
set -euo pipefail
cd docs/examples/hello
read -r -p 'Registry host and repository ' REPOSITORY
for version in v1 v2; do
  docker build --platform linux/amd64 --network=none --provenance=false --load \
    --build-arg RELEASE="$version" --tag "$REPOSITORY:$version" .
  bash check.sh "$REPOSITORY:$version" "$version"
done
```

The [check script](../examples/hello/check.sh) runs each image with a read-only filesystem and queries all three paths over container loopback. It opens no host ports. An operator with a prepared [integration lab](../../test/e2e/README.md) can run `python3 -I scripts/lab/suite.py e2e-hello` from the source root to exercise the deployment and rollback in the lab registry.

## Deploy v1

1. Follow [initial setup and plan review](first-deployment.md#checking-the-target-and-the-plan). Confirm the target organization, environment and registry before publishing from CI.
2. Run `docker push "$REPOSITORY:v1"`. Keep the manifest digest reported by the registry. The local image ID refers to a different object.
3. [Register the image and declare the app](first-deployment.md#declaring-the-app) with `IMAGE` set to `$REPOSITORY:v1`. Use the same registry for both versions. Select `--port 8080 --health-path /ready` when creating the app.
4. Have CI sign the digest for `linux/amd64`. Register the CI public key on the control plane and attach the approval to the image. Then [submit the artifact and deploy](first-deployment.md#registering-the-image-and-deploying) with that digest. Review and apply each plan separately.
5. Check `codename app status hello -o json` for one ready replica. Run `codename release list hello -o json` and record `status.placements[0].activeRevision` from the latest release.

If you [connect an HTTPS route](first-deployment.md#connect-a-domain-over-https), repeat these requests after each change.

```bash
read -r -p 'App hostname ' HOST
curl -fsS "https://$HOST/ready"
curl -fsS "https://$HOST/version.txt"
```

## Replace v1 with v2 and restore v1

Push `"$REPOSITORY:v2"` and sign its new digest. Attach its approval, submit the artifact and deploy it to the same app. You can reuse the registered public key while the CI key and registry binding remain unchanged. The active revision should change and the HTTPS version endpoint should now return `v2`.

Run `codename release rollback hello --previous --dry-run`. Check the planned target against the first revision before you [apply the rollback](first-deployment.md#verifying-and-rolling-back). After it succeeds, verify that the CLI reports the original revision and the HTTPS response is `v1` again. App rollback leaves external databases and persistent volumes unchanged.
