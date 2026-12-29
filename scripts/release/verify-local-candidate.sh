#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 4 || ! $2 =~ ^[a-f0-9]{40}$ ]]; then
    printf '%s\n' '사용법: verify-local-candidate.sh DIRECTORY SHA COSIGN PUBLIC_KEY' >&2
    exit 2
fi
candidate=$(realpath -- "$1")
expected=$2
cosign=$(realpath -- "$3")
public_key=$(realpath -- "$4")
cd -- "$candidate"

unexpected_entry=$(find . \( ! -type d ! -type f -o -type d -empty \) -printf x -quit)
if [[ -n $unexpected_entry || ! -f SHA256SUMS || ! -f SHA256SUMS.sigstore.json ]]; then
    printf '%s\n' '후보 번들의 파일 형식 또는 서명 파일을 확인하세요.' >&2
    exit 1
fi

"$cosign" verify-blob --key "$public_key" --bundle SHA256SUMS.sigstore.json \
    --insecure-ignore-tlog SHA256SUMS
computed=$(mktemp /tmp/cn-candidate-checksums.XXXXXXXX)
trap 'rm -f -- "$computed"' EXIT
if ! find . -type f ! -path ./SHA256SUMS ! -path ./SHA256SUMS.sigstore.json -printf '%P\0' |
    LC_ALL=C sort -z | xargs -0 -r sha256sum -- > "$computed" ||
    ! cmp -s -- SHA256SUMS "$computed"; then
    printf '%s\n' '후보 번들의 파일 목록 또는 체크섬이 서명된 매니페스트와 다릅니다.' >&2
    exit 1
fi
[[ $(<SOURCE_COMMIT) == "$expected" && $(uname -s)/$(uname -m) == Linux/x86_64 ]]

# Pre-versioned bundles remain usable as upgrade baselines. Once either
# marker is present, require the complete signed local-candidate format.
if [[ -e CHANNEL || -e VERSION || -e linux-amd64/codename.sigstore.json ]]; then
    [[ $(<CHANNEL) == local && $(<VERSION) == "local-$expected" ]] || {
        printf '%s\n' '로컬 후보의 채널, 버전, 커밋이 일치하지 않습니다.' >&2
        exit 1
    }
    binaries=(codename codename-server codename-agent)
    if [[ -e linux-amd64/goose ]]; then binaries+=(goose); fi
    for name in "${binaries[@]}"; do
        "$cosign" verify-blob --key "$public_key" --insecure-ignore-tlog \
            --bundle "linux-amd64/$name.sigstore.json" "linux-amd64/$name"
    done
fi

# Legacy bundles without the installer still serve as upgrade baselines.
if [[ -e docs/control-plane-install.md || -e linux-amd64/goose ]]; then
    for guide in control-plane-install first-admin node-install; do
        [[ -s docs/$guide.md ]] || { printf '필수 설치 안내가 없습니다. %s\n' "$guide" >&2; exit 1; }
    done
    cmp -s -- versions.lock tools/versions.lock || { printf '%s\n' '설치 도구 잠금 파일이 일치하지 않습니다.' >&2; exit 1; }
    for binary in codename codename-server codename-agent goose; do
        if [[ ! -s linux-amd64/$binary || ! -x linux-amd64/$binary || ! -s sbom/$binary.spdx.json ]]; then
            printf '실행 파일 또는 SBOM이 올바르지 않습니다. %s\n' "$binary" >&2
            exit 1
        fi
        read -r digest _ < <(sha256sum -- "linux-amd64/$binary")
        awk -F '\t' -v name="$binary" -v hash="sha256:$digest" '
            $1 == "linux/amd64" && $2 == name { rows++; if ($3 == hash && NF == 3) matched++ }
            END { exit !(rows == 1 && matched == 1) }
        ' BOM.tsv || { printf '실행 파일과 BOM이 일치하지 않습니다. %s\n' "$binary" >&2; exit 1; }
    done
fi
