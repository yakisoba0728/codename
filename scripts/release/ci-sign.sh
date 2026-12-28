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
unexpected=$(find . ! -type d ! -type f -print -quit)
[[ -z $unexpected ]] || fail "번들에 일반 파일이 아닌 항목이 있습니다. $unexpected"
[[ $(<SOURCE_COMMIT) == "$source" && $(<CHANNEL) == "$channel" && $(<VERSION) == "$version" ]] ||
    fail '번들의 소스·채널·버전이 계획과 다릅니다.'
for output in attestations CONNECTOR_IMAGE PACKAGE_OCI PACKAGE_BLOB_DIGEST SHA256SUMS SHA256SUMS.sigstore.json; do
    [[ ! -e $output ]] || fail "서명 전 번들에 출시 결과물이 있습니다. $output"
done

bom_digest() {
    local digest
    digest=$(awk -F '\t' -v platform="$1" -v name="$2" '
        $1 == platform && $2 == name { rows++; if (NF == 3) print $3 }
        END { exit rows != 1 }' BOM.tsv) || fail "BOM에 대상 행이 하나여야 합니다. $1 $2"
    [[ $digest =~ ^sha256:[a-f0-9]{64}$ ]] || fail "BOM의 digest가 올바르지 않습니다. $1 $2"
    printf '%s\n' "$digest"
}

check_digest() {
    [[ $2 =~ ^sha256:[a-f0-9]{64}$ && -f $1 && -s $1 ]] || fail "파일 또는 digest가 올바르지 않습니다. $1"
    printf '%s  %s\n' "${2#sha256:}" "$1" | sha256sum --check --strict --quiet ||
        fail "파일과 digest가 일치하지 않습니다. $1"
}

# Syft records the scanned file or platform manifest on the document's root package.
check_spdx() {
    jq -e --arg name "$1" --arg purpose "$2" --arg version "$3" --arg sha "${4#sha256:}" '
        [.relationships[] | select(.spdxElementId == "SPDXRef-DOCUMENT" and .relationshipType == "DESCRIBES")
         | .relatedSpdxElement] as $roots |
        [.packages[] | select(.SPDXID == $roots[0])] as $packages |
        .name == $name and ($roots | length == 1) and ($packages | length == 1) and
        ($packages[0] | .name == $name and .primaryPackagePurpose == $purpose and .versionInfo == $version
         and [.checksums[] | select(.algorithm == "SHA256") | .checksumValue] == [$sha])
    ' "sbom/$1.spdx.json" >/dev/null || fail "SBOM과 서명 대상이 일치하지 않습니다. $1"
}

binaries=(codename codename-server codename-agent goose)
for name in "${binaries[@]}"; do
    file=linux-amd64/$name
    [[ -x $file && ! -e $file.sigstore.json ]] || fail "서명 전 실행 파일을 확인하세요. $file"
    # Match the updater's maxArtifact and maxBundle (internal/platform/update/repository.go).
    (( $(stat -c %s -- "$file") <= 256 * 1024 * 1024 )) || fail "실행 파일이 너무 큽니다. $file"
    digest=$(bom_digest linux/amd64 "$name")
    check_digest "$file" "$digest"
    revision=$source
    if [[ $name == goose ]]; then
        revision=$(awk -F '|' '$1 == "tool" && $2 == "goose" {print $4}' tools/versions.lock)
        [[ -n $revision ]] || fail 'goose 잠금 버전이 없습니다.'
    fi
    check_spdx "$name" FILE "$revision" "$digest"
done

# Check the platform's membership in the index before signing either digest.
index_digest=$(bom_digest index codename/connector)
manifest_digest=$(bom_digest linux/amd64 codename/connector)
manifest=oci/blobs/sha256/${manifest_digest#sha256:}
jq -e '.imageLayoutVersion == "1.0.0"' oci/oci-layout >/dev/null || fail '커넥터 OCI 레이아웃을 확인하세요.'
check_digest oci/index.json "$index_digest"
check_digest "$manifest" "$manifest_digest"
jq -e --arg digest "$manifest_digest" --argjson size "$(stat -c %s -- "$manifest")" '
    .schemaVersion == 2 and (.manifests | length == 1) and
    (.manifests[0] | .platform.os == "linux" and .platform.architecture == "amd64" and
     .digest == $digest and .size == $size)
' oci/index.json >/dev/null || fail '커넥터의 OCI 인덱스와 플랫폼 매니페스트가 일치하지 않습니다.'
jq -er '(.config, .layers[]) | [.digest, .size] | @tsv' "$manifest" | while IFS=$'\t' read -r digest size; do
    blob=oci/blobs/sha256/${digest#sha256:}
    check_digest "$blob" "$digest"
    [[ $(stat -c %s -- "$blob") == "$size" ]] || fail "커넥터의 OCI blob 크기가 다릅니다. $digest"
done
config_digest=$(jq -er '.config.digest' "$manifest")
jq -e '.os == "linux" and .architecture == "amd64"' "oci/blobs/sha256/${config_digest#sha256:}" >/dev/null ||
    fail '커넥터의 플랫폼이 linux/amd64가 아닙니다.'
check_spdx codename-connector CONTAINER "$manifest_digest" "$manifest_digest"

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

# Finish all local signing and verification before the first registry write. The
# connector reference is known from the checked layout, even before it is pushed.
image=ghcr.io/$repository/connector
printf '%s\n' "$image@$index_digest" > CONNECTOR_IMAGE

# The updater verifies the raw executable. Neither a checksum signature nor a
# DSSE attestation is a substitute for the matching sibling Sigstore bundle.
mkdir attestations
for name in "${binaries[@]}"; do
    file=linux-amd64/$name
    "$cosign" sign-blob --bundle "$file.sigstore.json" "$file"
    "$cosign" attest-blob --type slsaprovenance1 --predicate "$RUNNER_TEMP/provenance.json" \
        --bundle "attestations/$name.provenance.sigstore.json" "$file"
    "$cosign" attest-blob --type spdxjson --predicate "sbom/$name.spdx.json" \
        --bundle "attestations/$name.spdx.sigstore.json" "$file"
done

sign_manifest() {
    find . -type f ! -path ./SHA256SUMS ! -path ./SHA256SUMS.sigstore.json -printf '%P\0' |
        LC_ALL=C sort -z | xargs -0 -r sha256sum -- > SHA256SUMS
    "$cosign" sign-blob --bundle SHA256SUMS.sigstore.json SHA256SUMS
}

verify_files() {
    local name file
    [[ -s SHA256SUMS.sigstore.json ]] || fail '체크섬 목록 서명이 없습니다.'
    "$cosign" verify-blob "${verify_flags[@]}" --bundle SHA256SUMS.sigstore.json SHA256SUMS
    sha256sum --check --strict --quiet SHA256SUMS
    for name in "${binaries[@]}"; do
        file=linux-amd64/$name
        [[ -f $file.sigstore.json && -s $file.sigstore.json && -s attestations/$name.provenance.sigstore.json &&
           -s attestations/$name.spdx.sigstore.json ]] || fail "실행 파일의 서명 또는 증명이 없습니다. $file"
        (( $(stat -c %s -- "$file.sigstore.json") <= 1024 * 1024 )) || fail "서명 번들이 너무 큽니다. $file"
        "$cosign" verify-blob "${verify_flags[@]}" --bundle "$file.sigstore.json" "$file"
        "$cosign" verify-blob-attestation "${verify_flags[@]}" --type slsaprovenance1 \
            --bundle "attestations/$name.provenance.sigstore.json" "$file"
        "$cosign" verify-blob-attestation "${verify_flags[@]}" --type spdxjson \
            --bundle "attestations/$name.spdx.sigstore.json" "$file"
    done
}
sign_manifest
verify_files
package=$RUNNER_TEMP/candidate-linux-amd64.tar.gz
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -czf "$package" .

# --- connector image: publish the built layout, then sign and attest by digest ---
pushed=$(cd -- "$GITHUB_WORKSPACE" && GOFLAGS=-mod=readonly go run scripts/release/publish-layout.go \
    "$bundle/oci" "$image:$source" "$index_digest")
[[ $pushed == "$image@$index_digest" ]] || fail "게시한 커넥터 digest가 다릅니다. $pushed"
for digest in "$index_digest" "$manifest_digest"; do
    target=$image@$digest
    "$cosign" sign -a "source=$source" -a "version=$version" -a "channel=$channel" "$target"
    "$cosign" verify "${verify_flags[@]}" -a "source=$source" -a "version=$version" -a "channel=$channel" "$target" >/dev/null
done
"$cosign" attest --type slsaprovenance1 --predicate "$RUNNER_TEMP/provenance.json" "$image@$index_digest"
"$cosign" attest --type spdxjson --predicate sbom/codename-connector.spdx.json "$image@$index_digest"
"$cosign" verify-attestation --type slsaprovenance1 "${verify_flags[@]}" "$image@$index_digest" >/dev/null
"$cosign" verify-attestation --type spdxjson "${verify_flags[@]}" "$image@$index_digest" >/dev/null

# --- install package: the whole signed directory as one OCI blob, signed the same way ---
package_repo=ghcr.io/$repository/install
package_ref=$("$cosign" upload blob --ct application/vnd.codename.release.v1.tar+gzip \
    -f "$package:linux/amd64" "$package_repo:$source")
[[ ${package_ref%@*} == "$package_repo" && ${package_ref##*@} =~ ^sha256:[a-f0-9]{64}$ ]] ||
    fail "패키지 참조가 올바르지 않습니다. $package_ref"
"$cosign" sign -a "source=$source" -a "version=$version" -a "channel=$channel" "$package_ref"
"$cosign" verify "${verify_flags[@]}" -a "source=$source" -a "version=$version" -a "channel=$channel" "$package_ref" >/dev/null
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
