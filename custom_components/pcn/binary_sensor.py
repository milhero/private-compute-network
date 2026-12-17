"""Binary sensors: blocked per agent; hub reachable and attack surface problem."""

from __future__ import annotations

from typing import Any

from homeassistant.components.binary_sensor import (
    BinarySensorDeviceClass,
    BinarySensorEntity,
)
from homeassistant.const import EntityCategory
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .coordinator import PcnConfigEntry, PcnCoordinator
from .entity import PcnDeviceEntity, PcnHubEntity, add_device_entities
from .model import Device


async def async_setup_entry(
    hass: HomeAssistant,
    entry: PcnConfigEntry,
    async_add_entities: AddConfigEntryEntitiesCallback,
) -> None:
    coordinator = entry.runtime_data
    async_add_entities(
        [
            HubReachableSensor(coordinator, "hub_reachable"),
            SurfaceProblemSensor(coordinator, "surface_problem"),
        ]
    )

    def build(coordinator: PcnCoordinator, device: Device) -> list[Entity]:
        return [BlockedSensor(coordinator, device.name, "blocked")]

    add_device_entities(coordinator, async_add_entities, build)


class BlockedSensor(PcnDeviceEntity, BinarySensorEntity):
    """On while the device refuses work, e.g. during a game or on battery."""

    _attr_icon = "mdi:hand-back-left-outline"

    @property
    def is_on(self) -> bool | None:
        dev = self.device
        return bool(dev.blocked) if dev else None

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        dev = self.device
        return {"reason": dev.blocked or None} if dev else None


class HubReachableSensor(PcnHubEntity, BinarySensorEntity):
    """Stays available while the hub is down, so it can report exactly that."""

    _attr_device_class = BinarySensorDeviceClass.CONNECTIVITY
    _attr_entity_category = EntityCategory.DIAGNOSTIC

    @property
    def available(self) -> bool:
        return True

    @property
    def is_on(self) -> bool:
        return self.coordinator.last_update_success

    @property
    def extra_state_attributes(self) -> dict[str, Any]:
        return {"certificate_expires": self.coordinator.cert_expires.isoformat()}


class SurfaceProblemSensor(PcnHubEntity, BinarySensorEntity):
    """On when the last check found an unexpected open port or could not check a target."""

    _attr_device_class = BinarySensorDeviceClass.PROBLEM

    @property
    def available(self) -> bool:
        return super().available and self.coordinator.data.surface is not None

    @property
    def is_on(self) -> bool | None:
        report = self.coordinator.data.surface
        if report is None or report.checked is None:
            return None
        return report.problem

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        report = self.coordinator.data.surface
        if report is None:
            return None
        return {"unexpected_ports": report.unexpected, "failed": report.failed}
