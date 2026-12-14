# Deploy your first app to a Docker node

Run an OCI image that listens on HTTP 8080 on an approved Docker node. You need to know the repository and the manifest digest of the image you prepared. The commands use Bash and jq. If you are starting from installation, first go through the [control plane](control-plane-install.md), the [first administrator](first-admin.md) and [node enrollment](node-install.md).

## Checking the target and the plan

Set the management address, organization, project and environment in the [CLI connection settings](cli.md). Check that the PlacementGroup you will use below has a workload node attached. If you need logs, turn on [application log collection](../workload-logs.md) (Korean) before deploying.

```bash
codename status
codename auth status
codename server list -o json
codename placement-group list -o json
codename registry list -o json
```

Every write example below only creates a plan on the server, using `--dry-run`. **Each time a plan appears**, check its target and diff, apply it with the following steps, and then move to the next step. `PLAN` is the `metadata.uid` of the plan, and `DIGEST` is the `status.digest` you reviewed. Pass the value including the quotes to `--if-match`. The image digest and the plan digest serve different purposes.

```bash
codename plan show "$PLAN" -o json
codename plan apply "$PLAN" --if-match "\"$DIGEST\""
```

If someone else's approval is needed, query the same plan again after the approval is finished. If the connection dropped while waiting, continue with `codename operation wait "$OPERATION"`. Do not submit the same change again before `Succeeded` is confirmed.

## Declaring the app

Copy the [example JSON](../examples/application.json) to `application.json` in your working directory. Replace `groupRef` with the real PlacementGroup UID and `source.image` with an image from a registered repository. If there is no registry, first register one in the organization with `codename registry set`. For example, the origin of the example image is `https://registry.example.test` and the repository is `team/hello`. Replace the example domain with your real access address.
Other declaration shapes, such as volumes, secrets, Git sources and workers, are in the [examples collection](../examples/README.md).

```bash
codename spec validate --from-stdin -o json < application.json
codename spec diff --from-stdin -o json < application.json
jq '. + {baseGenerations: {"Application/hello": 0}}' application.json > create.json
codename spec apply --request-file create.json --dry-run -o json
```

In the validation response, check that `valid` is true and that the diff is the one new app you intended. `Application/hello` is a key combining the kind and the name of the declaration. Use generation 0 only for a new app. For a change to an existing app, put in the current `metadata.generation`. After applying, find the UID of the new app in `codename app list -o json` and set it as `APP`.

## Registering the image and deploying

`REGISTRY` is the UID of the registered registry, and `IMAGE` is the manifest's `sha256:` prefix followed by 64 hexadecimal digits. The image must exist in the repository the app references.

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg r "$REGISTRY" --arg d "$IMAGE" \
  '{baseGeneration:$g,registryRef:$r,digest:$d}' > artifact.json
codename artifact submit "$APP" --request-file artifact.json --dry-run -o json
```

Apply the plan above and check the digest in `codename artifact list -o json`. Read the app generation again and deploy the registered image.

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg d "$IMAGE" \
  '{baseGeneration:$g,oci:{digest:$d}}' > deploy.json
codename app deploy "$APP" --request-file deploy.json --dry-run -o json
```

For an app with a GitHub source and a build pool attached, specify the full `sourceSha` of the approved commit, and `buildPoolRef` if needed, in a `git` object instead of `oci` in the deploy body. In an image-only `evaluation` configuration you cannot request a build. Approving a manual deployment invalidates any GitHub observation that was waiting before.

## Verifying and rolling back

```bash
codename app status "$APP" -o json
codename release list "$APP" -o json
codename revision list "$APP" -o json
codename app logs "$APP" --service web --follow
```

The example deploys only the app. Exposing it externally needs a separate route and DNS configuration. For an existing route, check the reconciliation state of the current generation, the last probe and the certificate expiry date with `codename route list` and `codename route show "$ROUTE" -o json`. Right after a route is applied, the expiry date may be empty until the next probe.

To roll back to a previous version after a second deployment, take the target UID in `spec.placementRefs` and the `spec.revisionRef` from the app's previous successful Release, and set them as `PLACEMENT` and `REVISION` respectively. If there are several placements, confirm the placements you really want to roll back one at a time.

```bash
generation=$(codename app status "$APP" -o json | jq -er '.metadata.generation')
jq -n --argjson g "$generation" --arg p "$PLACEMENT" --arg r "$REVISION" \
  '{baseGeneration:$g,placementRef:$p,revisionRef:$r}' > rollback.json
codename release rollback "$APP" --request-file rollback.json --dry-run -o json
```

After applying, check the per-placement Revision and the actual response again. If the state is `Held` or `PartiallyApplied`, first check the [error guide](../problems.md) (Korean) and the Operation history. An app rollback does not revert the contents of an external database.
