"""Config flow: enroll Home Assistant as a device of the hub."""

from __future__ import annotations

import logging
from collections.abc import Mapping
from typing import Any

import voluptuous as vol
from homeassistant.config_entries import ConfigFlow, ConfigFlowResult
from homeassistant.helpers.aiohttp_client import async_get_clientsession

from . import api, pki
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
    FingerprintMismatch,
    InvalidCode,
    InvalidFingerprint,
    InvalidName,
    InvalidUrl,
    PcnError,
    RateLimited,
    TlsError,
)
from .model import Enrollment

_LOGGER = logging.getLogger(__name__)

# Most specific first: each error class maps to one message in strings.json.
_ERRORS: tuple[tuple[type[PcnError], str, str], ...] = (
    (InvalidUrl, CONF_URL, "invalid_url"),
    (InvalidFingerprint, CONF_FINGERPRINT, "invalid_fingerprint"),
    (InvalidName, CONF_NAME, "invalid_name"),
    (FingerprintMismatch, CONF_FINGERPRINT, "fingerprint_mismatch"),
    (TlsError, "base", "tls_error"),
    (CannotConnect, "base", "cannot_connect"),
    (InvalidCode, CONF_CODE, "invalid_code"),
    (RateLimited, "base", "rate_limited"),
)


def _error_key(err: PcnError) -> tuple[str, str]:
    for cls, field, key in _ERRORS:
        if isinstance(err, cls):
            return field, key
    return "base", "unknown"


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
    """Join the hub with a one-time code."""

    VERSION = 1

    async def _enroll(self, url: str, fingerprint: str, code: str, name: str) -> Enrollment:
        return await api.enroll(
            async_get_clientsession(self.hass),
            url,
            fingerprint,
            code,
            name,
            self.hass.async_add_executor_job,
        )

    async def async_step_user(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        errors: dict[str, str] = {}
        if user_input is not None:
            try:
                url, host, port = pki.parse_hub_url(user_input[CONF_URL])
                fingerprint = pki.normalize_fingerprint(user_input[CONF_FINGERPRINT])
                pki.validate_name(user_input[CONF_NAME])
            except PcnError as err:
                field, key = _error_key(err)
                errors[field] = key
            else:
                # One entry per hub: the CA identifies it, whatever address it is reached at.
                await self.async_set_unique_id(fingerprint)
                self._abort_if_unique_id_configured()
                try:
                    result = await self._enroll(
                        url, fingerprint, user_input[CONF_CODE], user_input[CONF_NAME]
                    )
                except PcnError as err:
                    field, key = _error_key(err)
                    errors[field] = key
                    _LOGGER.debug("Enrollment at %s failed: %s", url, err)
                except Exception:
                    _LOGGER.exception("Unexpected error during enrollment")
                    errors["base"] = "unknown"
                else:
                    title = f"pcn {host}" if port == 443 else f"pcn {host}:{port}"
                    return self.async_create_entry(title=title, data=_entry_data(result))

        defaults = dict(user_input or {})
        if CONF_CODE in errors:
            # A refused code is used up or wrong; do not offer it again.
            defaults.pop(CONF_CODE, None)
        schema = vol.Schema(
            {
                vol.Required(CONF_URL, default=defaults.get(CONF_URL, vol.UNDEFINED)): str,
                vol.Required(
                    CONF_FINGERPRINT, default=defaults.get(CONF_FINGERPRINT, vol.UNDEFINED)
                ): str,
                vol.Required(CONF_CODE, default=defaults.get(CONF_CODE, vol.UNDEFINED)): str,
                vol.Required(CONF_NAME, default=defaults.get(CONF_NAME, DEFAULT_NAME)): str,
            }
        )
        return self.async_show_form(step_id="user", data_schema=schema, errors=errors)

    async def async_step_reauth(self, entry_data: Mapping[str, Any]) -> ConfigFlowResult:
        """The hub refused the certificate: enroll again with a new code."""
        return await self.async_step_reauth_confirm()

    async def async_step_reauth_confirm(
        self, user_input: dict[str, Any] | None = None
    ) -> ConfigFlowResult:
        entry = self._get_reauth_entry()
        errors: dict[str, str] = {}
        if user_input is not None:
            try:
                result = await self._enroll(
                    entry.data[CONF_URL],
                    entry.data[CONF_FINGERPRINT],
                    user_input[CONF_CODE],
                    entry.data[CONF_NAME],
                )
            except PcnError as err:
                field, key = _error_key(err)
                errors[field] = key
                _LOGGER.debug("Enrollment at %s failed: %s", entry.data[CONF_URL], err)
            except Exception:
                _LOGGER.exception("Unexpected error during enrollment")
                errors["base"] = "unknown"
            else:
                await self.async_set_unique_id(result.fingerprint)
                self._abort_if_unique_id_mismatch()
                return self.async_update_reload_and_abort(entry, data_updates=_entry_data(result))

        return self.async_show_form(
            step_id="reauth_confirm",
            data_schema=vol.Schema({vol.Required(CONF_CODE): str}),
            errors=errors,
            description_placeholders={"name": entry.data[CONF_NAME], "url": entry.data[CONF_URL]},
        )
