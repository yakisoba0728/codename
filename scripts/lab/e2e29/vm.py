"""One disposable KVM process. There is deliberately no attach or PID-file mode."""

import json
import os
from pathlib import Path
import re
import socket
import subprocess
import time
import uuid


class Invalid(Exception):
    """Missing evidence, broken isolation, or the wrong measurement conditions."""


class Failed(Exception):
    """An observed product assertion failed in the lab."""


def require(condition, reason):
    if not condition:
        raise Invalid(reason)


def command(argv, *, timeout=30, **kwargs):
    return subprocess.run(argv, check=True, timeout=timeout, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, **kwargs).stdout


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def check_machine(kvm, memory, cpus, forwards, ssh_port, edge_port):
    require(kvm["enabled"] is True and kvm["present"] is True, "KVM disabled")
    require(memory["base-memory"] == 1024**3 and memory.get("plugged-memory", 0) == 0,
            "QEMU did not allocate exactly 1 GiB")
    require(len(cpus) == 2, "unexpected vCPU count")
    # QMP's HMP info usernet includes active connections as well as forwarding rules.
    rules = re.findall(r"TCP\[HOST_FORWARD\]\s+\d+\s+127\.0\.0\.1\s+(\d+)\s+10\.0\.2\.15\s+(\d+)\b",
                       forwards)
    require(len(rules) == 2 and set(rules) == {(str(ssh_port), "22"), (str(edge_port), "443")},
            "missing QEMU NIC forwarding rule")
    return {"kvm": True, "memory_mib": 1024, "vcpus": 2, "disk_gib": 24,
            "network": "QEMU user", "edge": f"127.0.0.1:{edge_port}->10.0.2.15:443"}


class Guest:
    def __init__(self, root):
        self.root = root
        self.id = str(uuid.uuid4())
        self.ssh_port, self.edge_port = free_port(), free_port()
        require(self.ssh_port != self.edge_port, "port collision")
        self.process = None
        self.management = None
        self.ssh = ["ssh", "-F", str(root / "ssh.conf")]

    def start(self, base):
        require(os.access("/dev/kvm", os.R_OK | os.W_OK), "no /dev/kvm access")
        info = json.loads(command(["qemu-img", "info", "--output=json", str(base)]))
        require(info["format"] == "qcow2" and "backing-filename" not in info,
                "a standalone qcow2 image is required")
        command(["qemu-img", "create", "-q", "-f", "qcow2", "-F", "qcow2", "-b", str(base),
                 "root.qcow2", "24G"], cwd=self.root)
        for key in ("client", "host"):
            command(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "e2e29", "-f", key],
                    cwd=self.root)
        public = (self.root / "host.pub").read_text().strip()
        (self.root / "known_hosts").write_text(f"[127.0.0.1]:{self.ssh_port} {public}\n")
        (self.root / "ssh.conf").write_text(f"""Host guest
    HostName 127.0.0.1
    Port {self.ssh_port}
    User ubuntu
    BatchMode yes
    IdentityFile "{self.root}/client"
    IdentitiesOnly yes
    IdentityAgent none
    HostKeyAlgorithms ssh-ed25519
    StrictHostKeyChecking yes
    UserKnownHostsFile "{self.root}/known_hosts"
    GlobalKnownHostsFile /dev/null
    ConnectTimeout 4
    ServerAliveInterval 5
    ServerAliveCountMax 2
""")
        data = {"hostname": "e2e29", "manage_etc_hosts": True, "ssh_pwauth": False,
                "ssh_authorized_keys": [(self.root / "client.pub").read_text().strip()],
                "ssh_keys": {"ed25519_private": (self.root / "host").read_text(),
                             "ed25519_public": public}}
        (self.root / "user-data").write_text("#cloud-config\n" + json.dumps(data) + "\n")
        (self.root / "meta-data").write_text("instance-id: " + self.id + "\n")
        command(["cloud-localds", "seed.img", "user-data", "meta-data"], cwd=self.root)
        net = (f"user,id=lab,hostfwd=tcp:127.0.0.1:{self.ssh_port}-10.0.2.15:22,"
               f"hostfwd=tcp:127.0.0.1:{self.edge_port}-10.0.2.15:443")
        argv = ["qemu-system-x86_64", "-machine", "q35,accel=kvm", "-cpu", "host", "-m", "1024M",
                "-smp", "2", "-no-reboot", "-uuid", self.id, "-display", "none", "-monitor", "none",
                "-serial", "file:serial.log", "-qmp", "unix:control,server=on,wait=off",
                "-drive", "file=root.qcow2,format=qcow2,if=virtio",
                "-drive", "file=seed.img,format=raw,media=cdrom,readonly=on",
                "-netdev", net, "-device", "virtio-net-pci,netdev=lab"]
        with (self.root / "qemu.log").open("wb") as log:
            self.process = subprocess.Popen(argv, cwd=self.root, stdin=subprocess.DEVNULL,
                                            stdout=log, stderr=log)
        deadline = time.monotonic() + 300
        while time.monotonic() < deadline:
            require(self.process.poll() is None, "QEMU exited before SSH")
            try:
                self.remote("true", timeout=7)
                break
            except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
                time.sleep(1)
        else:
            raise Invalid("SSH startup timeout")
        self.remote("cloud-init status --wait", timeout=120)
        return self.machine()

    def machine(self):
        require(self.process.poll() is None, "QEMU exited")
        with socket.socket(socket.AF_UNIX) as sock:
            sock.settimeout(5)
            sock.connect(str(self.root / "control"))
            with sock.makefile("rb") as stream:
                require("QMP" in json.loads(stream.readline()), "missing QMP greeting")

                def query(name, **args):
                    sock.sendall(json.dumps({"execute": name, "arguments": args}).encode() + b"\n")
                    while True:
                        message = json.loads(stream.readline())
                        if "event" not in message:
                            return message["return"]

                query("qmp_capabilities")
                return check_machine(query("query-kvm"), query("query-memory-size-summary"),
                                     query("query-cpus-fast"),
                                     query("human-monitor-command", **{"command-line": "info usernet"}),
                                     self.ssh_port, self.edge_port)

    def remote(self, script, **kwargs):
        return command([*self.ssh, "-T", "guest", script], **kwargs)

    def sample(self, phase):
        code = Path(__file__).with_name("sample.py").read_bytes()
        return json.loads(self.remote(f"sudo -n python3 -I - {phase}", input=code, timeout=12))

    def open_management(self):
        # The product fixes API origin to loopback. Only this management listener uses SSH.
        port = free_port()
        self.management = subprocess.Popen(
            [*self.ssh, "-N", "-o", "ExitOnForwardFailure=yes", "-L", f"127.0.0.1:{port}:127.0.0.1:7400",
             "guest"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for _ in range(100):
            require(self.management.poll() is None, "management SSH exited")
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=1):
                    return port
            except OSError:
                time.sleep(0.1)
        raise Invalid("management SSH timeout")

    def close(self):
        # Only terminate children spawned by this object, even on a partial boot.
        for proc in (self.management, self.process):
            if proc is not None and proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait(timeout=5)
