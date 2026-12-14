#!/usr/bin/env bash
# 독립 QA 러너의 스냅숏 복사본을 개정 계약으로 재실행한다.
set -euo pipefail
verification=$(cd -- "$(dirname -- "$0")" && pwd)
blueprint=$(dirname -- "$verification")
workspace=$(cd -- "$blueprint/../.." && pwd)
evidence=$(realpath -m -- "${1:?증거 디렉터리}")
tool_bin=$(realpath -- "${2:?고정 바이너리 디렉터리}")
venv=$(realpath -- "${3:?OpenAPI 검증 venv}")
redocly=$(realpath -- "${4:?Redocly node_modules}")
mkdir -p "$evidence"
trial=$(mktemp -d "$evidence/qa4-r2.XXXXXX")
cp -a "$workspace/review/qa-scripts/qa4" "$workspace/review/qa-scripts/qa4-r2" "$trial/"
qa="$trial/qa4-r2"
trap 'if [[ -s "$qa/pg/.container" ]]; then "$qa/pg/stop.sh"; fi' EXIT
cp -a "$blueprint/." "$qa/snapshot/blueprint/"
cp "$workspace/final/12-impl-blueprint.md" "$qa/snapshot/final/"
(
    cd "$qa/snapshot"
    find blueprint final -type f -print0 | LC_ALL=C sort -z | xargs -0 sha256sum > SHA256SUMS
)
python3 -I "$verification/adapt-qa4-r2.py" "$qa"
export PATH="$tool_bin:$PATH"
"$qa/run-all.sh" "$trial/work" "$tool_bin" "$venv" "$redocly" | tee "$trial/run-all.out"
grep -Eq '^OK=[1-9][0-9]+ NG=0$' "$qa/pg/rls2.out"
grep -Fq 'AUTHOR db-boundaries: exit 0' "$qa/pg/start.out"
grep -Fq 'AUTHOR registry diff=0' "$qa/pg/start.out"
grep -Fq 'permission denied for table host_reservations' "$qa/pg/h4x.out"
[[ $(grep -Fc 'duplicate key value violates unique constraint "host_reservations_pkey"' "$qa/pg/h4x.out") -eq 2 ]]
grep -Fq 'restored=1' "$qa/pg/h4x.out"
grep -Fq 'generated server/client build OK' "$qa/openapi/check.out"
grep -Fq 'StreamRecord 생성 여부: server=1 client=1' "$qa/openapi/check.out"
grep -Fxq '{}' "$qa/openapi/check.out"
grep -Fq 'go build generated proto OK' "$qa/proto/check.out"
grep -Fq '벡터 불일치 0건' "$qa/proto/check.out"
[[ $(grep -c ' OK$' "$qa/archlint/run2.out") -eq 19 ]]
grep -Fq '[depguard]' "$qa/golangci/check2.out"
grep -Fq '[forbidigo]' "$qa/golangci/check2.out"
grep -Fxq 'exit=1' "$qa/golangci/check2.out"
for rule in G107 G204 G304 G402; do
    grep -Eq "^\[.*\] - $rule " "$qa/golangci/check2.out"
done
grep -Fq '작성자 go-boundaries.py exit=0' "$trial/run-all.out"
grep -Fq '컨테이너 잔여 0' "$trial/run-all.out"
trap - EXIT
echo "QA4-R2 재검증 증거: $trial"
