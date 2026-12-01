"""Cross-SDK acceptance vectors for a record's recorded ``seq`` (ATB-R6).

The fixture in ``test/fixtures/recorded-sequence-vectors.json`` is shared with
the Go and TypeScript suites. Every record line below is otherwise valid: its
stored hash is the hash of the event at the expected integer position, so a
rejection is attributable to the recorded sequence value rather than to a hash
mismatch or a different canonicalisation.
"""

from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any

import pytest

from atb.bundle import MAX_ABS_SEQ, SIGNATURE_EVENT_TYPE, Bundle
from atb.exceptions import ATBVerificationError

VECTOR_PATH = (
    Path(__file__).resolve().parents[3]
    / "test"
    / "fixtures"
    / "recorded-sequence-vectors.json"
)
VECTORS: dict[str, Any] = json.loads(VECTOR_PATH.read_text(encoding="utf-8"))
NEGATIVE_IDS = [case["id"] for case in VECTORS["negative"]]
POSITIVE_IDS = [case["id"] for case in VECTORS["positive"]]

_SEQ_FIELD = re.compile(r'"seq"\s*:\s*1')


def _mutated_bundle(tmp_path: Path, raw_seq: str | None) -> Path:
    """Write a manifest-first bundle whose second record records *raw_seq*.

    ``raw_seq`` is the exact JSON token, so ``true``, ``1.0``, and ``1e0``
    reach ``json.loads`` unchanged. ``None`` removes the member entirely.
    """
    bundle = Bundle()
    bundle.append("ai.tool.exec", {"ok": True})
    path = tmp_path / "bundle.atb"
    bundle.save(path)

    lines = path.read_text(encoding="utf-8").splitlines()
    record = lines[1]
    if raw_seq is None:
        record = re.sub(r'"seq"\s*:\s*1\s*,\s*', "", record, count=1)
    else:
        record = _SEQ_FIELD.sub(f'"seq":{raw_seq}', record, count=1)
    lines[1] = record
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return path


def test_fixture_range_is_the_documented_signed_53_bit_range() -> None:
    assert MAX_ABS_SEQ == VECTORS["max_abs_seq"] == 2**53 - 1


@pytest.mark.parametrize("case", VECTORS["positive"], ids=POSITIVE_IDS)
def test_positive_vector_verifies(tmp_path: Path, case: dict[str, Any]) -> None:
    path = _mutated_bundle(tmp_path, case["raw_seq"])

    assert Bundle.load(path).verify()["signatures"] == []


@pytest.mark.parametrize("case", VECTORS["negative"], ids=NEGATIVE_IDS)
def test_negative_vector_is_rejected(tmp_path: Path, case: dict[str, Any]) -> None:
    path = _mutated_bundle(tmp_path, case["raw_seq"])

    # The Python loader decodes JSON before verification, so rejection is
    # raised by verify() as an ATBVerificationError. ``true`` would otherwise
    # compare equal to 1 and ``1.0`` to 1 through Python equality.
    with pytest.raises(ATBVerificationError, match="sequence mismatch"):
        Bundle.load(path).verify()


def test_signatures_rejects_malformed_recorded_seq() -> None:
    """The signature-evidence path must not coerce a malformed seq either."""
    bundle = Bundle()
    bundle.append(
        SIGNATURE_EVENT_TYPE,
        {
            "bundle_hash": "00" * 32,
            "signature": "",
            "pubkey": "",
            "key_id": "",
            "backend": "local",
            "signed_at": "2026-11-30T00:00:00Z",
        },
    )
    bundle.records[1].event["seq"] = True

    with pytest.raises(ATBVerificationError, match="recorded seq"):
        bundle.signatures()
