#!/usr/bin/env bash
# Check the signed directory contract without building a container or contacting a registry.
set -euo pipefail
umask 077
repo=$(realpath "$(dirname "$0")/../..")
cosign=${COSIGN:-$("$repo/scripts/lab/install-tool" cosign)}
cosign=$(realpath "$cosign")
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export COSIGN_PASSWORD=''
cd "$tmp"
"$cosign" generate-key-pair --output-key-prefix lab >keygen.log 2>&1
sha=0123456789abcdef0123456789abcdef01234567
mkdir -p files/linux-amd64
cd files
printf '%s\n' "$sha" > SOURCE_COMMIT
sign_file() {
    "$cosign" sign-blob --key "$tmp/lab.key" --use-signing-config=false --tlog-upload=false \
        --yes --bundle "$1.sigstore.json" "$1" >"$tmp/sign.log" 2>&1
}
expect() {
    find . -type f ! -path ./SHA256SUMS ! -path ./SHA256SUMS.sigstore.json -printf '%P\0' |
        LC_ALL=C sort -z | xargs -0 -r sha256sum -- > SHA256SUMS
    sign_file SHA256SUMS
    local result=rejected
    if "$repo/scripts/release/verify-local-candidate.sh" . "$sha" "$cosign" "$tmp/lab.pub" > "$tmp/verification.log" 2>&1; then
        result=accepted
    fi
    if [[ $result != "$1" ]]; then
        cat "$tmp/verification.log" >&2
        printf 'expected %s, got %s (%s)\n' "$1" "$result" "$2" >&2
        exit 1
    fi
}
for file in codename codename-server codename-agent; do
    printf 'fixture %s\n' "$file" > "linux-amd64/$file"
done
expect accepted legacy
printf 'local\n' > CHANNEL
printf 'local-%s\n' "$sha" > VERSION
expect rejected missing-signatures
for file in linux-amd64/*; do sign_file "$file"; done
expect accepted complete
printf 'rc\n' > CHANNEL
expect rejected wrong-channel
printf 'local\n' > CHANNEL
printf 'local-other\n' > VERSION
expect rejected wrong-version
printf 'local-%s\n' "$sha" > VERSION
cp linux-amd64/codename.sigstore.json linux-amd64/codename-server.sigstore.json
expect rejected swapped-signature
printf 'Local candidate checks passed.\n'
