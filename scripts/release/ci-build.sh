#!/usr/bin/env bash
# Unsigned single build for .github/workflows/release.yml. It runs the same build steps as
# local-candidate.sh (pinned toolchain, trimpath binaries, Syft SBOMs, connector image) but holds no
# signing material: the workflow's signing job signs what this script produced.
#
#   ci-build.sh registry-image                 print the pinned registry image for the loopback registry
#   ci-build.sh build SHA OUT                  build commit SHA into the new directory OUT
#
# `build` needs a registry listening on CONNECTOR_REGISTRY (127.0.0.1:PORT, default 127.0.0.1:32500),
# started by the caller from `registry-image`, and RELEASE_CHANNEL / RELEASE_VERSION for the bundle.
set -euo pipefail
umask 077

fail() { printf '%s\n' "$*" >&2; exit 1; }

cd -- "$(dirname -- "$0")/../.."
repo=$PWD

image_pin() { # image_pin NAME DIGEST_COLUMN
    awk -F '|' -v name="$1" -v column="$2" \
        '$1 == "image" && $2 == name && $column ~ /^sha256:[a-f0-9]+$/ {
            print $3 "@" $column; found++
        } END { exit found != 1 }' tools/versions.lock
}

case ${1:-} in
registry-image)
    [[ $# == 1 ]] || fail '사용법: ci-build.sh registry-image'
    image_pin registry 4
    exit
    ;;
build) ;;
*) fail '사용법: ci-build.sh registry-image | build SHA OUT' ;;
esac
[[ $# == 3 && $2 =~ ^[a-f0-9]{40}$ ]] || fail '사용법: ci-build.sh build SHA OUT (SHA는 40자리 커밋)'
sha=$(git rev-parse --verify "$2^{commit}")
[[ $sha == "$2" ]] || fail '입력은 커밋 객체의 SHA여야 합니다.'
channel=${RELEASE_CHANNEL:?RELEASE_CHANNEL이 필요합니다.}
version=${RELEASE_VERSION:?RELEASE_VERSION이 필요합니다.}
[[ $channel =~ ^(nightly|rc)$ && $version =~ ^[A-Za-z0-9._-]+$ ]] || fail '채널 또는 버전 형식이 올바르지 않습니다.'

export GOWORK=off GOTOOLCHAIN=local GOENV=off GOFLAGS='' CGO_ENABLED=0
[[ $(go env GOHOSTOS)/$(go env GOHOSTARCH) == linux/amd64 ]] || fail 'Linux amd64 호스트가 필요합니다.'
export SYFT_CHECK_FOR_APP_UPDATE=false
address=${CONNECTOR_REGISTRY:-127.0.0.1:32500}
[[ $address =~ ^127\.0\.0\.1:[1-9][0-9]{0,4}$ ]] || fail '루프백 저장소 주소가 필요합니다.'
curl --noproxy '*' -fsS --max-time 2 "http://$address/v2/" >/dev/null || fail "로컬 OCI 저장소에 연결할 수 없습니다. $address"

out=$(realpath -m -- "$3")
[[ ! -e $out ]] || fail "이미 존재하는 출력 경로입니다. $out"
mkdir -p -- "$(dirname -- "$out")" "$repo/bin/tools"
staging=$(mktemp -d "$(dirname -- "$out")/.build.XXXXXXXX")
trap 'rm -rf -- "$staging"' EXIT
source=$staging/source
bundle=$staging/bundle
mkdir -p -- "$source/bin" "$bundle/linux-amd64" "$bundle/sbom"
git archive "$sha" | tar -x -C "$source"
ln -s -- "$repo/bin/tools" "$source/bin/tools"
cd -- "$source"
compiler=$(scripts/lab/go-toolchain)
[[ $(go env GOVERSION) == "$compiler" ]] || fail "고정 Go 버전이 필요합니다. $compiler"
syft=$(scripts/lab/install-tool syft)
goose=$(scripts/lab/install-tool goose)
goose_version=$(awk -F '|' '$1 == "tool" && $2 == "goose" {print $4}' tools/versions.lock)
[[ -n $goose_version && $("$goose" -version 2>&1) == "goose version: $goose_version" ]] ||
    fail '잠금 파일에 맞는 goose 실행 파일이 필요합니다.'

go mod verify >&2
for binary in codename codename-server codename-agent; do
    GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -mod=readonly -trimpath -buildvcs=false \
        -ldflags "-X main.version=$version" -o "$bundle/linux-amd64/$binary" "./cmd/$binary"
    "$syft" scan "file:$bundle/linux-amd64/$binary" --quiet --source-name "$binary" \
        --source-version "$sha" -o "spdx-json=$bundle/sbom/$binary.spdx.json"
done
install -m 0755 -- "$goose" "$bundle/linux-amd64/goose"
"$syft" scan "file:$bundle/linux-amd64/goose" --quiet --source-name goose \
    --source-version "$goose_version" -o "spdx-json=$bundle/sbom/goose.spdx.json"
GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -mod=readonly -trimpath -buildvcs=false \
    -o "$staging/connector-image" ./scripts/release/connector-image.go
printf '%s\n' "$sha" > "$bundle/SOURCE_COMMIT"
printf '%s\n' "$channel" > "$bundle/CHANNEL"
printf '%s\n' "$version" > "$bundle/VERSION"
mkdir -p -- "$bundle/tools" "$bundle/scripts/release"
cp -- RELEASE "$bundle/"
cp -- tools/versions.lock "$bundle/"
cp -- tools/versions.lock "$bundle/tools/"
cp -R -- deploy docs "$bundle/"
cp -- scripts/release/{README.md,verify-local-candidate.sh} "$bundle/scripts/release/"

base=$(image_pin busybox 5)
image="$address/codename/connector"
export NO_PROXY="127.0.0.1,${NO_PROXY:-}" no_proxy="127.0.0.1,${no_proxy:-}"
digests=$("$staging/connector-image" "$base" "$image:$sha" \
    "$bundle/linux-amd64/codename-agent" "$staging/agent.tar" "$bundle/oci")
IFS=$'\t' read -r index_digest manifest_digest <<< "$digests"
[[ $index_digest =~ ^sha256:[a-f0-9]{64}$ && $manifest_digest =~ ^sha256:[a-f0-9]{64}$ ]] ||
    fail '커넥터 이미지 digest를 읽지 못했습니다.'
"$syft" scan "oci-dir:$bundle/oci" --quiet --source-name codename-connector \
    --source-version "$manifest_digest" -o "spdx-json=$bundle/sbom/codename-connector.spdx.json"
printf 'platform\tartifact\tdigest\n' > "$bundle/BOM.tsv"
for binary in "$bundle"/linux-amd64/*; do
    read -r digest _ < <(sha256sum -- "$binary")
    printf 'linux/amd64\t%s\tsha256:%s\n' "${binary##*/}" "$digest" >> "$bundle/BOM.tsv"
done
printf 'index\tcodename/connector\t%s\nlinux/amd64\tcodename/connector\t%s\n' \
    "$index_digest" "$manifest_digest" >> "$bundle/BOM.tsv"
cd -- "$repo"
mv -T -- "$bundle" "$out"
printf '%s\t%s\n' "$index_digest" "$manifest_digest"
