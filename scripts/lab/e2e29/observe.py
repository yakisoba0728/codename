"""External management and data-plane observations. Nothing here runs in the guest."""

import getpass
import hashlib
import http.client
import json
from pathlib import Path
import re
import shlex
import socket
import ssl
import time
import uuid

from vm import Failed, require


def uid(value):
    require(str(uuid.UUID(value)) == value and uuid.UUID(value).int, "invalid UID")
    return value


def inputs(root):
    values = json.loads((root / "request.json").read_text())
    ids = {"org", "project", "environment", "git_app", "oci_app", "build_pool"}
    require(values.keys() == ids | {"source_sha", "digest", "host"}, "incomplete or unexpected input")
    for key in ids:
        uid(values[key])
    require(values["git_app"] != values["oci_app"], "Git and OCI apps must be distinct")
    require(re.fullmatch("[0-9a-f]{40}", values["source_sha"]) and int(values["source_sha"], 16),
            "invalid Git SHA")
    require(re.fullmatch("sha256:[0-9a-f]{64}", values["digest"]), "invalid OCI digest")
    host = values["host"]
    require(len(host) <= 253 and "." in host and not host.split(".")[-1].isdigit() and
            all(re.fullmatch("[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?", label)
                for label in host.split(".")), "expected a route DNS name")
    return values


def git_observation(root, cfg, earliest, latest):
    # The worker cannot persist a rejected head. Match the external lab's
    # sanitized poll response to this run, the requested SHA and the DB fence.
    event = json.loads((root / "git-response.json").read_text())
    require(event.keys() == {"repository_id", "ref", "status", "sha", "time_ns"} and
            event["status"] == 200 and event["sha"] == cfg["source_sha"] and
            re.fullmatch("[0-9]{1,20}", event["repository_id"]) and
            re.fullmatch("refs/heads/[a-zA-Z0-9._/-]{1,244}", event["ref"]) and
            type(event["time_ns"]) is int and earliest <= event["time_ns"] <= latest,
            "missing or stale Git lab observation")
    return event


def tls(port, name, ca, path, method="GET", headers=None, body=None):
    # Connect directly. Never follow redirects, inherit HTTP proxies, or add system trust roots.
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    context.minimum_version = ssl.TLSVersion.TLSv1_2
    context.load_verify_locations(cafile=str(ca))
    with socket.create_connection(("127.0.0.1", port), timeout=8) as raw:
        with context.wrap_socket(raw, server_hostname=name) as sock:
            leaf = hashlib.sha256(sock.getpeercert(True)).hexdigest()
            client = http.client.HTTPConnection(name)
            client.sock = sock
            client.request(method, path, body, {"Host": name, **(headers or {})})
            response = client.getresponse()
            data = response.read(1_048_577)
            if len(data) > 1_048_576:
                raise Failed("oversized HTTP response")
            return response.status, response.headers, data, leaf


class API:
    def __init__(self, port, ca):
        self.port, self.ca, self.token = port, ca, None

    def request(self, path, body=None, expected=200, extra=None):
        headers = {"Host": "127.0.0.1:7400", **(extra or {})}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        if body is not None:
            headers["Content-Type"] = "application/json"
            headers["Idempotency-Key"] = "e2e29-" + uuid.uuid4().hex
        status, reply, data, _ = tls(self.port, "127.0.0.1", self.ca, "/api/v1/" + path,
                                     "GET" if body is None else "POST", headers,
                                     None if body is None else json.dumps(body).encode())
        if status != expected:
            raise Failed(f"management HTTP {status}, expected {expected}")
        return json.loads(data), reply

    def login(self):
        challenge, _ = self.request("auth/login", {"account": input("Account: "),
                                                   "password": getpass.getpass("Password: ")})
        result, _ = self.request("auth/login/verify", {"challengeToken": challenge["challengeToken"],
                                                       "totp": getpass.getpass("TOTP: ")})
        self.token = result["sessionToken"]
        require(self.token, "no management session")


def sql(guest, filename, **values):
    # psql variables are SQL-quoted by :'name'. No request value becomes SQL text.
    flags = shlex.join(["-v" + key + "=" + value for key, value in values.items()])
    statement = Path(__file__).with_name(filename).read_bytes()
    result = guest.remote("sudo -n docker exec -i -u postgres -e PGOPTIONS=-cdefault_transaction_read_only=on "
                          f"codename-pg-{guest.id} psql -XqAtw -vON_ERROR_STOP=1 -d codename " + flags,
                          input=statement, timeout=15)
    return json.loads(result)


def check_build(status, problem, request_id):
    hint = re.search(r"(?<![\d.])2\s+GiB\s*이상", problem.get("detail", ""))
    if not (status == 422 and problem.get("status") == 422 and problem.get("code") == "E-RUN-002"
            and hint and request_id and problem.get("requestId") == request_id
            and "operationRef" not in problem):
        raise Failed("missing pre-admission E-RUN-002 or 2 GiB minimum")
    return {"status": 422, "code": "E-RUN-002", "minimum": "2 GiB 이상", "request_id": uid(request_id)}


def check_effects(row):
    require(row["git_lookup"] is True and row["pool"] is True, "Git lookup or build pool not observed")
    for name in ("plans", "operations", "run_build"):
        require(type(row[name]) is int and row[name] >= 0, "invalid SQL counter")
        if row[name]:
            raise Failed("Git request had deployment effects")


def application(api, cfg, key):
    app = cfg[key]
    path = ("organizations/{org}/projects/{project}/environments/{environment}/applications/"
            .format(**cfg) + app)
    item, _ = api.request(path)
    meta = item["metadata"]
    require(meta["uid"] == app and all(meta[k] == cfg[k] for k in ("org", "project", "environment")),
            "unexpected application scope")
    require(type(meta["generation"]) is int and meta["generation"] > 0, "missing generation")
    return path + "/releases/plan", meta["generation"]


def deploy(api, cfg, result):
    path, generation = application(api, cfg, "oci_app")
    plan, headers = api.request(path, {"baseGeneration": generation, "oci": {"digest": cfg["digest"]}}, 201)
    plan_id = uid(plan["metadata"]["uid"])
    require(plan["spec"]["subjectRef"]["uid"] == cfg["oci_app"] and
            headers["ETag"] == '"' + plan["status"]["digest"] + '"' and
            plan["status"]["baseGeneration"] == generation, "OCI plan mismatch")
    result["plan"] = plan_id
    accepted, _ = api.request("change-plans/" + plan_id + "/apply", {}, 202,
                              {"If-Match": headers["ETag"]})
    op = result["operation"] = uid(accepted["metadata"]["uid"])
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        current, _ = api.request("operations/" + op)
        require(current["metadata"]["uid"] == op, "unexpected operation")
        phase = current["status"]["phase"]
        if time.monotonic() >= deadline:
            break
        if phase == "Succeeded":
            return op
        if phase in {"Held", "Failed", "PartiallyApplied", "Cancelled"}:
            raise Failed("OCI operation did not succeed")
        time.sleep(0.25)
    raise Failed("OCI operation exceeded three minutes")


def edge(guest, cfg, marker, app, records):
    guest.machine()  # Query this QEMU again. Never take an observer port from handoff data.
    expected = {"Build": "codename-revision-fixture-v2", "Marker": marker, "Instance": app["hostname"]}
    for _ in range(20):
        started = time.monotonic_ns()
        try:
            status, headers, _, leaf = tls(guest.edge_port, cfg["host"], guest.root / "edge-ca.pem", "/")
        except (OSError, http.client.HTTPException) as exc:
            records.append({"start_ns": started, "duration_ns": time.monotonic_ns() - started,
                            "error": type(exc).__name__})
            raise Failed("external HTTPS connection or certificate failure") from exc
        matched = all(headers.get_all("X-Codename-Fixture-" + name) == [value]
                      for name, value in expected.items())
        records.append({"start_ns": started, "duration_ns": time.monotonic_ns() - started,
                        "status": status, "matched": matched, "leaf_sha256": leaf})
        if status != 200 or not matched:
            raise Failed("unexpected external HTTPS response or revision")
        time.sleep(0.25)
    guest.machine()


def observe(guest, api, cfg, marker, sample, result):
    started = time.monotonic()
    access, _ = api.request("access")
    require(access["isolationProfile"] == "evaluation" and access["adminMfaConfigured"] is True,
            "not an initialized evaluation profile")
    result.update(inputs=cfg, marker=marker, https=[], effects={})
    before = sample("before")
    require(not any(c["kind"] == "app" for c in before["containers"]), "app already running")
    path, generation = application(api, cfg, "git_app")

    def effects(phase):
        event = result["git_response"]
        row = sql(guest, "effects.sql", **cfg, repository_id=event["repository_id"], ref=event["ref"])
        result["effects"][phase] = row
        check_effects(row)

    effects("before")
    try:
        problem, reply = api.request(path, {"baseGeneration": generation,
                                           "git": {"sourceSha": cfg["source_sha"],
                                                   "buildPoolRef": cfg["build_pool"]}}, 422)
        result["build"] = check_build(422, problem, reply["X-Request-Id"])
    finally:
        effects("after")
    op = deploy(api, cfg, result)
    serving = sample("serving")
    [app] = [c for c in serving["containers"] if c["kind"] == "app"]
    require(app["pinned"] and app["digest"] == cfg["digest"][7:] and
            app["application"] == cfg["oci_app"] and app["organization"] == cfg["org"] and
            app["installation"] == guest.id and app["environment"] == cfg["environment"] and
            app["target"] == serving["targets"]["workload"] and
            re.fullmatch("[a-z0-9-]{1,63}", app["hostname"]), "unrelated Docker container")
    result["revision"] = uid(app["revision"])
    route = sql(guest, "serving.sql", **cfg, **serving["targets"], operation=op, plan=result["plan"],
                revision=app["revision"])
    if route is not True:
        raise Failed("no signed route receipt for the approved, serving OCI revision")
    result["route_receipt"] = True
    result["instance"] = app["hostname"]
    edge(guest, cfg, marker, app, result["https"])
    effects("final")
    final = sample("final")
    require(app in final["containers"] and final["targets"] == before["targets"] == serving["targets"],
            "serving instance or agents changed")
    result["duration_seconds"] = time.monotonic() - started
    if result["duration_seconds"] > 600:
        raise Failed("external observation exceeded ten minutes")
