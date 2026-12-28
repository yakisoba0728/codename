#!/usr/bin/env bash
# Keyless signing for .github/workflows/release.yml, run by the signing job only (the one job that holds
# id-token: write). It signs, attests and publishes what ci-build.sh produced; it builds nothing.
#
#   ci-sign.sh BUNDLE COSIGN
#
# needs SOURCE, CHANNEL, VERSION (from ci-plan.sh) and the GITHUB_* variables of the run. Docker must be
# logged in to ghcr.io with push rights.
set -euo pipefail
umask 022

fail() { printf '::error::%s\n' "$*" >&2; exit 1; }

[[ $# == 2 ]] || fail '사용법: ci-sign.sh BUNDLE COSIGN'
bundle=$(realpath -- "$1")
cosign=$(realpath -- "$2")
source=${SOURCE:?}; channel=${CHANNEL:?}; version=${VERSION:?}
repository=${GITHUB_REPOSITORY:?}
[[ $repository == codename-dev/codename ]] || fail '공식 출시 저장소에서만 서명합니다.'
# D-058: exact identity and issuer, the values installations pin (06 §4.4, 12 §8.3).
identity="https://github.com/$repository/.github/workflows/release.yml@refs/heads/main"
issuer=https://token.actions.githubusercontent.com
[[ ${GITHUB_WORKFLOW_REF:?} == "$repository/.github/workflows/release.yml@refs/heads/main" ]] ||
    fail "서명 신원이 출시 신원과 다릅니다. $GITHUB_WORKFLOW_REF"
export COSIGN_YES=true
verify_flags=(--certificate-identity "$identity" --certificate-oidc-issuer "$issuer")

cd -- "$bundle"
[[ $(<SOURCE_COMMIT) == "$source" && $(<CHANNEL) == "$channel" && $(<VERSION) == "$version" ]] ||
    fail '번들의 소스·채널·버전이 계획과 다릅니다.'
binaries=(codename codename-server codename-agent goose)
for name in "${binaries[@]}"; do
    [[ -x linux-amd64/$name && -s sbom/$name.spdx.json ]] || fail "실행 파일 또는 SBOM이 없습니다. $name"
    read -r digest _ < <(sha256sum -- "linux-amd64/$name")
    awk -F '\t' -v name="$name" -v hash="sha256:$digest" \
        '$1 == "linux/amd64" && $2 == name { rows++; if ($3 == hash && NF == 3) matched++ } END { exit !(rows == 1 && matched == 1) }' \
        BOM.tsv || fail "실행 파일과 BOM이 일치하지 않습니다. $name"
done
index_digest=$(awk -F '\t' '$1 == "index" && $2 == "codename/connector" {print $3}' BOM.tsv)
manifest_digest=$(awk -F '\t' '$1 == "linux/amd64" && $2 == "codename/connector" {print $3}' BOM.tsv)
[[ $index_digest =~ ^sha256:[a-f0-9]{64}$ && $manifest_digest =~ ^sha256:[a-f0-9]{64}$ ]] || fail 'BOM의 커넥터 digest가 올바르지 않습니다.'

# SLSA v1 provenance: who built what from which source, linked to the run (06 §9.3).
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
server=${GITHUB_SERVER_URL:-https://github.com}
jq -n --arg repo "$server/$repository" --arg identity "$identity" --arg source "$source" \
    --arg workflow_sha "${GITHUB_SHA:?}" --arg channel "$channel" --arg version "$version" \
    --arg event "${GITHUB_EVENT_NAME:?}" --arg run "$server/$repository/actions/runs/${GITHUB_RUN_ID:?}/attempts/${GITHUB_RUN_ATTEMPT:?}" \
    --arg now "$now" '{
        buildDefinition: {
            buildType: "https://actions.github.io/buildtypes/workflow/v1",
            externalParameters: {
                workflow: {ref: "refs/heads/main", repository: $repo, path: ".github/workflows/release.yml"},
                inputs: {channel: $channel, version: $version, source: $source}
            },
            internalParameters: {github: {event_name: $event, runner_environment: "github-hosted"}},
            resolvedDependencies: [
                {uri: ("git+" + $repo + ".git"), digest: {gitCommit: $source}, name: "source"},
                {uri: ("git+" + $repo + ".git@refs/heads/main"), digest: {gitCommit: $workflow_sha}, name: "workflow"}
            ]
        },
        runDetails: {builder: {id: $identity}, metadata: {invocationId: $run, startedOn: $now}}
    }' > "$RUNNER_TEMP/provenance.json"

# --- connector image: publish the built layout, then sign and attest by digest ---
image=ghcr.io/$repository/connector
pushed=$(cd -- "$GITHUB_WORKSPACE" && GOFLAGS=-mod=readonly go run scripts/release/publish-layout.go \
    "$bundle/oci" "$image:$source" "$index_digest")
[[ $pushed == "$image@$index_digest" ]] || fail "게시한 커넥터 digest가 다릅니다. $pushed"
for digest in "$index_digest" "$manifest_digest"; do
    target=$image@$digest
    "$cosign" sign -a "source=$source" -a "version=$version" -a "channel=$channel" "$target"
    "$cosign" verify "${verify_flags[@]}" -a "source=$source" "$target" >/dev/null
done
"$cosign" attest --type slsaprovenance1 --predicate "$RUNNER_TEMP/provenance.json" "$image@$index_digest"
"$cosign" attest --type spdxjson --predicate sbom/codename-connector.spdx.json "$image@$index_digest"
"$cosign" verify-attestation --type slsaprovenance1 "${verify_flags[@]}" "$image@$index_digest" >/dev/null
"$cosign" verify-attestation --type spdxjson "${verify_flags[@]}" "$image@$index_digest" >/dev/null
printf '%s\n' "$image@$index_digest" > CONNECTOR_IMAGE

# --- files: one signed checksum manifest, plus a provenance and an SBOM attestation per binary ---
sign_manifest() {
    find . -type f ! -path ./SHA256SUMS ! -path ./SHA256SUMS.sigstore.json -printf '%P\0' |
        LC_ALL=C sort -z | xargs -0 -r sha256sum -- > SHA256SUMS
    "$cosign" sign-blob --bundle SHA256SUMS.sigstore.json SHA256SUMS
}
mkdir attestations
for name in "${binaries[@]}"; do
    file=linux-amd64/$name
    "$cosign" attest-blob --type slsaprovenance1 --predicate "$RUNNER_TEMP/provenance.json" \
        --bundle "attestations/$name.provenance.sigstore.json" "$file"
    "$cosign" attest-blob --type spdxjson --predicate "sbom/$name.spdx.json" \
        --bundle "attestations/$name.spdx.sigstore.json" "$file"
done
sign_manifest
verify_files() {
    "$cosign" verify-blob "${verify_flags[@]}" --bundle SHA256SUMS.sigstore.json SHA256SUMS
    sha256sum --check --strict --quiet SHA256SUMS
    for name in "${binaries[@]}"; do
        "$cosign" verify-blob-attestation "${verify_flags[@]}" --type slsaprovenance1 \
            --bundle "attestations/$name.provenance.sigstore.json" "linux-amd64/$name"
        "$cosign" verify-blob-attestation "${verify_flags[@]}" --type spdxjson \
            --bundle "attestations/$name.spdx.sigstore.json" "linux-amd64/$name"
    done
}
verify_files

# --- install package: the whole signed directory as one OCI blob, signed the same way ---
package=$RUNNER_TEMP/candidate-linux-amd64.tar.gz
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -czf "$package" .
package_repo=ghcr.io/$repository/install
package_ref=$("$cosign" upload blob --ct application/vnd.codename.release.v1.tar+gzip \
    -f "$package:linux/amd64" "$package_repo:$source")
[[ ${package_ref%@*} == "$package_repo" && ${package_ref##*@} =~ ^sha256:[a-f0-9]{64}$ ]] ||
    fail "패키지 참조가 올바르지 않습니다. $package_ref"
"$cosign" sign -a "source=$source" -a "version=$version" -a "channel=$channel" "$package_ref"
"$cosign" verify "${verify_flags[@]}" -a "source=$source" "$package_ref" >/dev/null
printf '%s\n' "$package_ref" > PACKAGE_OCI
read -r package_digest _ < <(sha256sum -- "$package")
printf 'sha256:%s\n' "$package_digest" > PACKAGE_BLOB_DIGEST
# The archive was sealed before its own digest and reference were known; the checksum manifest is signed
# again so the directory that is distributed is fully covered.
sign_manifest
verify_files

if [[ -n ${GITHUB_OUTPUT:-} ]]; then
    {
        printf 'connector=%s\n' "$image@$index_digest"
        printf 'package=%s\n' "$package_ref"
    } >> "$GITHUB_OUTPUT"
fi
