#!/usr/bin/env bash
# 격리 DB에서 BP4를 재검증한다. 추가 인자는 5차 이후 동등성에 필요한 이관이다.
set -euo pipefail

container=${1:?검증 PostgreSQL 컨테이너}
case "$container" in cn-bp7-*) ;; *) exit 2 ;; esac
verification=$(cd -- "$(dirname -- "$0")" && pwd)
blueprint=$(dirname -- "$verification")
workspace=$(cd -- "$blueprint/../.." && pwd)
backend="$workspace/backend"
previous=codename_qa_upgrade
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT

shift
if [[ ${1:-} == --round6 ]]; then
    [[ $# == 4 ]] || exit 2
    base=$2
    manifest=$3
    allowed=$4
    docker exec "$container" createdb -U postgres "$previous"
    db() { docker exec -i "$container" psql -X -v ON_ERROR_STOP=1 -U postgres "$@"; }
    for phase in roles database-access new-install-schemas; do
        db -d "$previous" -v DBNAME="$previous" -q < "$blueprint/schema/$phase.sql"
    done
    db -d "$previous" -v DBNAME="$previous" -q <<'SQL'
GRANT CONNECT ON DATABASE :"DBNAME" TO migrator_login;
SQL
    river=$(go -C "$workspace/m0/queue" list -m -f '{{if eq .Version "v0.51.2"}}{{.Dir}}{{end}}' github.com/riverqueue/river/riverdriver/riverpgxv5)
    : "${river:?River v0.51.2 모듈을 내려받으세요.}"
    for migration in "$river"/migration/main/*.up.sql; do
        {
            printf 'SET ROLE codename_migrator; SET search_path TO pg_catalog,codename_queue;\n'
            sed 's|/\* TEMPLATE: schema \*/|codename_queue.|g' "$migration"
        } | db -d "$previous" -q
    done
    while IFS='|' read -r ref name reason; do
        [[ -z $ref || $ref == \#* ]] && continue
        [[ -n $name && -n $reason ]] || exit 2
        if [[ $ref == base ]]; then ref=$base; fi
        path=$(git -C "$backend" ls-tree -r --name-only "$ref" db/migrations | grep -E "/[0-9]+_${name}\.sql$")
        if [[ ! $path =~ ^db/migrations/[0-9]+_[a-z_0-9]+\.sql$ ]]; then exit 2; fi
        file=${path##*/}
        [[ ! -e "$scratch/$file" ]] || exit 2
        git -C "$backend" show "$ref:$path" > "$scratch/$file"
    done < "$manifest"
    docker cp "$scratch/." "$container:/tmp/round6-upgrade"
    dsn="host=/var/run/postgresql user=migrator_login dbname=$previous sslmode=disable options='-c role=codename_migrator'"
    docker exec "$container" /tmp/goose -dir /tmp/round6-upgrade -table codename_migrations.goose_db_version postgres "$dsn" up
    for check in db-upgrade-catalog db-registry; do
        db -d "$previous" -qAt < "$verification/$check.sql" > "$scratch/$check.upgrade"
        db -d codename -qAt < "$verification/$check.sql" > "$scratch/$check.fresh"
    done
    python3 - "$scratch" "$allowed" <<'PYDIFF'
import sys
from pathlib import Path

snapshots, allowed = map(Path, sys.argv[1:])
sections = ("db-upgrade-catalog", "db-registry")
expected = {}
for line in allowed.read_text().splitlines():
    if not line or line.startswith("#"):
        continue
    section, direction, reason, row = line.split("\t", 3)
    key = (section, direction, row)
    if section not in sections or direction not in ("fresh", "upgrade") or not reason or key in expected:
        raise SystemExit(f"잘못된 허용 차이 행: {line}")
    expected[key] = reason

observed = set()
for section in sections:
    fresh = set((snapshots / f"{section}.fresh").read_text().splitlines())
    upgrade = set((snapshots / f"{section}.upgrade").read_text().splitlines())
    observed.update((section, "fresh", row) for row in fresh - upgrade)
    observed.update((section, "upgrade", row) for row in upgrade - fresh)

for section, direction, row in sorted(observed):
    reason = expected.get((section, direction, row), "미승인")
    print(f"{section}\t{direction}\t{reason}\t{row}")
for section, direction, row in sorted(expected.keys() - observed):
    print(f"이미 해소된 허용 차이: {section}\t{direction}\t{row}")
if observed != expected.keys():
    raise SystemExit(1)
PYDIFF
    echo "6차 이관 동등성 통과: $base"
    exit 0
fi
[[ $# == 0 || ( $# == 1 && $1 == --bp4 ) ]] || exit 2
# BP4가 재현한 c4dee239 DDL. 제품의 0002~0004는 원본을 그대로 읽는다.
git -C "$backend" show c2a86ba6657866d1579534c73a667f12c15bef8d:db/migrations/0001_init.sql > "$scratch/0001_init.sql"
printf '%s  %s\n' c4dee239fc15272c04e1705b3a1e8a9dd098a5cb6f56136db04fd58a417e1c19 "$scratch/0001_init.sql" | sha256sum -c --quiet
docker exec "$container" createdb -U postgres "$previous"
db() { docker exec -i "$container" psql -X -v ON_ERROR_STOP=1 -U postgres "$@"; }
for phase in roles database-access new-install-schemas; do
    db -d "$previous" -v DBNAME="$previous" -q < "$blueprint/schema/$phase.sql"
done
db -d "$previous" -v DBNAME="$previous" -q <<'SQL'
GRANT CONNECT ON DATABASE :"DBNAME" TO migrator_login, api_login, worker_login, signer_login;
SQL
docker cp "$scratch/." "$container:/tmp/round5-upgrade"
migration_dir=/tmp/round5-upgrade
dsn="host=/var/run/postgresql user=migrator_login dbname=$previous sslmode=disable options='-c role=codename_migrator'"
migrate() {
    docker exec "$container" /tmp/goose -dir "$migration_dir" -table codename_migrations.goose_db_version postgres "$dsn" up
}
migrate
db -d "$previous" -q < "$workspace/review/qa-scripts/qa4/pg/seed.sql"
db -d "$previous" -q <<'SQL'
INSERT INTO codename.recovery_checkpoint_destinations (installation_id,endpoint,bucket,org_id,verified_at)
VALUES ('00000000-0000-4000-8000-000000000001','https://checkpoint.example.test','checkpoint-fixture',
    '00000000-0000-4000-8000-00000000000a',now());
SQL
for migration in "$backend"/db/migrations/000[2-4]_*.sql; do
    docker cp "$migration" "$container:$migration_dir/"
done
docker cp "$verification/db-round5-upgrade.sql" "$container:$migration_dir/0005_round5.sql"
migrate
assert_acl() {
    local role=$1 statement=$2 expected=$3 result actual
    if result=$(docker exec "$container" psql -XqAt -v ON_ERROR_STOP=1 -v VERBOSITY=verbose \
        -U "${role}_login" -d "$previous" -c "SET ROLE codename_$role;
        SET app.installation_id='00000000-0000-4000-8000-000000000001'; $statement" 2>&1); then
        actual=$result
    elif [[ $result == *42501* ]]; then
        actual=42501
    else
        printf '%s\n' "$result" >&2
        return 1
    fi
    if [[ $actual != "$expected" ]]; then
        printf '%s: 기대 %s, 실측 %s\n' "$statement" "$expected" "$actual" >&2
        return 1
    fi
}
assert_acl worker 'SELECT count(sequence) FROM codename.recovery_checkpoint_entries' 0
assert_acl api 'SELECT count(verified_at) FROM codename.recovery_checkpoint_destinations' 1
assert_acl signer 'SELECT endpoint FROM codename.recovery_checkpoint_destinations' 42501
assert_acl api 'SELECT endpoint,bucket FROM codename.recovery_checkpoint_destinations' 42501
assert_acl worker 'SELECT credential_generation FROM codename.recovery_checkpoint_destinations' 1
echo 'BP4-002 기존 DB의 체크포인트 역할 권한 4건과 자격 세대 이관 통과'
echo 'BP4 단독'
if (( $# == 0 )); then exit 3; fi
