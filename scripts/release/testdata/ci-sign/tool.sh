#!/usr/bin/env bash
# Isolated stand-ins for the registry and CI identity. The updater runs real
# cosign against the lab bundles passed through sign-blob below.
set -euo pipefail
printf '%s\n' "$*" >> "$RUNNER_TEMP/calls"
if [[ ${0##*/} == go ]]; then
    [[ $# == 5 && $1 == run && $2 == scripts/release/publish-layout.go && $3 == "$RUNNER_TEMP/bundle/oci" ]]
    [[ $4 == "ghcr.io/codename-dev/codename/connector:$SOURCE" ]]
    if [[ $FAULT == wrong-push ]]; then
        printf '%s@sha256:%064d\n' "${4%:*}" 0
        exit
    fi
    printf '%s@%s\n' "${4%:*}" "$5"
    exit
fi

command=$1
shift
if [[ $command == upload ]]; then
    [[ $* == "blob --ct application/vnd.codename.release.v1.tar+gzip -f $RUNNER_TEMP/candidate-linux-amd64.tar.gz:linux/amd64 ghcr.io/codename-dev/codename/install:$SOURCE" ]]
    printf 'ghcr.io/codename-dev/codename/install@sha256:%064d\n' 1
    exit
fi

identity='' issuer='' bundle='' type='' predicate=''
while (( $# > 1 )); do
    case $1 in
        --certificate-identity) identity=$2 ;;
        --certificate-oidc-issuer) issuer=$2 ;;
        --bundle) bundle=$2 ;;
        --type) type=$2 ;;
        --predicate) predicate=$2 ;;
        -a) ;;
        *) exit 2 ;;
    esac
    shift 2
done
subject=$1
if [[ $command == verify* ]]; then
    [[ $identity == https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main ]]
    [[ $issuer == https://token.actions.githubusercontent.com ]]
fi
case $command in
    sign-blob|verify-blob)
        [[ $bundle == "$subject.sigstore.json" ]]
        if [[ $subject == SHA256SUMS ]]; then
            if [[ $command == sign-blob ]]; then
                [[ $FAULT != checksum-sign ]]
                sha256sum -- "$subject" > "$bundle"
            else
                [[ $FAULT != checksum-verify && ! ( $FAULT == final-verify && -e PACKAGE_OCI ) ]]
                sha256sum -- "$subject" | cmp - "$bundle"
            fi
            exit
        fi
        cmp -- "$subject" "$CI_SIGN_FIXTURE/unsigned/$subject"
        proof=$CI_SIGN_FIXTURE/${subject##*/}.sigstore.json
        if [[ $subject == linux-amd64/codename-agent ]]; then
            case $command/$FAULT in
                sign-blob/sign-failed|verify-blob/verify-failed) exit 1 ;;
                sign-blob/no-output) exit 0 ;;
                sign-blob/empty) : > "$bundle"; exit ;;
                sign-blob/oversize) truncate -s 1048577 "$bundle"; exit ;;
                sign-blob/swapped) proof=$CI_SIGN_FIXTURE/codename-server.sigstore.json ;;
            esac
        fi
        if [[ $command == sign-blob ]]; then cp -- "$proof" "$bundle"; else cmp -- "$proof" "$bundle"; fi
        ;;
    attest-blob|verify-blob-attestation)
        name=${subject##*/}
        case $type in
            slsaprovenance1) expected=$RUNNER_TEMP/provenance.json; suffix=provenance ;;
            spdxjson) expected=sbom/$name.spdx.json; suffix=spdx ;;
            *) exit 2 ;;
        esac
        [[ $bundle == "attestations/$name.$suffix.sigstore.json" ]]
        if [[ $command == attest-blob ]]; then
            [[ $predicate == "$expected" ]]
            [[ $FAULT != no-attestation || $name != goose ]] || exit 0
            sha256sum -- "$subject" "$predicate" > "$bundle"
        else
            [[ $FAULT != bad-attestation ]]
            sha256sum -- "$subject" "$expected" | cmp - "$bundle"
        fi
        ;;
    sign|verify|attest|verify-attestation)
        [[ $FAULT != image-sign || $command != sign ]]
        [[ $FAULT != image-verify || $command != verify-attestation ]]
        [[ $FAULT != package-verify || $command != verify || $subject != */install@* ]]
        ;;
    *) exit 2 ;;
esac
