"""Buttons: pause now and wake per agent; check the attack surface now on the hub."""

from __future__ import annotations

from homeassistant.components.button import ButtonEntity
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import HomeAssistantError
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .const import DOMAIN, PAUSE_NOW
from .coordinator import PcnConfigEntry, PcnCoordinator
from .entity import PcnDeviceEntity, PcnHubEntity, add_device_entities, can_control
from .errors import ApiError, PcnError
from .model import Device


async def async_setup_entry(
    hass: HomeAssistant,
    entry: PcnConfigEntry,
    async_add_entities: AddConfigEntryEntitiesCallback,
) -> None:
    coordinator = entry.runtime_data
    if not can_control(coordinator):
        return
    async_add_entities([CheckSurfaceButton(coordinator, "check_surface")])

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


class CheckSurfaceButton(PcnHubEntity, ButtonEntity):
    """Starts a check of the open ports now; the sensors update when it is done."""

    _attr_icon = "mdi:shield-refresh"

    @property
    def available(self) -> bool:
        return super().available and self.coordinator.data.surface is not None

    async def async_press(self) -> None:
        try:
            await self.coordinator.client.check_surface()
        except ApiError as err:
            if err.status == 409:
                raise HomeAssistantError(
                    translation_domain=DOMAIN, translation_key="no_surface_targets"
                ) from err
            raise HomeAssistantError(
                translation_domain=DOMAIN,
                translation_key="command_failed",
                translation_placeholders={"device": "hub", "error": str(err)},
            ) from err
        except PcnError as err:
            raise HomeAssistantError(
                translation_domain=DOMAIN,
                translation_key="command_failed",
                translation_placeholders={"device": "hub", "error": str(err)},
            ) from err
        await self.coordinator.async_request_refresh()
