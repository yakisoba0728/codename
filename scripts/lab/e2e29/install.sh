#!/usr/bin/env bash
# Fed over the pinned SSH connection to the newly booted guest, never sourced on the host.
set -euo pipefail
umask 077
[[ $EUID = 0 && $# = 7 && $1 = "$(cat /sys/class/dmi/id/product_uuid)" ]]
[[ $2 =~ ^[a-f0-9]{40}$ && $3 =~ ^[a-f0-9]{64}$ && $4 =~ ^[a-f0-9]{64}$ && $5 =~ ^sha256:[a-f0-9]{64}$ ]]
cd /root/e2e29
printf '%s  cosign\n%s  docker.tgz\n%s  candidate/SHA256SUMS\n' "$3" "$4" "$7" | sha256sum --check --quiet
bash verify candidate "$2" "$PWD/cosign" "$PWD/trusted.pub"
echo verified
cmp -s installer.py candidate/deploy/install/install.py
chmod 0500 installer.py
tar -xzf docker.tgz --strip-components=1 -C /usr/local/bin
[[ ! -e /usr/bin/docker && ! -L /usr/bin/docker ]]
install -m 0755 /usr/local/bin/docker /usr/bin/docker
groupadd -f docker
systemd-run --unit=docker /usr/local/bin/dockerd --group docker
for _ in {1..45}; do docker info >/dev/null 2>&1 && break; sleep 1; done
[[ $(docker version --format '{{.Server.Version}}') = "$6" ]]
echo engine
docker image load -q -i postgres.tar >/dev/null
# An archive saved by digest can load without a repository tag. Never fall back to a tag.
[[ $(docker image inspect "$5" --format '{{.Id}}') = "$5" ]]
options=(/usr/bin/python3 -I "$PWD/installer.py" --bundle "$PWD/candidate" --source "$2"
         --local-key "$PWD/trusted.pub" --cosign "$PWD/cosign" --installation "$1" --bundled --isolation evaluation)
"${options[@]}" >/dev/null
echo plan
"${options[@]}" --apply --yes >/dev/null
echo apply
[[ $(docker exec -u postgres "codename-pg-$1" psql -XAtw -d codename -c 'show server_version_num') = 180007 ]]
echo postgres
install -m 0755 candidate/linux-amd64/codename-agent /usr/local/bin/
for role in api worker gateway signer; do
    systemctl is-active --quiet "codename-server@$role.service"
done
echo ready
