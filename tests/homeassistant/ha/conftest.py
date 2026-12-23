"""Fixtures for tests that run the integration inside Home Assistant."""

from __future__ import annotations

import sys
from collections.abc import AsyncIterator, Iterator
from pathlib import Path
from unittest.mock import MagicMock

import pytest
from fakehub import FakeHub

# Make the repository's custom_components importable for the Home Assistant loader.
REPO = Path(__file__).resolve().parents[3]
if str(REPO) not in sys.path:
    sys.path.insert(0, str(REPO))


@pytest.fixture(autouse=True)
def auto_enable_custom_integrations(
    enable_custom_integrations: None, mock_async_zeroconf: MagicMock
) -> Iterator[None]:
    yield


@pytest.fixture(autouse=True)
def ask_often(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr("custom_components.pcn.api.JOIN_INTERVAL", 0.01)


@pytest.fixture
async def hub(socket_enabled: None) -> AsyncIterator[FakeHub]:
    """A local hub; Home Assistant's test harness blocks sockets unless enabled."""
    h = FakeHub()
    await h.start()
    try:
        yield h
    finally:
        await h.stop()
