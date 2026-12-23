"""Keys, CSRs, fingerprints and TLS contexts. Plain Python, no Home Assistant imports.

Functions that touch sockets or files are blocking and must run in an executor.
"""

from __future__ import annotations

import hashlib
import os
import re
import socket
import ssl
import tempfile
from datetime import UTC, datetime, timedelta
from urllib.parse import urlsplit

from cryptography import x509
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID

from .const import RENEW_BEFORE
from .errors import CannotConnect, InvalidName, InvalidUrl, NotAHub, TlsError

_FINGERPRINT = re.compile(r"^sha256:[0-9a-f]{64}$")
# Same rule as the hub (api/join.go).
_DEVICE_NAME = re.compile(r"^[a-z0-9][a-z0-9-]{0,30}$")


def is_fingerprint(value: object) -> bool:
    """Report whether value is sha256:<64 lowercase hex characters>."""
    return isinstance(value, str) and _FINGERPRINT.fullmatch(value) is not None


def validate_name(name: str) -> str:
    """Return the device name or raise InvalidName."""
    name = name.strip()
    if not _DEVICE_NAME.match(name):
        raise InvalidName("device name must be lowercase letters, digits and dashes")
    return name


def parse_hub_url(value: str) -> tuple[str, str, int]:
    """Return (normalized URL, host, port) of an https://host[:port] address."""
    try:
        parts = urlsplit(value.strip())
        port = parts.port or 443
    except ValueError as err:
        raise InvalidUrl(str(err)) from err
    if parts.scheme.lower() != "https" or not parts.hostname:
        raise InvalidUrl("hub URL must be https://host:port")
    if parts.path not in ("", "/") or parts.query or parts.fragment or parts.username:
        raise InvalidUrl("hub URL must not carry a path, query or user")
    host = parts.hostname
    netloc = f"[{host}]" if ":" in host else host
    if parts.port:
        netloc += f":{parts.port}"
    return f"https://{netloc}", host, port


def fingerprint_der(der: bytes) -> str:
    """Return sha256:<hex> of a DER certificate."""
    return "sha256:" + hashlib.sha256(der).hexdigest()


def fingerprint_pem(pem: str) -> str:
    """Return sha256:<hex> of a PEM certificate."""
    cert = x509.load_pem_x509_certificate(pem.encode())
    return fingerprint_der(cert.public_bytes(serialization.Encoding.DER))


def hub_name(fingerprint: str) -> str:
    """Return the name a hub gives itself on its network (internal/lan), made from its CA."""
    return f"pcn-{fingerprint.removeprefix('sha256:')[:8]}.local"


def _key_pem(key: ec.EllipticCurvePrivateKey) -> str:
    return key.private_bytes(
        serialization.Encoding.PEM,
        serialization.PrivateFormat.TraditionalOpenSSL,
        serialization.NoEncryption(),
    ).decode()


def _csr(name: str, key: ec.EllipticCurvePrivateKey) -> str:
    csr = (
        x509.CertificateSigningRequestBuilder()
        .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, name)]))
        .sign(key, hashes.SHA256())
    )
    return csr.public_bytes(serialization.Encoding.PEM).decode()


def new_key_and_csr(name: str) -> tuple[str, str]:
    """Create an ECDSA P-256 key and a CSR with the device name as common name."""
    key = ec.generate_private_key(ec.SECP256R1())
    return _key_pem(key), _csr(name, key)


def _load_key(key_pem: str) -> ec.EllipticCurvePrivateKey:
    key = serialization.load_pem_private_key(key_pem.encode(), password=None)
    if not isinstance(key, ec.EllipticCurvePrivateKey):
        raise ValueError("device key is not an EC key")
    return key


def csr_for_key(name: str, key_pem: str) -> str:
    """Create a CSR for an existing key (renewal keeps the key)."""
    return _csr(name, _load_key(key_pem))


def cert_matches_key(cert_pem: str, key_pem: str) -> bool:
    """Report whether the certificate carries the public key of key_pem."""
    cert = x509.load_pem_x509_certificate(cert_pem.encode())
    fmt = (serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
    return cert.public_key().public_bytes(*fmt) == _load_key(key_pem).public_key().public_bytes(
        *fmt
    )


def cert_not_after(cert_pem: str) -> datetime:
    """Return the expiry of a PEM certificate (UTC)."""
    return x509.load_pem_x509_certificate(cert_pem.encode()).not_valid_after_utc


def cert_common_name(cert_pem: str) -> str:
    """Return the common name of a PEM certificate."""
    cert = x509.load_pem_x509_certificate(cert_pem.encode())
    attrs = cert.subject.get_attributes_for_oid(NameOID.COMMON_NAME)
    return str(attrs[0].value) if attrs else ""


def needs_renewal(
    cert_pem: str, now: datetime | None = None, before: timedelta = RENEW_BEFORE
) -> bool:
    """Report whether the certificate expires within `before`."""
    now = now or datetime.now(UTC)
    return cert_not_after(cert_pem) - now < before


def _base_context() -> ssl.SSLContext:
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_3
    return ctx


def pinned_context(ca_pem: str) -> ssl.SSLContext:
    """Trust only the hub CA and check the host name. Blocking."""
    ctx = _base_context()
    ctx.load_verify_locations(cadata=ca_pem)
    return ctx


def client_context(cert_pem: str, key_pem: str, ca_pem: str) -> ssl.SSLContext:
    """Trust only the hub CA and present the device certificate. Blocking.

    The ssl module loads keys only from files, so the pair is written to a private temporary
    file that is removed right after loading.
    """
    ctx = pinned_context(ca_pem)
    fd, path = tempfile.mkstemp(prefix="pcn-", suffix=".pem")
    try:
        with os.fdopen(fd, "w") as fh:
            fh.write(cert_pem)
            if not cert_pem.endswith("\n"):
                fh.write("\n")
            fh.write(key_pem)
        ctx.load_cert_chain(path)
    finally:
        os.unlink(path)
    return ctx


def _issued(ca: x509.Certificate, leaf: x509.Certificate) -> bool:
    try:
        if not ca.extensions.get_extension_for_class(x509.BasicConstraints).value.ca:
            return False
        leaf.verify_directly_issued_by(ca)
    except (ValueError, TypeError, InvalidSignature, x509.ExtensionNotFound):
        return False
    return True


def fetch_ca(address: str, host: str, port: int, timeout: float = 10.0) -> str:
    """Return the CA the hub presents as PEM. address is where to connect, host the hub's name.

    Nothing is trusted at this point, so the handshake runs without verification. From here on the
    caller trusts this CA alone; whether it is the right hub shows in the proofs, which contain the
    CA. Blocking.
    """
    ctx = _base_context()
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    try:
        with (
            socket.create_connection((address, port), timeout=timeout) as sock,
            ctx.wrap_socket(sock, server_hostname=host) as tls,
        ):
            chain = tls.get_unverified_chain() or []
    except ssl.SSLError as err:
        raise TlsError(f"TLS handshake with the hub failed: {err.reason or err}") from err
    except OSError as err:
        raise CannotConnect(f"cannot reach {host}:{port}: {err}") from err
    try:
        leaf, *others = (x509.load_der_x509_certificate(der) for der in chain)
    except ValueError as err:
        raise NotAHub(f"no certificate of a hub: {err}") from err
    for ca in others:
        if _issued(ca, leaf):
            return ca.public_bytes(serialization.Encoding.PEM).decode()
    raise NotAHub("the server presents no CA of its own")
