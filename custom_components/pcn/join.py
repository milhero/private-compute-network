"""Joining the hub with an invitation code, as internal/join does it. Plain Python, no Home Assistant
imports.

The code is never sent. Both sides use it to prove which CA they see, so a hub that only pretends to
be the right one can neither pass the answer on nor learn the code.
"""

from __future__ import annotations

import hashlib
import hmac
import re
import secrets
from dataclasses import dataclass

from .errors import MalformedCode

SYSTEM = "Home Assistant"

_CODE = re.compile(r"^[A-Z2-7]{16}$")
_NONCE = re.compile(r"^[0-9a-f]{32}$")
# The digits 0, 1 and 8 are not used, so they stand for the letters they look like.
_LOOKALIKES = str.maketrans("018", "OIB", "- \t\r\n")


def parse_code(text: str) -> str:
    """Return the code as somebody typed it, without dashes."""
    code = text.upper().translate(_LOOKALIKES)
    if not _CODE.fullmatch(code):
        raise MalformedCode("a code has 16 letters and digits, like ABCD-EFGH-IJKL-MNOP")
    return code


def _mac(key: bytes, *parts: str) -> bytes:
    """Authenticate the parts; their lengths keep them apart."""
    mac = hmac.new(key, digestmod=hashlib.sha256)
    for part in ("pcn join v1", *parts):
        data = part.encode()
        mac.update(len(data).to_bytes(8, "big"))
        mac.update(data)
    return mac.digest()


def code_id(code: str) -> str:
    """Name the invitation without giving the code away."""
    return _mac(code.encode(), "id")[:16].hex()


def code_key(code: str) -> bytes:
    """What the hub keeps of the code."""
    return _mac(code.encode(), "key")


def new_nonce() -> str:
    return secrets.token_hex(16)


def valid_nonce(value: object) -> bool:
    return isinstance(value, str) and _NONCE.fullmatch(value) is not None


def commitment(nonce: str) -> str:
    """Fix a nonce without showing it."""
    return _mac(b"", "commitment", nonce).hex()


@dataclass(slots=True)
class Request:
    """What this side sends: first with the commitment alone, then with the nonce."""

    id: str
    name: str
    csr_pem: str
    commitment: str
    nonce: str = ""
    system: str = SYSTEM

    def body(self, key: bytes, ca: str) -> dict[str, object]:
        body: dict[str, object] = {
            "id": self.id,
            "name": self.name,
            "system": self.system,
            "agent": False,
            "csr_pem": self.csr_pem,
            "commitment": self.commitment,
            "proof": self._proof(key, "device", ca, ""),
        }
        if self.nonce:
            body["nonce"] = self.nonce
        return body

    def hub_proof(self, key: bytes, ca: str, hub_nonce: str) -> str:
        """What a hub answers that knows the code and has that CA."""
        return self._proof(key, "hub", ca, hub_nonce)

    def number(self, key: bytes, ca: str, hub_nonce: str) -> str:
        """The number to type where the invitation was made. It fits only this key and that CA."""
        mac = _mac(key, "number", ca, self.csr_pem, self.nonce, hub_nonce)
        return f"{int.from_bytes(mac[:8], 'big') % 1_000_000:06d}"

    def _proof(self, key: bytes, side: str, ca: str, hub_nonce: str) -> str:
        return _mac(
            key,
            side,
            ca,
            self.id,
            self.name,
            self.system,
            "false",
            self.csr_pem,
            self.commitment,
            self.nonce,
            hub_nonce,
        ).hex()
