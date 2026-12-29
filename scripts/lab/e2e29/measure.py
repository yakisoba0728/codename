"""Keep raw observations and invalidate gaps, reboot, clock reversal or the wrong assembly."""

from datetime import datetime, timezone
import json
import threading
import time

from vm import Failed, require


def utc(ns):
    return datetime.fromtimestamp(ns / 1e9, timezone.utc).isoformat()


class Clock:
    def __init__(self):
        self.lock = threading.Lock()
        self.previous = (0, 0)
        self.regression = None
        self.stop = threading.Event()
        self.thread = threading.Thread(target=self.watch)

    def tick(self):
        with self.lock:
            now = time.time_ns(), time.monotonic_ns()
            if now[0] < self.previous[0] or now[1] < self.previous[1]:
                self.regression = [self.previous, now]
            self.previous = now
            return now

    def watch(self):
        while not self.stop.wait(0.05):
            self.tick()


def validate(row, previous, base, candidate):
    require(row["uuid"] == base["uuid"] and row["boot"] == base["boot"], "guest changed or rebooted")
    require(row["mem_total_kib"] == base["mem_total_kib"] and 0 < row["mem_total_kib"] <= 1024**2
            and 0 <= row["available_kib"] <= row["mem_total_kib"], "inconsistent guest memory")
    require(row["swap_kib"] == 0 and row["vcpus"] == 2, "swap enabled or vCPU count changed")
    if previous:
        require(row["guest_time_ns"] >= previous["guest_time_ns"]
                and row["guest_mono_ns"] > previous["guest_mono_ns"], "guest clock reversed")
    require(not row["flags"] and set(row["system"]) <= set(base["system"]),
            "unexpected guest process or configuration")
    if row["oom_kill"] != 0:
        raise Failed("kernel OOM kill")
    phase = row["phase"]
    if phase == "boot":
        require(not row["pids"], "base image contains a running installation")
        return
    roles = ["api", "gateway", "worker", "signer"]
    if phase != "install":
        roles += ["workload", "edge"]
    for role in roles + ["dockerd"]:
        require(row["pids"].get(role) == 1, "missing or duplicate " + role)
    for role in roles + ["postgres", "dockerd", "containerd"]:
        require(row["rss_kib"].get(role, 0) > 0, "no RSS evidence for " + role)
    db = [c for c in row["containers"] if c["kind"] == "db"]
    require(len(db) == 1 and db[0]["default"] and candidate["postgres"] in db[0]["digests"],
            "unexpected PostgreSQL image or settings")
    for container in row["containers"]:
        kind = container["kind"]
        require(kind in ("db", "app", "traefik", "uplink"), "extra guest container")
        if kind in ("traefik", "uplink"):
            require(set(candidate[kind]).intersection(container["digests"]), "unapproved " + kind)
    if phase != "install":
        require(row["rss_kib"].get("traefik", 0) > 0, "missing edge listener")
    if phase in ("serving", "final"):
        require(row["rss_kib"].get("app", 0) > 0, "missing application RSS")
        apps = [c for c in row["containers"] if c["kind"] == "app"]
        require(len(apps) == 1 and all(c["app"] == apps[0]["id"] for c in row["containers"]
                                      if c["kind"] == "uplink"), "wrong app or uplink")


class Samples:
    def __init__(self, guest, clock, path, report):
        self.guest, self.clock, self.path, self.report = guest, clock, path, report
        self.lock = threading.Lock()
        self.stop = threading.Event()
        self.error = None
        self.base = self.previous = None
        self.thread = threading.Thread(target=self.monitor)
        report["samples"] = 0
        report["peak_rss_kib"] = {}

    def take(self, phase):
        with self.lock:
            if self.error:
                raise self.error
            row = self.guest.sample(phase)
            row["observer_ns"], row["observer_mono_ns"] = self.clock.tick()
            with self.path.open("a", encoding="utf-8") as out:
                print(json.dumps(row, separators=(",", ":")), file=out)
            self.report["samples"] += 1
            self.report["oom_kill"] = row["oom_kill"]
            if phase == "boot":
                self.base = row
                require(row["uuid"] == self.guest.id, "not the new VM")
                self.report["guest"] = {k: row[k] for k in ("boot", "uuid", "kernel", "vcpus",
                                                            "mem_total_kib", "swap_kib")}
            if row["available_kib"] < self.report.get("min_available_kib", 1024**2 + 1):
                self.report.update(min_available_kib=row["available_kib"], min_at=self.report["samples"],
                                   rss_at_min_kib=row["rss_kib"])
            peaks = self.report["peak_rss_kib"]
            for name, value in row["rss_kib"].items():
                peaks[name] = max(peaks.get(name, 0), value)
            require(self.clock.regression is None, "observer clock reversed")
            validate(row, self.previous, self.base, self.report.get("candidate"))
            self.previous = row
            return row

    def monitor(self):
        try:
            while not self.stop.is_set():
                self.take("during")
                self.stop.wait(1)
        except Exception as exc:
            self.error = exc

    def finish(self):
        self.stop.set()
        if self.thread.ident is not None:
            self.thread.join()
        if self.error:
            raise self.error
