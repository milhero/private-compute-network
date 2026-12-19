"""Base entities: one Home Assistant device per pcn agent, plus one for the hub."""

from __future__ import annotations

from collections.abc import Awaitable, Callable

from homeassistant.core import callback
from homeassistant.exceptions import HomeAssistantError
from homeassistant.helpers import device_registry as dr
from homeassistant.helpers.device_registry import DeviceInfo
from homeassistant.helpers.entity import Entity
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback
from homeassistant.helpers.update_coordinator import CoordinatorEntity

from .const import CONF_ROLES, CONTROL_ROLES, DOMAIN
from .coordinator import PcnCoordinator
from .errors import AuthError, NotWakeable, PcnError
from .model import Device

MANUFACTURER = "Private Compute Network"


def hub_identifier(coordinator: PcnCoordinator) -> tuple[str, str]:
    return (DOMAIN, f"{coordinator.uid}-hub")


def hub_device_id(coordinator: PcnCoordinator) -> str | None:
    """The registry id of the hub device, which async_setup_entry creates before any entity."""
    try:
        return dr.async_get_device_id_by_identifier(
            coordinator.hass, hub_identifier(coordinator), config_entry_id=coordinator.config_entry.entry_id
        )
    except ValueError:
        return None


def can_control(coordinator: PcnCoordinator) -> bool:
    """Whether the enrolled roles allow pausing and waking."""
    roles = set(coordinator.config_entry.data.get(CONF_ROLES) or ())
    return bool(roles & CONTROL_ROLES)


def add_device_entities(
    coordinator: PcnCoordinator,
    async_add_entities: AddConfigEntryEntitiesCallback,
    build: Callable[[PcnCoordinator, Device], list[Entity]],
) -> None:
    """Add entities for every agent now, and later for new agents and new abilities such as wake."""
    added: set[str] = set()

    @callback
    def _add() -> None:
        if coordinator.data is None:
            return
        new: list[Entity] = []
        for device in coordinator.data.agents:
            for entity in build(coordinator, device):
                if entity.unique_id and entity.unique_id not in added:
                    added.add(entity.unique_id)
                    new.append(entity)
        if new:
            async_add_entities(new)

    _add()
    coordinator.config_entry.async_on_unload(coordinator.async_add_listener(_add))


class PcnHubEntity(CoordinatorEntity[PcnCoordinator]):
    """An entity of the hub device."""

    _attr_has_entity_name = True

    def __init__(self, coordinator: PcnCoordinator, key: str) -> None:
        super().__init__(coordinator)
        self._attr_translation_key = key
        self._attr_unique_id = f"{coordinator.uid}-hub-{key}"
        health = coordinator.data.health if coordinator.data else None
        self._attr_device_info = DeviceInfo(
            identifiers={hub_identifier(coordinator)},
            name="pcn hub",
            manufacturer=MANUFACTURER,
            model="pcn-hub",
            sw_version=(health.version or None) if health else None,
        )


class PcnDeviceEntity(CoordinatorEntity[PcnCoordinator]):
    """An entity of one pcn device."""

    _attr_has_entity_name = True

    def __init__(self, coordinator: PcnCoordinator, name: str, key: str) -> None:
        super().__init__(coordinator)
        self.device_name = name
        self._attr_translation_key = key
        self._attr_unique_id = f"{coordinator.uid}-{name}-{key}"
        dev = coordinator.data.devices.get(name) if coordinator.data else None
        model = "/".join(p for p in (dev.os, dev.arch) if p) if dev else ""
        self._attr_device_info = DeviceInfo(
            identifiers={(DOMAIN, f"{coordinator.uid}-{name}")},
            name=f"pcn {name}",
            manufacturer=MANUFACTURER,
            model=model or "pcn agent",
            sw_version=(dev.version or None) if dev else None,
            via_device_id=hub_device_id(coordinator),
        )

    @property
    def device(self) -> Device | None:
        if self.coordinator.data is None:
            return None
        return self.coordinator.data.devices.get(self.device_name)

    @property
    def available(self) -> bool:
        return super().available and self.device is not None

    async def _control(self, call: Callable[[], Awaitable[Device]]) -> None:
        """Run a control call, show its answer and turn errors into readable messages."""
        try:
            device = await call()
        except NotWakeable as err:
            raise HomeAssistantError(
                translation_domain=DOMAIN,
                translation_key="not_wakeable",
                translation_placeholders={"device": self.device_name},
            ) from err
        except AuthError as err:
            raise HomeAssistantError(
                translation_domain=DOMAIN,
                translation_key="forbidden",
                translation_placeholders={"device": self.device_name},
            ) from err
        except PcnError as err:
            raise HomeAssistantError(
                translation_domain=DOMAIN,
                translation_key="command_failed",
                translation_placeholders={"device": self.device_name, "error": str(err)},
            ) from err
        self.coordinator.apply_device(device)
