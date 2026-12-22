"""Enrollment, renewal and the control calls against a local TLS hub."""

from __future__ import annotations

import socket
from collections.abc import AsyncIterator

import aiohttp
import pytest
from fakehub import CA, FakeHub
from pcnlib import api, pki
from pcnlib.errors import (
    ApiError,
    AuthError,
    CannotConnect,
    FingerprintMismatch,
    InvalidCode,
    InvalidName,
    NotWakeable,
    RateLimited,
    TlsError,
    error_from_response,
)


@pytest.fixture
async def session() -> AsyncIterator[aiohttp.ClientSession]:
    async with aiohttp.ClientSession() as s:
        yield s


async def started(h: FakeHub) -> FakeHub:
    await h.start()
    return h


async def test_enroll_pins_ca_and_returns_identity(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    hub.add_code("c0de", "homeassistant", ["observer"])
    result = await api.enroll(
        session, hub.url + "/", hub.fingerprint.upper(), " c0de ", "homeassistant"
    )

    assert result.url == hub.url
    assert result.fingerprint == hub.fingerprint
    assert result.roles == ("observer",)
    assert pki.fingerprint_pem(result.ca_pem) == hub.fingerprint
    assert pki.cert_matches_key(result.cert_pem, result.key_pem)
    assert pki.cert_common_name(result.cert_pem) == "homeassistant"
    enroll = [r for r in hub.requests if r[1] == "/v1/enroll"]
    assert len(enroll) == 1
    # The key never leaves this side.
    assert "PRIVATE KEY" not in str(enroll[0][2])


async def test_enroll_wrong_fingerprint_sends_nothing(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    hub.add_code("c0de", "homeassistant", ["observer"])
    with pytest.raises(FingerprintMismatch):
        await api.enroll(session, hub.url, "sha256:" + "00" * 32, "c0de", "homeassistant")
    assert hub.requests == []
    assert "c0de" not in hub.used


async def test_enroll_rejects_chain_without_ca(session: aiohttp.ClientSession) -> None:
    ca = CA.create()
    leaf, key = ca.issue_server(["127.0.0.1"])
    h = await started(
        FakeHub(ca=ca, chain_pem=leaf, server_key_pem=key, client_ca_pem=CA.create("clients").pem)
    )
    try:
        with pytest.raises(FingerprintMismatch):
            await api.enroll(session, h.url, h.fingerprint, "c0de", "homeassistant")
    finally:
        await h.stop()


async def test_enroll_rejects_leaf_not_signed_by_pinned_ca(session: aiohttp.ClientSession) -> None:
    """An impostor may copy the real CA certificate into its chain; it cannot sign with it."""
    real, fake = CA.create(), CA.create("impostor")
    leaf, key = fake.issue_server(["127.0.0.1"])
    h = await started(FakeHub(ca=fake, chain_pem=leaf + real.pem, server_key_pem=key))
    h.add_code("c0de", "homeassistant", ["observer"])
    try:
        with pytest.raises(TlsError):
            await api.enroll(session, h.url, pki.fingerprint_der(real.der), "c0de", "homeassistant")
        assert h.requests == []
    finally:
        await h.stop()


async def test_enroll_rejects_wrong_host_name(session: aiohttp.ClientSession) -> None:
    h = await started(FakeHub(hosts=["hub.invalid"]))
    h.add_code("c0de", "homeassistant", ["observer"])
    try:
        with pytest.raises(TlsError):
            await api.enroll(session, h.url, h.fingerprint, "c0de", "homeassistant")
        assert h.requests == []
    finally:
        await h.stop()


async def test_enroll_rejects_different_ca_in_answer(session: aiohttp.ClientSession) -> None:
    h = await started(FakeHub(answer_ca_pem=CA.create("other").pem))
    h.add_code("c0de", "homeassistant", ["observer"])
    try:
        with pytest.raises(FingerprintMismatch):
            await api.enroll(session, h.url, h.fingerprint, "c0de", "homeassistant")
    finally:
        await h.stop()


@pytest.mark.parametrize(
    ("code", "name"),
    [("unknown", "homeassistant"), ("c0de", "other-name")],
)
async def test_enroll_invalid_code(
    hub: FakeHub, session: aiohttp.ClientSession, code: str, name: str
) -> None:
    hub.add_code("c0de", "homeassistant", ["observer"])
    with pytest.raises(InvalidCode) as err:
        await api.enroll(session, hub.url, hub.fingerprint, code, name)
    assert err.value.status == 403


async def test_enroll_code_works_once(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    hub.add_code("c0de", "homeassistant", ["observer"])
    await api.enroll(session, hub.url, hub.fingerprint, "c0de", "homeassistant")
    with pytest.raises(InvalidCode):
        await api.enroll(session, hub.url, hub.fingerprint, "c0de", "homeassistant")


async def test_enroll_rate_limited(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    hub.rate_limited = True
    with pytest.raises(RateLimited):
        await api.enroll(session, hub.url, hub.fingerprint, "c0de", "homeassistant")


async def test_enroll_invalid_name_is_checked_locally(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    with pytest.raises(InvalidName):
        await api.enroll(session, hub.url, hub.fingerprint, "c0de", "Home Assistant")
    assert hub.requests == []


async def test_enroll_unreachable(session: aiohttp.ClientSession) -> None:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    with pytest.raises(CannotConnect):
        await api.enroll(
            session, f"https://127.0.0.1:{port}", "sha256:" + "00" * 32, "c", "homeassistant"
        )


async def enrolled_client(
    hub: FakeHub, session: aiohttp.ClientSession, roles: list[str]
) -> tuple[api.PcnClient, object]:
    hub.add_code("c0de", "homeassistant", roles)
    result = await api.enroll(session, hub.url, hub.fingerprint, "c0de", "homeassistant")
    ctx = pki.client_context(result.cert_pem, result.key_pem, result.ca_pem)
    return api.PcnClient(session, result.url, ctx), result


async def test_renew_keeps_key_and_uses_certificate(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    hub.client_days = 20
    client, result = await enrolled_client(hub, session, ["observer"])
    assert pki.needs_renewal(result.cert_pem)

    hub.client_days = 90
    new_cert = await client.renew(result.cert_pem, result.key_pem, result.ca_pem)
    assert pki.cert_matches_key(new_cert, result.key_pem)
    assert not pki.needs_renewal(new_cert)
    method, path, body, cn = hub.requests[-1]
    assert (method, path, cn) == ("POST", "/v1/renew", "homeassistant")
    assert "CERTIFICATE REQUEST" in body["csr_pem"]

    # The renewed certificate works.
    client.set_ssl_context(pki.client_context(new_cert, result.key_pem, result.ca_pem))
    hub.devices = [{"name": "pc", "roles": ["agent"], "online": True}]
    assert list(await client.devices()) == ["pc"]


async def test_renew_rejects_other_ca(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    client, result = await enrolled_client(hub, session, ["observer"])
    with pytest.raises(FingerprintMismatch):
        await client.renew(result.cert_pem, result.key_pem, CA.create("other").pem)


async def test_requests_without_certificate_are_refused(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    client = api.PcnClient(session, hub.url, pki.pinned_context(hub.ca.pem))
    with pytest.raises(AuthError) as err:
        await client.devices()
    assert err.value.status == 401


async def test_read_and_control(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    client, _ = await enrolled_client(hub, session, ["observer"])
    hub.devices = [
        {
            "name": "pc",
            "roles": ["agent"],
            "online": True,
            "wake": {"auto": False, "idle_off": "15m0s"},
        },
        {"name": "mac", "roles": ["agent", "client"], "online": True},
    ]
    hub.jobs = [
        {"id": f"j{i}", "spec": {"project": "p", "name": "t"}, "state": "queued"} for i in range(60)
    ]
    hub.health = {"version": "1.2.3", "queued": 60, "running": 0, "blobs_used": 1, "blob_quota": 2}

    assert set(await client.devices()) == {"pc", "mac"}
    assert len(await client.jobs(50)) == 50
    assert (await client.job("j55")).id == "j55"
    health = await client.health()
    assert (health.version, health.queued) == ("1.2.3", 60)

    dev = await client.pause("pc", "after-job")
    assert dev.paused == "after-job" and dev.state == "paused"
    assert hub.requests[-1][:3] == ("POST", "/v1/devices/pc/pause", {"mode": "after-job"})
    dev = await client.pause("pc", "")
    assert dev.paused == "" and hub.requests[-1][2] == {"mode": ""}
    await client.pause("pc", "now")
    assert hub.requests[-1][2] == {"mode": "now"}
    with pytest.raises(ValueError):
        await client.pause("pc", "later")

    dev = await client.set_wake_auto("pc", True)
    assert dev.wake is not None and dev.wake.auto
    assert hub.requests[-1][:3] == ("PUT", "/v1/devices/pc/wake", {"auto": True})
    dev = await client.pause_wake("pc", 3 * 3600)
    assert hub.requests[-1][:3] == ("PUT", "/v1/devices/pc/wake", {"pause_for": "10800s"})
    assert dev.wake is not None and dev.wake.auto and dev.wake.paused_until is not None
    dev = await client.pause_wake("pc", 0)
    assert dev.wake is not None and dev.wake.paused_until is None
    assert (await client.wake("pc")).name == "pc"
    assert hub.requests[-1][:2] == ("POST", "/v1/devices/pc/wake")
    with pytest.raises(NotWakeable):
        await client.wake("mac")
    with pytest.raises(ApiError) as err:
        await client.pause("nope", "now")
    assert err.value.status == 404 and err.value.code == "not_found"


async def test_unreachable_after_setup(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    client, _ = await enrolled_client(hub, session, ["observer"])
    await hub.stop()
    with pytest.raises(CannotConnect):
        await client.devices()


@pytest.mark.parametrize(
    ("status", "body", "enrolling", "cls"),
    [
        (
            403,
            {"code": "forbidden", "message": "join code invalid, used or expired"},
            True,
            InvalidCode,
        ),
        (429, {"code": "forbidden", "message": "too many attempts"}, True, RateLimited),
        (
            401,
            {"code": "unauthorized", "message": "certificate revoked or unknown"},
            False,
            AuthError,
        ),
        (403, {"code": "forbidden", "message": "role not permitted"}, False, AuthError),
        (409, {"code": "not_wakeable", "message": "no MAC"}, False, NotWakeable),
        (409, {"code": "conflict", "message": "x"}, False, ApiError),
        (500, "not json", False, ApiError),
    ],
)
def test_error_mapping(status: int, body: object, enrolling: bool, cls: type) -> None:
    err = error_from_response(status, body, enrolling=enrolling)
    assert type(err) is cls
    assert err.status == status
