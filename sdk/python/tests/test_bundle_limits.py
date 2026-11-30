"""Resource-limit regression tests for ``Bundle.load``.

These pin the bounded-read contract: an untrusted bundle must be rejected as
soon as it exceeds ``max_bytes`` rather than after the whole file has been
allocated in memory.
"""

from __future__ import annotations

from pathlib import Path

import pytest

from atb.bundle import Bundle, BundleResourceLimitError

MIB = 1024 * 1024


def test_load_reads_at_most_cap_plus_one(tmp_path, monkeypatch):
    path = tmp_path / "bundle.atb"
    path.write_bytes(b"a" * MIB)
    cap = 64

    state = {"bytes_read": 0, "requests": []}
    real_open = open

    class TrackingReader:
        def __init__(self, handle):
            self._handle = handle

        def read(self, size: int = -1) -> bytes:
            state["requests"].append(size)
            data = self._handle.read(size)
            state["bytes_read"] += len(data)
            return data

        def __enter__(self) -> "TrackingReader":
            return self

        def __exit__(self, *_exc) -> bool:
            self._handle.close()
            return False

    def tracking_open(file, mode="r", *args, **kwargs):
        handle = real_open(file, mode, *args, **kwargs)
        if mode == "rb" and Path(file) == path:
            return TrackingReader(handle)
        return handle

    monkeypatch.setattr("atb.bundle.open", tracking_open, raising=False)

    with pytest.raises(BundleResourceLimitError, match="maximum size of 64 bytes"):
        Bundle.load(path, max_bytes=cap)

    assert state["bytes_read"] == cap + 1
    assert all(request <= cap + 1 for request in state["requests"])


def test_load_rejects_oversized_before_full_parse(tmp_path, monkeypatch):
    path = tmp_path / "bundle.atb"
    path.write_bytes(b"x" * MIB)

    def fail_parse(*_args, **_kwargs):
        raise AssertionError("oversized bundle must be rejected before JSON parsing")

    monkeypatch.setattr("atb.bundle.json.loads", fail_parse)

    with pytest.raises(BundleResourceLimitError, match="maximum size of 64 bytes"):
        Bundle.load(path, max_bytes=64)
