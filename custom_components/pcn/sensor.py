"""Sensors: state, current job and CPU load per agent; job and device counts and the attack
surface check for the hub."""

from __future__ import annotations

from typing import Any

from homeassistant.components.sensor import (
    SensorDeviceClass,
    SensorEntity,
    SensorStateClass,
)
from homeassistant.const import PERCENTAGE
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .coordinator import PcnConfigEntry, PcnCoordinator
from .entity import PcnDeviceEntity, PcnHubEntity, add_device_entities
from .model import DEVICE_STATES, Device

# Shown by the current job sensor when nothing runs; translated like a state.
NO_JOB = "none"


async def async_setup_entry(
    hass: HomeAssistant,
    entry: PcnConfigEntry,
    async_add_entities: AddConfigEntryEntitiesCallback,
) -> None:
    coordinator = entry.runtime_data
    async_add_entities(
        [
            QueuedJobsSensor(coordinator, "queued_jobs"),
            RunningJobsSensor(coordinator, "running_jobs"),
            OnlineDevicesSensor(coordinator, "online_devices"),
            SurfaceSensor(coordinator, "unexpected_ports"),
        ]
    )

    def build(coordinator: PcnCoordinator, device: Device) -> list[Entity]:
        return [
            DeviceStateSensor(coordinator, device.name, "state"),
            CurrentJobSensor(coordinator, device.name, "current_job"),
            CpuLoadSensor(coordinator, device.name, "cpu_load"),
        ]

    add_device_entities(coordinator, async_add_entities, build)


class DeviceStateSensor(PcnDeviceEntity, SensorEntity):
    _attr_device_class = SensorDeviceClass.ENUM
    _attr_options = DEVICE_STATES

    @property
    def native_value(self) -> str | None:
        dev = self.device
        return dev.state if dev else None

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        dev = self.device
        if dev is None:
            return None
        return {
            "paused": dev.paused or None,
            "blocked": dev.blocked or None,
            "running_jobs": len(dev.running),
            "isolated": dev.isolated,
            "tags": list(dev.tags),
            "last_seen": dev.last_seen.isoformat() if dev.last_seen else None,
        }


class CurrentJobSensor(PcnDeviceEntity, SensorEntity):
    _attr_icon = "mdi:cog-play-outline"

    @property
    def native_value(self) -> str | None:
        dev = self.device
        if dev is None:
            return None
        if not dev.running:
            return NO_JOB
        job = self.coordinator.data.current_job(dev)
        return job.title if job else dev.running[0]

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        dev = self.device
        if dev is None or not dev.running:
            return None
        job = self.coordinator.data.current_job(dev)
        attrs: dict[str, Any] = {"running_jobs": len(dev.running), "job_id": dev.running[0]}
        if job is not None:
            attrs.update(
                job_id=job.id,
                project=job.project,
                job=job.label,
                kind=job.kind or None,
                attempt=job.attempt,
                started=job.started.isoformat() if job.started else None,
            )
        return attrs


class CpuLoadSensor(PcnDeviceEntity, SensorEntity):
    _attr_native_unit_of_measurement = PERCENTAGE
    _attr_state_class = SensorStateClass.MEASUREMENT
    _attr_suggested_display_precision = 0
    _attr_icon = "mdi:cpu-64-bit"

    @property
    def native_value(self) -> float | None:
        dev = self.device
        if dev is None or not dev.online:
            return None
        return round(dev.load.cpu_percent, 1)


class _HubCountSensor(PcnHubEntity, SensorEntity):
    _attr_state_class = SensorStateClass.MEASUREMENT


class QueuedJobsSensor(_HubCountSensor):
    _attr_icon = "mdi:tray-full"

    @property
    def native_value(self) -> int:
        return self.coordinator.data.queued


class RunningJobsSensor(_HubCountSensor):
    _attr_icon = "mdi:play-box-multiple-outline"

    @property
    def native_value(self) -> int:
        return self.coordinator.data.running


class OnlineDevicesSensor(_HubCountSensor):
    _attr_icon = "mdi:server-network"

    @property
    def native_value(self) -> int:
        return self.coordinator.data.online_agents

    @property
    def extra_state_attributes(self) -> dict[str, Any]:
        data = self.coordinator.data
        return {
            "devices": len(data.agents),
            "online": sorted(d.name for d in data.agents if d.online),
        }


class SurfaceSensor(PcnHubEntity, SensorEntity):
    """Ports open to the internet that hub.yml does not expect, from the hub's last check."""

    _attr_icon = "mdi:shield-search"
    _attr_state_class = SensorStateClass.MEASUREMENT

    @property
    def available(self) -> bool:
        return super().available and self.coordinator.data.surface is not None

    @property
    def native_value(self) -> int | None:
        report = self.coordinator.data.surface
        if report is None or report.checked is None:
            return None
        return report.unexpected

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        report = self.coordinator.data.surface
        return report.attributes() if report is not None else None
