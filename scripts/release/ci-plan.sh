#!/usr/bin/env bash
# Release gate for .github/workflows/release.yml. Everything the workflow trusts is decided here, before
# any build or signing job starts. Inputs arrive through the environment, never through interpolation.
#
#   ci-plan.sh   needs GITHUB_REF, GITHUB_REPOSITORY, GITHUB_SHA, GITHUB_EVENT_NAME, GITHUB_OUTPUT,
#                INPUT_CHANNEL, INPUT_VERSION, INPUT_SOURCE and PROTECTED_BRANCHES (one name per line),
#                run inside a full clone (all branches fetched) of the repository.
set -euo pipefail

fail() { printf '::error::%s\n' "$*" >&2; exit 1; }

# D-058: the certificate identity names release.yml on main in this repository. A run anywhere else would
# sign under an identity no installation trusts (D-001 placeholder values are replaced once, before the
# first public tag).
expected_repository=${RELEASE_REPOSITORY:-codename-dev/codename}
[[ ${GITHUB_REF:?} == refs/heads/main ]] || fail "release.yml는 main에서만 실행합니다. ref: $GITHUB_REF"
[[ ${GITHUB_REPOSITORY:?} == "$expected_repository" ]] ||
    fail "서명 신원은 $expected_repository 저장소의 것입니다. 실행 저장소: $GITHUB_REPOSITORY"

case ${GITHUB_EVENT_NAME:?} in
schedule)
    channel=nightly
    version=
    source=
    ;;
workflow_dispatch)
    channel=${INPUT_CHANNEL:-}
    version=${INPUT_VERSION:-}
    source=${INPUT_SOURCE:-}
    ;;
*) fail "허용하지 않는 트리거입니다. $GITHUB_EVENT_NAME" ;;
esac

source=${source:-${GITHUB_SHA:?}}
[[ $source =~ ^[a-f0-9]{40}$ ]] || fail '빌드할 소스는 40자리 소문자 커밋 SHA여야 합니다.'
git cat-file -e "$source^{commit}" 2>/dev/null || fail "저장소에 없는 커밋입니다. $source"

# The source must already be on a protected branch of this repository (main or a protected maintenance
# branch). Binding the source to the artifact is the job of provenance and the offline targets signature.
branches=
protected_main=false
while IFS= read -r branch; do
    [[ -n $branch ]] || continue
    [[ $branch == main ]] && protected_main=true
    if git merge-base --is-ancestor "$source" "refs/remotes/origin/$branch" 2>/dev/null; then
        branches=${branches:+$branches,}$branch
    fi
done <<< "${PROTECTED_BRANCHES:-}"
[[ $protected_main == true ]] || fail 'main이 보호 브랜치로 설정되어 있지 않습니다. 브랜치 보호를 먼저 켜세요.'
[[ -n $branches ]] || fail "소스 커밋이 이 저장소의 어떤 보호 브랜치에도 없습니다. $source"

case $channel in
nightly)
    [[ -z $version ]] || fail 'nightly 채널은 버전을 받지 않습니다.'
    version=nightly-$(date -u +%Y%m%d)-${source:0:7}
    ;;
rc)
    # D-036: stable and beta are the same signed digest promoted from an RC, never a second build.
    [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$ ]] || fail 'rc 채널은 vX.Y.Z-rc.N 형식의 버전이 필요합니다.'
    ;;
*) fail "채널은 nightly 또는 rc여야 합니다. $channel" ;;
esac

if [[ -n $(git ls-remote --tags origin "refs/tags/$version") ]]; then
    fail "이미 있는 태그입니다. $version"
fi

{
    printf 'source=%s\nchannel=%s\nversion=%s\nbranches=%s\n' "$source" "$channel" "$version" "$branches"
} >> "${GITHUB_OUTPUT:?}"
printf 'channel=%s version=%s source=%s (protected branches: %s)\n' "$channel" "$version" "$source" "$branches"
