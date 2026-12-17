"""Switches: pause after the current job, wake automatically."""

from __future__ import annotations

from typing import Any

from homeassistant.components.switch import SwitchEntity
from homeassistant.core import HomeAssistant
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .const import PAUSE_AFTER_JOB, PAUSE_OFF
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
        entities: list[Entity] = [PauseSwitch(coordinator, device.name, "pause")]
        if device.wake is not None:
            entities.append(WakeAutoSwitch(coordinator, device.name, "wake_auto"))
        return entities

    add_device_entities(coordinator, async_add_entities, build)


class PauseSwitch(PcnDeviceEntity, SwitchEntity):
    """On: the device finishes its current job and takes no new one. Off: it takes work again."""

    _attr_icon = "mdi:pause-circle-outline"

    @property
    def is_on(self) -> bool | None:
        dev = self.device
        return bool(dev.paused) if dev else None

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        dev = self.device
        return {"mode": dev.paused or None} if dev else None

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self._control(
            lambda: self.coordinator.client.pause(self.device_name, PAUSE_AFTER_JOB)
        )

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self._control(lambda: self.coordinator.client.pause(self.device_name, PAUSE_OFF))


class WakeAutoSwitch(PcnDeviceEntity, SwitchEntity):
    """Lets the hub wake the device on its own when queued work finishes sooner there."""

    _attr_icon = "mdi:alarm"

    @property
    def available(self) -> bool:
        dev = self.device
        return super().available and dev is not None and dev.wake is not None

    @property
    def is_on(self) -> bool | None:
        dev = self.device
        return dev.wake.auto if dev and dev.wake else None

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        dev = self.device
        if dev is None or dev.wake is None:
            return None
        wake = dev.wake
        return {
            "woken_by_hub": wake.by_hub,
            "boot_time": wake.boot_time,
            "idle_off": wake.idle_off,
            "last_wake": wake.last_wake.isoformat() if wake.last_wake else None,
        }

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self._control(lambda: self.coordinator.client.set_wake_auto(self.device_name, True))

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self._control(lambda: self.coordinator.client.set_wake_auto(self.device_name, False))
