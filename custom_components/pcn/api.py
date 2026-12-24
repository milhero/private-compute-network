"""Async client of the pcn hub API. Plain Python, no Home Assistant imports.

Every request carries its own SSL context, so the client works on a shared aiohttp session and a
renewed certificate takes effect by swapping the context.
"""

from __future__ import annotations

import asyncio
import hmac
import ssl
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from datetime import datetime
from typing import Any
from urllib.parse import quote

import aiohttp

from . import join, pki
from .const import (
    JOB_LIMIT,
    JOIN_INTERVAL,
    PAUSE_AFTER_JOB,
    PAUSE_NOW,
    PAUSE_OFF,
    REQUEST_TIMEOUT,
    ROLE_OBSERVER,
)
from .errors import (
    CannotConnect,
    FingerprintMismatch,
    JoinRefused,
    NotYourHub,
    PcnError,
    TlsError,
    WrongInvitation,
    error_from_response,
)
from .model import (
    Device,
    Enrollment,
    Health,
    Job,
    SurfaceReport,
    parse_devices,
    parse_jobs,
)

ACTIVE_STATES = "queued,assigned,running"
# The hub caps a list at 1000 jobs.
ACTIVE_LIMIT = 1000

# Runs a blocking function off the event loop; Home Assistant passes hass.async_add_executor_job.
RunBlocking = Callable[..., Awaitable[Any]]


async def _default_run_blocking[T](func: Callable[..., T], *args: Any) -> T:
    return await asyncio.get_running_loop().run_in_executor(None, func, *args)


# What OpenSSL says when a trusted certificate is for another host name or IP address.
_OTHER_NAME = (62, 64)


class _Connection:
    """Requests to one hub, checked against its CA.

    A hub without a fixed address has only its own name in its certificate, so an address that
    somebody typed is not in there; then that name counts (see handshake in internal/client/dial.go).
    """

    def __init__(
        self, session: aiohttp.ClientSession, url: str, fingerprint: str, ssl_context: ssl.SSLContext
    ) -> None:
        self.url, _, _ = pki.parse_hub_url(url)
        self.ssl_context = ssl_context
        self._session = session
        self._own_name = pki.hub_name(fingerprint)
        self._server_name: str | None = None

    async def call(
        self,
        method: str,
        path: str,
        body: Any = None,
        *,
        joining: bool = False,
        timeout: float = REQUEST_TIMEOUT,
    ) -> Any:
        name = self._server_name
        try:
            try:
                return await self._send(name, method, path, body, joining, timeout)
            except aiohttp.ClientConnectorCertificateError as err:
                # Nothing has been sent yet.
                if getattr(err.certificate_error, "verify_code", None) not in _OTHER_NAME:
                    raise
                # Requests run side by side, so each goes by the name that it tried itself.
                name = None if name else self._own_name
                answer = await self._send(name, method, path, body, joining, timeout)
                self._server_name = name
                return answer
        except PcnError:
            raise
        except (aiohttp.ClientConnectorCertificateError, aiohttp.ClientSSLError) as err:
            raise TlsError(f"TLS with the hub failed: {err}") from err
        except ssl.SSLError as err:
            raise TlsError(f"TLS with the hub failed: {err}") from err
        except (aiohttp.ClientError, TimeoutError, OSError) as err:
            raise CannotConnect(f"hub request failed: {type(err).__name__}: {err}") from err
        except ValueError as err:
            raise CannotConnect(f"hub sent an invalid answer: {err}") from err

    async def _send(
        self, name: str | None, method: str, path: str, body: Any, joining: bool, timeout: float
    ) -> Any:
        async with self._session.request(
            method,
            self.url + path,
            json=body,
            ssl=self.ssl_context,
            server_hostname=name,
            timeout=aiohttp.ClientTimeout(total=timeout),
        ) as resp:
            if resp.status >= 300:
                try:
                    data = await resp.json(content_type=None)
                except (ValueError, aiohttp.ClientError):
                    data = None
                raise error_from_response(resp.status, data, joining=joining)
            if resp.status == 204:
                return None
            return await resp.json(content_type=None)


class PcnClient:
    """Talks to the hub with the device certificate."""

    def __init__(
        self,
        session: aiohttp.ClientSession,
        url: str,
        fingerprint: str,
        ssl_context: ssl.SSLContext,
    ) -> None:
        self._hub = _Connection(session, url, fingerprint, ssl_context)

    @property
    def url(self) -> str:
        return self._hub.url

    def set_ssl_context(self, ssl_context: ssl.SSLContext) -> None:
        """Use a new context, e.g. after the certificate was renewed."""
        self._hub.ssl_context = ssl_context

    async def request(self, method: str, path: str, body: Any = None) -> Any:
        return await self._hub.call(method, path, body)

    async def health(self) -> Health:
        data = await self.request("GET", "/v1/health")
        return Health.from_json(data if isinstance(data, dict) else {})

    async def devices(self) -> dict[str, Device]:
        return parse_devices(await self.request("GET", "/v1/devices"))

    async def jobs(self, limit: int = JOB_LIMIT) -> list[Job]:
        return parse_jobs(await self.request("GET", f"/v1/jobs?limit={int(limit)}"))

    async def active_jobs(self) -> list[Job]:
        """Every queued, assigned and running job, however old."""
        return parse_jobs(
            await self.request("GET", f"/v1/jobs?state={ACTIVE_STATES}&limit={ACTIVE_LIMIT}")
        )

    async def job(self, job_id: str) -> Job:
        data = await self.request("GET", "/v1/jobs/" + quote(job_id, safe=""))
        return Job.from_json(data if isinstance(data, dict) else {"id": job_id})

    async def surface(self) -> SurfaceReport:
        data = await self.request("GET", "/v1/surface")
        return SurfaceReport.from_json(data if isinstance(data, dict) else {})

    async def check_surface(self) -> SurfaceReport:
        """Starts a check of the open ports now; the result arrives minutes later."""
        data = await self.request("POST", "/v1/surface/check")
        return SurfaceReport.from_json(data if isinstance(data, dict) else {})

    async def _device(self, method: str, name: str, action: str, body: Any) -> Device:
        data = await self.request(method, f"/v1/devices/{quote(name, safe='')}/{action}", body)
        return Device.from_json(data if isinstance(data, dict) else {"name": name})

    async def pause(self, name: str, mode: str) -> Device:
        if mode not in (PAUSE_OFF, PAUSE_NOW, PAUSE_AFTER_JOB):
            raise ValueError(f"invalid pause mode {mode!r}")
        return await self._device("POST", name, "pause", {"mode": mode})

    async def extend(self, name: str, until: datetime | None) -> Device:
        """Let a device compute until then whatever pauses it meanwhile; None ends that."""
        if until is None:
            return await self._device("DELETE", name, "extension", None)
        return await self._device("PUT", name, "extension", {"until": until.isoformat()})

    async def wake(self, name: str) -> Device:
        return await self._device("POST", name, "wake", None)

    async def set_wake_auto(self, name: str, auto: bool) -> Device:
        return await self._device("PUT", name, "wake", {"auto": bool(auto)})

    async def pause_wake(self, name: str, seconds: int) -> Device:
        """Suspend automatic waking for that long; 0 ends the pause."""
        return await self._device("PUT", name, "wake", {"pause_for": f"{int(seconds)}s"})

    async def renew(
        self,
        cert_pem: str,
        key_pem: str,
        ca_pem: str,
        run_blocking: RunBlocking = _default_run_blocking,
    ) -> str:
        """Exchange the current certificate for a fresh one with the same key; returns the new PEM.

        The old certificate stays valid on the hub, so a lost answer does not lock us out.
        """
        name = pki.cert_common_name(cert_pem)
        csr = await run_blocking(pki.csr_for_key, name, key_pem)
        data = await self.request("POST", "/v1/renew", {"csr_pem": csr})
        if not isinstance(data, dict) or not data.get("cert_pem"):
            raise PcnError("hub sent no certificate")
        new_cert = str(data["cert_pem"])
        if data.get("ca_pem") and not hmac.compare_digest(
            pki.fingerprint_pem(str(data["ca_pem"])), pki.fingerprint_pem(ca_pem)
        ):
            raise FingerprintMismatch("hub answered with a different CA")
        if not pki.cert_matches_key(new_cert, key_pem):
            raise PcnError("renewed certificate does not belong to our key")
        return new_cert


@dataclass(frozen=True, slots=True)
class Hub:
    """A hub that answered at url, and the CA it presented."""

    url: str
    ca_pem: str
    fingerprint: str


async def contact(
    url: str,
    address: str | None = None,
    run_blocking: RunBlocking = _default_run_blocking,
    timeout: float = REQUEST_TIMEOUT,
) -> Hub:
    """Ask the hub at url for its CA. address is its IP address when the name does not resolve here."""
    base, host, port = pki.parse_hub_url(url)
    ca_pem = await run_blocking(pki.fetch_ca, address or host, host, port, timeout)
    return Hub(base, ca_pem, pki.fingerprint_pem(ca_pem))


class Joining:
    """An answered invitation: `number` has to be typed where it was made, then `wait` returns.

    The steps are those of internal/client/join.go. Neither side can choose the number: this one
    commits to its nonce, the hub sends its own, then this one reveals.
    """

    def __init__(
        self,
        hub: Hub,
        connection: _Connection,
        key_pem: str,
        key: bytes,
        request: join.Request,
        timeout: float,
    ) -> None:
        self._hub = hub
        self._connection = connection
        self._key_pem = key_pem
        self._key = key
        self._request = request
        self._timeout = timeout
        self._hub_nonce = ""

    @classmethod
    async def start(
        cls,
        session: aiohttp.ClientSession,
        hub: Hub,
        code: str,
        name: str,
        run_blocking: RunBlocking = _default_run_blocking,
        timeout: float = REQUEST_TIMEOUT,
    ) -> Joining:
        """Answer the invitation. The key is created here and never leaves this side."""
        code = join.parse_code(code)
        name = pki.validate_name(name)
        ctx = await run_blocking(pki.pinned_context, hub.ca_pem)
        key_pem, csr_pem = await run_blocking(pki.new_key_and_csr, name)
        nonce = join.new_nonce()
        request = join.Request(join.code_id(code), name, csr_pem, join.commitment(nonce))
        connection = _Connection(session, hub.url, hub.fingerprint, ctx)
        self = cls(hub, connection, key_pem, join.code_key(code), request, timeout)
        answer = await self._ask()
        if answer.get("roles") != [ROLE_OBSERVER]:
            raise WrongInvitation("the invitation is not for Home Assistant")
        self._hub_nonce = answer["nonce"]
        request.nonce = nonce
        await self._ask()
        return self

    @property
    def number(self) -> str:
        return self._request.number(self._key, self._hub.fingerprint, self._hub_nonce)

    async def wait(self) -> Enrollment:
        """Return once somebody has let this device in."""
        while True:
            try:
                answer = await self._ask()
            except CannotConnect:
                answer = {}  # The hub or the network is away for a moment.
            state = answer.get("state")
            if state == "refused":
                raise JoinRefused("too many wrong numbers were typed")
            if state == "confirmed":
                return self._enrollment(answer)
            await asyncio.sleep(JOIN_INTERVAL)

    async def _ask(self) -> dict[str, Any]:
        answer = await self._connection.call(
            "POST",
            "/v1/join",
            self._request.body(self._key, self._hub.fingerprint),
            joining=True,
            timeout=self._timeout,
        )
        nonce = answer.get("nonce") if isinstance(answer, dict) else None
        if (
            not join.valid_nonce(nonce)
            or (self._hub_nonce and nonce != self._hub_nonce)
            or not hmac.compare_digest(
                str(answer.get("proof")).encode(),
                self._request.hub_proof(self._key, self._hub.fingerprint, nonce).encode(),
            )
        ):
            raise NotYourHub("the hub that answered does not know this code")
        return answer

    def _enrollment(self, answer: dict[str, Any]) -> Enrollment:
        cert_pem = str(answer.get("cert_pem") or "")
        if not cert_pem or not pki.cert_matches_key(cert_pem, self._key_pem):
            raise PcnError("issued certificate does not belong to our key")
        return Enrollment(
            url=self._hub.url,
            fingerprint=self._hub.fingerprint,
            name=self._request.name,
            cert_pem=cert_pem,
            key_pem=self._key_pem,
            ca_pem=self._hub.ca_pem,
            roles=(ROLE_OBSERVER,),
        )
