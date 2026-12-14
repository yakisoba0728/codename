"""격리 복사본의 QA4-R2 시드와 합격 기대를 개정 계약에 맞춘다."""

from pathlib import Path
import re
import sys


root = Path(sys.argv[1])
pg = root / "pg"
start = pg / "start.sh"
start.write_text(start.read_text().replace(
    'db -v DBNAME=codename -q < "$snap/schema/roles.sql"',
    '''for phase in roles database-access new-install-schemas; do
  db -v DBNAME=codename -q < "$snap/schema/$phase.sql"
done''',
))
runner = root / "run-all.sh"
runner.write_text(runner.read_text().replace(
    'python3 -I blueprint/verification/go-boundaries.py',
    '"$VENV/bin/python" -I blueprint/verification/go-boundaries.py --fixtures-only',
))
seed = pg / "seed2.sql"
sql = seed.read_text()
sql = sql.replace("placement_id,slot,server_id", "placement_id,group_id,slot,server_id")
sql = sql.replace("0000000000c8',1,'", "0000000000c8','00000000-0000-4000-8000-0000000000c7',1,'")
seed.write_text("BEGIN;\n" + sql + "\nCOMMIT;\n")

seed = pg / "seed3.sql"
with seed.open("a") as file:
    file.write("""
INSERT INTO placement_groups (org_id,id,name,runtime) VALUES (:A,'00000000-0000-4000-8000-0000000000dc','pg-b','docker');
INSERT INTO registry_accounts (org_id,id,name,origin,repository)
  VALUES (:A,'00000000-0000-4000-8000-0000000000dd','registry-a','https://registry.example.test','fixture/app');
INSERT INTO artifact_submissions (org_id,project_id,environment_id,application_id,id,registry_id,digest,platforms)
  VALUES (:A,'00000000-0000-4000-8000-0000000000a2','00000000-0000-4000-8000-0000000000a3',
    '00000000-0000-4000-8000-0000000000a8','00000000-0000-4000-8000-0000000000e8',
    '00000000-0000-4000-8000-0000000000dd',decode(repeat('bc',32),'hex'),'{linux/amd64}');
""")

suite = pg / "rls2.sh"
s = suite.read_text()
for prefix, old, new in (
    ("t W-X1 ", "'rows=1'", "'foreign key constraint'"),
    ("t W-X2 ", "'rows=1'", '"$DENY"'),
    ("t A-X1 ", '"$DENY"', "'rows=1'"),
    ("t A-X2 ", '"$DENY"', "'rows=1'"),
):
    s, changed = re.subn(rf"^{prefix}[^\n]*", lambda m: m[0].replace(old, new, 1), s, flags=re.M)
    assert changed == 1, prefix

rows = s.splitlines()
for index, line in enumerate(rows):
    if line.startswith("t W-X1 "):
        rows[index] = """t W-X1 worker "org=$A" 'foreign key constraint' "INSERT INTO assignments (org_id,project_id,environment_id,application_id,id,placement_id,group_id,slot,server_id,target_id,reservation_id) SELECT org_id,project_id,environment_id,application_id,'${U}0000000000de',placement_id,group_id,2,'${U}0000000000c4','${U}0000000000c5','${U}0000000000ca' FROM assignments WHERE id='${U}0000000000cb'" """
    if line.startswith(("t A-X1 ", "t A-X2 ")):
        statement = line.split('"INSERT INTO ', 1)[1][:-1]
        if line.startswith("t A-X1 "):
            statement = statement.replace("${U}0000000000c7", "${U}0000000000dc")
        rows[index] = line.split('"INSERT INTO ', 1)[0] + '"WITH i AS (INSERT INTO ' + statement + " RETURNING 1) SELECT 'rows='||count(*) FROM i\""
    if line.startswith("t H4-3 "):
        rows[index] = line[:-1] + '; SET CONSTRAINTS codename.routes_host_reservation_fk IMMEDIATE"'
for index, line in enumerate(rows):
    if line.startswith('echo "### 4. gateway'):
        rows[index:index] = ["""t A-H16-artifact api "org=$A" 'rows=1' "WITH i AS (INSERT INTO artifact_submissions (org_id,project_id,environment_id,application_id,id,registry_id,digest,platforms) VALUES ('$A','${U}0000000000a2','${U}0000000000a3','${U}0000000000a8','${U}0000000000df','${U}0000000000dd',$D32,'{linux/amd64}') RETURNING 1) SELECT 'rows=' || count(*) FROM i" """,
                              """t W-H16-artifact worker "org=$A" "$DENY" "INSERT INTO artifact_submissions (org_id,project_id,environment_id,application_id,id,registry_id,digest,platforms) VALUES ('$A','${U}0000000000a2','${U}0000000000a3','${U}0000000000a8','${U}0000000000df','${U}0000000000dd',$D32,'{linux/amd64}')" """,
                              """t W-artifact-observed worker "org=$A" 'rows=1' "WITH u AS (UPDATE artifact_submissions SET protected_until=now() WHERE id='${U}0000000000e8' RETURNING digest) SELECT 'rows=' || count(*) FROM u" """]
        break
suite.write_text("\n".join(line.rstrip() for line in rows) + "\n")

reservation = pg / "h4x.sh"
s = reservation.read_text()
s = s.replace("SET ROLE codename_recovery; BEGIN;",
              "SET ROLE codename_recovery; BEGIN; SELECT set_config('app.installation_id','$I',true) \\g /dev/null")
reservation.write_text(s)

vector = root / "proto/vector2/main.go"
s = vector.read_text()
s = s.replace('cell("입력 SHA-256")', 'cell(regexp.QuoteMeta("`input_digest` (정규 WorkInput SHA-256)"))')
vector.write_text(s)

# 호환성 비교·생성은 입고된 설정을 사용한다. 이전 QA4 스냅숏은 비교 근거로 보존한다.
api = root / "openapi/check.sh"
s = api.read_text()
s = s.replace('(cd "$W" && "$RNM/.bin/redocly" lint "$SPEC" --format=json > redocly.json 2>/dev/null; python3 -I - redocly.json',
              '(cd "$(dirname "$SPEC")" && "$RNM/.bin/redocly" lint --config redocly.yml openapi.yaml --format=json > "$W/redocly.json" 2>/dev/null; python3 -I - "$W/redocly.json"')
s = s.replace('"$BIN/oasdiff" breaking "$OLD" "$SPEC" --format text', '"$BIN/oasdiff" breaking --severity-levels "$(dirname "$SPEC")/oasdiff-severity.txt" "$OLD" "$SPEC" --format text')
s = re.sub(r"^printf 'package: (server|client).* > \w+\.yaml$",
           lambda match: f'cp "$(dirname "$SPEC")/oapi-{match[1]}.yml" {match[1]}.yaml', s, flags=re.M)
api.write_text(s)

# 원본을 보존하고 격리 컨테이너의 로그인에만 명시적으로 CONNECT를 준다.
start = root / "pg/start.sh"
text = start.read_text().replace("qa4r2-pg-", "cn-bp7-qa4r2-pg-")
needle = 'docker cp "$goose_bin"'
index = text.index(needle)
text = text[:index] + '''db -qc 'GRANT CONNECT ON DATABASE codename TO migrator_login, api_login, worker_login, signer_login, gateway_login, recovery_login'
''' + text[index:]
start.write_text(text)
runner.write_text(runner.read_text().replace("name=qa4r2-pg", "name=cn-bp7-qa4r2-pg"))

# 다른 게이트와의 잠금 경합처럼 부정 픽스처의 진단과 무관한 실패를 드러낸다.
lint = root / "golangci/check2.sh"
source = lint.read_text()
command = '"$BIN/golangci-lint" run --max-issues-per-linter 0 --max-same-issues 0 ./... 2>&1 |'
assert source.count(command) == 1
lint.write_text(source.replace(command, '''lint_status=0
"$BIN/golangci-lint" run --allow-parallel-runners --issues-exit-code=42 \\
  --max-issues-per-linter 0 --max-same-issues 0 ./... > "$W/golangci.out" 2>&1 || lint_status=$?
if (( lint_status != 42 )); then cat "$W/golangci.out"; exit 1; fi
cat "$W/golangci.out" |''', 1))
