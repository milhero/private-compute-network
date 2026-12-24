"""Joining, renewal and the control calls against a local TLS hub."""

from __future__ import annotations

import asyncio
import socket
from collections.abc import AsyncIterator
from datetime import datetime, timedelta, timezone
from typing import Any

import aiohttp
import pytest
from fakehub import CA, FakeHub
from pcnlib import api, pki
from pcnlib.errors import (
    ApiError,
    AuthError,
    CannotConnect,
    FingerprintMismatch,
    HubTooOld,
    InvalidCode,
    InvalidName,
    JoinRefused,
    MalformedCode,
    NameTaken,
    NotAHub,
    NotWakeable,
    NotYourHub,
    RateLimited,
    TlsError,
    WrongInvitation,
    error_from_response,
)
from pcnlib.model import Enrollment


@pytest.fixture
async def session() -> AsyncIterator[aiohttp.ClientSession]:
    async with aiohttp.ClientSession() as s:
        yield s


async def started(h: FakeHub) -> FakeHub:
    await h.start()
    return h


@pytest.fixture(autouse=True)
def ask_often(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(api, "JOIN_INTERVAL", 0.01)


async def start(
    hub: FakeHub, session: aiohttp.ClientSession, code: str, name: str = "homeassistant"
) -> api.Joining:
    return await api.Joining.start(session, await api.contact(hub.url), code, name)


async def joined(hub: FakeHub, session: aiohttp.ClientSession) -> Enrollment:
    joining = await start(hub, session, hub.invite())
    hub.let_in(joining.number)
    return await joining.wait()


async def test_join_returns_identity(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    code = hub.invite()
    joining = await start(hub, session, f" {code.lower()} ")
    waiting = asyncio.create_task(joining.wait())
    await asyncio.sleep(0.05)
    assert not waiting.done()
    hub.let_in(joining.number)
    result = await waiting

    assert result.url == hub.url
    assert result.fingerprint == hub.fingerprint
    assert result.roles == ("observer",)
    assert pki.fingerprint_pem(result.ca_pem) == hub.fingerprint
    assert pki.cert_matches_key(result.cert_pem, result.key_pem)
    assert pki.cert_common_name(result.cert_pem) == "homeassistant"
    # Neither the key nor the code leaves this side, and the nonce only after the hub's.
    assert {r[1] for r in hub.requests} == {"/v1/join"}
    assert "PRIVATE KEY" not in str(hub.requests)
    assert code.replace("-", "") not in str(hub.requests)
    assert "nonce" not in hub.requests[0][2] and "nonce" in hub.requests[1][2]


async def test_join_outlasts_a_short_failure(
    hub: FakeHub, session: aiohttp.ClientSession, monkeypatch: pytest.MonkeyPatch
) -> None:
    joining = await start(hub, session, hub.invite())
    hub.let_in(joining.number)
    call, failures = api._Connection.call, [CannotConnect("away"), CannotConnect("away")]

    async def flaky(*args: Any, **kw: Any) -> object:
        if failures:
            raise failures.pop()
        return await call(*args, **kw)

    monkeypatch.setattr(api._Connection, "call", flaky)
    assert (await joining.wait()).name == "homeassistant"


async def test_join_refused(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    joining = await start(hub, session, hub.invite())
    hub.let_in("no number")
    with pytest.raises(JoinRefused):
        await joining.wait()


async def test_join_with_a_code_nobody_made(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    hub.invite()
    with pytest.raises(InvalidCode) as err:
        await start(hub, session, "ABCD-EFGH-IJKL-MNOQ")
    assert err.value.status == 403


async def test_code_lets_one_device_in(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    code = hub.invite()
    await start(hub, session, code)
    with pytest.raises(InvalidCode):
        await start(hub, session, code)


async def test_mistakes_show_before_anything_is_sent(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    with pytest.raises(MalformedCode):
        await start(hub, session, "ABCD-EFGH")
    with pytest.raises(InvalidName):
        await start(hub, session, hub.invite(), "Home Assistant")
    assert hub.requests == []


@pytest.mark.parametrize("roles", [("client",), ("agent",), ("observer", "client"), ()])
async def test_refuses_an_invitation_for_something_else(
    hub: FakeHub, session: aiohttp.ClientSession, roles: tuple[str, ...]
) -> None:
    with pytest.raises(WrongInvitation):
        await start(hub, session, hub.invite(roles=roles))
    assert hub.invitations[0].state == "open"


@pytest.mark.parametrize(
    "impostor",
    [{"knows_code": False}, {"changes_nonce": True}],
)
async def test_impostor_gets_no_number(
    session: aiohttp.ClientSession, impostor: dict[str, bool]
) -> None:
    h = await started(FakeHub(**impostor))
    try:
        joining = await start(h, session, h.invite())
        with pytest.raises(NotYourHub):
            await joining.wait()
    except NotYourHub:
        pass
    finally:
        await h.stop()


async def test_answers_of_another_hub_do_not_fit(session: aiohttp.ClientSession) -> None:
    """Somebody in between shows a CA of their own and passes everything on to the real hub."""
    real = "sha256:" + "ab" * 32
    h = await started(FakeHub(proof_ca=real))
    try:
        with pytest.raises(InvalidCode):
            await start(h, session, h.invite())
    finally:
        await h.stop()


async def test_name_taken(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    hub.taken.add("homeassistant")
    code = hub.invite()
    with pytest.raises(NameTaken):
        await start(hub, session, code)
    # The code still works with another name.
    assert (await start(hub, session, code, "ha")).number


async def test_join_rate_limited(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    hub.rate_limited = True
    with pytest.raises(RateLimited):
        await start(hub, session, hub.invite())


async def test_hub_from_before_invitations(session: aiohttp.ClientSession) -> None:
    h = await started(FakeHub(old=True))
    try:
        with pytest.raises(HubTooOld):
            await start(h, session, h.invite())
    finally:
        await h.stop()


async def test_contact_needs_a_ca(session: aiohttp.ClientSession) -> None:
    ca = CA.create()
    leaf, key = ca.issue_server(["127.0.0.1"])
    # Without a CA in the chain, and with a real one that did not sign the certificate.
    for chain in (leaf, leaf + CA.create("copied").pem):
        h = await started(
            FakeHub(
                ca=ca,
                chain_pem=chain,
                server_key_pem=key,
                client_ca_pem=CA.create("clients").pem,
            )
        )
        try:
            with pytest.raises(NotAHub):
                await api.contact(h.url)
        finally:
            await h.stop()


async def test_join_rejects_wrong_host_name(session: aiohttp.ClientSession) -> None:
    h = await started(FakeHub(hosts=["hub.invalid"]))
    try:
        with pytest.raises(TlsError):
            await start(h, session, h.invite())
        assert h.requests == []
    finally:
        await h.stop()


async def test_contact_by_address(hub: FakeHub) -> None:
    """The address says where to connect, the URL what the hub is called."""
    found = await api.contact(f"https://pcn-1a2b3c4d.local:{hub.port}", "127.0.0.1")
    assert found.url == f"https://pcn-1a2b3c4d.local:{hub.port}"
    assert found.fingerprint == hub.fingerprint


async def test_contact_unreachable() -> None:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    with pytest.raises(CannotConnect):
        await api.contact(f"https://127.0.0.1:{port}")


async def enrolled_client(
    hub: FakeHub, session: aiohttp.ClientSession
) -> tuple[api.PcnClient, Enrollment]:
    result = await joined(hub, session)
    ctx = pki.client_context(result.cert_pem, result.key_pem, result.ca_pem)
    return api.PcnClient(session, result.url, result.fingerprint, ctx), result


async def test_hub_at_an_address_that_changes(session: aiohttp.ClientSession) -> None:
    """The certificate has only the hub's own name. Another hub's name does not do."""
    hub, other = FakeHub(), FakeHub(hosts=["pcn-00000000.local"])
    hub.hosts = [pki.hub_name(hub.fingerprint)]
    for h in (hub, other):
        await h.start()
    try:
        client, _ = await enrolled_client(hub, session)
        # Side by side, as the coordinator asks.
        answers = await asyncio.gather(*(client.health() for _ in range(5)))
        assert {a.version for a in answers} == {"test"}
        with pytest.raises(TlsError):
            await joined(other, session)
        # The name alone does not do either.
        client.set_ssl_context(pki.pinned_context(other.ca.pem))
        with pytest.raises(TlsError):
            await client.health()
    finally:
        for h in (hub, other):
            await h.stop()


async def test_renew_keeps_key_and_uses_certificate(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    hub.client_days = 20
    client, result = await enrolled_client(hub, session)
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
    client, result = await enrolled_client(hub, session)
    with pytest.raises(FingerprintMismatch):
        await client.renew(result.cert_pem, result.key_pem, CA.create("other").pem)


async def test_requests_without_certificate_are_refused(
    hub: FakeHub, session: aiohttp.ClientSession
) -> None:
    client = api.PcnClient(session, hub.url, hub.fingerprint, pki.pinned_context(hub.ca.pem))
    with pytest.raises(AuthError) as err:
        await client.devices()
    assert err.value.status == 401


async def test_read_and_control(hub: FakeHub, session: aiohttp.ClientSession) -> None:
    client, _ = await enrolled_client(hub, session)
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

    until = datetime(2026, 12, 25, 2, tzinfo=timezone(timedelta(hours=1)))
    dev = await client.extend("pc", until)
    assert hub.requests[-1][:3] == (
        "PUT",
        "/v1/devices/pc/extension",
        {"until": "2026-12-25T02:00:00+01:00"},
    )
    # The pause at bedtime waits, and shows as asked for.
    assert dev.extension is not None and dev.extension.until == until
    dev = await client.pause("pc", "after-job")
    assert (dev.paused, dev.pause_asked, dev.state) == ("", "after-job", "idle")
    dev = await client.extend("pc", None)
    assert hub.requests[-1][:2] == ("DELETE", "/v1/devices/pc/extension")
    assert dev.extension is None and dev.paused == "after-job"
    await client.pause("pc", "")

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
    client, _ = await enrolled_client(hub, session)
    await hub.stop()
    with pytest.raises(CannotConnect):
        await client.devices()


@pytest.mark.parametrize(
    ("status", "body", "joining", "cls"),
    [
        (
            403,
            {"code": "forbidden", "message": "code invalid, used or expired"},
            True,
            InvalidCode,
        ),
        (429, {"code": "forbidden", "message": "too many attempts"}, True, RateLimited),
        (409, {"code": "wrong_program", "message": "x"}, True, InvalidCode),
        (404, "404 page not found", True, HubTooOld),
        (500, None, True, ApiError),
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
def test_error_mapping(status: int, body: object, joining: bool, cls: type) -> None:
    err = error_from_response(status, body, joining=joining)
    assert type(err) is cls
    assert err.status == status
