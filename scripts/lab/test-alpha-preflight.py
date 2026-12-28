"""Deterministic tests for the offline release-lab preflight."""

import importlib.util
import json
from pathlib import Path
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("preflight", Path(__file__).with_name("alpha-preflight.py"))
preflight = importlib.util.module_from_spec(spec)
spec.loader.exec_module(preflight)


class Clock:
    def __init__(self, jump_ns=0, delay_ns=0):
        self.t = 0
        self.jump = jump_ns
        self.delay = delay_ns

    def pause(self, wait):
        self.t += round(wait * preflight.SECOND) + self.delay
        self.delay = 0

    def now(self):
        return 1_800_000_000 * preflight.SECOND + self.t + (self.jump if self.t >= 32 * preflight.SECOND else 0)

    def measure(self, seconds=70):
        return preflight.observe(seconds, wall=self.now, elapsed=lambda: self.t, pause=self.pause)


class PreflightTest(unittest.TestCase):
    def test_stable(self):
        report = Clock().measure()
        self.assertEqual(report["result"], "pass")
        self.assertEqual(report["samples"], 700)
        self.assertIsNone(report["firstBackward"])

    def test_wall_rollback_invalidates_measurement(self):
        result = Clock(-1_500_000_000).measure()
        self.assertEqual(result["result"], "invalid")
        self.assertEqual(result["backwardSteps"], 1)
        self.assertEqual(result["firstBackward"]["backwardNs"], 1_400_000_000)
        self.assertEqual(result["maxDivergenceNs"], 1_500_000_000)

    def test_forward_step_and_small_backward_step(self):
        self.assertEqual(Clock(1_000_000_000).measure()["result"], "invalid")
        self.assertEqual(Clock(-100_000_001).measure()["result"], "invalid")

    def test_gaps_and_short_interval_are_not_a_pass(self):
        self.assertEqual(Clock(delay_ns=1_000_000_000).measure()["result"], "incomplete")
        self.assertEqual(Clock().measure(1)["result"], "incomplete")

    def test_stalled_monotonic_clock(self):
        with self.assertRaises(RuntimeError):
            preflight.observe(70, elapsed=lambda: 1, wall=lambda: 0, pause=lambda _: None)

    @staticmethod
    def fake_command(*args):
        if args[0] in ("go", "scripts/lab/go-toolchain"):
            return "go1.27.5"
        if args[0].startswith("/usr/lib/postgresql/18/bin"):
            return Path(args[0]).name + " (PostgreSQL) 18.7"
        if args[:2] == ("docker", "version"):
            return "linux/amd64 29.1.0"
        if args[:3] == ("docker", "image", "inspect"):
            return json.dumps(["local@" + args[3].rsplit("@", 1)[1]])
        raise AssertionError(args)

    @patch.object(preflight.platform, "machine", return_value="x86_64")
    @patch.object(preflight.platform, "system", return_value="Linux")
    def test_cached_digests_and_mismatch(self, *_):
        deps = preflight.dependencies(self.fake_command, which=lambda _: True)
        self.assertEqual(deps["failed"], [])
        self.assertEqual(deps["missingPinnedImages"], [])
        self.assertEqual(preflight.verdict(Clock().measure(), deps, True), "pass")

        def wrong_digest(*args):
            if args[:3] == ("docker", "image", "inspect") and "postgres:" in args[3]:
                return '["local@sha256:wrong"]'
            return self.fake_command(*args)

        deps = preflight.dependencies(wrong_digest, which=lambda _: True)
        self.assertEqual(deps["missingPinnedImages"], ["postgres"])
        self.assertEqual(preflight.verdict(Clock().measure(), deps, True), "blocked")
        self.assertEqual(preflight.verdict(Clock().measure(), deps, False), "pass")

    def test_fail_closed_without_echoing_dependency_output(self):
        deps = preflight.dependencies(lambda *_: "private-error-marker", which=lambda _: None)
        self.assertNotIn("private-error-marker", json.dumps(deps))
        self.assertIn("docker-linux-amd64", deps["failed"])
        self.assertIn("go-toolchain", deps["failed"])
        self.assertIn("pg_restore-18", deps["failed"])
        self.assertEqual(preflight.verdict(Clock().measure(), deps, True), "blocked")
        self.assertEqual(preflight.verdict(Clock(-1_500_000_000).measure(), deps, True), "invalid")


if __name__ == "__main__":
    unittest.main()
