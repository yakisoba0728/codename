"""Verify a local RC and install it with its own production binaries."""

import hashlib
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile

from vm import Invalid, require


HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
VERIFY = REPO / "scripts/release/verify-local-candidate.sh"
INSTALLER = REPO / "deploy/install/install.py"
BINARIES = ("codename", "codename-server", "codename-agent", "goose")
STAGES = ["verified", "engine", "plan", "apply", "postgres", "ready"]


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def lock(prefix, filename="versions.lock"):
    lines = (REPO / "tools" / filename).read_text().splitlines()
    [row] = [line.split("|") for line in lines if line.startswith(prefix + "|")]
    return row


def verify(args):
    require(re.fullmatch("[a-f0-9]{40}", args.sha), "invalid source SHA")
    require(not args.public_key.resolve().is_relative_to(args.bundle.resolve()),
            "supply an independent trusted key")
    version = lock("tool|cosign")[3]
    cosign = lock(f"tool-release|cosign|{version}|linux-amd64", "runner-tool-releases.lock")[5]
    require(digest(args.cosign) == cosign, "unexpected cosign binary")
    checked = subprocess.run(["bash", str(VERIFY), str(args.bundle), args.sha, str(args.cosign),
                              str(args.public_key)], timeout=180, capture_output=True, check=True)
    verified = [line for line in checked.stderr.decode(errors="replace").splitlines() if line == "Verified OK"]
    require(verified, "no cosign signature verification output")
    require((args.bundle / "SOURCE_COMMIT").read_text().strip() == args.sha, "source mismatch")
    require(digest(args.bundle / "deploy/install/install.py") == digest(INSTALLER),
            "use the trusted installer from the candidate source revision")
    require((args.bundle / "versions.lock").read_bytes() == (REPO / "tools/versions.lock").read_bytes(),
            "candidate and observer BOM differ")
    docker_hash = lock("runner-download|docker-x86_64")[3]
    require(digest(args.docker_archive) == docker_hash, "wrong Docker archive")
    return {"source_sha": args.sha, "manifest_sha256": digest(args.bundle / "SHA256SUMS"),
            "public_key_sha256": digest(args.public_key), "cosign": cosign,
            "verify_local_candidate_exit": 0, "cosign_output": verified, "docker_sha256": docker_hash,
            "docker": lock("reference|docker")[2], "postgres": lock("image|postgres")[3],
            "traefik": lock("image|traefik")[3:], "uplink": lock("image|busybox")[3:],
            "binaries": {name: digest(args.bundle / "linux-amd64" / name) for name in BINARIES}}


def install(guest, args, evidence):
    files = {"candidate": args.bundle, "verify": VERIFY, "installer.py": INSTALLER, "cosign": args.cosign,
             "trusted.pub": args.public_key, "docker.tgz": args.docker_archive,
             "postgres.tar": args.postgres_archive}
    with tempfile.TemporaryFile(dir=guest.root) as stream:
        with tarfile.open(fileobj=stream, mode="w") as archive:
            for name, path in files.items():
                archive.add(path, arcname=name)
        stream.seek(0)
        guest.remote("sudo -n install -d -m 0700 /root/e2e29 && "
                     "sudo -n tar -C /root/e2e29 --no-same-owner -xf -", stdin=stream, timeout=300)
    values = [guest.id, args.sha, evidence["cosign"], evidence["docker_sha256"],
              evidence["postgres"], evidence["docker"], evidence["manifest_sha256"]]
    require(all(re.fullmatch("[a-z0-9.:-]+", value) for value in values), "invalid installation input")
    stdout = b""
    try:
        stdout = guest.remote("sudo -n bash -se -- " + " ".join(values),
                              input=(HERE / "install.sh").read_bytes(), timeout=420)
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired) as exc:
        stdout = exc.stdout or b""
        raise Invalid("guest installation incomplete") from exc
    finally:
        # Keep only fixed stage names, never command output, DSNs, or bootstrap material.
        evidence["install"] = [stage for stage in stdout.decode(errors="replace").splitlines()
                               if stage in STAGES]
    require(evidence["install"] == STAGES, "guest installation evidence incomplete")
