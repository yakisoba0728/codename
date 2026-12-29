# Approve an OCI image in CI

After pushing a reviewed image, sign its immutable manifest digest and platform list. The control plane checks the organization, registry, generation and repository when the artifact is submitted. Keep the CI private key in the CI secret store.

## Check the registry binding

On the management host run `codename first-run status -o json` after selecting the scope and registering the image repository. Verify the repository and pass the public values `organization`, `registry` and `registryGeneration` to the CI job as `ORG`, `REGISTRY` and `REGISTRY_GENERATION`. For a manual installation use `codename context show`, `codename registry list -o json` and `codename registry show --org "$ORG" --registry-id "$REGISTRY" -o json`. Read the actual generation even for a fresh registry.

## Sign on a trusted CI runner

If the CI job has no dedicated Ed25519 PKCS#8 PEM key, generate it once in a private workspace.

```bash
umask 077
keys=$(mktemp -d) || exit 1
codename artifact keygen --ci-key-file "$keys/ci.pem"
```

Store that key in the CI secret store. Each job should receive it as an owner-only file at `CI_KEY_FILE`. Do not include the private key in logs, artifacts or control-plane files. Use a dedicated CI key independent of the product release key.

Set `IMAGE` to the actual pushed reference and `IMAGE_DIGEST` to the registry's manifest digest, including `sha256:`. This example is for a reviewed Linux amd64 image. For an index, list each included platform with a separate `--platform` flag. Use a new output directory for each signature.

```bash
set -eu
umask 077
out=$(mktemp -d)
codename artifact sign --org "$ORG" --registry-id "$REGISTRY" \
  --registry-generation "$REGISTRY_GENERATION" \
  --image "$IMAGE" --digest "$IMAGE_DIGEST" --platform linux/amd64 \
  --ci-key-file "$CI_KEY_FILE" --annotation-file "$out/approval.json" \
  --trust-file "$out/trust.json" -o json > "$out/signed.json"
jq -e '{organization,registry,registryGeneration,subject,platforms,artifactType,publicKeySha256,trustFileSha256}' "$out/signed.json"
```

Both key generation and signing are offline commands. Check the resulting `subject` and `platforms` against the build and push. Send only the public `trust.json` to the installation operator. Deliver the file hash `trustFileSha256` and the public key fingerprint `publicKeySha256` through an independent authenticated channel. The operator [registers that binding](oci-trust-install.md). When the key and binding are unchanged you may omit `--trust-file` on subsequent signatures.

## Attach the approval

Publish to the same registry repository using a CI identity with the necessary permission and ORAS. Check for an existing approval for this exact subject before attaching another.

```bash
subject=$(jq -er '.subject' "$out/signed.json")
artifact_type=$(jq -er '.artifactType' "$out/signed.json")
oras attach --artifact-type "$artifact_type" \
  --annotation-file "$out/approval.json" "$subject"
```

Once the binding has been loaded and the approval is available, deploy the signed `IMAGE_DIGEST` using [the wizard](quickstart.md#deploy-and-verify-v1) or [individual commands](first-deployment.md#registering-the-image-and-deploying). Recheck the registry generation if settings change. A new generation needs a new binding and approval.
