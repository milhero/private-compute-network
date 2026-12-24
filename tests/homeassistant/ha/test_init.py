"""The integration end to end: real enrollment, polling, entities, controls and events against
the local TLS hub."""

from __future__ import annotations

import asyncio
from datetime import UTC, datetime, time, timedelta
from typing import Any
from zoneinfo import ZoneInfo

import pytest
import voluptuous as vol
from fakehub import FakeHub
from homeassistant.config_entries import SOURCE_REAUTH, ConfigEntry, ConfigEntryState
from homeassistant.const import STATE_OFF, STATE_ON, STATE_UNAVAILABLE
from homeassistant.core import HomeAssistant
from homeassistant.data_entry_flow import FlowResultType
from homeassistant.exceptions import HomeAssistantError, ServiceValidationError
from homeassistant.helpers import device_registry as dr
from homeassistant.helpers import entity_registry as er
from pytest_homeassistant_custom_component.common import MockConfigEntry, async_capture_events

from custom_components.pcn import pki
from custom_components.pcn.const import DOMAIN
from custom_components.pcn.switch import end_of

T0 = "2026-12-17T10:00:00Z"


def device(name: str, **kw: Any) -> dict[str, Any]:
    data: dict[str, Any] = {
        "name": name,
        "roles": ["agent"],
        "os": "linux",
        "arch": "amd64",
        "online": True,
        "isolated": True,
        "limits": {"max_jobs": 1, "cpus": 4, "memory": 0, "gpu": False},
        "load": {"cpu_percent": 0, "mem_free": 0, "mem_total": 0, "disk_free": 0, "cache_used": 0},
        "version": "0.4.0",
    }
    data.update(kw)
    return data


def job(job_id: str, state: str, **kw: Any) -> dict[str, Any]:
    data: dict[str, Any] = {
        "id": job_id,
        "spec": {"project": "shop", "name": "api-tests", "kind": "test"},
        "state": state,
        "attempt": 1,
        "lease_gen": 1,
        "submitted_by": "laptop",
        "created": T0,
    }
    data.update(kw)
    return data


def populate(hub: FakeHub) -> None:
    hub.devices = [
        device(
            "pc",
            running=["j1"],
            load={
                "cpu_percent": 42.5,
                "mem_free": 0,
                "mem_total": 0,
                "disk_free": 0,
                "cache_used": 0,
            },
            wake={"auto": False, "boot_time": "1m30s", "idle_off": "15m0s"},
        ),
        device("mac", paused="after-job", blocked="on battery"),
        device("homeassistant", roles=["observer"], online=False),
    ]
    hub.jobs = [
        job("j1", "running", device="pc", started=T0),
        job("j0", "failed", device="mac", exit_code=1, started=T0, finished="2026-12-17T10:01:00Z"),
    ]
    hub.health = {"version": "0.4.0", "queued": 3, "running": 1, "blobs_used": 0, "blob_quota": 0}


def test_an_extension_ends_the_next_time_the_clock_shows_it() -> None:
    evening = datetime(2026, 12, 24, 23, 30, tzinfo=UTC)
    assert end_of(time(2), None, evening) == datetime(2026, 12, 25, 2, tzinfo=UTC)
    assert end_of(time(23, 45), None, evening) == datetime(2026, 12, 24, 23, 45, tzinfo=UTC)
    assert end_of(None, timedelta(hours=1), evening) == evening + timedelta(hours=1)
    assert end_of(None, timedelta(0), evening) is None


def test_two_hours_are_two_hours_when_summer_time_begins() -> None:
    before = datetime(2026, 3, 29, 1, tzinfo=ZoneInfo("Europe/Berlin"))
    end = end_of(None, timedelta(hours=2), before)
    assert end is not None
    assert end.astimezone(UTC) - before.astimezone(UTC) == timedelta(hours=2)


async def enroll(hass: HomeAssistant, hub: FakeHub, roles: list[str] | None = None) -> ConfigEntry:
    """Set the integration up as the dialog leaves it (see test_config_flow.py)."""
    roles = roles or ["observer"]
    key_pem, csr_pem = pki.new_key_and_csr("homeassistant")
    entry = MockConfigEntry(
        domain=DOMAIN,
        unique_id=hub.fingerprint,
        data={
            "url": hub.url,
            "fingerprint": hub.fingerprint,
            "name": "homeassistant",
            "cert_pem": hub.ca.issue_client(csr_pem, "homeassistant", roles, hub.client_days),
            "key_pem": key_pem,
            "ca_pem": hub.ca.pem,
            "roles": roles,
        },
    )
    entry.add_to_hass(hass)
    assert await hass.config_entries.async_setup(entry.entry_id)
    await hass.async_block_till_done()
    assert entry.state is ConfigEntryState.LOADED
    return entry


def state(hass: HomeAssistant, entity_id: str) -> str:
    st = hass.states.get(entity_id)
    assert st is not None, entity_id
    return st.state


async def test_entities_controls_and_events(
    hass: HomeAssistant, hub: FakeHub, caplog: pytest.LogCaptureFixture
) -> None:
    populate(hub)
    entry = await enroll(hass, hub)
    coordinator = entry.runtime_data

    assert state(hass, "sensor.pcn_pc_state") == "running"
    assert state(hass, "sensor.pcn_pc_current_job") == "shop/api-tests"
    assert hass.states.get("sensor.pcn_pc_current_job").attributes["job_id"] == "j1"
    assert float(state(hass, "sensor.pcn_pc_cpu_load")) == 42.5
    assert state(hass, "binary_sensor.pcn_pc_blocked") == STATE_OFF
    assert state(hass, "switch.pcn_pc_pause") == STATE_OFF
    assert state(hass, "switch.pcn_pc_wake_automatically") == STATE_OFF
    assert hass.states.get("button.pcn_pc_wake") is not None
    assert hass.states.get("button.pcn_pc_pause_now") is not None

    assert state(hass, "sensor.pcn_mac_state") == "paused"
    assert state(hass, "sensor.pcn_mac_current_job") == "none"
    assert state(hass, "switch.pcn_mac_pause") == STATE_ON
    blocked = hass.states.get("binary_sensor.pcn_mac_blocked")
    assert blocked.state == STATE_ON and blocked.attributes["reason"] == "on battery"
    assert hass.states.get("button.pcn_mac_wake") is None
    assert hass.states.get("switch.pcn_mac_wake_automatically") is None

    assert state(hass, "sensor.pcn_hub_queued_jobs") == "3"
    assert state(hass, "sensor.pcn_hub_running_jobs") == "1"
    assert state(hass, "sensor.pcn_hub_online_devices") == "2"
    assert state(hass, "binary_sensor.pcn_hub_reachable") == STATE_ON

    # Only agents become devices; Home Assistant's own identity does not.
    devices = dr.async_entries_for_config_entry(dr.async_get(hass), entry.entry_id)
    assert sorted(d.name for d in devices) == ["pcn hub", "pcn mac", "pcn pc"]
    hub_device = next(d for d in devices if d.name == "pcn hub")
    assert {d.name: d.via_device_id for d in devices if d is not hub_device} == {
        "pcn mac": hub_device.id,
        "pcn pc": hub_device.id,
    }
    # Linked through the parent's device id: the tuple form stops working in Home Assistant 2027.8.
    assert "via_device" not in caplog.text
    # Nothing secret ends up in attributes.
    for st in hass.states.async_all():
        assert "PRIVATE KEY" not in str(st.attributes)

    # Controls.
    await hass.services.async_call(
        "switch", "turn_on", {"entity_id": "switch.pcn_pc_pause"}, blocking=True
    )
    assert hub.requests[-1][:3] == ("POST", "/v1/devices/pc/pause", {"mode": "after-job"})
    assert state(hass, "switch.pcn_pc_pause") == STATE_ON
    assert state(hass, "sensor.pcn_pc_state") == "paused"
    await hass.services.async_call(
        "switch", "turn_off", {"entity_id": "switch.pcn_pc_pause"}, blocking=True
    )
    assert hub.requests[-1][2] == {"mode": ""}
    assert state(hass, "switch.pcn_pc_pause") == STATE_OFF
    await hass.services.async_call(
        "button", "press", {"entity_id": "button.pcn_pc_pause_now"}, blocking=True
    )
    assert hub.requests[-1][2] == {"mode": "now"}
    await hass.services.async_call(
        "switch", "turn_on", {"entity_id": "switch.pcn_pc_wake_automatically"}, blocking=True
    )
    assert hub.requests[-1][:3] == ("PUT", "/v1/devices/pc/wake", {"auto": True})
    assert state(hass, "switch.pcn_pc_wake_automatically") == STATE_ON
    extend = {"entity_id": "switch.pcn_pc_pause", "duration": {"hours": 2}}
    await hass.services.async_call("pcn", "extend", extend, blocking=True)
    assert hub.requests[-1][:2] == ("PUT", "/v1/devices/pc/extension")
    await hass.services.async_call(
        "switch", "turn_on", {"entity_id": "switch.pcn_pc_pause"}, blocking=True
    )
    # The switch keeps what the automation asked for; the device goes on.
    assert state(hass, "switch.pcn_pc_pause") == STATE_ON
    assert state(hass, "sensor.pcn_pc_state") != "paused"
    assert hass.states.get("switch.pcn_pc_pause").attributes["extended_until"]
    for bad in ({}, {"until": "02:00", "duration": {"hours": 1}}):
        with pytest.raises(vol.Invalid):
            await hass.services.async_call(
                "pcn", "extend", {"entity_id": "switch.pcn_pc_pause", **bad}, blocking=True
            )
    with pytest.raises(ServiceValidationError):
        await hass.services.async_call(
            "pcn",
            "extend",
            {**extend, "entity_id": "switch.pcn_pc_wake_automatically"},
            blocking=True,
        )
    await hass.services.async_call(
        "pcn", "extend", {**extend, "duration": {"hours": 0}}, blocking=True
    )
    assert hub.requests[-1][:2] == ("DELETE", "/v1/devices/pc/extension")
    pause = {"entity_id": "switch.pcn_pc_wake_automatically", "duration": {"hours": 3}}
    await hass.services.async_call("pcn", "pause_waking", pause, blocking=True)
    assert hub.requests[-1][:3] == ("PUT", "/v1/devices/pc/wake", {"pause_for": "10800s"})
    assert state(hass, "switch.pcn_pc_wake_automatically") == STATE_ON
    attributes = hass.states.get("switch.pcn_pc_wake_automatically").attributes
    assert attributes["paused_until"] == "2026-12-22T09:00:00+00:00"
    with pytest.raises(ServiceValidationError):
        await hass.services.async_call(
            "pcn", "pause_waking", {**pause, "entity_id": "switch.pcn_pc_pause"}, blocking=True
        )
    await hass.services.async_call(
        "button", "press", {"entity_id": "button.pcn_pc_wake"}, blocking=True
    )
    assert hub.requests[-1][:2] == ("POST", "/v1/devices/pc/wake")

    # The hub forgot the MAC address since the last poll.
    del hub.devices[0]["wake"]
    with pytest.raises(HomeAssistantError) as err:
        await hass.services.async_call(
            "button", "press", {"entity_id": "button.pcn_pc_wake"}, blocking=True
        )
    assert err.value.translation_key == "not_wakeable"
    await coordinator.async_refresh()
    assert state(hass, "button.pcn_pc_wake") == STATE_UNAVAILABLE

    # Events: j0 was already terminal at start, j1 finishes now, j2 fails.
    finished = async_capture_events(hass, "pcn_job_finished")
    failed = async_capture_events(hass, "pcn_job_failed")
    hub.jobs = [
        job("j2", "timed_out", device="mac", started=T0, finished="2026-12-17T10:30:00Z"),
        job(
            "j1", "succeeded", device="pc", exit_code=0, started=T0, finished="2026-12-17T10:02:00Z"
        ),
        hub.jobs[1],
    ]
    hub.devices[0]["running"] = []
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert [e.data["id"] for e in finished] == ["j1"]
    assert finished[0].data["duration"] == 120.0 and finished[0].data["device"] == "pc"
    assert [(e.data["id"], e.data["state"]) for e in failed] == [("j2", "timed_out")]
    assert state(hass, "sensor.pcn_pc_current_job") == "none"
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert len(finished) == 1 and len(failed) == 1

    # A new agent shows up.
    hub.devices.append(device("vps", tags=["vps"]))
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert state(hass, "sensor.pcn_vps_state") == "idle"

    # The hub goes away: entities turn unavailable, nothing crashes.
    await hub.stop()
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert state(hass, "sensor.pcn_pc_state") == STATE_UNAVAILABLE
    assert state(hass, "switch.pcn_pc_pause") == STATE_UNAVAILABLE
    assert state(hass, "sensor.pcn_hub_queued_jobs") == STATE_UNAVAILABLE
    assert state(hass, "binary_sensor.pcn_hub_reachable") == STATE_OFF

    assert await hass.config_entries.async_unload(entry.entry_id)
    assert entry.state is ConfigEntryState.NOT_LOADED


async def test_read_only_roles_get_no_controls(hass: HomeAssistant, hub: FakeHub) -> None:
    populate(hub)
    await enroll(hass, hub, roles=["agent"])
    assert state(hass, "sensor.pcn_pc_state") == "running"
    ent_reg = er.async_get(hass)
    assert ent_reg.async_get("switch.pcn_pc_pause") is None
    assert ent_reg.async_get("button.pcn_pc_wake") is None


async def test_renews_certificate(hass: HomeAssistant, hub: FakeHub) -> None:
    populate(hub)
    hub.client_days = 20
    entry = await enroll(hass, hub)
    # The first poll found 20 days left and renewed; the entry holds the new certificate.
    assert [r[1] for r in hub.requests].count("/v1/renew") == 1
    left = pki.cert_not_after(entry.data["cert_pem"]) - datetime.now(UTC)
    assert left > timedelta(days=89)
    assert pki.cert_matches_key(entry.data["cert_pem"], entry.data["key_pem"])
    assert entry.runtime_data.cert_expires == pki.cert_not_after(entry.data["cert_pem"])
    hub.requests.clear()
    await entry.runtime_data.async_refresh()
    assert not any(r[1] == "/v1/renew" for r in hub.requests)
    assert {r[3] for r in hub.requests} == {"homeassistant"}


async def test_revoked_certificate_starts_reauth(hass: HomeAssistant, hub: FakeHub) -> None:
    populate(hub)
    entry = await enroll(hass, hub)
    hub.revoked.add("homeassistant")
    await entry.runtime_data.async_refresh()
    await hass.async_block_till_done()

    flows = [
        f
        for f in hass.config_entries.flow.async_progress()
        if f["context"]["source"] == SOURCE_REAUTH
    ]
    assert len(flows) == 1
    hub.revoked.clear()
    result = await hass.config_entries.flow.async_configure(
        flows[0]["flow_id"], {"code": hub.invite()}
    )
    hub.let_in(result["description_placeholders"]["number"])
    await asyncio.sleep(0.1)
    await hass.async_block_till_done()
    result = await hass.config_entries.flow.async_configure(flows[0]["flow_id"])
    assert result["type"] is FlowResultType.ABORT
    assert result["reason"] == "reauth_successful"
    await hass.async_block_till_done()
    assert entry.state is ConfigEntryState.LOADED
    assert state(hass, "sensor.pcn_pc_state") == "running"


async def test_hub_down_at_start_retries(hass: HomeAssistant, hub: FakeHub) -> None:
    populate(hub)
    entry = await enroll(hass, hub)
    assert await hass.config_entries.async_unload(entry.entry_id)
    await hub.stop()
    await hass.config_entries.async_setup(entry.entry_id)
    await hass.async_block_till_done()
    assert entry.state is ConfigEntryState.SETUP_RETRY


async def test_events_for_jobs_beyond_the_recent_list(hass: HomeAssistant, hub: FakeHub) -> None:
    """A split job with more parts than the polled window still reports every part."""
    populate(hub)
    parts = [
        job(
            f"p{i:02d}", "queued", spec={"project": "shop", "name": "e2e", "shards": 64, "shard": i}
        )
        for i in range(64, 0, -1)
    ]
    hub.jobs = parts
    entry = await enroll(hass, hub)
    coordinator = entry.runtime_data
    finished = async_capture_events(hass, "pcn_job_finished")

    # All parts end; the oldest ones are no longer among the 50 newest.
    for p in parts:
        p.update(state="succeeded", device="pc", exit_code=0, started=T0, finished=T0)
    for _ in range(3):
        await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert sorted(e.data["id"] for e in finished) == sorted(p["id"] for p in parts)
    assert {e.data["label"] for e in finished} >= {"e2e 1/64", "e2e 64/64"}
    lookups = [r for r in hub.requests if r[1].startswith("/v1/jobs/p")]
    assert len(lookups) == 14


def surface(checked: str, open_ports: list[int], changes: list[str]) -> dict[str, Any]:
    unexpected = [p for p in open_ports if p not in (22, 443)]
    return {
        "checked": checked,
        "next": "2026-12-17T16:00:00Z",
        "targets": [
            {
                "name": "vps",
                "from": "hub",
                "expect": [22, 443],
                "addresses": [
                    {"ip": "198.51.100.7", "open": open_ports, "unexpected": unexpected or None}
                ],
            },
            {
                "name": "home",
                "from": "vps",
                "expect": [],
                "addresses": [],
                "error": "device vps is offline",
            },
        ],
        "devices": ["homeassistant", "mac", "pc"],
        "changes": changes,
        "unexpected": len(unexpected),
    }


async def test_attack_surface(hass: HomeAssistant, hub: FakeHub) -> None:
    populate(hub)
    hub.surface = surface(
        "2026-12-17T10:00:00Z", [22, 443], ["home: check failed: device vps is offline"]
    )
    entry = await enroll(hass, hub)
    coordinator = entry.runtime_data
    changed = async_capture_events(hass, "pcn_surface_changed")

    sensor = hass.states.get("sensor.pcn_hub_unexpected_open_ports")
    assert sensor.state == "0"
    assert sensor.attributes["targets"]["vps"]["open"] == {"198.51.100.7": [22, 443]}
    assert sensor.attributes["failed"] == ["home"]
    # A failed target is a problem too, but the report from before the start fires no event.
    assert state(hass, "binary_sensor.pcn_hub_attack_surface") == STATE_ON
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert changed == []

    # Someone opens a test port on the server.
    hub.surface = surface(
        "2026-12-17T16:00:00Z", [22, 443, 3001], ["vps IPv4: port 3001 now open (not expected)"]
    )
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert state(hass, "sensor.pcn_hub_unexpected_open_ports") == "1"
    assert len(changed) == 1
    assert changed[0].data["message"] == "vps IPv4: port 3001 now open (not expected)"
    assert changed[0].data["unexpected"] == 1
    # The same check seen again fires nothing.
    await coordinator.async_refresh()
    await hass.async_block_till_done()
    assert len(changed) == 1

    await hass.services.async_call(
        "button", "press", {"entity_id": "button.pcn_hub_check_open_ports"}, blocking=True
    )
    assert ("POST", "/v1/surface/check") in [r[:2] for r in hub.requests]
    assert hass.states.get("sensor.pcn_hub_unexpected_open_ports").attributes["checking"] is True

    hub.surface["targets"] = []
    with pytest.raises(HomeAssistantError, match="hub.yml"):
        await hass.services.async_call(
            "button", "press", {"entity_id": "button.pcn_hub_check_open_ports"}, blocking=True
        )


async def test_hub_without_attack_surface(hass: HomeAssistant, hub: FakeHub) -> None:
    populate(hub)
    await enroll(hass, hub)
    assert state(hass, "sensor.pcn_hub_unexpected_open_ports") == STATE_UNAVAILABLE
    assert state(hass, "binary_sensor.pcn_hub_attack_surface") == STATE_UNAVAILABLE
    assert state(hass, "sensor.pcn_hub_queued_jobs") == "3"
