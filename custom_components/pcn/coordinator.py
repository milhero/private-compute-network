"""Polls the hub, renews the certificate and fires job events."""

from __future__ import annotations

import asyncio
import logging
from datetime import UTC, datetime

from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import ConfigEntryAuthFailed
from homeassistant.helpers.update_coordinator import DataUpdateCoordinator, UpdateFailed

from . import pki
from .api import PcnClient
from .const import (
    CONF_CA,
    CONF_CERT,
    CONF_KEY,
    DOMAIN,
    JOB_LIMIT,
    POLL_INTERVAL,
    RENEW_BEFORE,
    RENEW_RETRY,
)
from .errors import ApiError, AuthError, PcnError
from .model import Device, Job, JobTracker, Snapshot, SurfaceReport, SurfaceWatch, merge_jobs

_LOGGER = logging.getLogger(__name__)

# Jobs that left both polled lists are fetched one by one, at most this many per poll.
_MAX_LOOKUPS = 10

type PcnConfigEntry = ConfigEntry[PcnCoordinator]


class PcnCoordinator(DataUpdateCoordinator[Snapshot]):
    """Keeps one snapshot of the hub, refreshed every few seconds."""

    config_entry: PcnConfigEntry

    def __init__(self, hass: HomeAssistant, entry: PcnConfigEntry, client: PcnClient) -> None:
        super().__init__(
            hass,
            _LOGGER,
            config_entry=entry,
            name=DOMAIN,
            update_interval=POLL_INTERVAL,
        )
        self.client = client
        self.tracker = JobTracker()
        self.surface_watch = SurfaceWatch()
        self._not_after = pki.cert_not_after(entry.data[CONF_CERT])
        self._renew_after = datetime.min.replace(tzinfo=UTC)

    @property
    def uid(self) -> str:
        """Stable prefix for unique IDs: the hub's CA fingerprint."""
        return self.config_entry.unique_id or self.config_entry.entry_id

    @property
    def cert_expires(self) -> datetime:
        return self._not_after

    async def _async_update_data(self) -> Snapshot:
        now = datetime.now(UTC)
        if now >= self._not_after:
            raise ConfigEntryAuthFailed("the certificate of this device has expired")
        if self._not_after - now < RENEW_BEFORE and now >= self._renew_after:
            await self._renew(now)

        try:
            devices, recent, active, health, surface = await asyncio.gather(
                self.client.devices(),
                self.client.jobs(JOB_LIMIT),
                self.client.active_jobs(),
                self.client.health(),
                self._read_surface(),
            )
        except AuthError as err:
            if err.status == 401:
                raise ConfigEntryAuthFailed(str(err)) from err
            raise UpdateFailed(str(err)) from err
        except PcnError as err:
            raise UpdateFailed(str(err)) from err

        jobs_by_id = merge_jobs(recent, active)
        await self._look_up_missing(jobs_by_id)
        for event_type, data in self.tracker.update(jobs_by_id.values()):
            self.hass.bus.async_fire(event_type, data)
        for event_type, data in self.surface_watch.update(surface):
            self.hass.bus.async_fire(event_type, data)

        return Snapshot(
            devices=devices, jobs=recent, health=health, jobs_by_id=jobs_by_id, surface=surface
        )

    async def _read_surface(self) -> SurfaceReport | None:
        """The attack surface report; None from a hub that has none or does not let us read it."""
        try:
            return await self.client.surface()
        except ApiError as err:
            _LOGGER.debug("No attack surface report: %s", err)
            return None

    async def _look_up_missing(self, jobs_by_id: dict[str, Job]) -> None:
        """Fetch jobs seen open before that are in neither list now, to learn how they ended."""
        for job_id in self.tracker.missing(jobs_by_id)[:_MAX_LOOKUPS]:
            try:
                jobs_by_id[job_id] = await self.client.job(job_id)
            except ApiError as err:
                if err.status == 404:
                    self.tracker.forget(job_id)
                _LOGGER.debug("Cannot read job %s: %s", job_id, err)
            except PcnError as err:
                _LOGGER.debug("Cannot read job %s: %s", job_id, err)
                return

    async def _renew(self, now: datetime) -> None:
        entry = self.config_entry
        try:
            cert_pem = await self.client.renew(
                entry.data[CONF_CERT],
                entry.data[CONF_KEY],
                entry.data[CONF_CA],
                self.hass.async_add_executor_job,
            )
            ctx = await self.hass.async_add_executor_job(
                pki.client_context, cert_pem, entry.data[CONF_KEY], entry.data[CONF_CA]
            )
        except (PcnError, ValueError) as err:
            self._renew_after = now + RENEW_RETRY
            _LOGGER.warning(
                "Renewing the pcn certificate failed, retrying in %s: %s", RENEW_RETRY, err
            )
            return
        self.client.set_ssl_context(ctx)
        self._not_after = pki.cert_not_after(cert_pem)
        self.hass.config_entries.async_update_entry(entry, data={**entry.data, CONF_CERT: cert_pem})
        _LOGGER.info("Renewed the pcn certificate, valid until %s", self._not_after.isoformat())

    def apply_device(self, device: Device) -> None:
        """Show the answer of a control call at once, without waiting for the next poll."""
        if self.data is None or not device.name:
            return
        devices = dict(self.data.devices)
        devices[device.name] = device
        self.async_set_updated_data(
            Snapshot(
                devices=devices,
                jobs=self.data.jobs,
                health=self.data.health,
                jobs_by_id=self.data.jobs_by_id,
                surface=self.data.surface,
            )
        )
