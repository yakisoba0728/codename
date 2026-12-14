"""§8.3의 복구 전상을 합성 키와 독립 바이너리 인코더로 재현한다."""

from datetime import datetime, timedelta, timezone
from hashlib import sha256
import json
from pathlib import Path
import re
from struct import pack
import sys
from uuid import UUID

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat


PURPOSE = b"codename/recovery-checkpoint/1\0"
HANDOVER_PURPOSE = b"codename/recovery-checkpoint-handover/1\0"
SEED = bytes(range(32))
KEY = Ed25519PrivateKey.from_private_bytes(SEED)
INSTALL, ORG, USER, OBJECT = [str(UUID(int=n, version=4)) for n in range(1, 5)]
HANDOVER_ATTEMPT = str(UUID(int=5, version=4))
OLD_DESTINATION, NEW_DESTINATION = (
    sha256(f"https://{host}.example.test\ncheckpoints".encode()).digest()
    for host in ("old", "new")
)
START = datetime(2026, 12, 3, tzinfo=timezone.utc)
EPOCH = datetime(1970, 1, 1, tzinfo=timezone.utc)
UUID_PATTERN = r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}"
U = UUID_PATTERN
KINDS = {
    "token-revoked": rf"org/{U}/token/{U}",
    "session-revoked": rf"user/{U}/session/{U}",
    "certificate-revoked": rf"org/{U}/node/{U}(?:/cert/(?:[0-9a-f]{{2}}){{1,20}})?",
    "provider-revoked": rf"org/{U}/provider/{U}",
    "account-disabled": rf"user/{U}",
    "account-deleted": rf"user/{U}",
    "role-removed": rf"org/{U}/(?:member/{U}|project/{U}/grant/{U})",
    "trust-advanced": f"installation/{INSTALL}",
    "checkpoint-key-delegated": rf"installation/{INSTALL}/checkpoint-key/[0-9a-f]{{64}}",
    "destination-moved": rf"installation/{INSTALL}/destination/(?!0{{64}}$)[0-9a-f]{{64}}",
}


def field(value):
    data = value.encode("utf-8")
    size = len(data)
    prefix = bytearray()
    while size >= 128:
        prefix.append((size & 127) | 128)
        size >>= 7
    prefix.append(size)
    return bytes(prefix) + data


def record(sequence, generation, kind, subject, at, previous):
    if len(subject.encode("utf-8")) > 256 or not re.fullmatch(KINDS[kind], subject):
        raise ValueError("비정규 주체 참조")
    micros = (at - EPOCH) // timedelta(microseconds=1)
    return (UUID(INSTALL).bytes + pack(">QQ", sequence, generation) + field(kind) + field(subject)
            + pack(">q", micros) + previous)


subjects = (
    ("token-revoked", f"org/{ORG}/token/{OBJECT}"),
    ("session-revoked", f"user/{USER}/session/{OBJECT}"),
    ("certificate-revoked", f"org/{ORG}/node/{OBJECT}"),
    ("certificate-revoked", f"org/{ORG}/node/{OBJECT}/cert/00fa0123456789abcdef0123456789abcdef0012"),
    ("provider-revoked", f"org/{ORG}/provider/{OBJECT}"),
    ("account-disabled", f"user/{USER}"),
    ("account-deleted", f"user/{USER}"),
    ("role-removed", f"org/{ORG}/member/{USER}"),
    ("role-removed", f"org/{ORG}/project/{OBJECT}/grant/{USER}"),
    ("trust-advanced", f"installation/{INSTALL}"),
    ("destination-moved", f"installation/{INSTALL}/destination/{NEW_DESTINATION.hex()}"),
)
previous = bytes(32)
entries = []
for sequence, (kind, subject) in enumerate(subjects, start=1):
    generation = 5 if kind in ("trust-advanced", "destination-moved") else 4
    at = START + timedelta(microseconds=sequence)
    encoded = record(sequence, generation, kind, subject, at, previous)
    digest = sha256(encoded).digest()
    signature = KEY.sign(PURPOSE + digest)
    KEY.public_key().verify(signature, PURPOSE + digest)
    entries.append({"sequence": sequence, "generation": generation, "kind": kind, "subject_ref": subject,
                    "occurred_at": at.isoformat(), "previous_digest": previous.hex(), "record_hex": encoded.hex(),
                    "sha256": digest.hex(), "ed25519": signature.hex()})
    previous = digest

project_ref = f"org/{ORG}/project/{OBJECT}/grant/{USER}"
project_length = len(project_ref)
assert project_length > 127 and field(project_ref)[:2] == bytes((project_length & 127 | 128, 1))
for kind, subject in (
    ("session-revoked", f"user/{USER}"),
    ("account-deleted", "user/0000000A-0000-4000-8000-000000000003"),
    ("role-removed", f"org/{ORG}/member/{USER}/"),
    ("certificate-revoked", f"org/{ORG}/node/{OBJECT}/cert/00F0"),
    ("certificate-revoked", f"org/{ORG}/node/{OBJECT}/cert/f"),
    ("certificate-revoked", f"org/{ORG}/node/{OBJECT}/cert/{'00' * 21}"),
    ("trust-advanced", f"installation/{ORG}"),
    ("destination-moved", f"installation/{INSTALL}/destination/{'0' * 64}"),
    ("destination-moved", f"installation/{ORG}/destination/{NEW_DESTINATION.hex()}"),
    ("destination-moved", f"installation/{INSTALL}/destination/{NEW_DESTINATION.hex().upper()}"),
    ("account-disabled", f"user/\n{USER}"),
    ("token-revoked", f"org/{ORG}/token/{OBJECT.replace('-', '')}"),
):
    try:
        record(1, 4, kind, subject, START, bytes(32))
    except ValueError:
        continue
    raise AssertionError((kind, subject))

entry = entries[0]
changed = record(1, 4, entry["kind"], f"org/{ORG}/token/{USER}", START + timedelta(microseconds=1), bytes(32))
try:
    KEY.public_key().verify(bytes.fromhex(entry["ed25519"]), PURPOSE + sha256(changed).digest())
except InvalidSignature:
    pass
else:
    raise AssertionError("다른 정규 주체의 서명 수락")

head, move = entries[-2:]
credential_generation = 2
head_digest = bytes.fromhex(head["sha256"])
def encode_handover(old, new, generation, sequence, digest):
    if not any(old) or not any(new) or old == new or generation <= 0:
        raise ValueError("비정규 인계 의도")
    return (UUID(INSTALL).bytes + UUID(HANDOVER_ATTEMPT).bytes + old + new
            + pack(">QQ", generation, sequence) + digest)


for old, new, generation in (
    (bytes(32), NEW_DESTINATION, 2),
    (OLD_DESTINATION, bytes(32), 2),
    (OLD_DESTINATION, OLD_DESTINATION, 2),
    (OLD_DESTINATION, NEW_DESTINATION, 0),
):
    try:
        encode_handover(old, new, generation, head["sequence"], head_digest)
    except ValueError:
        continue
    raise AssertionError("비정규 인계 의도를 수락함")

handover_record = encode_handover(OLD_DESTINATION, NEW_DESTINATION, credential_generation, head["sequence"], head_digest)
handover_digest = sha256(handover_record).digest()
handover_signature = KEY.sign(HANDOVER_PURPOSE + handover_digest)
KEY.public_key().verify(handover_signature, HANDOVER_PURPOSE + handover_digest)
assert move["sequence"] == head["sequence"] + 1 and move["previous_digest"] == head["sha256"]
assert move["subject_ref"] == f"installation/{INSTALL}/destination/{NEW_DESTINATION.hex()}"
for preimage in (PURPOSE + handover_digest, HANDOVER_PURPOSE + sha256(handover_record[:-32] + bytes(32)).digest()):
    try:
        KEY.public_key().verify(handover_signature, preimage)
    except InvalidSignature:
        continue
    raise AssertionError("다른 도메인 또는 머리 digest의 인계 서명 수락")
handover = {
    "purpose_hex": HANDOVER_PURPOSE.hex(),
    "attempt_id": HANDOVER_ATTEMPT,
    "old_destination_id": OLD_DESTINATION.hex(),
    "old_endpoint": "https://old.example.test",
    "old_bucket": "checkpoints",
    "new_destination_id": NEW_DESTINATION.hex(),
    "new_endpoint": "https://new.example.test",
    "new_bucket": "checkpoints",
    "credential_generation": credential_generation,
    "sequence": head["sequence"],
    "head_digest": head["sha256"],
    "record_hex": handover_record.hex(),
    "sha256": handover_digest.hex(),
    "ed25519": handover_signature.hex(),
}

# 기존 11건과 인계 벡터를 보존하고 별도 체인에서 위임 권한을 시험한다.
DELEGATED_SEED = bytes(range(32, 64))
delegated_key = Ed25519PrivateKey.from_private_bytes(DELEGATED_SEED)
delegated_public = delegated_key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw)
delegated_id = sha256(delegated_public).hexdigest()


def delegation_vector(sequence, generation, kind, subject, parent, key, accepted):
    at = START + timedelta(microseconds=sequence)
    encoded = record(sequence, generation, kind, subject, at, parent)
    digest = sha256(encoded).digest()
    sig = key.sign(PURPOSE + digest)
    key.public_key().verify(sig, PURPOSE + digest)
    return {"sequence": sequence, "generation": generation, "kind": kind, "subject_ref": subject,
            "occurred_at": at.isoformat(), "previous_digest": parent.hex(), "record_hex": encoded.hex(),
            "sha256": digest.hex(), "ed25519": sig.hex(), "accepted": accepted}


delegate = delegation_vector(
    1, 4, "checkpoint-key-delegated",
    f"installation/{INSTALL}/checkpoint-key/{delegated_id}", bytes(32), KEY, True,
)
delegate["public_key"] = delegated_public.hex()
revoked = delegation_vector(
    2, 4, "certificate-revoked", f"org/{ORG}/node/{OBJECT}",
    bytes.fromhex(delegate["sha256"]), delegated_key, True,
)
unauthorized = delegation_vector(
    3, 5, "trust-advanced", f"installation/{INSTALL}",
    bytes.fromhex(revoked["sha256"]), delegated_key, False,
)
assert delegate["subject_ref"].endswith("/" + sha256(bytes.fromhex(delegate["public_key"])).hexdigest())
assert revoked["generation"] == delegate["generation"] and revoked["previous_digest"] == delegate["sha256"]
assert unauthorized["previous_digest"] == revoked["sha256"]
try:
    KEY.public_key().verify(bytes.fromhex(unauthorized["ed25519"]), PURPOSE + bytes.fromhex(unauthorized["sha256"]))
except InvalidSignature:
    pass
else:
    raise AssertionError("위임 키가 서명한 세대 전진이 복구 공개 키로 검증됨")

delegation = {"delegated_seed_hex": DELEGATED_SEED.hex(), "entries": [delegate, revoked, unauthorized]}

manifest = Path(__file__).with_name("checkpoint-preimages.json")
content = {"purpose_hex": PURPOSE.hex(), "private_seed_hex": SEED.hex(), "installation": INSTALL,
           "entries": entries, "handover": handover, "delegation": delegation}
if sys.argv[1:] == ["--write-fixture"]:
    manifest.write_text(json.dumps(content, indent=2) + "\n")
else:
    assert json.loads(manifest.read_text()) == content, "복구 체크포인트 고정 전상·digest·서명 불일치"
print(f"복구 체크포인트 고정 전상 {len(entries)}건, 인계 의도 1건, 위임 벡터 3건 및 비정규·변조 부정 벡터 일치")
