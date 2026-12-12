"""Compare the unit suite's observed passing tests with the reviewed floor."""

from collections import defaultdict
import json
from pathlib import Path
import sys


UPDATE = "github.com/codename-dev/codename/internal/platform/update"
REAL_COSIGN = "TestUPF09RealCosign"


def passing_tests(events):
    passed = defaultdict(set)
    for line in events:
        event = json.loads(line)
        test = event.get("Test", "")
        if event.get("Action") == "pass" and test.startswith("Test") and "/" not in test:
            passed[event["Package"]].add(test)
    return passed


def main(baseline, events):
    minimum = json.loads(baseline.read_text())
    with events.open() as stream:
        passed = passing_tests(stream)
    actual = {package: len(tests) for package, tests in passed.items()}
    failures = [
        f"{package}: 통과한 시험 {actual.get(package, 0)}개, 최소 {floor}개 필요"
        for package, floor in minimum.items() if actual.get(package, 0) < floor
    ]
    # New unit tests must not mask a skipped integration with the pinned tool.
    if UPDATE in minimum and REAL_COSIGN not in passed[UPDATE]:
        failures.append(f"{UPDATE}: 필수 시험 {REAL_COSIGN} 통과 기록 없음")
    if failures:
        print("\n".join(failures), file=sys.stderr)
        return 1
    print(f"패키지별 시험 수 검사 통과 ({len(minimum)}개 패키지)")
    return 0


if __name__ == "__main__":
    sys.exit(main(*map(Path, sys.argv[1:])))
