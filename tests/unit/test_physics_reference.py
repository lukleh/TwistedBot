"""The paths come from the official server, see tools/physics_reference/run.py, which writes them with --save."""

import gzip
import json
import math
from collections import defaultdict
from pathlib import Path

import pytest
from arena import from_json, replay

from twistedbot import gamedata

saved = json.loads(gzip.decompress(Path(__file__).with_name("physics_cases.json.gz").read_bytes()))
cases = defaultdict(list)
for number, case in enumerate(saved["cases"]):
    cases[case["kind"]].append((number, case))


def test_cases_are_from_this_version():
    assert saved["version"] == gamedata.VERSION


@pytest.mark.parametrize("kind", cases)
def test_same_path_as_the_official_code(kind):
    different = []
    for number, case in cases[kind]:
        arena, changes, path = from_json(case, saved["digits"])
        for tick, (ours, (position, on_ground)) in enumerate(zip(replay(arena, changes), path, strict=True)):
            if math.dist(ours[0], position) > 2 * 10 ** -saved["digits"] or ours[2] != on_ground:
                different.append(f"case {number}, tick {tick}: {ours[0]}, official {position}")
                break
    assert not different
