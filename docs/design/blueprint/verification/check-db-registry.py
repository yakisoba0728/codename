"""02 A.5.1의 활성 표를 실제 PostgreSQL 카탈로그와 대조한다."""

from pathlib import Path
import re
import sys


root = Path(__file__).resolve().parents[3]
architecture = (root / "final/02-architecture.md").read_text()
registry = architecture.split("#### A.5.1 PostgreSQL 표와 열 권한 등록", 1)[1].split("### A.6", 1)[0]
required = set()
deferred = set()
for line in registry.splitlines():
    cells = line.split("|")
    if len(cells) != 5:
        continue
    names = re.findall(r"`([a-z0-9_]+)`", cells[2])
    (deferred if "(v0.4)" in cells[1] else required).update(names)

app = {line.split("|", 1)[0] for line in Path(sys.argv[1]).read_text().splitlines()}
queue = set(Path(sys.argv[2]).read_text().splitlines())
actual = app | queue
# 02 이관 전에는 부록 D에 등록한 청사진 이름을 포함한다.
pending_handoff = {
    "route_dns_challenges", "recovery_states", "trigger_observation_heads",
    "agent_identity_quarantines", "recovery_targets",
    "agent_enrollment_challenges", "agent_replacement_approvals",
    "provider_account_work", "provider_tailnet_work", "provider_tunnel_work",
    "spec_route_work", "tailnet_join_admissions",
} - required
expected = required | pending_handoff
if not required or app & queue or actual != expected or actual & deferred:
    raise SystemExit(f"등록 누락 {sorted(actual - expected)}, 실제 누락 {sorted(expected - actual)}, 스키마 중복 {sorted(app & queue)}")
print(f"등록 목록 일치: 업무 {len(app)}, River {len(queue)}, 후속 제외 {len(deferred)}, 02 반영 대기 {sorted(pending_handoff)}")
