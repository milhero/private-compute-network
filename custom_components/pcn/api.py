"""Async client of the pcn hub API. Plain Python, no Home Assistant imports.

Every request carries its own SSL context, so the client works on a shared aiohttp session and a
renewed certificate takes effect by swapping the context.
"""

from __future__ import annotations

import asyncio
import hmac
import ssl
from collections.abc import Awaitable, Callable
from typing import Any
from urllib.parse import quote

import aiohttp

from . import pki
from .const import JOB_LIMIT, PAUSE_AFTER_JOB, PAUSE_NOW, PAUSE_OFF, REQUEST_TIMEOUT
from .errors import (
    CannotConnect,
    FingerprintMismatch,
    PcnError,
    TlsError,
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


async def _call(
    session: aiohttp.ClientSession,
    method: str,
    url: str,
    ssl_context: ssl.SSLContext,
    body: Any = None,
    *,
    enrolling: bool = False,
    timeout: float = REQUEST_TIMEOUT,
) -> Any:
    try:
        async with session.request(
            method,
            url,
            json=body,
            ssl=ssl_context,
            timeout=aiohttp.ClientTimeout(total=timeout),
        ) as resp:
            if resp.status >= 300:
                try:
                    data = await resp.json(content_type=None)
                except (ValueError, aiohttp.ClientError):
                    data = None
                raise error_from_response(resp.status, data, enrolling=enrolling)
            if resp.status == 204:
                return None
            return await resp.json(content_type=None)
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


class PcnClient:
    """Talks to the hub with the device certificate."""

    def __init__(
        self, session: aiohttp.ClientSession, url: str, ssl_context: ssl.SSLContext
    ) -> None:
        self._session = session
        self._url, _, _ = pki.parse_hub_url(url)
        self._ssl = ssl_context

    @property
    def url(self) -> str:
        return self._url

    def set_ssl_context(self, ssl_context: ssl.SSLContext) -> None:
        """Use a new context, e.g. after the certificate was renewed."""
        self._ssl = ssl_context

    async def request(self, method: str, path: str, body: Any = None) -> Any:
        return await _call(self._session, method, self._url + path, self._ssl, body)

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


async def enroll(
    session: aiohttp.ClientSession,
    url: str,
    fingerprint: str,
    code: str,
    name: str,
    run_blocking: RunBlocking = _default_run_blocking,
    timeout: float = REQUEST_TIMEOUT,
) -> Enrollment:
    """Join the hub with a one-time code.

    The hub is trusted only if it presents a CA with the given fingerprint (as pcn-hub code prints
    it) and its server certificate verifies against that CA for the host name in the URL. The key
    is created here and never leaves this side.
    """
    base, host, port = pki.parse_hub_url(url)
    fp = pki.normalize_fingerprint(fingerprint)
    name = pki.validate_name(name)
    code = code.strip()

    ca_pem = await run_blocking(pki.fetch_pinned_ca, host, port, fp, timeout)
    ctx = await run_blocking(pki.pinned_context, ca_pem)
    key_pem, csr_pem = await run_blocking(pki.new_key_and_csr, name)

    data = await _call(
        session,
        "POST",
        base + "/v1/enroll",
        ctx,
        {"code": code, "name": name, "csr_pem": csr_pem},
        enrolling=True,
        timeout=timeout,
    )
    if not isinstance(data, dict) or not data.get("cert_pem") or not data.get("ca_pem"):
        raise PcnError("hub sent an incomplete enrollment answer")
    if not hmac.compare_digest(pki.fingerprint_pem(str(data["ca_pem"])), fp):
        raise FingerprintMismatch("hub answered with a different CA than it presented")
    cert_pem = str(data["cert_pem"])
    if not pki.cert_matches_key(cert_pem, key_pem):
        raise PcnError("issued certificate does not belong to our key")
    roles = tuple(str(r) for r in data.get("roles") or ())
    return Enrollment(
        url=base,
        fingerprint=fp,
        name=name,
        cert_pem=cert_pem,
        key_pem=key_pem,
        ca_pem=str(data["ca_pem"]),
        roles=roles,
    )
