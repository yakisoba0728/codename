#!/usr/bin/env python3
"""Manual E2E-29 rehearsal. Only 'run' can produce an E2E result."""

import argparse
import json
import os
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parent))
from candidate import digest, install, verify
from measure import Clock, Samples, utc
from observe import API, git_observation, inputs, observe
from vm import Failed, Guest, Invalid, require


def arguments():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("boot", "install", "run"))
    parser.add_argument("--base", type=Path, required=True, help="verified Ubuntu 24.04 amd64 qcow2")
    parser.add_argument("--base-sha256", required=True)
    parser.add_argument("--output", type=Path, required=True, help="new private evidence directory")
    parser.add_argument("--sha", help="expected 40-character candidate source SHA")
    for name in ("bundle", "cosign", "public-key", "docker-archive", "postgres-archive"):
        parser.add_argument("--" + name, type=Path)
    args = parser.parse_args()
    if args.mode != "boot" and not all(vars(args).values()):
        parser.error("install/run require all candidate and archive arguments")
    if args.mode == "run" and not sys.stdin.isatty():
        parser.error("run requires a local terminal for manual preparation and MFA")
    return args


def installation(guest, candidate, *, registered=False):
    # Check what is executing, not just what the archive contained.
    output = guest.remote("sudo -n bash -se -- " + ("live" if registered else "initial"), input=b"""
set -euo pipefail
for role in api gateway worker signer; do
    pid=$(systemctl show -p MainPID --value "codename-server@$role.service")
    sha256sum "/proc/$pid/exe"
done
sha256sum /usr/local/bin/codename-agent
if [[ $1 == live ]]; then
    for pid in $(pgrep -x codename-agent); do sha256sum "/proc/$pid/exe"; done
fi
{
    for role in api gateway worker signer; do
        systemctl cat "codename-server@$role.service"
    done
    sha256sum /etc/codename/peers.env /etc/codename/*/environment
    python3 -I -c 'import json,glob
for path in sorted(glob.glob("/etc/codename/*/server.json")):
    config=json.load(open(path))
    if path.endswith("/worker/server.json"):
        config.pop("GitHub", None)
    print(json.dumps(config,sort_keys=True))'
    docker exec -u postgres "codename-pg-$(cat /sys/class/dmi/id/product_uuid)" psql -XqAtw -d codename -vON_ERROR_STOP=1 \\
        -c "SELECT name,setting,source FROM pg_settings WHERE source IN ('configuration file','command line','environment variable') ORDER BY name"
} | sha256sum
""")
    got = [line.split()[0] for line in output.decode().splitlines()]
    defaults = got.pop()
    require(got == [candidate["binaries"]["codename-server"]] * 4 +
            [candidate["binaries"]["codename-agent"]] * (3 if registered else 1), "installed binary mismatch")
    require(defaults == candidate.setdefault("settings_sha256", defaults), "installation defaults changed")
    result = guest.remote(f"sudo -n docker exec -u postgres codename-pg-{guest.id} psql -XqAtw -d codename "
                          "-vON_ERROR_STOP=1 -c 'SELECT id,isolation_profile FROM codename.installations'")
    require(result.decode().strip() == guest.id + "|evaluation", "wrong installation or isolation profile")


def manual(guest, samples, report):
    marker = "a06-" + uuid.uuid4().hex
    ca = guest.root / "management-ca.pem"
    ca.write_bytes(guest.remote("sudo -n cat /etc/codename/management-ca.pem"))
    api = API(guest.open_management(), ca)
    print(f"State (temporary) {guest.root}\nssh -F {guest.root}/ssh.conf guest\n"
          f"Installation {guest.id}\nFIXTURE_MARKER={marker}\n"
          f"Management 127.0.0.1:{api.port} -> 127.0.0.1:7400 (SSH)\n"
          "Follow docs/e2e29-kvm.md. Prepare request.json, git-response.json and edge-ca.pem.")
    input("Press Enter after setup, before deploying the OCI image. ")
    cfg = inputs(guest.root)
    require((guest.root / "edge-ca.pem").is_file(), "missing lab CA")
    report["observations"]["git_response"] = git_observation(
        guest.root, cfg, samples.previous["observer_ns"], samples.clock.tick()[0])
    api.login()
    installation(guest, report["candidate"], registered=True)
    samples.thread.start()
    try:
        observe(guest, api, cfg, marker, samples.take, report["observations"])
    finally:
        samples.finish()
    installation(guest, report["candidate"], registered=True)


def rehearse(args, guest, clock, report):
    require(digest(args.base) == args.base_sha256, "base image digest mismatch")
    report["base_sha256"] = args.base_sha256
    if args.mode != "boot":
        report["stage"] = "candidate"
        report["candidate"] = verify(args)
    report["stage"] = "boot"
    report["machine"] = guest.start(args.base.resolve())
    samples = Samples(guest, clock, args.output / "samples.jsonl", report)
    samples.take("boot")
    if args.mode == "boot":
        return
    report["stage"] = "installation"
    install(guest, args, report["candidate"])
    installation(guest, report["candidate"])
    samples.take("install")
    if args.mode == "install":
        return
    report["stage"] = "manual setup and observation"
    manual(guest, samples, report)
    require(guest.machine() == report["machine"], "VM changed")
    report["stage"] = "observed"


def kernel_log(guest, report):
    data = guest.remote("sudo -n journalctl -k -b --quiet --no-pager -o cat", timeout=15)
    require(data.strip(), "kernel journal unavailable")
    # Multiple messages can describe one incident. Do not add them to vmstat's kill count.
    records = re.findall(rb"invoked oom-killer|oom-kill:|out of memory: killed process", data, re.I)
    report["oom_log_markers"] = len(records)
    if records:
        raise Failed("kernel recorded an OOM")


def execute(args):
    os.umask(0o077)
    args.output.mkdir(mode=0o700, exist_ok=False)
    clock = Clock()
    started, mono = clock.tick()
    clock.thread.start()
    report = {"mode": args.mode, "status": "invalid", "stage": "preflight", "start_utc": utc(started),
              "observations": {}, "cleanup": {"qemu": False, "ssh": False, "scratch": False}}
    guest = None
    scratch = None
    try:
        with tempfile.TemporaryDirectory(prefix="e2e29-") as folder:
            scratch = Path(folder)
            guest = Guest(scratch)
            try:
                try:
                    rehearse(args, guest, clock, report)
                except Failed:
                    kernel_log(guest, report)
                    raise
                kernel_log(guest, report)
            finally:
                guest.close()
                report["cleanup"].update(qemu=guest.process is None or guest.process.poll() is not None,
                                         ssh=guest.management is None or guest.management.poll() is not None)
        report["status"] = "passed" if args.mode == "run" else "not_run"
    except (Failed, Invalid) as exc:
        report.update(status="failed" if isinstance(exc, Failed) else "invalid", reason=str(exc))
    except (Exception, KeyboardInterrupt) as exc:
        # No exception text from SSH, HTTP, setup, or the verifier goes into the evidence.
        report["reason"] = type(exc).__name__
        if isinstance(exc, subprocess.CalledProcessError):
            report["exit_code"] = exc.returncode
    finally:
        clock.stop.set()
        clock.thread.join()
        ended, now = clock.tick()
        report.update(end_utc=utc(ended), elapsed_seconds=(now - mono) / 1e9, clock_jump=clock.regression)
        report["cleanup"]["scratch"] = scratch is not None and not scratch.exists()
        if clock.regression or not all(report["cleanup"].values()):
            report.update(status="invalid", reason="clock regression or incomplete cleanup")
        with (args.output / "report.json").open("x", encoding="utf-8") as out:
            json.dump(report, out, indent=2, ensure_ascii=False)
            out.write("\n")
    return report


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    options = arguments()
    try:
        result = execute(options)
    except FileExistsError:
        sys.exit("Evidence directory already exists. Preserve it and choose a new path.")
    print(result["status"], result.get("reason", ""), options.output / "report.json")
    sys.exit({"passed": 0, "failed": 1, "invalid": 2, "not_run": 3}[result["status"]])
