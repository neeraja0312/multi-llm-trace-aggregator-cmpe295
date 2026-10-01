import json
from pathlib import Path

import pytest

from clew.conformance import check_payload

GOLDEN = sorted((Path(__file__).resolve().parents[2] / "contracts" / "semconv" / "golden").glob("*.json"))


def test_golden_files_exist():
    assert {p.stem for p in GOLDEN} >= {"fan_in", "retry", "handoff", "reflection"}


@pytest.mark.parametrize("path", GOLDEN, ids=lambda p: p.stem)
def test_golden_payload_conforms(path):
    assert check_payload(json.loads(path.read_text())) == []
