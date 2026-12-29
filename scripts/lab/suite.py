"""Run one real-environment test suite with the fixtures it needs.

Usage: python3 -I scripts/lab/suite.py <suite>|--list [--run REGEX] [--race]

Each suite enables the CODENAME_TEST_* labs it needs, prepares binaries or images, runs `go test` (or the suite's own
harness script) and removes containers, networks and volumes labelled with this run's ID. The exit status is the
test's exit status.
"""

import argparse
from contextlib import ExitStack, contextmanager
import json
import os
from pathlib import Path
import re
import shutil
import stat
import signal
import subprocess
import sys
import tarfile
import tempfile
import uuid

ROOT = Path(__file__).resolve().parents[2]
MODULE = "github.com/codename-dev/codename"
TOGGLES = {
    "postgres": "CODENAME_TEST_POSTGRES",
    "s3": "CODENAME_TEST_S3",
    "registry": "CODENAME_TEST_PRIVATE_REGISTRY",
    "dind": "CODENAME_TEST_DIND",
    "k3s": "CODENAME_TEST_K3S",
    "buildkit": "CODENAME_TEST_BUILDKIT",
}
LABEL = "codename.example/ir0-gate"


def tests(*names):
    return "^(" + "|".join(re.escape(name) for name in names) + ")$"


# Whole-stack user journeys (test/e2e/README.md). The release smoke runs TestE2E05 as e2e-traffic.
JOURNEYS = ("TestE2E02", "TestE2E03", "TestE2E06", "TestE2E08DockerPostgresRestore", "TestE2E09", "TestE2E10",
            "TestE2E14", "TestE2E15", "TestE2E15DefaultWorkloadLogs", "TestE2E23", "TestE2E25DisablesStartedAIDeployment")

# One entry per group of tests. A test belongs to exactly one suite.
SUITES = {
    # PostgreSQL
    "pg": {"path": "test/integration/postgres", "labs": ["postgres", "registry"], "fixtures": ["postgres"],
           "skip": tests("TestGitHubWebhookPeer", "TestGitHubWebhookVerifyPeer"), "timeout": "45m",
           "wrap": ["scripts/lab/postgres-template"], "about": "어댑터·이관·REST·CLI·MCP 패리티"},
    "pg-backup": {"path": "test/integration/backup", "labs": ["postgres", "s3"], "fixtures": ["checkpoint"],
                  "timeout": "20m", "about": "백업·복원·체크포인트 (MinIO)"},
    "pg-rehearsal": {"path": "internal/cp/bootstrap", "labs": ["postgres"], "fixtures": ["goose"],
                     "run": tests("TestBackupRehearsalVerifiesCheckpointArchiveLive", "TestControlPlaneInstallLive"),
                     "timeout": "10m", "about": "백업 리허설·컨트롤 플레인 설치"},
    "queue": {"path": "test/integration/queue", "labs": ["postgres", "dind"],
              "skip": tests("TestCrashedConsumerChild", "TestUpgradeCrashDriver"), "timeout": "20m",
              "about": "작업 큐·업그레이드 중 보류"},
    "roles": {"path": "test/integration/roles", "labs": ["postgres"], "after": ["test/integration/roles/uid_boundaries.py"],
              "about": "역할별 DB 계정·파일 소유권"},
    "providers": {"path": "test/integration/providers", "labs": [], "about": "공급자 모의 서버"},
    "routing": {"script": ["deploy/lab/access/run.sh"], "labs": ["postgres", "dind"],
                "about": "Traefik 접근 경계·ACME 갱신"},
    # Docker
    "docker": {"path": "test/integration/docker", "labs": ["dind"], "fixtures": ["docker"],
               "run": tests("TestDinD", "TestDinDDisruptions", "TestR3VDinD", "TestR3VDisconnect",
                            "TestDockerPrivateImagePull", "TestDockerRouteAdvisories", "TestDockerAdvisoryPlacements"),
               "timeout": "20m", "about": "Docker 런타임 적합성·단절·권고 회귀"},
    "docker-r2": {"path": "test/integration/docker", "labs": ["postgres", "dind"],
                  "env": {"CODENAME_TEST_R2_PRODUCT": "1", "CODENAME_TEST_R4_WORKER": "1"},
                  "run": r"^Test(R2|S3ProductDirectDocker|S3ProductDocker)", "timeout": "40m",
                  "about": "노드 등록·제품 프로세스·Docker 전환"},
    # The held-authority product tests alone take about 25 minutes on a hosted runner, so they run on their own.
    "docker-r4": {"path": "test/integration/docker", "labs": ["postgres", "dind"],
                  "env": {"CODENAME_TEST_R4_WORKER": "1"}, "run": r"^Test(R4|ProductDocker)",
                  "skip": r"^TestProductDockerHeld", "timeout": "40m", "about": "Docker 배포 수명주기"},
    "docker-held": {"path": "test/integration/docker", "labs": ["postgres", "dind"],
                    "env": {"CODENAME_TEST_R4_WORKER": "1"}, "run": r"^TestProductDockerHeld", "timeout": "40m",
                    "about": "Docker 보류 작업 재시도·해소"},
    "rollout": {"path": "test/integration/rollout", "labs": ["dind"], "timeout": "15m", "about": "롤아웃·재시작"},
    "edge": {"script": ["deploy/lab/edge/run.sh"], "labs": [], "about": "Traefik 파일 공급자·헬스체크"},
    # Kubernetes
    "k3s-gateway": {"script": ["test/integration/kubernetes/run.sh", "isolated", "gateway"], "labs": [],
                    "fixtures": ["k3s-go:gateway"], "env": {"R3B_NODE_LABEL_LAB": "1"},
                    "about": "일회용 k3s Gateway API"},
    "k3s-ingress": {"script": ["test/integration/kubernetes/run.sh", "isolated", "ingress"], "labs": [],
                    "fixtures": ["k3s-go:ingress"], "about": "일회용 k3s Ingress"},
    "k3s-product": {"script": ["test/integration/kubernetes/run.sh", "isolated", "gateway"], "labs": ["postgres"],
                    "fixtures": ["k3s-product"], "env": {"CODENAME_TEST_K3S_PRODUCT": "1"},
                    "k3s_run": tests("TestK3sProductRollout"), "about": "k3s 제품 롤아웃"},
    # The transition test reuses fixed application IDs, so it needs a cluster the rollout test has not used.
    "k3s-transition": {"script": ["test/integration/kubernetes/run.sh", "isolated", "gateway"], "labs": ["postgres"],
                       "fixtures": ["k3s-product"], "env": {"CODENAME_TEST_K3S_PRODUCT": "1"},
                       "k3s_run": tests("TestS3ProductKubernetesTransitionAdoption"), "about": "Docker→k3s 전환"},
    "k3s-enrollment": {"script": ["test/integration/kubernetes/run.sh", "isolated", "gateway"], "labs": ["postgres"],
                       "fixtures": ["k3s-product"],
                       "env": {"CODENAME_TEST_K3S_PRODUCT": "1", "CODENAME_TEST_CONNECTOR_FIRST_RELEASE": "1"},
                       "k3s_run": tests("TestK3sConnectorEnrollmentProduct"), "about": "k3s 커넥터 등록"},
    "mixed": {"script": ["test/integration/kubernetes/run.sh", "host"], "labs": ["dind", "k3s"],
              "env": {"CODENAME_TEST_MIXED": "1"}, "about": "Docker+k3s 혼합 릴리스 (호스트 k3s 필요)"},
    # Build and release
    # Both build suites run on a private Docker daemon: the builder needs its firewall hooks first in the daemon
    # host's chains, which a shared host's k3s (kube-router) or other firewall managers reorder.
    "supply": {"path": "test/integration/supply", "labs": [], "private_daemon": "online",
               "run": tests("TestRootlessOCI", "TestBuildKitScopedCacheIsolationAndRetention",
                            "TestRegistryGCDeletesOnlyUnprotectedManifest", "TestBoundEgressRejectsScopeEscape",
                            "TestOCIRegistryPinsManifest", "TestOCIRegistryVerifiesPlatformEvidence",
                            "TestGitHubPollAndCommitVerification"),
               "about": "BuildKit 격리·레지스트리"},
    "runbuild": {"run": tests("TestApprovedGitBuildPublishesPinnedOCI",
                              "TestAgentRepositoryTokenBuildPublishesReceiptDigest",
                              "TestRunBuildProductSignsSealsAndCommitsReceipt", "TestRunBuildProductFailureCodes"),
                 "path": "test/integration/supply", "labs": [], "private_daemon": "offline",
                 "about": "빌드 서명·영수증"},
    "agentupgrade": {"path": "test/integration/agentupgrade", "labs": [], "fixtures": ["cosign"],
                     "run": tests("TestReleaseBuildFromCandidate", "TestReleaseBuildSignedSource"),
                     "about": "에이전트 업그레이드 출시 빌드"},
    "bootstrap": {"path": "internal/agent/bootstrap", "labs": [],
                  "run": tests("TestLocalLogInputConsumesTheRequestLine", "TestLocalLogInputRefusesFraming"),
                  "about": "에이전트 로컬 로그 입력"},
    # Whole stack
    "e2e-stack": {"path": "test/e2e", "labs": ["postgres", "dind"], "fixtures": ["goose", "builder-images"],
                  "run": tests("TestStackServesTheOwner", "TestStackEnrollsANode", "TestStackEnrollsABuilder",
                               "TestHarnessWithholdsCredentials", "TestStackCleanupKeepsToItsRun"),
                  "timeout": "18m", "about": "출시 바이너리 스택 기동·등록"},
    "e2e-traffic": {"path": "test/e2e", "labs": ["postgres", "dind"], "fixtures": ["goose"],
                    "tags": "deploy,integration", "run": tests("TestE2E05"), "timeout": "15m",
                    "about": "라우트 배포와 트래픽 중 노드 단절 (E2E-05)"},
    "e2e-advisories": {"path": "test/e2e", "labs": ["postgres", "dind"], "fixtures": ["goose"],
                       "run": tests("TestRuntimeAdvisories"), "timeout": "18m", "about": "보안 권고 회귀 (런타임)"},
    "e2e-deploy": {"path": "test/e2e", "labs": ["postgres", "dind", "registry"], "fixtures": ["goose"],
                   "tags": "deploy,integration", "run": tests("TestDeployAdvisories"), "timeout": "18m",
                   "about": "보안 권고 회귀 (배포)"},
    "e2e-builder": {"path": "test/e2e", "labs": ["postgres", "dind", "buildkit"],
                    "fixtures": ["goose", "host-builder-images"],
                    "run": tests("TestBuilderAdvisories"), "timeout": "18m", "about": "보안 권고 회귀 (빌더)"},
    "e2e-cp": {"path": "test/e2e", "labs": ["postgres"], "tags": "e2e,integration",
               "run": tests("TestCriticalAdvisories", "TestAdvisoryProductContracts"), "timeout": "15m",
               "about": "보안 권고 회귀 (컨트롤 플레인)"},
    # A real Chrome against the API role on PostgreSQL (ruling web-ui-v02 R-6 5-7); the PR smoke is ci.yml's browser job.
    "e2e-web": {"path": "test/e2e", "labs": ["postgres"], "fixtures": ["browser"], "tags": "e2e,integration",
                "run": tests("TestWebUIBrowser"), "timeout": "10m", "about": "웹 UI 실제 브라우저 보안 (R-6 5~7)"},
    # Manual only: each journey starts the whole stack. Pick one with --run.
    "e2e-hello": {"path": "test/e2e", "labs": ["postgres", "dind"], "fixtures": ["goose", "hello"],
                  "tags": "deploy,integration", "run": tests("TestRoutedHelloCLI"), "timeout": "15m",
                  "about": "Hello 빌드, 설치형 CLI 배포, HTTPS 교체·복귀 (수동)"},
    "e2e-journeys": {"path": "test/e2e", "labs": ["postgres", "dind", "buildkit"],
                     "fixtures": ["goose", "host-builder-images"], "tags": "deploy,integration",
                     "run": tests(*JOURNEYS), "timeout": "3h", "about": "E2E 여정 (수동, --run으로 하나씩)"},
}

# Ordered groups for `make test-release`; suites in a group can run in parallel on separate machines.
GROUPS = {
    "postgres": ["pg", "pg-backup", "pg-rehearsal", "queue", "roles", "providers", "routing"],
    "docker": ["docker", "docker-r2", "docker-r4", "docker-held", "rollout", "edge"],
    "k3s": ["k3s-gateway", "k3s-ingress", "k3s-product", "k3s-transition", "k3s-enrollment"],
    "build": ["supply", "runbuild", "agentupgrade", "bootstrap"],
    "e2e": ["e2e-stack", "e2e-traffic", "e2e-advisories", "e2e-deploy", "e2e-builder", "e2e-cp", "e2e-web"],
}


def run(*args, **kwargs):
    return subprocess.run([str(arg) for arg in args], check=True, cwd=ROOT, **kwargs)


def tool(name):
    return subprocess.check_output([ROOT / "scripts/lab/install-tool", name], text=True, cwd=ROOT).strip()


def writable(directory):
    """Whether group or other can replace entries of directory; a sticky bit protects only directories below it."""
    mode = directory.stat().st_mode
    return bool(mode & 0o022) and not mode & stat.S_ISVTX


def browser(scratch):
    """The native Chrome the browser tests drive: CODENAME_TEST_BROWSER, or the one GitHub's Ubuntu runners ship.

    Not the google-chrome wrapper script: internal/platform/execargv runs native executables only. Nothing is
    downloaded at test time. The execution policy rejects a program whose directory chain has group or other write
    outside a sticky directory, and GitHub's runners ship /opt as 0777, so such a Chrome is copied into the run's
    private scratch directory first (ci.yml's browser job does the same).
    """
    path = os.environ.get("CODENAME_TEST_BROWSER") or "/opt/google/chrome/chrome"
    if not (os.path.isabs(path) and os.access(path, os.X_OK)):
        sys.exit(f"브라우저 실행 파일이 없습니다: {path} (CODENAME_TEST_BROWSER에 Chrome·Chromium 절대 경로를 지정)")
    source = Path(path).resolve()
    if not any(writable(d) for d in (source.parent, *source.parent.parents)):
        return str(source)
    target = scratch / "chrome"
    shutil.copytree(source.parent, target, symlinks=True)
    for entry in (target, *target.rglob("*")):
        if not entry.is_symlink():
            entry.chmod(entry.stat().st_mode & ~0o022)
    return str(target / source.name)


def hello_layout(scratch):
    """Build the documented example under run-owned tags and keep only its saved layout."""
    example = ROOT / "docs/examples/hello"
    repository = "codename-lab/hello-" + uuid.uuid4().hex
    archive = scratch / "hello.tar"
    layout = scratch / "hello"
    layout.mkdir()
    with ExitStack() as tags:
        images = []
        for version in ("v1", "v2"):
            image = f"{repository}:{version}"
            run("docker", "build", "--platform=linux/amd64", "--network=none", "--provenance=false",
                "--load", "--build-arg", f"RELEASE={version}", "--tag", image, example, timeout=300)
            tags.callback(run, "docker", "image", "rm", "--no-prune", image, stdout=subprocess.DEVNULL)
            run("bash", example / "check.sh", image, version, timeout=60)
            images.append(image)
        run("docker", "image", "save", "--output", archive, *images, timeout=120)
    # The lab publisher needs only the two descriptors and content-addressed blobs.
    with tarfile.open(archive, "r:") as saved:
        for member in saved:
            if member.isfile() and re.fullmatch(r"index\.json|blobs/sha256/[0-9a-f]{64}", member.name):
                saved.extract(member, path=layout, filter="data")
    if not (layout / "index.json").is_file() or not (layout / "blobs/sha256").is_dir():
        sys.exit("Hello 시험에는 OCI 레이아웃으로 저장할 수 있는 Docker 이미지 저장소가 필요합니다.")
    return str(layout)


@contextmanager
def fixtures(names, scratch):
    """Yield the environment the named fixtures add."""
    env = {}
    for name in names:
        if name in ("goose", "postgres"):
            goose = scratch / "goose"
            shutil.copyfile(tool("goose"), goose)
            goose.chmod(0o700)
            env["CN_TEST_GOOSE"] = str(goose)
        if name == "postgres":
            adapter, api = scratch / "postgres.test", scratch / "codename-server"
            run("go", "test", "-race", "-c", "-o", adapter, "./internal/adapters/postgres")
            run("go", "build", "-o", api, "./cmd/codename-server")
            env |= {"CN_TEST_PG_ADAPTER_BINARY": str(adapter), "CN_TEST_API_BINARY": str(api)}
        elif name == "hello":
            env["CN_E2E_HELLO_LAYOUT"] = hello_layout(scratch)
        elif name == "checkpoint":
            binary = scratch / "checkpoint.test"
            run("go", "test", "-race", "-c", "-o", binary, "./internal/cp/local/recovery")
            env["CN_TEST_CHECKPOINT_CREDENTIAL_BINARY"] = str(binary)
        elif name == "cosign":
            env["CODENAME_TEST_COSIGN"] = tool("cosign")
        elif name == "browser":
            env["CODENAME_TEST_BROWSER"] = browser(scratch)
        elif name == "docker":
            agent, images = scratch / "codename-agent", scratch / "dind-images"
            run("go", "build", "-o", agent, "./cmd/codename-agent", env=os.environ | {"CGO_ENABLED": "0"})
            # The Docker and k3s labs use the same locked whoami image. Verify a
            # private copy so concurrent cache updates cannot change our input.
            cache = Path(os.environ.get("CI_K3S_ARCHIVES_CACHE_DIR") or Path.home() / ".cache/codename-k3s-images")
            archive = cache / "whoami.tar"
            if archive.is_file() and not archive.is_symlink():
                images.mkdir()
                try:
                    shutil.copyfile(archive, images / "whoami.tar")
                    run("scripts/lab/prepare-runner", "verify-k3s-images", images, "whoami", timeout=60)
                except (OSError, subprocess.CalledProcessError, subprocess.TimeoutExpired):
                    (images / "whoami.tar").unlink(missing_ok=True)
            if not (images / "whoami.tar").is_file():
                run("scripts/lab/prepare-runner", "dind-images", images, timeout=300)
            env |= {"CN_TEST_UPLINK_AGENT": str(agent), "CN_TEST_DIND_IMAGE_DIR": str(images)}
        elif name == "builder-images":
            images = scratch / "builder-images"
            run("scripts/lab/prepare-runner", "dind-images", images, "docker", "buildkit", timeout=300)
            env["CN_TEST_DIND_BUILDER_IMAGE_DIR"] = str(images)
        elif name == "host-builder-images":
            # The builder lab loads its pinned BuildKit and DinD images from the host daemon into its own, and
            # creates its private registry peer through the Engine API, which never pulls, so a fresh runner needs all three.
            run("scripts/lab/prepare-runner", "images", "buildkit", "docker", "registry", timeout=600)
        elif name.startswith("k3s-go:"):
            prebuilt = scratch / "k3s-tests"
            prebuilt.mkdir()
            run("scripts/lab/prepare-runner", "k3s-go", name.partition(":")[2], prebuilt)
            env["R3B_PREBUILT_TEST_DIR"] = str(prebuilt)
        elif name == "k3s-product":
            prebuilt = scratch / "k3s-product"
            prebuilt.mkdir()
            static = os.environ | {"CGO_ENABLED": "0"}
            run("go", "test", "-tags=integration", "-c", "-o", prebuilt, "./test/integration/docker", "./internal/testkit")
            run("go", "build", "-o", prebuilt, "./cmd/codename-server", "./cmd/codename-agent", env=static)
            run("go", "test", "-c", "-o", prebuilt / "signer-probe.test", "./internal/transport/cpipc", env=static)
            env["R3B_PREBUILT_TEST_DIR"] = str(prebuilt)
    yield env


def cleanup(run_id):
    """Remove Docker resources the tests labelled with this run's ID."""
    selector = f"label={LABEL}={run_id}"
    for kind, remove in (("container", ["rm", "-fv"]), ("network", ["rm"]), ("volume", ["rm", "-f"])):
        listed = subprocess.run(["docker", kind, "ls", "-q", *(["-a"] if kind == "container" else []),
                                 "--filter", selector], capture_output=True, text=True)
        if ids := listed.stdout.split():
            print(f"잔여 {kind} {len(ids)}개 정리", file=sys.stderr)
            subprocess.run(["docker", kind, *remove, *ids], capture_output=True)


def command_for(name, suite, args, scratch):
    if "private_daemon" in suite:
        evidence = scratch / "evidence"
        evidence.mkdir()
        return [sys.executable, "-I", "scripts/lab/runbuild-lab.py", suite["private_daemon"], suite["path"],
                f"{MODULE}/{suite['path']}", args.run or suite["run"], str(evidence)]
    if "script" in suite:
        return [*suite["script"], *(["-run", args.run] if args.run and "k3s_run" not in suite else [])]
    command = ["go", "test", f"-tags={suite.get('tags', 'integration')}", "-count=1", "-v",
               f"-timeout={suite.get('timeout', '10m')}"]
    if args.race:
        command.append("-race")
    if selection := args.run or suite.get("run"):
        command += ["-run", selection]
    if skip := suite.get("skip"):
        command += ["-skip", skip]
    return [*suite.get("wrap", ()), *command, f"./{suite['path']}"]


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("suite", nargs="?")
    parser.add_argument("--list", action="store_true", help="suite 목록 출력")
    parser.add_argument("--groups", action="store_true", help="그룹별 suite 이름 출력")
    parser.add_argument("--run", help="go test -run 정규식으로 범위를 좁힌다")
    parser.add_argument("--race", action="store_true", help="go test -race")
    args = parser.parse_args()
    if args.list or not args.suite:
        for group, names in GROUPS.items():
            print(f"[{group}]")
            for name in names:
                print(f"  {name:16} {SUITES[name]['about']}")
        print("[그룹 밖, 수동]")
        for name in sorted(set(SUITES) - {n for names in GROUPS.values() for n in names}):
            print(f"  {name:16} {SUITES[name]['about']}")
        return 0
    if args.groups:
        print(" ".join(GROUPS[args.suite]))
        return 0
    if args.suite not in SUITES:
        parser.error(f"알 수 없는 suite {args.suite} (--list 참고)")
    suite = SUITES[args.suite]
    run_id = "cn-lab-" + uuid.uuid4().hex[:16]
    env = os.environ | dict.fromkeys(TOGGLES.values(), "0") | {
        "GOWORK": "off", "GOTOOLCHAIN": "local", "TESTCONTAINERS_RYUK_DISABLED": "true",
        "CODENAME_IR0_GATE_ID": run_id, "PROVIDER_MODE": "mock",
    }
    for lab in suite["labs"]:
        if lab in TOGGLES:
            env[TOGGLES[lab]] = "1"
    if "k3s" in suite["labs"]:
        env.setdefault("KUBECONFIG", "/etc/rancher/k3s/k3s.yaml")
    env |= suite.get("env", {})
    if "k3s_run" in suite:
        env["R3B_TEST_RUN"] = args.run or suite["k3s_run"]
    print(f"[{args.suite}] {suite['about']} (실행 ID {run_id})", flush=True)
    # Go appends test names to TMPDIR, and Unix socket paths are limited to 108 bytes.
    with ExitStack() as stack:
        scratch = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="cn-lab-", dir="/tmp")))
        stack.callback(cleanup, run_id)
        env |= stack.enter_context(fixtures(suite.get("fixtures", ()), scratch))
        env["TMPDIR"] = str(scratch)
        status = subprocess.run(command_for(args.suite, suite, args, scratch), cwd=ROOT, env=env).returncode
        for script in suite.get("after", ()) if not status else ():
            status = subprocess.run([sys.executable, "-I", script], cwd=ROOT, env=env).returncode
    print(f"[{args.suite}] {'통과' if status == 0 else f'실패 (종료 코드 {status})'}", flush=True)
    return status


if __name__ == "__main__":
    os.umask(0o022)
    signal.signal(signal.SIGTERM, lambda signum, _: sys.exit(128 + signum))
    try:
        sys.exit(main())
    except subprocess.CalledProcessError as error:
        sys.exit(f"픽스처 준비 실패: {error}")
