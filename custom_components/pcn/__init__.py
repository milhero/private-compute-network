"""The Private Compute Network (pcn) integration."""

from __future__ import annotations

from homeassistant.const import Platform
from homeassistant.core import HomeAssistant
from homeassistant.helpers import device_registry as dr
from homeassistant.helpers.aiohttp_client import async_get_clientsession

from . import pki
from .api import PcnClient
from .const import CONF_CA, CONF_CERT, CONF_FINGERPRINT, CONF_KEY, CONF_URL, DOMAIN
from .coordinator import PcnConfigEntry, PcnCoordinator
from .entity import MANUFACTURER, hub_identifier

PLATFORMS: list[Platform] = [
    Platform.BINARY_SENSOR,
    Platform.BUTTON,
    Platform.SENSOR,
    Platform.SWITCH,
]


async def async_setup_entry(hass: HomeAssistant, entry: PcnConfigEntry) -> bool:
    """Connect to the hub with the stored certificate."""
    ctx = await hass.async_add_executor_job(
        pki.client_context, entry.data[CONF_CERT], entry.data[CONF_KEY], entry.data[CONF_CA]
    )
    client = PcnClient(
        async_get_clientsession(hass), entry.data[CONF_URL], entry.data[CONF_FINGERPRINT], ctx
    )
    coordinator = PcnCoordinator(hass, entry, client)
    await coordinator.async_config_entry_first_refresh()
    entry.runtime_data = coordinator

    # The hub device must exist before the agent devices point to it.
    health = coordinator.data.health
    dr.async_get(hass).async_get_or_create(
        config_entry_id=entry.entry_id,
        identifiers={hub_identifier(coordinator)},
        name="pcn hub",
        manufacturer=MANUFACTURER,
        model="pcn-hub",
        sw_version=(health.version or None) if health else None,
    )
    await hass.config_entries.async_forward_entry_setups(entry, PLATFORMS)
    return True


async def async_unload_entry(hass: HomeAssistant, entry: PcnConfigEntry) -> bool:
    return await hass.config_entries.async_unload_platforms(entry, PLATFORMS)


async def async_remove_config_entry_device(
    hass: HomeAssistant, entry: PcnConfigEntry, device: dr.DeviceEntry
) -> bool:
    """Allow removing a device that the hub no longer lists."""
    coordinator = entry.runtime_data
    known = {f"{coordinator.uid}-hub"}
    known.update(f"{coordinator.uid}-{name}" for name in coordinator.data.devices)
    return not any(domain == DOMAIN and ident in known for domain, ident in device.identifiers)
