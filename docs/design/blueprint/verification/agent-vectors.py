"""생성 Python 타입·Ed25519로 §6.2의 고정 벡터를 독립 확인한다."""

from hashlib import sha256
from hmac import digest as hmac_digest
from ipaddress import ip_address
from pathlib import Path
import json
import sys

from codename.agent.v1 import agent_pb2 as agent, enrollment_pb2 as enrollment, work_pb2 as work
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat
from cryptography.hazmat.primitives.kdf.hkdf import HKDF


document = Path(__file__).resolve().parents[2] / "12-impl-blueprint.md"
blueprint = document.read_text()
nonce = bytes(range(32))
key = Ed25519PrivateKey.from_private_bytes(nonce)
preimages = {}


def uid(number):
    return f"00000000-0000-4000-8000-{number:012d}"


def canonical(message):
    # 독립 벡터 계산에만 protobuf 결정적 직렬화를 사용한다.
    return message.SerializeToString(deterministic=True)


def timestamp(message, field, seconds):
    getattr(message, field).FromJsonString(f"2026-12-03T00:00:{seconds:02d}Z")


def signed(purpose, message, vector=None):
    preimage = b"codename.agent.v1/" + purpose.encode() + b"/1\0" + canonical(message)
    sig = key.sign(preimage)
    key.public_key().verify(sig, preimage)
    preimages[vector or purpose] = {"signing_input_hex": preimage.hex(), "sha256": sha256(preimage).hexdigest(),
                                    "ed25519": sig.hex()}
    return sha256(preimage).hexdigest(), sig.hex()


def proof(purpose, message):
    digest, signature = signed(purpose, message)
    if sys.argv[1:] != ["--write-fixture"]:
        assert f"| `{purpose}` | `{digest}` | `{signature}` |" in blueprint, purpose
    print(f"{purpose}: 일치")


def envelope():
    action = work.WorkInput(retire_tunnel_connector=work.RetireTunnelConnector(tunnel_id=uid(6), group_id=uid(7)))
    digest = sha256(canonical(action)).digest()
    preimages["work-input"] = {"canonical_hex": canonical(action).hex(), "sha256": digest.hex()}
    work_key = work.SignedEnvelope(
        installation_id=uid(1), org_id=uid(2), agent_id=uid(3), target_kind=work.TARGET_KIND_SERVER,
        target_id=uid(4), role=work.AGENT_ROLE_EDGE, action=work.ACTION_RETIRE_TUNNEL_CONNECTOR,
        input_digest=digest, operation_id=uid(5), step=2, resource_generation=8,
        scope=work.WORK_SCOPE_ORGANIZATION, resource_id=uid(6),
    )
    work_input = b"codename.agent.v1/work-key/1\0" + canonical(work_key)
    work_digest = sha256(work_input).digest()
    preimages["work-key"] = {"signing_input_hex": work_input.hex(), "sha256": work_digest.hex()}
    msg = work.SignedEnvelope()
    msg.CopyFrom(work_key)
    msg.work_digest = work_digest
    msg.policy_generation, msg.enrollment_generation, msg.trust_generation = 2, 3, 4
    msg.sequence, msg.key_id, msg.nonce, msg.lease_fence = 10, "fixture", nonce, 2
    msg.signing_format, msg.protocol_version, msg.resource_fence, msg.attempt = 1, 1, 3, 1
    timestamp(msg, "issued_at", 0)
    timestamp(msg, "expires_at", 45)
    _, signature = signed("work-envelope", msg)
    for name, value in [("`input_digest` (정규 WorkInput SHA-256)", digest.hex()), ("업무 SHA-256", work_digest.hex()), ("서명", signature)]:
        assert f"| {name} | `{value}` |" in blueprint, name
    print("work-envelope: 일치")
    msg.signature = bytes.fromhex(signature)
    return msg


previous_envelope = envelope()
m=agent.HelloResult(protocol_version=1,session_id=uid(8),trust_generation=4,enrollment_generation=3,policy_generation=2,expected_journal_counter=7,expected_journal_digest=nonce,session_challenge=nonce,last_receipt_sequence=6)
m.resource_watermarks.add(resource_id=uid(6),max_generation=8)
m.checkpoint_proof.client_nonce=nonce
m.checkpoint_proof.key_id='fixture'
timestamp(m.checkpoint_proof,'expires_at',30)
timestamp(m,'server_time',0)
proof('hello-checkpoint',m)
m=agent.SessionLease(session_id=uid(8),agent_id=uid(3),sequence=1,policy_generation=2,enrollment_generation=3,trust_generation=4,key_id='fixture')
timestamp(m,'issued_at',0);timestamp(m,'expires_at',30)
proof('session-lease',m)
m=agent.DataStreamGrant(session_id=uid(8),stream_id=uid(9),application_id=uid(10),operation_id=uid(5),key_id='fixture',agent_id=uid(3),trust_generation=4)
m.cursor.spool_epoch=uid(11);m.cursor.next_offset=7
timestamp(m,'issued_at',0);timestamp(m,'expires_at',30)
proof('data-stream-grant',m)
proof('trust-transition',agent.TrustTransition(installation_id=uid(1),previous_generation=3,trust_generation=4,trust_manifest_digest=nonce,key_id='fixture'))

def report():
    return agent.ReportProof(session_id=uid(8),agent_id=uid(3),key_id='fixture',journal_counter=7,report_sequence=6,session_challenge=nonce)


renewal = agent.CertificateRenewal(csr_der=b"fixture-csr", enrollment_generation=3, trust_generation=4,
                                   report_proof=report())
proof("certificate-renewal", renewal)
poll = enrollment.EnrollmentPoll(enrollment_id=uid(23), challenge=nonce)
proof("enrollment-poll", poll)


def reject_changed_proof(purpose, message, foreign_key=False):
    vector = preimages[purpose]
    verifier = Ed25519PrivateKey.from_private_bytes(bytes(range(32, 64))) if foreign_key else key
    try:
        verifier.public_key().verify(bytes.fromhex(vector["ed25519"]),
                                     b"codename.agent.v1/" + purpose.encode() + b"/1\0" + canonical(message))
    except InvalidSignature:
        return
    raise AssertionError(f"{purpose}: 다른 challenge 또는 키의 증명 수락")


reject_changed_proof("enrollment-poll", poll, foreign_key=True)
poll.challenge = bytes(32)
reject_changed_proof("enrollment-poll", poll)
renewal.report_proof.session_id = uid(18)
reject_changed_proof("certificate-renewal", renewal)

m=agent.WorkReceipt(operation_id=uid(5),step=2,sequence=1,work_digest=nonce,
    receipt_phase=agent.RECEIPT_PHASE_COMPLETED,agent_id=uid(3),target_id=uid(4),
    trust_generation=4,enrollment_generation=3,report_proof=report(),attempt=1)
proof('work-receipt',m)
# A31: 작업 입력 digest에 결속된 에지의 미확정 결과와 빌더의 종결 분류. 빌드 실패 코드는 D-019 보강(#22).
receipt = agent.WorkReceipt()
receipt.CopyFrom(m)
def receipt_work_digest(message, action, role):
    binding = work.SignedEnvelope(
        installation_id=uid(1), org_id=uid(2), agent_id=receipt.agent_id,
        target_kind=work.TARGET_KIND_SERVER, target_id=receipt.target_id,
        role=role, action=action, input_digest=sha256(canonical(message)).digest(),
        operation_id=receipt.operation_id, step=receipt.step,
        scope=work.WORK_SCOPE_ORGANIZATION, resource_id=uid(6), resource_generation=8,
    )
    return sha256(b"codename.agent.v1/work-key/1\0" + canonical(binding)).digest()


edge_input = work.WorkInput(apply_route=work.ApplyRoute())
receipt.work_digest = receipt_work_digest(edge_input, work.ACTION_APPLY_ROUTE, work.AGENT_ROLE_EDGE)
receipt.receipt_phase = agent.RECEIPT_PHASE_RESULT_UNKNOWN
receipt.code = "E-ROUTE-002"
signed("work-receipt", receipt, "work-receipt-edge-unknown")
build_input = work.WorkInput(run_build=work.RunBuild())
receipt.work_digest = receipt_work_digest(build_input, work.ACTION_RUN_BUILD, work.AGENT_ROLE_BUILDER)
for name, phase, code in (
    ("rejected-node", agent.RECEIPT_PHASE_REJECTED, "E-RUN-002"),
    ("rejected-input", agent.RECEIPT_PHASE_REJECTED, "E-RUN-001"),
    ("completed-node", agent.RECEIPT_PHASE_COMPLETED, "E-RUN-002"),
    ("completed-build", agent.RECEIPT_PHASE_COMPLETED, "E-BUILD-001"),
    ("completed-build-limit", agent.RECEIPT_PHASE_COMPLETED, "E-BUILD-002"),
    ("completed-platform", agent.RECEIPT_PHASE_COMPLETED, "E-PLATFORM-001"),
    ("completed-success", agent.RECEIPT_PHASE_COMPLETED, ""),
):
    receipt.receipt_phase = phase
    receipt.code = code
    signed("work-receipt", receipt, "work-receipt-run-build-" + name)
m=agent.Observation(sequence=6,report_proof=report())
m.resources.add(resource_id=uid(6),revision_id=uid(12),service_id=uid(13),placement_id=uid(14),slot=1,
    spec_digest=nonce,image_digest=nonce,resource_generation=8,applied_work_digest=nonce,applied_operation_id=uid(5),applied_step=2,
    conditions=[agent.RESOURCE_CONDITION_READY])
proof('observation',m)
# A39: 값이 없는 기존 벡터와 준비 근거·명시 순번이 있는 벡터를 모두 보존한다.
rollout = agent.Observation()
rollout.CopyFrom(m)
resource = rollout.resources[0]
resource.private_uplink = "192.0.2.10:8080"
timestamp(resource, "public_ready_at", 4)
resource.ready_edge_backends.extend([uid(24), uid(25)])
resource.restart_ordinal = 0
signed("observation", rollout, "observation-rollout-evidence")
proof('journal-proof',agent.JournalProof(journal_instance=uid(15),journal_digest=nonce,previous_journal_digest=bytes(32),session_challenge=nonce,report_proof=report()))
proof('heartbeat',agent.Heartbeat(session_id=uid(8),sequence=6,trust_generation=4,enrollment_generation=3,writable=True,report_proof=report()))
proof('log-batch',agent.LogBatch(cursor=agent.SpoolCursor(spool_epoch=uid(11),next_offset=7),report_proof=report()))
proof('log-gap',agent.LogGap(spool_epoch=uid(11),start_offset=7,end_offset=8,reason=agent.LOG_GAP_REASON_RETENTION,report_proof=report()))
m=agent.ScheduleLease(installation_id=uid(1),org_id=uid(2),agent_id=uid(3),schedule_id=uid(16),schedule_digest=nonce,
    trust_generation=4,enrollment_generation=3,policy_generation=2,key_id='fixture')
m.issued_at.FromJsonString('2026-12-03T00:00:00Z')
m.expires_at.FromJsonString('2026-12-04T00:00:00Z')
proof('schedule-lease',m)


def canonical_set(message, field, key):
    entries = getattr(message, field)
    ordered = sorted(entries, key=key)
    if len({key(entry) for entry in ordered}) != len(entries):
        raise ValueError(field)
    del entries[:]
    entries.extend(ordered)


def sort_observation(value):
    result = agent.Observation()
    result.CopyFrom(value)
    canonical_set(result, "resources", lambda item: (item.resource_id, item.placement_id, item.service_id, item.slot))
    canonical_set(result, "capabilities", str)
    for item in result.resources:
        canonical_set(item, "conditions", int)
        if item.HasField("route_address_evidence"):
            canonical_set(item.route_address_evidence, "public_ips", lambda ip: (ip_address(ip).version, ip_address(ip).packed))
    return result


m = agent.Observation(sequence=6, capabilities=["runtime", "edge"], report_proof=report())
m.resources.add(resource_id=uid(6), placement_id=uid(14), service_id=uid(13), slot=3)
m.resources.add(resource_id=uid(6), placement_id=uid(14), service_id=uid(13), slot=1,
                conditions=[agent.RESOURCE_CONDITION_SERVING, agent.RESOURCE_CONDITION_READY])
ordered = sort_observation(m)
assert canonical(m) != canonical(ordered)
assert list(ordered.capabilities) == ["edge", "runtime"]
assert [item.slot for item in ordered.resources] == [1, 3]
assert list(ordered.resources[0].conditions) == [agent.RESOURCE_CONDITION_READY, agent.RESOURCE_CONDITION_SERVING]
signed("observation", ordered, "observation-two-unsorted-slots")
route = m.resources[0].route_address_evidence
route.source_profile, route.namespace, route.name = work.ROUTE_PROFILE_GATEWAY, "fixture", "gateway"
route.resource_uid, route.observed_generation = uid(22), 2
route.public_ips.extend(("2001:db8::7", "192.0.2.7"))
ordered_route = sort_observation(m)
assert list(ordered_route.resources[1].route_address_evidence.public_ips) == ["192.0.2.7", "2001:db8::7"]
signed("observation", ordered_route, "observation-route-address")
m.resources.add().CopyFrom(m.resources[0])
try:
    sort_observation(m)
except ValueError:
    pass
else:
    raise AssertionError("중복 관측 슬롯")

ack = agent.ReceiptAck(operation_id=uid(5), step=2, sequence=1, receipt_phase=agent.RECEIPT_PHASE_COMPLETED,
                       work_digest=nonce, session_id=uid(8), agent_id=uid(3), trust_generation=4,
                       enrollment_generation=3, key_id="fixture", committed_report_sequence=6, session_challenge=nonce)
ack.resource_watermarks.add(resource_id=uid(7), max_generation=12)
ack.resource_watermarks.add(resource_id=uid(6), max_generation=8)
canonical_set(ack, "resource_watermarks", lambda item: item.resource_id)
_, signature = signed("receipt-ack", ack)
ack.signature = bytes.fromhex(signature)
hello = agent.HelloResult(protocol_version=1, session_id=uid(18), agent_id=uid(3), trust_generation=4,
                          enrollment_generation=3, policy_generation=2, last_receipt_sequence=5,
                          session_challenge=nonce, expected_journal_counter=7, expected_journal_digest=nonce)
hello.checkpoint_proof.client_nonce = nonce
hello.checkpoint_proof.key_id = "fixture"
hello.resource_watermarks.add(resource_id=uid(6), max_generation=7)
timestamp(hello, "server_time", 0)
timestamp(hello.checkpoint_proof, "expires_at", 30)
digest, _ = signed("hello-checkpoint", hello, "hello-checkpoint-regressed")
regression = agent.HistoryRegression(hello_signing_digest=bytes.fromhex(digest),
                                    last_receipt_sequence=ack.committed_report_sequence, previous_ack=ack)
regression.resource_watermarks.extend(ack.resource_watermarks)
assert hello.last_receipt_sequence < ack.committed_report_sequence and hello.trust_generation == ack.trust_generation
assert hello.agent_id == ack.agent_id and hello.resource_watermarks[0].max_generation < ack.resource_watermarks[0].max_generation
signed("journal-proof", agent.JournalProof(journal_instance=uid(15), journal_digest=nonce,
       previous_journal_digest=bytes(32), session_challenge=nonce, report_proof=report(),
       history_regression=regression), "journal-proof-regression")
regression_without_ack = agent.HistoryRegression(hello_signing_digest=bytes.fromhex(digest),
                                                  previous_envelope=previous_envelope)
assert regression_without_ack.DESCRIPTOR.fields_by_name["previous_envelope"].number == 6
assert regression_without_ack.WhichOneof("committed_evidence") == "previous_envelope"
assert (previous_envelope.installation_id, previous_envelope.org_id, previous_envelope.target_id) == (uid(1), uid(2), uid(4))
assert (previous_envelope.agent_id, previous_envelope.enrollment_generation, previous_envelope.trust_generation) == (
    hello.agent_id, hello.enrollment_generation, hello.trust_generation)
resource_id = previous_envelope.resource_id
regression_without_ack.resource_watermarks.add(resource_id=resource_id, max_generation=previous_envelope.resource_generation)
hello_watermarks = {item.resource_id: item.max_generation for item in hello.resource_watermarks}
assert hello_watermarks[resource_id] < previous_envelope.resource_generation
key.public_key().verify(previous_envelope.signature, bytes.fromhex(preimages["work-envelope"]["signing_input_hex"]))
signed("journal-proof", agent.JournalProof(journal_instance=uid(15), journal_digest=nonce,
       previous_journal_digest=bytes(32), session_challenge=nonce, report_proof=report(),
       history_regression=regression_without_ack), "journal-proof-regression-envelope")


def sealing_proof():
    def public(secret):
        return secret.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw)

    def pop(secret, peer, material):
        shared = secret.exchange(peer.public_key())
        assert shared != bytes(32)
        derived = HKDF(algorithm=hashes.SHA256(), length=32, salt=nonce,
                       info=b"codename.agent.v1/sealing-key-pop/1").derive(shared)
        return hmac_digest(derived, material, "sha256")

    node = X25519PrivateKey.from_private_bytes(bytes(range(32, 64)))
    verifier = X25519PrivateKey.from_private_bytes(bytes(range(64, 96)))
    other = X25519PrivateKey.from_private_bytes(bytes(range(96, 128)))
    challenge = enrollment.SealingKeyChallenge(challenge_id=uid(17), nonce=nonce,
                                                ephemeral_public_key=public(verifier))
    timestamp(challenge, "expires_at", 59)
    binding = enrollment.SealingKeyBinding(mode=enrollment.SEALING_BINDING_MODE_ENROLL, installation_id=uid(1),
        org_id=uid(2), target_id=uid(4), trust_generation=4, enrollment_token_digest=nonce,
        identity_public_key_digest=sha256(public(key)).digest(), delivery_public_key=public(node),
        delivery_key_id=sha256(public(node)).digest(), challenge=challenge, purpose="secret-delivery")
    for mode, name in ((enrollment.SEALING_BINDING_MODE_ENROLL, "sealing-key-enroll"),
                       (enrollment.SEALING_BINDING_MODE_ROTATE, "sealing-key-rotate"),
                       (enrollment.SEALING_BINDING_MODE_RETURN, "sealing-key-return")):
        binding.mode = mode
        if mode != enrollment.SEALING_BINDING_MODE_ENROLL:
            binding.ClearField("enrollment_token_digest")
            binding.agent_id, binding.enrollment_generation = uid(3), 3
        digest, signature = signed("sealing-key-binding", binding, name)
        material = bytes.fromhex(digest)
        proof_bytes = pop(node, verifier, material)
        assert pop(verifier, node, material) == proof_bytes
        assert pop(verifier, other, material) != proof_bytes
        preimages[name]["x25519_hkdf_hmac"] = proof_bytes.hex()
        changed = enrollment.SealingKeyBinding()
        changed.CopyFrom(binding)
        changed.target_id = uid(20)
        try:
            key.public_key().verify(bytes.fromhex(signature), b"codename.agent.v1/sealing-key-binding/1\0" + canonical(changed))
        except InvalidSignature:
            pass
        else:
            raise AssertionError("다른 대상의 결속 서명")


def sealed_input():
    def digest(message):
        return sha256(canonical(message)).digest()

    def logical(message):
        projected = work.WorkInput()
        projected.CopyFrom(message)
        projected.deliver_secret.ClearField("sealed_value")
        projected.deliver_secret.ClearField("delivery_key_id")
        return digest(projected)

    secret = work.SecretVersionRef(version_id=uid(19), purpose="runtime", key="credential",
                                   delivery=work.SECRET_DELIVERY_MODE_FILE)
    input_value = work.WorkInput(deliver_secret=work.DeliverSecret(secret=secret, destination_ref=uid(6),
                                 sealed_value=b"fixture-1", delivery_key_id=nonce, secret_id=uid(20)))
    original, first_digest = logical(input_value), digest(input_value)
    input_value.deliver_secret.delivery_key_id = sha256(nonce).digest()
    input_value.deliver_secret.sealed_value = b"fixture-2"
    assert logical(input_value) == original and digest(input_value) != first_digest
    binding = work.SecretDeliveryBinding(installation_id=uid(1), org_id=uid(2), agent_id=uid(3),
        enrollment_generation=3, delivery_key_id=input_value.deliver_secret.delivery_key_id, secret_id=uid(20),
        secret_version_id=uid(19), purpose="runtime", operation_id=uid(5), step=2, target_id=uid(4))
    preimages["secret-delivery-binding"] = {"canonical_hex": canonical(binding).hex(), "sha256": digest(binding).hex(),
        "initial_input_digest": first_digest.hex(), "renewed_input_digest": digest(input_value).hex(),
        "stable_input_projection": original.hex()}
    binding.agent_id = uid(8)
    assert digest(binding).hex() != preimages["secret-delivery-binding"]["sha256"]
    input_value.deliver_secret.secret_id = uid(21)
    assert logical(input_value) != original


sealing_proof()
sealed_input()
route = work.WorkInput(apply_route=work.ApplyRoute(route_id=uid(6), group_id=uid(7), host="fixture.example.test",
    profile=work.ROUTE_PROFILE_EDGE))
backend = route.apply_route.backends.add(uid=uid(24), private_address="10.23.0.24", port=8080)
backend.health.CopyFrom(work.BackendHealth(kind=work.PROBE_KIND_HTTP, path="/", port=8080,
    http_success_min=100, http_success_max=499, interval_millis=5000, timeout_millis=1000, weak=True))
route_bytes = canonical(route)
route_digest = sha256(route_bytes).hexdigest()
preimages["route-backend-health"] = {"canonical_hex": route_bytes.hex(), "sha256": route_digest}
backend.health.http_success_min, backend.health.http_success_max, backend.health.weak = 200, 399, False
assert sha256(canonical(route)).hexdigest() != route_digest

candidate = work.WorkInput(ensure_revision=work.EnsureRevision(
    application_id=uid(10), service_id=uid(13), revision_id=uid(12), placement_id=uid(14),
    image=work.ImageReference(repository="registry.example.test/fixture/app", digest=nonce),
    kubernetes_stage=work.KUBERNETES_REVISION_STAGE_PREPARE))
labels = candidate.ensure_revision.settings
labels.required_node_labels.add(key="topology.kubernetes.io/zone", value="fixture-a")
labels.required_node_labels.add(key="kubernetes.io/os", value="linux")
unordered = canonical(candidate)
canonical_set(labels, "required_node_labels", lambda label: label.key)
prepare_bytes = canonical(candidate)
assert prepare_bytes != unordered
canonical_set(labels, "required_node_labels", lambda label: label.key)
assert canonical(candidate) == prepare_bytes
labels.required_node_labels.add(key="kubernetes.io/os", value="windows")
try:
    canonical_set(labels, "required_node_labels", lambda label: label.key)
except ValueError:
    del labels.required_node_labels[-1]
else:
    raise AssertionError("중복 노드 라벨 키가 정규화됨")

preimages["kubernetes-revision-prepare"] = {"canonical_hex": prepare_bytes.hex(), "sha256": sha256(prepare_bytes).hexdigest()}
label_work_key = work.SignedEnvelope(
    installation_id=uid(1), org_id=uid(2), project_id=uid(15), environment_id=uid(16),
    agent_id=uid(3), target_kind=work.TARGET_KIND_CLUSTER, target_id=uid(4),
    role=work.AGENT_ROLE_CLUSTER_CONNECTOR, action=work.ACTION_ENSURE_REVISION,
    input_digest=sha256(prepare_bytes).digest(), operation_id=uid(5), step=2,
    resource_generation=8, scope=work.WORK_SCOPE_ENVIRONMENT, resource_id=uid(14),
)
label_envelope = work.SignedEnvelope()
label_envelope.CopyFrom(previous_envelope)
label_envelope.MergeFrom(label_work_key)
label_envelope.ClearField("signature")
label_envelope.work_digest = sha256(b"codename.agent.v1/work-key/1\0" + canonical(label_work_key)).digest()
_, label_signature = signed("work-envelope", label_envelope, "work-envelope-kubernetes-labels")
labels.required_node_labels[1].value = "fixture-b"
label_envelope.input_digest = sha256(canonical(candidate)).digest()
assert label_envelope.input_digest != label_work_key.input_digest
try:
    key.public_key().verify(bytes.fromhex(label_signature), b"codename.agent.v1/work-envelope/1\0" + canonical(label_envelope))
except InvalidSignature:
    labels.required_node_labels[1].value = "fixture-a"
else:
    raise AssertionError("노드 라벨 값 변경 뒤 기존 서명이 허용됨")

candidate.ensure_revision.kubernetes_stage = work.KUBERNETES_REVISION_STAGE_SHIFT
candidate.ensure_revision.expected_active_revision_id = uid(25)
shift_bytes = canonical(candidate)
preimages["kubernetes-revision-shift"] = {"canonical_hex": shift_bytes.hex(), "sha256": sha256(shift_bytes).hexdigest()}
candidate.ensure_revision.expected_active_revision_id = uid(26)
assert prepare_bytes != shift_bytes and canonical(candidate) != shift_bytes

# C-2: 구현의 K 노드 재고 벡터를 되읽어 이름·라벨·taint 정렬을 확인한다.
inventory = agent.Observation.FromString(bytes.fromhex(
    "0806120608809abcc9061806327b0a2430303030303030302d303030302d343030302d383030302d3030303030303030"
    "30303038122430303030303030302d303030302d343030302d383030302d3030303030303030303030331a0766697874"
    "757265200728063a20000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f3a92010a243030"
    "3030303030302d303030302d343030302d383030302d3030303030303030303031321002180322570a086c6162656c6c"
    "656412090a0161120465617374120c0a047a6f6e65120477657374180122140a06636f72646f6e120a4e6f5363686564"
    "756c6522180a04736f667412105072656665724e6f5363686564756c653001220d0a09756e6c6162656c65641801"
))
inventory.kubernetes_inventory.nodes.reverse()
for item in inventory.kubernetes_inventory.nodes:
    item.labels.reverse()
    item.taints.reverse()
    canonical_set(item, "labels", lambda label: label.key)
    canonical_set(item, "taints", lambda taint: (taint.key, taint.effect))
canonical_set(inventory.kubernetes_inventory, "nodes", lambda item: item.name)
signed("observation", inventory, "observation-kubernetes-inventory")
assert preimages["observation-kubernetes-inventory"]["sha256"] == "304f70db43a390ecff09d164498c2fa7b4f215b0f5a4fc37dcbb2784675196b7"

# S-3: 전체 구성에는 준비 부분집합에 없는 백엔드도 포함된다.
route_evidence = agent.RouteTransitionEvidence(route_id=uid(6), group_id=uid(21), route_generation=9,
                                               hostname="app.example.test")
route_evidence.backends.add(backend_id=uid(25), private_address="10.23.0.25", port=8080,
                            revision_id=uid(12), placement_id=uid(14), workload_target_id=uid(7))
route_evidence.backends.add(backend_id=uid(24), private_address="10.23.0.24", port=8080,
                            revision_id=uid(11), placement_id=uid(15), workload_target_id=uid(9))
canonical_set(route_evidence, "backends", lambda backend: backend.backend_id)
assert [backend.backend_id for backend in route_evidence.backends] == [uid(24), uid(25)]
route_report = agent.Observation(sequence=5, observed_generation=9, report_proof=report())
route_report.resources.add(resource_id=uid(6), route_generation=9, resource_generation=9,
                           ready_edge_backends=["10.23.0.24:8080"]).route_transition_evidence.CopyFrom(route_evidence)
_, route_signature = signed("observation", route_report, "observation-route-transition")
route_report.resources[0].route_transition_evidence.backends[1].revision_id = uid(26)
try:
    key.public_key().verify(bytes.fromhex(route_signature), b"codename.agent.v1/observation/1\0" + canonical(route_report))
except InvalidSignature:
    pass
else:
    raise AssertionError("구성원의 리비전 변조를 수락함")

transition_preimage = b"codename.agent.v1/route-transition-evidence/1\0" + canonical(route_evidence)
transition = work.WorkInput(apply_route=work.ApplyRoute(
    route_id=uid(6), group_id=uid(21), host="app.example.test", profile=work.ROUTE_PROFILE_EDGE,
    expected_route_transition_digest=sha256(transition_preimage).digest(),
))
transition.apply_route.backends.add(uid=uid(24), private_address="10.23.0.24", port=8080)
transition_bytes = canonical(transition)
preimages["work-input-route-transition"] = {"canonical_hex": transition_bytes.hex(),
                                             "sha256": sha256(transition_bytes).hexdigest()}
transition.apply_route.ClearField("expected_route_transition_digest")
assert canonical(transition) != transition_bytes
backend = transition.apply_route.backends[0]
backend.revision_id, backend.placement_id, backend.workload_target_id = uid(11), uid(15), uid(9)
edge_binding = canonical(transition)
preimages["work-input-edge-binding"] = {"canonical_hex": edge_binding.hex(),
                                        "sha256": sha256(edge_binding).hexdigest()}
backend.revision_id = uid(12)
assert canonical(transition) != edge_binding

# D-029 보강: K Gateway 라우트는 승인 listener와 안정 Service 포트 이름을 입력 digest에 결속한다.
k_route = work.WorkInput(apply_route=work.ApplyRoute(
    route_id=uid(6), group_id=uid(7), host="app.example.test", profile=work.ROUTE_PROFILE_GATEWAY,
    namespace="fixture", gateway_name="gateway", gateway_namespace="gateway-system", gateway_listener="https",
))
k_route.apply_route.backends.add(uid=uid(14), port_name="http")
k_route_bytes = canonical(k_route)
preimages["work-input-kubernetes-route"] = {"canonical_hex": k_route_bytes.hex(),
                                            "sha256": sha256(k_route_bytes).hexdigest()}
k_route.apply_route.gateway_listener = "http"
assert canonical(k_route) != k_route_bytes
k_route.apply_route.gateway_listener = "https"
k_route.apply_route.backends[0].port_name = "metrics"
assert canonical(k_route) != k_route_bytes

# S-3: 같은 서비스·배치·슬롯의 기존 인스턴스와 후보를 한 순번으로 묶는다.
docker_instances = agent.Observation(sequence=5, observed_generation=9, report_proof=report())
docker_service = docker_instances.resources.add(resource_id=uid(6), service_id=uid(6), resource_generation=9)
for n, generation in ((2, 9), (1, 8)):
    instance = docker_service.docker_serving_revisions.add(
        instance_id=f"{n:064x}", revision_id=uid(11+n), applied_generation=generation,
        restart_ordinal=0, private_uplink=f"10.23.0.{n}:8080", image_digest=nonce,
        spec_digest=bytes(reversed(nonce)), placement_id=uid(14), slot=1,
    )
    if n == 1:
        instance.applied_work.CopyFrom(agent.DockerAppliedWorkRef(operation_id=uid(5), step=2, work_digest=nonce))
canonical_set(docker_service, "docker_serving_revisions", lambda instance: instance.instance_id)
assert [instance.applied_generation for instance in docker_service.docker_serving_revisions] == [8, 9]
_, instances_signature = signed("observation", docker_instances, "observation-docker-serving-revisions")
docker_service.docker_serving_revisions[0].ClearField("restart_ordinal")
try:
    key.public_key().verify(bytes.fromhex(instances_signature),
                            b"codename.agent.v1/observation/1\0" + canonical(docker_instances))
except InvalidSignature:
    pass
else:
    raise AssertionError("실제 순번 0을 누락한 보고를 수락함")

# K-3: 하트비트의 자원별 관측 순번은 resource_id 순으로 정규화하고 중복을 거부한다. 빈 목록이면 기존 heartbeat 벡터와 같다.
watermarked = agent.Heartbeat(session_id=uid(8), sequence=6, trust_generation=4, enrollment_generation=3, writable=True,
                              report_proof=report())
watermarked.observation_watermarks.add(resource_id=uid(17), sequence=5)
watermarked.observation_watermarks.add(resource_id=uid(6), sequence=4)
ordered_heartbeat = agent.Heartbeat()
ordered_heartbeat.CopyFrom(watermarked)
canonical_set(ordered_heartbeat, "observation_watermarks", lambda item: item.resource_id)
assert canonical(watermarked) != canonical(ordered_heartbeat)
assert [item.resource_id for item in ordered_heartbeat.observation_watermarks] == [uid(6), uid(17)]
signed("heartbeat", ordered_heartbeat, "heartbeat-observation-watermarks")
duplicate = agent.Heartbeat()
duplicate.CopyFrom(ordered_heartbeat)
duplicate.observation_watermarks.add(resource_id=uid(6), sequence=3)
try:
    canonical_set(duplicate, "observation_watermarks", lambda item: item.resource_id)
    raise AssertionError("같은 자원의 관측 순번 중복 수락")
except ValueError:
    pass
plain = agent.Heartbeat(session_id=uid(8), sequence=6, trust_generation=4, enrollment_generation=3, writable=True,
                        report_proof=report())
assert canonical(plain) == bytes.fromhex(preimages["heartbeat"]["signing_input_hex"])[len(b"codename.agent.v1/heartbeat/1\0"):]

# B6-04: 같은 구조의 준비 응답과 작업 임대는 서명 용도로 분리한다.
prepare = agent.SessionLease(session_id=uid(8), agent_id=uid(3), sequence=5, policy_generation=2,
                             enrollment_generation=3, trust_generation=4, key_id="fixture")
timestamp(prepare, "issued_at", 0)
timestamp(prepare, "expires_at", 30)
_, prepare_hex = signed("renewal-lease-prepare", prepare)
prepare_signature = bytes.fromhex(prepare_hex)
try:
    key.public_key().verify(prepare_signature, b"codename.agent.v1/session-lease/1\0" + canonical(prepare))
except InvalidSignature:
    pass
else:
    raise AssertionError("준비 서명을 작업 임대로 수락함")

confirmation = agent.Heartbeat()
confirmation.CopyFrom(plain)
confirmation.renewal_lease_signature = prepare_signature
_, confirmation_hex = signed("heartbeat", confirmation, "heartbeat-renewal-confirmation")
try:
    key.public_key().verify(bytes.fromhex(confirmation_hex), b"codename.agent.v1/heartbeat/1\0" + canonical(plain))
except InvalidSignature:
    pass
else:
    raise AssertionError("준비 서명을 생략한 확인 하트비트 수락")

k_restart = work.WorkInput(ensure_revision=work.EnsureRevision(
    application_id=uid(10), service_id=uid(13), revision_id=uid(12), placement_id=uid(14),
    image=work.ImageReference(repository="registry.example.test/fixture/app", digest=nonce),
    kubernetes_stage=work.KUBERNETES_REVISION_STAGE_RESTART, expected_active_revision_id=uid(12), restart_ordinal=2))
docker_restart = work.WorkInput(ensure_revision=k_restart.ensure_revision)
docker_restart.ensure_revision.ClearField("kubernetes_stage")
docker_restart.ensure_revision.ClearField("expected_active_revision_id")
docker_restart.ensure_revision.slot = 1
retire_instance = work.WorkInput(retire_revision=work.RetireRevision(
    application_id=uid(10), service_id=uid(13), revision_id=uid(12), placement_id=uid(14), slot=1,
    drain_timeout_seconds=30, restart_ordinal=1))
for name, action in (
    ("docker-revision-restart", docker_restart),
    ("kubernetes-revision-restart", k_restart),
    ("docker-revision-retire-instance", retire_instance),
):
    encoded = canonical(action)
    preimages[name] = {"canonical_hex": encoded.hex(), "sha256": sha256(encoded).hexdigest()}
    instance = getattr(action, action.WhichOneof("action"))
    instance.ClearField("restart_ordinal")
    assert sha256(canonical(action)) != sha256(encoded)

manifest = Path(__file__).with_name("agent-preimages.json")
if sys.argv[1:] == ["--write-fixture"]:
    manifest.write_text(json.dumps(preimages, indent=2) + "\n")
else:
    assert json.loads(manifest.read_text()) == preimages, "고정 전상·digest·서명 불일치"
print(f"고정 전상 {len(preimages)}건 및 정렬·봉인·이력 부정 벡터 일치")
