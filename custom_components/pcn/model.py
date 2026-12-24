"""Wire types of the pcn API and what is derived from them. Plain Python, no Home Assistant imports.

Field names follow the json tags in api/types.go. Durations arrive as Go duration strings
("1m30s"), sizes as integers, times as RFC 3339.
"""

from __future__ import annotations

import re
from collections import OrderedDict
from collections.abc import Iterable, Mapping
from dataclasses import dataclass, field
from datetime import datetime
from typing import Any

from .const import EVENT_JOB_FAILED, EVENT_JOB_FINISHED, EVENT_SURFACE_CHANGED, ROLE_AGENT

STATE_OFFLINE = "offline"
STATE_PAUSED = "paused"
STATE_BLOCKED = "blocked"
STATE_RUNNING = "running"
STATE_IDLE = "idle"
DEVICE_STATES = [STATE_OFFLINE, STATE_PAUSED, STATE_BLOCKED, STATE_RUNNING, STATE_IDLE]

JOB_SUCCEEDED = "succeeded"
# "lost" is terminal too: the device disappeared too often to keep retrying.
JOB_FAILURES = frozenset({"failed", "timed_out", "cancelled", "lost"})
JOB_TERMINAL = JOB_FAILURES | {JOB_SUCCEEDED}

_DURATION_PART = re.compile(r"(\d+(?:\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h)")
_DURATION_UNIT = {
    "ns": 1e-9,
    "us": 1e-6,
    "µs": 1e-6,
    "μs": 1e-6,
    "ms": 1e-3,
    "s": 1.0,
    "m": 60.0,
    "h": 3600.0,
}


def parse_duration(value: Any) -> float | None:
    """Return the seconds of a Go duration string such as "1h2m3.5s", or None."""
    if value is None or value == "":
        return None
    if isinstance(value, (int, float)):
        return float(value) / 1e9  # time.Duration as nanoseconds
    text = str(value).strip()
    sign = -1.0 if text.startswith("-") else 1.0
    text = text.lstrip("+-")
    if text == "0":
        return 0.0
    total = 0.0
    pos = 0
    for match in _DURATION_PART.finditer(text):
        if match.start() != pos:
            return None
        total += float(match.group(1)) * _DURATION_UNIT[match.group(2)]
        pos = match.end()
    if pos != len(text) or pos == 0:
        return None
    return sign * total


def parse_time(value: Any) -> datetime | None:
    """Return an aware datetime of an RFC 3339 string, or None for empty and zero times."""
    if not value or not isinstance(value, str) or value.startswith("0001-01-01"):
        return None
    try:
        return datetime.fromisoformat(value)
    except ValueError:
        return None


def _int(value: Any, default: int = 0) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


def _float(value: Any, default: float = 0.0) -> float:
    try:
        return float(value)
    except (TypeError, ValueError):
        return default


def _strs(value: Any) -> tuple[str, ...]:
    if not isinstance(value, list):
        return ()
    return tuple(str(v) for v in value)


@dataclass(frozen=True, slots=True)
class Wake:
    """How the hub wakes a device; absent when it cannot."""

    auto: bool = False
    boot_time: float | None = None
    by_hub: bool = False
    idle_off: float | None = None
    last_wake: datetime | None = None
    paused_until: datetime | None = None

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> Wake:
        return cls(
            auto=bool(data.get("auto", False)),
            boot_time=parse_duration(data.get("boot_time")),
            by_hub=bool(data.get("by_hub", False)),
            idle_off=parse_duration(data.get("idle_off")),
            last_wake=parse_time(data.get("last_wake")),
            paused_until=parse_time(data.get("paused_until")),
        )


@dataclass(frozen=True, slots=True)
class Extension:
    """Until when a device computes although something may pause it meanwhile."""

    until: datetime
    by: str = ""
    # The pause that takes over then; empty when the device just carries on.
    then: str = ""

    @classmethod
    def from_json(cls, data: Any) -> Extension | None:
        until = parse_time(data.get("until")) if isinstance(data, Mapping) else None
        if until is None:
            return None
        return cls(until=until, by=str(data.get("by") or ""), then=str(data.get("then") or ""))


@dataclass(frozen=True, slots=True)
class Load:
    cpu_percent: float = 0.0
    mem_free: int = 0
    mem_total: int = 0
    disk_free: int = 0
    cache_used: int = 0

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> Load:
        return cls(
            cpu_percent=_float(data.get("cpu_percent")),
            mem_free=_int(data.get("mem_free")),
            mem_total=_int(data.get("mem_total")),
            disk_free=_int(data.get("disk_free")),
            cache_used=_int(data.get("cache_used")),
        )


def derive_state(online: bool, paused: str, blocked: str, running: Iterable[str]) -> str:
    """Collapse a device's flags into one state, the first that applies wins."""
    if not online:
        return STATE_OFFLINE
    if paused:
        return STATE_PAUSED
    if blocked:
        return STATE_BLOCKED
    if any(True for _ in running):
        return STATE_RUNNING
    return STATE_IDLE


@dataclass(frozen=True, slots=True)
class Device:
    name: str
    roles: tuple[str, ...] = ()
    tags: tuple[str, ...] = ()
    os: str = ""
    arch: str = ""
    runtime: str = ""
    online: bool = False
    paused: str = ""
    extension: Extension | None = None
    isolated: bool = False
    blocked: str = ""
    max_jobs: int = 0
    load: Load = field(default_factory=Load)
    running: tuple[str, ...] = ()
    version: str = ""
    score: float = 0.0
    last_seen: datetime | None = None
    wake: Wake | None = None

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> Device:
        wake = data.get("wake")
        limits = data.get("limits") or {}
        return cls(
            name=str(data.get("name", "")),
            roles=_strs(data.get("roles")),
            tags=_strs(data.get("tags")),
            os=str(data.get("os") or ""),
            arch=str(data.get("arch") or ""),
            runtime=str(data.get("runtime") or ""),
            online=bool(data.get("online", False)),
            paused=str(data.get("paused") or ""),
            extension=Extension.from_json(data.get("extension")),
            isolated=bool(data.get("isolated", False)),
            blocked=str(data.get("blocked") or ""),
            max_jobs=_int(limits.get("max_jobs")) if isinstance(limits, Mapping) else 0,
            load=Load.from_json(data.get("load") or {}),
            running=_strs(data.get("running")),
            version=str(data.get("version") or ""),
            score=_float(data.get("score")),
            last_seen=parse_time(data.get("last_seen")),
            wake=Wake.from_json(wake) if isinstance(wake, Mapping) else None,
        )

    @property
    def pause_asked(self) -> str:
        """The pause that was asked for, also while an extension keeps it waiting."""
        return self.paused or (self.extension.then if self.extension else "")

    @property
    def is_agent(self) -> bool:
        return ROLE_AGENT in self.roles

    @property
    def state(self) -> str:
        return derive_state(self.online, self.paused, self.blocked, self.running)


@dataclass(frozen=True, slots=True)
class Job:
    id: str
    project: str = ""
    name: str = ""
    kind: str = ""
    shard: int = 0
    shards: int = 0
    state: str = ""
    device: str = ""
    attempt: int = 0
    exit_code: int | None = None
    error: str = ""
    submitted_by: str = ""
    created: datetime | None = None
    started: datetime | None = None
    finished: datetime | None = None

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> Job:
        spec = data.get("spec") or {}
        exit_code = data.get("exit_code")
        return cls(
            id=str(data.get("id", "")),
            project=str(spec.get("project") or ""),
            name=str(spec.get("name") or ""),
            kind=str(spec.get("kind") or ""),
            shard=_int(spec.get("shard")),
            shards=_int(spec.get("shards")),
            state=str(data.get("state") or ""),
            device=str(data.get("device") or ""),
            attempt=_int(data.get("attempt")),
            exit_code=_int(exit_code) if exit_code is not None else None,
            error=str(data.get("error") or ""),
            submitted_by=str(data.get("submitted_by") or ""),
            created=parse_time(data.get("created")),
            started=parse_time(data.get("started")),
            finished=parse_time(data.get("finished")),
        )

    @property
    def label(self) -> str:
        """The job name, with the part for a split job ("api 2/4"), like JobSpec.Label."""
        if self.shards > 1 and self.shard > 0:
            return f"{self.name} {self.shard}/{self.shards}"
        return self.name

    @property
    def title(self) -> str:
        """project/label, as shown in the current job sensor."""
        return f"{self.project}/{self.label}" if self.project else self.label

    @property
    def terminal(self) -> bool:
        return self.state in JOB_TERMINAL

    @property
    def duration(self) -> float | None:
        """Seconds from start to finish, None for a job that never started."""
        if self.started is None or self.finished is None:
            return None
        return max(0.0, (self.finished - self.started).total_seconds())


@dataclass(frozen=True, slots=True)
class Health:
    version: str = ""
    queued: int = 0
    running: int = 0
    blobs_used: int = 0
    blob_quota: int = 0

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> Health:
        return cls(
            version=str(data.get("version") or ""),
            queued=_int(data.get("queued")),
            running=_int(data.get("running")),
            blobs_used=_int(data.get("blobs_used")),
            blob_quota=_int(data.get("blob_quota")),
        )


def _ports(value: Any) -> tuple[int, ...]:
    if not isinstance(value, list):
        return ()
    return tuple(
        p for p in value if isinstance(p, int) and not isinstance(p, bool) and 0 < p < 65536
    )


@dataclass(frozen=True, slots=True)
class SurfaceAddress:
    ip: str
    open: tuple[int, ...] = ()
    unexpected: tuple[int, ...] = ()
    missing: tuple[int, ...] = ()
    # Why the address was not checked, e.g. no IPv6 route.
    error: str = ""

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> SurfaceAddress:
        return cls(
            ip=str(data.get("ip") or ""),
            open=_ports(data.get("open")),
            unexpected=_ports(data.get("unexpected")),
            missing=_ports(data.get("missing")),
            error=str(data.get("error") or ""),
        )


@dataclass(frozen=True, slots=True)
class SurfaceTarget:
    name: str
    checked_from: str = ""
    expect: tuple[int, ...] = ()
    addresses: tuple[SurfaceAddress, ...] = ()
    error: str = ""

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> SurfaceTarget:
        addresses = data.get("addresses")
        return cls(
            name=str(data.get("name") or ""),
            checked_from=str(data.get("from") or ""),
            expect=_ports(data.get("expect")),
            addresses=tuple(
                SurfaceAddress.from_json(a)
                for a in (addresses if isinstance(addresses, list) else [])
                if isinstance(a, Mapping)
            ),
            error=str(data.get("error") or ""),
        )


@dataclass(frozen=True, slots=True)
class SurfaceReport:
    """The hub's last check of which ports are open to the internet."""

    checked: datetime | None = None
    next: datetime | None = None
    running: bool = False
    targets: tuple[SurfaceTarget, ...] = ()
    devices: tuple[str, ...] = ()
    changes: tuple[str, ...] = ()
    unexpected: int = 0

    @classmethod
    def from_json(cls, data: Mapping[str, Any]) -> SurfaceReport:
        targets = data.get("targets")
        changes = data.get("changes")
        return cls(
            checked=parse_time(data.get("checked")),
            next=parse_time(data.get("next")),
            running=bool(data.get("running")),
            targets=tuple(
                SurfaceTarget.from_json(t)
                for t in (targets if isinstance(targets, list) else [])
                if isinstance(t, Mapping)
            ),
            devices=_strs(data.get("devices")),
            changes=tuple(str(c) for c in changes) if isinstance(changes, list) else (),
            unexpected=_int(data.get("unexpected")),
        )

    @property
    def failed(self) -> list[str]:
        """Targets whose last check did not work."""
        return [t.name for t in self.targets if t.error]

    @property
    def problem(self) -> bool:
        return self.unexpected > 0 or bool(self.failed)

    def attributes(self) -> dict[str, Any]:
        return {
            "checked": self.checked.isoformat() if self.checked else None,
            "next_check": self.next.isoformat() if self.next else None,
            "checking": self.running,
            "changes": list(self.changes),
            "devices": list(self.devices),
            "failed": self.failed,
            "targets": {
                t.name: {
                    "from": t.checked_from,
                    "expected": list(t.expect),
                    "error": t.error or None,
                    "open": {a.ip: list(a.open) for a in t.addresses if not a.error},
                    "not_checked": {a.ip: a.error for a in t.addresses if a.error},
                    "unexpected": {a.ip: list(a.unexpected) for a in t.addresses if a.unexpected},
                }
                for t in self.targets
            },
        }


def surface_event(report: SurfaceReport) -> tuple[str, dict[str, Any]]:
    return EVENT_SURFACE_CHANGED, {
        "checked": report.checked.isoformat() if report.checked else None,
        "changes": list(report.changes),
        "message": "\n".join(report.changes),
        "unexpected": report.unexpected,
        "failed": report.failed,
    }


class SurfaceWatch:
    """Fires once per new check that changed something. The first report after start only sets
    the baseline, so a restart of Home Assistant does not repeat old news."""

    def __init__(self) -> None:
        self._primed = False
        self._checked: datetime | None = None

    def update(self, report: SurfaceReport | None) -> list[tuple[str, dict[str, Any]]]:
        if report is None:
            return []
        out: list[tuple[str, dict[str, Any]]] = []
        if (
            self._primed
            and report.checked is not None
            and report.checked != self._checked
            and report.changes
        ):
            out.append(surface_event(report))
        self._primed = True
        if report.checked is not None:
            self._checked = report.checked
        return out


@dataclass(frozen=True, slots=True)
class Enrollment:
    """Everything the integration stores after joining the hub."""

    url: str
    fingerprint: str
    name: str
    cert_pem: str
    key_pem: str
    ca_pem: str
    roles: tuple[str, ...]


@dataclass(slots=True)
class Snapshot:
    """One poll of the hub."""

    devices: dict[str, Device]
    jobs: list[Job]
    health: Health | None
    # Jobs by ID: the recent list, all active jobs and jobs looked up one by one.
    jobs_by_id: dict[str, Job]
    # None when the hub has no attack surface report (an older hub).
    surface: SurfaceReport | None = None

    def current_job(self, device: Device) -> Job | None:
        """The first running job of a device that is known."""
        for job_id in device.running:
            if job := self.jobs_by_id.get(job_id):
                return job
        return None

    @property
    def agents(self) -> list[Device]:
        return [d for d in self.devices.values() if d.is_agent]

    @property
    def online_agents(self) -> int:
        return sum(1 for d in self.agents if d.online)

    @property
    def queued(self) -> int:
        if self.health is not None:
            return self.health.queued
        return sum(1 for j in self.jobs if j.state == "queued")

    @property
    def running(self) -> int:
        if self.health is not None:
            return self.health.running
        return sum(1 for j in self.jobs if j.state in ("assigned", "running"))


def _finish_key(job: Job) -> float:
    when = job.finished or job.created
    return when.timestamp() if when else 0.0


def job_event(job: Job) -> tuple[str, dict[str, Any]]:
    """Event type and data for a job that reached a terminal state."""
    event = EVENT_JOB_FINISHED if job.state == JOB_SUCCEEDED else EVENT_JOB_FAILED
    return event, {
        "id": job.id,
        "project": job.project,
        "job": job.name,
        "label": job.label,
        "device": job.device,
        "state": job.state,
        "exit_code": job.exit_code,
        "duration": job.duration,
        "error": job.error,
    }


class JobTracker:
    """Turns successive job lists into finish events.

    The first list only records what is already terminal, so nothing fires for jobs that ended
    before Home Assistant started. Reported IDs are kept in a bounded LRU, larger than the polled
    window, so a job that drops out of the list and shows up again does not fire twice. Jobs seen
    queued or running stay open until they are seen in a final state; missing() lists those that
    no longer show up in the polled lists, so the caller can look them up one by one.
    """

    def __init__(self, capacity: int = 2000) -> None:
        self._reported: OrderedDict[str, None] = OrderedDict()
        self._open: set[str] = set()
        self._capacity = capacity
        self._primed = False

    @property
    def primed(self) -> bool:
        return self._primed

    def _remember(self, job_id: str) -> None:
        self._reported[job_id] = None
        self._reported.move_to_end(job_id)
        while len(self._reported) > self._capacity:
            self._reported.popitem(last=False)

    def update(self, jobs: Iterable[Job]) -> list[tuple[str, dict[str, Any]]]:
        """Return the events for jobs that became terminal since the last call, oldest first."""
        fresh: list[Job] = []
        for job in jobs:
            if not job.id:
                continue
            if not job.terminal:
                self._open.add(job.id)
                continue
            self._open.discard(job.id)
            if job.id in self._reported:
                self._reported.move_to_end(job.id)
                continue
            self._remember(job.id)
            fresh.append(job)
        primed, self._primed = self._primed, True
        if not primed:
            return []
        fresh.sort(key=_finish_key)
        return [job_event(job) for job in fresh]

    def missing(self, seen: Iterable[str]) -> list[str]:
        """Open jobs that are not in `seen`: they ended or dropped out of the polled lists."""
        return sorted(self._open.difference(seen))

    def forget(self, job_id: str) -> None:
        """Stop following a job the hub no longer knows."""
        self._open.discard(job_id)


def merge_jobs(*lists: Iterable[Job]) -> dict[str, Job]:
    """Jobs by ID from several lists; a final state wins over an earlier one from another list."""
    out: dict[str, Job] = {}
    for jobs in lists:
        for job in jobs:
            cur = out.get(job.id)
            if cur is None or (job.terminal and not cur.terminal):
                out[job.id] = job
    return out


def parse_devices(data: Any) -> dict[str, Device]:
    if not isinstance(data, list):
        return {}
    devices = (Device.from_json(d) for d in data if isinstance(d, Mapping))
    return {d.name: d for d in devices if d.name}


def parse_jobs(data: Any) -> list[Job]:
    if not isinstance(data, list):
        return []
    return [Job.from_json(j) for j in data if isinstance(j, Mapping) and j.get("id")]
