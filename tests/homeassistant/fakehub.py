"""A small stand-in for pcn-hub: its own CA, TLS 1.3 with optional client certificates, and the
routes the integration uses. Certificates are built like internal/pki/ca.go builds them."""

from __future__ import annotations

import asyncio
import ipaddress
import os
import ssl
import tempfile
from dataclasses import dataclass, field
from datetime import UTC, datetime, timedelta
from typing import Any

from aiohttp import web
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import ExtendedKeyUsageOID, NameOID
from pcnlib import join

ROLE_PREFIX = "pcn:role:"


def _pem(cert: x509.Certificate) -> str:
    return cert.public_bytes(serialization.Encoding.PEM).decode()


def _key_pem(key: ec.EllipticCurvePrivateKey) -> str:
    return key.private_bytes(
        serialization.Encoding.PEM,
        serialization.PrivateFormat.TraditionalOpenSSL,
        serialization.NoEncryption(),
    ).decode()


def _name(cn: str) -> x509.Name:
    return x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, cn)])


@dataclass
class CA:
    key: ec.EllipticCurvePrivateKey
    cert: x509.Certificate

    @classmethod
    def create(cls, cn: str = "pcn test CA") -> CA:
        key = ec.generate_private_key(ec.SECP256R1())
        now = datetime.now(UTC)
        cert = (
            x509.CertificateBuilder()
            .subject_name(_name(cn))
            .issuer_name(_name(cn))
            .public_key(key.public_key())
            .serial_number(x509.random_serial_number())
            .not_valid_before(now - timedelta(minutes=1))
            .not_valid_after(now + timedelta(days=3650))
            .add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
            .add_extension(
                x509.KeyUsage(
                    digital_signature=False,
                    content_commitment=False,
                    key_encipherment=False,
                    data_encipherment=False,
                    key_agreement=False,
                    key_cert_sign=True,
                    crl_sign=True,
                    encipher_only=False,
                    decipher_only=False,
                ),
                critical=True,
            )
            .add_extension(
                x509.SubjectKeyIdentifier.from_public_key(key.public_key()), critical=False
            )
            .sign(key, hashes.SHA256())
        )
        return cls(key, cert)

    @property
    def pem(self) -> str:
        return _pem(self.cert)

    @property
    def der(self) -> bytes:
        return self.cert.public_bytes(serialization.Encoding.DER)

    def _leaf(self, subject: str, public_key: Any, days: float) -> x509.CertificateBuilder:
        now = datetime.now(UTC)
        ski = self.cert.extensions.get_extension_for_class(x509.SubjectKeyIdentifier).value
        return (
            x509.CertificateBuilder()
            .subject_name(_name(subject))
            .issuer_name(self.cert.subject)
            .public_key(public_key)
            .serial_number(x509.random_serial_number())
            .not_valid_before(now - timedelta(minutes=1))
            .not_valid_after(now + timedelta(days=days))
            .add_extension(
                x509.AuthorityKeyIdentifier.from_issuer_subject_key_identifier(ski), critical=False
            )
        )

    def issue_server(self, hosts: list[str]) -> tuple[str, str]:
        key = ec.generate_private_key(ec.SECP256R1())
        names: list[x509.GeneralName] = []
        for h in hosts:
            try:
                names.append(x509.IPAddress(ipaddress.ip_address(h)))
            except ValueError:
                names.append(x509.DNSName(h))
        cert = (
            self._leaf("pcn-hub", key.public_key(), 730)
            .add_extension(x509.SubjectAlternativeName(names), critical=False)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.SERVER_AUTH]), critical=False)
            .sign(self.key, hashes.SHA256())
        )
        return _pem(cert), _key_pem(key)

    def issue_client(self, csr_pem: str, name: str, roles: list[str], days: float = 90) -> str:
        csr = x509.load_pem_x509_csr(csr_pem.encode())
        if not csr.is_signature_valid:
            raise ValueError("CSR signature")
        cn = csr.subject.get_attributes_for_oid(NameOID.COMMON_NAME)[0].value
        if cn != name:
            raise ValueError(f"CSR name {cn!r} does not match {name!r}")
        uris = [x509.UniformResourceIdentifier(ROLE_PREFIX + r) for r in roles]
        cert = (
            self._leaf(name, csr.public_key(), days)
            .add_extension(x509.SubjectAlternativeName(uris), critical=False)
            .add_extension(x509.ExtendedKeyUsage([ExtendedKeyUsageOID.CLIENT_AUTH]), critical=False)
            .sign(self.key, hashes.SHA256())
        )
        return _pem(cert)


def cert_roles(cert: x509.Certificate) -> list[str]:
    try:
        san = cert.extensions.get_extension_for_class(x509.SubjectAlternativeName).value
    except x509.ExtensionNotFound:
        return []
    return [
        u.removeprefix(ROLE_PREFIX)
        for u in san.get_values_for_type(x509.UniformResourceIdentifier)
        if u.startswith(ROLE_PREFIX)
    ]


def server_context(chain_pem: str, key_pem: str, client_ca_pem: str) -> ssl.SSLContext:
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_3
    fd, path = tempfile.mkstemp(suffix=".pem")
    try:
        with os.fdopen(fd, "w") as fh:
            fh.write(chain_pem + key_pem)
        ctx.load_cert_chain(path)
    finally:
        os.unlink(path)
    ctx.load_verify_locations(cadata=client_ca_pem)
    ctx.verify_mode = ssl.CERT_OPTIONAL
    return ctx


def _err(status: int, code: str, message: str) -> web.Response:
    return web.json_response({"code": code, "message": message}, status=status)


@dataclass
class Invitation:
    code: str
    roles: list[str]
    state: str = "open"
    nonce: str = field(default_factory=join.new_nonce)
    request: join.Request | None = None


@dataclass
class FakeHub:
    """Routes and state; start() serves them on 127.0.0.1 with TLS."""

    ca: CA = field(default_factory=CA.create)
    hosts: list[str] = field(default_factory=lambda: ["127.0.0.1", "localhost"])
    # Chain the server presents; None means leaf plus the hub CA, as the Go hub does.
    chain_pem: str | None = None
    server_key_pem: str | None = None
    invitations: list[Invitation] = field(default_factory=list)
    # Names of devices that are in the network.
    taken: set[str] = field(default_factory=set)
    client_days: float = 90
    # An impostor: it does not know the code, passes on what a hub with another CA says, or sends
    # another nonce once it has seen the device's.
    knows_code: bool = True
    proof_ca: str | None = None
    changes_nonce: bool = False
    # A hub from before invitations.
    old: bool = False
    # CA that client certificates are checked against; OpenSSL also completes the server chain
    # from it, so a test that wants a chain without the hub CA sets an unrelated one here.
    client_ca_pem: str | None = None
    rate_limited: bool = False
    # Device names whose certificates the hub no longer accepts.
    revoked: set[str] = field(default_factory=set)
    devices: list[dict[str, Any]] = field(default_factory=list)
    jobs: list[dict[str, Any]] = field(default_factory=list)
    health: dict[str, Any] = field(
        default_factory=lambda: {"version": "test", "queued": 0, "running": 0}
    )
    # The attack surface report; None answers 404 like a hub without it.
    surface: dict[str, Any] | None = None
    requests: list[tuple[str, str, Any, str | None]] = field(default_factory=list)
    port: int = 0
    _runner: web.AppRunner | None = None

    @property
    def url(self) -> str:
        return f"https://127.0.0.1:{self.port}"

    @property
    def fingerprint(self) -> str:
        from hashlib import sha256

        return "sha256:" + sha256(self.ca.der).hexdigest()

    def invite(self, code: str = "ABCDEFGHIJKLMNOP", roles: tuple[str, ...] = ("observer",)) -> str:
        """Make an invitation and return its code as people see it."""
        self.invitations.append(Invitation(code, list(roles)))
        return "-".join(code[i : i + 4] for i in range(0, 16, 4))

    def let_in(self, number: str) -> None:
        """Type the number that the new device shows."""
        inv = next(i for i in self.invitations if i.state == "answered")
        assert inv.request is not None
        want = inv.request.number(join.code_key(inv.code), self.fingerprint, inv.nonce)
        inv.state = "confirmed" if number.replace(" ", "") == want else "refused"

    async def start(self) -> None:
        if self.chain_pem is None:
            leaf, self.server_key_pem = self.ca.issue_server(self.hosts)
            self.chain_pem = leaf + self.ca.pem
        assert self.server_key_pem is not None
        app = web.Application(middlewares=[self._auth])
        if not self.old:
            app.router.add_post("/v1/join", self._join)
        app.router.add_post("/v1/renew", self._renew)
        app.router.add_get("/v1/health", self._health)
        app.router.add_get("/v1/devices", self._devices)
        app.router.add_get("/v1/jobs", self._list_jobs)
        app.router.add_get("/v1/jobs/{id}", self._get_job)
        app.router.add_post("/v1/devices/{name}/pause", self._pause)
        app.router.add_put("/v1/devices/{name}/extension", self._extend)
        app.router.add_delete("/v1/devices/{name}/extension", self._end_extension)
        app.router.add_post("/v1/devices/{name}/wake", self._wake)
        app.router.add_put("/v1/devices/{name}/wake", self._wake_settings)
        app.router.add_get("/v1/surface", self._surface)
        app.router.add_post("/v1/surface/check", self._check_surface)
        self._runner = web.AppRunner(app)
        await self._runner.setup()
        ctx = await asyncio.get_running_loop().run_in_executor(
            None,
            server_context,
            self.chain_pem,
            self.server_key_pem,
            self.client_ca_pem or self.ca.pem,
        )
        site = web.TCPSite(self._runner, "127.0.0.1", 0, ssl_context=ctx)
        await site.start()
        self.port = site._server.sockets[0].getsockname()[1]  # type: ignore[union-attr]

    async def stop(self) -> None:
        if self._runner:
            await self._runner.cleanup()

    @staticmethod
    def _peer(request: web.Request) -> x509.Certificate | None:
        tls = request.transport.get_extra_info("ssl_object") if request.transport else None
        der = tls.getpeercert(binary_form=True) if tls else None
        return x509.load_der_x509_certificate(der) if der else None

    @web.middleware
    async def _auth(self, request: web.Request, handler: Any) -> web.StreamResponse:
        body = await request.json() if request.can_read_body else None
        peer = self._peer(request)
        cn = peer.subject.get_attributes_for_oid(NameOID.COMMON_NAME)[0].value if peer else None
        self.requests.append((request.method, request.path_qs, body, cn))
        if request.path != "/v1/join" and peer is None:
            return _err(401, "unauthorized", "client certificate required")
        if request.path != "/v1/join" and cn in self.revoked:
            return _err(401, "unauthorized", "certificate revoked or unknown")
        return await handler(request)

    async def _join(self, request: web.Request) -> web.Response:
        if self.rate_limited:
            return _err(429, "forbidden", "too many attempts, try again in a minute")
        body = await request.json()
        assert body["agent"] is False
        req = join.Request(
            body["id"],
            body["name"],
            body["csr_pem"],
            body["commitment"],
            body.get("nonce", ""),
            body["system"],
        )
        inv = next((i for i in self.invitations if join.code_id(i.code) == req.id), None)
        ca = self.proof_ca or self.fingerprint
        if not self.knows_code:
            inv = Invitation("PONMLKJIHGFEDCBA", ["observer"])
        elif inv is None or body["proof"] != req.body(join.code_key(inv.code), ca)["proof"]:
            return _err(403, "forbidden", "code invalid, used or expired")
        if req.name in self.taken:
            return _err(409, "name_taken", "a device with this name exists")
        if inv.request is not None and inv.request.csr_pem != req.csr_pem:
            return _err(409, "conflict", "another device has answered")
        inv.request = req
        if req.nonce:
            assert join.commitment(req.nonce) == req.commitment
            inv.nonce = join.new_nonce() if self.changes_nonce else inv.nonce
            inv.state = "answered" if inv.state == "open" else inv.state
        answer = {
            "state": inv.state,
            "nonce": inv.nonce,
            "proof": req.hub_proof(join.code_key(inv.code), ca, inv.nonce),
            "roles": inv.roles,
        }
        if inv.state == "confirmed":
            answer["ca_pem"] = self.ca.pem
            answer["cert_pem"] = self.ca.issue_client(
                req.csr_pem, req.name, inv.roles, self.client_days
            )
        return web.json_response(answer)

    async def _renew(self, request: web.Request) -> web.Response:
        peer = self._peer(request)
        assert peer is not None
        name = peer.subject.get_attributes_for_oid(NameOID.COMMON_NAME)[0].value
        body = await request.json()
        try:
            cert = self.ca.issue_client(body["csr_pem"], name, cert_roles(peer))
        except ValueError as err:
            return _err(400, "bad_request", str(err))
        return web.json_response(
            {"cert_pem": cert, "ca_pem": self.ca.pem, "roles": cert_roles(peer)}
        )

    async def _health(self, request: web.Request) -> web.Response:
        return web.json_response(self.health)

    async def _devices(self, request: web.Request) -> web.Response:
        return web.json_response(self.devices)

    async def _list_jobs(self, request: web.Request) -> web.Response:
        states = {s for s in request.query.get("state", "").split(",") if s}
        jobs = [j for j in self.jobs if not states or j["state"] in states]
        limit = int(request.query.get("limit", "0") or 0)
        return web.json_response(jobs[: limit or 100])

    async def _get_job(self, request: web.Request) -> web.Response:
        for job in self.jobs:
            if job["id"] == request.match_info["id"]:
                return web.json_response(job)
        return _err(404, "not_found", "not found")

    async def _surface(self, request: web.Request) -> web.Response:
        if self.surface is None:
            return _err(404, "not_found", "not found")
        return web.json_response(self.surface)

    async def _check_surface(self, request: web.Request) -> web.Response:
        if self.surface is None:
            return _err(404, "not_found", "not found")
        if not self.surface.get("targets"):
            return _err(409, "conflict", "no surface targets in hub.yml")
        self.surface["running"] = True
        return web.json_response(self.surface, status=202)

    def _device(self, name: str) -> dict[str, Any] | None:
        return next((d for d in self.devices if d["name"] == name), None)

    async def _pause(self, request: web.Request) -> web.Response:
        dev = self._device(request.match_info["name"])
        if dev is None:
            return _err(404, "not_found", "not found")
        mode = (await request.json()).get("mode", "")
        dev.pop("paused", None)
        if mode == "now":
            dev.pop("extension", None)
        if "extension" in dev:
            dev["extension"]["then"] = mode
        elif mode:
            dev["paused"] = mode
        return web.json_response(dev)

    async def _extend(self, request: web.Request) -> web.Response:
        dev = self._device(request.match_info["name"])
        if dev is None:
            return _err(404, "not_found", "not found")
        until = (await request.json())["until"]
        dev["extension"] = {"until": until, "by": "homeassistant", "then": dev.pop("paused", "")}
        return web.json_response(dev)

    async def _end_extension(self, request: web.Request) -> web.Response:
        dev = self._device(request.match_info["name"])
        if dev is None:
            return _err(404, "not_found", "not found")
        if then := dev.pop("extension", {}).get("then"):
            dev["paused"] = then
        return web.json_response(dev)

    async def _wake(self, request: web.Request) -> web.Response:
        dev = self._device(request.match_info["name"])
        if dev is None:
            return _err(404, "not_found", "not found")
        if "wake" not in dev:
            return _err(409, "not_wakeable", "no MAC address configured")
        return web.json_response(dev)

    async def _wake_settings(self, request: web.Request) -> web.Response:
        dev = self._device(request.match_info["name"])
        if dev is None:
            return _err(404, "not_found", "not found")
        body = await request.json()
        if set(body) - {"auto", "pause_for"}:
            return _err(403, "forbidden", "observers may only switch and pause auto")
        wake = dev.setdefault("wake", {"auto": False, "idle_off": "15m0s"})
        if "auto" in body:
            wake["auto"] = bool(body["auto"])
        if body.get("pause_for") == "0s":
            wake.pop("paused_until", None)
        elif "pause_for" in body:
            wake["paused_until"] = "2026-12-22T09:00:00Z"
        return web.json_response(dev)
