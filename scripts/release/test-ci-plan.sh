#!/usr/bin/env bash
# Offline regression tests for the release gate. Only a disposable local repository is used.
set -euo pipefail

plan=$(realpath "$(dirname "$0")/ci-plan.sh")
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
cd "$scratch"
# Simulate a matching tag without creating any tags.
git() {
    if [[ ${DUPLICATE_TAG:-} == true && $1 == ls-remote ]]; then
        printf '%s\trefs/tags/%s\n' "$GITHUB_SHA" "$INPUT_VERSION"
        return 0
    fi
    command git "$@"
}
export -f git

git init --quiet --initial-branch=main
git -c user.name=fixture -c user.email=fixture@example.invalid commit --quiet --allow-empty -m fixture
sha=$(git rev-parse HEAD)
git update-ref refs/remotes/origin/main "$sha"
git remote add origin "$scratch"
export GITHUB_REF=refs/heads/main GITHUB_SHA="$sha" GITHUB_OUTPUT="$scratch/output"
export GITHUB_EVENT_NAME=workflow_dispatch PROTECTED_BRANCHES=main
export INPUT_CHANNEL=rc INPUT_VERSION=v0.1.0-rc.1 INPUT_SOURCE='' INPUT_PUBLISH=''
export GITHUB_REPOSITORY=yakisoba0728/codename

expect() {
    local result=$1
    shift
    : > "$GITHUB_OUTPUT"
    if env "$@" "$plan" > "$scratch/log" 2>&1; then
        if [[ $result == denied ]] || ! grep -qx "publish=$result" "$GITHUB_OUTPUT"; then
            cat "$scratch/log" >&2
            exit 1
        fi
        grep -qx "source=$sha" "$GITHUB_OUTPUT"
    elif [[ $result != denied || -s $GITHUB_OUTPUT ]]; then
        cat "$scratch/log" >&2
        exit 1
    fi
}

expect false
expect denied INPUT_PUBLISH=true
expect denied GITHUB_EVENT_NAME=schedule
expect denied GITHUB_REPOSITORY=example/fork
export GITHUB_REPOSITORY=codename-dev/codename
expect false
expect true INPUT_PUBLISH=true
expect true GITHUB_EVENT_NAME=schedule
grep -qx 'channel=nightly' "$GITHUB_OUTPUT"
expect denied INPUT_PUBLISH=unknown
expect denied GITHUB_REF=refs/heads/other
expect denied GITHUB_EVENT_NAME=pull_request_target
expect denied INPUT_CHANNEL=stable
expect denied INPUT_VERSION=v0.1.0
expect denied INPUT_VERSION=v0.01.0-rc.1
expect denied INPUT_VERSION=v0.1.0-rc.01
expect denied INPUT_VERSION="v0.1.0-rc.$(printf '%100d' 1 | tr ' ' 1)"
expect false INPUT_VERSION=v10.1.0-rc.12
expect denied INPUT_SOURCE="$(git rev-parse 'HEAD^{tree}')"
expect denied PROTECTED_BRANCHES=maintenance

# A duplicate tag and an unreachable origin must both stop release planning.
expect denied INPUT_PUBLISH=true DUPLICATE_TAG=true
git remote set-url origin "$scratch/missing"
expect denied INPUT_PUBLISH=true
printf 'Release gate checks passed.\n'
