#!/usr/bin/env bash
# 독립 QA 회귀를 현재 계약에 적용한다. 구조·보안 비교의 레거시 픽스처는 보관판 설정을 읽는다.
set -euo pipefail
verification=$(cd -- "$(dirname -- "$0")" && pwd)
blueprint=$(dirname -- "$verification")
workspace=$(cd -- "$blueprint/../.." && pwd)
evidence=$(realpath -m -- "${1:?증거 디렉터리}")
tool_bin=$(realpath -- "${2:?고정 바이너리 디렉터리}")
venv=$(realpath -- "${3:?OpenAPI·protobuf·cryptography 검증 venv}")
redocly=$(realpath -- "${4:?Redocly node_modules}")
mkdir -p "$evidence"
trial=$(mktemp -d "$evidence/qa4-r3.XXXXXX")
cp -a "$workspace"/review/qa-scripts/qa4{,-r2,-r3} "$trial/"
qa="$trial/qa4-r3"
trap 'if [[ -s "$qa/pg/.container" ]]; then bash "$qa/pg/stop.sh"; fi' EXIT

cp -a "$qa/snapshot/blueprint/proto" "$trial/prior-proto"
cp "$qa/snapshot/blueprint/openapi.yaml" "$trial/prior-openapi.yaml"
cp -a "$blueprint/." "$qa/snapshot/blueprint/"
cp "$workspace/final/12-impl-blueprint.md" "$qa/snapshot/final/"
(
    cd "$qa/snapshot"
    find blueprint final -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum > SHA256SUMS
)
python3 -I "$verification/adapt-qa4-r3.py" "$qa"
export PATH="$tool_bin:$PATH"
river=$(go -C "$workspace/m0/queue" list -m -f '{{if eq .Version "v0.51.2"}}{{.Dir}}{{end}}' github.com/riverqueue/river/riverdriver/riverpgxv5)
bash "$qa/run-all.sh" "$trial/work" "$tool_bin" "$venv" "$redocly" "$venv" "$river" | tee "$trial/run-all.out"

grep -Fxq 'OK=192 NG=0 P=14' "$qa/pg/rls3.out"
grep -Fxq 'AUTHOR db-boundaries: exit 0' "$qa/pg/start.out"
grep -Fxq 'AUTHOR registry diff=0' "$qa/pg/start.out"
grep -Fxq '수명주기 exit=0' "$trial/run-all.out"
grep -Fxq '추가 DDL exit=0' "$trial/run-all.out"
grep -Eq '^덤프 복원 행 수 일치 [1-9][0-9]+표$' "$qa/pg/dump.out"
[[ $(grep -c '^BAK-.*42501 거부$' "$qa/pg/dump.out") -eq 10 ]]
grep -Fxq 'RIVER OK=10 NG=0' "$qa/river/check.out"
grep -Fxq 'problems 0 {}' "$qa/openapi/check.out"
grep -Fxq 'generated server/client build OK' "$qa/openapi/check.out"
grep -Fxq 'StrictServerInterface 메서드 수: 129' "$qa/openapi/check.out"
grep -Fxq 'StreamRecord 생성 여부: server=1 client=1' "$qa/openapi/check.out"
grep -Fxq 'exit=0' "$qa/openapi/check.out"
grep -Fxq 'buf lint OK' "$qa/proto/check.out"
grep -Fxq 'go build generated proto OK' "$qa/proto/check.out"
grep -Eq '^2부: JSON 33건.*불일치 0$' "$qa/proto/check.out"
grep -Fxq 'agent-vectors.py rc=0' "$qa/proto/check.out"
[[ $(grep -c ' OK$' "$qa/archlint/run3.out") -eq 22 ]]
if grep -q ' NG$' "$qa/archlint/run3.out"; then
    exit 1
fi
grep -Fq '[depguard]' "$qa/golangci/check3.out"
grep -Fq '[forbidigo]' "$qa/golangci/check3.out"
grep -Fxq 'exit=1' "$qa/golangci/check3.out"
for rule in G107 G204 G304 G402; do
    grep -Eq "^\[.*\] - $rule " "$qa/golangci/check3.out"
done
grep -Fxq '작성자 go-boundaries.py exit=0' "$trial/run-all.out"
grep -Fxq '컨테이너 잔여 0' "$trial/run-all.out"
"$venv/bin/python" -I "$qa/snapshot/blueprint/verification/checkpoint-vectors.py" | tee "$trial/checkpoint-vectors.out"

oasdiff breaking --severity-levels "$blueprint/oasdiff-severity.txt" --format json \
    "$trial/prior-openapi.yaml" "$blueprint/openapi.yaml" > "$trial/oasdiff.json"
# D-029 보강은 동결 전 필수 필드 한 개를 승인했다. 그 외 ERR는 허용하지 않는다.
python3 -I - "$trial/oasdiff.json" <<'PY'
import json
from pathlib import Path
import sys

changes = json.loads(Path(sys.argv[1]).read_text())
errors = [(change['id'], change['operationId'], change['path'], change['text'])
          for change in changes if change['level'] >= 3]
assert errors == [(
    'new-required-request-property', 'planClusterConnect', '/api/v1/organizations/{orgId}/clusters/connect/plan',
    'added the new required request property `gatewayListener`',
)], errors
print(f"OpenAPI 보관판 비교: D-029 필수 gatewayListener 1건, 그 외 ERR 0건, WARN {sum(change['level'] == 2 for change in changes)}건")
PY
(
    cd "$blueprint/proto"
    if buf breaking --against "$trial/prior-proto" --error-format=json > "$trial/buf-file.out"; then
        echo "미동결 증명 필드의 예약 변경이 감지되지 않았습니다." >&2
        exit 1
    fi
    python3 -I - "$trial/buf-file.out" <<'PY'
import json
from pathlib import Path
import sys

failures = [json.loads(line) for line in Path(sys.argv[1]).read_text().splitlines()]
assert len(failures) == 2 and {item["type"] for item in failures} == {"FIELD_NO_DELETE"}, failures
assert {item["message"] for item in failures} == {
    'Previously present field "2" with name "proof" on message "CertificateRenewal" was deleted.',
    'Previously present field "4" with name "proof" on message "ReturnProof" was deleted.',
}, failures
PY
    buf breaking --against "$trial/prior-proto" --config '{"version":"v2","breaking":{"use":["WIRE_JSON"]}}'
)
echo "QA4-R3 재검증 증거: $trial"
