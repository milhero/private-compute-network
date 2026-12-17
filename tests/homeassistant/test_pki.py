from __future__ import annotations

from datetime import UTC, datetime, timedelta

import pytest
from fakehub import CA
from pcnlib import pki
from pcnlib.errors import InvalidFingerprint, InvalidName, InvalidUrl


def test_normalize_fingerprint() -> None:
    digest = "AB" * 32
    assert pki.normalize_fingerprint(f" sha256:{digest} ") == "sha256:" + "ab" * 32
    assert pki.normalize_fingerprint(digest) == "sha256:" + "ab" * 32
    assert pki.normalize_fingerprint(":".join(["AB"] * 32)) == "sha256:" + "ab" * 32
    for bad in ("", "sha256:abc", "md5:" + "ab" * 32, "sha256:" + "zz" * 32):
        with pytest.raises(InvalidFingerprint):
            pki.normalize_fingerprint(bad)


def test_parse_hub_url() -> None:
    assert pki.parse_hub_url("https://hub:7443/") == ("https://hub:7443", "hub", 7443)
    assert pki.parse_hub_url("HTTPS://10.0.0.1:7443") == ("https://10.0.0.1:7443", "10.0.0.1", 7443)
    assert pki.parse_hub_url("https://[fd00::1]:7443") == (
        "https://[fd00::1]:7443",
        "fd00::1",
        7443,
    )
    assert pki.parse_hub_url("https://hub") == ("https://hub", "hub", 443)
    for bad in (
        "http://hub:7443",
        "hub:7443",
        "https://",
        "https://hub:7443/v1",
        "https://u@hub",
        "https://hub:x",
    ):
        with pytest.raises(InvalidUrl):
            pki.parse_hub_url(bad)


def test_validate_name() -> None:
    assert pki.validate_name(" homeassistant ") == "homeassistant"
    assert pki.validate_name("ha-2") == "ha-2"
    for bad in ("", "Home", "-ha", "ha_1", "a" * 32):
        with pytest.raises(InvalidName):
            pki.validate_name(bad)


def test_key_csr_and_fingerprint() -> None:
    ca = CA.create()
    key_pem, csr_pem = pki.new_key_and_csr("homeassistant")
    assert key_pem.startswith("-----BEGIN EC PRIVATE KEY-----")
    cert_pem = ca.issue_client(csr_pem, "homeassistant", ["observer"])
    assert pki.cert_matches_key(cert_pem, key_pem)
    assert pki.cert_common_name(cert_pem) == "homeassistant"
    assert pki.fingerprint_pem(ca.pem) == pki.fingerprint_der(ca.der)

    other_key, _ = pki.new_key_and_csr("homeassistant")
    assert not pki.cert_matches_key(cert_pem, other_key)
    # Renewal keeps the key: a CSR for the stored key yields a certificate for that key.
    renewed = ca.issue_client(
        pki.csr_for_key("homeassistant", key_pem), "homeassistant", ["observer"]
    )
    assert pki.cert_matches_key(renewed, key_pem)


def test_needs_renewal() -> None:
    ca = CA.create()
    key_pem, csr_pem = pki.new_key_and_csr("ha")
    now = datetime.now(UTC)
    fresh = ca.issue_client(csr_pem, "ha", ["observer"], days=90)
    old = ca.issue_client(pki.csr_for_key("ha", key_pem), "ha", ["observer"], days=29)
    assert not pki.needs_renewal(fresh, now)
    assert pki.needs_renewal(old, now)
    assert pki.needs_renewal(fresh, now + timedelta(days=61))
    assert abs((pki.cert_not_after(fresh) - now) - timedelta(days=90)) < timedelta(minutes=5)


def test_client_context_loads_and_cleans_up(tmp_path, monkeypatch) -> None:
    monkeypatch.setattr("tempfile.tempdir", str(tmp_path))
    ca = CA.create()
    key_pem, csr_pem = pki.new_key_and_csr("ha")
    cert_pem = ca.issue_client(csr_pem, "ha", ["observer"])
    ctx = pki.client_context(cert_pem, key_pem, ca.pem)
    assert ctx.check_hostname
    assert list(tmp_path.iterdir()) == []
