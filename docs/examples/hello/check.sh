#!/usr/bin/env bash
# Exercise only the selected image on container loopback. No host port or registry login.
set -euo pipefail
if [[ $# != 2 || $1 == -* || ! $2 =~ ^v[12]$ ]]; then
    printf 'Usage: bash check.sh IMAGE v1|v2\n' >&2
    exit 2
fi
image=$1
release=$2
id=$(docker image inspect --format '{{.Id}}' "$image")
[[ $(docker image inspect --format '{{.Config.User}}' "$id") = '65532:65532' ]]
container=$(docker run --pull=never --detach --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges "$id")
cleanup() {
    docker rm --force "$container" >/dev/null
}
trap cleanup EXIT
read_path() {
    docker exec "$container" /bin/busybox wget -q -T 2 -O - "http://127.0.0.1:8080/$1"
}
for attempt in {1..20}; do
    if [[ $(read_path ready) == ok ]]; then
        break
    fi
    sleep 0.1
done
[[ $(read_path ready) == ok ]]
[[ $(read_path version.txt) == "$release" ]]
page=$(read_path '')
[[ $page == *"<b>$release</b>"* && $page != *"__RELEASE__"* ]]
printf 'Verified %s on port 8080 with a read-only filesystem (%s)\n' "$release" "$id"
