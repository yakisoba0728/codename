#!/usr/bin/env bash
# QA4의 두 조직 seed와 실제 런타임 로그인으로 D-059 계약을 검증한다.
set -euo pipefail

verification=$(cd -- "$(dirname -- "$0")" && pwd)
blueprint=$(dirname -- "$verification")
workspace=$(cd -- "$blueprint/../.." && pwd)
test_image=postgres@sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328
test_name="cn-bp7-$$"
test_files=$(mktemp -d)
goose_bin=$(readlink -f "$(command -v goose)")
cleanup() {
    if [[ -s "$test_files/cid" ]]; then
        docker stop "$(cat "$test_files/cid")" >/dev/null 2>&1 || true
    fi
    rm -rf -- "$test_files"
}
trap cleanup EXIT

docker run -d --rm --network none --name "$test_name" --cidfile "$test_files/cid" \
    -e POSTGRES_HOST_AUTH_METHOD=trust "$test_image" >/dev/null
printf '검증 클러스터 %s\n' "$test_name"
for ((i=0; i<45; i++)); do
    if docker exec "$test_name" pg_isready -q -h 127.0.0.1 -U postgres; then
        break
    fi
    sleep 1
done
docker exec "$test_name" psql -X -U postgres -Atc 'SELECT version()'
docker exec "$test_name" createdb -U postgres codename
db() { docker exec -i "$test_name" psql -X -v ON_ERROR_STOP=1 -U postgres -d codename "$@"; }

for phase in roles database-access new-install-schemas; do
    db -v DBNAME=codename -q < "$blueprint/schema/$phase.sql"
done
db -q <<'SQL'
CREATE ROLE migrator_login LOGIN NOINHERIT;
GRANT codename_migrator TO migrator_login WITH INHERIT FALSE, SET TRUE, ADMIN FALSE;
GRANT CONNECT ON DATABASE codename TO migrator_login;
DO $runtime$
DECLARE suffix text;
BEGIN
    FOREACH suffix IN ARRAY ARRAY['api','worker','signer','gateway','recovery']
    LOOP
        EXECUTE format('CREATE ROLE %I LOGIN NOINHERIT',suffix || '_login');
        EXECUTE format('GRANT %I TO %I WITH INHERIT FALSE, SET TRUE, ADMIN FALSE','codename_' || suffix,suffix || '_login');
        EXECUTE format('GRANT CONNECT ON DATABASE codename TO %I',suffix || '_login');
        EXECUTE format('ALTER ROLE %I IN DATABASE codename SET search_path TO pg_catalog,codename',suffix || '_login');
    END LOOP;
END
$runtime$;
SQL

docker cp "$goose_bin" "$test_name:/tmp/goose"
docker exec "$test_name" mkdir /tmp/migrations
docker cp "$blueprint/schema/0001_init.sql" "$test_name:/tmp/migrations/"
dsn="host=/var/run/postgresql user=migrator_login dbname=codename sslmode=disable options='-c role=codename_migrator'"
for direction in up down up; do
    docker exec "$test_name" /tmp/goose -dir /tmp/migrations -table codename_migrations.goose_db_version postgres "$dsn" "$direction"
done

db -q < "$workspace/review/qa-scripts/qa4/pg/seed.sql"
db -q < "$verification/db-boundaries.sql"
for seed in "$workspace"/review/qa-scripts/qa4-r3/pg/seed{2,3,4}.sql; do
    db -q < "$seed"
done
db -q < "$verification/db-lifecycle.sql"
db -q < "$verification/db-round4.sql"
db -At -F '|' < "$verification/db-registry.sql" > "$test_files/db-registry.tsv"
diff -u "$verification/db-registry.tsv" "$test_files/db-registry.tsv"
river_module=github.com/riverqueue/river/riverdriver/riverpgxv5
river_dir=$(go -C "$workspace/m0/queue" list -m -f '{{if eq .Version "v0.51.2"}}{{.Dir}}{{end}}' "$river_module")
: "${river_dir:?River v0.51.2 모듈을 내려받으세요.}"
for sql in "$river_dir"/migration/main/*.up.sql; do
    {
        printf 'SET ROLE codename_migrator; SET search_path TO pg_catalog,codename_queue;\n'
        sed 's|/\* TEMPLATE: schema \*/|codename_queue.|g' "$sql"
    } | db -q
done
{
    printf 'SET ROLE codename_migrator;\n'
    cat "$blueprint/schema/river-access.sql"
} | db -q -v INSTALLATION_ID=00000000-0000-4000-8000-000000000001
db -q < "$verification/river-boundaries.sql"
bash "$verification/recheck-db-upgrade.sh" "$test_name" --bp4
if (( $# )); then
    db -q -c "DROP DATABASE codename_qa_upgrade"
    bash "$verification/recheck-db-upgrade.sh" "$test_name" "$@"
fi
bash "$verification/recheck-db-dump.sh" "$test_name"
db -Atc "SELECT tablename FROM pg_tables WHERE schemaname='codename_queue' ORDER BY tablename" > "$test_files/river-tables"
python3 -I "$verification/check-db-registry.py" "$test_files/db-registry.tsv" "$test_files/river-tables"
db -Atc "SELECT count(*), count(*) FILTER (WHERE relrowsecurity AND relforcerowsecurity)
         FROM pg_class WHERE relkind='r' AND relnamespace='codename'::regnamespace"
db -Atc "SELECT count(*) FROM pg_constraint
         WHERE contype='f' AND connamespace='codename'::regnamespace AND cardinality(conkey)>1"
