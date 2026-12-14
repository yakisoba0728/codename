"""OpenAPI의 예제, 문서 작업표 및 알파 표면을 대조한다."""

from collections import Counter
from pathlib import Path
import json
import re

from jsonschema import Draft202012Validator, FormatChecker
import yaml


FINAL = Path(__file__).resolve().parents[2]
SPEC = yaml.safe_load((FINAL / "blueprint/openapi.yaml").read_text())
BLUEPRINT = (FINAL / "12-impl-blueprint.md").read_text()
SCHEMAS = SPEC["components"]["schemas"]


def validate_example(schema, value):
    validator = Draft202012Validator({"components": SPEC["components"], **schema}, format_checker=FormatChecker())
    validator.validate(value)


def check_examples(node):
    if isinstance(node, list):
        return sum(check_examples(item) for item in node)
    if not isinstance(node, dict):
        return 0
    count = 0
    if "schema" in node:
        for example in node.get("examples", {}).values():
            validate_example(node["schema"], example["value"])
            count += 1
        record = node.get("x-codename-record-schema")
        if record and "example" in node:
            for line in node["example"].splitlines():
                validate_example(record, json.loads(line))
                count += 1
    return count + sum(check_examples(child) for child in node.values())


def validate_flow(operation_id, seen=()):
    assert operation_id not in seen, (*seen, operation_id)
    for continuation in operations[operation_id][2]["x-codename-cli"].get("then", ()):
        assert continuation in operations, continuation
        validate_flow(continuation, (*seen, operation_id))


def request_field(operation, qualified_name):
    namespace, *fields = qualified_name.split(".")
    assert namespace == "body"
    schema = operation["requestBody"]["content"]["application/json"]["schema"]
    for field in fields:
        if "$ref" in schema:
            schema = SCHEMAS[schema["$ref"].rsplit("/", 1)[-1]]
        schema = schema["properties"][field]
    return schema


def mcp_projection(path, operation):
    fields = {}
    for reference in SPEC["paths"][path].get("parameters", []) + operation.get("parameters", []):
        param = SPEC["components"]["parameters"][reference["$ref"].rsplit("/", 1)[-1]]
        name = param["name"]
        if name == "scope" or (name == "follow" and operation["x-codename-cli"]["flow"] == "stream"):
            continue
        if param["in"] == "header" and name not in {"If-Match", "Idempotency-Key"}:
            continue
        assert name != "body" and name not in fields, (operation["operationId"], name)
        fields[name] = param["schema"]
    if "requestBody" in operation:
        schema = operation["requestBody"]["content"]["application/json"]["schema"]
        if operation["operationId"] == "applyChangePlan":
            original = SCHEMAS[schema["$ref"].rsplit("/", 1)[-1]]
            assert "approvalRef" in original["properties"] and "approvalRef" not in original.get("required", ())
            schema = {**original, "properties": {key: value for key, value in original["properties"].items()
                                                  if key != "approvalRef"}}
        fields["body"] = schema
    return {"type": "object", "properties": fields, "additionalProperties": False}


operations = {
    op["operationId"]: (method.upper(), path, op)
    for path, methods in SPEC["paths"].items()
    for method, op in methods.items()
    if method in {"get", "post", "patch", "put", "delete"}
}
table = dict((row[0], row[1:]) for row in re.findall(
    r"^\| `(\w+)` \| `(GET|POST) ([^`]+)` \| `([^`]*)` \| ([^|]+) \| ([^|]+) \| ([^|]+) \| ([^|]+) \|$",
    BLUEPRINT, re.M,
))
assert table.keys() == operations.keys(), "작업표와 명세의 작업 ID 차이"

toolsets = Counter()
features = set()
tool_names = set()
commands = {}
flows = Counter()
mcp_inputs = {}
for oid, (method, path, op) in operations.items():
    mcp = op["x-codename-mcp"]
    read = op["x-codename-risk"] == "read"
    if mcp["exposure"] == "tool":
        name = mcp["name"]
        assert name not in tool_names and re.fullmatch(r"[a-z0-9_]{1,64}", name), name
        tool_names.add(name)
        toolsets.update(mcp["toolset"])
        assert ("read" in mcp["toolset"]) == read, name
        mcp_inputs[oid] = mcp_projection(path, op)
    else:
        assert mcp["reason"], oid
    assert op["x-stability"] == "alpha" and op["x-codename-policy"], oid
    ids = op["x-codename-feature-ids"]
    features.update(ids)
    cli = op["x-codename-cli"]
    flow = cli["flow"]
    assert flow in {"read", "stream", "plan-apply", "direct"}, oid
    flows[flow] += 1
    assert (flow == "plan-apply") == (op["responses"].get("201", {}).get("$ref") ==
                                     "#/components/responses/PlanCreated"), oid
    assert (flow == "stream") == ("application/x-ndjson" in op["responses"].get("200", {}).get("content", {})), oid
    validate_flow(oid)
    for field, flag in cli.get("flags", {}).items():
        assert request_field(op, field) and re.fullmatch(r"--[a-z][a-z0-9-]+", flag), (oid, flag)
    for command in [cli.get("command"), *cli.get("aliases", [])]:
        if command:
            normalized = " ".join(command.split())
            assert normalized == command and re.fullmatch(r"[a-z0-9-]+(?: [a-z0-9-]+)*", normalized), command
            commands.setdefault(normalized, set()).add(oid)
    risk = op["x-codename-risk"]
    if oid == "planAppRestart":
        assert risk == "safe" and "중단이 있으면 change" in SCHEMAS["RestartPlan"]["description"]
    expected = (method, path.removeprefix("/api/v1"), op["x-codename-cli"].get("command", "—"),
                mcp.get("name") or "제외 · " + mcp["reason"], " · ".join(mcp.get("toolset", [])) or "—",
                risk, "·".join(ids))
    method_cell, path_cell, cli_cell, tool_cell, toolset_cell, risk_cell, feature_cell = map(str.strip, table[oid])
    assert (method_cell, path_cell, cli_cell, tool_cell, toolset_cell, risk_cell.replace("`", ""), feature_cell) == expected, oid
access_fields = {"accessProfile", "publicExposure", "listenAddresses", "listenPorts",
                 "managementTlsTermination", "adminMfaConfigured", "loginRateLimitEnabled"}
assert set(SCHEMAS["AccessStatus"]["required"]) == access_fields | {"isolationProfile", "managementOrigin"}
tailnet_join = SCHEMAS["AccessStatus"]["properties"]["tailnetJoinAvailable"]
assert tailnet_join["type"] == "boolean" and tailnet_join["readOnly"] is True
assert set(operations["getAccess"][2]["responses"]["200"]["headers"]) == {"Cache-Control"}
access_paragraph = next(line for line in BLUEPRINT.splitlines() if "D-050과 02 A.3의 `AccessStatus` 비교 키" in line)
comparison, additional = access_paragraph.split(". OpenAPI", 1)
assert set(re.findall(r"`(\w+)`", comparison)) == access_fields | {"AccessStatus"}
assert {"isolationProfile", "managementOrigin"} <= set(re.findall(r"`(\w+)`", additional))
access = SCHEMAS["AccessStatus"]
assert access["properties"]["writeLockReason"]["enum"] == [
    "restore", "upgrade-failed", "cp-history-regressed", "upgrade-in-progress",
]
version_fields = {"availableVersion": "0.1.1", "minSafeVersion": "0.1.0"}
for field in version_fields:
    properties = access["properties"][field]
    assert properties["type"] == "string" and properties["maxLength"] == 100 and properties["readOnly"] is True
access_status = {
    "accessProfile": "local", "publicExposure": False, "listenAddresses": ["127.0.0.1"], "listenPorts": [443],
    "managementTlsTermination": "local", "adminMfaConfigured": True, "loginRateLimitEnabled": True,
    "isolationProfile": "standard", "managementOrigin": "https://localhost",
}
access_validator = Draft202012Validator({"components": SPEC["components"], **access}, format_checker=FormatChecker())
assert access_validator.is_valid(access_status)
assert access_validator.is_valid({**access_status, **version_fields, "writeLockReason": "upgrade-in-progress"})
for field, version in version_fields.items():
    assert not access_validator.is_valid({**access_status, field: version}), field
    assert access_validator.is_valid({**access_status, **version_fields, field: "1" * 100}), field
    assert not access_validator.is_valid({**access_status, **version_fields, field: "1" * 101}), field
assert commands["status"] == {"getAccess"}
cluster_request = operations["planClusterConnect"][2]["requestBody"]["content"]["application/json"]["schema"]
assert cluster_request == {"$ref": "#/components/schemas/ClusterPlan"}
cluster_validator = Draft202012Validator({"components": SPEC["components"], **cluster_request}, format_checker=FormatChecker())
cluster = {"name": "lab", "spec": {"runtime": "kubernetes", "distribution": "k3s"},
           "projectRef": "00000000-0000-4000-8000-000000000001", "environmentRef": "00000000-0000-4000-8000-000000000002",
           "namespace": "app", "gatewayName": "edge", "gatewayNamespace": "infra", "baseGeneration": 0}
assert not cluster_validator.is_valid(cluster), "gatewayListener 필수"
for listener in ("a", "https-tenant.edge", "a" * 253):
    assert cluster_validator.is_valid({**cluster, "gatewayListener": listener}), listener
for listener in ("", "Upper", "edge/http", "https.", "-https", "a" * 254):
    assert not cluster_validator.is_valid({**cluster, "gatewayListener": listener}), listener
verify_cluster = operations["verifyCluster"][2]
assert "422" in verify_cluster["responses"]
assert all(term in verify_cluster["description"] for term in ("gatewayListener", "HTTPS", "Terminate", "E-RUN-002"))
assert {command: ids for command, ids in commands.items() if len(ids) > 1} == {
    "auth login": {"startLogin", "finishLogin"},
    "auth reauth": {"reauthenticate", "startStepUp", "finishStepUp"},
    "codename-server init": {"bootstrapBegin", "bootstrapComplete"},
}
reauth = operations["reauthenticate"][2]["responses"]["200"]
assert reauth["headers"]["Cache-Control"] == {"$ref": "#/components/headers/NoStore"}
reauth_schema = reauth["content"]["application/json"]["schema"]
assert reauth_schema == {"$ref": "#/components/schemas/SessionRotated"}
rotated = Draft202012Validator({"components": SPEC["components"], **reauth_schema}, format_checker=FormatChecker())
session_status = {"subjectRef": "00000000-0000-4000-8000-000000000001",
                  "expiresAt": "2026-12-03T00:01:00Z", "mfaVerified": True}
session_rotated = {**session_status, "publicExposure": True, "sessionToken": "a" * 43}
assert rotated.is_valid(session_rotated)
for field in ("publicExposure", "sessionToken"):
    assert not rotated.is_valid({key: value for key, value in session_rotated.items() if key != field}), field
status_schema = operations["getSession"][2]["responses"]["200"]["content"]["application/json"]["schema"]
status = Draft202012Validator({"components": SPEC["components"], **status_schema}, format_checker=FormatChecker())
assert status.is_valid(session_status) and not status.is_valid(session_rotated)

intent_schema = operations["startStepUp"][2]["requestBody"]["content"]["application/json"]["schema"]
intent = Draft202012Validator({"components": SPEC["components"], **intent_schema}, format_checker=FormatChecker())
scope = {"orgRef": "00000000-0000-4000-8000-000000000001", "projectRef": "00000000-0000-4000-8000-000000000002",
         "environmentRef": "00000000-0000-4000-8000-000000000003"}
digest = "sha256:" + "a" * 64
approval_items = [{"approvalId": f"00000000-0000-4000-8000-{i:012d}", "planDigest": digest} for i in range(1, 12)]
ordinary = {**scope, "operation": "approveApproval", "targetRef": approval_items[0]["approvalId"], "requestDigest": digest}
batch = {**scope, "operation": "approveApprovalBatch", "approvalBatch": approval_items[:2]}
assert intent.is_valid(ordinary) and intent.is_valid(batch)
assert intent.is_valid({**ordinary, "operation": "releaseAgentQuarantine"})
assert intent.is_valid({**batch, "approvalBatch": approval_items[:10]})
for invalid in (
    {key: value for key, value in ordinary.items() if key != "requestDigest"},
    {**ordinary, "approvalBatch": approval_items[:2]},
    {**ordinary, "operation": "approveApprovalBatch"},
    {key: value for key, value in batch.items() if key != "orgRef"},
    {**batch, "requestDigest": digest},
    {**batch, "targetRef": approval_items[0]["approvalId"]},
    {**batch, "approvalBatch": approval_items},
):
    assert not intent.is_valid(invalid), invalid

onboarding = operations["getOnboardingStatus"]
assert onboarding[1] == "/api/v1/bootstrap/status" and onboarding[2]["x-codename-cli"]["transport"] == "unix"
assert onboarding[2]["x-codename-mcp"]["exposure"] == "excluded"
for oid, path, policy, risk in [
    ("approveApprovalBatch", "/api/v1/approvals/batch/approve", "human-fresh-mfa", "change"),
    ("planResolveHeldOperation", "/api/v1/operations/{operationId}/resolve-held/plan", "human-mfa", "sensitive"),
    ("releaseAgentQuarantine", "/api/v1/organizations/{orgId}/agents/{agentId}/quarantine/release", "human-fresh-mfa", "sensitive"),
]:
    method, declared, operation = operations[oid]
    assert (method, declared, operation["x-codename-policy"], operation["x-codename-risk"]) == ("POST", path, policy, risk)
    assert operation["x-codename-mcp"]["exposure"] == "excluded"
release = operations["releaseAgentQuarantine"][2]
assert release["security"] == [{"HumanBearer": []}]
assert {"#/components/parameters/IdempotencyKey", "#/components/parameters/StepUpRequired"} <= {
    param["$ref"] for param in release["parameters"]
}
release_input = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/AgentQuarantineReleaseInput"})
assert release_input.is_valid({"incidentId": scope["orgRef"]}) and not release_input.is_valid({})
enrollment_approval = {"fingerprint": digest, "baseGeneration": 1}
for body in (enrollment_approval, {**enrollment_approval, "quarantineIncidentId": scope["orgRef"]}):
    validate_example({"$ref": "#/components/schemas/EnrollmentApprovalInput"}, body)
for name in ("AgentStatus", "EnrollmentStatus"):
    assert "identityQuarantine" not in SCHEMAS[name]["required"]
    assert SCHEMAS[name]["properties"]["identityQuarantine"]["readOnly"]
quarantine = {"incidentId": scope["orgRef"], "detectedAt": "2026-12-03T00:00:00Z",
              "previousConnection": {"certificateFingerprint": digest, "remoteAddress": "192.0.2.1"},
              "incomingConnection": {"certificateFingerprint": digest, "remoteAddress": "2001:db8::1"}}
quarantine_validator = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/AgentIdentityQuarantine"},
                                           format_checker=FormatChecker())
quarantine_validator.validate(quarantine)
assert not quarantine_validator.is_valid({**quarantine, "incomingConnection": {"certificateFingerprint": digest}})
assert not quarantine_validator.is_valid({**quarantine, "incomingConnection": {"certificateFingerprint": digest, "remoteAddress": "192.0.2.1/24"}})
assert SCHEMAS["ApproveApprovalBatchInput"]["properties"]["items"]["maxItems"] == 10
assert SCHEMAS["Cursor"]["pattern"] == "^[A-Za-z0-9_-]+$" and SCHEMAS["Cursor"]["maxLength"] == 1024
validate_example({"$ref": "#/components/schemas/OperationStatus"}, {
    "phase": "Held", "reason": "cp-history-regressed", "observedGeneration": 1, "conditions": [],
})
reason = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/OperationStatus"})
assert reason.is_valid({"phase": "Held", "reason": "risk-escalated", "observedGeneration": 1, "conditions": []})
assert not reason.is_valid({"phase": "Held", "observedGeneration": 1, "conditions": []})
assert not reason.is_valid({"phase": "Cancelled", "reason": "cp-history-regressed", "observedGeneration": 1, "conditions": []})
assert not reason.is_valid({"phase": "Cancelled", "reason": "risk-escalated", "observedGeneration": 1, "conditions": []})
assert reason.is_valid({"phase": "Cancelled", "reason": "ai-disabled", "observedGeneration": 1, "conditions": []})
assert reason.is_valid({"phase": "Succeeded", "observedGeneration": 1, "conditions": []})
assert not reason.is_valid({"phase": "Held", "reason": "future", "observedGeneration": 1, "conditions": []})
# D-019 보강(#22): 빌드 실패 두 코드는 작업 상태로만 오고 failureClass와 짝이 고정이다.
build_examples = operations["getOperation"][2]["responses"]["200"]["content"]["application/json"]["examples"]
assert {(example["value"]["status"]["problem"]["code"], example["value"]["status"]["failureClass"],
         example["value"]["status"]["problem"]["status"])
        for name, example in build_examples.items() if name.startswith("build")} == {
    ("E-BUILD-001", "user_build", 422), ("E-BUILD-002", "resource", 422)}
assert all(row in BLUEPRINT for row in ("| `E-BUILD-001` | 빌드 실패. 빌드 단계 실패·결과 검증 실패 | 작업 상태 | 1 |",
                                        "| `E-BUILD-002` | 빌드 하나의 상한 초과(시간·출력·메모리) | 작업 상태 | 1 |"))
# D-051 해석(2026-12-05): 소스 조회는 웹훅 수신 경로만 읽기 전용으로 알리고 시크릿은 싣지 않는다.
source_view = SCHEMAS["GitHubSourceSummary"]
assert set(source_view["properties"]) == {"uid", "name", "repositoryId", "approvedBranch", "webhookPath"}
assert "webhookPath" not in source_view["required"] and source_view["properties"]["webhookPath"]["readOnly"] is True
assert not any("secret" in name.lower() for name in source_view["properties"])
assert operations["receiveGitHubWebhook"][:2] == ("POST", "/api/v1/hooks/github/{hookId}")
source_check = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/GitHubSourceSummary"},
                                    format_checker=FormatChecker())
hook_uid = "00000000-0000-4000-8000-0000000000a1"
hook_path = operations["receiveGitHubWebhook"][1].replace("{hookId}", hook_uid)
source_row = {"uid": hook_uid, "name": "web", "repositoryId": "42",
              "approvedBranch": {"untrusted": True, "source": "github.branch", "text": "main", "truncated": False}}
assert source_check.is_valid(source_row) and source_check.is_valid({**source_row, "webhookPath": hook_path})
assert not any(source_check.is_valid({**source_row, "webhookPath": path}) for path in (
    "https://hooks.codename.example" + hook_path, hook_path.replace("a1", "A1"),
    operations["receiveGitHubWebhook"][1].replace("{hookId}", "web")))
assert not source_check.is_valid({**source_row, "webhookSecretRef": hook_uid})
assert "읽기 전용 `webhookPath`(`/api/v1/hooks/github/<훅 ID>`)" in BLUEPRINT
assert operations["verifyCluster"][2]["responses"]["422"] == {"$ref": "#/components/responses/Unprocessable"}
assert SCHEMAS["EnvironmentPlan"]["properties"]["protected"]["default"] is True
assert SCHEMAS["AIPolicy"]["properties"]["protected"]["default"] is True
assert SCHEMAS["ReleaseCommandSpec"]["properties"]["idempotent"]["default"] is False
assert SCHEMAS["VolumeMount"]["properties"]["mountPath"]["pattern"] == "^/"
assert SCHEMAS["ChangePlanStatus"]["properties"]["subjectName"]["readOnly"] is True
assert set(mcp_inputs["applyChangePlan"]["properties"]) == {"planId", "If-Match", "Idempotency-Key", "body"}
assert "follow" not in mcp_inputs["getAppLogs"]["properties"]
assert "body" in mcp_inputs["planSecretSet"]["properties"]
assert set(mcp_inputs["explainPlacement"]["properties"]) == {"orgId", "projectId", "environmentId", "body"}
assert mcp_inputs["explainPlacement"]["properties"]["body"] == {"$ref": "#/components/schemas/PlacementExplain"}
placement_op = operations["explainPlacement"][2]
assert placement_op["x-codename-cli"] == {"command": "placement explain", "flow": "read"}
assert placement_op["x-codename-mcp"]["name"] == "placement_explain"
placement_output = placement_op["responses"]["200"]["content"]["application/json"]["schema"]
assert placement_output == {"$ref": "#/components/schemas/PlacementExplanation"}
placement_check = Draft202012Validator({"components": SPEC["components"], **placement_output}, format_checker=FormatChecker())
target = "00000000-0000-4000-8000-000000000001"
old_target = "00000000-0000-4000-8000-000000000002"
basis = {"basisGeneration": 1, "candidates": [], "desired": 1, "available": 1}
move = {"slot": 1, "targetRef": target, "action": "move", "order": 1, "fromTargetRef": old_target}
docker = {**basis, "runtime": "docker", "decision": "decided", "slots": [move],
          "candidates": [{"targetRef": target, "eligible": True, "reasons": ["capacity-unverified"],
                          "reservation": {"cpu": "100m", "memory": "128Mi"}}]}
eligible_node = {"name": "node-a", "targetRef": target, "eligible": True, "reasons": []}
delegation = {"constraints": {"kubernetes.io/os": "linux"}, "eligibleNodeCount": 1}
kubernetes = {**basis, "runtime": "kubernetes", "decision": "delegated",
              "delegation": {**delegation, "nodes": [eligible_node]}}
unobserved_kubernetes = {**kubernetes, "available": 0, "delegation": {**delegation, "eligibleNodeCount": 0}}
swarm = {**basis, "runtime": "swarm", "decision": "unsupported", "available": 0, "unsupportedReason": "runtime-unsupported"}
for explanation in (docker, kubernetes, unobserved_kubernetes, swarm):
    placement_check.validate(explanation)
assert not placement_check.is_valid({**docker, "slots": [{key: val for key, val in move.items() if key != "fromTargetRef"}]})
assert not placement_check.is_valid({**docker, "slots": [{**move, "action": "keep", "order": 0}]})
assert not placement_check.is_valid({**kubernetes, "slots": []})
assert not placement_check.is_valid({**basis, "runtime": "swarm", "decision": "unsupported"})


def delegated_nodes_are_valid(nodes):
    response = {**kubernetes, "delegation": {**delegation, "nodes": nodes}}
    if not placement_check.is_valid(response):
        return False
    names = [node["name"] for node in nodes]
    return names == sorted(names)


ineligible_node = {**eligible_node, "name": "node-b", "eligible": False, "reasons": ["labels-mismatch"]}
assert delegated_nodes_are_valid([eligible_node, ineligible_node])
assert not delegated_nodes_are_valid([ineligible_node, eligible_node]), "노드는 이름순이어야 한다"
assert not delegated_nodes_are_valid([{**eligible_node, "reasons": ["labels-mismatch"]}])
assert not delegated_nodes_are_valid([{**ineligible_node, "reasons": []}])
numbered_nodes = [{**eligible_node, "name": "node-000"}]
numbered_nodes.extend({**ineligible_node, "name": f"node-{index:03d}"} for index in range(1, 501))
assert delegated_nodes_are_valid(numbered_nodes[:500]), "노드 500개는 허용한다"
assert not delegated_nodes_are_valid(numbered_nodes), "노드 501개는 거부한다"

assert SCHEMAS["ScopedSecretValuePlan"]["properties"]["value"]["minLength"] == 1
problem_status = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/Problem"})
problem = {"type": "/problems/cursor", "title": "보존 범위", "status": 410, "detail": "커서 만료", "instance": "/logs",
           "code": "E-STREAM-001", "requestId": "00000000-0000-4000-8000-000000000001", "retryable": False}
assert not problem_status.is_valid(problem)
assert problem_status.is_valid({**problem, "firstAvailableCursor": "cursor_end"})
assert not problem_status.is_valid({**problem, "firstAvailableCursor": "bad cursor"})
assert not problem_status.is_valid({**problem, "code": "E-AUTH-001", "firstAvailableCursor": "cursor_end"})
expired_plan = {**problem, "code": "E-PLAN-002"}
assert problem_status.is_valid(expired_plan)
gone_schema = SPEC["components"]["responses"]["StreamCursorGone"]["content"]["application/problem+json"]["schema"]
assert gone_schema["allOf"][1]["properties"] == {
    "code": {"type": "string", "const": "E-STREAM-001", "x-go-type": "string"},
    "status": {"type": "integer", "const": 410, "x-go-type": "int"},
}
gone = Draft202012Validator({"components": SPEC["components"], **gone_schema}, format_checker=FormatChecker())
for oid in ("getAppLogs", "streamOperation"):
    assert operations[oid][2]["responses"]["410"] == {"$ref": "#/components/responses/StreamCursorGone"}, oid
    assert gone.is_valid({**problem, "firstAvailableCursor": "cursor_end"}), oid
    assert not gone.is_valid(problem), oid
    assert not gone.is_valid(expired_plan), oid
    assert not gone.is_valid({**problem, "status": 400, "firstAvailableCursor": "cursor_end"}), oid
plan_status = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/ChangePlanStatus"})
plan = {"phase": "Planned", "risk": "destructive", "digest": "sha256:" + 64 * "b", "diff": [],
        "impact": "disruptive", "observedGeneration": 0, "conditions": [], "irreversible": True,
        "expiresAt": "2026-12-03T00:01:00Z", "baseGeneration": 1, "requiredApprovals": []}
assert not plan_status.is_valid(plan)
assert plan_status.is_valid({**plan, "subjectName": "sample"}), list(plan_status.iter_errors({**plan, "subjectName": "sample"}))
route_status = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/RouteStatus"})
route = {"phase": "Ready", "observedGeneration": 1, "conditions": [], "pendingChange": "dns-change"}
assert not route_status.is_valid(route)
assert route_status.is_valid({**route, "pendingOperationRef": "00000000-0000-4000-8000-000000000001"})
route = {**route, "pendingChange": "exposure-change", "pendingOperationRef": "00000000-0000-4000-8000-000000000001"}
assert not route_status.is_valid(route)
challenge = {"txtName": "_codename-verify.fixture.example.test", "txtValue": "A" * 26, "expiresAt": "2026-12-10T00:00:00Z"}
assert route_status.is_valid({**route, "pendingExposure": {"mode": "edge"}, "ownershipChallenge": challenge})
assert not route_status.is_valid({**route, "pendingChange": "dns-change", "pendingExposure": {"mode": "edge"}})
assert plan_status.is_valid({**plan, "risk": "sensitive", "ownershipChallenge": challenge})
assert not plan_status.is_valid({**plan, "risk": "sensitive", "ownershipChallenge": {**challenge, "txtValue": "a" * 26}})
assert not plan_status.is_valid({**plan, "risk": "sensitive", "ownershipChallenge": {**challenge, "txtName": "fixture.example.test"}})
recovery = {"cause": "cp-history-regressed", "stage": "awaiting-fence", "emergency": False}
validate_example({"$ref": "#/components/schemas/RecoveryStatus"}, recovery)
recovery_schema = Draft202012Validator({"components": SPEC["components"], "$ref": "#/components/schemas/RecoveryStatus"})
assert not recovery_schema.is_valid({**recovery, "checkpointDigest": "sha256:" + "b" * 64})
assert not recovery_schema.is_valid({**recovery, "stage": "unknown"})
assert "Deleted" in SCHEMAS["TunnelStatus"]["properties"]["phase"]["enum"]
assert "retryable" in SCHEMAS["Problem"]["required"]
assert all(row.count("|") == 6 for row in BLUEPRINT[BLUEPRINT.index("| 코드 | 의미 | HTTP | CLI | MCP |"):
           BLUEPRINT.index("분류는 0 성공")].splitlines() if row.startswith("|"))

print(f"경로 {len(SPEC['paths'])} · 작업 {len(operations)} · 스키마 {len(SCHEMAS)} · 연계 기능 ID {len(features)}")
print(f"JSON Schema 예제·NDJSON 레코드 {check_examples(SPEC)} · MCP 고유 도구 {len(tool_names)} · 묶음 {dict(toolsets)}")
print(f"CLI 흐름 {dict(flows)} · 이어지는 작업과 스키마 플래그 · 파괴적 계획 이름 · 라우트/터널 상태 확인")
print(f"MCP 입력 투영 {len(mcp_inputs)}개 · 이름 충돌 0 · 스트림 커서 오류 및 빈 시크릿 계약 확인")
print("AccessStatus 필수 키 9개·D-050 비교 키 7개 및 Gateway SectionName 검증")
print("업그레이드 진행 표시와 버전 알림 두 필드의 동시 제공 검증")
print("K 배치 노드의 관측 없음·500개 상한·이름순·적격 사유 제약 검증")
print("재인증 세션 회전 응답과 단일 동작·일괄 승인 step-up 분기 검증")
print("TXT 첫 결속·대기 노출 경로·복구 상태 투영 확인")
print("격리 해제의 사람 MFA·멱등 경계와 가산 조회·등록 승인 스키마 확인")
print("소스 조회의 웹훅 수신 경로 노출과 시크릿 비노출 확인")
