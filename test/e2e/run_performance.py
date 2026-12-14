"""Run one performance profile with isolated resources and SHA-bound evidence."""

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import shutil
import signal
import sys
import tempfile
import threading
import uuid

from candidate import checkout, load_sample
from cp_evidence import audit_harness_runtime, audit_samples, exceeded_sample
from performance import run as edge_load
from performance_ledger import preserve_first_failure, previous_receipt, write_receipt
from process import MeasurementFailure, check, command, output, write
from revision_image import REPO, build

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts" / "lab"))
from lab_resources import KUBECONFIG


class Suite:
    """One profile's scratch space, labelled run ID and lab environment."""

    def __init__(self, evidence, scratch):
        self.evidence = evidence
        self.scratch = scratch
        self.binaries = scratch / "bin"
        self.binaries.mkdir()
        self.run_id = "cn-r6c-" + uuid.uuid4().hex
        self.env = dict(os.environ, CODENAME_IR0_GATE_ID=self.run_id, TESTCONTAINERS_RYUK_DISABLED="true",
                        KUBECONFIG=KUBECONFIG, CODENAME_TEST_POSTGRES="1", CODENAME_TEST_DIND="1",
                        CODENAME_TEST_K3S="1")

    def go(self, name, tests, *packages, tags="integration", timeout=300):
        """Run the named tests with JSON output; every one must pass."""
        log = self.evidence / f"{name}.test.jsonl"
        argv = ["go", "test", f"-tags={tags}", "-json", "-count=1", f"-timeout={timeout}s",
                "-run", "^(" + "|".join(tests) + ")$", *packages]
        code = command(argv, self.env, log, timeout=timeout + 90)
        passed, skipped, failed, reasons = set(), set(), set(), []
        for event in test_events(log):
            if event["Action"] == "pass" and event.get("Test"):
                passed.add(event["Test"])
            elif event["Action"] == "fail" and event.get("Test"):
                failed.add(event["Test"])
            elif event["Action"] == "output" and "QR-11 " in event.get("Output", ""):
                reasons.append(event["Output"].strip())
            elif event["Action"] == "skip":
                skipped.add(event.get("Test", event.get("Package")))
        missing = set(tests) - passed - failed - skipped
        check(not code and not missing and not skipped,
              f"종료 {code}, 실패 {sorted(failed)}, 누락 {sorted(missing)}, skip {sorted(skipped)}"
              + (f" · {'; '.join(reasons)}" if reasons else f" · {log.name}"))
        return {"log": log.name, "tests": sorted(passed)}

    def box(self, name):
        path = self.scratch / name
        path.mkdir(mode=0o700)
        return path

    def docker_residue(self):
        label = f"label=codename.example/ir0-gate={self.run_id}"
        return {kind: len(output(["docker", *args, "--filter", label], timeout=30).stdout.splitlines())
                for kind, args in {"containers": ("ps", "-aq"), "networks": ("network", "ls", "-q"),
                                   "volumes": ("volume", "ls", "-q")}.items()}


def interrupt(signum, _frame):
    raise SystemExit(128 + signum)


def go_report(suite, name, tests, package, result, *, assertion_qr=None, **options):
    log = suite.evidence / f"{name}.test.jsonl"
    result["log"] = log.name
    complete = False
    try:
        result.update(suite.go(name, tests, package, **options))
        complete = True
    except Exception:
        result["failed_qr"] = failed_assertions(log, tests, assertion_qr)
        raise
    finally:
        result["measurements"] = [
            match[1] for item in test_output(log)
            if (match := re.search(r"((?:PERF_|QR-)[^\n]+)", item))
        ]
        invalid = [json.loads(item.removeprefix("PERF_CP_INVALID "))
                   for item in result["measurements"] if item.startswith("PERF_CP_INVALID ")]
        if name == "rss":
            invalid.extend(audit_samples(result["measurements"], complete))
            invalid.extend(audit_harness_runtime(test_events(log), result["measurements"]))
            if exceeded := exceeded_sample(result["measurements"]):
                result.setdefault("failed_qr", {})["QR-11"] = exceeded
        if invalid:
            result["invalid_activities"] = invalid


def test_events(log):
    if log.is_file():
        with log.open() as stream:
            for line in stream:
                if line.startswith("{"):
                    try:
                        yield json.loads(line)
                    except json.JSONDecodeError:
                        if line.endswith("\n"):
                            raise
                        # A killed subprocess can leave its last JSON record incomplete.
                        break


def test_output(log):
    return (event.get("Output", "") for event in test_events(log))


def failed_assertions(log, tests=(), assertion_qr=None):
    started, failed, phases, failed_tests = {}, {}, {}, []
    for event in test_events(log):
        item, test = event.get("Output", ""), event.get("Test", "")
        if match := re.search(r"PERF_QR_(SETUP|STARTED) (QR-\d+)\b", item):
            phases[test] = match[1]
            if match[1] == "STARTED":
                started[match[2]] = "measurement_failed_after_start"
        if match := re.search(r"PERF_QR_FAILURE (QR-\d+) (\S+)", item):
            failed.setdefault(match[1], match[2])
        if test.split("/", 1)[0] in tests and event.get("Action") == "fail":
            failed_tests.append(test)
    if failed or not assertion_qr or not failed_tests:
        return failed or started
    for test in failed_tests:
        if any(child.startswith(test + "/") for child in failed_tests):
            continue  # Go also reports failure on containing tests.
        phase = phases.get(test)
        parent = test
        while phase is None and "/" in parent:
            parent = parent.rsplit("/", 1)[0]
            phase = phases.get(parent)
        if phase != "SETUP":
            return {assertion_qr: f"{test}_failed"}
    return {}



PROFILES = {
    "edge": {"QR-04": "component", "QR-05": "component", "QR-07": "component"},
    "dind": {"QR-04": "component", "QR-05": "component"},
    "cp": {"QR-11": "lab"},
    "queue": {"QR-02": "component"},
    "revocation": {"QR-14": "component"},
    "k3s-gateway": {"QR-04": "unmeasured"},
    "k3s-ingress": {"QR-04": "unmeasured"},
    "mixed": {"QR-12": "unmeasured"},
}


def measure(profile, suite, result):
    if profile == "edge":
        log = suite.evidence / "fixture-build.log"
        check(command(["go", "test", "-tags=integration,e2e", "-c", "-o",
                       suite.binaries / "e2e.test", "./test/e2e"], suite.env, log) == 0,
              "에지 시험 빌드 실패")
        edge_load(suite.binaries, suite.box("edge"), suite.env, result)
    elif profile == "dind":
        result["scope"] = "dind-runtime-conformance"
        go_report(suite, "dind", ("TestDinDRollout",), "./test/integration/rollout", result)
    elif profile == "cp":
        result.update(log="rss.test.jsonl", scope="cp-idle-rss")
        goose = output(["./scripts/lab/install-tool", "goose"], timeout=120).stdout.decode().strip()
        installed = suite.scratch / "goose"
        shutil.copyfile(goose, installed)
        installed.chmod(0o700)
        suite.env["CN_TEST_GOOSE"] = str(installed)
        suite.env["GODEBUG"] = "gctrace=1,scavtrace=1"
        try:
            go_report(suite, "rss", ("TestPerformanceOnboarding",), "./test/integration/postgres", result,
                      tags="integration,cpperformance")
        finally:
            if any(value.startswith("PERF_CP_RESULT operational=true ") for value in result.get("measurements", ())):
                result["scope"] = "operational-role-idle"
            elif any(value.startswith("PERF_CP_SAMPLE ") for value in result.get("measurements", ())):
                result["scope"] = "api-worker-diagnostic"
    elif profile == "queue":
        result["scope"] = "dispatcher-conformance"
        go_report(suite, "queue", ("TestDispatcherConformance",), "./test/integration/queue", result, assertion_qr="QR-02")
    elif profile == "revocation":
        result["scope"] = "agent-stream-revocation"
        go_report(suite, "revocation", ("TestRevocationAfterAcceptance", "TestIdleRevocationClosesStream"),
                  "./test/integration/agent", result, assertion_qr="QR-14")
    elif profile in ("k3s-gateway", "k3s-ingress"):
        assets = suite.box("images")
        _, digest, _ = build(assets)
        env = dict(suite.env, CODENAME_K3S_IMAGE_ARCHIVE_DIR=str(assets), CN_PERF_K3S="1",
                   CN_PERF_K3S_IMAGE=REPO, CN_PERF_K3S_DIGEST=digest)
        log = suite.evidence / "k3s.log"
        result["log"] = log.name
        code = command(["test/integration/kubernetes/run.sh", "isolated", profile.removeprefix("k3s-")],
                       env, log, timeout=300)
        probe = next((json.loads(line) for line in log.read_text().splitlines() if line.startswith('{"profile":')), None)
        if probe is not None:
            result["probe"] = probe
        assertion = next((line.removeprefix("PERF_K3S_ASSERTION ") for line in log.read_text().splitlines()
                          if line.startswith("PERF_K3S_ASSERTION ")), None)
        if code and (assertion or (probe and (probe["errors"] or probe["observed_rps"] < 19.8
                                              or probe.get("endpoint_mismatches")))):
            raise MeasurementFailure("QR-04", assertion or "k3s 전환 응답 또는 달성 부하 기준 미달")
        check(code == 0 and probe is not None, "일회용 k3s 픽스처 관측 실패")
    elif profile == "mixed":
        log = suite.evidence / "mixed.log"
        result.update(scope="dind-k3s-and-in-memory-diagnostics", log=log.name)
        env = dict(suite.env, CODENAME_TEST_MIXED="1")
        check(command(["test/integration/kubernetes/run.sh", "isolated", "gateway"], env, log, timeout=300) == 0,
              "혼합·합성 진단 실패")
    else:
        raise ValueError(f"지원하지 않는 프로필 {profile}")


def record_load(stopped, samples):
    while not stopped.wait(1):
        samples.append(load_sample())


def qualify(report, verdicts, error, skipped):
    failed = dict(report["observations"].get("failed_qr", {}))
    if isinstance(error, MeasurementFailure):
        failed[error.qr] = str(error)
    if report["observations"].get("invalid_activities"):
        report.update(status="invalid", classification="invalid", error="QR-11 측정 창의 금지 활동 또는 표본 칸 위반")
        report["qr"]["QR-11"] = "invalid"
    elif error or failed:
        report["error"] = str(error) if error else ", ".join(failed.values())
        report.update(status="failed", classification="assertion" if failed else "infrastructure")
        report["qr"].update({qr: "failed" for qr in failed if qr in verdicts})
        if failed:
            report["failed_assertions"] = failed
            if failed.get("QR-11") == "rss_lower_bound_exceeded":
                report["observations"]["lower_bound_exceeded"] = True
    elif skipped:
        report.update(status="skipped", reason=skipped, classification="unmeasured")
    else:
        report.update(status="passed", qr=verdicts.copy(), classification="completed")


def main(profile, *, ci=False):
    for sig in (signal.SIGINT, signal.SIGTERM):
        signal.signal(sig, interrupt)
    root = Path(os.getenv("CI_EVIDENCE_ROOT", "dist/ci")).resolve()
    root.mkdir(exist_ok=True, parents=True)
    evidence = Path(tempfile.mkdtemp(prefix=f"perf-{profile}-", dir=root))
    print(f"게이트 증거 {evidence}", flush=True)
    sha, dirty = checkout()
    verdicts = PROFILES[profile]
    host = [load_sample()]
    stopped = threading.Event()
    observer = threading.Thread(target=record_load, args=(stopped, host), daemon=True)
    report = {
        "candidate_sha": sha, "dirty": dirty, "host_samples": host, "ci": ci,
        "started_at": datetime.now(timezone.utc).isoformat(),
        "status": "failed", "classification": "invalid", "observations": {},
        "qr": dict.fromkeys(verdicts, "unmeasured"),
    }
    if profile == "dind":
        quarantine = json.loads(Path(__file__).with_name("dind-quarantine.json").read_text())
        report["quarantine"] = {**quarantine, "active": datetime.now(timezone.utc).isoformat() < quarantine["expires_at"]}
    error, skipped, attempt, previous = None, None, None, None
    try:
        if ci:
            attempt, previous = previous_receipt(profile, sha, verdicts)
            report["attempt"] = attempt
        check(not dirty, "변경되거나 숨겨진 추적 파일이 있는 작업 트리")
        check(host[0]["load"][0] <= 48, "실행 시작 시 1분 부하 48 초과")
        observer.start()
        with tempfile.TemporaryDirectory(prefix="cn-r6c-perf-", dir="/tmp") as scratch:
            suite = Suite(evidence, Path(scratch))
            report["run_id"] = suite.run_id
            try:
                skipped = measure(profile, suite, report["observations"])
            except Exception as failure:
                error = failure
            finally:
                try:
                    report["residue"] = suite.docker_residue()
                    if any(report["residue"].values()):
                        report["cleanup_error"] = f"{suite.run_id} 자원 잔류 {report['residue']}"
                except Exception as failure:
                    report["cleanup_error"] = str(failure)
        stopped.set()
        observer.join()
        host.append(load_sample())
        final_sha, final_dirty = checkout()
        report.update(final_sha=final_sha, final_dirty=final_dirty)
        check(final_sha == sha and not final_dirty, "실행 중 후보 SHA 또는 작업 트리 변경")
        check(all(sample["load"][0] <= 48 for sample in host), "측정 중 1분 부하 48 초과")
        qualify(report, verdicts, error, skipped)
        if "cleanup_error" in report and report["status"] not in ("failed", "invalid"):
            report.update(status="failed", classification="cleanup", qr=dict.fromkeys(verdicts, "unmeasured"))
    except Exception as failure:
        report.update(status="failed", classification="invalid", error=str(failure), qr=dict.fromkeys(verdicts, "unmeasured"))
        if error:
            report["invalid_attempt_error"] = str(error)
    finally:
        stopped.set()
        if observer.is_alive():
            observer.join()
        preserve_first_failure(report, previous)
        if report.get("quarantine", {}).get("active") and report["status"] == "passed":
            report["investigation_attempt"] = {"status": "passed", "qr": report["qr"].copy()}
            report.update(status="quarantined", classification="investigation",
                          qr=dict.fromkeys(verdicts, "unmeasured"))
        write(evidence / "performance.json", report)
        if attempt is not None:
            write_receipt(evidence, profile, attempt, report)
    if report.get("error"):
        print(report["error"], file=sys.stderr)
    print(f'{profile}: {report["status"]} · {report["qr"]}', flush=True)
    return int(report["status"] != "passed" if ci else report["status"] in ("failed", "invalid"))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("profile", choices=PROFILES)
    parser.add_argument("--ci", action="store_true")
    args = parser.parse_args()
    sys.exit(main(args.profile, ci=args.ci))
