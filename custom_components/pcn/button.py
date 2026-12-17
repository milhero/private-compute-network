"""Buttons: pause now, wake."""

from __future__ import annotations

from homeassistant.components.button import ButtonEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .const import PAUSE_NOW
from .coordinator import PcnConfigEntry, PcnCoordinator
from .entity import PcnDeviceEntity, add_device_entities, can_control
from .model import Device


async def async_setup_entry(
    hass: HomeAssistant,
    entry: PcnConfigEntry,
    async_add_entities: AddConfigEntryEntitiesCallback,
) -> None:
    coordinator = entry.runtime_data
    if not can_control(coordinator):
        return

    def build(coordinator: PcnCoordinator, device: Device) -> list[Entity]:
        entities: list[Entity] = [PauseNowButton(coordinator, device.name, "pause_now")]
        if device.wake is not None:
            entities.append(WakeButton(coordinator, device.name, "wake"))
        return entities

    add_device_entities(coordinator, async_add_entities, build)


class PauseNowButton(PcnDeviceEntity, ButtonEntity):
    """Pauses at once; the hub hands running jobs to other devices."""

    _attr_icon = "mdi:pause-octagon-outline"

    async def async_press(self) -> None:
        await self._control(lambda: self.coordinator.client.pause(self.device_name, PAUSE_NOW))


class WakeButton(PcnDeviceEntity, ButtonEntity):
    """Asks the hub to send Wake-on-LAN to the device."""

    _attr_icon = "mdi:power"

    @property
    def available(self) -> bool:
        dev = self.device
        return super().available and dev is not None and dev.wake is not None

    async def async_press(self) -> None:
        await self._control(lambda: self.coordinator.client.wake(self.device_name))
