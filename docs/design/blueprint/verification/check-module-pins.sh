#!/usr/bin/env bash
# 설치 도구 핀과 Go 모듈 요구 버전을 읽기 전용으로 비교한다.
set -euo pipefail

lock=${1:?versions.lock 경로}
go_mod=${2:?go.mod 경로}
go mod edit -json "$go_mod" | python3 -I -c '
import json
import sys
from pathlib import Path

requirements = {item["Path"]: item["Version"] for item in json.load(sys.stdin).get("Require") or []}
pins = {}
for line in Path(sys.argv[1]).read_text().splitlines():
    fields = line.split("|")
    if fields[0] != "module":
        continue
    if len(fields) != 3 or not all(fields[1:]) or fields[1] in pins:
        raise SystemExit(f"잘못되거나 중복된 모듈 핀: {line}")
    _, name, version = fields
    pins[name] = version

if not pins:
    raise SystemExit("versions.lock에 모듈 핀이 없습니다.")
errors = []
for name, version in sorted(pins.items()):
    actual = requirements.get(name, "없음")
    if actual != version:
        errors.append(f"{name}: versions.lock {version}, go.mod {actual}")
if errors:
    raise SystemExit("\n".join(errors))
print(f"versions.lock과 go.mod의 모듈 핀 {len(pins)}건 일치")
' "$lock"
