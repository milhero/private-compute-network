"""Switches: pause after the current job, wake automatically (which can be paused for a while)."""

from __future__ import annotations

from datetime import datetime, time, timedelta
from typing import Any

import voluptuous as vol

from homeassistant.components.switch import SwitchEntity
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import ServiceValidationError
from homeassistant.helpers import config_validation as cv, entity_platform
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback
from homeassistant.util import dt as dt_util

from .const import DOMAIN, PAUSE_AFTER_JOB, PAUSE_OFF, SERVICE_EXTEND, SERVICE_PAUSE_WAKING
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
    entity_platform.async_get_current_platform().async_register_entity_service(
        SERVICE_PAUSE_WAKING,
        {vol.Required("duration"): vol.All(cv.time_period, cv.positive_timedelta)},
        "async_pause_waking",
    )
    entity_platform.async_get_current_platform().async_register_entity_service(
        SERVICE_EXTEND,
        vol.All(
            cv.make_entity_service_schema(
                {
                    vol.Exclusive("until", "end"): cv.time,
                    vol.Exclusive("duration", "end"): vol.All(cv.time_period, cv.positive_timedelta),
                }
            ),
            cv.has_at_least_one_key("until", "duration"),
        ),
        "async_extend",
    )

    def build(coordinator: PcnCoordinator, device: Device) -> list[Entity]:
        entities: list[Entity] = [PauseSwitch(coordinator, device.name, "pause")]
        if device.wake is not None:
            entities.append(WakeAutoSwitch(coordinator, device.name, "wake_auto"))
        return entities

    add_device_entities(coordinator, async_add_entities, build)


def end_of(until: time | None, duration: timedelta | None, now: datetime) -> datetime | None:
    """The moment an extension ends: the next time the clock shows until, or duration from now."""
    if until is None:
        # In UTC: on a local time Python would add to the clock on the wall, an hour off when summer time changes.
        return dt_util.as_utc(now) + duration if duration else None
    end = now.replace(hour=until.hour, minute=until.minute, second=until.second, microsecond=0)
    return end if end > now else end + timedelta(days=1)


class PauseSwitch(PcnDeviceEntity, SwitchEntity):
    """On: the device finishes its current job and takes no new one. Off: it takes work again.

    While somebody lets the device compute for longer, a pause waits for that time to pass. The switch
    then shows what was asked for, so that an automation finds it as it left it.
    """

    _attr_icon = "mdi:pause-circle-outline"

    async def async_pause_waking(self, duration: timedelta) -> None:
        """The action belongs to the other switch; say so instead of failing with a traceback."""
        raise ServiceValidationError(translation_domain=DOMAIN, translation_key="not_wake_switch")

    async def async_extend(
        self, until: time | None = None, duration: timedelta | None = None
    ) -> None:
        """Let the device compute until then, whatever pauses it meanwhile. Zero ends that."""
        end = end_of(until, duration, dt_util.now())
        await self._control(lambda: self.coordinator.client.extend(self.device_name, end))

    @property
    def is_on(self) -> bool | None:
        dev = self.device
        return bool(dev.pause_asked) if dev else None

    @property
    def extra_state_attributes(self) -> dict[str, Any] | None:
        dev = self.device
        if dev is None:
            return None
        ext = dev.extension
        return {
            "mode": dev.pause_asked or None,
            "extended_until": ext.until.isoformat() if ext else None,
            "extended_by": (ext.by or None) if ext else None,
        }

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self._control(
            lambda: self.coordinator.client.pause(self.device_name, PAUSE_AFTER_JOB)
        )

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self._control(lambda: self.coordinator.client.pause(self.device_name, PAUSE_OFF))


class WakeAutoSwitch(PcnDeviceEntity, SwitchEntity):
    """Lets the hub wake the device on its own when queued work finishes sooner there."""

    async def async_extend(self, **kwargs: Any) -> None:
        """The action belongs to the other switch."""
        raise ServiceValidationError(translation_domain=DOMAIN, translation_key="not_pause_switch")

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
            "paused_until": wake.paused_until.isoformat() if wake.paused_until else None,
        }

    async def async_pause_waking(self, duration: timedelta) -> None:
        """Suspend automatic waking on the hub; the switch stays on. Zero ends the pause."""
        await self._control(
            lambda: self.coordinator.client.pause_wake(
                self.device_name, int(duration.total_seconds())
            )
        )

    async def async_turn_on(self, **kwargs: Any) -> None:
        await self._control(lambda: self.coordinator.client.set_wake_auto(self.device_name, True))

    async def async_turn_off(self, **kwargs: Any) -> None:
        await self._control(lambda: self.coordinator.client.set_wake_auto(self.device_name, False))
