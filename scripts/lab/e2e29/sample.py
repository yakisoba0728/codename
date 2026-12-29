"""Short, read-only guest command. Sent on stdin once per sample. No resident collector."""

from collections import Counter
import hashlib
import http.client
import json
import os
from pathlib import Path
import pwd
import re
import socket
import sys
import time


def read(path):
    return Path(path).read_text().strip()


def docker(path):
    with socket.socket(socket.AF_UNIX) as sock:
        sock.settimeout(3)
        sock.connect("/run/docker.sock")
        client = http.client.HTTPConnection("localhost")
        client.sock = sock
        client.request("GET", "/v1.57" + path)
        reply = client.getresponse()
        if reply.status != 200:
            raise ValueError("Docker observation unavailable")
        return json.load(reply)


def inventory():
    containers = {}
    for item in docker("/containers/json"):
        info = docker("/containers/" + item["Id"] + "/json")
        config = info["Config"]
        labels = config.get("Labels") or {}
        image = docker("/images/" + info["Image"] + "/json")
        digests = {ref.split("@")[-1] for ref in (image.get("RepoDigests") or [])}
        digests.add(info["Image"])
        if info["Name"] == "/codename-pg-" + read("/sys/class/dmi/id/product_uuid"):
            kind = "db"
        elif ("codename.example/uplink-resource" in labels and
              config["Entrypoint"] == ["/runtime-uplink/codename-runtime-uplink"]):
            # The product's BusyBox uplink carries the application's labels too.
            kind = "uplink"
        elif "codename.example/application" in labels:
            kind = "app"
        elif "traefik" in config["Image"]:
            kind = "traefik"
        else:
            kind = "unexpected"
        entry = {"kind": kind, "digests": sorted(digests), "pid": info["State"]["Pid"]}
        if kind == "app":
            entry.update({name: labels.get("codename.example/" + name)
                          for name in ("application", "revision", "digest", "organization",
                                       "environment", "installation", "target")})
            entry["hostname"] = config["Hostname"]
            entry["id"] = item["Id"]
            entry["pinned"] = "sha256:" + str(entry["digest"]) in digests
        if kind == "uplink":
            entry["app"] = labels["codename.example/uplink-container"]
        if kind == "db":
            entry["default"] = (config["Cmd"] == ["postgres", "-c", "log_min_error_statement=panic"] and
                                config["Entrypoint"] == ["docker-entrypoint.sh"] and
                                labels.get("io.codename.installation") == read("/sys/class/dmi/id/product_uuid"))
        containers[item["Id"]] = entry
    return containers


def snapshot(phase):
    host = {"phase": phase, "guest_time_ns": time.time_ns(), "guest_mono_ns": time.monotonic_ns(),
            "boot": read("/proc/sys/kernel/random/boot_id"), "uuid": read("/sys/class/dmi/id/product_uuid"),
            "kernel": os.uname().release, "vcpus": os.cpu_count()}
    mem = {k.rstrip(":"): int(v) for k, v, *_ in map(str.split, read("/proc/meminfo").splitlines())}
    stats = dict(map(str.split, read("/proc/vmstat").splitlines()))
    host.update(mem_total_kib=mem["MemTotal"], available_kib=mem["MemAvailable"],
                swap_kib=mem["SwapTotal"], oom_kill=int(stats["oom_kill"]))
    containers = {} if phase == "boot" else inventory()
    rss, count, flags, targets, system = Counter(), Counter(), set(), {}, set()
    for folder in Path("/proc").glob("[0-9]*"):
        if int(folder.name) == os.getpid():
            continue
        try:
            args = (folder / "cmdline").read_bytes().split(b"\0")
            if not args[0]:
                continue
            exe = os.readlink(folder / "exe")
            cgroup = read(folder / "cgroup")
            status = dict(line.split(":", 1) for line in read(folder / "status").splitlines())
            if "VmRSS" not in status:
                continue  # exited during enumeration
            kib = int(status["VmRSS"].split()[0])
            name = Path(exe).name
            container = next((c for cid, c in containers.items() if cid in cgroup), {})
            kind = container.get("kind")
            if name in ("bash", "dash") and re.search(
                    rb"e2e[-_]?29(?!-postgres)|harness|observer|dind|\.test\b", b" ".join(args), re.I):
                flags.add("resident harness")
            if name in ("codename-server", "codename-agent"):
                env = dict(entry.split(b"=", 1) for entry in (folder / "environ").read_bytes().split(b"\0")
                           if b"=" in entry)
                if kind or exe != "/usr/local/bin/" + name or any(
                        key in env for key in (b"GOGC", b"GOMEMLIMIT", b"GOMAXPROCS", b"CN_TEST_VM_BINARY_DIR")):
                    flags.add("nonproduction binary or override")
                if name == "codename-agent":
                    config = json.loads(env[b"CODENAME_AGENT_RUNTIME_CONFIG_JSON"])
                    group = config["role"]
                    if group not in ("edge", "workload") or config["runtime"] != "docker":
                        flags.add("unexpected agent")
                    if group == "workload" and os.path.realpath(config["dockerSocket"]) != "/run/docker.sock":
                        flags.add("nonlocal engine")
                    targets[group] = config["targetId"]
                else:
                    group = args[2].decode()
                    if (args[1] != b"--role" or group not in ("api", "worker", "gateway", "signer")
                            or f"codename-server@{group}.service" not in cgroup
                            or int(status["Uid"].split()[1]) != pwd.getpwnam("codename-" + group).pw_uid):
                        flags.add("role isolation")
            elif name == "postgres":
                if kind != "db":
                    flags.add("unexpected postgres")
                group = "postgres"
            elif name in ("dockerd", "containerd") or name.startswith("containerd-shim"):
                if kind:
                    flags.add("nested daemon")
                group = "dockerd" if name == "dockerd" else "containerd"
            elif kind:
                group = kind
            elif name in ("sudo", "sshd", "sshd-session", "bash", "dash", "docker-proxy", "runc", "docker",
                          "docker-init", "iptables", "xtables-nft-multi"):
                continue
            else:
                # Compare with a fresh OS snapshot. Do not send process arguments or environment to the host.
                if (name in ("registry", "git", "git-http-backend", "pebble", "dnsmasq", "coredns", "go",
                             "codename", "node") or name.endswith(".test") or
                        re.search(rb"(e2e[-_]?29|harness|observer|dind|\.test(?:\x00|$))", b"\0".join(args), re.I)):
                    flags.add("resident harness")
                system.add(hashlib.sha256(exe.encode()).hexdigest())
                continue
            rss[group] += kib
            count[group] += 1
        except (FileNotFoundError, ProcessLookupError):
            continue  # process exited during enumeration
    rss["cp"] = sum(rss[r] for r in ("api", "worker", "gateway", "signer"))
    rss["agents"] = rss["workload"] + rss["edge"]
    host.update(rss_kib=rss, pids=count, flags=sorted(flags), targets=targets,
                system=sorted(system), containers=list(containers.values()))
    return host


if __name__ == "__main__":
    print(json.dumps(snapshot(sys.argv[1])))
