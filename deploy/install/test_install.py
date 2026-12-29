"""Run with python3 -IB deploy/install/test_install.py. No root or daemon needed."""

import contextlib
import copy
import importlib.util
import io
import json
import os
from pathlib import Path
import socket
import tarfile
import tempfile
import unittest
from unittest import mock


spec = importlib.util.spec_from_file_location("candidate", Path(__file__).with_name("install.py"))
app = importlib.util.module_from_spec(spec)
spec.loader.exec_module(app)
run_command = app.run
SHA = "a" * 40
ID = "00000000-0000-4000-8000-000000000001"
CANARY = "never-print-this-password"


class CandidateTest(unittest.TestCase):
    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.bundle = self.root / "bundle"
        self.inputs = ["--bundle", str(self.bundle), "--source", SHA, "--local-key", str(self.root / "trust"),
                       "--cosign", str(self.root / "cosign")]
        self.args = app.parse_args(self.inputs + ["--bundled", "--installation", ID])
        self.calls = []
        for name in ("cosign", "trust", "install.py"):
            (self.root / name).write_text(name)
        self.enterContext(mock.patch.multiple(
            app, __file__=str(self.root / "install.py"), COSIGN_SHA=app.digest(self.args.cosign),
            STATE=self.root / "state", NODE_STATE=self.root / "node-state", CONFIG=self.root / "etc", LOCK=self.root / "lock",
            AGENT=self.root / "bin/codename-agent", ENGINE_DIR=self.root / "bin/engine",
            ENGINE_UNIT=self.root / "codename-docker.service", ENGINE_SOCKET=self.root / "docker.sock",
            TARGETS={name: self.root / "bin" / name for name in app.TARGETS}))

        def test_parents(path):
            # Exercise the production checks inside the fixture, stopping at
            # its private root rather than trusting the shared /tmp directory.
            for parent in path.parents:
                if parent == self.root:
                    break
                if app.exists(parent):
                    app.trusted(parent, directory=True)

        self.enterContext(mock.patch.object(app, "parents", test_parents))
        self.enterContext(mock.patch.object(app, "run", self.command))
        self.enterContext(contextlib.redirect_stdout(io.StringIO()))
        self.fixture()

    def write(self, path, content):
        path = self.bundle / path
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)

    def fixture(self):
        for key, value in (("SOURCE_COMMIT", SHA), ("VERSION", self.args.version), ("RELEASE", "v0.1"),
                           ("CHANNEL", "local"), ("SHA256SUMS.sigstore.json", "signature"),
                           ("deploy/roles/codename.conf", "u codename-api"), ("docs/control-plane-install.md", "cp"),
                           ("docs/first-admin.md", "admin"), ("docs/node-install.md", "node")):
            self.write(key, value + "\n")
        for path in ("versions.lock", "tools/versions.lock"):
            self.write(path, "tool|goose|github.com/pressly/goose/v3/cmd/goose|v3.30.2\n"
                       "tool|cosign|github.com/sigstore/cosign/v3/cmd/cosign|v3.1.6\n"
                       "reference|postgres|18.7\nimage|postgres|" + app.POSTGRES + "|" + app.PG_DIGEST + "\n")
        rows = []
        for name in app.BINARIES:
            path = self.bundle / "linux-amd64" / name
            self.write(path, name)
            path.chmod(0o755)
            self.write(str(path) + ".sigstore.json", "signature")
            self.write(f"sbom/{name}.spdx.json", "{}")
            rows.append(f"linux/amd64\t{name}\tsha256:{app.digest(path)}\n")
        self.write("BOM.tsv", "".join(rows))
        self.seal()

    def seal(self):
        self.write("SHA256SUMS", "".join(
            f"{app.digest(p)}  {p.relative_to(self.bundle)}\n" for p in sorted(self.bundle.rglob("*"))
            if p.is_file() and not p.name.startswith("SHA256SUMS")))

    def command(self, argv, error, **kwargs):
        self.calls.append(argv)
        name = argv[0].name
        if name == "cosign":
            self.assertEqual(argv[1], "verify-blob")
            self.assertEqual(argv[-2], Path(str(argv[-1]) + ".sigstore.json"))
            if argv[-2].read_text().strip() != "signature":
                raise app.Failure(error)
            return ""
        if argv[1] == "install":
            self.assertEqual(argv[2], "control-plane")
            if argv[3] == "apply":
                self.record_phase("running")
            return "review"
        if name == "goose":
            return "goose version: v3.30.2"
        return name + " " + self.args.version + (" (abc, go1.27.5, linux/amd64)" if name == "codename" else "")

    def record_phase(self, phase):
        selection = app.installation_record(app.STATE / "selection.json")
        app.CONFIG.mkdir(exist_ok=True)
        app.CONFIG.chmod(0o755)
        path = app.CONFIG / "control-plane-install.json"
        path.unlink(missing_ok=True)
        app.publish(path, data=json.dumps({"Options": selection["options"], "Phase": phase}).encode())

    def test_verify_all_signatures_before_candidate_execution(self):
        app.verify(self.args)
        self.assertEqual([call[-1].name for call in self.calls[:5]], ["SHA256SUMS", *app.BINARIES])
        for command in self.calls[:5]:
            self.assertIn("--insecure-ignore-tlog", command)
            self.assertIn(self.args.local_key, command)
        self.assertEqual([cmd[0].name for cmd in self.calls[5:]], list(app.BINARIES))

    def test_official_release_does_not_accept_local_trust(self):
        self.args = app.parse_args(self.inputs[:4] + self.inputs[6:] + ["--version", "v0.1.0-rc.2", "--bundled"])
        with self.assertRaisesRegex(app.Failure, "CHANNEL"):
            app.verify(self.args)
        self.write("CHANNEL", "rc\n")
        self.write("VERSION", self.args.version + "\n")
        self.seal()
        app.verify(self.args)
        for command in self.calls[:6]:
            self.assertEqual(command[2:6], ["--certificate-identity", app.IDENTITY,
                                           "--certificate-oidc-issuer", app.ISSUER])
            self.assertNotIn("--insecure-ignore-tlog", command)
            self.assertNotIn("--key", command)

    def test_unsigned_or_corrupt_input_never_runs(self):
        for file in ("SHA256SUMS.sigstore.json", "linux-amd64/goose.sigstore.json",
                     "SOURCE_COMMIT", "CHANNEL", "VERSION", "RELEASE", "BOM.tsv", "tools/versions.lock"):
            with self.subTest(file=file):
                self.fixture()
                self.write(file, "other")
                self.seal()
                with self.assertRaises(app.Failure):
                    app.verify(self.args)
        self.fixture()
        self.write("unexpected", "stowaway")
        with self.assertRaisesRegex(app.Failure, "manifest"):
            app.verify(self.args)
        self.assertTrue(all(call[0] == self.args.cosign for call in self.calls))

    def test_versions_and_independent_paths(self):
        with mock.patch.object(app, "run", return_value="codename-server dev"):
            with self.assertRaisesRegex(app.Failure, "version"):
                app.verify(self.args)
        self.args.local_key = self.bundle / "key"
        with self.assertRaisesRegex(app.Failure, "independent"):
            app.verify(self.args)
        alias = self.bundle / "alias"
        alias.symlink_to(self.root / "cosign")
        with self.assertRaises(app.Failure):
            app.inventory(self.bundle)
        alias.unlink()
        alias.hardlink_to(self.bundle / "CHANNEL")
        with self.assertRaises(app.Failure):
            app.inventory(self.bundle)

    def test_archive_verifies_every_signature_in_private_staging_then_cleans_up(self):
        package = self.root / "candidate-linux-amd64.tar.gz"
        with tarfile.open(package, "w:gz") as dest:
            dest.add(self.bundle, arcname=".")
        args = app.parse_args(["--archive", str(package), *self.inputs[2:], "--verify-only"])
        with mock.patch.object(app, "check_host", side_effect=AssertionError("host check")), \
                mock.patch.object(app, "docker", side_effect=AssertionError("Docker")), app.staged_inputs(args):
            app.install(args)
            self.assertEqual([call[-1].name for call in self.calls[:5]], ["SHA256SUMS", *app.BINARIES])
            self.assertEqual(app.inventory(args.bundle).keys(), app.inventory(self.bundle).keys())
        self.assertFalse(args.bundle.exists() or app.STATE.exists() or app.LOCK.exists())
        self.assertTrue(package.is_file())

    def test_archive_rejects_unsafe_members_duplicates_and_truncation_before_execution(self):
        package = self.root / "candidate.tar.gz"
        for path, kind in (("../escape", tarfile.REGTYPE), ("/absolute", tarfile.REGTYPE),
                           ("a/../../b", tarfile.REGTYPE), ("a//b", tarfile.REGTYPE), ("a\\b", tarfile.REGTYPE),
                           ("bad\nname", tarfile.REGTYPE), ("a", tarfile.SYMTYPE), ("a", tarfile.LNKTYPE),
                           ("a", tarfile.FIFOTYPE), ("a", tarfile.CHRTYPE), ("./ok", tarfile.REGTYPE)):
            with self.subTest(path=path, kind=kind):
                with tarfile.open(package, "w:gz") as out:
                    out.addfile(tarfile.TarInfo("ok"))
                    member = tarfile.TarInfo(path)
                    member.type = kind
                    out.addfile(member)
                args = app.parse_args(["--archive", str(package), *self.inputs[2:], "--verify-only"])
                with self.assertRaises(app.Failure), app.staged_inputs(args):
                    self.fail("unpacked unsafe archive")
                self.assertFalse(args.bundle.exists() or (self.root / "escape").exists())
        package.write_bytes(package.read_bytes()[:32])
        with self.assertRaises(app.Failure), app.staged_inputs(args):
            self.fail("unpacked truncated archive")
        self.assertFalse(self.calls)

    def test_fetch_cosign_only_uses_the_pinned_https_asset_for_one_run(self):
        args = app.parse_args([*self.inputs[:-2], "--fetch-cosign", "--verify-only"])
        wrong = mock.Mock(status=302)
        wrong.getheader.return_value = "https://untrusted.example/" + CANARY
        download = self.enterContext(mock.patch.object(app.http.client, "HTTPSConnection"))
        response = download.return_value.getresponse
        response.return_value = wrong
        with self.assertRaises(app.Failure) as exc, app.staged_inputs(args):
            self.fail("followed untrusted redirect")
        self.assertEqual(download.call_count, 1)
        self.assertNotIn(CANARY, str(exc.exception))
        bad = mock.Mock(status=200)
        bad.read.side_effect = [b"other", b""]
        response.return_value = bad
        with self.assertRaisesRegex(app.Failure, "SHA-256"), app.staged_inputs(args):
            self.fail("accepted unknown cosign")
        self.assertFalse(args.cosign.exists())
        wrong.getheader.return_value = "https://release-assets.githubusercontent.com/asset?signature=opaque"
        good = mock.Mock(status=200)
        good.read.side_effect = [b"cosign", b""]
        response.side_effect = [wrong, good]
        with app.staged_inputs(args):
            self.assertEqual(app.trusted(args.cosign, mode=0o500).st_size, len(b"cosign"))
            app.install(args)
        self.assertFalse(args.cosign.exists())

    def test_retry_recovers_settings_but_not_trust_or_the_original_package(self):
        args = app.parse_args(self.inputs + ["--bundled", "--postgres-port", "15499", "--installation", ID,
                                             "--gateway-ip", "10.10.0.1", "--isolation", "evaluation"])
        resume = app.parse_args(self.inputs + ["--resume"])
        with self.assertRaisesRegex(app.Failure, "No saved"):
            app.resume_options(resume)
        selection = app.select(args)[0]
        app.prepare_state(selection)
        app.resume_options(resume)
        self.assertFalse(resume.apply or resume.yes or resume.first_admin)
        self.assertEqual(app.select(resume), (selection, ""))
        self.assertEqual(resume.postgres_port, 15499)
        self.assertEqual(resume.gateway_ip, "10.10.0.1")
        self.assertEqual(resume.isolation, "evaluation")
        self.assertEqual(resume.installation, ID)
        self.args.local_key.write_text("changed")
        with self.assertRaisesRegex(app.Failure, "original signed package"):
            app.select(resume)
        self.args.local_key.write_text("trust")
        self.write("docs/new", "new")
        self.seal()
        with self.assertRaisesRegex(app.Failure, "original signed package"):
            app.select(resume)

    def test_external_resume_and_incompatible_modes(self):
        args = app.parse_args(self.inputs + ["--database-admin-dsn-file", str(self.root / "admin")])
        app.prepare_state(app.select(args)[0])
        self.enterContext(mock.patch.object(app, "check_host"))
        self.enterContext(mock.patch.object(app, "docker", side_effect=AssertionError("Docker")))
        resume = app.parse_args(self.inputs + ["--resume"])
        app.install(resume)
        self.assertEqual(resume.database_admin_dsn_file, self.root / "admin")
        self.assertFalse(resume.bundled)
        for flags in (["--resume", "--bundled"], ["--resume", "--gateway-ip", "127.0.0.1"],
                      ["--node-only", "--first-admin", "owner"], ["--verify-only", "--apply"],
                      ["--node-only", "--fetch-docker"], ["--node-only", "--node-user", "worker"],
                      ["--node-only", "--node-user", "worker", "--fetch-docker", "--apply", "--yes"],
                      ["--bundled", "--fetch-docker", "--node-user", "worker"],
                      ["--bundled", "--fetch-docker", "--docker-archive", "/root/docker.tgz"],
                      ["--database-admin-dsn-file", "/root/admin", "--fetch-docker"],
                      ["--database-admin-dsn-file", "/root/admin", "--postgres-archive", "/root/db.tar"],
                      ["--verify-only", "--postgres-archive", "/root/db.tar"],
                      ["--node-only", "--postgres-archive", "/root/db.tar"],
                      ["--bundled", "--first-admin", CANARY, "--apply", "--yes"],
                      ["--bundled", "--first-admin", "owner\nbad"],
                      ["--database-admin-dsn-file", "/root/admin", "--docker-archive", "/root/docker.tgz"]):
            with contextlib.redirect_stderr(io.StringIO()) as errors, self.assertRaises(SystemExit):
                app.parse_args(self.inputs + flags)
            self.assertNotIn(CANARY, errors.getvalue())

    def test_node_only_checks_runtime_and_installs_exactly_one_verified_binary(self):
        args = app.parse_args(self.inputs + ["--node-only"])
        self.enterContext(mock.patch.object(app, "docker_host"))
        version = self.enterContext(mock.patch.object(app, "docker", return_value="1.56"))
        with self.assertRaisesRegex(app.Failure, "1.57"):
            app.install(args)
        version.return_value = "1.57"
        app.install(args)
        self.assertFalse(app.AGENT.exists() or app.LOCK.exists())
        args.apply = args.yes = True
        app.install(args)
        action = app.AGENT.stat().st_ino
        app.install(args)
        self.assertEqual(app.AGENT.stat().st_ino, action)
        self.assertEqual(app.AGENT.read_text(), "codename-agent")
        self.assertEqual(list(app.AGENT.parent.iterdir()), [app.AGENT])
        self.assertFalse(app.STATE.exists() or app.CONFIG.exists())
        app.AGENT.write_text("other")
        with self.assertRaisesRegex(app.Failure, "Conflicting"):
            app.install(args)

    def test_setup_terminal_runs_only_after_recorded_success(self):
        args = app.parse_args(self.inputs + ["--database-admin-dsn-file", str(self.root / "admin"),
                                             "--first-admin", "owner"])
        self.enterContext(mock.patch.object(app, "check_host"))
        setup = self.enterContext(mock.patch.object(app.subprocess, "run"))
        self.enterContext(mock.patch.object(app, "confirm"))
        app.install(args)
        setup.assert_not_called()
        args.apply = True
        setup.return_value.returncode = 1
        with mock.patch.dict(os.environ, {"CODENAME_TOKEN": CANARY}), self.assertRaisesRegex(app.Failure, "setup --status"):
            app.install(args)
        self.assertTrue((app.STATE / "applied").exists())
        self.assertNotIn(CANARY, str(setup.call_args))
        self.assertEqual(setup.call_args.args[0][:4], [app.TARGETS["codename"], "setup", "--account", "owner"])
        self.assertNotIn("stdin", setup.call_args.kwargs)
        setup.return_value.returncode = 0
        app.install(args)
        self.assertEqual(setup.call_count, 2)

    def engine_fixture(self):
        engine = self.root / "docker.tgz"
        with tarfile.open(engine, "w:gz") as out:
            for name in ("docker", "dockerd", "docker-init", "docker-proxy", "runc",
                         "containerd", "containerd-shim-runc-v2"):
                member = tarfile.TarInfo("docker/" + name)
                member.mode, member.size = 0o755, len(name)
                out.addfile(member, io.BytesIO(name.encode()))
        args = app.parse_args(self.inputs + ["--bundled", "--docker-archive", str(engine)])
        with self.assertRaisesRegex(app.Failure, "pinned docker"), app.staged_inputs(args):
            self.fail("unverified Docker archive")
        self.enterContext(mock.patch.object(app, "DOCKER_SHA", app.digest(engine)))
        self.enterContext(app.staged_inputs(args))
        with self.assertRaisesRegex(app.Failure, "Docker pins"):
            app.verify(args)
        for path in ("versions.lock", "tools/versions.lock"):
            with (self.bundle / path).open("a") as lock:
                lock.write(f"reference|docker|{app.DOCKER_VERSION}\nrunner-download|docker-x86_64||{app.DOCKER_SHA}\n")
        self.seal()
        app.verify(args)
        return args

    def test_engine_is_opt_in_and_refuses_to_replace_a_partial_install(self):
        args = self.engine_fixture()
        engine = app.BundledEngine(args)
        app.prepare_state(app.select(args)[0])
        with self.assertRaisesRegex(app.Failure, "--docker-archive"):
            app.select(self.args)
        app.ENGINE_DIR.mkdir(parents=True)
        app.ENGINE_DIR.chmod(0o755)
        file = app.ENGINE_DIR / "docker"
        file.write_text("foreign")
        file.chmod(0o755)
        with self.assertRaisesRegex(app.Failure, "differs"):
            engine.check_installed_files()
        self.assertEqual(file.read_text(), "foreign")
        file.write_text("docker")
        engine.check_installed_files()
        self.enterContext(mock.patch.object(engine, "inspect", side_effect=[False, True]))
        self.enterContext(mock.patch.object(engine, "check_unit"))
        service = self.enterContext(mock.patch.object(engine, "systemctl", return_value="enabled"))
        engine.ensure("")
        self.assertEqual([c.args for c in service.call_args_list],
                         [("daemon-reload",), ("enable", "--now", app.ENGINE_UNIT.name), ("is-enabled", app.ENGINE_UNIT.name)])
        self.assertIn("--group=root", app.ENGINE_UNIT.read_text())
        self.assertEqual(app.private(app.STATE / "engine-ready"), b"ok\n")
        self.assertEqual(app.Postgres(app.select(args)[0]).executable, app.ENGINE_DIR / "docker")
        app.ENGINE_UNIT.write_text("other")
        with self.assertRaisesRegex(app.Failure, "original codename-docker"):
            engine.check_installed_files()

    def test_downloaded_engine_is_pinned_staged_and_reverified_for_both_roles(self):
        original = self.engine_fixture()
        args = app.parse_args(self.inputs + ["--node-only", "--node-user", "worker", "--fetch-docker"])
        connect = self.enterContext(mock.patch.object(app.http.client, "HTTPSConnection"))
        response = connect.return_value.getresponse.return_value
        response.status = 302
        response.getheader.return_value = "https://github.com/example/" + CANARY
        with self.assertRaisesRegex(app.Failure, "fetch pinned Docker"), app.staged_inputs(args):
            self.fail("followed a non-Docker redirect")
        response.status = 200
        response.read.side_effect = [b"incorrect", b""]
        with self.assertRaisesRegex(app.Failure, "SHA-256"), app.staged_inputs(args):
            self.fail("accepted a different engine")
        self.assertFalse(args.docker_archive.exists())
        response.read.side_effect = [original.docker_archive.read_bytes(), b""]
        with app.staged_inputs(args):
            connect.assert_called_with("download.docker.com", timeout=30)
            self.assertEqual((args.engine / "docker/dockerd").read_text(), "dockerd")
            app.verify(args)
        self.assertFalse(args.engine.exists() or args.docker_archive.exists())

    def node_owner(self):
        account = mock.Mock(pw_name="worker", pw_uid=1002, pw_gid=1003)
        group = mock.Mock(gr_name="worker", gr_gid=1003, gr_mem=[])
        self.enterContext(mock.patch.object(app.pwd, "getpwnam", return_value=account))
        self.enterContext(mock.patch.object(app.pwd, "getpwall", return_value=[account]))
        self.enterContext(mock.patch.object(app.grp, "getgrgid", return_value=group))
        return account, group

    def test_dedicated_node_never_grants_socket_access_to_a_shared_or_changed_group(self):
        account, group = self.node_owner()
        args = self.engine_fixture()
        args.node_user, args.node_only, args.bundled = "worker", True, False
        group.gr_mem = ["another-user"]
        with self.assertRaisesRegex(app.Failure, "unshared"):
            app.BundledEngine(args)
        group.gr_mem = []
        with mock.patch.object(app.pwd, "getpwall", return_value=[account, mock.Mock(pw_name="another", pw_gid=1003)]):
            with self.assertRaisesRegex(app.Failure, "unshared"):
                app.BundledEngine(args)
        engine = app.BundledEngine(args)
        self.assertIn(b"--group=worker", engine.unit)
        self.assertIn(str(app.NODE_STATE / "engine-data").encode(), engine.unit)
        self.assertFalse(app.STATE.exists() or app.NODE_STATE.exists())
        engine.prepare_node()
        account.pw_uid = 1005
        with self.assertRaisesRegex(app.Failure, "account changed"):
            engine.check_node_selection()
        with self.assertRaisesRegex(app.Failure, "original node user"):
            app.BundledEngine(args).prepare_node()
        self.assertFalse(app.STATE.exists() or app.AGENT.exists())

    def test_node_engine_resumes_after_interruption_without_creating_a_control_plane(self):
        base = self.engine_fixture()
        self.node_owner()
        args = app.parse_args(self.inputs + ["--node-only", "--node-user", "worker", "--docker-archive",
                                             str(base.docker_archive)])
        self.enterContext(app.staged_inputs(args))
        inspect = self.enterContext(mock.patch.object(app.BundledEngine, "inspect", return_value=False))
        ensure = self.enterContext(mock.patch.object(app.BundledEngine, "ensure", side_effect=app.Failure("stopped")))
        self.enterContext(mock.patch.object(app, "docker", return_value="1.57"))
        confirm = self.enterContext(mock.patch.object(app, "confirm"))
        app.install(args)
        confirm.assert_not_called()
        ensure.assert_not_called()
        self.assertFalse(app.NODE_STATE.exists() or app.AGENT.exists())
        args.apply = True
        with self.assertRaisesRegex(app.Failure, "stopped"):
            app.install(args)
        self.assertTrue((app.NODE_STATE / "selection.json").is_file())
        self.assertFalse(app.AGENT.exists() or app.STATE.exists())
        inspect.side_effect = [False, False, True]
        ensure.side_effect = None
        app.install(args)
        self.assertEqual(app.AGENT.read_text(), "codename-agent")
        self.assertEqual(confirm.call_count, 2)
        self.assertFalse(app.STATE.exists() or app.CONFIG.exists())
        with self.assertRaisesRegex(app.Failure, "original node user"):
            app.install(app.parse_args(self.inputs + ["--node-only"]))

    def test_engine_plan_conflicts_and_decline_leave_no_installation(self):
        args = self.engine_fixture()
        engine = app.BundledEngine(args)
        with mock.patch.object(app, "DOCKER", self.root / "cosign"):
            with self.assertRaisesRegex(app.Failure, "Existing Docker"):
                engine.inspect("")
        self.enterContext(mock.patch.object(app, "check_host"))
        self.enterContext(mock.patch.object(app, "check_registry"))
        self.enterContext(mock.patch.object(app.BundledEngine, "inspect", return_value=False))
        self.enterContext(mock.patch.object(app, "port_available"))
        self.enterContext(mock.patch.object(app, "docker", side_effect=AssertionError("Docker")))
        self.enterContext(mock.patch.object(app.BundledEngine, "ensure", side_effect=AssertionError("installation")))
        app.install(args)
        args.apply = True
        with mock.patch.object(app.sys.stdin, "isatty", return_value=True), mock.patch("builtins.input", return_value="no"):
            with self.assertRaisesRegex(app.Failure, "declined"):
                app.install(args)
        self.assertFalse(app.STATE.exists() or app.ENGINE_DIR.exists() or app.ENGINE_UNIT.exists() or app.LOCK.exists())

    def trust_fixture(self):
        app.prepare_state(app.select(self.args)[0])
        app.install_binaries(self.args, app.verify(self.args))
        self.record_phase("running")
        path = self.root / "trust.json"
        path.write_text("test public binding")
        path.chmod(0o600)
        args = app.trust_args(["--trust-file", str(path), "--sha256", app.digest(path), "--restart"])
        self.trust_report = (f"installation {ID}\norganization {ID} registry {ID} generation 1\n"
                             f"Ed25519 public key SHA-256 {'1' * 64}\n")
        self.trust_installed = False
        self.trust_calls = []

        def invoke(command, message, **kwargs):
            self.trust_calls.append(command)
            if command[0] == app.TARGETS["codename-server"]:
                self.assertEqual(command[1:5], ["install", "oci-trust", "--installation", ID])
                self.assertEqual(command[5:9], ["--trust-file", args.trust_file, "--sha256", args.sha256])
                self.trust_installed |= "--apply" in command
                status = "unchanged: binding already installed" if self.trust_installed else "dry-run: would add binding"
                return self.trust_report + status + " for api and worker"
            if command[0] == app.TARGETS["codename"]:
                self.assertEqual(command[1:], ["setup", "--status", "-o", "json"])
                return '{"phase":"Ready","next":"done"}'
            return "active"

        self.enterContext(mock.patch.object(app, "run", invoke))
        self.enterContext(mock.patch.object(app.sys.stdin, "isatty", return_value=True))
        self.enterContext(mock.patch.object(app.sys.stdout, "isatty", return_value=True))
        return args

    def test_trust_has_its_own_review_and_restarts_only_after_readback(self):
        args = self.trust_fixture()
        app.register_trust(args)
        self.assertFalse(self.trust_installed or app.LOCK.exists())
        args.apply = True
        with mock.patch("builtins.input", return_value="install"), self.assertRaisesRegex(app.Failure, "declined"):
            app.register_trust(args)
        self.assertFalse(self.trust_installed or app.LOCK.exists())
        with mock.patch("builtins.input", return_value="trust"):
            app.register_trust(args)
        self.assertTrue(self.trust_installed)
        self.assertEqual([c[1:] for c in self.trust_calls if c[0] == "/usr/bin/systemctl"],
                         [[action, f"codename-server@{role}.service"] for role in ("worker", "api")
                          for action in ("restart", "is-active")])
        self.assertEqual(self.trust_calls[-1][1], "setup")
        self.assertNotIn("--apply", self.trust_calls[-6])
        self.assertIn("--apply", self.trust_calls[-7])

    def test_trust_rejects_unexpected_output_and_changes_during_confirmation(self):
        args = self.trust_fixture()
        args.apply = True
        with mock.patch.object(app, "run", return_value=CANARY), contextlib.redirect_stdout(io.StringIO()) as output, \
                self.assertRaisesRegex(app.Failure, "Unexpected OCI"):
            app.register_trust(args)
        self.assertNotIn(CANARY, output.getvalue())

        def modify(_):
            args.trust_file.write_text(CANARY)
            return "trust"

        with mock.patch("builtins.input", side_effect=modify), self.assertRaisesRegex(app.Failure, "SHA-256"):
            app.register_trust(args)
        self.assertFalse(self.trust_installed)
        self.assertEqual(len(self.trust_calls), 1)

    def test_bad_arguments_and_private_diagnostics(self):
        errors = io.StringIO()
        for extra in (["--postgres-port", "0"], ["--gateway-ip", "0.0.0.0"], ["--installation", ""],
                      ["--installation", "00000000-0000-0000-0000-000000000000"],
                      ["--yes"], ["--dry-run", "--yes"], ["--apply", "--dry-run"],
                      ["--version", "v0.1.0-rc.4"], ["--cosign", "/root/../bin/cosign"],
                      ["--database-admin-dsn-file", CANARY], ["--unknown", CANARY]):
            with contextlib.redirect_stderr(errors), self.assertRaises(SystemExit) as exc:
                app.parse_args(self.inputs + ["--bundled"] + extra)
            self.assertEqual(exc.exception.code, 2)
        self.assertNotIn(CANARY, errors.getvalue())
        private = self.root / "admin"
        private.write_text(f"postgresql://owner:{CANARY}@[broken/db")
        private.chmod(0o400)
        with self.assertRaises(app.Failure) as exc:
            app.external_host(private)
        self.assertNotIn(CANARY, str(exc.exception))

    def test_external_dry_run_matches_server_url_policy_before_dns(self):
        private = self.root / "admin"
        resolve = self.enterContext(mock.patch.object(app, "resolve"))

        def check_url(target):
            private.unlink(missing_ok=True)
            private.write_text(f"postgresql://owner:{CANARY}@{target}\n")
            private.chmod(0o400)
            app.external_host(private)

        for target in ("db.example/db", "db.example/db?sslmode=disable", "localhost/db?sslmode=disable",
                       "db.example/db?sslmode=verify-full&sslmode=disable", "db.example/db?sslmode=verify-full&x=1",
                       "db.example/db?sslmode=verify-full#ignored", "db.example/db%2Fother?sslmode=verify-full",
                       "db.example/db?sslmode=verify-full&sslrootcert=%2Froot%2Fca",
                       "db.example/db?sslmode=verify-full&sslrootcert=./ca",
                       "db.example/db?sslmode=verify-full&sslrootcert=/etc/../tmp/ca"):
            with self.subTest(target=target), self.assertRaises(app.Failure) as exc:
                check_url(target)
            self.assertNotIn(CANARY, str(exc.exception))
        resolve.assert_not_called()
        check_url("127.0.0.1/db?sslmode=disable")
        check_url("[::1]/db?sslmode=disable")
        check_url("db.example/db?sslmode=verify-full&sslrootcert=/etc/ca.pem&connect_timeout=5")
        self.assertEqual([c.args[0] for c in resolve.call_args_list], ["127.0.0.1", "::1", "db.example"])

    def test_child_environment_and_failed_output_are_isolated(self):
        result = app.subprocess.CompletedProcess(["program"], 1, CANARY.encode(), CANARY.encode())
        with mock.patch.dict(os.environ, {"PGPASSWORD": CANARY, "DOCKER_HOST": CANARY, "COSIGN_PASSWORD": CANARY}), \
                mock.patch.object(app.subprocess, "run", return_value=result) as execute:
            with self.assertRaisesRegex(app.Failure, "^step failed$"):
                run_command(["program"], "step failed")
        self.assertNotIn(CANARY, str(execute.call_args))
        self.assertEqual(execute.call_args.kwargs["stderr"], app.subprocess.DEVNULL)
        result.stderr = b"database connection failed: " + CANARY.encode()
        with mock.patch.object(app.subprocess, "run", return_value=result), mock.patch.object(app, "run", run_command):
            with self.assertRaisesRegex(app.Failure, "TLS trust") as exc:
                app.control_plane(self.args, "preflight")
        self.assertNotIn(CANARY, str(exc.exception))

    def test_platform_and_storage_boundaries(self):
        with mock.patch.object(app.platform, "freedesktop_os_release", return_value={"ID": "ubuntu", "VERSION_ID": "24.04"}), \
                mock.patch.object(app.platform, "machine", return_value="aarch64"):
            with self.assertRaisesRegex(app.Failure, "Ubuntu"):
                app.check_platform()
        with mock.patch.object(os, "statvfs") as stats:
            info = stats.return_value
            info.f_flag, info.f_favail, info.f_bavail, info.f_frsize = 0, 512, 64, app.MIB
            app.check_space(self.root)
            with self.assertRaises(app.Failure):
                app.check_space(self.root, 1)
            info.f_favail = 511
            with self.assertRaises(app.Failure):
                app.check_space(self.root)
            info.f_favail, info.f_flag = 512, os.ST_RDONLY
            with self.assertRaises(app.Failure):
                app.check_space(self.root)

    def test_busy_port_and_failed_dns(self):
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            with self.assertRaisesRegex(app.Failure, "port ownership"):
                app.port_available(*listener.getsockname())
        with mock.patch.object(socket, "getaddrinfo", side_effect=socket.gaierror(CANARY)):
            with self.assertRaisesRegex(app.Failure, "DNS") as exc:
                app.resolve("invalid.example")
            self.assertNotIn(CANARY, str(exc.exception))

    def test_plan_interruption_and_retry_for_external_database(self):
        args = app.parse_args(self.inputs + ["--database-admin-dsn-file", str(self.root / "admin")])
        self.enterContext(mock.patch.object(app, "check_host"))
        self.enterContext(mock.patch.object(app, "docker", side_effect=AssertionError("accessed Docker")))
        app.install(args)
        self.assertFalse(app.STATE.exists() or app.LOCK.exists() or app.TARGETS["codename"].exists())
        args.apply = args.yes = True
        with mock.patch.object(app, "control_plane", side_effect=["review", app.Failure("interrupted")]):
            with self.assertRaisesRegex(app.Failure, "interrupted"):
                app.install(args)
        self.assertFalse((app.STATE / "applied").exists())
        old = {name: path.stat().st_ino for name, path in app.TARGETS.items()}
        saved_id = args.installation
        args.installation = None
        app.install(args)
        self.assertEqual(args.installation, saved_id)
        self.assertEqual([c[3] for c in self.calls if c[1] == "install"], ["plan", "plan", "preflight", "apply"])
        self.assertEqual(old, {name: path.stat().st_ino for name, path in app.TARGETS.items()})
        self.assertFalse((app.STATE / "admin.dsn").exists())
        args.isolation = "evaluation"
        with self.assertRaisesRegex(app.Failure, "original signed package"):
            app.select(args)

    def test_dry_run_shows_remaining_work_and_preserves_records(self):
        args = app.parse_args(self.inputs + ["--dry-run", "--database-admin-dsn-file", str(self.root / "admin")])
        self.enterContext(mock.patch.object(app, "check_host"))
        self.enterContext(mock.patch.object(app, "docker", side_effect=AssertionError("accessed Docker")))
        with contextlib.redirect_stdout(io.StringIO()) as out:
            app.install(args)
        self.assertIn("--installation " + args.installation, out.getvalue())
        self.assertFalse(app.STATE.exists() or app.LOCK.exists())
        app.prepare_state(app.select(args)[0])
        for phase, hint in (("configured", "Retry database"), ("database", "Continue initial setup"),
                            ("setup", "Resume service"), ("running", "will not be restarted"),
                            ("stopped", "Re-enable")):
            self.record_phase(phase)
            with self.subTest(phase=phase), contextlib.redirect_stdout(io.StringIO()) as out:
                app.install(args)
                self.assertIn("phase " + phase, out.getvalue())
                self.assertIn(hint, out.getvalue())
                self.assertNotIn("review", out.getvalue())
                self.assertEqual(app.select(args)[1], phase)
                self.assertFalse(app.LOCK.exists() or (app.STATE / "applied").exists())
        self.record_phase("stopping")
        with self.assertRaisesRegex(app.Failure, "uninstall control-plane apply --installation " + args.installation):
            app.install(args)
        self.assertTrue(all(c[3] == "plan" for c in self.calls if c[1] == "install"))

    def test_missing_or_malformed_selection_does_not_start_a_new_installation(self):
        app.STATE.mkdir(mode=0o700)
        path = app.STATE / "selection.json"
        for raw in (None, b"null", b"{}", b"[]", b"{", b'{"owner":"a","owner":"b"}',
                    json.dumps({"options": {"ID": CANARY}, "owner": "a" * 32}).encode()):
            path.unlink(missing_ok=True)
            if raw is not None:
                app.publish(path, data=raw)
            self.args.installation = None
            with self.assertRaisesRegex(app.Failure, "selection.json") as exc:
                app.select(self.args)
            self.assertIsNone(self.args.installation)
            self.assertNotIn(CANARY, str(exc.exception))

    def test_confirmation_cannot_recreate_missing_state_or_mark_unrecorded_success(self):
        args = app.parse_args(self.inputs + ["--apply", "--yes", "--database-admin-dsn-file", str(self.root / "admin")])
        self.enterContext(mock.patch.object(app, "check_host"))
        app.prepare_state(app.select(args)[0])
        saved = self.root / "saved"
        with mock.patch.object(app, "confirm", side_effect=lambda _: app.STATE.rename(saved)):
            with self.assertRaisesRegex(app.Failure, "Installation changed"):
                app.install(args)
        self.assertFalse(app.STATE.exists() or app.TARGETS["codename"].exists())
        saved.rename(app.STATE)
        with mock.patch.object(app, "control_plane", return_value="review"):
            with self.assertRaisesRegex(app.Failure, "startup was not recorded"):
                app.install(args)
        self.assertFalse((app.STATE / "applied").exists())

    def test_no_implicit_confirmation_or_parallel_apply(self):
        args = app.parse_args(self.inputs + ["--database-admin-dsn-file", str(self.root / "admin"), "--apply"])
        self.enterContext(mock.patch.object(app, "check_host"))
        with mock.patch.object(app.sys.stdin, "isatty", return_value=False):
            with self.assertRaisesRegex(app.Failure, "terminal"):
                app.install(args)
        self.assertFalse(app.LOCK.exists() or app.STATE.exists())
        args.yes = True
        app.LOCK.touch(mode=0o600)
        with app.LOCK.open("rb") as held:
            app.fcntl.flock(held, app.fcntl.LOCK_EX)
            with self.assertRaisesRegex(app.Failure, "in progress"):
                app.install(args)
        self.assertFalse(app.STATE.exists())

    def test_atomic_publication_never_replaces_or_publishes_changed_bytes(self):
        path = self.root / "published"
        with self.assertRaisesRegex(app.Failure, "changed"):
            app.publish(path, source=self.root / "trust", sha="0" * 64)
        self.assertFalse(path.exists())
        app.publish(path, data=b"original")
        with self.assertRaises(FileExistsError):
            app.publish(path, data=b"replacement")
        self.assertEqual(app.private(path), b"original")
        self.assertEqual(path.stat().st_nlink, 1)

    def test_refuse_unmanaged_configuration_and_changed_executables(self):
        app.CONFIG.mkdir()
        with self.assertRaisesRegex(app.Failure, "takeover"):
            app.select(self.args)
        hashes = app.verify(self.args)
        target = app.TARGETS["codename-server"]
        target.parent.mkdir()
        target.write_text("pre-existing")
        target.chmod(0o755)
        with self.assertRaisesRegex(app.Failure, "Conflicting"):
            app.install_binaries(self.args, hashes)
        self.assertEqual(target.read_text(), "pre-existing")
        target.unlink()
        target.symlink_to(self.root / "missing")
        with self.assertRaises(app.Failure):
            app.install_binaries(self.args, hashes)

    def test_bundled_credentials_and_binding_survive_retry(self):
        selection, _ = app.select(self.args)
        app.prepare_state(selection)
        password = app.private(app.STATE / "postgres.password")
        app.trusted(app.STATE, directory=True, mode=0o700)
        app.trusted(app.STATE / "data", directory=True, mode=0o711)
        self.assertEqual(app.private(app.STATE / "data/.owner").decode(), selection["owner"])
        self.assertNotIn(password, app.private(app.STATE / "selection.json"))
        self.assertEqual(app.private(app.STATE / "admin.dsn"), app.admin_url(password, 15432))
        app.prepare_state(app.select(self.args)[0])
        self.assertEqual(password, app.private(app.STATE / "postgres.password"))
        self.args.postgres_port += 1
        with self.assertRaises(app.Failure):
            app.select(self.args)

    def test_recover_just_created_container_without_replacing_it(self):
        selection, _ = app.select(self.args)
        app.prepare_state(selection)
        database = app.Postgres(selection)
        image, cid = "sha256:" + "f" * 64, "1" * 64
        network = {"Id": "2" * 64}
        container = {"Id": cid, "Image": image, "State": {"Status": "created"}}
        calls = []

        def docker(*args, **kwargs):
            calls.append(args)
            if args[:2] == ("container", "create"):
                raise app.Failure("interruption before recording container ID")
            if "psql" in args:
                return "180007"
            return ""

        self.enterContext(mock.patch.object(app, "docker", docker))
        self.enterContext(mock.patch.object(database, "inspect", side_effect=[
            (network, None, image), (network, container, image)]))
        self.enterContext(mock.patch.object(database, "resource", return_value=container))
        with self.assertRaisesRegex(app.Failure, "interruption"):
            database.ensure("")
        database.ensure("")
        self.assertEqual(app.private(app.STATE / "container.id").decode(), cid)
        self.assertEqual([args[1] for args in calls], ["create", "start", "exec", "exec"])
        self.assertIn("127.0.0.1:15432:5432", calls[0])
        self.assertIn("POSTGRES_PASSWORD_FILE=/run/secrets/postgres-password", calls[0])
        self.assertNotIn(app.private(app.STATE / "postgres.password").decode(), str(calls))
        self.assertNotIn("POSTGRES_PASSWORD=", str(calls))

    def test_refuse_foreign_or_missing_recorded_docker_resources(self):
        selection, _ = app.select(self.args)
        database = app.Postgres(selection)
        for kind in ("container", "network"):
            with mock.patch.object(app, "docker", return_value=database.name) as command:
                with self.assertRaisesRegex(app.Failure, "Conflicting"):
                    database.resource(kind)
                self.assertEqual(command.call_count, 1)
        app.prepare_state(selection)
        app.publish(app.STATE / "network.id", data=b"a" * 64)
        for response in ({"Id": "a" * 64, "Labels": {}}, {"Id": "b" * 64, "Labels": database.labels}):
            with mock.patch.object(app, "docker", side_effect=[database.name, json.dumps([response])]):
                with self.assertRaisesRegex(app.Failure, "Conflicting"):
                    database.resource("network")
        with mock.patch.object(app, "docker", return_value=""):
            with self.assertRaisesRegex(app.Failure, "Missing recorded"):
                database.resource("network")

    def postgres_archive(self):
        members = {}

        def blob(raw):
            key = app.hashlib.sha256(raw).hexdigest()
            members["blobs/sha256/" + key] = raw
            return {"digest": "sha256:" + key, "size": len(raw)}

        layer = blob(b"layer")
        manifest = blob(json.dumps({"config": blob(b"config"), "layers": [layer]}).encode())
        manifest["platform"] = {"os": "linux", "architecture": "amd64"}
        index = blob(json.dumps({"manifests": [manifest]}).encode())
        self.enterContext(mock.patch.object(app, "PG_DIGEST", index["digest"]))
        members["index.json"] = b'{"manifests":[{"annotations":{"io.containerd.image.name":"unrelated:latest"}}]}'
        members["manifest.json"] = b'[{"RepoTags":["unrelated:latest"]}]'
        blob(b"unrelated")
        return members, "blobs/" + layer["digest"].replace(":", "/")

    def write_postgres_archive(self, members):
        path = self.root / "database.tar"
        with tarfile.open(path, "w") as tar:
            for name, data in members:
                entry = tarfile.TarInfo(name)
                entry.size = len(data)
                tar.addfile(entry, io.BytesIO(data))
        return path

    def test_offline_postgres_rebuilds_only_the_pinned_graph(self):
        members, layer = self.postgres_archive()
        path = self.write_postgres_archive(members.items())
        args = app.parse_args(self.inputs + ["--bundled", "--postgres-archive", str(path)])
        with app.staged_inputs(args):
            staged = args.postgres_archive
            self.assertNotEqual(path, staged)
            path.write_bytes(b"replaced after staging")
            with tarfile.open(staged, "r:") as tar:
                self.assertEqual(len(tar.getmembers()), 6)
                self.assertEqual(tar.extractfile(layer).read(), b"layer")
                top, = json.load(tar.extractfile("index.json"))["manifests"]
                self.assertEqual(top["digest"], app.PG_DIGEST)
                self.assertNotIn("annotations", top)
            self.assertNotIn(b"unrelated", staged.read_bytes())
        self.assertFalse(staged.exists())

    def test_offline_postgres_rejects_different_missing_and_duplicate_content(self):
        members, layer = self.postgres_archive()
        root = "blobs/" + app.PG_DIGEST.replace(":", "/")
        for files in ({**members, layer: b"other"}.items(), {**members, root: b"{}"}.items(),
                      [(k, v) for k, v in members.items() if k != layer],
                      [*members.items(), (layer, b"layer")]):
            path = self.write_postgres_archive(files)
            args = app.parse_args(self.inputs + ["--bundled", "--postgres-archive", str(path)])
            with self.assertRaisesRegex(app.Failure, "PostgreSQL 18.7"):
                with app.staged_inputs(args):
                    self.fail("unverified image was staged")

    def test_offline_postgres_does_not_pull_or_adopt_a_mismatched_import(self):
        selection, _ = app.select(self.args)
        db = app.Postgres(selection, self.root / "postgres.tar")
        with (mock.patch.object(db, "inspect", return_value=(None, None, None)),
              mock.patch.object(db, "image_id", return_value=None),
              mock.patch.object(db, "docker") as docker,
              self.assertRaisesRegex(app.Failure, "pinned PostgreSQL image")):
            db.ensure("")
        docker.assert_called_once_with("image", "load", "--input", str(db.archive), timeout=600)

    def test_offline_image_requires_the_exact_linux_index_without_a_tag(self):
        selection, _ = app.select(self.args)
        db = app.Postgres(selection)
        with mock.patch.object(app, "docker", side_effect=[None, "linux/amd64 " + app.PG_DIGEST]) as docker:
            self.assertEqual(db.image_id(), app.PG_DIGEST)
            self.assertEqual(db.image_ref, app.PG_DIGEST)
            self.assertEqual([c.args[2] for c in docker.call_args_list], [app.IMAGE, app.PG_DIGEST])
        for substitute in ("linux/amd64 sha256:" + "a" * 64, "linux/arm64 " + app.PG_DIGEST):
            with mock.patch.object(app, "docker", side_effect=[None, substitute]):
                with self.assertRaisesRegex(app.Failure, "release pin"):
                    db.image_id()
        with mock.patch.object(app, "docker", side_effect=[None, None]):
            self.assertIsNone(db.image_id())
            self.assertEqual(db.image_ref, app.IMAGE)

    def test_recorded_container_must_keep_private_network_mounts_and_configuration(self):
        selection, _ = app.select(self.args)
        app.prepare_state(selection)
        db = app.Postgres(selection)
        network, cid = "a" * 64, "b" * 64
        app.publish(app.STATE / "network.id", data=network.encode())
        app.publish(app.STATE / "container.id", data=cid.encode())
        info = {
            "Id": cid, "State": {"Status": "running"},
            "Config": {"Labels": db.labels, "Image": app.IMAGE, "Entrypoint": ["docker-entrypoint.sh"],
                       "Cmd": db.command, "Env": db.environment},
            "HostConfig": {"PortBindings": db.binding, "RestartPolicy": {"Name": "unless-stopped"},
                           "NetworkMode": db.name, "Privileged": False},
            "Mounts": [{"Type": "bind", "Source": src, "Destination": dst, "RW": rw}
                       for dst, (src, rw) in db.mounts.items()],
            "NetworkSettings": {"Ports": db.binding, "Networks": {db.name: {"NetworkID": network}}},
        }
        with mock.patch.object(app, "docker", side_effect=[db.name, json.dumps([info])]):
            self.assertEqual(db.resource("container")["Id"], cid)
        for group, field, wrong in (("Config", "Image", "postgres:latest"), ("Config", "Env", []),
                                    ("HostConfig", "Privileged", True), ("HostConfig", "PortBindings", {}),
                                    ("NetworkSettings", "Networks", {db.name: {"NetworkID": "x"}}),
                                    ("NetworkSettings", "Ports", {}), ("Mounts", 1, info["Mounts"][0])):
            with self.subTest(field=field):
                changed = copy.deepcopy(info)
                changed[group][field] = wrong
                with mock.patch.object(app, "docker", side_effect=[db.name, json.dumps([changed])]):
                    with self.assertRaises(app.Failure):
                        db.resource("container")


if __name__ == "__main__":
    unittest.main()
