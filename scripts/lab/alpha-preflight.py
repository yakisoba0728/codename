"""Read-only, machine-readable prerequisite and wall-clock check for release labs."""

import argparse
import datetime
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parents[2]
SECOND = 1_000_000_000
INTERVAL = SECOND // 10
OBSERVE_SECONDS = 70
IMAGES = ("postgres", "busybox", "registry", "docker", "traefik", "pebble", "buildkit", "k3s")


def utc(ns):
    return datetime.datetime.fromtimestamp(ns / SECOND, datetime.timezone.utc).isoformat(timespec="milliseconds")


def observe(seconds, *, wall=time.time_ns, elapsed=time.monotonic_ns, pause=time.sleep):
    """Measure UTC against monotonic time. Never set the clock or adjust a lease."""
    start = previous = elapsed()
    origin = prior = wall()
    deadline = start + seconds * SECOND
    steps = samples = gaps = 0
    first = None
    max_gap = max_error = 0
    while previous < deadline:
        pause(min(INTERVAL, deadline - previous) / SECOND)
        now, current = elapsed(), wall()
        samples += 1
        gap = now - previous
        if gap <= 0:
            raise RuntimeError("monotonic clock stalled")
        max_gap = max(max_gap, gap)
        if gap >= SECOND:
            gaps += 1
        error = abs((current - origin) - (now - start))
        max_error = max(error, max_error)
        if current < prior:
            steps += 1
            if first is None:
                first = {"from": utc(prior), "to": utc(current), "backwardNs": prior - current}
        previous, prior = now, current
    if steps or max_error >= SECOND:
        status = "invalid"
    elif gaps or seconds < OBSERVE_SECONDS:
        status = "incomplete"
    else:
        status = "pass"
    return {
        "result": status, "start": utc(origin), "end": utc(prior), "durationNs": previous - start,
        "samples": samples, "backwardSteps": steps, "firstBackward": first, "maxDivergenceNs": max_error,
        "gapsOverOneSecond": gaps, "maxSampleGapNs": max_gap,
    }


def command(*args):
    # Do not record raw stderr, Docker endpoints, credential helpers or environment variables.
    try:
        result = subprocess.run(args, cwd=ROOT, stdin=subprocess.DEVNULL, capture_output=True,
                                env={**os.environ, "GOTOOLCHAIN": "local", "GOWORK": "off"},
                                timeout=12, text=True, errors="replace", check=False)
    except (OSError, subprocess.TimeoutExpired):
        return ""
    return result.stdout.strip() if result.returncode == 0 else ""


def image_pins():
    pins = {}
    for row in (ROOT / "tools/versions.lock").read_text(encoding="utf-8").splitlines():
        fields = row.split("|")
        if fields[0] != "image" or len(fields) < 4 or fields[1] not in IMAGES:
            continue
        _, name, ref, digest = fields[:4]
        if name in pins or not re.fullmatch(r"sha256:[0-9a-f]{64}", digest) or ref.startswith("-"):
            raise ValueError("invalid or duplicate lab image pin")
        pins[name] = ref + "@" + digest
    if pins.keys() != set(IMAGES):
        raise ValueError("missing lab image pin")
    return pins


def dependencies(run=command, which=shutil.which):
    issues, missing = [], []
    if platform.system() != "Linux" or platform.machine() not in ("x86_64", "amd64"):
        issues.append("linux-amd64")
    for binary in ("git", "make", "gcc", "jq", "curl", "openssl", "flock", "tar", "sha256sum"):
        if not which(binary):
            issues.append(binary)
    toolchain = run("scripts/lab/go-toolchain")
    if not re.fullmatch(r"go\d+\.\d+\.\d+", toolchain) or run("go", "env", "GOVERSION") != toolchain:
        issues.append("go-toolchain")
    for name in ("pg_dump", "pg_restore"):
        if not re.match(rf"{name} \(PostgreSQL\) 18(?:\.|\s|$)", run(f"/usr/lib/postgresql/18/bin/{name}", "--version")):
            issues.append(name + "-18")
    engine = run("docker", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}} {{.Server.Version}}")
    if not re.fullmatch(r"linux/amd64 [0-9][A-Za-z0-9.+_~-]{1,64}", engine):
        issues.append("docker-linux-amd64")
        engine = None
    else:
        for name, ref in image_pins().items():
            raw = run("docker", "image", "inspect", ref, "--format", "{{json .RepoDigests}}")
            try:
                digests = json.loads(raw)
            except ValueError:
                digests = []
            suffix = "@" + ref.rsplit("@", 1)[1]
            if not isinstance(digests, list) or not any(isinstance(s, str) and s.endswith(suffix) for s in digests):
                missing.append(name)
    return {
        "failed": issues, "missingPinnedImages": missing, "docker": engine,
        "kvmDevice": Path("/dev/kvm").is_char_device(),
        "wsl": "microsoft" in platform.release().lower(),
    }


def verdict(clock, checks, require_images):
    if clock["result"] == "invalid":
        return "invalid"
    if checks and (checks["failed"] or (require_images and checks["missingPinnedImages"])):
        return "blocked"
    return clock["result"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--clock-only", action="store_true", help="skip the local tool and image inventory")
    parser.add_argument("--require-images", action="store_true", help="block on a missing pinned image")
    parser.add_argument("--seconds", type=int, default=OBSERVE_SECONDS, help="use 70 or more for a complete interval")
    args = parser.parse_args()
    if not 1 <= args.seconds <= 86400 or (args.clock_only and args.require_images):
        parser.error("choose 1..86400 seconds and compatible checks")
    report = {"schema": 1, "scope": "clock" if args.clock_only else "lab", "requireImages": args.require_images}
    try:
        head = command("git", "rev-parse", "HEAD")
        report["commit"] = head if re.fullmatch("[0-9a-f]{40}", head) else None
        report["dependencies"] = None if args.clock_only else dependencies()
        report["clock"] = observe(args.seconds)
        result = verdict(report["clock"], report["dependencies"], args.require_images)
    except (RuntimeError, OSError, ValueError, OverflowError) as exc:
        result = "invalid"
        report["error"] = type(exc).__name__
    report["result"] = result
    print(json.dumps(report, sort_keys=True, separators=(",", ":")))
    return 0 if result == "pass" else 1


if __name__ == "__main__":
    sys.exit(main())
