from __future__ import annotations

from datetime import UTC, datetime, timedelta
from typing import Any

import pytest
from pcnlib.model import (
    DEVICE_STATES,
    Job,
    JobTracker,
    Snapshot,
    derive_state,
    merge_jobs,
    parse_devices,
    parse_duration,
    parse_jobs,
    parse_time,
)

T0 = datetime(2026, 12, 17, 10, 0, tzinfo=UTC)


def iso(dt: datetime) -> str:
    return dt.isoformat().replace("+00:00", "Z")


def job(job_id: str, state: str, **kw: Any) -> dict[str, Any]:
    data: dict[str, Any] = {
        "id": job_id,
        "spec": {
            "project": kw.pop("project", "shop"),
            "name": kw.pop("name", "api-tests"),
            "kind": "test",
        },
        "state": state,
        "attempt": 1,
        "lease_gen": 1,
        "submitted_by": "laptop",
        "created": iso(kw.pop("created", T0)),
    }
    data.update(kw)
    return data


@pytest.mark.parametrize(
    ("text", "seconds"),
    [
        ("0s", 0.0),
        ("0", 0.0),
        ("1m30s", 90.0),
        ("1h0m0s", 3600.0),
        ("15m0s", 900.0),
        ("1.5s", 1.5),
        ("500ms", 0.5),
        ("2h45m3.25s", 9903.25),
        ("-5s", -5.0),
        ("", None),
        (None, None),
        ("abc", None),
        ("5x", None),
    ],
)
def test_parse_duration(text: str | None, seconds: float | None) -> None:
    assert parse_duration(text) == seconds


def test_parse_time() -> None:
    assert parse_time("2026-12-17T10:00:00.123456789Z") == datetime(
        2026, 12, 17, 10, 0, 0, 123456, tzinfo=UTC
    )
    assert parse_time("0001-01-01T00:00:00Z") is None
    assert parse_time("") is None
    assert parse_time("nonsense") is None


@pytest.mark.parametrize(
    ("online", "paused", "blocked", "running", "state"),
    [
        (False, "now", "gaming", ["j1"], "offline"),
        (True, "after-job", "gaming", ["j1"], "paused"),
        (True, "", "on battery", ["j1"], "blocked"),
        (True, "", "", ["j1"], "running"),
        (True, "", "", [], "idle"),
    ],
)
def test_derive_state(
    online: bool, paused: str, blocked: str, running: list[str], state: str
) -> None:
    assert derive_state(online, paused, blocked, running) == state
    assert state in DEVICE_STATES


def test_device_from_go_json() -> None:
    devices = parse_devices(
        [
            {
                "name": "pc",
                "roles": ["agent"],
                "tags": ["gpu"],
                "os": "linux",
                "arch": "amd64",
                "online": True,
                "isolated": True,
                "limits": {"max_jobs": 2, "cpus": 8, "memory": 17179869184, "gpu": True},
                "load": {
                    "cpu_percent": 42.5,
                    "mem_free": 1,
                    "mem_total": 2,
                    "disk_free": 3,
                    "cache_used": 4,
                },
                "running": ["j1"],
                "version": "0.4.0",
                "last_seen": "2026-12-17T10:00:00.5Z",
                "wake": {
                    "auto": True,
                    "boot_time": "1m30s",
                    "idle_off": "15m0s",
                    "last_wake": "2026-12-17T09:00:00Z",
                },
            },
            {
                "name": "homeassistant",
                "roles": ["observer"],
                "online": False,
                "isolated": False,
                "limits": {"max_jobs": 0, "cpus": 0, "memory": 0, "gpu": False},
                "load": {
                    "cpu_percent": 0,
                    "mem_free": 0,
                    "mem_total": 0,
                    "disk_free": 0,
                    "cache_used": 0,
                },
            },
            "garbage",
        ]
    )
    pc = devices["pc"]
    assert pc.is_agent and pc.state == "running" and pc.max_jobs == 2
    assert pc.load.cpu_percent == 42.5
    assert (
        pc.wake is not None and pc.wake.auto and pc.wake.boot_time == 90 and pc.wake.idle_off == 900
    )
    assert pc.wake.by_hub is False
    assert not devices["homeassistant"].is_agent
    assert devices["homeassistant"].wake is None
    assert devices["homeassistant"].state == "offline"


def test_job_fields_and_snapshot() -> None:
    jobs = parse_jobs(
        [
            job("j2", "running", device="pc", started=iso(T0)),
            job(
                "j1",
                "succeeded",
                device="pc",
                exit_code=0,
                started=iso(T0),
                finished=iso(T0 + timedelta(seconds=75)),
                spec={"project": "shop", "name": "e2e", "shards": 4, "shard": 2},
            ),
            {"no": "id"},
        ]
    )
    assert [j.id for j in jobs] == ["j2", "j1"]
    j1 = jobs[1]
    assert (
        j1.duration == 75 and j1.terminal and j1.label == "e2e 2/4" and j1.title == "shop/e2e 2/4"
    )
    assert jobs[0].duration is None and not jobs[0].terminal

    devices = parse_devices(
        [
            {"name": "pc", "roles": ["agent"], "online": True, "running": ["gone", "j2"]},
            {"name": "mac", "roles": ["agent", "client"], "online": False},
        ]
    )
    snap = Snapshot(devices=devices, jobs=jobs, health=None, jobs_by_id={j.id: j for j in jobs})
    assert snap.current_job(devices["pc"]).id == "j2"
    assert snap.online_agents == 1
    assert snap.queued == 0 and snap.running == 1


def test_tracker_ignores_jobs_terminal_at_start() -> None:
    tracker = JobTracker()
    first = parse_jobs([job("a", "succeeded"), job("b", "failed"), job("c", "running")])
    assert tracker.update(first) == []
    assert tracker.update(first) == []


def test_tracker_reports_each_transition_once() -> None:
    tracker = JobTracker()
    tracker.update(parse_jobs([job("a", "running"), job("b", "queued")]))
    events = tracker.update(
        parse_jobs(
            [
                job(
                    "b",
                    "timed_out",
                    device="mac",
                    started=iso(T0),
                    finished=iso(T0 + timedelta(minutes=30)),
                ),
                job(
                    "a",
                    "succeeded",
                    device="pc",
                    exit_code=0,
                    started=iso(T0),
                    finished=iso(T0 + timedelta(seconds=10)),
                ),
                job("c", "queued"),
            ]
        )
    )
    assert [(e, d["id"]) for e, d in events] == [("pcn_job_finished", "a"), ("pcn_job_failed", "b")]
    finished = events[0][1]
    assert finished == {
        "id": "a",
        "project": "shop",
        "job": "api-tests",
        "label": "api-tests",
        "device": "pc",
        "state": "succeeded",
        "exit_code": 0,
        "duration": 10.0,
        "error": "",
    }
    assert events[1][1]["duration"] == 1800.0
    # Same list again: nothing new.
    assert tracker.update(parse_jobs([job("a", "succeeded"), job("b", "timed_out")])) == []


@pytest.mark.parametrize("state", ["failed", "timed_out", "cancelled", "lost"])
def test_tracker_failure_states(state: str) -> None:
    tracker = JobTracker()
    tracker.update([])
    events = tracker.update(parse_jobs([job("x", state, exit_code=2, error="exit status 2")]))
    assert events[0][0] == "pcn_job_failed"
    assert events[0][1]["state"] == state and events[0][1]["exit_code"] == 2


def test_tracker_job_that_finished_between_polls() -> None:
    tracker = JobTracker()
    tracker.update([])
    # Never seen running: it was queued and done within one interval.
    events = tracker.update(parse_jobs([job("quick", "succeeded")]))
    assert [d["id"] for _, d in events] == ["quick"]


def test_tracker_no_repeat_after_job_drops_out_and_returns() -> None:
    tracker = JobTracker(capacity=10)
    tracker.update([])
    tracker.update(parse_jobs([job("a", "failed")]))
    assert tracker.update([]) == []
    assert tracker.update(parse_jobs([job("a", "failed")])) == []


def test_tracker_capacity_is_bounded() -> None:
    tracker = JobTracker(capacity=3)
    tracker.update([])
    for i in range(10):
        tracker.update([Job(id=f"j{i}", state="succeeded")])
    assert len(tracker._reported) == 3


def test_tracker_primes_only_on_first_update() -> None:
    tracker = JobTracker()
    assert not tracker.primed
    tracker.update([])
    assert tracker.primed


def test_tracker_follows_open_jobs_out_of_the_lists() -> None:
    tracker = JobTracker()
    tracker.update(parse_jobs([job("old", "running"), job("done", "succeeded")]))
    assert tracker.missing(["old", "done"]) == []
    # "old" dropped out of both lists: the caller looks it up and feeds the result back.
    assert tracker.missing([]) == ["old"]
    events = tracker.update(parse_jobs([job("old", "failed", exit_code=3)]))
    assert [(e, d["id"]) for e, d in events] == [("pcn_job_failed", "old")]
    assert tracker.missing([]) == []

    tracker.update(parse_jobs([job("gone", "queued")]))
    tracker.forget("gone")
    assert tracker.missing([]) == []


def test_merge_jobs_prefers_final_state() -> None:
    recent = parse_jobs([job("a", "running"), job("b", "queued")])
    active = parse_jobs([job("a", "running"), job("c", "assigned")])
    later = parse_jobs([job("a", "succeeded")])
    merged = merge_jobs(later, recent, active)
    assert {k: v.state for k, v in merged.items()} == {
        "a": "succeeded",
        "b": "queued",
        "c": "assigned",
    }
    assert merge_jobs(recent, later)["a"].state == "succeeded"


def test_surface_report_and_watch() -> None:
    from pcnlib.model import SurfaceReport, SurfaceWatch

    data = {
        "checked": "2026-12-17T10:00:00Z",
        "targets": [
            {
                "name": "vps",
                "from": "hub",
                "expect": [22],
                "addresses": [
                    {"ip": "198.51.100.7", "open": [22, 3001, "x", 0], "unexpected": [3001]}
                ],
            },
            "junk",
        ],
        "changes": ["vps IPv4: port 3001 now open (not expected)"],
        "unexpected": 1,
    }
    r = SurfaceReport.from_json(data)
    assert r.targets[0].addresses[0].open == (22, 3001)
    assert r.problem and r.failed == []
    assert r.attributes()["targets"]["vps"]["unexpected"] == {"198.51.100.7": [3001]}

    watch = SurfaceWatch()
    assert watch.update(None) == []
    assert watch.update(r) == []  # baseline
    assert watch.update(r) == []  # same check
    later = SurfaceReport.from_json({**data, "checked": "2026-12-17T16:00:00Z"})
    [(event, payload)] = watch.update(later)
    assert event == "pcn_surface_changed" and payload["unexpected"] == 1
    quiet = SurfaceReport.from_json({**data, "checked": "2026-12-17T22:00:00Z", "changes": []})
    assert watch.update(quiet) == []
    assert SurfaceReport.from_json({}).checked is None
