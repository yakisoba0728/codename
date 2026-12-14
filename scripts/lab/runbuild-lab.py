"""Run a BuildKit suite on a private Docker daemon.

Usage: runbuild-lab.py <offline|online> <path> <package> <selection> <evidence>

The builder inserts its hooks first in the daemon host's INPUT, FORWARD and DOCKER-USER chains and holds isolation
when another rule moves ahead of them. A shared test host breaks that assumption: kube-router on a host k3s re-inserts
its own jumps first on every policy sync. The private daemon gives the tests the dedicated builder host the product
requires. `offline` runs without a network; `online` adds outbound access for public registry pulls and egress probes.
"""

from contextlib import contextmanager
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))

from lab_resources import DOCKER, pins


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def ready(command):
    # A daemon that is still starting can hold the client past the probe timeout.
    try:
        return subprocess.run(command, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=5).returncode == 0
    except subprocess.TimeoutExpired:
        return False


@contextmanager
def oci_source(reference, label):
    socket = "/run/cn-runbuild-oci/containerd.sock"
    container = run(*DOCKER, "create", "--label", f"codename.example/ir0-gate={label}",
                    "--entrypoint", "/bin/containerd", reference,
                    "--root", "/var/lib/cn-runbuild-oci", "--state", "/run/cn-runbuild-oci", "--address", socket,
                    stdout=subprocess.PIPE, text=True).stdout.strip()
    ctr = [*DOCKER, "exec", container, "/bin/ctr", "--address", socket]
    try:
        run(*DOCKER, "start", container)
        for _ in range(30):
            if ready([*ctr, "version"]):
                break
            time.sleep(1)
        else:
            raise RuntimeError("BuildKit OCI 원본 저장소가 준비되지 않았습니다.")
        yield ctr
    finally:
        run(*DOCKER, "rm", "-fv", container)


def load_image(source, container, reference, platform):
    repository = reference.split("@")[0].rsplit(":", 1)[0]
    tag = f"{repository}:cn-runbuild-fixture"
    fetch = [*source, "content", "fetch", "--platform", platform, "--skip-metadata", reference]
    try:
        run(*fetch)
    except subprocess.CalledProcessError:
        time.sleep(1)
        run(*fetch)
    run(*source, "images", "tag", reference, tag)
    # Export the pinned OCI index directly, since Docker's vfs store reconstructs the archive.
    export = [*source, "images", "export", "--platform", platform, "--skip-manifest-json", "/dev/stdout", tag]
    for attempt in range(3):
        with tempfile.TemporaryFile() as archive:
            try:
                run(*export, stdout=archive)
                archive.seek(0)
                run(*DOCKER, "exec", "-i", container, "docker", "load", stdin=archive)
                run(*DOCKER, "exec", container, "docker", "image", "inspect", reference, "--format={{.Id}}")
            except subprocess.CalledProcessError as error:
                if attempt == 2:
                    raise RuntimeError(f"BuildKit 픽스처 이미지 적재 실패: {reference}") from error
            else:
                return


def save_coverage(source, evidence):
    postgres_prefix = "github.com/codename-dev/codename/internal/adapters/postgres/"
    with source.open() as profile, (evidence / "postgres-runbuild-coverage.out").open("w") as postgres, \
            (evidence / "product-runbuild-coverage.out").open("w") as adapters:
        header = profile.readline()
        postgres.write(header)
        adapters.write(header)
        for line in profile:
            destination = postgres if line.startswith(postgres_prefix) else adapters
            destination.write(line)


PROFILES = {
    "offline": {"network": "none", "images": ("docker", "buildkit", "registry", "postgres"),
                "env": ("CODENAME_TEST_POSTGRES=1", "CODENAME_TEST_BUILDKIT=1"), "coverage": True, "timeout": "8m"},
    "online": {"network": "bridge", "images": ("docker", "buildkit", "registry", "busybox"),
               "env": ("CODENAME_TEST_BUILDKIT=1",), "coverage": False, "timeout": "18m"},
}


def build_and_test(mode, path, package, selection, evidence):
    profile = PROFILES[mode]
    lock = pins()
    images = ["@".join(lock["image", name][:2]) for name in profile["images"]]
    source_image = "@".join(lock["image", "k3s"][:2])
    label = os.environ["CODENAME_IR0_GATE_ID"]
    name = f"{label}-runbuild"
    platform = run(*DOCKER, "version", "--format={{.Server.Os}}/{{.Server.Arch}}",
                   stdout=subprocess.PIPE, text=True).stdout.strip()
    with tempfile.TemporaryDirectory(prefix="runbuild-") as directory:
        fixture = Path(directory) / "fixture"
        fixture.mkdir()
        coverage = Path(directory) / "coverage"
        coverage.mkdir()
        binary = fixture / "supply.test"
        packages = ("./internal/adapters/postgres", "./internal/adapters/buildkit",
                    "./internal/transport/egress/githubread", "./internal/transport/egress/ociregistry")
        cover = ["-covermode=atomic", "-coverpkg=" + ",".join(packages)] if profile["coverage"] else []
        run("go", "test", "-tags=integration", "-p=2", "-c", *cover, "-o", binary, f"./{path}",
            env=os.environ | {"CGO_ENABLED": "0"})
        container = run(*DOCKER, "create", "--name", name, "--label", f"codename.example/ir0-gate={label}",
                        "--privileged", "--cgroupns=private", f"--network={profile['network']}",
                        "--env=DOCKER_TLS_CERTDIR=",
                        "--volume", f"{fixture}:/fixture:ro", "--volume", f"{Path.cwd()}:/repo:ro",
                        "--volume", f"{coverage}:/coverage",
                        # Without TLS the image's default command also listens on tcp://0.0.0.0:2375, which a
                        # networked lab would expose unauthenticated on the host bridge. Serve the Unix socket only.
                        images[0], "dockerd", "--host=unix:///var/run/docker.sock",
                        stdout=subprocess.PIPE, text=True).stdout.strip()
        node = [*DOCKER, "exec", container]
        try:
            run(*DOCKER, "start", container)
            for _ in range(30):
                if ready([*node, "docker", "info"]):
                    break
                time.sleep(1)
            else:
                run(*DOCKER, "logs", "--tail=60", container)
                raise RuntimeError("BuildKit의 DinD 데몬이 준비되지 않았습니다.")
            run(*node, "cp", "/usr/local/bin/docker", "/usr/bin/docker")
            with oci_source(source_image, label) as source:
                for image in images:
                    load_image(source, container, image, platform)
            coverprofile = ["-test.coverprofile=/coverage/runbuild.out"] if profile["coverage"] else []
            with subprocess.Popen(
                [*DOCKER, "exec", "--workdir", f"/repo/{path}", *(f"--env={env}" for env in profile["env"]),
                 "--env=TESTCONTAINERS_RYUK_DISABLED=true", container, "/fixture/supply.test",
                 "-test.v=test2json", f"-test.timeout={profile['timeout']}", *coverprofile, "-test.run", selection],
                stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
            ) as tests:
                try:
                    run("go", "tool", "test2json", "-t", "-p", package, stdin=tests.stdout)
                    if tests.wait():
                        raise RuntimeError("BuildKit 시험 실패")
                finally:
                    if tests.poll() is None:
                        tests.kill()
            if profile["coverage"]:
                save_coverage(coverage / "runbuild.out", Path(evidence))
        finally:
            run(*DOCKER, "rm", "-fv", container)


def interrupted(signum, _frame):
    raise SystemExit(128 + signum)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    try:
        build_and_test(*sys.argv[1:])
    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as error:
        sys.exit(str(error))
