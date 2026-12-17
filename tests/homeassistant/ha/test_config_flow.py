"""Config flow with the enrollment mocked, plus one real enrollment against the local hub."""

from __future__ import annotations

from unittest.mock import AsyncMock, patch

import pytest
from fakehub import FakeHub
from homeassistant.config_entries import SOURCE_USER
from homeassistant.core import HomeAssistant
from homeassistant.data_entry_flow import FlowResultType
from pytest_homeassistant_custom_component.common import MockConfigEntry

from custom_components.pcn.const import DOMAIN
from custom_components.pcn.errors import (
    CannotConnect,
    FingerprintMismatch,
    InvalidCode,
    PcnError,
    RateLimited,
    TlsError,
)
from custom_components.pcn.model import Enrollment

FP = "sha256:" + "ab" * 32
INPUT = {"url": "https://hub.test:7443", "fingerprint": FP, "code": "c0de", "name": "homeassistant"}
RESULT = Enrollment(
    url="https://hub.test:7443",
    fingerprint=FP,
    name="homeassistant",
    cert_pem="CERT",
    key_pem="KEY",
    ca_pem="CA",
    roles=("observer",),
)


@pytest.fixture
def mock_setup() -> AsyncMock:
    with patch("custom_components.pcn.async_setup_entry", return_value=True) as m:
        yield m


async def test_user_flow_creates_entry(hass: HomeAssistant, mock_setup: AsyncMock) -> None:
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    assert result["type"] is FlowResultType.FORM
    assert result["errors"] == {}
    with patch("custom_components.pcn.config_flow.api.enroll", return_value=RESULT) as enroll:
        result = await hass.config_entries.flow.async_configure(result["flow_id"], INPUT)
    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["title"] == "pcn hub.test:7443"
    assert result["data"] == {
        "url": "https://hub.test:7443",
        "fingerprint": FP,
        "name": "homeassistant",
        "cert_pem": "CERT",
        "key_pem": "KEY",
        "ca_pem": "CA",
        "roles": ["observer"],
    }
    assert result["result"].unique_id == FP
    assert enroll.call_args.args[1:5] == ("https://hub.test:7443", FP, "c0de", "homeassistant")


@pytest.mark.parametrize(
    ("error", "field", "key"),
    [
        (FingerprintMismatch("x"), "fingerprint", "fingerprint_mismatch"),
        (TlsError("x"), "base", "tls_error"),
        (CannotConnect("x"), "base", "cannot_connect"),
        (InvalidCode(403, "forbidden", "x"), "code", "invalid_code"),
        (RateLimited(429, "forbidden", "x"), "base", "rate_limited"),
        (PcnError("x"), "base", "unknown"),
        (RuntimeError("x"), "base", "unknown"),
    ],
)
async def test_user_flow_errors(
    hass: HomeAssistant, mock_setup: AsyncMock, error: Exception, field: str, key: str
) -> None:
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    with patch("custom_components.pcn.config_flow.api.enroll", side_effect=error):
        result = await hass.config_entries.flow.async_configure(result["flow_id"], INPUT)
    assert result["type"] is FlowResultType.FORM
    assert result["errors"] == {field: key}

    # The form keeps working after an error.
    with patch("custom_components.pcn.config_flow.api.enroll", return_value=RESULT):
        result = await hass.config_entries.flow.async_configure(result["flow_id"], INPUT)
    assert result["type"] is FlowResultType.CREATE_ENTRY


@pytest.mark.parametrize(
    ("changes", "field", "key"),
    [
        ({"url": "http://hub.test:7443"}, "url", "invalid_url"),
        ({"fingerprint": "sha256:abc"}, "fingerprint", "invalid_fingerprint"),
        ({"name": "Home Assistant"}, "name", "invalid_name"),
    ],
)
async def test_user_flow_checks_input_first(
    hass: HomeAssistant, changes: dict[str, str], field: str, key: str
) -> None:
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    with patch("custom_components.pcn.config_flow.api.enroll") as enroll:
        result = await hass.config_entries.flow.async_configure(
            result["flow_id"], {**INPUT, **changes}
        )
    assert result["errors"] == {field: key}
    enroll.assert_not_called()


async def test_same_hub_aborts_before_using_the_code(hass: HomeAssistant) -> None:
    MockConfigEntry(domain=DOMAIN, unique_id=FP, data={}).add_to_hass(hass)
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    with patch("custom_components.pcn.config_flow.api.enroll") as enroll:
        result = await hass.config_entries.flow.async_configure(
            result["flow_id"],
            {**INPUT, "url": "https://other-name.test:7443", "fingerprint": FP.upper()},
        )
    assert result["type"] is FlowResultType.ABORT
    assert result["reason"] == "already_configured"
    enroll.assert_not_called()


async def test_real_enrollment_against_local_hub(
    hass: HomeAssistant, hub: FakeHub, mock_setup: AsyncMock
) -> None:
    hub.add_code("c0de", "homeassistant", ["observer"])
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    result = await hass.config_entries.flow.async_configure(
        result["flow_id"], {**INPUT, "url": hub.url, "fingerprint": "sha256:" + "00" * 32}
    )
    assert result["errors"] == {"fingerprint": "fingerprint_mismatch"}
    assert "c0de" not in hub.used

    result = await hass.config_entries.flow.async_configure(
        result["flow_id"], {**INPUT, "url": hub.url, "fingerprint": hub.fingerprint}
    )
    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["data"]["roles"] == ["observer"]
    assert "BEGIN CERTIFICATE" in result["data"]["cert_pem"]

    # The code is used up now.
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    entry = hass.config_entries.async_entries(DOMAIN)[0]
    await hass.config_entries.async_remove(entry.entry_id)
    result = await hass.config_entries.flow.async_configure(
        result["flow_id"], {**INPUT, "url": hub.url, "fingerprint": hub.fingerprint}
    )
    assert result["errors"] == {"code": "invalid_code"}
