#!/usr/bin/python3 -I
"""Install a signed Codename candidate on one Ubuntu host. No package imports."""

import argparse
import fcntl
import grp
import hashlib
import http.client
import ipaddress
import json
import os
import platform
import pwd
import re
import secrets
import shutil
import socket
import stat
import subprocess
import sys
import tempfile
import time
import uuid
from pathlib import Path
from urllib.parse import parse_qsl, unquote, urlsplit


# Trust anchors live in this independently distributed installer, never in the
# candidate. Update these with tools/{versions,runner-tool-releases}.lock.
COSIGN_SHA = "318a99ade4156a0c4113aa983b46c0a0830fa7896a096c63121ee47b610a94c6"
IDENTITY = "https://github.com/codename-dev/codename/.github/workflows/release.yml@refs/heads/main"
ISSUER = "https://token.actions.githubusercontent.com"
POSTGRES = "docker.io/library/postgres:18.7"
PG_DIGEST = "sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328"
IMAGE = POSTGRES + "@" + PG_DIGEST
BINARIES = ("codename-server", "codename", "codename-agent", "goose")
TARGETS = {
    "codename-server": Path("/usr/local/bin/codename-server"),
    "codename": Path("/usr/local/bin/codename"),
    "goose": Path("/usr/local/libexec/codename/goose"),
}
STATE = Path("/var/lib/codename-install")
CONFIG = Path("/etc/codename")
LOCK = Path("/run/codename-candidate.lock")
DOCKER = Path("/usr/bin/docker")
MIB = 1024 * 1024
RESUME = {
    "configured": "Retry database preparation with the existing configuration and credentials.",
    "database": "Continue initial setup without repeating database preparation.",
    "setup": "Resume service startup and readiness checks. Keep the existing setup token.",
    "running": "Check the installed configuration and readiness. Stopped services will not be restarted.",
    "stopped": "Re-enable and start the four services. Keep the existing database, keys and accounts.",
}


class Failure(Exception):
    """Only fixed messages and validated public identifiers reach the console."""


def check(ok, message):
    if not ok:
        raise Failure(message)


class Parser(argparse.ArgumentParser):
    def error(self, message):
        # argparse normally quotes an unknown argument, possibly a credential.
        self.exit(2, "Invalid options. Use --help. Supply credentials by file only.\n")


def absolute(value):
    path = Path(value)
    if (not path.is_absolute() or path.anchor != "/" or path == Path("/")
            or ".." in path.parts or str(path) != value or not value.isprintable() or len(value.encode()) > 4096):
        raise ValueError
    return path


def valid_id(value):
    if not isinstance(value, str):
        return False
    try:
        installation = uuid.UUID(value)
    except ValueError:
        return False
    return installation.int != 0 and str(installation) == value


def parse_args(argv):
    parser = Parser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--bundle", required=True, type=absolute, help="absolute path to the candidate directory")
    parser.add_argument("--source", required=True, help="independently expected 40-character commit SHA")
    parser.add_argument("--cosign", type=absolute, default=Path("/usr/local/bin/cosign"))
    trust = parser.add_mutually_exclusive_group(required=True)
    trust.add_argument("--local-key", type=absolute, help="independently trusted public key for local tests only")
    trust.add_argument("--version", help="expected official v0.1.X-rc.N, verified with the release workflow identity")
    database = parser.add_mutually_exclusive_group(required=True)
    database.add_argument("--bundled", action="store_true", help="start dedicated PostgreSQL 18.7 using local Docker")
    database.add_argument("--database-admin-dsn-file", type=absolute, help="root-owned 0400 URL file for external PostgreSQL 18")
    parser.add_argument("--postgres-port", type=int, help="loopback TCP port for --bundled (default 15432)")
    parser.add_argument("--installation", help="nonzero lowercase UUID, generated on first apply if omitted")
    parser.add_argument("--isolation", choices=["standard", "evaluation"], default="standard")
    parser.add_argument("--gateway-ip", default="127.0.0.1")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--dry-run", action="store_true", help="verify inputs and show the plan without applying it (default)")
    mode.add_argument("--apply", action="store_true", help="apply after showing the plan and asking for confirmation")
    parser.add_argument("--yes", action="store_true", help="confirm --apply without a terminal")
    args = parser.parse_args(argv)
    try:
        if args.installation is not None and not valid_id(args.installation):
            raise ValueError
        address = ipaddress.IPv4Address(args.gateway_ip)
        if not any(address in ipaddress.ip_network(net) for net in ("127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")):
            raise ValueError
    except ValueError:
        parser.error("invalid installation or gateway")
    if (not re.fullmatch("[0-9a-f]{40}", args.source)
            or (args.version is not None and not re.fullmatch(r"v0\.1\.(0|[1-9][0-9]*)-rc\.(0|[1-9][0-9]*)", args.version))
            or (args.yes and not args.apply)
            or (args.postgres_port is not None and (not args.bundled or not 1024 <= args.postgres_port <= 65535))):
        parser.error("invalid candidate or installation mode")
    if args.bundled:
        args.postgres_port = args.postgres_port or 15432
        args.database_admin_dsn_file = STATE / "admin.dsn"
    elif any(args.database_admin_dsn_file.is_relative_to(base) for base in (CONFIG, STATE, args.bundle)):
        parser.error("keep administrator credentials outside the installation")
    if args.local_key:
        args.version = "local-" + args.source
    return args


def run(command, failure, *, timeout=60, allow_failure=False, hints=()):
    # Never forward subprocess diagnostics, a database URL, or ambient PG*,
    # COSIGN_*, Docker context or application credentials to another command.
    try:
        result = subprocess.run(command, cwd="/", stdin=subprocess.DEVNULL,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE if hints else subprocess.DEVNULL,
                                env={"PATH": "/usr/bin:/usr/sbin", "HOME": "/root", "LC_ALL": "C",
                                     "GOMAXPROCS": "3"}, timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise Failure(failure) from None
    if allow_failure and result.returncode:
        return None
    if result.returncode:
        for marker, hint in hints:
            if marker in result.stderr:
                raise Failure(hint)
        raise Failure(failure)
    return result.stdout.decode().strip()


def exists(path):
    # Path.exists follows symlinks and mistakes dangling links for free names.
    try:
        path.lstat()
    except FileNotFoundError:
        return False
    return True


def trusted(path, *, directory=False, mode=None):
    info = path.lstat()
    kind = stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode) and info.st_nlink == 1
    check(kind and info.st_uid == os.geteuid() and not info.st_mode & 0o7022
          and (mode is None or stat.S_IMODE(info.st_mode) == mode),
          "Expected a root-owned, protected path without symlinks, hard links or special bits.")
    return info


def parents(path):
    for parent in reversed(path.parents):
        if not exists(parent):
            break
        trusted(parent, directory=True)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def inventory(bundle):
    parents(bundle)
    files = {}

    def walk(directory):
        trusted(directory, directory=True)
        entries = list(directory.iterdir())
        check(entries, "Empty candidate directory.")
        for path in entries:
            check(path.name.isprintable() and "\\" not in path.name, "Unsupported candidate path.")
            if stat.S_ISDIR(path.lstat().st_mode):
                walk(path)
            else:
                trusted(path)
                files[str(path.relative_to(bundle))] = path

    walk(bundle)
    return files


def verify(args):
    bundle = args.bundle
    check(exists(bundle), "Check the candidate directory path.")
    for path in (Path(os.path.abspath(__file__)), args.cosign, args.local_key):
        if path is None:
            continue
        check(not path.is_relative_to(bundle), "Use an independent installer, cosign executable and public key.")
        check(exists(path), "Check the trusted installer, pinned cosign and independent public key paths.")
        parents(path)
        trusted(path)
    check(digest(args.cosign) == COSIGN_SHA, "Check the pinned Linux amd64 cosign v3.1.6 executable.")
    if args.local_key:
        flags = ["--key", args.local_key, "--insecure-ignore-tlog", "--offline"]
    else:
        flags = ["--certificate-identity", IDENTITY, "--certificate-oidc-issuer", ISSUER]

    files = inventory(bundle)

    def signed(name):
        signature = name + ".sigstore.json"
        check(name in files and signature in files, f"Missing signed artifact or bundle for {name}.")
        run([args.cosign, "verify-blob", *flags, "--bundle", files[signature], files[name]],
            f"Signature verification failed for {name}. Check the trust input and system clock.")

    signed("SHA256SUMS")
    hashes = {name: digest(files[name]) for name in sorted(files, key=os.fsencode)
              if name not in ("SHA256SUMS", "SHA256SUMS.sigstore.json")}
    manifest = "".join(f"{value}  {name}\n" for name, value in hashes.items()).encode()
    check(files["SHA256SUMS"].read_bytes() == manifest, "Candidate contents differ from the signed manifest.")
    for path in ("deploy/roles/codename.conf", "docs/control-plane-install.md", "docs/first-admin.md", "docs/node-install.md"):
        check(path in hashes and files[path].stat().st_size, f"Missing candidate file {path}.")
    for key, expected in (("SOURCE_COMMIT", args.source), ("RELEASE", "v0.1"),
                          ("CHANNEL", "local" if args.local_key else "rc"), ("VERSION", args.version)):
        check(key in files and files[key].read_bytes() == (expected + "\n").encode(), f"Unexpected candidate {key}.")

    check("versions.lock" in hashes and hashes["versions.lock"] == hashes.get("tools/versions.lock"),
          "Inconsistent candidate tool locks.")
    locks = files["versions.lock"].read_text().splitlines()
    for prefix, value in (("tool|goose|", "github.com/pressly/goose/v3/cmd/goose|v3.30.2"),
                          ("tool|cosign|", "github.com/sigstore/cosign/v3/cmd/cosign|v3.1.6"),
                          ("reference|postgres|", "18.7"), ("image|postgres|", POSTGRES + "|" + PG_DIGEST)):
        check([line for line in locks if line.startswith(prefix)] == [prefix + value],
              "Candidate dependencies differ from the installer pins.")
    check("BOM.tsv" in files, "Missing candidate BOM.")
    bom = [row.split("\t") for row in files["BOM.tsv"].read_text().splitlines()]
    verified = {}
    for name in BINARIES:
        path = "linux-amd64/" + name
        signed(path)
        sbom = f"sbom/{name}.spdx.json"
        check(os.access(files[path], os.X_OK) and sbom in files and files[sbom].stat().st_size > 0,
              f"Check executable permissions and SBOM for {name}.")
        rows = [row for row in bom if row[:2] == ["linux/amd64", name]]
        check(rows == [["linux/amd64", name, "sha256:" + hashes[path]]], f"BOM mismatch for {name}.")
        verified[name] = hashes[path]

    # No candidate executable has run before this point.
    for name in BINARIES:
        error = f"Unexpected executable version for {name}."
        version = run([files["linux-amd64/" + name], "-version" if name == "goose" else "version"], error)
        if name == "goose":
            check(version == "goose version: v3.30.2", error)
        elif name == "codename":
            check(version.startswith("codename " + args.version + " (") and version.endswith(", linux/amd64)"), error)
        else:
            check(version == name + " " + args.version, error)
    return verified


def private(path):
    info = trusted(path, mode=0o400)
    check(0 < info.st_size <= 65536, "Check the private installation file size.")
    return path.read_bytes()


def installation_record(path):
    # Keep malformed records distinct from an absent installation. Never
    # include parser details, private values or arbitrary field names in errors.
    problem = f"Restore the original {path.name} installation record before retrying."

    def unique(pairs):
        record = dict(pairs)
        check(len(record) == len(pairs), problem)
        return record

    try:
        record = json.loads(private(path), object_pairs_hook=unique)
    except (FileNotFoundError, ValueError, RecursionError):
        raise Failure(problem) from None
    check(isinstance(record, dict) and record, problem)
    return record


def sync_directory(directory):
    fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def publish(path, *, data=None, source=None, sha=None):
    # Publish an anonymous inode with linkat. A crash cannot leave a second
    # link to credentials or an executable, and an occupied name always wins.
    directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        fd = os.open(".", os.O_TMPFILE | os.O_RDWR, 0o600, dir_fd=directory)
        with os.fdopen(fd, "w+b") as staged:
            if source is None:
                staged.write(data)
            else:
                with source.open("rb") as stream:
                    shutil.copyfileobj(stream, staged)
                staged.seek(0)
                check(hashlib.file_digest(staged, "sha256").hexdigest() == sha, "Binary changed after verification.")
            staged.flush()
            os.fchmod(fd, 0o400 if source is None else 0o755)
            os.fsync(fd)
            os.link(f"/proc/self/fd/{fd}", path.name, dst_dir_fd=directory, follow_symlinks=True)
        os.fsync(directory)
    finally:
        os.close(directory)


def select(args):
    parents(STATE)
    previous = None
    if exists(STATE):
        trusted(STATE, directory=True, mode=0o700)
        previous = installation_record(STATE / "selection.json")
        check(isinstance(previous.get("options"), dict) and valid_id(previous["options"].get("ID"))
              and isinstance(previous.get("owner"), str) and re.fullmatch("[a-f0-9]{32}", previous["owner"]),
              "Restore the original selection.json installation record before retrying.")
    if not args.installation:
        args.installation = previous["options"]["ID"] if previous else str(uuid.uuid4())
    options = {"ID": args.installation, "Isolation": args.isolation, "GatewayIP": args.gateway_ip,
               "AdminFile": str(args.database_admin_dsn_file), "Goose": str(TARGETS["goose"])}
    selection = {"options": options, "manifest": digest(args.bundle / "SHA256SUMS"),
                 "trust": digest(args.local_key) if args.local_key else IDENTITY,
                 "port": args.postgres_port, "version": args.version,
                 "owner": previous["owner"] if previous else secrets.token_hex(16)}
    check(previous is None or selection == previous, "Resume with the original signed package and installation options.")
    phase = ""
    if exists(CONFIG):
        check(previous, "Existing /etc/codename has no candidate installation record. Refusing takeover.")
        trusted(CONFIG, directory=True, mode=0o755)
        record = installation_record(CONFIG / "control-plane-install.json")
        check(record.get("Options") == options, "Control-plane installation options differ.")
        phase = record.get("Phase")
        check(phase != "stopping", "Service removal was interrupted. Finish codename-server uninstall control-plane "
              f"apply --installation {args.installation} before restarting this installation.")
        check(isinstance(phase, str) and phase in RESUME, "Check the control-plane installation phase.")
    if previous and exists(STATE / "applied"):
        check(phase in ("running", "stopped") and private(STATE / "applied") == b"ok\n",
              "Restore the original control-plane configuration before retrying.")
    return selection, phase


def admin_url(password, port):
    return b"postgresql://postgres:" + password + f"@127.0.0.1:{port}/codename?sslmode=disable\n".encode()


def prepare_state(selection):
    if exists(STATE):
        check(installation_record(STATE / "selection.json") == selection, "Installation changed. Review the new plan.")
        return
    # The immutable intent, ownership marker and both private files become
    # visible together, before the first Docker or service change.
    with tempfile.TemporaryDirectory(dir=STATE.parent, prefix=".codename-install-") as tmp:
        stage = Path(tmp)
        if selection["port"]:
            password = secrets.token_hex(32).encode()
            publish(stage / "postgres.password", data=password)
            publish(stage / "admin.dsn", data=admin_url(password, selection["port"]))
            # PostgreSQL 18 runs initdb as postgres in 18/docker. It must
            # traverse the bind root. The host parent remains root-only 0700.
            data = stage / "data"
            data.mkdir(mode=0o700)
            data.chmod(0o711)
            publish(data / ".owner", data=selection["owner"].encode())
        publish(stage / "selection.json", data=json.dumps(selection, sort_keys=True).encode())
        check(not exists(STATE), "Installation appeared during staging. Review the new plan.")
        stage.rename(STATE)
        sync_directory(STATE.parent)


def check_destination(name, expected, required=False):
    path = TARGETS[name]
    parents(path)
    if exists(path):
        trusted(path, mode=0o755)
        check(digest(path) == expected, f"Conflicting {path}. Existing binaries are never replaced.")
        return True
    check(not required, f"Restore the original {path} before retrying.")
    return False


def install_binaries(args, verified):
    for name, path in TARGETS.items():
        if check_destination(name, verified[name]):
            continue
        for parent in reversed(path.parents):
            if not exists(parent):
                parent.mkdir(mode=0o755)
                parent.chmod(0o755)
        parents(path)
        publish(path, source=args.bundle / "linux-amd64" / name, sha=verified[name])


def check_space(directory, extra=0):
    capacity = os.statvfs(directory)
    check(capacity.f_bavail * capacity.f_frsize >= 64 * MIB + extra and capacity.f_favail >= 512
          and not capacity.f_flag & os.ST_RDONLY, f"Check writable space and free inodes on {directory}.")


def port_available(address, port):
    with socket.socket() as listener:
        try:
            listener.bind((address, port))
        except OSError:
            raise Failure(f"Check interface and TCP port ownership for {address}:{port}.") from None


def resolve(host):
    try:
        check(socket.getaddrinfo(host, None, type=socket.SOCK_STREAM), "DNS returned no addresses.")
    except (OSError, UnicodeError):
        raise Failure("Check local DNS and the selected database or image registry hostname.") from None


def external_host(path):
    parents(path)
    check(exists(path), "Provide the original root-owned 0400 administrator URL file.")
    raw = private(path)
    check(len(raw) <= 8192, "Check the external administrator URL file.")
    try:
        value = raw.decode().strip()
        check(value.isprintable() and not re.search(r"%(?![a-fA-F0-9]{2})", value),
              "Check the external PostgreSQL administrator URL encoding.")
        url = urlsplit(value)
        database = unquote(url.path[1:], errors="strict")
        check(url.scheme in ("postgres", "postgresql") and url.username and url.hostname and database
              and "/" not in database and not url.fragment and not any(c in url.hostname for c in ",%")
              and (url.port is None or url.port > 0), "Expected a single-host PostgreSQL URL with user and database.")
        # Match the server's installation URL policy before contacting DNS
        # or publishing any state. Database access still belongs to preflight.
        pairs = parse_qsl(url.query, keep_blank_values=True, errors="strict")
        options = dict(pairs)
        check(";" not in url.query and len(pairs) == len(options)
              and options.keys() <= {"sslmode", "sslrootcert", "connect_timeout"},
              "Use only sslmode, sslrootcert and connect_timeout once each in the administrator URL.")
        try:
            address = ipaddress.ip_address(url.hostname)
            loopback = (getattr(address, "ipv4_mapped", None) or address).is_loopback
        except ValueError:
            loopback = False
        check(options.get("sslmode") == "verify-full" or (options.get("sslmode") == "disable" and loopback),
              "Use sslmode=verify-full or sslmode=disable for a literal loopback address.")
        if "sslrootcert" in options:
            try:
                ca = absolute(options["sslrootcert"])
            except ValueError:
                raise Failure("Use an absolute sslrootcert file path readable by all service accounts.") from None
            check(not any(ca.is_relative_to(base) for base in ("/root", "/home", "/run/user", "/tmp", "/var/tmp")),
                  "Service isolation hides this sslrootcert path. Use a shared CA file under /etc.")
        resolve(url.hostname)
    except ValueError:
        raise Failure("Check the external PostgreSQL administrator URL.") from None


def check_platform():
    release = platform.freedesktop_os_release()
    check(platform.machine() == "x86_64" and release.get("ID") == "ubuntu" and release.get("VERSION_ID") == "24.04"
          and Path("/run/systemd/system").is_dir(), "Boot Ubuntu 24.04 amd64 with systemd.")


def check_host(args, verified, phase):
    for name in ("systemctl", "systemd-sysusers", "systemd-tmpfiles", "ss", "df"):
        path = Path("/usr/bin") / name
        parents(path)
        check(trusted(path).st_mode & 0o111, f"Install the required {path}.")
    minimum = 900 if args.isolation == "evaluation" else 1800
    memory = re.search(r"^MemTotal:\s+([0-9]+) kB$", Path("/proc/meminfo").read_text(), re.MULTILINE)
    check(memory and int(memory[1]) >= minimum * 1024, f"At least {minimum} MiB MemTotal is required.")
    for directory in ("/etc", "/run", "/tmp", "/var/lib"):
        check_space(directory)
    needed = {}
    for name, target in TARGETS.items():
        if not check_destination(name, verified[name], required=bool(phase)):
            parent = next(path for path in target.parents if exists(path))
            device = parent.stat().st_dev
            needed[device] = needed.get(device, 0) + (args.bundle / "linux-amd64" / name).stat().st_size
            check_space(parent, needed[device])
    if phase in ("", "configured", "database"):
        check(not exists(Path("/run/codename")), "Resolve the existing /run/codename installation first.")
        for address, port in (("127.0.0.1", 7400), (args.gateway_ip, 7443), (args.gateway_ip, 7444)):
            port_available(address, port)
    if not exists(STATE):
        for name in ("sysusers.d/codename.conf", "tmpfiles.d/codename.conf", "systemd/system/codename-server@.service"):
            check(not exists(Path("/etc") / name), "Existing Codename service files. Refusing takeover.")
        for base in ("/etc/systemd/system", "/etc/systemd/system/multi-user.target.wants"):
            check(not list(Path(base).glob("codename-server@*")), "Check existing service instances and boot links.")
        units = [f"codename-server@{role}.service" for role in ("api", "gateway", "worker", "signer")]
        states = run(["/usr/bin/systemctl", "show", "--property=LoadState", "--value", *units],
                     "Check the local systemd manager.")
        check(states.split() == ["not-found"] * len(units), "Existing systemd units. Refusing takeover.")
        for line in (args.bundle / "deploy/roles/codename.conf").read_text().splitlines():
            fields = line.split()
            if fields and fields[0] in ("u", "g"):
                for lookup in (grp.getgrnam, pwd.getpwnam) if fields[0] == "u" else (grp.getgrnam,):
                    try:
                        lookup(fields[1])
                    except KeyError:
                        continue
                    raise Failure("Existing Codename user or group. Use a dedicated host.")
    if not args.bundled and phase in ("", "configured"):
        external_host(args.database_admin_dsn_file)


def docker(*args, timeout=30, optional=False):
    return run([DOCKER, "--host=unix:///run/docker.sock", "--config", STATE / "docker", *args],
               f"Local Docker {args[0]} {args[1]} failed. Check the engine and retry with the same options.",
               timeout=timeout, allow_failure=optional)


def check_registry():
    resolve("registry-1.docker.io")
    resolve("auth.docker.io")
    conn = http.client.HTTPSConnection("registry-1.docker.io", timeout=10)
    try:
        conn.request("HEAD", "/v2/")
        check(conn.getresponse().status in (200, 401), "Check Docker Hub availability.")
    except (OSError, http.client.HTTPException):
        raise Failure("Check DNS, HTTPS and Docker Hub access or preload the pinned PostgreSQL image.") from None
    finally:
        conn.close()


class Postgres:
    """Manage only this installation's private bridge, container and data bind."""

    def __init__(self, selection):
        self.name = "codename-pg-" + selection["options"]["ID"]
        self.port = selection["port"]
        self.owner = selection["owner"]
        self.labels = {"io.codename.installation": selection["options"]["ID"],
                       "io.codename.install-owner": self.owner}
        self.label_args = [item for key, value in self.labels.items() for item in ("--label", key + "=" + value)]
        self.binding = {"5432/tcp": [{"HostIp": "127.0.0.1", "HostPort": str(self.port)}]}
        self.mounts = {"/var/lib/postgresql": (str(STATE / "data"), True),
                       "/run/secrets/postgres-password": (str(STATE / "postgres.password"), False)}
        self.environment = ("POSTGRES_DB=codename", "POSTGRES_USER=postgres",
                            "POSTGRES_PASSWORD_FILE=/run/secrets/postgres-password")
        self.command = ["postgres", "-c", "log_min_error_statement=panic"]
        self.image_ref = IMAGE

    def image_id(self):
        self.image_ref = IMAGE
        image = docker("image", "inspect", IMAGE, "--format", "{{.Os}}/{{.Architecture}} {{.Id}}", optional=True)
        if image is None:
            # A Docker containerd archive loaded offline can have no repository
            # name. Only an exact index ID is equivalent to the release pin.
            image = docker("image", "inspect", PG_DIGEST, "--format", "{{.Os}}/{{.Architecture}} {{.Id}}",
                           optional=True)
            if image is None:
                return None
            check(image == "linux/amd64 " + PG_DIGEST, "Loaded PostgreSQL image differs from the release pin.")
            self.image_ref = PG_DIGEST
        check(re.fullmatch("linux/amd64 sha256:[a-f0-9]{64}", image), "Expected the pinned Linux amd64 PostgreSQL image.")
        return image.split()[1]

    def resource(self, kind):
        # A failed inspect is not proof of absence. Only a successful, empty
        # listing lets us create a name. Save full IDs before starting anything.
        options = ["--all"] if kind == "container" else []
        field = "{{.Names}}" if kind == "container" else "{{.Name}}"
        listing = docker(kind, "ls", *options, "--filter", "name=" + self.name, "--format", field)
        record = STATE / (kind + ".id")
        saved = private(record).decode() if exists(record) else None
        if self.name not in listing.splitlines():
            check(saved is None, f"Missing recorded Docker {kind}. Restore the original resource.")
            return None
        error = f"Conflicting Docker {kind}. No existing resource will be changed."
        check(exists(STATE), error)
        info = json.loads(docker(kind, "inspect", self.name))[0]
        labels = info["Config"]["Labels"] if kind == "container" else info["Labels"]
        check(labels == self.labels and re.fullmatch("[0-9a-f]{64}", info["Id"])
              and (saved is None or saved == info["Id"]), error)
        if kind == "network":
            check(info["Driver"] == "bridge" and not info["Internal"], error)
        else:
            config, host = info["Config"], info["HostConfig"]
            mounts = {m["Destination"]: (m["Source"], m["RW"]) for m in info["Mounts"] if m["Type"] == "bind"}
            settings = [entry for entry in config["Env"] if entry.startswith("POSTGRES_")]
            check(config["Image"] in (IMAGE, PG_DIGEST) and host["PortBindings"] == self.binding
                  and config["Entrypoint"] == ["docker-entrypoint.sh"] and config["Cmd"] == self.command
                  and sorted(settings) == sorted(self.environment)
                  and host["RestartPolicy"]["Name"] == "unless-stopped"
                  and host["NetworkMode"] == self.name and len(info["Mounts"]) == len(self.mounts)
                  and mounts == self.mounts and not host["Privileged"]
                  and (saved is not None or info["State"]["Status"] == "created"), error)
            if info["State"]["Status"] == "running":
                network = info["NetworkSettings"]
                check(network["Ports"] == self.binding and set(network["Networks"]) == {self.name}
                      and network["Networks"][self.name]["NetworkID"] == private(STATE / "network.id").decode(),
                      "Restore the original private network and loopback binding for the database container.")
        return info

    def inspect(self, phase):
        parents(DOCKER)
        check(exists(DOCKER) and trusted(DOCKER).st_mode & 0o111, "Install Docker Engine and its CLI for --bundled.")
        check(exists(Path("/run/docker.sock")), "Start the local Docker Engine for --bundled.")
        sock = Path("/run/docker.sock").lstat()
        check(stat.S_ISSOCK(sock.st_mode) and sock.st_uid == 0, "Use the local root-owned Docker socket.")
        check(docker("version", "--format", "{{.Server.Os}}/{{.Server.Arch}}") == "linux/amd64",
              "Use a local Linux amd64 Docker Engine.")
        network = self.resource("network")
        container = self.resource("container")
        if network:
            allowed = {container["Id"]} if container else set()
            check(set(network["Containers"] or {}) <= allowed, "Another container is using the database network.")
        if container:
            check(network and exists(STATE / "network.id"), "Missing original database network.")
            check(container["State"]["Status"] == "running" or
                  (not phase and container["State"]["Status"] in ("created", "restarting")),
                  "Check the original database container. Stopped databases are not restarted automatically.")
        if not container or container["State"]["Status"] == "created":
            check(not phase and self.port not in (7400, 7443, 7444), "Missing database or conflicting PostgreSQL port.")
            port_available("127.0.0.1", self.port)
        if exists(STATE):
            password = private(STATE / "postgres.password")
            check(re.fullmatch(b"[a-f0-9]{64}", password), "Restore the original database password file.")
            if phase in ("", "configured") or exists(STATE / "admin.dsn"):
                check(private(STATE / "admin.dsn") == admin_url(password, self.port),
                      "Restore the original bundled administrator URL.")
            data = STATE / "data"
            trusted(data, directory=True, mode=0o711)
            check(private(data / ".owner").decode() == self.owner, "Restore the original database directory.")
            check((container and container["State"]["Status"] != "created") or list(data.iterdir()) == [data / ".owner"],
                  "Check the original database directory. Refusing to adopt existing data.")
        check_space(STATE.parent, 512 * MIB)
        image = self.image_id()
        if not image:
            check(not container, "Restore the original pinned PostgreSQL image.")
            check_space(absolute(docker("info", "--format", "{{.DockerRootDir}}")), 1024 * MIB)
            check_registry()
        elif container:
            check(image == container["Image"], "PostgreSQL container image differs from the release pin.")
        return network, container, image

    def ensure(self, phase):
        network, container, image = self.inspect(phase)
        if not image:
            docker("image", "pull", "--platform=linux/amd64", IMAGE, timeout=600)
            image = self.image_id()
            check(image, "Check the pinned PostgreSQL image after pulling.")
        if not network:
            docker("network", "create", "--driver", "bridge", *self.label_args, self.name)
            network = self.resource("network")
        if not exists(STATE / "network.id"):
            publish(STATE / "network.id", data=network["Id"].encode())
        if not container:
            mounts = []
            for target, (source, writable) in self.mounts.items():
                mounts.extend(["--mount", f"type=bind,src={source},dst={target}" + ("" if writable else ",readonly")])
            environment = [item for entry in self.environment for item in ("--env", entry)]
            docker("container", "create", "--pull=never", "--name", self.name, *self.label_args,
                   "--network", self.name, "--restart", "unless-stopped",
                   "--publish", f"127.0.0.1:{self.port}:5432", *mounts, *environment, self.image_ref, *self.command)
            container = self.resource("container")
        check(container and container["Image"] == image, "Check the newly created PostgreSQL container.")
        cid = container["Id"]
        if not exists(STATE / "container.id"):
            publish(STATE / "container.id", data=cid.encode())
        if container["State"]["Status"] == "created":
            docker("container", "start", cid)
        # The image's temporary init server listens only on a Unix socket.
        # Wait for the final TCP server before asking the CP to authenticate.
        deadline = time.monotonic() + 90
        while docker("container", "exec", cid, "pg_isready", "-h", "127.0.0.1", "-U", "postgres",
                     "-d", "codename", "-q", optional=True) is None:
            check(time.monotonic() < deadline, "Database did not become ready. Check the dedicated container.")
            time.sleep(1)
        version = docker("container", "exec", cid, "psql", "-XAtw", "-U", "postgres", "-d", "codename",
                         "-c", "SHOW server_version_num")
        check(version == "180007", "Bundled PostgreSQL must be 18.7.")
        self.resource("container")


def control_plane(args, action):
    server = args.bundle / "linux-amd64/codename-server" if action == "plan" else TARGETS["codename-server"]
    # Only translate known failure classes. Driver and subprocess error text
    # can contain connection details and must never be copied to the console.
    hints = (
        (b"empty dedicated database", "Select an empty dedicated database or restore the original login inventory."),
        (b"existing Codename roles", "Use a fresh PostgreSQL cluster or resume with the original installation."),
        (b"writable PostgreSQL 18", "Check PostgreSQL 18 and connect to the writable primary."),
        (b"database connection failed", "Check PostgreSQL reachability, TLS trust and the administrator file."),
        (b"database target changed", "Restore the original database target before retrying."),
        (b"synchronize the host", "Synchronize the host and database clocks to within one minute."),
        (b"BYPASSRLS", "Check backup role provisioning privileges with the database administrator."),
        (b"original service accounts", "Restore the original service accounts and UIDs before retrying."),
        (b"original db/initial", "Restore the original /etc/codename/db/initial credentials before retrying."),
        (b"initial certificates or signing key expired", "Renew expired certificates or signing keys before retrying."),
        (b"cannot bind", "Check management port 7400 and gateway ports 7443 and 7444 on the selected addresses."),
        (b"not ready:", "Check systemctl status and journalctl for the signer, worker, gateway and API units."),
        (b"systemctl", "Check the four codename-server@ units and their systemd overrides before retrying."),
    )
    return run([server, "install", "control-plane", action, "--installation", args.installation,
                "--isolation", args.isolation, "--gateway-ip", args.gateway_ip,
                "--database-admin-dsn-file", args.database_admin_dsn_file, "--goose", TARGETS["goose"]],
               f"Control-plane {action} failed. Check the host, dedicated PostgreSQL 18 database, service "
               "configuration and original credentials. Retry with the same options.", timeout=900, hints=hints)


def confirm(args):
    if not args.yes:
        check(sys.stdin.isatty(), "Interactive confirmation requires a terminal. Use --apply --yes for automation.")
        check(input("Type install to apply this plan: ") == "install", "Plan declined. No changes applied.")


def install(args):
    verified = verify(args)
    had_state = exists(STATE)
    generated_id = not had_state and not args.installation
    selection, phase = select(args)
    database = Postgres(selection) if args.bundled else None
    print(f"Verified {args.version} from {args.source} ({'local test key' if args.local_key else 'release workflow'}).")
    plan = control_plane(args, "plan")
    if phase:
        print(f"Installation {args.installation} at phase {phase}. {RESUME[phase]}")
        print("Keep verified server, CLI and goose at", *(str(path) for path in TARGETS.values()))
    else:
        if had_state:
            print(f"Resume installation {args.installation} using the saved selection.")
        print(plan)
        print("Install missing binaries and keep matching files at", *(str(path) for path in TARGETS.values()))
    if args.isolation == "evaluation":
        print("Warning: evaluation is for one trusted team. At 1 GiB use prebuilt images only.")
    check_host(args, verified, phase)
    if database:
        network, container, image = database.inspect(phase)
        print("Use cached" if image else "Pull", IMAGE)
        print("Reuse" if network else "Create", "dedicated Docker network", database.name)
        action = "Create and start" if not container else "Start" if container["State"]["Status"] == "created" else "Reuse"
        print(f"{action} container {database.name}, 127.0.0.1:{database.port}, {STATE}/data.")
    else:
        print("Use external PostgreSQL 18. Docker will not be accessed.")
    if not args.apply:
        print("Plan only. No installation changes made. Server preflight and readiness checks run with --apply.")
        if generated_id:
            print(f"To keep this plan's UUID, pass --installation {args.installation} on first apply.")
        return
    confirm(args)
    flags = os.O_RDONLY | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK
    with os.fdopen(os.open(LOCK, flags, 0o600), "rb") as handle:
        trusted(LOCK, mode=0o600)
        try:
            fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise Failure("Another candidate installation is in progress.") from None
        check(exists(STATE) == had_state, "Installation changed. Review the new plan.")
        if had_state:
            check(select(args) == (selection, phase), "Installation changed. Review the new plan.")
        else:
            check(not phase and not exists(CONFIG), "Installation appeared. Review the new plan.")
        check_host(args, verified, phase)
        prepare_state(selection)
        install_binaries(args, verified)
        if database:
            print("Preparing the dedicated PostgreSQL container.", flush=True)
            database.ensure(phase)
        print("Running control-plane preflight.", flush=True)
        control_plane(args, "preflight")
        print("Applying the control-plane plan.", flush=True)
        control_plane(args, "apply")
        check(select(args) == (selection, "running"),
              "Control-plane startup was not recorded. Check the installation and retry with the same options.")
        if not exists(STATE / "applied"):
            publish(STATE / "applied", data=b"ok\n")
    print(f"Control plane ready for {args.installation} at https://127.0.0.1:7400")
    print("Management CA: /etc/codename/management-ca.pem")
    if exists(CONFIG / "setup-token"):
        print("Continue with docs/first-admin.md using /etc/codename/setup-token.")
    if exists(CONFIG / "recovery-master.age"):
        print("Keep /etc/codename/recovery-master.age safe offline.")


def main(argv):
    args = parse_args(argv)
    os.umask(0o077)
    try:
        check(os.getuid() == os.geteuid() == 0, "Run the trusted installer as root.")
        check_platform()
        install(args)
    except Failure as error:
        print(error, file=sys.stderr)
        return 1
    except (OSError, ValueError, KeyError, IndexError, TypeError, EOFError):
        # In particular, never stringify an untrusted path, JSON or DSN error.
        print("Check the package, host tools, private files and installation records. See docs/control-plane-install.md.",
              file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        print("Interrupted. Resume with the same signed package and options.", file=sys.stderr)
        return 130
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
