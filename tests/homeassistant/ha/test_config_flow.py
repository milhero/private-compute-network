"""The setup dialog against the local hub."""

from __future__ import annotations

import asyncio
from collections.abc import Iterator
from ipaddress import ip_address
from typing import Any
from unittest.mock import AsyncMock, patch

import pytest
from fakehub import FakeHub
from homeassistant.config_entries import SOURCE_REAUTH, SOURCE_USER, SOURCE_ZEROCONF
from homeassistant.core import HomeAssistant
from homeassistant.data_entry_flow import FlowResultType
from homeassistant.helpers.service_info.zeroconf import ZeroconfServiceInfo
from pytest_homeassistant_custom_component.common import MockConfigEntry

from custom_components.pcn import api
from custom_components.pcn.const import DOMAIN

NAME = "homeassistant"


@pytest.fixture(autouse=True)
def mock_setup() -> Iterator[AsyncMock]:
    with patch("custom_components.pcn.async_setup_entry", return_value=True) as m:
        yield m


def announced(hub: FakeHub, **properties: str) -> ZeroconfServiceInfo:
    address = ip_address("127.0.0.1")
    return ZeroconfServiceInfo(
        ip_address=address,
        ip_addresses=[address],
        port=hub.port,
        hostname="127.0.0.1.",
        type="_pcn._tcp.local.",
        name="pcn-1a2b3c4d._pcn._tcp.local.",
        properties={"ca": hub.fingerprint, **properties},
    )


async def by_address(hass: HomeAssistant, url: str, code: str, name: str = NAME) -> dict[str, Any]:
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": SOURCE_USER})
    assert result["type"] is FlowResultType.FORM and not result["errors"]
    return await hass.config_entries.flow.async_configure(
        result["flow_id"], {"url": url, "code": code, "name": name}
    )


async def type_number(hass: HomeAssistant, hub: FakeHub, result: dict[str, Any]) -> dict[str, Any]:
    """Type the number the dialog shows where the invitation was made."""
    assert result["type"] is FlowResultType.SHOW_PROGRESS, result
    assert (result["step_id"], result["progress_action"]) == ("number", "number")
    hub.let_in(result["description_placeholders"]["number"])
    await asyncio.sleep(0.1)
    await hass.async_block_till_done()
    return await hass.config_entries.flow.async_configure(result["flow_id"])


async def test_join_by_address(hass: HomeAssistant, hub: FakeHub) -> None:
    result = await by_address(hass, hub.url, hub.invite())
    # Opening the dialog again changes nothing.
    again = await hass.config_entries.flow.async_configure(result["flow_id"])
    assert again["description_placeholders"] == result["description_placeholders"]
    result = await type_number(hass, hub, result)
    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["title"] == f"pcn 127.0.0.1:{hub.port}"
    assert result["result"].unique_id == hub.fingerprint
    data = result["data"]
    assert (data["url"], data["fingerprint"]) == (hub.url, hub.fingerprint)
    assert (data["name"], data["roles"]) == (NAME, ["observer"])
    assert "BEGIN CERTIFICATE" in data["cert_pem"] and "PRIVATE KEY" in data["key_pem"]


async def test_join_a_hub_that_was_found(hass: HomeAssistant, hub: FakeHub) -> None:
    result = await hass.config_entries.flow.async_init(
        DOMAIN, context={"source": SOURCE_ZEROCONF}, data=announced(hub)
    )
    assert (result["type"], result["step_id"]) == (FlowResultType.FORM, "found")
    assert hub.requests == []
    result = await hass.config_entries.flow.async_configure(
        result["flow_id"], {"code": hub.invite(), "name": NAME}
    )
    result = await type_number(hass, hub, result)
    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["data"]["url"] == hub.url


async def test_found_hub_that_is_configured_or_no_hub(hass: HomeAssistant, hub: FakeHub) -> None:
    MockConfigEntry(domain=DOMAIN, unique_id=hub.fingerprint, data={}).add_to_hass(hass)
    for info, reason in (
        (announced(hub), "already_configured"),
        (announced(hub, ca="sha256:abc"), "not_a_hub"),
    ):
        result = await hass.config_entries.flow.async_init(
            DOMAIN, context={"source": SOURCE_ZEROCONF}, data=info
        )
        assert (result["type"], result["reason"]) == (FlowResultType.ABORT, reason)


async def test_name_on_this_network(hass: HomeAssistant, hub: FakeHub) -> None:
    """A name such as pcn-1a2b3c4d.local is looked up with multicast DNS."""
    url = f"https://pcn-1a2b3c4d.local:{hub.port}"
    with (
        patch("custom_components.pcn.config_flow.AddressResolverIPv4") as resolver,
        patch.object(api, "contact", side_effect=api.contact) as contact,
    ):
        resolver.return_value.async_request = AsyncMock(return_value=False)
        result = await by_address(hass, url, hub.invite())
        assert result["errors"] == {"base": "cannot_connect"}
        contact.assert_not_called()

        resolver.return_value.async_request.return_value = True
        resolver.return_value.ip_addresses_by_version.return_value = [ip_address("127.0.0.1")]
        await hass.config_entries.flow.async_configure(
            result["flow_id"], {"url": url, "code": hub.invite(), "name": NAME}
        )
    resolver.assert_called_with(server="pcn-1a2b3c4d.local.")
    assert contact.call_args.args[:2] == (url, "127.0.0.1")


@pytest.mark.parametrize(
    ("changes", "errors"),
    [
        ({"url": "http://hub.test:7443"}, {"url": "invalid_url"}),
        ({"url": "https://127.0.0.1:1"}, {"base": "cannot_connect"}),
        ({"name": "Home Assistant"}, {"name": "invalid_name"}),
        ({"code": "ABCD"}, {"code": "malformed_code"}),
        ({"code": "AAAA-AAAA-AAAA-AAAA"}, {"code": "invalid_code"}),
    ],
)
async def test_mistakes_can_be_corrected(
    hass: HomeAssistant, hub: FakeHub, changes: dict[str, str], errors: dict[str, str]
) -> None:
    right = {"url": hub.url, "code": hub.invite(), "name": NAME}
    result = await by_address(hass, **{**right, **changes})
    assert (result["type"], result["step_id"]) == (FlowResultType.FORM, "user")
    assert result["errors"] == errors
    result = await hass.config_entries.flow.async_configure(result["flow_id"], right)
    assert (await type_number(hass, hub, result))["type"] is FlowResultType.CREATE_ENTRY


@pytest.mark.parametrize(
    ("change", "errors"),
    [
        ({"taken": {NAME}}, {"name": "name_taken"}),
        ({"rate_limited": True}, {"base": "rate_limited"}),
        ({"knows_code": False}, {"code": "invalid_code"}),
    ],
)
async def test_hub_says_no(
    hass: HomeAssistant, hub: FakeHub, change: dict[str, Any], errors: dict[str, str]
) -> None:
    for key, value in change.items():
        setattr(hub, key, value)
    assert (await by_address(hass, hub.url, hub.invite()))["errors"] == errors


async def test_invitation_for_a_computer(hass: HomeAssistant, hub: FakeHub) -> None:
    result = await by_address(hass, hub.url, hub.invite(roles=("client",)))
    assert result["errors"] == {"code": "wrong_invitation"}


async def test_too_many_wrong_numbers(hass: HomeAssistant, hub: FakeHub) -> None:
    result = await by_address(hass, hub.url, hub.invite())
    result["description_placeholders"] = {"number": "no number"}
    result = await type_number(hass, hub, result)
    assert (result["type"], result["step_id"]) == (FlowResultType.FORM, "user")
    assert result["errors"] == {"code": "refused"}
    result = await hass.config_entries.flow.async_configure(
        result["flow_id"],
        {"url": hub.url, "code": hub.invite("BBBBBBBBBBBBBBBB"), "name": NAME},
    )
    assert (await type_number(hass, hub, result))["type"] is FlowResultType.CREATE_ENTRY


async def test_closing_the_dialog_stops_asking(hass: HomeAssistant, hub: FakeHub) -> None:
    result = await by_address(hass, hub.url, hub.invite())
    hass.config_entries.flow.async_abort(result["flow_id"])
    await asyncio.sleep(0.05)
    asked = len(hub.requests)
    await asyncio.sleep(0.1)
    assert len(hub.requests) == asked


async def test_same_hub_aborts_before_using_the_code(hass: HomeAssistant, hub: FakeHub) -> None:
    MockConfigEntry(domain=DOMAIN, unique_id=hub.fingerprint, data={}).add_to_hass(hass)
    result = await by_address(hass, hub.url, hub.invite())
    assert (result["type"], result["reason"]) == (FlowResultType.ABORT, "already_configured")
    assert hub.requests == []


async def test_card_for_the_same_hub_goes_away(hass: HomeAssistant, hub: FakeHub) -> None:
    await hass.config_entries.flow.async_init(
        DOMAIN, context={"source": SOURCE_ZEROCONF}, data=announced(hub)
    )
    result = await type_number(hass, hub, await by_address(hass, hub.url, hub.invite()))
    assert result["type"] is FlowResultType.CREATE_ENTRY
    await hass.async_block_till_done()
    assert hass.config_entries.flow.async_progress() == []


async def test_joining_again(hass: HomeAssistant, hub: FakeHub) -> None:
    entry = MockConfigEntry(
        domain=DOMAIN, unique_id=hub.fingerprint, data={"url": hub.url, "name": NAME}
    )
    entry.add_to_hass(hass)
    result = await entry.start_reauth_flow(hass)
    assert (result["type"], result["step_id"]) == (FlowResultType.FORM, "reauth_confirm")
    hub.taken.add(NAME)
    code = hub.invite()
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {"code": code})
    # There is no field for the name here.
    assert result["errors"] == {"base": "name_taken"}
    hub.taken.clear()
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {"code": code})
    result = await type_number(hass, hub, result)
    assert (result["type"], result["reason"]) == (FlowResultType.ABORT, "reauth_successful")
    assert "BEGIN CERTIFICATE" in entry.data["cert_pem"]


async def test_joining_again_at_another_hub(hass: HomeAssistant, hub: FakeHub) -> None:
    entry = MockConfigEntry(
        domain=DOMAIN, unique_id="sha256:" + "ab" * 32, data={"url": hub.url, "name": NAME}
    )
    entry.add_to_hass(hass)
    result = await hass.config_entries.flow.async_init(
        DOMAIN,
        context={"source": SOURCE_REAUTH, "entry_id": entry.entry_id, "unique_id": entry.unique_id},
        data=entry.data,
    )
    result = await hass.config_entries.flow.async_configure(
        result["flow_id"], {"code": hub.invite()}
    )
    assert (result["type"], result["reason"]) == (FlowResultType.ABORT, "unique_id_mismatch")
    assert hub.requests == []
