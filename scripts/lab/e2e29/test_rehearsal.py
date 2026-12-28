"""Hermetic code/transport checks. A green unit test cannot create a rehearsal record."""

import copy
from email.message import Message
import http.server
import json
from pathlib import Path
import ssl
import subprocess
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parent))
import measure
import observe
import run
from vm import Failed, Invalid, check_machine


def identifier():
    return str(uuid.uuid4())


DB, IMAGE = "sha256:" + "a" * 64, "sha256:" + "1" * 64
PIN = {"postgres": DB, "traefik": ["traefik"], "uplink": ["busybox"]}


def sample(phase="serving"):
    groups = ("api", "worker", "gateway", "signer", "postgres", "dockerd", "containerd",
              "workload", "edge", "traefik", "app")
    return {"uuid": "vm", "boot": "boot", "kernel": "k", "vcpus": 2, "phase": phase,
            "guest_time_ns": 100, "guest_mono_ns": 100, "swap_kib": 0, "oom_kill": 0,
            "mem_total_kib": 984176, "available_kib": 2048, "system": ["os"], "flags": [],
            "pids": dict.fromkeys(groups, 1), "rss_kib": dict.fromkeys(groups, 1024),
            "containers": [{"kind": "db", "default": True, "digests": [DB]},
                           {"kind": "traefik", "digests": ["traefik"]}, {"kind": "app"}]}


class Measurement(unittest.TestCase):
    def test_qmp_requires_kvm_exact_memory_and_forwarded_443(self):
        kvm = {"enabled": True, "present": True}
        memory = {"base-memory": 1024**3}
        rules = ("TCP[HOST_FORWARD] 8 127.0.0.1 3022 10.0.2.15 22 0 0\n"
                 "TCP[HOST_FORWARD] 9 127.0.0.1 3443 10.0.2.15 443 0 0")
        check_machine(kvm, memory, [1, 2], rules, 3022, 3443)
        for args in [(kvm | {"enabled": False}, memory, rules), (kvm, {"base-memory": 2**31}, rules),
                     (kvm, memory | {"plugged-memory": 1}, rules), (kvm, memory, rules.splitlines()[0]),
                     (kvm, memory, rules.replace("3443", "4000")), (kvm, memory, rules.replace("443 ", "22 "))]:
            with self.subTest(args=args), self.assertRaises(Invalid):
                check_machine(*args[:2], [1, 2], args[2], 3022, 3443)

    def test_invalid_vs_failed(self):
        row = sample()
        old = row | {"guest_time_ns": 90, "guest_mono_ns": 90}
        measure.validate(row, old, row, PIN)  # low MemAvailable isn't a new threshold
        for change in ({"boot": "reboot"}, {"uuid": "wrong"}, {"guest_time_ns": 89},
                       {"guest_mono_ns": 89}, {"swap_kib": 1}, {"flags": ["resident harness"]},
                       {"system": ["os", "test"]}, {"pids": row["pids"] | {"dockerd": 2}},
                       {"pids": row["pids"] | {"edge": 0}},
                       {"containers": [{"kind": "db", "default": False, "digests": [DB]}]},
                       {"containers": row["containers"] + [{"kind": "unexpected"}]}):
            with self.subTest(change=change), self.assertRaises(Invalid):
                measure.validate(row | change, old, row, PIN)
        for key in row["rss_kib"]:
            broken = copy.deepcopy(row)
            del broken["rss_kib"][key]
            with self.subTest(key=key), self.assertRaises(Invalid):
                measure.validate(broken, old, row, PIN)
        with self.assertRaises(Failed):
            measure.validate(row | {"oom_kill": 1}, old, row, PIN)

    def test_wall_reversal_is_sticky(self):
        clock = measure.Clock()
        with patch("measure.time.time_ns", side_effect=[100, 90, 120]):
            for _ in range(3):
                clock.tick()
        self.assertEqual([pair[0] for pair in clock.regression], [100, 90])

    def test_raw_min_and_peak_are_not_confused(self):
        guest = Mock(id="vm")
        samples = [sample("boot") | {"pids": {}, "rss_kib": {}, "available_kib": 3000},
                   sample() | {"guest_time_ns": 101, "guest_mono_ns": 101},
                   sample() | {"guest_time_ns": 102, "guest_mono_ns": 102, "available_kib": 4000}]
        samples[-1]["rss_kib"]["api"] = 2000
        guest.sample.side_effect = samples
        report = {"candidate": PIN}
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "raw"
            store = measure.Samples(guest, measure.Clock(), path, report)
            for phase in ("boot", "serving", "final"):
                store.take(phase)
            self.assertEqual(len(path.read_text().splitlines()), 3)
        self.assertEqual((report["min_available_kib"], report["min_at"]), (2048, 2))
        self.assertEqual(report["peak_rss_kib"]["api"], 2000)
        self.assertEqual(report["rss_at_min_kib"]["api"], 1024)

    def test_sampler_failure_cannot_be_skipped(self):
        guest = Mock()
        guest.sample.side_effect = TimeoutError()
        store = measure.Samples(guest, measure.Clock(), None, {})
        store.thread.start()
        store.thread.join(1)
        with self.assertRaises(TimeoutError):
            store.finish()

    def test_uplink_is_bound_to_its_application(self):
        row = sample()
        row["containers"][-1]["id"] = "actual"
        row["containers"].append({"kind": "uplink", "app": "actual", "digests": ["busybox"]})
        measure.validate(row, None, row, PIN)
        row["containers"][-1]["app"] = "stale"
        with self.assertRaises(Invalid):
            measure.validate(row, None, row, PIN)

    def test_interruption_reaps_guest_drops_key_and_does_not_replace_evidence(self):
        with tempfile.TemporaryDirectory() as tmp:
            args = SimpleNamespace(output=Path(tmp) / "run", mode="run")

            def interrupt(_, guest, clock, report):
                (guest.root / "client").write_text("private test data")
                raise KeyboardInterrupt()

            with patch("run.rehearse", side_effect=interrupt) as task, patch("run.os.umask"):
                result = run.execute(args)
                self.assertEqual(result["status"], "invalid")
                self.assertTrue(all(result["cleanup"].values()))
                self.assertFalse(task.call_args.args[1].root.exists())
                with self.assertRaises(FileExistsError):
                    run.execute(args)
                self.assertNotIn("private test data", (args.output / "report.json").read_text())

    def test_journal_cannot_be_missing_or_silently_zeroed(self):
        guest = Mock()
        guest.remote.return_value = b""
        with self.assertRaises(Invalid):
            run.kernel_log(guest, {})
        guest.remote.return_value = b"invoked oom-killer\nOut of memory: Killed process\n"
        report = {}
        with self.assertRaises(Failed):
            run.kernel_log(guest, report)
        self.assertEqual(report["oom_log_markers"], 2)


class Admission(unittest.TestCase):
    def test_problem_status_code_minimum_request_and_no_operation(self):
        rid = identifier()
        good = {"requestId": rid, "status": 422, "code": "E-RUN-002", "detail": "빌더 메모리 2 GiB 이상"}
        observe.check_build(422, good, rid)
        for change in ({"status": 500}, {"code": "E-RUN-003"}, {"requestId": identifier()},
                       {"detail": "12 GiB 이상"}, {"detail": "2 GiB 미만"}, {"operationRef": identifier()}):
            with self.subTest(change=change), self.assertRaises(Failed):
                observe.check_build(422, good | change, rid)
        with self.assertRaises(Failed):
            observe.check_build(200, good, rid)

    def test_zero_effects_require_a_real_git_poll_and_pool(self):
        row = {"git_lookup": True, "pool": True, "plans": 0, "operations": 0, "run_build": 0}
        observe.check_effects(row)
        for name in ("plans", "operations", "run_build"):
            with self.subTest(name=name), self.assertRaises(Failed):
                observe.check_effects(row | {name: 1})
            with self.assertRaises(Invalid):
                observe.check_effects(row | {name: False})
        for name in ("git_lookup", "pool"):
            with self.assertRaises(Invalid):
                observe.check_effects(row | {name: False})

    def test_out_of_run_or_unrelated_lab_record(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            git = {"repository_id": "42", "ref": "refs/heads/main", "status": 200, "sha": "a"*40, "time_ns": 5}
            for change in ({}, {"time_ns": 1}, {"time_ns": 11}, {"status": 500}, {"sha": "b"*40}):
                (root / "git-response.json").write_text(json.dumps(git | change))
                if not change:
                    observe.git_observation(root, {"source_sha": git["sha"]}, 2, 10)
                    continue
                with self.assertRaises(Invalid):
                    observe.git_observation(root, {"source_sha": git["sha"]}, 2, 10)

    def test_operation_deadline_is_not_extended_on_late_success(self):
        app, plan, op = identifier(), identifier(), identifier()
        cfg = {"oci_app": app, "digest": IMAGE}
        api = Mock()
        api.request.side_effect = [
            ({"metadata": {"uid": plan}, "spec": {"subjectRef": {"uid": app}},
              "status": {"baseGeneration": 1, "digest": IMAGE}}, {"ETag": '"' + IMAGE + '"'}),
            ({"metadata": {"uid": op}}, {}), ({"metadata": {"uid": op}, "status": {"phase": "Succeeded"}}, {})]
        with patch("observe.application", return_value=("plan", 1)), \
             patch("observe.time.monotonic", side_effect=[0, 179, 181]), self.assertRaises(Failed):
            observe.deploy(api, cfg, {})

    def test_observer_rechecks_effects_and_the_live_approved_instance(self):
        cfg = {k: identifier() for k in ("org", "project", "environment", "git_app", "oci_app", "build_pool")}
        cfg.update(digest=IMAGE, source_sha="a"*40, host="edge.test")
        rid, op, plan = identifier(), identifier(), identifier()
        target = {"workload": identifier(), "edge": identifier()}
        guest = SimpleNamespace(id=identifier())
        app = {"kind": "app", "application": cfg["oci_app"], "revision": identifier(),
               "pinned": True, "digest": IMAGE[7:], "installation": guest.id, "target": target["workload"],
               "environment": cfg["environment"], "organization": cfg["org"], "hostname": "container"}
        zero = {"git_lookup": True, "pool": True, "plans": 0, "operations": 0, "run_build": 0}
        meta = {k: cfg[k] for k in ("org", "project", "environment")}
        responses = [
            ({"isolationProfile": "evaluation", "adminMfaConfigured": True}, {}),
            ({"metadata": meta | {"uid": cfg["git_app"], "generation": 1}}, {}),
            ({"status": 422, "code": "E-RUN-002", "requestId": rid, "detail": "빌더 2 GiB 이상"},
             {"X-Request-Id": rid}),
            ({"metadata": meta | {"uid": cfg["oci_app"], "generation": 2}}, {}),
            ({"metadata": {"uid": plan}, "spec": {"subjectRef": {"uid": cfg["oci_app"]}},
              "status": {"baseGeneration": 2, "digest": IMAGE}}, {"ETag": '"' + IMAGE + '"'}),
            ({"metadata": {"uid": op}}, {}), ({"metadata": {"uid": op}, "status": {"phase": "Succeeded"}}, {})]
        for name in ("valid", "late_effect", "wrong_route", "stale_instance"):
            api = Mock()
            api.request.side_effect = responses
            result = {"git_response": {"repository_id": "42", "ref": "refs/heads/main"}}
            final = zero | {"plans": int(name == "late_effect")}
            last = app | {"hostname": "old"} if name == "stale_instance" else app
            take = lambda phase: {"targets": target, "containers": {"before": [], "serving": [app],
                                                                   "final": [last]}[phase]}
            with self.subTest(name=name), patch("observe.edge"), \
                    patch("observe.sql", side_effect=[zero, zero, name != "wrong_route", final]):
                if name == "valid":
                    observe.observe(guest, api, cfg, "m", take, result)
                    self.assertEqual(result["operation"], op)
                    self.assertEqual(list(result["effects"]), ["before", "after", "final"])
                else:
                    with self.assertRaises((Invalid, Failed)):
                        observe.observe(guest, api, cfg, "m", take, result)


class Transport(unittest.TestCase):
    def test_all_https_responses_require_exactly_one_expected_identity(self):
        headers = Message()
        for name, val in [("Build", "codename-revision-fixture-v2"), ("Marker", "m"), ("Instance", "c")]:
            headers["X-Codename-Fixture-" + name] = val
        guest = Mock(root=Path("/tmp"), edge_port=3443)
        targets = (guest, {"host": "edge.test"}, "m", {"hostname": "c"})
        with patch("observe.time.sleep"), patch("observe.tls", return_value=(200, headers, b"", "leaf")) as get:
            records = []
            observe.edge(*targets, records)
            self.assertEqual(len(records), 20)
            self.assertEqual(get.call_args.args[:2], (3443, "edge.test"))
            for name in ("Build", "Marker", "Instance"):
                missing = copy.deepcopy(headers)
                del missing["X-Codename-Fixture-" + name]
                get.return_value = (200, missing, b"", "leaf")
                with self.assertRaises(Failed):
                    observe.edge(*targets, [])
            headers["X-Codename-Fixture-Marker"] = "m"
            get.return_value = (200, headers, b"", "leaf")
            with self.assertRaises(Failed):
                observe.edge(*targets, [])
            get.side_effect = ssl.SSLCertVerificationError("sensitive server data")
            errors = []
            with self.assertRaises(Failed):
                observe.edge(*targets, errors)
            self.assertEqual(errors[0]["error"], "SSLCertVerificationError")
            self.assertNotIn("sensitive", json.dumps(errors))

    def test_real_tls_ca_sni_host_and_wrong_name(self):
        seen = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                seen.append(self.headers["Host"])
                self.send_response(200)
                self.end_headers()

            def log_message(self, *_):
                pass

        with tempfile.TemporaryDirectory() as tmp, http.server.HTTPServer(("127.0.0.1", 0), Handler) as server:
            ca, key = Path(tmp) / "leaf", Path(tmp) / "key"
            subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                            "-subj", "/CN=edge.test", "-addext", "subjectAltName=DNS:edge.test",
                            "-keyout", str(key), "-out", str(ca)], check=True, capture_output=True)
            ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            ctx.load_cert_chain(ca, key)
            ctx.set_servername_callback(lambda _, name, __: seen.append(name))
            server.socket = ctx.wrap_socket(server.socket, server_side=True)
            thread = threading.Thread(target=server.serve_forever)
            thread.start()
            try:
                self.assertEqual(observe.tls(server.server_port, "edge.test", ca, "/")[0], 200)
                self.assertEqual(seen, ["edge.test", "edge.test"])
                with self.assertRaises(ssl.SSLCertVerificationError):
                    observe.tls(server.server_port, "wrong.test", ca, "/")
            finally:
                server.shutdown()
                thread.join()


if __name__ == "__main__":
    unittest.main()
