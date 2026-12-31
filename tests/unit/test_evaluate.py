"""The tool that measures the search. What it calls right must not come from the search."""

import sys
from pathlib import Path

import pytest
from builder import find_state, make_grid

from twistedbot import blocks
from twistedbot.utils import Vector

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "tools" / "evaluate"))
import search  # noqa: E402


def result(best, cost, seconds=0.1, kind="near"):
    return {"kind": kind, "best": best, "cost": cost, "seconds": seconds, "stands": seconds, "again": seconds}


def test_counts_what_is_right():
    """A way where there is one, and none where there is none."""
    scores = search.scores_of([result(10, 11), result(10, 10), result(None, None), result(10, None), result(None, 5)])
    assert scores["right"] == "3/5" and scores["longer"] == "5.0%"


def test_compares_with_before():
    lines = search.table([result(10, 10)], [result(10, None)]).splitlines()
    assert lines[1].startswith("near  0/1 > 1/1")


@pytest.mark.parametrize("saved,name,properties", [
    ("minecraft:stone", "stone", {}), ({"": "minecraft:oak_log"}, "oak_log", {"axis": "y"}),
    ({"": "minecraft:grass_block"}, "grass_block", {"snowy": "false"}),
    ({"id": "minecraft:oak_log", "properties": {"axis": "x"}}, "oak_log", {"axis": "x"})])
def test_reads_the_blocks_of_a_save(saved, name, properties):
    state = search.state_id(*search.name_and_properties(saved))
    assert state == find_state(name, **properties) and blocks.state(state).properties == properties


def test_best_way():
    """Around a wall."""
    truth = search.Truth(make_grid([((3, 1, -32), (3, 3, 5), "stone")]))
    costs = truth.costs_from(Vector(0, 1, 0))
    assert costs[Vector(2, 1, 0)] == 2 and Vector(3, 1, 0) not in costs
    assert costs[Vector(6, 1, 0)] > 12 and truth.cost_of([Vector(0, 1, 0), Vector(1, 1, 0), Vector(2, 1, 0)]) == 2
