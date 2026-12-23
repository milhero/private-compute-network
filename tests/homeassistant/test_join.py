"""The steps of joining give the same values as in Go (internal/join)."""

from __future__ import annotations

import json
from pathlib import Path

import pytest
from pcnlib import join
from pcnlib.errors import MalformedCode

VALUES = json.loads(
    (Path(__file__).parents[2] / "internal" / "join" / "testdata" / "join.json").read_text()
)


def test_same_values_as_in_go() -> None:
    v = VALUES
    code, ca = join.parse_code(v["code"]), v["ca"]
    key = join.code_key(code)
    assert (join.code_id(code), key.hex()) == (v["id"], v["key"])
    assert join.commitment(v["nonce"]) == v["commitment"]
    request = join.Request(v["id"], v["name"], v["csr_pem"], v["commitment"])
    assert request.system == v["system"]
    body = request.body(key, ca)
    assert body["proof"] == v["first_proof"] and "nonce" not in body
    request.nonce = v["nonce"]
    body = request.body(key, ca)
    assert body["proof"] == v["device_proof"] and body["nonce"] == v["nonce"]
    assert request.hub_proof(key, ca, v["hub_nonce"]) == v["hub_proof"]
    assert request.number(key, ca, v["hub_nonce"]) == v["number"]


def test_code_as_typed() -> None:
    for text in ("ABCD-OIB2-3456-7XYZ", "abcd-oib2-3456-7xyz", " ABCD 0182 3456 7XYZ\n"):
        assert join.parse_code(text) == "ABCDOIB234567XYZ"
    for bad in ("", "ABCD", "ABCD-OIB2-3456-7XY9", "ABCD-OIB2-3456-7XYZA"):
        with pytest.raises(MalformedCode):
            join.parse_code(bad)


def test_nonce_has_one_form() -> None:
    nonce = join.new_nonce()
    assert join.valid_nonce(nonce) and nonce != join.new_nonce()
    for bad in (None, "", nonce[1:], nonce + "\n", nonce + "\x00", "A" + nonce[1:]):
        assert not join.valid_nonce(bad)
