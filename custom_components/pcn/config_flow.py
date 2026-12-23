"""Config flow: Home Assistant joins the network with an invitation."""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Mapping
from typing import Any

import voluptuous as vol
from homeassistant.components import zeroconf
from homeassistant.config_entries import SOURCE_REAUTH, ConfigFlow, ConfigFlowResult
from homeassistant.data_entry_flow import AbortFlow
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.service_info.zeroconf import ZeroconfServiceInfo
from zeroconf import AddressResolverIPv4, IPVersion

from . import api, join, pki
from .const import (
    CONF_CA,
    CONF_CERT,
    CONF_CODE,
    CONF_FINGERPRINT,
    CONF_KEY,
    CONF_NAME,
    CONF_ROLES,
    CONF_URL,
    DEFAULT_NAME,
    DOMAIN,
)
from .errors import (
    CannotConnect,
    HubTooOld,
    InvalidCode,
    InvalidName,
    InvalidUrl,
    JoinRefused,
    MalformedCode,
    NameTaken,
    NotAHub,
    NotYourHub,
    PcnError,
    RateLimited,
    TlsError,
    WrongInvitation,
)
from .model import Enrollment

_LOGGER = logging.getLogger(__name__)

# How long a hub on this network has to answer to its name.
_RESOLVE_MS = 3000

# Each error class maps to one message in strings.json.
_ERRORS: tuple[tuple[type[PcnError], str, str], ...] = (
    (InvalidUrl, CONF_URL, "invalid_url"),
    (InvalidName, CONF_NAME, "invalid_name"),
    (NameTaken, CONF_NAME, "name_taken"),
    (MalformedCode, CONF_CODE, "malformed_code"),
    (InvalidCode, CONF_CODE, "invalid_code"),
    (NotYourHub, CONF_CODE, "invalid_code"),
    (WrongInvitation, CONF_CODE, "wrong_invitation"),
    (JoinRefused, CONF_CODE, "refused"),
    (HubTooOld, "base", "hub_too_old"),
    (NotAHub, "base", "not_a_hub"),
    (TlsError, "base", "tls_error"),
    (CannotConnect, "base", "cannot_connect"),
    (RateLimited, "base", "rate_limited"),
)


def _entry_data(result: Enrollment) -> dict[str, Any]:
    return {
        CONF_URL: result.url,
        CONF_FINGERPRINT: result.fingerprint,
        CONF_NAME: result.name,
        CONF_CERT: result.cert_pem,
        CONF_KEY: result.key_pem,
        CONF_CA: result.ca_pem,
        CONF_ROLES: list(result.roles),
    }


class PcnConfigFlow(ConfigFlow, domain=DOMAIN):
    """Join with a code from `pcn invite`, then show the number that lets this device in."""

    VERSION = 1

    def __init__(self) -> None:
        self._found: str | None = None
        self._entered: dict[str, Any] = {}
        self._errors: dict[str, str] = {}
        self._joining: api.Joining | None = None
        self._waiting: asyncio.Task[Enrollment] | None = None

    async def async_step_zeroconf(self, discovery_info: ZeroconfServiceInfo) -> ConfigFlowResult:
        """A hub announced itself. Whether it is the right one shows when joining."""
        fingerprint = discovery_info.properties.get("ca")
        if not pki.is_fingerprint(fingerprint):
            return self.async_abort(reason="not_a_hub")
        # One entry per hub: the CA identifies it, whatever address it is reached at.
        await self.async_set_unique_id(fingerprint)
        self._abort_if_unique_id_configured()
        host = discovery_info.hostname.rstrip(".")
        self._found = f"https://{host}:{discovery_info.port}"
        self.context["title_placeholders"] = {"name": host}
        return await self.async_step_found()

    async def async_step_found(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        """Join a hub that was found on the network."""
        assert self._found is not None
        if user_input is not None and await self._start({**user_input, CONF_URL: self._found}):
            return await self.async_step_number()
        return self._form("found", {vol.Required(CONF_CODE): str, **self._name_field()})

    async def async_step_user(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        """Join a hub by its address."""
        if user_input is not None and await self._start(user_input):
            return await self.async_step_number()
        url = vol.Required(CONF_URL, default=self._entered.get(CONF_URL, vol.UNDEFINED))
        return self._form("user", {url: str, vol.Required(CONF_CODE): str, **self._name_field()})

    async def async_step_reauth(self, entry_data: Mapping[str, Any]) -> ConfigFlowResult:
        """The hub refused the certificate: join again."""
        return await self.async_step_reauth_confirm()

    async def async_step_reauth_confirm(
        self, user_input: dict[str, Any] | None = None
    ) -> ConfigFlowResult:
        entry = self._get_reauth_entry()
        if user_input is not None and await self._start(
            {**user_input, CONF_URL: entry.data[CONF_URL], CONF_NAME: entry.data[CONF_NAME]}
        ):
            return await self.async_step_number()
        return self._form(
            "reauth_confirm",
            {vol.Required(CONF_CODE): str},
            {"name": entry.data[CONF_NAME], "url": entry.data[CONF_URL]},
        )

    async def async_step_number(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        """Show the number until somebody has typed it where the invitation was made."""
        assert self._joining is not None
        if self._waiting is None:
            self._waiting = self.hass.async_create_task(self._joining.wait(), "pcn join")
        if not self._waiting.done():
            number = self._joining.number
            return self.async_show_progress(
                step_id="number",
                progress_action="number",
                description_placeholders={"number": f"{number[:3]} {number[3:]}"},
                progress_task=self._waiting,
            )
        return self.async_show_progress_done(next_step_id="finish")

    async def async_step_finish(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        """Keep the certificate, or go back to the form with what went wrong."""
        assert self._waiting is not None
        waited, self._waiting, self._joining = self._waiting, None, None
        try:
            result = await waited
        except Exception as err:  # noqa: BLE001
            self._failed(err)
            if self.source == SOURCE_REAUTH:
                return await self.async_step_reauth_confirm()
            return await (self.async_step_found() if self._found else self.async_step_user())
        if self.source == SOURCE_REAUTH:
            return self.async_update_reload_and_abort(
                self._get_reauth_entry(), data_updates=_entry_data(result)
            )
        self._abort_if_unique_id_configured()
        _, host, port = pki.parse_hub_url(result.url)
        title = f"pcn {host}" if port == 443 else f"pcn {host}:{port}"
        if host.endswith(".local"):
            title = "Private Compute Network"
        return self.async_create_entry(title=title, data=_entry_data(result))

    async def _start(self, entered: dict[str, Any]) -> bool:
        """Answer the invitation. On a failure the form shows why."""
        self._entered = entered
        try:
            url, host, _ = pki.parse_hub_url(entered[CONF_URL])
            join.parse_code(entered[CONF_CODE])
            pki.validate_name(entered[CONF_NAME])
            run = self.hass.async_add_executor_job
            hub = await api.contact(url, await self._resolve(host), run)
            # Before the code is used up. A card for the same hub may be open next to this dialog.
            await self.async_set_unique_id(hub.fingerprint, raise_on_progress=False)
            if self.source == SOURCE_REAUTH:
                self._abort_if_unique_id_mismatch()
            else:
                self._abort_if_unique_id_configured()
            self._joining = await api.Joining.start(
                async_get_clientsession(self.hass), hub, entered[CONF_CODE], entered[CONF_NAME], run
            )
        except AbortFlow:
            raise
        except Exception as err:  # noqa: BLE001
            self._failed(err)
            return False
        return True

    async def _resolve(self, host: str) -> str | None:
        """Look up a name such as pcn-1a2b3c4d.local; not every installation can do that itself."""
        if not host.endswith(".local"):
            return None
        shared = await zeroconf.async_get_async_instance(self.hass)
        resolver = AddressResolverIPv4(server=f"{host}.")
        if not await resolver.async_request(shared.zeroconf, _RESOLVE_MS):
            raise CannotConnect(f"nobody on this network answers to {host}")
        return str(resolver.ip_addresses_by_version(IPVersion.V4Only)[0])

    def _failed(self, err: Exception) -> None:
        for cls, field, key in _ERRORS:
            if isinstance(err, cls):
                _LOGGER.debug("Joining failed: %s", err)
                # The form for joining again has only the code.
                alone = self.source == SOURCE_REAUTH and field != CONF_CODE
                self._errors = {"base" if alone else field: key}
                return
        _LOGGER.error("Unexpected error while joining", exc_info=err)
        self._errors = {"base": "unknown"}

    def _name_field(self) -> dict[Any, Any]:
        default = self._entered.get(CONF_NAME, DEFAULT_NAME)
        return {vol.Required(CONF_NAME, default=default): str}

    def _form(
        self, step: str, fields: dict[Any, Any], placeholders: dict[str, str] | None = None
    ) -> ConfigFlowResult:
        errors, self._errors = self._errors, {}
        return self.async_show_form(
            step_id=step,
            data_schema=vol.Schema(fields),
            errors=errors,
            description_placeholders=placeholders,
        )
