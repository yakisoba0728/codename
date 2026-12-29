#!/usr/bin/env bash
# Offline Linux amd64 test. Supply the pinned cosign and a populated Go module
# cache. The staging tool and updater invoke cosign for offline verification.
set -euo pipefail
umask 077
[[ $# == 1 ]] || { echo 'usage: test-ci-sign.sh COSIGN' >&2; exit 2; }
cosign=$(realpath -e -- "$1")
cd -- "$(dirname -- "$0")/../.."
here=$PWD/scripts/release
expected=$(awk -F '|' '$2 == "cosign" && $4 == "linux-amd64" {print $6}' tools/runner-tool-releases.lock)
printf '%s  %s\n' "$expected" "$cosign" | sha256sum --check --strict --quiet
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
export CI_SIGN_FIXTURE=$scratch CODENAME_TEST_COSIGN=$cosign GOPROXY=off GOTOOLCHAIN=local GOWORK=off
mkdir "$scratch/bin"
for tool in go cosign; do install -m 0700 "$here/testdata/ci-sign/tool.sh" "$scratch/bin/$tool"; done

source_sha=0123456789abcdef0123456789abcdef01234567
version=v0.1.0-rc.1
names=(codename codename-server codename-agent goose)
digest() { sha256sum -- "$1" | awk '{print "sha256:" $1}'; }
spdx() {
    jq -n --arg name "$1" --arg purpose "$2" --arg version "$3" --arg sha "${4#sha256:}" '{
        spdxVersion: "SPDX-2.3", name: $name,
        relationships: [{spdxElementId:"SPDXRef-DOCUMENT", relationshipType:"DESCRIBES", relatedSpdxElement:"SPDXRef-Root"}],
        packages: [{SPDXID:"SPDXRef-Root", name:$name, primaryPackagePurpose:$purpose, versionInfo:$version,
                    checksums:[{algorithm:"SHA256", checksumValue:$sha}]}]
    }' > "sbom/$1.spdx.json"
}

mkdir -p "$scratch/unsigned/"{linux-amd64,sbom,tools,oci/blobs/sha256}
(
    cd "$scratch/unsigned"
    printf '%s\n' "$source_sha" > SOURCE_COMMIT
    echo rc > CHANNEL
    printf '%s\n' "$version" > VERSION
    printf 'platform\tartifact\tdigest\n' > BOM.tsv
    echo 'tool|goose|fixture|v1.2.3' > tools/versions.lock
    for name in "${names[@]}"; do
        file=linux-amd64/$name
        printf 'test executable for %s\n' "$name" > "$file"
        chmod 0755 "$file"
        hash=$(digest "$file")
        printf 'linux/amd64\t%s\t%s\n' "$name" "$hash" >> BOM.tsv
        revision=$source_sha
        if [[ $name == goose ]]; then revision=v1.2.3; fi
        spdx "$name" FILE "$revision" "$hash"
    done
    echo '{"os":"linux","architecture":"amd64"}' > config
    config=$(digest config)
    jq -n --arg digest "$config" --argjson size "$(stat -c %s config)" \
        '{schemaVersion:2, config:{digest:$digest, size:$size}, layers:[]}' > manifest
    mv config "oci/blobs/sha256/${config#sha256:}"
    platform=$(digest manifest)
    jq -n --arg digest "$platform" --argjson size "$(stat -c %s manifest)" \
        '{schemaVersion:2, manifests:[{digest:$digest, size:$size, platform:{os:"linux",architecture:"amd64"}}]}' > oci/index.json
    mv manifest "oci/blobs/sha256/${platform#sha256:}"
    echo '{"imageLayoutVersion":"1.0.0"}' > oci/oci-layout
    printf 'index\tcodename/connector\t%s\nlinux/amd64\tcodename/connector\t%s\n' "$(digest oci/index.json)" "$platform" >> BOM.tsv
    spdx codename-connector CONTAINER "$platform" "$platform"
)

# Reuse the private lab and updater test fixtures without adding production
# imports, modifying either package on disk or running the systemd integration.
cat > "$scratch/overlay.json" <<'EOF'
{"Replace":{
  "test/integration/agentupgrade/ci_sign_fixture_test.go":"scripts/release/testdata/ci-sign/fixture_test.go.txt",
  "internal/platform/update/ci_sign_download_test.go":"scripts/release/testdata/ci-sign/download_test.go.txt",
  "scripts/release/channel/ci_sign_channel_test.go":"scripts/release/testdata/ci-sign/channel_test.go.txt"
}}
EOF
go test -count=1 -mod=readonly -overlay "$scratch/overlay.json" -tags=integration \
    -run '^TestCISignFixture$' ./test/integration/agentupgrade

fail() { printf '%s: %s\n' "$fault" "$*" >&2; cat "$run/log" >&2; exit 1; }
exercise() (
    fault=$1
    run=$scratch/$fault
    mkdir "$run"
    cp -a "$scratch/unsigned" "$run/bundle"
    cd "$run/bundle"
    repo=codename-dev/codename
    workflow=$repo/.github/workflows/release.yml@refs/heads/main
    case $fault in
        repository) repo=example/fork ;;
        wrong-identity) workflow=$repo/.github/workflows/release.yml@refs/tags/v0.1.0 ;;
        missing-binary) rm linux-amd64/codename-server ;;
        large-binary) truncate -s 268435457 linux-amd64/codename-server ;;
        changed-binary) echo changed >> linux-amd64/codename-agent ;;
        stale) echo old > linux-amd64/codename-agent.sigstore.json ;;
        duplicate) sed -n '2p' BOM.tsv > row; cat row >> BOM.tsv ;;
        missing-sbom) rm sbom/codename-connector.spdx.json ;;
        missing-file-sbom) rm sbom/codename-agent.spdx.json ;;
        wrong-sbom) cp sbom/goose.spdx.json sbom/codename.spdx.json ;;
        wrong-sbom-hash) sed -i '/"checksumValue"/s/[a-f0-9]\{64\}/bad/' sbom/codename-server.spdx.json ;;
        missing-layout) rm oci/oci-layout ;;
        missing-blob) rm "oci/blobs/sha256/$(jq -r '.config.digest[7:] // empty' oci/blobs/sha256/*)" ;;
        bad-index) echo ' ' >> oci/index.json ;;
        bad-manifest) echo ' ' >> "oci/blobs/sha256/$(jq -r '.manifests[0].digest[7:]' oci/index.json)" ;;
        other-manifest)
            # A valid digest and file, but not the platform listed in the index.
            echo '{}' > other
            other=$(digest other)
            mv other "oci/blobs/sha256/${other#sha256:}"
            sed -i "\$s/sha256:.*/$other/" BOM.tsv
            ;;
    esac
    if env -i PATH="$scratch/bin:/usr/bin:/bin" HOME="$run" RUNNER_TEMP="$run" FAULT="$fault" \
        CI_SIGN_FIXTURE="$scratch" SOURCE="$source_sha" CHANNEL=rc VERSION="$version" \
        GITHUB_WORKSPACE="$run" GITHUB_OUTPUT="$run/output" GITHUB_REPOSITORY="$repo" GITHUB_WORKFLOW_REF="$workflow" \
        GITHUB_SHA="$source_sha" GITHUB_EVENT_NAME=workflow_dispatch GITHUB_RUN_ID=1 GITHUB_RUN_ATTEMPT=2 \
        "$here/ci-sign.sh" "$run/bundle" "$scratch/bin/cosign" > "$run/log" 2>&1; then
        [[ $fault == pass && -s $run/output ]] || fail 'unexpected signing success'
    else
        [[ $fault != pass && ! -s $run/output ]] || fail 'unexpected failure or published outputs'
        case $2 in
            preflight) [[ ! -s $run/calls ]] || fail 'ran a signing or publishing tool' ;;
            local)
                grep -q '^sign-blob ' "$run/calls" || fail 'did not reach signing'
                ! grep -Eq '^(run|upload|sign|attest) ' "$run/calls" || fail 'attempted registry write'
                ;;
            connector)
                grep -q '^run ' "$run/calls" || fail 'did not reach the connector'
                ! grep -q '^upload ' "$run/calls" || fail 'attempted package upload'
                ;;
            package) grep -q '^upload ' "$run/calls" || fail 'did not reach the package' ;;
        esac
    fi
)
exercise pass success
for fault in repository wrong-identity missing-binary large-binary changed-binary stale duplicate \
    missing-sbom missing-file-sbom wrong-sbom wrong-sbom-hash missing-layout missing-blob bad-index bad-manifest other-manifest; do
    exercise "$fault" preflight
done
for fault in sign-failed no-output empty oversize swapped verify-failed no-attestation bad-attestation checksum-sign checksum-verify; do
    exercise "$fault" local
done
for fault in wrong-push image-sign image-verify; do exercise "$fault" connector; done
for fault in package-verify final-verify; do exercise "$fault" package; done

run=$scratch/pass
mkdir "$run/archive"
tar -xzf "$run/candidate-linux-amd64.tar.gz" -C "$run/archive"
for dir in "$run/archive" "$run/bundle"; do
    (
        cd "$dir"
        sha256sum --check --quiet --strict SHA256SUMS
        sha256sum --check --quiet --strict SHA256SUMS.sigstore.json
        for name in "${names[@]}"; do
            cmp -- "$scratch/$name.sigstore.json" "linux-amd64/$name.sigstore.json"
            for item in "linux-amd64/$name"{,.sigstore.json} "attestations/$name."{provenance,spdx}.sigstore.json; do
                grep -Fqx -- "$(sha256sum -- "$item")" SHA256SUMS
            done
        done
    )
done
[[ $(<"$run/bundle/PACKAGE_BLOB_DIGEST") == "$(digest "$run/candidate-linux-amd64.tar.gz")" ]]
grep -Fqx "connector=$(<"$run/bundle/CONNECTOR_IMAGE")" "$run/output"
grep -Fqx "package=$(<"$run/bundle/PACKAGE_OCI")" "$run/output"
for name in "${names[@]}"; do
    awk -v file="linux-amd64/$name" '
        $NF == file && $1 == "sign-blob" { signed++ }
        $NF == file && $1 == "verify-blob" { verified++ }
        $NF == file && $1 == "verify-blob-attestation" { attestations++ }
        END { exit !(signed == 1 && verified == 2 && attestations == 4) }
    ' "$run/calls"
done
awk -F '\t' '$2 == "codename/connector" {print $3}' "$run/bundle/BOM.tsv" | while read -r hash; do
    for verb in sign verify; do
        grep -E "^$verb .* ghcr.io/codename-dev/codename/connector@$hash$" "$run/calls" >/dev/null
    done
done
jq -e --arg source "$source_sha" --arg version "$version" '
    .buildDefinition.externalParameters.inputs == {channel:"rc", source:$source, version:$version} and
    .runDetails.builder.id == "https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main"
' "$run/provenance.json" >/dev/null
go test -v -count=1 -mod=readonly -overlay "$scratch/overlay.json" \
    -run '^TestCISignDownload$' ./internal/platform/update | tee "$scratch/download.log"
grep -q '^--- PASS: TestCISignDownload ' "$scratch/download.log"
go test -v -count=1 -mod=readonly -overlay "$scratch/overlay.json" \
    -run '^TestCISignChannel$' ./scripts/release/channel | tee "$scratch/channel.log"
grep -q '^--- PASS: TestCISignChannel ' "$scratch/channel.log"
printf 'Release signing and update contract checks passed.\n'
