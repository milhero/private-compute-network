"""Errors raised by the hub client. Plain Python, no Home Assistant imports."""

from __future__ import annotations


class PcnError(Exception):
    """Base class of every error the client raises."""


class InvalidUrl(PcnError):
    """The hub URL is not https://host[:port]."""


class MalformedCode(PcnError):
    """The code does not have 16 letters and digits."""


class InvalidName(PcnError):
    """The device name is not lowercase letters, digits and dashes."""


class CannotConnect(PcnError):
    """The hub did not answer: refused, timed out, name not resolved."""


class NotAHub(PcnError):
    """Something answered at the address, but it presented no CA of its own."""


class NotYourHub(PcnError):
    """The hub that answered does not know the code, or it changed its mind on the way."""


class WrongInvitation(PcnError):
    """The invitation would give Home Assistant another role than observer."""


class JoinRefused(PcnError):
    """Too many wrong numbers were typed."""


class FingerprintMismatch(PcnError):
    """The hub answered with another CA than the one this device belongs to."""


class TlsError(PcnError):
    """The TLS handshake failed, e.g. the server certificate does not match the host name."""


class ApiError(PcnError):
    """The hub answered with a non-2xx status."""

    def __init__(self, status: int, code: str, message: str) -> None:
        super().__init__(f"{status} {code}: {message}" if code else f"HTTP {status}")
        self.status = status
        self.code = code
        self.message = message


class InvalidCode(ApiError):
    """The code is unknown, used or expired."""


class NameTaken(ApiError):
    """A device with this name is in the network."""


class HubTooOld(ApiError):
    """The hub does not know invitations yet."""


class RateLimited(ApiError):
    """Too many attempts to join."""


class AuthError(ApiError):
    """The certificate was refused or lacks the role for this call."""


class NotWakeable(ApiError):
    """The device has no MAC address configured."""


def error_from_response(status: int, body: object, *, joining: bool = False) -> ApiError:
    """Map a non-2xx answer of the hub to an exception."""
    code = message = ""
    if isinstance(body, dict):
        code = str(body.get("code") or "")
        message = str(body.get("message") or "")
    if status == 429:
        return RateLimited(status, code, message)
    if joining:
        if code == "name_taken":
            return NameTaken(status, code, message)
        if status in (403, 409):
            return InvalidCode(status, code, message)
        if status in (401, 404, 405):
            return HubTooOld(status, code, message)
        return ApiError(status, code, message)
    if status == 409 and code == "not_wakeable":
        return NotWakeable(status, code, message)
    if status in (401, 403):
        return AuthError(status, code, message)
    return ApiError(status, code, message)
