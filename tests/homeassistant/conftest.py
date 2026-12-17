"""Test setup for the pcn Home Assistant integration.

The plain modules (api, pki, model, errors, const) are loaded as package "pcnlib" straight from
custom_components/pcn, so these tests run without Home Assistant installed. Tests that need Home
Assistant live in ha/ and are skipped unless pytest-homeassistant-custom-component is installed.
"""

from __future__ import annotations

import importlib.util
import sys
import types
from collections.abc import AsyncIterator
from pathlib import Path

import pytest

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
COMPONENT = REPO / "custom_components" / "pcn"

if "pcnlib" not in sys.modules:
    pkg = types.ModuleType("pcnlib")
    pkg.__path__ = [str(COMPONENT)]
    sys.modules["pcnlib"] = pkg

sys.path.insert(0, str(HERE))

collect_ignore: list[str] = []
if importlib.util.find_spec("pytest_homeassistant_custom_component") is None:
    collect_ignore.append("ha")

from fakehub import FakeHub  # noqa: E402


@pytest.fixture(autouse=True)
def allow_local_sockets() -> None:
    """The Home Assistant test plugin blocks sockets before each test; these need 127.0.0.1."""
    try:
        import pytest_socket
    except ImportError:
        return
    pytest_socket.enable_socket()


@pytest.fixture
async def hub() -> AsyncIterator[FakeHub]:
    h = FakeHub()
    await h.start()
    try:
        yield h
    finally:
        await h.stop()
